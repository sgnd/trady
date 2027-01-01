package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/sgnd/trady/internal/inventory"
	"github.com/sgnd/trady/internal/out"
)

func TestSourceAddNameAndPath(t *testing.T) {
	ctx, _ := withRecording(t, 600)
	t.Setenv("PATH", t.TempDir()) // no ffprobe: the length stays unknown
	dir := t.TempDir()
	a, b := filepath.Join(dir, "talk.mp4"), filepath.Join(dir, "panel.mp4")
	writeFile(t, a, "x")
	writeFile(t, b, "x")

	code, env := trady(t, "source", "add", "ep2", a)
	if code != 0 || dataOf(env)["count"] != 1.0 {
		t.Fatalf("NAME PATH: exit %d %v", code, env)
	}
	if s, err := inventory.GetSource(ctx, "ep2"); err != nil || s.Path != a {
		t.Fatalf("ep2: %+v %v", s, err)
	}
	if code, env := trady(t, "source", "remove", "ep2"); code != 0 {
		t.Fatalf("remove: %v", env)
	}
	// two files: both are paths, each named after its file
	code, env = trady(t, "source", "add", a, b)
	if code != 0 || dataOf(env)["count"] != 2.0 {
		t.Fatalf("PATH PATH: exit %d %v", code, env)
	}
	for _, n := range []string{"talk", "panel"} {
		if _, err := inventory.GetSource(ctx, n); err != nil {
			t.Errorf("%s not added: %v", n, err)
		}
	}
}

// A bad path or a taken name stops the whole command before anything is added.
func TestSourceAddRefuses(t *testing.T) {
	ctx, _ := withRecording(t, 600)
	t.Setenv("PATH", t.TempDir())
	dir := t.TempDir()
	good, other := filepath.Join(dir, "good.mp4"), filepath.Join(t.TempDir(), "other.mp4")
	writeFile(t, good, "x")
	writeFile(t, other, "x")
	cases := []struct {
		name string
		args []string
		exit int
		code string
	}{
		{"nothing", []string{}, out.ExitUsage, codeUsage},
		{"a missing file", []string{"ep2", filepath.Join(dir, "missing.mp4")}, out.ExitNotFound, codeFileNotFound},
		{"a folder", []string{dir}, out.ExitNotFound, codeFileNotFound},
		{"a taken name", []string{"ep1", good}, out.ExitConflict, codeSourceExists},
		{"the first of two paths missing", []string{filepath.Join(dir, "missing.mp4"), good}, out.ExitNotFound, codeFileNotFound},
		{"the first of two files missing, no folder", []string{"missing.MOV", good}, out.ExitNotFound, codeFileNotFound},
		{"two good, one missing", []string{good, other, filepath.Join(dir, "missing.mp4")}, out.ExitNotFound, codeFileNotFound},
		{"the same name twice", []string{good, other, good}, out.ExitConflict, codeSourceExists},
		{"a control character in the name", []string{"a\x1bb", good}, out.ExitUsage, codeUsage},
		{"the old --name flag", []string{good, "--name", "x"}, out.ExitUsage, codeUsage},
	}
	for _, c := range cases {
		code, env := trady(t, append([]string{"source", "add"}, c.args...)...)
		if got, _, _ := errorOf(env); code != c.exit || got != c.code {
			t.Errorf("%s: exit %d, %v", c.name, code, env["error"])
		}
	}
	if all, _ := inventory.ListSources(ctx); len(all) != 1 {
		t.Errorf("a refused add left %d recordings, want 1", len(all))
	}
}

func TestSourceShowAndRemove(t *testing.T) {
	ctx, src := withRecording(t, 600)
	m, _ := inventory.AddMoment(ctx, inventory.Moment{SourceID: src.ID, StartSec: 0, EndSec: 30, Picked: true})
	if _, err := inventory.AddClip(ctx, inventory.Clip{SourceID: src.ID, MomentID: m.ID}); err != nil {
		t.Fatal(err)
	}
	code, env := trady(t, "source", "show", "ep1")
	d := dataOf(env)
	if code != 0 || d["has_transcript"] != false || d["moment_count"] != 1.0 || d["picked_count"] != 1.0 || d["clip_count"] != 1.0 {
		t.Fatalf("show: exit %d %v", code, d)
	}
	if code, env := trady(t, "source", "show", "nope"); code != out.ExitNotFound {
		t.Errorf("show of an unknown name: exit %d %v", code, env)
	} else if c, msg, hint := errorOf(env); c != codeSourceNotFound || msg != `no recording named "nope"` || !strings.Contains(hint, "trady source list") {
		t.Errorf("show of an unknown name: %s %q %q", c, msg, hint)
	}
	if code, _ := trady(t, "source", "remove", "ep1"); code != 0 {
		t.Fatal("remove")
	}
	if ms, _ := inventory.ListMoments(ctx, ""); len(ms) != 0 {
		t.Errorf("moments left after source remove: %+v", ms)
	}
	if code, _ := trady(t, "source", "remove", "ep1"); code != out.ExitNotFound {
		t.Errorf("second remove: exit %d", code)
	}
}

// fakeProbe puts an ffprobe on PATH that reads a .txt file as the streams
// in txt (its "streams" list), or fails on it as ffprobe fails on a file it
// cannot read when txt is "". Any other file has sound only, 12.5 s long.
func fakeProbe(t *testing.T, txt string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell script stand-in")
	}
	bad := "echo 'Invalid data found when processing input' >&2; exit 1"
	if txt != "" {
		bad = "printf '%s' '{\"format\":{},\"streams\":" + txt + "}'"
	}
	body := "#!/bin/sh\neval f=\\${$#}\ncase \"$f\" in\n*.txt) " + bad + " ;;\n" +
		"*) printf '%s' '{\"format\":{\"duration\":\"12.5\"},\"streams\":[{\"codec_type\":\"audio\",\"codec_name\":\"aac\"}]}' ;;\nesac\n"
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "ffprobe"), []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
}

// A file ffprobe cannot read, or one with no sound and no picture (a text
// file), is no recording: source add stops with FILE_UNSUPPORTED, exit 2,
// and adds none of the files it was given, also not the good one before
// it. A file with sound only is a recording.
func TestSourceAddRefusesAFileWithNoSoundOrPicture(t *testing.T) {
	ctx, _ := withRecording(t, 600)
	dir := t.TempDir()
	good, notes := filepath.Join(dir, "talk.mp4"), filepath.Join(dir, "notes.txt")
	writeFile(t, good, "x")
	writeFile(t, notes, "hello")
	for _, c := range []struct{ name, streams string }{
		{"ffprobe cannot read it", ""},
		{"no audio or video stream", `[{"codec_type":"data"}]`},
	} {
		fakeProbe(t, c.streams)
		code, env := trady(t, "source", "add", good, notes)
		got, msg, _ := errorOf(env)
		if code != out.ExitUsage || got != codeFileUnsupported || !strings.Contains(msg, "notes.txt") {
			t.Errorf("%s: exit %d, %v", c.name, code, env["error"])
		}
		if all, _ := inventory.ListSources(ctx); len(all) != 1 {
			t.Errorf("%s: a refused add left %d recordings, want 1", c.name, len(all))
		}
	}
	if code, env := trady(t, "source", "add", "pod", good); code != 0 {
		t.Fatalf("sound only: exit %d, %v", code, env)
	}
	if s, err := inventory.GetSource(ctx, "pod"); err != nil || s.DurationSec != 12.5 || s.ProbeNote != "" {
		t.Errorf("sound only: %+v, %v", s, err)
	}
}

// The store is opened before any file is read, so a made-up passphrase
// for a new store is reported as STORE_PASSPHRASE_INVALID, also for a file
// that is no recording.
func TestSourceAddChecksTheStoreBeforeTheFiles(t *testing.T) {
	withRecording(t, 600)
	t.Setenv("TRADY_HOME", t.TempDir())
	t.Setenv("TRADY_VAULT_PASS", "a-test-passphrase-long-enough")
	fakeProbe(t, "")
	notes := filepath.Join(t.TempDir(), "notes.txt")
	writeFile(t, notes, "hello")
	code, env := trady(t, "source", "add", notes)
	if got, _, _ := errorOf(env); code != out.ExitUsage || got != codeStorePassphraseInvalid {
		t.Errorf("exit %d, %v", code, env["error"])
	}
}

// A file Trady may not open is reported as that, not as a file that is
// no recording: FILE_NOT_FOUND, exit 3, and nothing is added.
func TestSourceAddSaysWhenItMayNotReadTheFile(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("needs a file the test may not read")
	}
	ctx, _ := withRecording(t, 600)
	fakeProbe(t, "")
	locked := filepath.Join(t.TempDir(), "talk.mp4")
	writeFile(t, locked, "x")
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	code, env := trady(t, "source", "add", "talk", locked)
	if got, msg, _ := errorOf(env); code != out.ExitNotFound || got != codeFileNotFound || !strings.Contains(msg, "cannot open") {
		t.Errorf("exit %d, %v", code, env["error"])
	} else if strings.Count(msg, locked) != 1 {
		t.Errorf("the message names the path %d times: %q", strings.Count(msg, locked), msg)
	}
	if all, _ := inventory.ListSources(ctx); len(all) != 1 {
		t.Errorf("%d recordings, want the 1 there before", len(all))
	}
}

// An ffprobe that crashes says nothing of the file: source add reports
// ENGINE_FAILED, not FILE_UNSUPPORTED, and adds nothing.
func TestSourceAddSaysWhenFFprobeCrashes(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script stand-in")
	}
	ctx, _ := withRecording(t, 600)
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "ffprobe"), []byte("#!/bin/sh\nkill -KILL $$\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	good := filepath.Join(t.TempDir(), "talk.mp4")
	writeFile(t, good, "x")
	code, env := trady(t, "source", "add", "talk", good)
	if got, msg, _ := errorOf(env); code != out.ExitError || got != codeEngineFailed || !strings.Contains(msg, "ffprobe stopped") {
		t.Errorf("exit %d, %v", code, env["error"])
	}
	if all, _ := inventory.ListSources(ctx); len(all) != 1 {
		t.Errorf("%d recordings, want the 1 there before", len(all))
	}
}

// A named pipe is no file Trady opens: source add refuses it at once
// with FILE_NOT_FOUND instead of waiting for a writer that never comes.
func TestSourceAddRefusesANamedPipe(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no named pipes in the file system")
	}
	withRecording(t, 600)
	pipe := filepath.Join(t.TempDir(), "talk.mp4")
	if err := exec.Command("mkfifo", pipe).Run(); err != nil {
		t.Skipf("mkfifo: %v", err)
	}
	fakeProbe(t, "")
	done := make(chan struct{})
	var code int
	var env map[string]any
	go func() {
		defer close(done)
		code, env = trady(t, "source", "add", "talk", pipe)
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		// Open the write end so a read blocked on the pipe returns, and
		// wait for the goroutine before failing: it still uses t.
		if w, err := os.OpenFile(pipe, os.O_RDWR, 0); err == nil {
			w.Close()
		}
		<-done
		t.Fatal("source add still waited on the named pipe after 10 s")
	}
	if got, msg, _ := errorOf(env); code != out.ExitNotFound || got != codeFileNotFound || !strings.Contains(msg, "not a regular file") {
		t.Errorf("exit %d, %v", code, env["error"])
	}
}

// An empty path names no file, so it is a usage error, not the current
// folder.
func TestSourceAddRefusesAnEmptyPath(t *testing.T) {
	ctx, _ := withRecording(t, 600)
	for _, args := range [][]string{{"ep2", ""}, {""}} {
		code, env := trady(t, append([]string{"source", "add"}, args...)...)
		if c, msg, _ := errorOf(env); code != out.ExitUsage || c != codeUsage || !strings.Contains(msg, "path is empty") {
			t.Errorf("%q: exit %d, %v", args, code, env["error"])
		}
	}
	if all, _ := inventory.ListSources(ctx); len(all) != 1 {
		t.Errorf("%d recordings, want the 1 there before", len(all))
	}
}

// A length Trady does not know shows as -, not as 0.0, and a line break in
// a path does not split the row.
func TestSourceListShowsAnUnknownLengthAsADash(t *testing.T) {
	got := sourceListData{Count: 2, Sources: []inventory.Source{{Name: "ep1", Path: "/media/a\nb.mp4"}, {Name: "ep2", DurationSec: 12.5, Path: "/media/ep2.mp4"}}}.Text()
	lines := strings.Split(got, "\n")
	if len(lines) != 3 {
		t.Fatalf("%d lines, want 3:\n%s", len(lines), got)
	}
	if f := strings.Fields(lines[1]); len(f) != 3 || f[1] != "-" || f[2] != `/media/a\nb.mp4` {
		t.Errorf("an unknown length: %q", lines[1])
	}
	if f := strings.Fields(lines[2]); len(f) != 3 || f[1] != "12.5" {
		t.Errorf("a known length: %q", lines[2])
	}
}
