package cli

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sgnd/trady/internal/inventory"
	"github.com/sgnd/trady/internal/media"
	"github.com/sgnd/trady/internal/out"
)

// withVideo is withRecording with a 1920x1080 picture, as ffprobe reads a
// landscape video, and a moment picked from 10 to 40 s.
func withVideo(t *testing.T) (context.Context, inventory.Source) {
	t.Helper()
	ctx, src := reAdd(t, inventory.Source{DurationSec: 600, Width: 1920, Height: 1080, Codec: "h264"})
	pickWindow(t, src, 10, 40)
	return ctx, src
}

// reAdd makes the home of withRecording, with ep1 added as probe says.
func reAdd(t *testing.T, probe inventory.Source) (context.Context, inventory.Source) {
	t.Helper()
	ctx, src := withRecording(t, 600)
	if err := inventory.RemoveSource(ctx, src.ID); err != nil {
		t.Fatal(err)
	}
	src, err := inventory.AddSource(ctx, "ep1", src.Path, probe)
	if err != nil {
		t.Fatal(err)
	}
	return ctx, src
}

// recordArgs makes the stand-in ffmpeg write down its arguments, one a
// line, and returns the file.
func recordArgs(t *testing.T) string {
	t.Helper()
	rec := filepath.Join(t.TempDir(), "args")
	t.Setenv("FAKE_ARGS", rec)
	return rec
}

func vfOf(t *testing.T, rec string) string {
	t.Helper()
	b, err := os.ReadFile(rec)
	if err != nil {
		t.Fatal(err)
	}
	args := strings.Split(strings.TrimSpace(string(b)), "\n")
	if i := slices.Index(args, "-vf"); i >= 0 && i+1 < len(args) {
		return args[i+1]
	}
	return ""
}

// --frame takes original, crop or blur; anything else stops before a run
// starts, with USAGE.
func TestClipCreateFrameValues(t *testing.T) {
	ctx, _ := withVideo(t)
	fakeFFmpegWithLibass(t)
	for _, bad := range []string{"vertical", "Crop", "9:16"} {
		code, env := trady(t, "clip", "create", "ep1", "--frame", bad)
		c, msg, _ := errorOf(env)
		if code != out.ExitUsage || c != codeUsage || !strings.Contains(msg, "original, crop or blur") {
			t.Errorf("--frame %s: exit %d, %v", bad, code, env)
		}
	}
	if runs, _ := inventory.ListRuns(ctx); len(runs) != 0 {
		t.Errorf("a wrong --frame started a run: %v", runs)
	}
}

// The dry run names the frame and the ffmpeg filter that makes it.
func TestClipCreateFrameDryRun(t *testing.T) {
	withVideo(t)
	fakeFFmpegWithLibass(t)
	to := filepath.Join(t.TempDir(), "out")
	for _, f := range media.Frames {
		code, env := trady(t, "clip", "create", "ep1", "--to", to, "--frame", string(f), "--dry-run")
		d := dataOf(env)
		if filter, _ := d["filter"].(string); code != 0 || d["frame"] != string(f) || filter != f.Filter() {
			t.Errorf("--frame %s --dry-run: exit %d, %v", f, code, env)
		}
	}
	code, env := trady(t, "clip", "create", "ep1", "--to", to, "--dry-run")
	if d := dataOf(env); code != 0 || d["frame"] != "original" || d["filter"] != nil {
		t.Errorf("no --frame: exit %d, %v", code, env)
	}
	_, text, _ := tradyText(t, "clip", "create", "ep1", "--to", to, "--frame", "blur", "--dry-run")
	if !strings.Contains(text, "frame: blur, 1080x1920; ffmpeg -vf "+media.FrameBlur.Filter()) {
		t.Errorf("dry run text:\n%s", text)
	}
}

// A run in a vertical frame passes the frame's filter to ffmpeg before the
// captions, lays the word captions out on the 1080x1920 picture, and says
// the frame in its result. Without --frame the clip keeps the recording's
// frame and ffmpeg gets only the captions.
func TestClipCreateFrameRun(t *testing.T) {
	ctx, src := withVideo(t)
	fakeFFmpegWithLibass(t)
	segs := []inventory.Segment{{StartSec: 12, EndSec: 14, Text: "Hello there", Words: []inventory.Word{
		{Text: "Hello", StartSec: 12, EndSec: 13}, {Text: "there.", StartSec: 13, EndSec: 14}}}}
	if _, err := inventory.SaveTranscript(ctx, src.ID, "test", "", segs); err != nil {
		t.Fatal(err)
	}
	to := filepath.Join(t.TempDir(), "out")

	rec := recordArgs(t)
	code, env := trady(t, "clip", "create", "ep1", "--to", to, "--frame", "crop")
	if code != 0 || resultOf(env)["frame"] != "crop" {
		t.Fatalf("--frame crop: exit %d, %v", code, env)
	}
	if vf := vfOf(t, rec); vf != media.FrameCrop.Filter()+",ass=captions.ass" {
		t.Errorf("--frame crop: -vf %q", vf)
	}
	ass, err := os.ReadFile(rec + ".ass")
	if err != nil || !strings.Contains(string(ass), "PlayResX: 1080\nPlayResY: 1920\n") || !strings.Contains(string(ass), ",480,1\n") {
		t.Errorf("captions of a vertical clip: %v\n%s", err, ass)
	}

	rec = recordArgs(t)
	code, env = trady(t, "clip", "create", "ep1", "--to", to, "--overwrite")
	if code != 0 || resultOf(env)["frame"] != "original" {
		t.Fatalf("no --frame: exit %d, %v", code, env)
	}
	if vf := vfOf(t, rec); vf != "ass=captions.ass" {
		t.Errorf("no --frame: -vf %q", vf)
	}
	if ass, _ := os.ReadFile(rec + ".ass"); !strings.Contains(string(ass), "PlayResX: 1920\nPlayResY: 1080\n") {
		t.Errorf("captions of a landscape clip:\n%s", ass)
	}
}

// A recording without a picture (ffprobe read it and found no video) has
// no vertical frame: FRAME_UNSUPPORTED, exit 2, before a run starts. When
// ffprobe could not read the recording, the run is left to try.
func TestClipCreateFrameNeedsAPicture(t *testing.T) {
	ctx, _ := withRecording(t, 600) // audio: a length, no picture
	fakeFFmpegWithLibass(t)
	code, env := trady(t, "clip", "create", "ep1", "--frame", "blur")
	c, _, hint := errorOf(env)
	if code != out.ExitUsage || c != codeFrameUnsupported || !strings.Contains(hint, "--frame original") {
		t.Errorf("audio --frame blur: exit %d, %v", code, env)
	}
	if runs, _ := inventory.ListRuns(ctx); len(runs) != 0 {
		t.Errorf("FRAME_UNSUPPORTED started a run: %v", runs)
	}
	if code, env := trady(t, "clip", "create", "ep1", "--to", filepath.Join(t.TempDir(), "a"), "--dry-run"); code != 0 {
		t.Errorf("audio without --frame: exit %d, %v", code, env)
	}
	reAdd(t, inventory.Source{ProbeNote: "ffprobe not found; duration unknown"})
	if code, env := trady(t, "clip", "create", "ep1", "--to", filepath.Join(t.TempDir(), "b"), "--frame", "blur", "--dry-run"); code != 0 {
		t.Errorf("unknown picture --frame blur: exit %d, %v", code, env)
	}
}

// A run started before --frame existed has no --frame in its flags: it
// cuts in the recording's own frame.
func TestClipWorkWithoutFrameFlag(t *testing.T) {
	ctx, src := withVideo(t)
	fakeFFmpegWithLibass(t)
	rec := recordArgs(t)
	flags := map[string]string{"--to": filepath.Join(t.TempDir(), "out"), "--style": media.DefaultStyle.Name, "--captions": captionsOff}
	res := clipWork(ctx, src, flags, &runLog{w: io.Discard})
	if res.err != nil || res.data.(clipCreateData).Frame != media.FrameOriginal {
		t.Fatalf("result %+v", res)
	}
	if vf := vfOf(t, rec); vf != "" {
		t.Errorf("-vf %q, want none", vf)
	}
}
