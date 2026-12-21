package cli

import (
	"path/filepath"
	"strings"
	"testing"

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
