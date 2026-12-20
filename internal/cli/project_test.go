package cli

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/sgnd/trady/internal/inventory"
	"github.com/sgnd/trady/internal/media"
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

// fakeFFmpegWithLibass puts an ffmpeg on PATH that has the ass and subtitles
// filters and writes an empty file as every clip. When FAKE_FAIL_START is set
// it fails, as a bad cut would, for the cut that starts at that time.
func fakeFFmpegWithLibass(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell script stand-in")
	}
	bin := t.TempDir()
	script := "#!/bin/sh\n" +
		"if [ \"$1\" = -hide_banner ] && [ \"$2\" = -filters ]; then printf ' ... ass               V->V       Render ASS subtitles\\n ... subtitles         V->V       Render text subtitles\\n'; exit 0; fi\n" +
		"for a in \"$@\"; do [ -n \"$FAKE_FAIL_START\" ] && [ \"$a\" = \"$FAKE_FAIL_START\" ] && { echo 'cut failed' >&2; exit 1; }; done\n" +
		"eval last=\\${$#}; : > \"$last\"\n"
	for name, body := range map[string]string{"ffmpeg": script, "ffprobe": "#!/bin/sh\n"} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func pickWindow(t *testing.T, p inventory.Project, start, end float64) {
	t.Helper()
	m := inventory.Moment{ProjectID: p.ID, Title: "pick", Category: "picked", Score: 100, StartSec: start, EndSec: end, Picked: true}
	if _, err := inventory.AddMoment(t.Context(), m); err != nil {
		t.Fatal(err)
	}
}

// A moment over silence has no caption text, so a machine that can burn
// captions says nothing about libass for it: no note on the clip, none in the
// result. The moment with speech is burned and has no note either.
func TestProjectRunSilentMomentGetsNoLibassNote(t *testing.T) {
	ctx, p, src := projectWithSource(t, 600)
	fakeFFmpegWithLibass(t)
	segs := []inventory.Segment{{StartSec: 10, EndSec: 14, Text: "Hello there friend", Words: []inventory.Word{
		{Text: "Hello", StartSec: 10, EndSec: 11}, {Text: "there", StartSec: 11, EndSec: 12}, {Text: "friend.", StartSec: 12, EndSec: 14}}}}
	if _, err := inventory.SaveTranscript(ctx, src.ID, "test", segs); err != nil {
		t.Fatal(err)
	}
	pickWindow(t, p, 5, 40)    // speech
	pickWindow(t, p, 100, 130) // silence

	code, env := trady(t, cmdProject, "project", "run", "ep1-cuts", "--out", filepath.Join(t.TempDir(), "out"))
	if code != 0 {
		t.Fatalf("exit %d: %v", code, env)
	}
	clips, _ := inventory.ListClips(ctx, p.ID)
	if len(clips) != 2 {
		t.Fatalf("%d clips, want 2", len(clips))
	}
	for _, c := range clips {
		if c.Status != "rendered" || c.Note != "" {
			t.Errorf("clip %+v: want rendered with no note", c)
		}
	}
	data, _ := env["data"].(map[string]any)
	if s, _ := data["captions"].(string); strings.Contains(s, "libass") {
		t.Errorf("captions note mentions libass on a machine that has it: %q", s)
	}
}

func TestNoLibassNote(t *testing.T) {
	const srt = "1\n00:00:00,000 --> 00:00:01,000\nline\n\n"
	cases := []struct {
		name   string
		caps   media.Captions
		burned bool
		want   string
	}{
		{"no caption text", media.Captions{}, false, ""},
		{"burned in", media.Captions{ASS: "[Script Info]\n", SRT: srt}, true, ""},
		{"text, not burned", media.Captions{ASS: "[Script Info]\n", SRT: srt}, false,
			"captions not burned in (this ffmpeg has no libass); saved as /out/a.srt"},
		{"line captions, not burned", media.Captions{SRT: srt}, false,
			"captions not burned in (this ffmpeg has no libass); saved as /out/a.srt"},
		{"no .srt was written", media.Captions{ASS: "[Script Info]\n"}, false,
			"captions not burned in (this ffmpeg has no libass)"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := noLibassNote(c.caps, c.burned, "/out/a.mp4"); got != c.want {
				t.Errorf("note %q, want %q", got, c.want)
			}
		})
	}
}

// One clip of three fails to cut: the run is partial, not done and not
// failed. It exits 1 with RENDER_FAILED, the two good clips are kept, and the
// job and the project say partial.
func TestProjectRunPartial(t *testing.T) {
	ctx, p, _ := projectWithSource(t, 600)
	fakeFFmpegWithLibass(t)
	t.Setenv("FAKE_FAIL_START", "100.000")
	pickWindow(t, p, 10, 40)
	pickWindow(t, p, 100, 130)
	pickWindow(t, p, 200, 230)

	code, env := trady(t, cmdProject, "project", "run", "ep1-cuts", "--out", filepath.Join(t.TempDir(), "out"))
	e, _ := env["error"].(map[string]any)
	if code != out.ExitError || e["code"] != "RENDER_FAILED" {
		t.Fatalf("exit %d, error %v: want exit %d RENDER_FAILED", code, e, out.ExitError)
	}
	if msg, _ := e["message"].(string); !strings.Contains(msg, "2 of 3 clips rendered") {
		t.Errorf("message %q: want %q", msg, "2 of 3 clips rendered")
	}

	clips, _ := inventory.ListClips(ctx, p.ID)
	got := map[string]int{}
	for _, c := range clips {
		got[c.Status]++
	}
	if got["rendered"] != 2 || got["failed"] != 1 || len(clips) != 3 {
		t.Errorf("clip statuses %v, want 2 rendered and 1 failed", got)
	}
	jobs, _ := inventory.ListJobs(ctx)
	if len(jobs) != 1 || jobs[0].Status != "partial" {
		t.Errorf("jobs %+v: want one partial job", jobs)
	}
	if gp, err := inventory.GetProject(ctx, p.ID); err != nil || gp.Status != "partial" {
		t.Errorf("project %+v, %v: want status partial", gp, err)
	}
}
