package cli

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sgnd/trady/internal/inventory"
	"github.com/sgnd/trady/internal/store"
)

// homeFiles is every file under TRADY_HOME with its bytes, but the locks
// and the runs folder a lock lives in: taking a lock changes nothing.
func homeFiles(t *testing.T) map[string]string {
	t.Helper()
	files := map[string]string{}
	root := os.Getenv("TRADY_HOME")
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || strings.HasSuffix(path, ".lock") {
			return err
		}
		b, err := os.ReadFile(path)
		files[strings.TrimPrefix(path, root)] = string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// Every command that changes something takes --dry-run (spec 7.2): it says
// what it would change, marks the result a dry run, and changes nothing:
// not the store, not a file under TRADY_HOME, not a file elsewhere. One row
// per command; a change command without a row fails the test. An AI agent
// runs each, so a dry run is never blocked.
func TestDryRunChangesNothing(t *testing.T) {
	ctx, src := withRecording(t, 600)
	fakeFFmpegWithLibass(t)
	fakeWhisper(t)
	if _, err := inventory.SaveTranscript(ctx, src.ID, "test", "", []inventory.Segment{{StartSec: 0, EndSec: 30, Text: "Why is this the biggest mistake?"}}); err != nil {
		t.Fatal(err)
	}
	for _, at := range []float64{10, 100, 200, 300} {
		pickWindow(t, src, at, at+20)
	}
	media := filepath.Join(t.TempDir(), "ep2.mp4")
	writeFile(t, media, "x")
	elsewhere := t.TempDir()
	clips := filepath.Join(elsewhere, "clips")
	t.Chdir(elsewhere) // agent skill install --project writes here
	model := filepath.Join(elsewhere, "ggml-base.bin")
	writeFile(t, model, string(fakeModel(t)))
	ms, _ := inventory.ListMoments(ctx, src.ID)
	subs := subtitleFile(t, "ep1.srt", talkSRT)

	rows := []struct {
		args []string
		want string
	}{
		{[]string{"source", "add", "ep2", media}, "would add ep2"},
		{[]string{"source", "remove", "ep1"}, "would remove ep1"},
		{[]string{"transcript", "create", "ep1"}, "in place of the one it has"},
		{[]string{"transcript", "import", "ep1", "--from", subs}, "in place of the one it has"},
		{[]string{"transcript", "export", "ep1", "--to", filepath.Join(elsewhere, "ep1.srt")}, "would write the subtitles of ep1, 1 cue"},
		{[]string{"transcript", "remove", "ep1"}, "would remove the transcript"},
		{[]string{"moment", "create", "ep1"}, "would score"},
		{[]string{"moment", "add", "ep1", "--start", "500", "--end", "530"}, "would pick"},
		{[]string{"moment", "export", "ep1", "--to", filepath.Join(elsewhere, "ep1.csv")}, "would write 4 picked moments of ep1"},
		{[]string{"moment", "remove", "ep1", "--all"}, "would remove 4 moments"},
		{[]string{"moment", "remove", "ep1", ms[0].ID}, "would remove moment"},
		{[]string{"clip", "create", "ep1", "--to", clips}, "would write"},
		{[]string{"engine", "install", "ffmpeg"}, "to install it on"},
		{[]string{"model", "install", "base", "--from", model}, "would copy"},
		{[]string{"agent", "skill", "install", "--project"}, "would create"},
		{[]string{"agent", "mcp", "start"}, "would serve 33 tools over MCP"},
		{[]string{"config", "set", "links", "on"}, "would ask a person at a terminal"},
		{[]string{"style", "export", "boxed", "--to", filepath.Join(elsewhere, "boxed.json")}, "would write the style boxed"},
	}
	covered := map[string]bool{}
	for _, r := range rows {
		cmd, _ := lookup(r.args)
		covered[cmd.Path] = true
		before := homeFiles(t)
		args := append(append([]string{}, r.args...), "--dry-run")
		code, env := trady(t, args...)
		meta, _ := env["meta"].(map[string]any)
		if code != 0 || meta["dry_run"] != true {
			t.Errorf("%v: exit %d, %v", args, code, env)
			continue
		}
		_, text, _ := tradyText(t, args...)
		if !strings.Contains(text, r.want) {
			t.Errorf("%v: the text does not say %q:\n%s", args, r.want, text)
		}
		after := homeFiles(t)
		for name, b := range after {
			if before[name] != b {
				t.Errorf("%v changed %s", args, name)
			}
		}
		for name := range before {
			if _, ok := after[name]; !ok {
				t.Errorf("%v removed %s", args, name)
			}
		}
	}
	for _, path := range []string{clips, filepath.Join(elsewhere, ".claude"), filepath.Join(elsewhere, ".agents"), filepath.Join(elsewhere, "boxed.json"), filepath.Join(elsewhere, "ep1.srt"), filepath.Join(elsewhere, "ep1.csv")} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("a dry run made %s", path)
		}
	}
	if runs, _ := inventory.ListRuns(ctx); len(runs) != 0 {
		t.Errorf("a dry run started a run: %v", runs)
	}
	if _, err := os.Stat(store.Path("models")); !os.IsNotExist(err) {
		t.Errorf("a dry run made the models folder: %v", err)
	}
	for _, c := range commands {
		if _, dry := c.flag("--dry-run"); dry && !covered[c.Path] {
			t.Errorf("%s takes --dry-run and has no row in this test", c.Path)
		}
	}
}
