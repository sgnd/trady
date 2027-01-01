package cli

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/sgnd/trady/internal/inventory"
	"github.com/sgnd/trady/internal/out"
)

// lineBreakName is a file name with a line break in the middle, or, on
// Windows, which allows none in a name, with a space there.
func lineBreakName(before, after string) string {
	if runtime.GOOS == "windows" {
		return before + " " + after
	}
	return before + "\n" + after
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestTranscriptExport(t *testing.T) {
	ctx, src := withRecording(t, 600)
	to := filepath.Join(t.TempDir(), "ep1.srt")
	code, env := trady(t, "transcript", "export", "ep1", "--to", to)
	if c, _, _ := errorOf(env); code != out.ExitNotFound || c != codeTranscriptNotFound {
		t.Errorf("without a transcript: exit %d, %v", code, env)
	}
	save := func(segs ...inventory.Segment) {
		t.Helper()
		if _, err := inventory.SaveTranscript(ctx, src.ID, "m", "en", segs); err != nil {
			t.Fatal(err)
		}
	}
	save()
	code, env = trady(t, "transcript", "export", "ep1", "--to", to)
	if c, _, _ := errorOf(env); code != out.ExitNotFound || c != codeTranscriptNotFound {
		t.Errorf("without speech: exit %d, %v", code, env)
	}
	save(inventory.Segment{StartSec: 1.5, EndSec: 4, Text: "Hello\n9 <b>there</b>."}, inventory.Segment{StartSec: 3700.25, EndSec: 3702, Text: "Bye."})
	code, env = trady(t, "transcript", "export", "ep1", "--to", to)
	d := dataOf(env)
	if code != 0 || d["file"] != to || d["format"] != "srt" || d["cue_count"] != 2.0 {
		t.Fatalf("export: exit %d, %v", code, env)
	}
	want := "1\n00:00:01,500 --> 00:00:04,000\nHello 9 bthere/b.\n\n2\n01:01:40,250 --> 01:01:42,000\nBye.\n\n"
	if got := readFile(t, to); got != want {
		t.Errorf("wrote %q, want %q", got, want)
	}
	// it reads back
	if code, env := trady(t, "transcript", "import", "ep1", "--from", to); code != 0 || dataOf(env)["segment_count"] != 1.0 {
		t.Errorf("import of the export (one cue is past the 600 s recording): exit %d, %v", code, env)
	}
	for _, args := range [][]string{{}, {"--to", to + ".vtt"}, {"--to", filepath.Dir(to)}} {
		if code, env := trady(t, append([]string{"transcript", "export", "ep1"}, args...)...); code != out.ExitUsage {
			t.Errorf("%v: exit %d, %v", args, code, env)
		}
	}
	code, env = trady(t, "transcript", "export", "ep1", "--to", filepath.Join(filepath.Dir(to), "no", "ep1.srt"))
	if c, _, _ := errorOf(env); code != out.ExitError || c != codeWriteFailed {
		t.Errorf("no folder: exit %d, %v", code, env)
	}
}

// An export goes over a file only with --overwrite, and only over one that
// is still as Trady wrote it: not a person's file, not one edited since,
// not a link, and not one whose recording left the list.
func TestExportReplacesOnlyTradysFile(t *testing.T) {
	ctx, src := withRecording(t, 600)
	if _, err := inventory.SaveTranscript(ctx, src.ID, "m", "en", []inventory.Segment{{StartSec: 0, EndSec: 2, Text: "one"}}); err != nil {
		t.Fatal(err)
	}
	to := filepath.Join(t.TempDir(), lineBreakName("a", "b.srt"))
	run := func(more ...string) (int, string, string) {
		t.Helper()
		code, env := trady(t, append([]string{"transcript", "export", "ep1", "--to", to}, more...)...)
		_, msg, hint := errorOf(env)
		if strings.Contains(msg, "\n") {
			t.Errorf("the path breaks the line: %q", msg)
		}
		return code, msg, hint
	}
	refused := func(what, wantHint string, more ...string) {
		t.Helper()
		var before string
		if _, err := os.Stat(to); err == nil {
			before = readFile(t, to)
		}
		if code, _, hint := run(more...); code != out.ExitConflict || !strings.Contains(hint, wantHint) {
			t.Errorf("%s: exit %d, hint %q, want %q", what, code, hint, wantHint)
		}
		if before != "" && readFile(t, to) != before {
			t.Errorf("%s: the file changed", what)
		}
	}
	writeFile(t, to, "mine")
	refused("a person's file", "Trady has no record of making it", "--overwrite")
	if err := os.Remove(to); err != nil {
		t.Fatal(err)
	}
	if code, msg, _ := run(); code != 0 {
		t.Fatal(msg)
	}
	refused("no --overwrite", "add --overwrite")
	refused("no --overwrite, dry run", "add --overwrite", "--dry-run")
	if _, err := inventory.SaveTranscript(ctx, src.ID, "m", "en", []inventory.Segment{{StartSec: 0, EndSec: 2, Text: "two"}}); err != nil {
		t.Fatal(err)
	}
	if code, msg, _ := run("--overwrite"); code != 0 || !strings.Contains(readFile(t, to), "two") {
		t.Fatalf("replace: exit %d %s", code, msg)
	}
	mine := strings.Replace(readFile(t, to), "two", "TWO", 1) // the same size
	writeFile(t, to, mine)
	refused("edited since", "it changed since Trady wrote it", "--overwrite")

	writeFile(t, to, strings.Replace(mine, "TWO", "two", 1))
	if err := inventory.RemoveSource(ctx, src.ID); err != nil {
		t.Fatal(err)
	}
	if src, err := inventory.AddSource(ctx, "ep1", src.Path, inventory.Source{DurationSec: 600}); err != nil {
		t.Fatal(err)
	} else if _, err := inventory.SaveTranscript(ctx, src.ID, "m", "en", []inventory.Segment{{StartSec: 0, EndSec: 2, Text: "two"}}); err != nil {
		t.Fatal(err)
	}
	refused("the recording was removed", "Trady has no record of making it", "--overwrite")
}

func TestExportNeverWritesThroughALink(t *testing.T) {
	ctx, src := withRecording(t, 600)
	if _, err := inventory.SaveTranscript(ctx, src.ID, "m", "en", []inventory.Segment{{StartSec: 0, EndSec: 2, Text: "one"}}); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	to, other := filepath.Join(dir, "ep1.srt"), filepath.Join(dir, "other.srt")
	if code, env := trady(t, "transcript", "export", "ep1", "--to", to); code != 0 {
		t.Fatal(env)
	}
	if err := os.Rename(to, other); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, to); err != nil {
		t.Skip(err)
	}
	code, env := trady(t, "transcript", "export", "ep1", "--to", to, "--overwrite")
	if c, _, _ := errorOf(env); code != out.ExitConflict || c != codeFileExists {
		t.Errorf("a link: exit %d, %v", code, env)
	}
	if fi, _ := os.Lstat(to); fi.Mode()&os.ModeSymlink == 0 {
		t.Error("the link was replaced")
	}
}

// fakeFFprobeRate puts an ffprobe on PATH that gives every picture this
// frame rate.
func fakeFFprobeRate(t *testing.T, rate string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell script stand-ins")
	}
	bin := t.TempDir()
	writeFile(t, bin+"/ffprobe", "#!/bin/sh\necho '{\"streams\":[{\"avg_frame_rate\":\""+rate+"\"}]}'\n")
	if err := os.Chmod(bin+"/ffprobe", 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
}

// exportTalk makes the recording "talk", whose file is there, and gives
// its file, a folder to export to, and a call of `moment export talk`.
func exportTalk(t *testing.T) (src inventory.Source, file, dir string, export func(args ...string) (int, map[string]any, string)) {
	t.Helper()
	ctx, _ := withRecording(t, 600)
	file = filepath.Join(t.TempDir(), "talk.mp4")
	writeFile(t, file, "x")
	src, err := inventory.AddSource(ctx, "talk", file, inventory.Source{DurationSec: 600})
	if err != nil {
		t.Fatal(err)
	}
	return src, file, t.TempDir(), func(args ...string) (int, map[string]any, string) {
		t.Helper()
		code, env := trady(t, append([]string{"moment", "export", "talk"}, args...)...)
		c, _, _ := errorOf(env)
		return code, dataOf(env), c
	}
}

func TestMomentExport(t *testing.T) {
	src, file, dir, export := exportTalk(t)
	to := filepath.Join(dir, "talk.CSV")
	if code, _, c := export("--to", to); code != out.ExitNotFound || c != codeMomentNotFound {
		t.Errorf("no moments: exit %d %s", code, c)
	}
	if _, err := inventory.AddMoment(context.Background(), inventory.Moment{SourceID: src.ID, Title: "Scored", StartSec: 5, EndSec: 25, Score: 60}); err != nil {
		t.Fatal(err)
	}
	if code, d, _ := export("--to", to); code != 0 || d["selection"] != "scored" || d["count"] != 1.0 || d["format"] != "csv" || d["frame_rate"] != nil || !strings.Contains(readFile(t, to), "Scored") {
		t.Errorf("csv: exit %d, %v", code, d)
	}
	// with picks, only those, as clip create cuts, in the order of the recording
	pickWindow(t, src, 100, 130)
	pickWindow(t, src, 40, 60)
	if code, _, c := export("--to", to); code != out.ExitConflict || c != codeFileExists {
		t.Errorf("again: exit %d %s", code, c)
	}
	code, d, _ := export("--to", to, "--overwrite")
	body := readFile(t, to)
	if first, second := strings.Index(body, ",40.000,"), strings.Index(body, ",100.000,"); code != 0 || d["selection"] != "picked" || d["count"] != 2.0 ||
		strings.Contains(body, "Scored") || first < 0 || second < first {
		t.Errorf("--overwrite: exit %d, %v\n%s", code, d, body)
	}
	if code, _, c := export("--to", filepath.Join(dir, "talk.xml")); code != out.ExitUsage || c != codeUsage {
		t.Errorf("another ending: exit %d %s", code, c)
	}
	edl := filepath.Join(dir, "talk.edl")
	t.Setenv("PATH", t.TempDir())
	if code, _, c := export("--to", edl); code != out.ExitNotFound || c != codeEngineMissing {
		t.Errorf("no ffprobe: exit %d %s", code, c)
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if code, _, c := export("--to", edl); code != out.ExitNotFound || c != codeFileNotFound {
		t.Errorf("recording gone: exit %d %s", code, c)
	}
	if _, err := os.Lstat(edl); !os.IsNotExist(err) {
		t.Error("a refused export left a file")
	}
}

// An .edl counts at the frame rate ffprobe reads, here a stand-in.
func TestMomentExportEDL(t *testing.T) {
	src, _, dir, export := exportTalk(t)
	pickWindow(t, src, 40, 60)
	fakeFFprobeRate(t, "30000/1001")
	to := filepath.Join(dir, "talk.EDL")
	code, d, _ := export("--to", to)
	if code != 0 || d["format"] != "edl" {
		t.Fatalf("edl: exit %d, %v", code, d)
	}
	if body := readFile(t, to); !strings.Contains(body, "001  AX       B     C        00:00:39:29") || !strings.Contains(body, "* FROM CLIP NAME: talk.mp4") {
		t.Errorf("edl:\n%s", body)
	}
	fakeFFprobeRate(t, "0/0")
	other := filepath.Join(dir, "other.edl")
	if code, _, c := export("--to", other); code != out.ExitUsage || c != codeUsage {
		t.Errorf("no frame rate: exit %d %s", code, c)
	}
	if _, err := os.Lstat(other); !os.IsNotExist(err) {
		t.Error("a refused export left a file")
	}
}

// changingFFprobe puts an ffprobe on PATH that writes mine into the file
// at path before it gives the frame rate, as a person who saves the file
// at that moment would.
func changingFFprobe(t *testing.T, path string) {
	t.Helper()
	fakeFFprobeRate(t, "25/1")
	bin := os.Getenv("PATH")
	writeFile(t, bin+"/ffprobe", "#!/bin/sh\necho mine > \""+path+"\"\necho '{\"streams\":[{\"avg_frame_rate\":\"25/1\"}]}'\n")
}

// A file that changes, or comes to a free path, while ffprobe runs stays.
func TestExportLooksRightBeforeItWrites(t *testing.T) {
	src, _, dir, export := exportTalk(t)
	pickWindow(t, src, 40, 60)
	to := filepath.Join(dir, "talk.edl")
	changingFFprobe(t, to)
	if code, _, c := export("--to", to, "--overwrite"); code != out.ExitConflict || c != codeFileExists || readFile(t, to) != "mine\n" {
		t.Errorf("a file that came: exit %d %s, %q", code, c, readFile(t, to))
	}
	if err := os.Remove(to); err != nil {
		t.Fatal(err)
	}
	fakeFFprobeRate(t, "25/1")
	if code, d, _ := export("--to", to); code != 0 {
		t.Fatal(d)
	}
	changingFFprobe(t, to)
	if code, _, c := export("--to", to, "--overwrite"); code != out.ExitConflict || c != codeFileExists || readFile(t, to) != "mine\n" {
		t.Errorf("a file that changed: exit %d %s, %q", code, c, readFile(t, to))
	}
}

// When the file is written and the store does not take its record, the
// error says that the file is there.
func TestExportSaysWhatItWroteWhenTheStoreFails(t *testing.T) {
	ctx, src := withRecording(t, 600)
	if _, err := inventory.SaveTranscript(ctx, src.ID, "m", "en", []inventory.Segment{{StartSec: 0, EndSec: 2, Text: "one"}}); err != nil {
		t.Fatal(err)
	}
	if err := blockStore(); err != nil {
		t.Fatal(err)
	}
	to := filepath.Join(t.TempDir(), "ep1.srt")
	code, env := trady(t, "transcript", "export", "ep1", "--to", to)
	if _, msg, _ := errorOf(env); code == 0 || !strings.Contains(msg, to+" was written") || !strings.Contains(msg, "could not record it") {
		t.Errorf("exit %d, %v", code, env)
	}
	if !strings.Contains(readFile(t, to), "one") {
		t.Error("the file is not there")
	}
}

// An export into a folder that is not there, or that may not be written,
// fails, and its dry run fails the same way.
func TestExportDryRunChecksTheFolder(t *testing.T) {
	ctx, src := withRecording(t, 600)
	if _, err := inventory.SaveTranscript(ctx, src.ID, "m", "en", []inventory.Segment{{StartSec: 0, EndSec: 2, Text: "one"}}); err != nil {
		t.Fatal(err)
	}
	pickWindow(t, src, 10, 40)
	check := func(dir string) {
		t.Helper()
		for _, args := range [][]string{
			{"transcript", "export", "ep1", "--to", filepath.Join(dir, "ep1.srt")},
			{"moment", "export", "ep1", "--to", filepath.Join(dir, "ep1.csv")},
			{"style", "export", "boxed", "--to", filepath.Join(dir, "boxed.json")},
		} {
			code, env := trady(t, append(args, "--dry-run")...)
			runCode, runEnv := trady(t, args...)
			c, msg, _ := errorOf(env)
			rc, rmsg, _ := errorOf(runEnv)
			if code != out.ExitError || code != runCode || c != codeWriteFailed || c != rc || msg != rmsg || !strings.Contains(msg, dir) {
				t.Errorf("%v: dry run exit %d, %s %q; the run exit %d, %s %q", args, code, c, msg, runCode, rc, rmsg)
			}
		}
	}
	check(filepath.Join(t.TempDir(), "missing"))
	check(lockedFolder(t))
}

// What the system says of a file it may not open or make has the path in
// it: a line break there shows as \n too.
func TestSystemErrorsKeepThePathOnOneLine(t *testing.T) {
	locked := lockedFolder(t) // skips where a folder or file cannot be locked
	withRecording(t, 600)
	body := fakeModel(t)
	dir := filepath.Join(t.TempDir(), "a\nb")
	for _, f := range []string{"chat.txt", "brand.json", "model.bin"} {
		writeFile(t, filepath.Join(dir, f), string(body))
		if err := os.Chmod(filepath.Join(dir, f), 0); err != nil {
			t.Fatal(err)
		}
	}
	check := func(code int, env map[string]any, want string) {
		t.Helper()
		if c, msg, _ := errorOf(env); code == 0 || c != want || strings.Contains(msg, "\n") || !strings.Contains(msg, `a\nb`) {
			t.Errorf("exit %d, %s %q, want %s with the path on one line", code, c, msg, want)
		}
	}
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"moment", "create", "ep1", "--chat", filepath.Join(dir, "chat.txt")}, codeFileNotFound},
		{[]string{"style", "show", filepath.Join(dir, "brand.json")}, codeFileNotFound},
		{[]string{"model", "install", "base", "--from", filepath.Join(dir, "model.bin"), "--dry-run"}, codeFileNotFound},
		{[]string{"model", "install", "base", "--from", filepath.Join(dir, "model.bin")}, codeWriteFailed},
	} {
		code, env := trady(t, c.args...)
		check(code, env, c.want)
	}

	fakeHome(t)
	linked, full := filepath.Join(dir, "linked"), filepath.Join(dir, "full")
	for _, d := range []string{linked, full} {
		if err := os.Mkdir(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(locked, filepath.Join(linked, ".claude")); err != nil {
		t.Fatal(err)
	}
	t.Chdir(linked)
	code, env := runInstall(t, false, "--project")
	check(code, env, codeWriteFailed)
	t.Chdir(full)
	if err := os.Chmod(full, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(full, 0o700) })
	code, env = runInstall(t, false, "--project")
	check(code, env, codeWriteFailed)
}
