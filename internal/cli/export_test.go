package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sgnd/trady/internal/inventory"
	"github.com/sgnd/trady/internal/out"
)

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
	to := filepath.Join(t.TempDir(), "a\nb.srt")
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
	refused("a person's file", "Trady did not make it", "--overwrite")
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
	refused("the recording was removed", "Trady did not make it", "--overwrite")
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
