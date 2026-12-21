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
// fails with ENGINE_MISSING, exit 3 (komando's exit for a missing program,
// not its safety exit 6). PATH points at an empty folder, so the result does
// not depend on what the machine running the test has installed.
func TestClipCreateFailsWithoutFFmpeg(t *testing.T) {
	ctx, p := withRecording(t, 600)
	t.Setenv("PATH", t.TempDir())
	outDir := filepath.Join(t.TempDir(), "out")

	code, env := trady(t, "clip", "create", "ep1", "--to", outDir)
	e, _ := env["error"].(map[string]any)
	if code != out.ExitNotFound || e["code"] != codeEngineMissing || !strings.Contains(e["hint"].(string), "trady clip create ep1") {
		t.Fatalf("exit %d, error %v: want exit %d ENGINE_MISSING", code, e, out.ExitNotFound)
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
	if len(jobs) != 1 || jobs[0].Status != "failed" || jobs[0].SourceID != p.ID {
		t.Errorf("jobs %+v: want one failed run of ep1", jobs)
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

func pickWindow(t *testing.T, p inventory.Source, start, end float64) {
	t.Helper()
	m := inventory.Moment{SourceID: p.ID, Title: "pick", Category: "picked", Score: 100, StartSec: start, EndSec: end, Picked: true}
	if _, err := inventory.AddMoment(t.Context(), m); err != nil {
		t.Fatal(err)
	}
}

// A moment over silence has no caption text, so a machine that can burn
// captions says nothing about libass for it: no note on the clip, none in the
// result. The moment with speech is burned and has no note either.
func TestClipCreateSilentMomentGetsNoLibassNote(t *testing.T) {
	ctx, src := withRecording(t, 600)
	p := src
	fakeFFmpegWithLibass(t)
	segs := []inventory.Segment{{StartSec: 10, EndSec: 14, Text: "Hello there friend", Words: []inventory.Word{
		{Text: "Hello", StartSec: 10, EndSec: 11}, {Text: "there", StartSec: 11, EndSec: 12}, {Text: "friend.", StartSec: 12, EndSec: 14}}}}
	if _, err := inventory.SaveTranscript(ctx, src.ID, "test", segs); err != nil {
		t.Fatal(err)
	}
	pickWindow(t, p, 5, 40)    // speech
	pickWindow(t, p, 100, 130) // silence

	code, env := trady(t, "clip", "create", "ep1", "--to", filepath.Join(t.TempDir(), "out"))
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
// run says partial.
func TestClipCreatePartial(t *testing.T) {
	ctx, p := withRecording(t, 600)
	fakeFFmpegWithLibass(t)
	t.Setenv("FAKE_FAIL_START", "100.000")
	pickWindow(t, p, 10, 40)
	pickWindow(t, p, 100, 130)
	pickWindow(t, p, 200, 230)

	code, env := trady(t, "clip", "create", "ep1", "--to", filepath.Join(t.TempDir(), "out"))
	e, _ := env["error"].(map[string]any)
	if code != out.ExitError || e["code"] != codeRenderFailed {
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
		t.Errorf("jobs %+v: want one partial run", jobs)
	}
	code, env = trady(t, "status")
	runs, _ := dataOf(env)["runs"].([]any)
	if code != 0 || len(runs) != 1 || runs[0].(map[string]any)["source"] != "ep1" || runs[0].(map[string]any)["status"] != "partial" {
		t.Errorf("status: exit %d, %v", code, env)
	}
}

// A second run cuts the moments the first one saved, so a moment taken
// out with `moment remove` stays out; it replaces the clips.
func TestClipCreateKeepsSavedMoments(t *testing.T) {
	ctx, src := withRecording(t, 600)
	fakeFFmpegWithLibass(t)
	to := filepath.Join(t.TempDir(), "out")
	if code, env := trady(t, "clip", "create", "ep1", "--to", to); code != 0 {
		t.Fatalf("first run: exit %d %v", code, env)
	}
	ms, _ := inventory.ListMoments(ctx, src.ID)
	if len(ms) < 2 {
		t.Fatalf("%d moments, want at least 2", len(ms))
	}
	if code, _ := trady(t, "moment", "remove", "ep1", ms[0].ID); code != 0 {
		t.Fatal("moment remove")
	}
	if code, env := trady(t, "clip", "create", "ep1", "--to", to); code != 0 || dataOf(env)["moment_count"] != float64(len(ms)-1) {
		t.Fatalf("second run: exit %d %v", code, env)
	}
	if cs, _ := inventory.ListClips(ctx, src.ID); len(cs) != len(ms)-1 {
		t.Errorf("%d clips after the second run, want %d", len(cs), len(ms)-1)
	}
}
