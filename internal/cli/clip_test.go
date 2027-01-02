package cli

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/sgnd/trady/internal/inventory"
	"github.com/sgnd/trady/internal/media"
	"github.com/sgnd/trady/internal/out"
	"github.com/sgnd/trady/internal/run"
)

// Without ffmpeg no clip can be cut, so clip create fails before it starts
// a run: ENGINE_MISSING, exit 3 (komando's exit for a missing program, not
// its safety exit 6), with the command that shows how to install it.
// Nothing is recorded. PATH points at an empty folder, so the result does
// not depend on what the machine running the test has installed.
func TestClipCreateFailsWithoutFFmpeg(t *testing.T) {
	ctx, p := withRecording(t, 600)
	t.Setenv("PATH", t.TempDir())
	code, env := trady(t, "clip", "create", "ep1", "--to", filepath.Join(t.TempDir(), "out"))
	c, _, hint := errorOf(env)
	if code != out.ExitNotFound || c != codeEngineMissing || !strings.Contains(hint, "trady engine install ffmpeg") || !strings.Contains(hint, "trady clip create ep1") {
		t.Fatalf("exit %d, %v: want exit %d ENGINE_MISSING", code, env, out.ExitNotFound)
	}
	moments, _ := inventory.ListMoments(ctx, p.ID)
	runs, _ := inventory.ListRuns(ctx)
	if len(moments) != 0 || len(runs) != 0 {
		t.Errorf("moments %v, runs %v: want none", moments, runs)
	}
}

// fakeFFmpegWithLibass puts an ffmpeg on PATH that has the ass and subtitles
// filters and writes an empty file as every clip. When FAKE_FAIL_START is set
// it fails, as a bad cut would, for the cut that starts at that time. When
// FAKE_HANG_START is set it writes a part of that cut and goes on for a minute. When
// FAKE_ARGS is set it writes its arguments there, one a line, and the word
// captions it was given beside them (FAKE_ARGS.ass). When FAKE_SILENCES is
// set it prints that as what silencedetect found.
func fakeFFmpegWithLibass(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell script stand-in")
	}
	bin := t.TempDir()
	script := "#!/bin/sh\n" +
		"if [ \"$1\" = -version ]; then echo 'ffmpeg version fake'; exit 0; fi\n" +
		"if [ \"$1\" = -hide_banner ] && [ \"$2\" = -filters ]; then [ -n \"$FAKE_NO_ASS\" ] || printf ' ... ass               V->V       Render ASS subtitles\\n ... subtitles         V->V       Render text subtitles\\n'; exit 0; fi\n" +
		"case \"$*\" in *framecrc*) exit 0;; esac\n" + // Cut's look at where the sound begins
		"[ -n \"$FAKE_ARGS\" ] && { : > \"$FAKE_ARGS\"; for a in \"$@\"; do printf '%s\\n' \"$a\" >> \"$FAKE_ARGS\"; done; [ -f captions.ass ] && cp captions.ass \"$FAKE_ARGS.ass\"; [ -f heading.ass ] && cp heading.ass \"$FAKE_ARGS.heading.ass\"; }\n" +
		"case \"$*\" in *silencedetect*) [ -z \"$FAKE_SILENCES\" ] || { printf '%s\\n' \"$FAKE_SILENCES\" >&2; exit 0; } ;; esac\n" +
		"for a in \"$@\"; do [ -n \"$FAKE_FAIL_START\" ] && [ \"$a\" = \"$FAKE_FAIL_START\" ] && { echo 'cut failed' >&2; exit 1; }; done\n" +
		"eval last=\\${$#}\n" +
		"for a in \"$@\"; do [ -n \"$FAKE_HANG_START\" ] && [ \"$a\" = \"$FAKE_HANG_START\" ] && { echo part > \"$last\"; exec sleep 60; }; done\n" +
		"[ \"$last\" = - ] || : > \"$last\"\n"
	for name, body := range map[string]string{"ffmpeg": script, "ffprobe": "#!/bin/sh\necho 'ffprobe version fake'\n"} {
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
	if _, err := inventory.SaveTranscript(ctx, src.ID, "test", "", segs); err != nil {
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

func TestSRTNote(t *testing.T) {
	const srt = "1\n00:00:00,000 --> 00:00:01,000\nline\n\n"
	cases := []struct {
		name string
		caps media.Captions
		res  media.CutResult
		want string
	}{
		{"no caption text", media.Captions{Burn: true}, media.CutResult{}, ""},
		{"burned in", media.Captions{ASS: "[Script Info]\n", SRT: srt, Burn: true}, media.CutResult{Burned: true}, ""},
		{"text, not burned", media.Captions{ASS: "[Script Info]\n", SRT: srt, Burn: true}, media.CutResult{SRT: "/out/a.srt"},
			"captions not burned in (this ffmpeg has no libass); saved as /out/a.srt"},
		{"no .srt was written", media.Captions{ASS: "[Script Info]\n", Burn: true}, media.CutResult{},
			"captions not burned in (this ffmpeg has no libass)"},
		{"saved as asked", media.Captions{SRT: srt}, media.CutResult{SRT: "/out/a.srt"}, "captions saved; saved as /out/a.srt"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := srtNote(c.caps, c.res); got != c.want {
				t.Errorf("note %q, want %q", got, c.want)
			}
		})
	}
}

// clip create never writes over a file trady did not make, also with
// --overwrite, and over one it made only with --overwrite. A refused run
// cuts nothing.
func TestClipCreateOverwrite(t *testing.T) {
	ctx, src := withRecording(t, 600)
	fakeFFmpegWithLibass(t)
	pickWindow(t, src, 10, 40)
	to := filepath.Join(t.TempDir(), "out")
	ms, _ := inventory.ListMoments(ctx, src.ID)
	clip := filepath.Join(to, shortID(ms[0].ID)+".mp4")

	writeFile(t, clip, "a person's own file")
	for _, args := range [][]string{{"clip", "create", "ep1", "--to", to}, {"clip", "create", "ep1", "--to", to, "--overwrite"}} {
		code, env := trady(t, args...)
		if c, _, hint := errorOf(env); code != out.ExitConflict || c != codeFileExists || !strings.Contains(hint, "never replaces it") {
			t.Fatalf("%v over a file trady did not make: exit %d, %v", args, code, env)
		}
	}
	if b, _ := os.ReadFile(clip); string(b) != "a person's own file" {
		t.Fatal("the person's file was written over")
	}
	if runs, _ := inventory.ListRuns(ctx); len(runs) != 0 {
		t.Errorf("a refused clip create started a run: %v", runs)
	}

	if err := os.Remove(clip); err != nil {
		t.Fatal(err)
	}
	if code, env := trady(t, "clip", "create", "ep1", "--to", to); code != 0 {
		t.Fatalf("first run: exit %d, %v", code, env)
	}
	code, env := trady(t, "clip", "create", "ep1", "--to", to)
	if c, _, hint := errorOf(env); code != out.ExitConflict || c != codeFileExists || !strings.Contains(hint, "--overwrite") {
		t.Fatalf("again without --overwrite: exit %d, %v", code, env)
	}
	if code, env := trady(t, "clip", "create", "ep1", "--to", to, "--overwrite"); code != 0 {
		t.Fatalf("again with --overwrite: exit %d, %v", code, env)
	}
}

// cancelAt is a run log that cancels its run once a line holds mark, as a
// --stop would at that point.
type cancelAt struct {
	text   strings.Builder
	mark   string
	cancel func()
}

func (c *cancelAt) Write(p []byte) (int, error) {
	c.text.Write(p)
	if strings.Contains(c.text.String(), c.mark) {
		c.cancel()
	}
	return len(p), nil
}

// A run with --overwrite that was stopped after one cut, or that had a cut
// fail, leaves files that trady made; the next run with --overwrite
// replaces them all, and its clip records name every file.
func TestClipCreateOverwriteAfterAnUnfinishedRun(t *testing.T) {
	for _, tc := range []struct {
		name string
		run2 func(t *testing.T, src inventory.Source, to string)
	}{
		{"stopped after one cut", func(t *testing.T, src inventory.Source, to string) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			log := &runLog{w: &cancelAt{mark: "clip 1: ", cancel: cancel}}
			flags := map[string]string{"--to": to, "--style": media.DefaultStyle.Name, "--captions": captionsBurn, "--overwrite": "true"}
			if res := clipWork(ctx, src, flags, log); res.data == nil || res.data.(clipCreateData).Rendered != 1 {
				t.Fatalf("the stopped run: %+v, want 1 clip rendered", res)
			}
		}},
		{"one cut failed", func(t *testing.T, _ inventory.Source, to string) {
			t.Setenv("FAKE_FAIL_START", "100.000")
			code, env := trady(t, "clip", "create", "ep1", "--to", to, "--overwrite")
			if err := os.Unsetenv("FAKE_FAIL_START"); err != nil {
				t.Fatal(err)
			}
			if code != out.ExitError {
				t.Fatalf("the run with a failed cut: exit %d, %v", code, env)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, src := withRecording(t, 600)
			fakeFFmpegWithLibass(t)
			pickWindow(t, src, 10, 40)
			pickWindow(t, src, 100, 130)
			pickWindow(t, src, 200, 230)
			to := filepath.Join(t.TempDir(), "out")
			if code, env := trady(t, "clip", "create", "ep1", "--to", to); code != 0 {
				t.Fatalf("run 1: exit %d, %v", code, env)
			}
			tc.run2(t, src, to)
			if code, env := trady(t, "clip", "create", "ep1", "--to", to, "--overwrite"); code != 0 {
				t.Fatalf("run 3 with --overwrite: exit %d, %v", code, env)
			}
			clips, _ := inventory.ListClips(ctx, src.ID)
			if len(clips) != 3 {
				t.Errorf("%d clip records after run 3, want 3: %+v", len(clips), clips)
			}
			for _, cl := range clips {
				if cl.Status != "rendered" || cl.Path == "" {
					t.Errorf("clip %+v: want rendered with its path", cl)
				}
			}
		})
	}
}

// The .srt beside a clip comes only with a clip, and a later run that burns
// the captions in removes the .srt an earlier run left there.
func TestBurnedRunRemovesTheOldSRT(t *testing.T) {
	ctx, src := withRecording(t, 600)
	fakeFFmpegWithLibass(t)
	segs := []inventory.Segment{{StartSec: 10, EndSec: 14, Text: "Hello there friend", Words: []inventory.Word{
		{Text: "Hello", StartSec: 10, EndSec: 11}, {Text: "there", StartSec: 11, EndSec: 12}, {Text: "friend.", StartSec: 12, EndSec: 14}}}}
	if _, err := inventory.SaveTranscript(ctx, src.ID, "test", "", segs); err != nil {
		t.Fatal(err)
	}
	pickWindow(t, src, 5, 40)
	to := filepath.Join(t.TempDir(), "out")
	code, env := trady(t, "clip", "create", "ep1", "--to", to, "--captions", "file")
	if code != 0 || !strings.HasPrefix(resultOf(env)["captions"].(string), "saved as an .srt") {
		t.Fatalf("--captions file: exit %d, %v", code, env)
	}
	clips, _ := inventory.ListClips(ctx, src.ID)
	srt := media.SRTPath(clips[0].Path)
	if _, err := os.Stat(srt); err != nil {
		t.Fatalf("no .srt beside the clip: %v", err)
	}
	if code, env := trady(t, "clip", "create", "ep1", "--to", to, "--overwrite"); code != 0 {
		t.Fatalf("burned run: exit %d, %v", code, env)
	}
	if _, err := os.Stat(srt); !os.IsNotExist(err) {
		t.Errorf("the .srt of the earlier run is still beside the burned clip: %v", err)
	}
	code, env = trady(t, "clip", "create", "ep1", "--to", to, "--overwrite", "--captions", "off")
	if code != 0 || resultOf(env)["captions"] != "off: --captions off" {
		t.Errorf("--captions off: exit %d, %v", code, env)
	}
	if _, err := os.Stat(srt); !os.IsNotExist(err) {
		t.Errorf("--captions off wrote an .srt: %v", err)
	}
}

// An .srt counts as trady's only when trady wrote it: a person's own .srt
// beside a clip trady made stops --overwrite, and keeps its bytes. An .srt
// trady wrote is replaced.
func TestOverwriteKeepsAPersonsSRT(t *testing.T) {
	ctx, src := withRecording(t, 600)
	fakeFFmpegWithLibass(t)
	segs := []inventory.Segment{{StartSec: 10, EndSec: 14, Text: "Hello there friend"}}
	if _, err := inventory.SaveTranscript(ctx, src.ID, "test", "", segs); err != nil {
		t.Fatal(err)
	}
	pickWindow(t, src, 5, 40)
	to := filepath.Join(t.TempDir(), "out")
	if code, env := trady(t, "clip", "create", "ep1", "--to", to); code != 0 { // burned in: no .srt
		t.Fatalf("burned run: exit %d, %v", code, env)
	}
	clips, _ := inventory.ListClips(ctx, src.ID)
	srt := media.SRTPath(clips[0].Path)
	writeFile(t, srt, "a person's captions")
	code, env := trady(t, "clip", "create", "ep1", "--to", to, "--overwrite", "--captions", "file")
	if c, _, hint := errorOf(env); code != out.ExitConflict || c != codeFileExists || !strings.Contains(hint, "never replaces it") {
		t.Fatalf("--overwrite over a person's .srt: exit %d, %v", code, env)
	}
	if b, _ := os.ReadFile(srt); string(b) != "a person's captions" {
		t.Fatalf("the person's .srt holds %q", b)
	}

	if err := os.Remove(srt); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ { // the second run replaces the .srt the first wrote
		if code, env := trady(t, "clip", "create", "ep1", "--to", to, "--overwrite", "--captions", "file"); code != 0 {
			t.Fatalf("--captions file run %d: exit %d, %v", i+1, code, env)
		}
	}
	if clips, _ := inventory.ListClips(ctx, src.ID); len(clips) != 1 || clips[0].SRT != srt {
		t.Errorf("clip records %+v: want one that names %s", clips, srt)
	}
}

// --style takes a built-in style, --captions burn, file or off; anything
// else stops before a run starts. A dry run says which files it would write
// and starts nothing.
func TestClipCreateChecksAndDryRun(t *testing.T) {
	ctx, src := withRecording(t, 600)
	fakeFFmpegWithLibass(t)
	pickWindow(t, src, 10, 40)
	if _, err := inventory.SaveTranscript(ctx, src.ID, "test", "", []inventory.Segment{{StartSec: 12, EndSec: 14, Text: "Hello"}}); err != nil {
		t.Fatal(err)
	}
	code, env := trady(t, "clip", "create", "ep1", "--style", "neon")
	if c, _, hint := errorOf(env); code != out.ExitNotFound || c != codeStyleNotFound || !strings.Contains(hint, "trady style list") {
		t.Errorf("--style neon: exit %d, %v", code, env)
	}
	if code, _ := trady(t, "clip", "create", "ep1", "--captions", "loud"); code != out.ExitUsage {
		t.Errorf("--captions loud: exit %d", code)
	}
	to := filepath.Join(t.TempDir(), "out")
	code, env = trady(t, "clip", "create", "ep1", "--to", to, "--style", "highlight", "--captions", "file", "--dry-run")
	files, _ := dataOf(env)["files"].([]any)
	meta, _ := env["meta"].(map[string]any)
	if code != 0 || meta["dry_run"] != true || len(files) != 3 || !strings.HasSuffix(files[1].(string), ".srt") || !strings.HasSuffix(files[2].(string), ".json") {
		t.Fatalf("--dry-run: exit %d, %v", code, env)
	}
	if _, err := os.Stat(to); !os.IsNotExist(err) {
		t.Errorf("--dry-run wrote %s", to)
	}
	if runs, _ := inventory.ListRuns(ctx); len(runs) != 0 {
		t.Errorf("--dry-run started a run: %v", runs)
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
	runs, _ := inventory.ListRuns(ctx)
	if len(runs) != 1 || runs[0].Status != "partial" {
		t.Errorf("runs %+v: want one partial run", runs)
	}
	code, env = trady(t, "status")
	rows, _ := dataOf(env)["runs"].([]any)
	if code != 0 || len(rows) != 1 || rows[0].(map[string]any)["source"] != "ep1" || rows[0].(map[string]any)["status"] != "partial" {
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
	if code, env := trady(t, "clip", "create", "ep1", "--to", to, "--overwrite"); code != 0 || resultOf(env)["moment_count"] != float64(len(ms)-1) {
		t.Fatalf("second run: exit %d %v", code, env)
	}
	if cs, _ := inventory.ListClips(ctx, src.ID); len(cs) != len(ms)-1 {
		t.Errorf("%d clips after the second run, want %d", len(cs), len(ms)-1)
	}
}

// With no saved transcript and no model to make one, the run makes no
// captions and writes no .srt, so a dry run says captions off and lists
// no .srt: with --captions file, and with burn on an ffmpeg without libass.
func TestClipCreateDryRunWithoutTranscriptPromisesNoCaptions(t *testing.T) {
	_, src := withRecording(t, 600)
	t.Setenv("TRADY_WHISPER_MODEL", filepath.Join(t.TempDir(), "none.bin"))
	pickWindow(t, src, 10, 40)
	to := filepath.Join(t.TempDir(), "out")
	for _, c := range []struct{ captions, noAss string }{{"file", ""}, {"burn", "1"}} {
		t.Setenv("FAKE_NO_ASS", c.noAss)
		fakeFFmpegWithLibass(t) // a new ffmpeg path, so whether it burns is asked anew
		code, env := trady(t, "clip", "create", "ep1", "--to", to, "--captions", c.captions, "--dry-run")
		d := dataOf(env)
		files, _ := d["files"].([]any)
		captions, _ := d["captions"].(string)
		if code != 0 || len(files) != 2 || !strings.HasPrefix(captions, "off: ") || !strings.Contains(captions, "model") {
			t.Errorf("--captions %s: exit %d, captions %q, files %v", c.captions, code, captions, files)
		}
		for _, f := range files {
			if strings.HasSuffix(f.(string), ".srt") {
				t.Errorf("--captions %s: lists %s", c.captions, f)
			}
		}
	}
}

// A run with no saved transcript and no whisper-cli or model makes no
// transcript: its captions are off and say what to install.
func TestClipCreateWithoutWhisperSaysWhatToInstall(t *testing.T) {
	withVideo(t) // a pick from 10 to 40 s, no transcript
	fakeFFmpegWithLibass(t)
	t.Setenv("PATH", filepath.SplitList(os.Getenv("PATH"))[0]) // the stand-in ffmpeg only
	t.Setenv("TRADY_WHISPER_MODEL", filepath.Join(t.TempDir(), "none.bin"))
	code, env := trady(t, "clip", "create", "ep1", "--to", filepath.Join(t.TempDir(), "out"))
	if captions, _ := resultOf(env)["captions"].(string); code != 0 || captions != "off: install whisper-cli and a model for captions (see `trady doctor`)" {
		t.Errorf("exit %d, captions %q", code, captions)
	}
}

// A run that cannot caption names what is missing: the model when
// whisper-cli is here, whisper-cli when the model is.
func TestNoCaptionsNoteNamesWhatIsMissing(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script stand-in")
	}
	ctx, src := withRecording(t, 600)
	fakeWhisper(t)
	t.Setenv("TRADY_WHISPER_MODEL", filepath.Join(t.TempDir(), "none.bin"))
	if why, err := noCaptionsWhy(ctx, src); err != nil || !strings.Contains(why, "`trady model install base`") || strings.Contains(why, "whisper-cli") {
		t.Errorf("only the model missing: %q, %v", why, err)
	}
	t.Setenv("TRADY_WHISPER_MODEL", "models/base.bin")
	if why, err := noCaptionsWhy(ctx, src); err != nil || !strings.Contains(why, "TRADY_WHISPER_MODEL is not an absolute path") {
		t.Errorf("a relative path: %q, %v", why, err)
	}
	model := filepath.Join(t.TempDir(), "model.bin")
	writeFile(t, model, "x")
	t.Setenv("TRADY_WHISPER_MODEL", model)
	t.Setenv("PATH", t.TempDir())
	if why, err := noCaptionsWhy(ctx, src); err != nil || !strings.Contains(why, "`trady engine install whisper-cli`") || strings.Contains(why, "model") {
		t.Errorf("only whisper-cli missing: %q, %v", why, err)
	}
}

// A --to that names a file, or a folder inside a file, stops clip create
// before a run starts: USAGE, exit 2, and no run is recorded.
func TestClipCreateRefusesAFileAsItsFolder(t *testing.T) {
	ctx, p := withRecording(t, 600)
	fakeFFmpegWithLibass(t)
	pickWindow(t, p, 30, 60)
	file := filepath.Join(t.TempDir(), "x.txt")
	writeFile(t, file, "mine")
	for _, to := range []string{file, filepath.Join(file, "clips")} {
		for _, dry := range []bool{false, true} {
			args := []string{"clip", "create", "ep1", "--to", to}
			if dry {
				args = append(args, "--dry-run")
			}
			code, env := trady(t, args...)
			if c, msg, _ := errorOf(env); code != out.ExitUsage || c != codeUsage || !strings.Contains(msg, "is a file") {
				t.Errorf("%v: exit %d, %v", args, code, env["error"])
			}
		}
	}
	if runs, _ := inventory.ListRuns(ctx); len(runs) != 0 {
		t.Errorf("runs %+v: want none", runs)
	}
}

// clipFiles are the files under dir, as the disk has them, sorted.
func clipFiles(t *testing.T, dir string) []string {
	t.Helper()
	files := []string{}
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			files = append(files, p)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(files)
	return files
}

// filesOf are the files a run's result names, sorted.
func filesOf(env map[string]any) []string {
	list, _ := resultOf(env)["files"].([]any)
	files := []string{}
	for _, f := range list {
		files = append(files, f.(string))
	}
	slices.Sort(files)
	return files
}

// wroteLines are what the lines "wrote PATH" of a text name, sorted.
func wroteLines(text string) []string {
	files := []string{}
	for _, line := range strings.Split(text, "\n") {
		if f, ok := strings.CutPrefix(line, "wrote "); ok {
			files = append(files, f)
		}
	}
	slices.Sort(files)
	return files
}

// Every result of clip create names each file it wrote by its full path,
// in JSON and in text: one clip in the default folder, several clips with
// an .srt, a teaser, a relative --to, a run where one cut failed, and each
// of them read back with --attach.
func TestClipCreateNamesEveryFileItWrote(t *testing.T) {
	for _, tc := range []struct {
		name   string
		args   []string
		more   int // moments beside the one with speech
		fail   string
		exit   int
		suffix []string // of the files, sorted by ending
	}{
		{"one clip, default folder", nil, 0, "", 0, []string{".json", ".mp4"}},
		{"several clips with an .srt", []string{"--to", "clips", "--captions", "file"}, 1, "", 0, []string{".json", ".json", ".mp4", ".mp4", ".srt"}},
		{"a teaser", []string{"--teaser", "on"}, 0, "", 0, []string{".json", ".mp4"}},
		{"no sidecar", []string{"--sidecar", "off"}, 0, "", 0, []string{".mp4"}},
		{"one cut failed", nil, 1, "100.000", out.ExitError, []string{".json", ".mp4"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src, _, _ := withSpeech(t)
			for i := range tc.more {
				start := float64(100 + 100*i)
				pickWindow(t, src, start, start+30)
			}
			t.Chdir(t.TempDir())
			wd, err := os.Getwd()
			if err != nil {
				t.Fatal(err)
			}
			dir := filepath.Join(os.Getenv("TRADY_HOME"), "exports", src.ID)
			if slices.Contains(tc.args, "clips") {
				dir = filepath.Join(wd, "clips")
			}
			t.Setenv("FAKE_FAIL_START", tc.fail)

			code, env := trady(t, append([]string{"clip", "create", "ep1"}, tc.args...)...)
			if code != tc.exit {
				t.Fatalf("exit %d, %v", code, env)
			}
			if note := resultOf(env)["teaser_note"]; note != nil {
				t.Fatalf("the clip has no teaser: %v", note)
			}
			want := clipFiles(t, dir)
			var endings []string
			for _, f := range want {
				endings = append(endings, filepath.Ext(f))
			}
			slices.Sort(endings)
			if !slices.Equal(endings, tc.suffix) {
				t.Fatalf("files on disk %v, want endings %v", want, tc.suffix)
			}
			check := func(how string, env map[string]any) {
				t.Helper()
				if got := filesOf(env); !slices.Equal(got, want) {
					t.Errorf("%s: files %v, want %v", how, got, want)
				}
			}
			check("clip create", env)
			id, _ := dataOf(env)["run"].(string)
			code, env = trady(t, "clip", "create", "ep1", "--attach", id)
			if code != tc.exit {
				t.Fatalf("--attach: exit %d, %v", code, env)
			}
			check("--attach", env)

			texts := map[string][]string{
				"--attach":    {"clip", "create", "ep1", "--attach", id},
				"clip create": append([]string{"clip", "create", "ep1", "--overwrite"}, tc.args...),
			}
			for _, how := range []string{"--attach", "clip create"} {
				code, stdout, stderr := tradyText(t, texts[how]...)
				if code != tc.exit {
					t.Fatalf("%s as text: exit %d, %s", how, code, stderr)
				}
				if got := wroteLines(stdout); !slices.Equal(got, want) {
					t.Errorf("%s as text names %v, want %v:\n%s", how, got, want, stdout)
				}
			}
		})
	}
}

// A run that cut no clip has an empty list of files, not null.
func TestClipCreateWithNoClipWroteNoFiles(t *testing.T) {
	_, src := withRecording(t, 600)
	fakeFFmpegWithLibass(t)
	pickWindow(t, src, 100, 130)
	t.Setenv("FAKE_FAIL_START", "100.000")
	code, env := trady(t, "clip", "create", "ep1")
	if files, ok := resultOf(env)["files"].([]any); code != out.ExitError || !ok || len(files) != 0 {
		t.Errorf("exit %d, files %v, want an empty list", code, resultOf(env)["files"])
	}
	// the log says why on one line, in the words of the error text
	if log, _ := dataOf(env)["log"].(string); !strings.Contains(log, "\nError: 0 of 1 clips rendered (code RENDER_FAILED, exit 1)\n") || strings.Contains(log, "RENDER_FAILED: ") {
		t.Errorf("log %q", log)
	}
}

// A recording too short for a moment has no clip to cut: the run says so
// and fails, where it once ended as done with 0 of 0 clips.
func TestClipCreateOfATooShortRecordingFails(t *testing.T) {
	ctx, src := withRecording(t, 4)
	fakeFFmpegWithLibass(t)
	code, env := trady(t, "clip", "create", "ep1", "--to", filepath.Join(t.TempDir(), "out"))
	c, msg, _ := errorOf(env)
	if code != out.ExitError || c != codeRenderFailed || !strings.Contains(msg, "shorter than 5 seconds") {
		t.Errorf("exit %d, %s %q, want exit %d %s", code, c, msg, out.ExitError, codeRenderFailed)
	}
	if clips, _ := inventory.ListClips(ctx, src.ID); len(clips) != 0 {
		t.Errorf("%d clip records, want none", len(clips))
	}
}

// A dry run of a recording too short for a moment fails as the run does.
func TestClipCreateDryRunOfATooShortRecordingFails(t *testing.T) {
	_, src := withRecording(t, 4)
	fakeFFmpegWithLibass(t)
	to := filepath.Join(t.TempDir(), "out")
	code, env := trady(t, "clip", "create", "ep1", "--to", to, "--dry-run")
	runCode, runEnv := trady(t, "clip", "create", "ep1", "--to", to)
	c, msg, hint := errorOf(env)
	rc, rmsg, rhint := errorOf(runEnv)
	if code != out.ExitError || code != runCode || c != codeRenderFailed || c != rc || msg != rmsg || hint != rhint {
		t.Errorf("dry run: exit %d, %s %q %q; the run: exit %d, %s %q %q", code, c, msg, hint, runCode, rc, rmsg, rhint)
	}
	// a picked moment is cut whatever the length says
	pickWindow(t, src, 0, 5)
	if code, env := trady(t, "clip", "create", "ep1", "--to", to, "--dry-run"); code != 0 {
		t.Errorf("with a pick: exit %d, %v", code, env)
	}
}

// A recording an older Trady added has the stored size of a turned
// picture. The dry run and the run read the size again, lay the captions
// out for it, and the run corrects the record. A file ffprobe cannot read
// now keeps the size it had.
func TestClipCreateReadsTheSizeAgain(t *testing.T) {
	ctx, _ := withRecording(t, 600)
	fakeFFmpegWithLibass(t)
	file := filepath.Join(t.TempDir(), "phone.mp4")
	writeFile(t, file, "x")
	src, err := inventory.AddSource(ctx, "phone", file, inventory.Source{DurationSec: 60, Width: 1920, Height: 1080, Codec: "hevc"})
	if err != nil {
		t.Fatal(err)
	}
	segs := []inventory.Segment{{StartSec: 1, EndSec: 3, Text: "Hello.", Words: []inventory.Word{{Text: "Hello.", StartSec: 1, EndSec: 3}}}}
	if _, err := inventory.SaveTranscript(ctx, src.ID, "test", "", segs); err != nil {
		t.Fatal(err)
	}
	pickWindow(t, src, 0, 10)
	args := filepath.Join(t.TempDir(), "args")
	t.Setenv("FAKE_ARGS", args)
	to := filepath.Join(t.TempDir(), "out")
	size := func(d map[string]any) string { return fmt.Sprintf("%vx%v", d["width"], d["height"]) }

	// the stand-in ffprobe prints no JSON: the size stays
	if _, env := trady(t, "clip", "create", "phone", "--to", to, "--dry-run"); size(dataOf(env)) != "1920x1080" {
		t.Errorf("dry run, nothing read: %s", size(dataOf(env)))
	}
	probe := filepath.Join(t.TempDir(), "ffprobe")
	if err := os.WriteFile(probe, []byte("#!/bin/sh\necho '"+`{"format":{"duration":"60"},"streams":[{"codec_type":"video","codec_name":"hevc","width":1920,"height":1080,"side_data_list":[{"side_data_type":"Display Matrix","rotation":-90}]}]}`+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", filepath.Dir(probe)+string(os.PathListSeparator)+os.Getenv("PATH"))
	if _, env := trady(t, "clip", "create", "phone", "--to", to, "--dry-run"); size(dataOf(env)) != "1080x1920" {
		t.Errorf("dry run: %s, want 1080x1920", size(dataOf(env)))
	}
	if s, _ := inventory.GetSource(ctx, "phone"); s.Width != 1920 {
		t.Errorf("the dry run changed the record: %+v", s)
	}
	code, env := trady(t, "clip", "create", "phone", "--to", to)
	if code != 0 || size(resultOf(env)) != "1080x1920" {
		t.Errorf("run: exit %d, %s, want 1080x1920", code, size(resultOf(env)))
	}
	if ass, err := os.ReadFile(args + ".ass"); err != nil || !strings.Contains(string(ass), "PlayResX: 1080\nPlayResY: 1920\n") {
		t.Errorf("the captions are laid out for another size: %v\n%.120s", err, ass)
	}
	want := src
	want.Width, want.Height = 1080, 1920
	if s, _ := inventory.GetSource(ctx, "phone"); s != want {
		t.Errorf("the record %+v, want %+v", s, want)
	}
}

// A run that ends in its second cut names the files of the first, and not
// the half-written one: stopped with --stop, as JSON and as text, or killed
// with no time to write how it ended. --attach says the same later.
func TestClipCreateStoppedNamesWhatItWrote(t *testing.T) {
	for _, how := range []string{"--stop", "--stop as text", "killed"} {
		t.Run(how, func(t *testing.T) {
			src, m, to := withSpeech(t)
			pickWindow(t, src, 100, 130)
			t.Setenv("FAKE_HANG_START", "100.000")
			_, env := trady(t, "clip", "create", "ep1", "--to", to, "--wait", "0")
			id, _ := dataOf(env)["run"].(string)
			waitUntil(t, "the second cut has written a part", func() bool {
				part, _ := filepath.Glob(filepath.Join(to, ".trady-cut-*", "clip.mp4"))
				r, _ := inventory.GetRun(t.Context(), id)
				return len(part) == 1 && strings.HasPrefix(r.Message, "cutting clip 2 of 2")
			})
			want := []string{filepath.Join(to, shortID(m.ID)+".json"), filepath.Join(to, shortID(m.ID)+".mp4")}
			for _, f := range want {
				if _, err := os.Stat(f); err != nil {
					t.Fatal(err)
				}
			}

			ended := codeRunStopped
			switch how {
			case "--stop":
				code, env := trady(t, "clip", "create", "ep1", "--attach", id, "--stop")
				if got := filesOf(env); code != 0 || dataOf(env)["status"] != "stopped" || !slices.Equal(got, want) {
					t.Errorf("--stop: exit %d, files %v, want %v", code, got, want)
				}
			case "--stop as text":
				code, stdout, _ := tradyText(t, "clip", "create", "ep1", "--attach", id, "--stop")
				if code != 0 || !strings.HasPrefix(stdout, "stopped run "+id+"\n") || !slices.Equal(wroteLines(stdout), want) {
					t.Errorf("--stop: exit %d, want %v:\n%s", code, want, stdout)
				}
			case "killed":
				ended = codeRunProcessMissing
				r, err := inventory.GetRun(t.Context(), id)
				if err != nil || !stopAndWait(id, r.PID, true) {
					t.Fatalf("the worker did not end: %v", err)
				}
			}
			for range 2 { // the first --attach reads the log to its end, the second has the record only
				_, env = trady(t, "clip", "create", "ep1", "--attach", id)
				if c, _, _ := errorOf(env); c != ended || !slices.Equal(filesOf(env), want) {
					t.Errorf("--attach: %s, files %v, want %s, %v", c, filesOf(env), ended, want)
				}
			}
			if _, stdout, _ := tradyText(t, "clip", "create", "ep1", "--attach", id); !slices.Equal(wroteLines(stdout), want) {
				t.Errorf("--attach as text, want %v:\n%s", want, stdout)
			}
		})
	}
}

// A run that fails on the store after its first cut names the files of
// that cut.
func TestClipCreateNamesWhatItWroteBeforeTheStoreFailed(t *testing.T) {
	src, _, to := withSpeech(t)
	pickWindow(t, src, 100, 130)
	log := &runLog{w: &cancelAt{mark: "clip 1: ", cancel: func() { _ = blockStore() }}}
	flags := map[string]string{"--to": to, "--style": media.DefaultStyle.Name, "--captions": captionsBurn}
	res := clipWork(t.Context(), src, flags, log)
	d, _ := res.data.(clipCreateData)
	got := slices.Sorted(slices.Values(d.Files))
	if want := clipFiles(t, to); res.status != "failed" || res.err == nil || len(want) != 2 || !slices.Equal(got, want) {
		t.Errorf("status %s, %v, files %v, want failed and %v", res.status, res.err, got, want)
	}
}

// A dry run lists the .srt files the run writes, and no other: none for a
// moment without speech, and one for the clip of an audio file with a
// teaser, which has no picture to burn captions into. A person's own .srt
// beside a clip without speech stops nothing. With no transcript saved
// and whisper.cpp here, speech is not known, so each .srt is listed.
func TestClipCreateDryRunListsTheFilesTheRunWrites(t *testing.T) {
	check := func(t *testing.T, to string, srts int, args ...string) {
		t.Helper()
		args = append([]string{"clip", "create", "ep1", "--to", to}, args...)
		before := clipFiles(t, filepath.Dir(to))
		code, env := trady(t, append(args, "--dry-run")...)
		plan := []string{}
		n := 0
		files, _ := dataOf(env)["files"].([]any)
		for _, f := range files {
			plan = append(plan, f.(string))
			if strings.HasSuffix(f.(string), ".srt") {
				n++
			}
		}
		slices.Sort(plan)
		if code != 0 || n != srts {
			t.Fatalf("--dry-run: exit %d, %d .srt files, want %d: %v", code, n, srts, plan)
		}
		if code, env := trady(t, args...); code != 0 {
			t.Fatalf("exit %d, %v", code, env)
		}
		wrote := slices.DeleteFunc(clipFiles(t, filepath.Dir(to)), func(f string) bool { return slices.Contains(before, f) })
		if !slices.Equal(plan, wrote) {
			t.Errorf("the dry run lists %v, the run wrote %v", plan, wrote)
		}
	}
	for _, captions := range []string{captionsFile, captionsBurn} {
		t.Run("a silent moment, "+captions, func(t *testing.T) {
			if captions == captionsBurn {
				t.Setenv("FAKE_NO_ASS", "1") // burn on this ffmpeg saves an .srt
			}
			src, m, to := withSpeech(t)
			pickWindow(t, src, 100, 130)
			ms, _ := inventory.ListMoments(t.Context(), src.ID)
			for _, silent := range ms {
				if silent.ID != m.ID {
					writeFile(t, media.SRTPath(clipPath(to, silent.ID)), "a person's file")
				}
			}
			check(t, to, 1, "--captions", captions)
		})
	}
	t.Run("audio with a teaser", func(t *testing.T) {
		ctx, src := withRecording(t, 600)
		fakeFFmpegWithLibass(t)
		segs := []inventory.Segment{{StartSec: 10, EndSec: 14, Text: "Hello there friend.", Words: []inventory.Word{
			{Text: "Hello", StartSec: 10, EndSec: 11}, {Text: "there", StartSec: 11, EndSec: 12}, {Text: "friend.", StartSec: 12, EndSec: 14}}}}
		if _, err := inventory.SaveTranscript(ctx, src.ID, "test", "", segs); err != nil {
			t.Fatal(err)
		}
		pickWindow(t, src, 5, 40)
		check(t, filepath.Join(t.TempDir(), "out"), 1, "--teaser", "on")
		check(t, filepath.Join(t.TempDir(), "out"), 0)
	})
	t.Run("no transcript yet", func(t *testing.T) {
		_, src := withRecording(t, 600)
		fakeFFmpegWithLibass(t)
		fakeWhisper(t)
		model := filepath.Join(t.TempDir(), "model.bin")
		writeFile(t, model, "x")
		t.Setenv("TRADY_WHISPER_MODEL", model)
		pickWindow(t, src, 5, 40)
		_, env := trady(t, "clip", "create", "ep1", "--captions", "file", "--dry-run")
		if files := mustJSON(t, dataOf(env)["files"]); !strings.Contains(files, ".srt") {
			t.Errorf("files %s, want the .srt the run may write", files)
		}
	})
}

// A path with a line break stays on one line of the text, so its rest
// never reads as another file; JSON has the path as it is.
func TestClipCreateKeepsAPathWithALineBreakOnOneLine(t *testing.T) {
	src, m, _ := withSpeech(t)
	to := filepath.Join(t.TempDir(), "a\nwrote ", "b")
	args := []string{"clip", "create", "ep1", "--to", to}
	want := []string{filepath.Join(to, shortID(m.ID)+".json"), filepath.Join(to, shortID(m.ID)+".mp4")}
	shown := []string{}
	for _, f := range want {
		shown = append(shown, strings.ReplaceAll(f, "\n", `\n`))
	}
	_, stdout, _ := tradyText(t, append(args, "--dry-run")...)
	for _, f := range shown {
		if !strings.Contains(stdout, "\nwould write "+f+"\n") && !strings.HasSuffix(stdout, "\nwould write "+f+"\n") {
			t.Errorf("--dry-run does not name %s on one line:\n%s", f, stdout)
		}
	}
	if got := wroteLines(stdout); len(got) != 0 {
		t.Errorf("--dry-run has lines that name %v", got)
	}
	code, stdout, stderr := tradyText(t, args...)
	if got := wroteLines(stdout); code != 0 || !slices.Equal(got, shown) {
		t.Errorf("exit %d %s, lines name %v, want %v:\n%s", code, stderr, got, shown, stdout)
	}
	runs, _ := inventory.ListRuns(t.Context())
	if len(runs) != 1 || runs[0].SourceID != src.ID {
		t.Fatalf("runs %+v", runs)
	}
	_, env := trady(t, "clip", "create", "ep1", "--attach", runs[0].ID)
	if got := filesOf(env); !slices.Equal(got, want) {
		t.Errorf("JSON files %q, want %q", got, want)
	}
}

// Without a saved transcript, captions off plans no .srt for a recording,
// with or without a teaser.
func TestSrtPlannedCaptionsOff(t *testing.T) {
	ctx, src := withRecording(t, 600)
	for _, teaser := range []bool{false, true} {
		may, err := srtPlanned(ctx, captionsOff, src, teaser, false, true)
		if err != nil {
			t.Fatal(err)
		}
		if may(inventory.Moment{}) {
			t.Errorf("captions off, teaser %v: an .srt is planned", teaser)
		}
	}
}

// inBackticks is the first command in backticks of a hint.
func inBackticks(t *testing.T, hint string) string {
	t.Helper()
	parts := strings.Split(hint, "`")
	if len(parts) < 3 {
		t.Fatalf("no command in %q", hint)
	}
	return parts[1]
}

// The hint of a second run into --to DIR names DIR, so the command it
// gives, pasted, replaces the clips there and not those of the default
// folder. Without --to the hint names no folder.
func TestClipCreateAgainHintNamesTheFolder(t *testing.T) {
	_, src := withRecording(t, 600)
	fakeFFmpegWithLibass(t)
	pickWindow(t, src, 10, 40)
	to := filepath.Join(t.TempDir(), "my clips")
	for _, args := range [][]string{{"clip", "create", "ep1", "--to", to}, {"clip", "create", "ep1"}} {
		if code, env := trady(t, args...); code != 0 {
			t.Fatalf("%v: exit %d, %v", args, code, env)
		}
		code, env := trady(t, args...)
		_, _, hint := errorOf(env)
		if code != out.ExitConflict {
			t.Fatalf("%v again: exit %d, %v", args, code, env)
		}
		words, err := shellWords(inBackticks(t, hint))
		if want := append(append([]string{"trady"}, args...), "--overwrite"); err != nil || !slices.Equal(words, want) {
			t.Errorf("%v again: the hint runs %q (%v), want %q", args, words, err, want)
		}
	}
}

// The other hints that give the command again keep the folder too.
func TestClipCreateHintsKeepTheFolder(t *testing.T) {
	ctx, src := withRecording(t, 600)
	sound, err := inventory.AddSource(ctx, "sound", "/media/sound.mp3", inventory.Source{DurationSec: 60})
	if err != nil {
		t.Fatal(err)
	}
	to := t.TempDir()
	id, _ := run.NewID()
	if err := run.Make(id); err != nil {
		t.Fatal(err)
	}
	if err := inventory.AddRun(ctx, inventory.Run{ID: id, Kind: "clip create", SourceID: src.ID, Status: "running", Flags: map[string]string{"--to": to}}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", t.TempDir()) // no ffmpeg
	for _, c := range []struct {
		what string
		args []string
	}{
		{"no ffmpeg", []string{"ep1", "--to", to}},
		{"no picture for a frame", []string{sound.Name, "--to", to, "--frame", "crop"}},
		{"no picture for a heading", []string{sound.Name, "--to", to, "--heading", "on"}},
		{"a lost run", []string{"ep1", "--attach", id}},
	} {
		code, env := trady(t, append([]string{"clip", "create"}, c.args...)...)
		if _, _, hint := errorOf(env); code == 0 || !strings.Contains(hint, "trady clip create "+c.args[0]+" --to "+fileQuote(to)) {
			t.Errorf("%s: exit %d, hint %q", c.what, code, hint)
		}
	}
}

// lockedFolder is a folder this user may not write in.
func lockedFolder(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("needs a folder the test may not write in")
	}
	dir := filepath.Join(t.TempDir(), "locked")
	if err := os.Mkdir(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	return dir
}

// A --to that may not be written, or made, stops clip create before a run
// starts, and the dry run answers the same.
func TestClipCreateIntoAFolderItMayNotWrite(t *testing.T) {
	ctx, src := withRecording(t, 600)
	locked := lockedFolder(t)
	fakeFFmpegWithLibass(t)
	pickWindow(t, src, 10, 40)
	for _, to := range []string{locked, filepath.Join(locked, "new"), filepath.Join(locked, "new", "deep")} {
		for _, more := range [][]string{{"--dry-run"}, nil} {
			code, env := trady(t, append([]string{"clip", "create", "ep1", "--to", to}, more...)...)
			if c, msg, _ := errorOf(env); code != out.ExitError || c != codeWriteFailed || !strings.Contains(msg, locked) {
				t.Errorf("--to %s %v: exit %d, %v", to, more, code, env["error"])
			}
		}
	}
	if runs, _ := inventory.ListRuns(ctx); len(runs) != 0 {
		t.Errorf("a run started: %v", runs)
	}
}

// The plan and the result count one moment as one.
func TestClipCreatePlanCountsMoments(t *testing.T) {
	ctx, src := withRecording(t, 600)
	fakeFFmpegWithLibass(t)
	t.Setenv("TRADY_WHISPER_MODEL", filepath.Join(t.TempDir(), "none.bin"))
	plan := func(want string) {
		t.Helper()
		_, env := trady(t, "clip", "create", "ep1", "--to", t.TempDir(), "--dry-run")
		if got := dataOf(env)["moments"]; got != want {
			t.Errorf("moments %q, want %q", got, want)
		}
	}
	addMoments(t, src, 1, false)
	plan("1 saved by an earlier scoring")
	pickWindow(t, src, 400, 430)
	plan("1 picked with `trady moment add`")
	pickWindow(t, src, 500, 530)
	plan("2 picked with `trady moment add`")
	if ms, _ := inventory.ListMoments(ctx, src.ID); len(ms) != 3 {
		t.Fatalf("%d moments, want 3", len(ms))
	}
}

// clip list keeps each clip on one short line: a line break in a path shows
// as \n, and of what ffmpeg printed it shows the line that names the cause. The last
// line says how to read the whole notes, which JSON has.
func TestClipListKeepsEachClipOnOneLine(t *testing.T) {
	ctx, src := withRecording(t, 600)
	printed := "ffmpeg: exit status 1: ize=N/A\n  Stream #0:0: Video\nframe=1 fps=0\rframe=2 fps=0\n[in#0] Error opening input\n"
	long := "ffmpeg: exit status 1: x\n" + strings.Repeat("y", 400)
	for _, cl := range []inventory.Clip{
		{Path: "/clips/a\nb.mp4", Status: "rendered"},
		{Path: "/clips/c.mp4", Status: "failed", Note: printed},
		{Path: "/clips/d.mp4", Status: "failed", Note: "/clips/d\ne.mp4 is there already"},
		{Path: "/clips/f.mp4", Status: "failed", Note: long},
	} {
		cl.SourceID = src.ID
		if _, err := inventory.AddClip(ctx, cl); err != nil {
			t.Fatal(err)
		}
	}
	_, stdout, _ := tradyText(t, "clip", "list", "ep1")
	lines := strings.Split(strings.TrimSuffix(stdout, "\n"), "\n")
	if len(lines) != 6 || lines[5] != "whole notes: trady clip list ep1 -o json" {
		t.Fatalf("%d lines, want a header, 4 clips and where the whole notes are:\n%s", len(lines), stdout)
	}
	for _, want := range []string{`/clips/a\nb.mp4`, "ffmpeg failed: [in#0] Error opening input\n", `/clips/d\ne.mp4 is there already`} {
		if !strings.Contains(stdout, want) {
			t.Errorf("no %q in:\n%s", want, stdout)
		}
	}
	for _, l := range lines {
		if len(l) > 200 {
			t.Errorf("a line of %d characters", len(l))
		}
	}
	_, env := trady(t, "clip", "list", "ep1")
	if b := mustJSON(t, dataOf(env)); !strings.Contains(b, "Stream #0:0: Video") {
		t.Errorf("JSON lost what ffmpeg printed: %s", b)
	}
}

// The clip that --stop ends says so, and not what ffmpeg printed.
func TestStoppedClipSaysItWasStopped(t *testing.T) {
	_, src := withRecording(t, 600)
	fakeFFmpegWithLibass(t)
	pickWindow(t, src, 10, 40)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	log := &runLog{w: &cancelAt{mark: "cutting clip 1", cancel: cancel}}
	clipWork(ctx, src, map[string]string{"--to": t.TempDir(), "--style": media.DefaultStyle.Name, "--captions": captionsOff}, log)
	clips, _ := inventory.ListClips(t.Context(), src.ID)
	if len(clips) != 1 || clips[0].Status != "failed" || clips[0].Note != "the run was stopped before this clip was done" {
		t.Errorf("clips %+v", clips)
	}
}

// FILE_EXISTS keeps a path with a line break on one line.
func TestFileExistsKeepsThePathOnOneLine(t *testing.T) {
	_, src := withRecording(t, 600)
	fakeFFmpegWithLibass(t)
	pickWindow(t, src, 10, 40)
	to := filepath.Join(t.TempDir(), lineBreakName("a", "b"))
	if code, env := trady(t, "clip", "create", "ep1", "--to", to); code != 0 {
		t.Fatalf("exit %d, %v", code, env)
	}
	_, env := trady(t, "clip", "create", "ep1", "--to", to)
	if c, msg, _ := errorOf(env); c != codeFileExists || strings.Contains(msg, "\n") || !strings.Contains(msg, `a\nb`) {
		t.Errorf("%s %q", c, msg)
	}
}

// A run into another folder replaces the clip records, so Trady has no
// record of the files in the first one. It says that, and not that it did
// not make them; the file stays.
func TestClipCreateBackIntoAnEarlierFolder(t *testing.T) {
	_, src := withRecording(t, 600)
	fakeFFmpegWithLibass(t)
	pickWindow(t, src, 10, 40)
	a, b := filepath.Join(t.TempDir(), "a"), filepath.Join(t.TempDir(), "b")
	for _, to := range []string{a, b} {
		if code, env := trady(t, "clip", "create", "ep1", "--to", to); code != 0 {
			t.Fatalf("--to %s: exit %d, %v", to, code, env)
		}
	}
	code, env := trady(t, "clip", "create", "ep1", "--to", a, "--overwrite")
	if c, _, hint := errorOf(env); code != out.ExitConflict || c != codeFileExists || !strings.Contains(hint, "Trady has no record of making it") || strings.Contains(hint, "did not make") {
		t.Errorf("exit %d, %v", code, env["error"])
	}
	if files, _ := filepath.Glob(filepath.Join(a, "*.mp4")); len(files) != 1 {
		t.Errorf("files in the first folder: %v", files)
	}
}

// The write before a run leaves nothing behind, and says when it may not.
func TestTryFolder(t *testing.T) {
	dir := t.TempDir()
	if e := tryFolder(dir); e != nil {
		t.Errorf("a folder it may write: %v", e)
	}
	if left, _ := os.ReadDir(dir); len(left) != 0 {
		t.Errorf("it left %v", left)
	}
	if e := tryFolder(filepath.Join(dir, "missing")); e == nil || e.Code != codeWriteFailed {
		t.Errorf("a folder that is not there: %v, want %s", e, codeWriteFailed)
	}
}

// The row of a failed clip names the cause, which stands above the lines
// ffmpeg ends with; without one it says how ffmpeg ended.
func TestShortNoteNamesTheCause(t *testing.T) {
	const cause = "[vost#0:0/libx264 @ 0x1] Error while opening encoder - maybe incorrect parameters such as bit_rate, rate, width or height."
	const ending = "[out#0/mp4 @ 0x2] Nothing was written into output file, because at least one of its streams received no packets.\n" +
		"frame=    0 fps=0.0 q=0.0 size=       0KiB time=N/A bitrate=N/A speed=N/A    \rframe=    0 fps=0.0 q=0.0 Lsize=       0KiB time=N/A\n\nConversion failed!"
	for _, c := range []struct{ name, note, want string }{
		{"an encoder that fails", "ffmpeg: exit status 234: am #0:0 (h264)\n" + cause + "\n" + ending, "ffmpeg failed: " + cause},
		{"sound only", "ffmpeg: exit status 1: x\n[af#0:0] Error\nsize=       0KiB time=N/A\nConversion failed!", "ffmpeg failed: [af#0:0] Error"},
		{"statistics of the encoders after the cause", "ffmpeg: exit status 228: x\n[out#0/mp4 @ 0x2] Error writing trailer: No space left on device\n" +
			"[out#0/mp4 @ 0x2] video:12KiB audio:3KiB subtitle:0KiB other streams:0KiB global headers:0KiB muxing overhead: unknown\n" +
			"frame=  90 fps=0.0 q=-1.0 Lsize=      32KiB time=00:00:03.60\n[libx264 @ 0x3] frame I:1     Avg QP:12.36  size:  3000\n" +
			"[libx264 @ 0x3] i16 v,h,dc,p: 81% 14%  4%  0%\n[libx264 @ 0x3] i8c dc,h,v,p: 44% 18% 38%  1%\n[libx264 @ 0x3] kb/s:271.41\n" +
			"[aac @ 0x4] Qavg: 0.172  Tr: 0.3%  TNS(L): 0.3%\nConversion failed!", "ffmpeg failed: [out#0/mp4 @ 0x2] Error writing trailer: No space left on device"},
		{"an encoder's own error", "ffmpeg: exit status 187: x\n[libx264 @ 0x3] width not divisible by 2 (321x240)\n[aac @ 0x4] Qavg: nan\nConversion failed!", "ffmpeg failed: [libx264 @ 0x3] width not divisible by 2 (321x240)"},
		{"parts that stop after the cause", "ffmpeg: exit status 234: x\n[Parsed_crop_0 @ 0x5] Failed to configure input pad on Parsed_crop_0\n[vf#0:0 @ 0x6] Error reinitializing filters!\n" +
			"[vf#0:0 @ 0x6] Task finished with error: Invalid argument\n[vost#0:0/libx264 @ 0x7] Terminating thread with error: Invalid argument\n" + ending,
			"ffmpeg failed: [Parsed_crop_0 @ 0x5] Failed to configure input pad on Parsed_crop_0"},
		{"only parts that stop", "ffmpeg: exit status 1: \n[vf#0:0 @ 0x6] Terminating thread with error: Invalid argument\n" + ending, "ffmpeg failed: [vf#0:0 @ 0x6] Terminating thread with error: Invalid argument"},
		{"the cause on the first line", "ffmpeg: exit status 1: No such filter: 'x'\nConversion failed!", "ffmpeg failed: No such filter: 'x'"},
		{"no cause left", "ffmpeg: exit status 1: " + ending, "ffmpeg: exit status 1"},
		{"nothing printed", "ffmpeg: exit status 1: ", "ffmpeg: exit status 1"},
		{"out of time", "ffmpeg: signal: killed: Stream #0:0\n  encoder : Lavc\nframe=  90 fps=9", "ffmpeg: signal: killed"},
		{"not from ffmpeg's run", "ffmpeg not found in PATH", "ffmpeg not found in PATH"},
	} {
		if got := shortNote(c.note); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// A real ffmpeg whose clip cannot grow, as on a full disk, leaves a note
// that names the cause, and the row of `clip list` shows it.
func TestRealFailedCutNamesTheCause(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs ulimit")
	}
	ffmpeg, ffprobe := media.LookPath()
	if ffmpeg == "" || ffprobe == "" {
		if os.Getenv("TRADY_REQUIRE_FFMPEG") == "1" {
			t.Fatal("ffmpeg and ffprobe are required here")
		}
		t.Skip("ffmpeg or ffprobe not installed")
	}
	ctx, _ := withRecording(t, 600)
	file := filepath.Join(t.TempDir(), "talk.mp4")
	if b, err := exec.Command(ffmpeg, "-y", "-f", "lavfi", "-i", "testsrc2=size=320x240:rate=25:duration=10",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=10", "-c:v", "libx264", "-pix_fmt", "yuv420p", "-c:a", "aac", file).CombinedOutput(); err != nil {
		t.Fatalf("make the recording: %v\n%s", err, b)
	}
	src, err := inventory.AddSource(ctx, "talk", file, inventory.Source{DurationSec: 10, Width: 320, Height: 240})
	if err != nil {
		t.Fatal(err)
	}
	pickWindow(t, src, 1, 9)
	bin := t.TempDir()
	// a write past the limit fails with an error, not with a signal
	writeFile(t, filepath.Join(bin, "ffmpeg"), "#!/bin/sh\ntrap '' XFSZ\nulimit -f 64\nexec '"+ffmpeg+"' \"$@\"\n")
	if err := os.Chmod(filepath.Join(bin, "ffmpeg"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	code, env := trady(t, "clip", "create", "talk", "--captions", "off", "--to", t.TempDir())
	if c, _, _ := errorOf(env); code != out.ExitError || c != codeRenderFailed {
		t.Fatalf("exit %d, %v", code, env)
	}
	clips, _ := inventory.ListClips(ctx, src.ID)
	if len(clips) != 1 || !strings.Contains(clips[0].Note, "File too large") || strings.Contains(clips[0].Note, "Qavg:") {
		t.Fatalf("clips %+v", clips)
	}
	if got := shortNote(clips[0].Note); !strings.HasPrefix(got, "ffmpeg failed: ") || !strings.Contains(got, "File too large") {
		t.Errorf("the row says %q of %q", got, clips[0].Note)
	}
}

// What went wrong with the transcript stays on the captions line.
func TestCaptionsLineStaysOneLine(t *testing.T) {
	got := clipCreateData{Source: "ep1", Captions: "off: transcription failed: open /media/a\nb.mp4"}.Text()
	if !strings.Contains(got, `captions: off: transcription failed: open /media/a\nb.mp4`+"\nframe: ") {
		t.Errorf("text %q", got)
	}
}
