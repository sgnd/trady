package cli

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/sgnd/trady/internal/store"
	"github.com/sgnd/trady/internal/store/storetest"
)

// Each system gets its own exact command for each engine, and for an
// ffmpeg that burns captions in.
func TestInstallCommandsPerSystem(t *testing.T) {
	ffmpeg, _ := findEngine("ffmpeg")
	whisper, _ := findEngine("whisper-cli")
	cases := []struct {
		goos                  string
		ffmpeg, whisper, lass string
	}{
		{"darwin", "brew install ffmpeg-full", "brew install whisper-cpp", "ffmpeg-full"},
		{"linux", "sudo apt install ffmpeg", "cmake -B build", "sudo apt install ffmpeg"},
		{"windows", "winget install Gyan.FFmpeg", "whisper-bin-x64.zip", "winget install Gyan.FFmpeg"},
		{"freebsd", "sudo apt install ffmpeg", "cmake -B build", "sudo apt install ffmpeg"},
	}
	for _, c := range cases {
		for got, want := range map[string]string{
			installCommand(ffmpeg.install, c.goos):  c.ffmpeg,
			installCommand(whisper.install, c.goos): c.whisper,
			installCommand(libassHint, c.goos):      c.lass,
		} {
			if !strings.Contains(got, want) {
				t.Errorf("%s: %q lacks %q", c.goos, got, want)
			}
		}
	}
}

// Homebrew's ffmpeg-full has libass and is keg-only: the macOS hint puts
// its folder first on PATH and names no other tap.
func TestLibassHintOnMac(t *testing.T) {
	h := libassHint["darwin"]
	for _, want := range []string{"brew install ffmpeg-full", `export PATH="$(brew --prefix ffmpeg-full)/bin:$PATH"`} {
		if !strings.Contains(h, want) {
			t.Errorf("%q lacks %q", h, want)
		}
	}
	if strings.Contains(h, "tap") {
		t.Errorf("an unchecked tap in %q", h)
	}
}

// The model comes in two steps: a download to the current folder, then
// trady checks and copies it. On Windows the download is curl.exe, not
// the PowerShell alias, so one line runs in cmd and in PowerShell.
func TestModelDownloadCommands(t *testing.T) {
	base, _ := findModel("base")
	for goos, curl := range map[string]string{"darwin": "curl -fL", "linux": "curl -fL", "windows": "curl.exe -fL"} {
		got := downloadCommands(base, goos)
		if len(got) != 2 || !strings.HasPrefix(got[0], curl+" -o ggml-base.bin "+modelURL) || got[1] != "trady model install base --from ggml-base.bin" {
			t.Errorf("%s: %q", goos, got)
		}
	}
}

// doctor turns the rows into next steps in order, a libass step for an
// ffmpeg without it, and the model's two steps when no model is there.
func TestDoctorSteps(t *testing.T) {
	steps, warns := doctorSteps(
		[]engineRow{{Name: "ffmpeg", Found: true, Note: libassNote, Next: "get libass"}, {Name: "whisper-cli", Next: "get whisper"}},
		[]modelRow{{Name: "base", Next: []string{"download", "install"}}})
	var got []string
	for _, s := range steps {
		got = append(got, s.Tool+"="+s.Command)
	}
	if strings.Join(got, ",") != "libass=get libass,whisper-cli=get whisper,whisper model=download,whisper model=install" || len(warns) != 3 {
		t.Errorf("steps %v, warnings %v", got, warns)
	}
	if steps, warns := doctorSteps([]engineRow{{Name: "ffmpeg", Found: true}}, []modelRow{{Name: "base", Found: true}}); len(steps)+len(warns) != 0 {
		t.Errorf("everything there: steps %v, warnings %v", steps, warns)
	}
}

func TestDoctorTextShowsNextCommands(t *testing.T) {
	d := doctorData{Home: "h", Network: "none", OK: true, Next: []nextStep{{Tool: "ffmpeg", Command: "brew install ffmpeg"}}}
	got := d.Text()
	if !strings.Contains(got, "next: brew install ffmpeg") || !strings.Contains(got, "ffmpeg") {
		t.Errorf("text lacks the next command:\n%s", got)
	}
}

// shellQuote gives a word a shell reads back as the same word, so a hint
// with a recording's name can be pasted as it is.
func TestShellQuote(t *testing.T) {
	cases := map[string]string{
		"/home/me/.trady/models/m.bin": "/home/me/.trady/models/m.bin",
		"/home/me/my models/m.bin":     `"/home/me/my models/m.bin"`,
		`/tmp/a"b`:                     `"/tmp/a\"b"`,
		"/tmp/$HOME":                   `"/tmp/\$HOME"`,
		"/tmp/a`id`":                   "\"/tmp/a\\`id\\`\"",
		"ep\x1b[31m\x07":               `"ep\e[31m\x07"`,
		`ep1\`:                         `"ep1\\"`, // a last \ would escape the closing quote
		`a\b`:                          `"a\\b"`,
	}
	for in, want := range cases {
		if got := shellQuote(in); got != want {
			t.Errorf("shellQuote(%q) = %s, want %s", in, got, want)
		}
	}
}

// doctor warns on a store whose passphrase a person made up, and says how
// to move to a key trady makes; a generated passphrase gets no warning.
func TestDoctorWarnsOnAMadeUpPassphrase(t *testing.T) {
	cases := map[string]bool{"a-test-passphrase-long-enough": true, strings.Repeat("ab", 32): false}
	for pass, warn := range cases {
		got := passphraseWarning("passphrase", pass)
		if (got != "") != warn {
			t.Errorf("%q: warning %q, want one: %v", pass, got, warn)
		}
		if warn && (!strings.Contains(got, "TRADY_VAULT_PASS") || !strings.Contains(got, "store.md")) {
			t.Errorf("the warning does not say how to move: %q", got)
		}
	}
	if got := passphraseWarning("keyfile", "anything"); got != "" {
		t.Errorf("a key file store got %q", got)
	}
}

// storeWithSecrets writes a home whose store holds n secrets of the
// v0.0.1 `secret` commands, as that trady left them, and a store.db.v1.bak
// when bak is true.
func storeWithSecrets(t *testing.T, n int, bak bool) {
	t.Helper()
	t.Setenv("TRADY_HOME", t.TempDir())
	t.Setenv("TRADY_VAULT_PASS", "")
	t.Setenv("TRADY_KEYCHAIN", "off")
	if err := store.EnsureHome(); err != nil {
		t.Fatal(err)
	}
	master := bytes.Repeat([]byte{7}, 32)
	if err := os.WriteFile(store.Path(store.KeyFile), master, 0o600); err != nil {
		t.Fatal(err)
	}
	var rows []storetest.Row
	for i := range n {
		rows = append(rows, storetest.Row{Type: "secret", ID: fmt.Sprintf("s%d", i), Data: []byte(`{"name":"token","value":"secret-value-marker"}`)})
	}
	storetest.WriteFormat1(t, store.Path(store.DBFile), master, map[string]string{"key_mode": "keyfile", "version": "3"}, rows)
	if bak {
		if err := os.WriteFile(store.Path(store.DBFile+".v1.bak"), []byte("old"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// doctor says how many secrets of v0.0.1 are still sealed in the store,
// and in store.db.v1.bak when that is there, never a name or a value.
func TestDoctorReportsOldSecrets(t *testing.T) {
	storeWithSecrets(t, 2, true)
	_, env := trady(t, "doctor")
	warns := fmt.Sprint(dataOf(env)["warnings"])
	if !strings.Contains(warns, "2 secrets") || !strings.Contains(warns, "store.db.v1.bak") || !strings.Contains(warns, "store.md") {
		t.Errorf("doctor warnings: %s", warns)
	}
	if strings.Contains(fmt.Sprint(env), "secret-value-marker") || strings.Contains(fmt.Sprint(env), "token") {
		t.Error("doctor shows a secret's name or value")
	}

	storeWithSecrets(t, 1, false)
	_, env = trady(t, "doctor")
	warns = fmt.Sprint(dataOf(env)["warnings"])
	if !strings.Contains(warns, "1 secret ") || strings.Contains(warns, "v1.bak") {
		t.Errorf("one secret, no backup: %s", warns)
	}

	storeWithSecrets(t, 0, true)
	_, env = trady(t, "doctor")
	if warns = fmt.Sprint(dataOf(env)["warnings"]); strings.Contains(warns, "secret") {
		t.Errorf("a store without secrets: %s", warns)
	}
}

// doctor warns when other users of the computer may open the home folder.
func TestDoctorWarnsOnAHomeOthersMayOpen(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix modes; package home tests the Windows access list")
	}
	d := filepath.Join(t.TempDir(), "home")
	t.Setenv("TRADY_HOME", d)
	t.Setenv("TRADY_VAULT_PASS", "")
	_, env := trady(t, "doctor")
	if warns := fmt.Sprint(dataOf(env)["warnings"]); strings.Contains(warns, "home folder") {
		t.Errorf("a home trady made: %s", warns)
	}
	if err := os.Chmod(d, 0o755); err != nil {
		t.Fatal(err)
	}
	_, env = trady(t, "doctor")
	if warns := fmt.Sprint(dataOf(env)["warnings"]); !strings.Contains(warns, "home folder") || !strings.Contains(warns, "chmod 700") {
		t.Errorf("a home others may open: %s", warns)
	}
}

// macOS gets one ffmpeg line everywhere, the one that burns captions in:
// engine install, the libass hint of doctor, the README and the guides.
// Homebrew's plain ffmpeg has no libass.
func TestOneFFmpegLineOnMac(t *testing.T) {
	ffmpeg, _ := findEngine("ffmpeg")
	if got := installCommand(ffmpeg.install, "darwin"); got != libassHint["darwin"] {
		t.Errorf("engine install ffmpeg says %q, doctor says %q", got, libassHint["darwin"])
	}
	plain := regexp.MustCompile(`brew install ffmpeg($|[^-])`)
	for _, doc := range []string{"README.md", "docs/features/captions.md", "docs/features/install.md", "skills/trady/SKILL.md"} {
		b, err := os.ReadFile(filepath.Join("..", "..", doc))
		if err != nil {
			t.Fatal(err)
		}
		if plain.Match(b) {
			t.Errorf("%s names Homebrew's ffmpeg, which cannot burn captions", doc)
		}
	}
	for _, doc := range []string{"README.md", "docs/features/captions.md"} {
		b, _ := os.ReadFile(filepath.Join("..", "..", doc))
		for _, want := range []string{"brew install ffmpeg-full", `export PATH="$(brew --prefix ffmpeg-full)/bin:$PATH"`} {
			if !strings.Contains(string(b), want) {
				t.Errorf("%s lacks %q", doc, want)
			}
		}
	}
}

// doctor's last line counts the warnings above it, so ok does not read
// as all clear; with none it stays ok.
func TestDoctorOKCountsItsWarnings(t *testing.T) {
	for _, c := range []struct {
		warnings []string
		last     string
	}{
		{nil, "ok"},
		{[]string{"one"}, "ok, with 1 warning above"},
		{[]string{"one", "two"}, "ok, with 2 warnings above"},
	} {
		got := doctorData{Home: "h", Network: "none", OK: true, Warnings: c.warnings}.Text()
		if lines := strings.Split(got, "\n"); lines[len(lines)-1] != c.last {
			t.Errorf("%d warnings: last line %q, want %q", len(c.warnings), lines[len(lines)-1], c.last)
		}
	}
}
