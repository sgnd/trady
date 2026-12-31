package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/sgnd/trady/internal/out"
)

// A machine with no engine lists each as missing with the command that
// installs it here; engine test names the first missing one, exit 3.
func TestEnginesMissing(t *testing.T) {
	withRecording(t, 600)
	t.Setenv("PATH", t.TempDir())
	code, env := trady(t, "engine", "list")
	rows, _ := dataOf(env)["engines"].([]any)
	if code != 0 || len(rows) != len(engines) || len(engines) != 3 {
		t.Fatalf("engine list: exit %d, %v", code, env)
	}
	for _, r := range rows {
		m := r.(map[string]any)
		if m["found"] != false || m["next"] == "" {
			t.Errorf("engine list row %v: want missing with a next command", m)
		}
	}
	code, env = trady(t, "engine", "test", "ffmpeg")
	if c, _, hint := errorOf(env); code != out.ExitNotFound || c != codeEngineMissing || !strings.Contains(hint, "trady engine install ffmpeg") {
		t.Errorf("engine test: exit %d, %v", code, env)
	}
	code, env = trady(t, "engine", "test", "vlc")
	if c, _, _ := errorOf(env); code != out.ExitUsage || c != codeUsage {
		t.Errorf("engine test of an engine trady does not know: exit %d, %v", code, env)
	}
}

// engine test runs each program once: one that answers works, one that
// fails is ENGINE_FAILED, exit 1.
func TestEngineTest(t *testing.T) {
	withRecording(t, 600)
	if runtime.GOOS == "windows" {
		t.Skip("shell script stand-ins")
	}
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	writeExe := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeExe("ffmpeg", "echo 'ffmpeg version 9.1'\n")
	writeExe("ffprobe", "echo 'ffprobe version 9.1'\n")
	writeExe("whisper-cli", "echo 'usage: whisper-cli [options] file0'\n")
	// without yt-dlp and with links off, engine test of every engine passes
	code, env := trady(t, "engine", "test")
	rows, _ := dataOf(env)["engines"].([]any)
	if code != 0 || len(rows) != 3 || rows[0].(map[string]any)["version"] != "ffmpeg version 9.1" {
		t.Fatalf("engine test: exit %d, %v", code, env)
	}
	if r := rows[2].(map[string]any); r["name"] != "yt-dlp" || r["works"] != false || !strings.Contains(r["note"].(string), "only links need it") {
		t.Errorf("engine test, yt-dlp row: %v", r)
	}
	// named, a missing yt-dlp is ENGINE_MISSING
	code, env = trady(t, "engine", "test", "yt-dlp")
	if c, _, _ := errorOf(env); code != out.ExitNotFound || c != codeEngineMissing {
		t.Errorf("engine test yt-dlp, missing: exit %d, %v", code, env)
	}
	writeExe("yt-dlp", "echo 2026.12.12\n")
	code, env = trady(t, "engine", "test", "yt-dlp")
	rows, _ = dataOf(env)["engines"].([]any)
	if code != 0 || len(rows) != 1 || rows[0].(map[string]any)["version"] != "2026.12.12" {
		t.Errorf("engine test yt-dlp: exit %d, %v", code, env)
	}
	writeExe("yt-dlp", "echo 2026.07.04\n")
	code, env = trady(t, "engine", "test", "yt-dlp")
	if c, _, _ := errorOf(env); code != out.ExitError || c != codeEngineFailed {
		t.Errorf("engine test of a yt-dlp older than the floor: exit %d, %v", code, env)
	}
	writeExe("ffprobe", "exit 1\n")
	code, env = trady(t, "engine", "test", "ffmpeg")
	if c, _, _ := errorOf(env); code != out.ExitError || c != codeEngineFailed {
		t.Errorf("engine test of a broken ffprobe: exit %d, %v", code, env)
	}
}

// engine install changes nothing, so anyone runs it, an agent too: it
// prints the source, the licence and the command for this system.
func TestEngineInstall(t *testing.T) {
	withRecording(t, 600)
	asAgent(t, true)
	code, env := trady(t, "engine", "install", "ffmpeg")
	if d := dataOf(env); code != 0 || d["command"] == "" || d["licence"] == "" {
		t.Errorf("agent: exit %d, %v", code, env)
	}
	code, env = trady(t, "engine", "install", "ffmpeg", "--dry-run")
	if meta, _ := env["meta"].(map[string]any); code != 0 || meta["dry_run"] != true {
		t.Errorf("agent --dry-run: exit %d, %v", code, env)
	}
	asPerson(t)
	code, env = trady(t, "engine", "install", "whisper-cli")
	d := dataOf(env)
	ffmpeg, _ := findEngine("whisper-cli")
	if code != 0 || d["command"] != installCommand(ffmpeg.install, runtime.GOOS) || d["licence"] != "MIT" || d["source"] == "" || d["size"] == "" {
		t.Errorf("person: exit %d, %v", code, env)
	}
	if code, _ := trady(t, "engine", "install", "vlc"); code != out.ExitUsage {
		t.Errorf("an engine trady does not know: exit %d", code)
	}
}

func asPerson(t *testing.T) {
	t.Helper()
	old := isAgent
	isAgent = func() bool { return false }
	t.Cleanup(func() { isAgent = old })
}

// fakeModel makes trady know one small model, so a test can download it
// from a file; it returns its bytes.
func fakeModel(t *testing.T) []byte {
	t.Helper()
	body := []byte("a whisper model, in a test")
	sum := sha256.Sum256(body)
	old := models
	models = []model{{Name: "base", File: "ggml-base.bin", Size: int64(len(body)), SHA256: hex.EncodeToString(sum[:]), Licence: "MIT", Source: modelURL}}
	t.Cleanup(func() { models = old })
	return body
}

// model install --from checks the file against the model's size and
// SHA-256 and copies it in (0600); a wrong file is refused and nothing is
// copied; a file already there is replaced only with --overwrite.
func TestModelInstallFrom(t *testing.T) {
	withRecording(t, 600)
	body := fakeModel(t)
	asPerson(t)
	dir := t.TempDir()
	good, bad, short := filepath.Join(dir, "good.bin"), filepath.Join(dir, "bad.bin"), filepath.Join(dir, "short.bin")
	writeFile(t, good, string(body))
	writeFile(t, bad, strings.Repeat("x", len(body)))
	writeFile(t, short, "x")
	target := filepath.Join(os.Getenv("TRADY_HOME"), "models", "ggml-base.bin")

	for _, from := range []string{bad, short} {
		code, env := trady(t, "model", "install", "base", "--from", from)
		if c, _, _ := errorOf(env); code != out.ExitError || c != codeModelChecksumMismatch {
			t.Errorf("%s: exit %d, %v", from, code, env)
		}
		if _, err := os.Stat(target); !os.IsNotExist(err) {
			t.Fatalf("a wrong file was copied: %v", err)
		}
	}
	if code, env := trady(t, "model", "install", "base", "--from", filepath.Join(dir, "none.bin")); code != out.ExitNotFound {
		t.Errorf("a missing file: exit %d, %v", code, env)
	}
	if code, env := trady(t, "model", "install", "base", "--from", good, "--dry-run"); code != 0 {
		t.Fatalf("--dry-run: exit %d, %v", code, env)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("--dry-run copied the file: %v", err)
	}
	if code, env := trady(t, "model", "install", "base", "--from", good); code != 0 || dataOf(env)["action"] != "copied" {
		t.Fatalf("install: exit %d, %v", code, env)
	}
	if b, err := os.ReadFile(target); err != nil || string(b) != string(body) {
		t.Fatalf("the copy: %q %v", b, err)
	}
	if fi, _ := os.Stat(target); runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v, want 0600", fi.Mode().Perm())
	}
	if code, env := trady(t, "model", "install", "base", "--from", good); code != 0 || dataOf(env)["action"] != "unchanged" {
		t.Errorf("again: exit %d, %v", code, env)
	}
	if code, env := trady(t, "model", "test", "base"); code != 0 {
		t.Errorf("model test after install: exit %d, %v", code, env)
	}

	writeFile(t, target, strings.Repeat("y", len(body))) // a broken model
	code, env := trady(t, "model", "test")
	if c, _, _ := errorOf(env); code != out.ExitError || c != codeModelChecksumMismatch {
		t.Errorf("model test of a broken model: exit %d, %v", code, env)
	}
	code, env = trady(t, "model", "install", "base", "--from", good)
	if c, _, _ := errorOf(env); code != out.ExitConflict || c != codeFileExists {
		t.Errorf("over a broken model without --overwrite: exit %d, %v", code, env)
	}
	if code, env := trady(t, "model", "install", "base", "--from", good, "--overwrite"); code != 0 || dataOf(env)["action"] != "replaced" {
		t.Errorf("--overwrite: exit %d, %v", code, env)
	}
}

// model install --from a folder says it is a folder and copies nothing; a
// link to the model file is followed and the file copied.
func TestModelInstallFromAFolderOrALink(t *testing.T) {
	withRecording(t, 600)
	body := fakeModel(t)
	asPerson(t)
	dir := t.TempDir()
	good, link := filepath.Join(dir, "good.bin"), filepath.Join(dir, "link.bin")
	writeFile(t, good, string(body))
	if err := os.Symlink(good, link); err != nil {
		t.Skipf("no links here: %v", err)
	}
	target := filepath.Join(os.Getenv("TRADY_HOME"), "models", "ggml-base.bin")
	for _, tc := range []struct {
		name, from string
		code       int
		errCode    string
		message    string
	}{
		{"a folder", dir, out.ExitNotFound, codeFileNotFound, "is a folder"},
		{"a link to the model file", link, 0, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, env := trady(t, "model", "install", "base", "--from", tc.from)
			c, msg, _ := errorOf(env)
			if code != tc.code || c != tc.errCode || !strings.Contains(msg, tc.message) {
				t.Fatalf("exit %d, %v: want exit %d %s %q", code, env, tc.code, tc.errCode, tc.message)
			}
			b, err := os.ReadFile(target)
			if tc.code != 0 && !os.IsNotExist(err) {
				t.Errorf("something was copied: %v", err)
			}
			if tc.code == 0 && string(b) != string(body) {
				t.Errorf("the copy: %d bytes, %v", len(b), err)
			}
		})
	}
}

// model install without --from says where the model comes from, its size,
// checksum and licence, and the commands that get it, to anyone: an agent
// gets the same steps as a person.
func TestModelInstallSaysHow(t *testing.T) {
	withRecording(t, 600)
	asAgent(t, true)
	if code, agentEnv := trady(t, "model", "install", "base"); code != 0 {
		t.Errorf("agent: exit %d, %v", code, agentEnv)
	}
	_, agentEnv := trady(t, "model", "install", "base")
	asPerson(t)
	code, env := trady(t, "model", "install", "base")
	if a, p := dataOf(agentEnv)["commands"], dataOf(env)["commands"]; !reflect.DeepEqual(a, p) {
		t.Errorf("agent steps %v, person steps %v", a, p)
	}
	d := dataOf(env)
	cmds, _ := d["commands"].([]any)
	if code != 0 || d["sha256"] != models[0].SHA256 || d["size"] != float64(models[0].Size) || len(cmds) != 2 {
		t.Errorf("exit %d, %v", code, env)
	}
	if code, _ := trady(t, "model", "install", "tiny"); code != out.ExitUsage {
		t.Errorf("a model trady does not know: exit %d", code)
	}
}

// model list and doctor show a missing model with the commands that get
// it, and a found one without.
func TestModelListAndDoctor(t *testing.T) {
	withRecording(t, 600)
	body := fakeModel(t)
	t.Setenv("TRADY_WHISPER_MODEL", "")
	_, env := trady(t, "model", "list")
	rows, _ := dataOf(env)["models"].([]any)
	if len(rows) != 1 || rows[0].(map[string]any)["found"] != false || rows[0].(map[string]any)["next"] == nil {
		t.Fatalf("model list: %v", env)
	}
	_, env = trady(t, "doctor")
	if next, _ := dataOf(env)["next"].([]any); !strings.Contains(stringsOf(next), "trady model install base --from ggml-base.bin") {
		t.Errorf("doctor next: %v", env)
	}
	code, env := trady(t, "model", "test")
	if c, _, _ := errorOf(env); code != out.ExitNotFound || c != codeModelMissing {
		t.Errorf("model test with none: exit %d, %v", code, env)
	}
	writeFile(t, filepath.Join(os.Getenv("TRADY_HOME"), "models", "ggml-base.bin"), string(body))
	_, env = trady(t, "model", "list")
	if rows, _ := dataOf(env)["models"].([]any); rows[0].(map[string]any)["found"] != true {
		t.Errorf("model list with the model: %v", env)
	}
	_, env = trady(t, "doctor")
	if models, _ := dataOf(env)["models"].([]any); len(models) != 1 || models[0].(map[string]any)["found"] != true {
		t.Errorf("doctor models: %v", env)
	}
}

func stringsOf(list []any) string {
	var b strings.Builder
	for _, v := range list {
		if m, ok := v.(map[string]any); ok {
			b.WriteString(m["command"].(string) + "\n")
		}
	}
	return b.String()
}

// engine test runs ffmpeg and ffprobe without the passphrase in their
// environment.
func TestEngineTestGetsNoPassphrase(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script stand-ins")
	}
	t.Setenv("TRADY_HOME", t.TempDir())
	t.Setenv("TRADY_VAULT_PASS", "pass-marker")
	t.Setenv("TRADY_TEST_KEEP", "kept")
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	envFile := filepath.Join(t.TempDir(), "env")
	for name, line := range map[string]string{"ffmpeg": "ffmpeg version 9.1", "ffprobe": "ffprobe version 9.1"} {
		body := "#!/bin/sh\nexport -p >> '" + envFile + "'\necho '" + line + "'\n"
		if err := os.WriteFile(filepath.Join(bin, name), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if code, env := trady(t, "engine", "test", "ffmpeg"); code != 0 {
		t.Fatalf("engine test: exit %d, %v", code, env)
	}
	got, err := os.ReadFile(envFile)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(got), "TRADY_TEST_KEEP"); n != 2 {
		t.Errorf("ffmpeg and ffprobe ran with trady's environment %d times, want 2", n)
	}
	if strings.Contains(string(got), "pass-marker") {
		t.Error("the passphrase reached ffmpeg or ffprobe")
	}
}

// The note of an ffmpeg without libass names the heading too: it is
// burned in with libass like the captions, so it is missing as well.
func TestLibassNoteNamesHeadings(t *testing.T) {
	if !strings.Contains(libassNote, "captions and headings are not burned into clips") {
		t.Errorf("libass note %q", libassNote)
	}
}

// Trady knows small and medium by the size and SHA-256 their publisher
// gives, written out here from its page, not from the table under test.
func TestLargerModelsAreKnown(t *testing.T) {
	withRecording(t, 600)
	for name, want := range map[string]struct {
		size float64
		sum  string
	}{
		"small":  {487601967, "1be3a9b2063867b937e64e2ec7483364a79917e157fa98c5d94b5c1fffea987b"},
		"medium": {1533763059, "6c14d5adee5f86394037b4e4e8b59f1673b6cee10e3cf0b11bbdbee79c156208"},
	} {
		code, env := trady(t, "model", "install", name)
		d := dataOf(env)
		if code != 0 || d["size"] != want.size || d["sha256"] != want.sum || d["file"] != "ggml-"+name+".bin" ||
			!strings.HasSuffix(d["source"].(string), "/resolve/main/ggml-"+name+".bin") || !strings.Contains(d["note"].(string), "TRADY_WHISPER_MODEL") {
			t.Errorf("model install %s: exit %d, %v", name, code, env)
		}
	}
}

// A larger model is a choice: missing, it is in `model list` alone, and
// `model test` and doctor ask for none. Copied in, it is found and tested,
// and a transcript uses it once TRADY_WHISPER_MODEL names it; until then
// doctor still says that base is missing.
func TestALargerModelIsAChoice(t *testing.T) {
	withRecording(t, 600)
	body := fakeModel(t)
	small := models[0]
	small.Name, small.File = "small", "ggml-small.bin"
	models = append(models, small) // fakeModel puts the table back
	t.Setenv("TRADY_WHISPER_MODEL", "")
	names := func(list any) string {
		var b strings.Builder
		rows, _ := list.([]any)
		for _, r := range rows {
			m := r.(map[string]any)
			b.WriteString(m["name"].(string) + " ")
		}
		return b.String()
	}
	dir := filepath.Join(os.Getenv("TRADY_HOME"), "models")
	base, target := filepath.Join(dir, "ggml-base.bin"), filepath.Join(dir, "ggml-small.bin")

	if _, env := trady(t, "model", "list"); names(dataOf(env)["models"]) != "base small " {
		t.Errorf("model list: %v", env)
	}
	if _, env := trady(t, "doctor"); names(dataOf(env)["models"]) != "base " {
		t.Errorf("doctor names a model nobody asked for: %v", env)
	}
	from := filepath.Join(t.TempDir(), "download.bin")
	writeFile(t, from, string(body))
	code, env := trady(t, "model", "install", "small", "--from", from)
	if note, _ := dataOf(env)["note"].(string); code != 0 || !strings.Contains(note, "TRADY_WHISPER_MODEL to "+shellQuote(target)) {
		t.Fatalf("model install small: exit %d, %v", code, env)
	}
	_, env = trady(t, "doctor")
	if next, _ := dataOf(env)["next"].([]any); names(dataOf(env)["models"]) != "base small " || !strings.Contains(stringsOf(next), "trady model install base --from") {
		t.Errorf("doctor with small there, not used, and no base: %v", env)
	}
	writeFile(t, base, string(body))
	if code, env := trady(t, "model", "test"); code != 0 || names(dataOf(env)["models"]) != "base small " {
		t.Errorf("model test: exit %d, %v", code, env)
	}

	t.Setenv("TRADY_WHISPER_MODEL", target)
	_, env = trady(t, "model", "list")
	rows, _ := dataOf(env)["models"].([]any)
	if names(rows) != "base small " || !strings.Contains(rows[0].(map[string]any)["note"].(string), "in its place") ||
		!strings.Contains(rows[1].(map[string]any)["note"].(string), "a transcript uses it") {
		t.Errorf("model list with small in use: %v", env)
	}
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	_, env = trady(t, "doctor")
	if next, _ := dataOf(env)["next"].([]any); !strings.Contains(stringsOf(next), "trady model install small --from") {
		t.Errorf("doctor with the model in use gone: %v", env)
	}
}

// The help of `trady model` and the answer to a model Trady does not know
// say how to use a larger model and how a transcript picks its model:
// Trady promised larger models and named the variable in one doc only.
func TestModelHelpShowsALargerModel(t *testing.T) {
	_, help, _ := tradyText(t, "model", "--help")
	flat := strings.Join(strings.Fields(help), " ")
	for _, w := range []string{"uses the file TRADY_WHISPER_MODEL names when it is set, else base", "`trady model install small`", "medium", "set TRADY_WHISPER_MODEL to the path it was copied to"} {
		if !strings.Contains(flat, w) {
			t.Errorf("model --help lacks %q:\n%s", w, help)
		}
	}
	code, env := trady(t, "model", "install", "tiny")
	if _, msg, hint := errorOf(env); code != out.ExitUsage || !strings.Contains(msg, `no model "tiny"`) || !strings.Contains(hint, "set TRADY_WHISPER_MODEL to the path") {
		t.Errorf("exit %d, %v", code, env["error"])
	}
}
