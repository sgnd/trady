package cli

import (
	"strings"
	"testing"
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
		{"darwin", "brew install ffmpeg", "brew install whisper-cpp", "ffmpeg-full"},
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
// its folder first on PATH, then runs doctor, and names no other tap.
func TestLibassHintOnMac(t *testing.T) {
	h := libassHint["darwin"]
	for _, want := range []string{"brew install ffmpeg-full", `export PATH="$(brew --prefix ffmpeg-full)/bin:$PATH"`, "trady doctor"} {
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
