package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/sgnd/trady/internal/inventory"
	"github.com/sgnd/trady/internal/out"
)

// A run that makes no clip must not say done. With no ffmpeg on PATH the
// moments are kept and every clip is recorded as skipped, but the command
// fails with TOOL_MISSING. PATH points at an empty folder, so the result does
// not depend on what the machine running the test has installed.
func TestProjectRunFailsWithoutFFmpeg(t *testing.T) {
	ctx, p, _ := projectWithSource(t, 600)
	t.Setenv("PATH", t.TempDir())
	outDir := filepath.Join(t.TempDir(), "out")

	code, env := trady(t, cmdProject, "project", "run", "ep1-cuts", "--out", outDir)
	e, _ := env["error"].(map[string]any)
	if code != out.ExitPolicy || e["code"] != "TOOL_MISSING" {
		t.Fatalf("exit %d, error %v: want exit %d TOOL_MISSING", code, e, out.ExitPolicy)
	}

	moments, _ := inventory.ListMoments(ctx, p.ID)
	if len(moments) == 0 {
		t.Error("the moments are kept, want at least one")
	}
	clips, _ := inventory.ListClips(ctx, p.ID)
	if len(clips) != len(moments) {
		t.Fatalf("%d clips for %d moments", len(clips), len(moments))
	}
	for _, c := range clips {
		if c.Status != "skipped" || c.Path != "" {
			t.Errorf("clip %+v: want skipped with no file", c)
		}
	}
	if _, err := os.Stat(outDir); err == nil {
		t.Errorf("%s exists, but no clip was cut", outDir)
	}

	jobs, _ := inventory.ListJobs(ctx)
	if len(jobs) != 1 || jobs[0].Status != "failed" {
		t.Errorf("jobs %+v: want one failed job", jobs)
	}
	got, err := inventory.GetProject(ctx, p.ID)
	if err != nil || got.Status != "failed" {
		t.Errorf("project %+v, %v: want status failed", got, err)
	}
}
