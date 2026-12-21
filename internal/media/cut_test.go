package media

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// fakeFFmpeg puts an ffmpeg on PATH that writes down its arguments and the
// captions file it was given, so Cut can be checked without a real ffmpeg.
// The cached answer of CanBurnCaptions belongs to the ffmpeg that gave it, so
// it is forgotten before and after.
func fakeFFmpeg(t *testing.T) (record string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell script stand-in")
	}
	freshFilters(t)
	bin := t.TempDir()
	record = filepath.Join(t.TempDir(), "record")
	script := "#!/bin/sh\n" +
		"if [ \"$1\" = -hide_banner ] && [ \"$2\" = -filters ]; then [ -n \"$FAKE_NO_ASS\" ] || printf ' ... ass               V->V       Render ASS subtitles\\n ... subtitles         V->V       Render text subtitles\\n'; exit 0; fi\n" +
		"for a in \"$@\"; do printf '%s\\n' \"$a\" >> '" + record + ".args'; done\n" +
		"[ -n \"$FAKE_FAIL\" ] && { echo 'cut failed' >&2; exit 1; }\n" +
		"for f in captions.ass captions.srt; do [ -f \"$f\" ] && cp \"$f\" '" + record + ".'\"$f\"; done\n" +
		"eval last=\\${$#}; : > \"$last\"\n"
	if err := os.WriteFile(filepath.Join(bin, "ffmpeg"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "ffprobe"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return record
}

func TestCutPrefersWordCaptions(t *testing.T) {
	rec := fakeFFmpeg(t)
	out := filepath.Join(t.TempDir(), "clip.mp4")
	_, err := Cut(context.Background(), "in.mp4", 1, 4, out, Captions{SRT: "1\n00:00:00,000 --> 00:00:01,000\nline\n\n", ASS: "[Script Info]\nPlayResX: 1080\n", Burn: true})
	if err != nil {
		t.Fatal(err)
	}
	args, _ := os.ReadFile(rec + ".args")
	if !strings.Contains(string(args), "ass=captions.ass") || strings.Contains(string(args), "subtitles=") {
		t.Errorf("ffmpeg arguments:\n%s", args)
	}
	if b, err := os.ReadFile(rec + ".captions.ass"); err != nil || !strings.Contains(string(b), "PlayResX: 1080") {
		t.Errorf("the ASS file was not given to ffmpeg: %v %q", err, b)
	}
}

func TestCutFallsBackToLineCaptions(t *testing.T) {
	rec := fakeFFmpeg(t)
	out := filepath.Join(t.TempDir(), "clip.mp4")
	if _, err := Cut(context.Background(), "in.mp4", 1, 4, out, Captions{SRT: "1\n00:00:00,000 --> 00:00:01,000\nline\n\n", Burn: true}); err != nil {
		t.Fatal(err)
	}
	args, _ := os.ReadFile(rec + ".args")
	if !strings.Contains(string(args), "subtitles=captions.srt") || strings.Contains(string(args), "ass=") {
		t.Errorf("ffmpeg arguments:\n%s", args)
	}
}

func TestCutWithoutCaptionsHasNoFilter(t *testing.T) {
	rec := fakeFFmpeg(t)
	out := filepath.Join(t.TempDir(), "clip.mp4")
	if _, err := Cut(context.Background(), "in.mp4", 1, 4, out, Captions{}); err != nil {
		t.Fatal(err)
	}
	args, _ := os.ReadFile(rec + ".args")
	if strings.Contains(string(args), "-vf") {
		t.Errorf("a clip without captions got a video filter:\n%s", args)
	}
}

// An ffmpeg without the ass filter (no libass) still cuts the clip, without
// burned captions, and writes the captions as an .srt beside it.
func TestCutWithoutAssFilterWritesSRT(t *testing.T) {
	rec := fakeFFmpeg(t)
	t.Setenv("FAKE_NO_ASS", "1")
	out := filepath.Join(t.TempDir(), "clip.mp4")
	srt := "1\n00:00:00,000 --> 00:00:01,000\nline\n\n"
	res, err := Cut(context.Background(), "in.mp4", 1, 4, out, Captions{SRT: srt, ASS: "[Script Info]\n", Burn: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.Burned || res.SRT != strings.TrimSuffix(out, ".mp4")+".srt" {
		t.Error("reported burned captions without the ass filter")
	}
	args, _ := os.ReadFile(rec + ".args")
	if strings.Contains(string(args), "-vf") {
		t.Errorf("a caption filter was passed:\n%s", args)
	}
	if b, err := os.ReadFile(strings.TrimSuffix(out, ".mp4") + ".srt"); err != nil || string(b) != srt {
		t.Errorf("no .srt beside the clip: %v %q", err, b)
	}
}

func TestCanBurnCaptions(t *testing.T) {
	fakeFFmpeg(t)
	if !CanBurnCaptions(context.Background()) {
		t.Error("ffmpeg with the ass filter: want true")
	}
	t.Setenv("FAKE_NO_ASS", "1")
	resetFilters()
	if CanBurnCaptions(context.Background()) {
		t.Error("ffmpeg without the ass filter: want false")
	}
}

// A probe that was cancelled says nothing about ffmpeg, so its "no" is not
// kept: the next call with a live context asks again.
func TestCanBurnCaptionsDoesNotKeepACancelledProbe(t *testing.T) {
	fakeFFmpeg(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if CanBurnCaptions(ctx) {
		t.Error("a cancelled probe answered true")
	}
	if !CanBurnCaptions(context.Background()) {
		t.Error("ffmpeg with the ass filter: want true after a cancelled probe")
	}
}

// The .srt beside a clip is written only once the cut worked: a cut that
// fails leaves no .srt of a clip that is not there.
func TestFailedCutLeavesNoSRT(t *testing.T) {
	fakeFFmpeg(t)
	t.Setenv("FAKE_NO_ASS", "1")
	t.Setenv("FAKE_FAIL", "1")
	out := filepath.Join(t.TempDir(), "clip.mp4")
	if _, err := Cut(context.Background(), "in.mp4", 1, 4, out, Captions{SRT: "1\n00:00:00,000 --> 00:00:01,000\nline\n\n", ASS: "[Script Info]\n", Burn: true}); err == nil {
		t.Fatal("the cut should fail")
	}
	if _, err := os.Stat(strings.TrimSuffix(out, ".mp4") + ".srt"); !os.IsNotExist(err) {
		t.Errorf("a failed cut left an .srt: %v", err)
	}
}

// Without Burn the captions are saved beside the clip, never burned in,
// whatever this ffmpeg can do.
func TestCutCaptionsAsFile(t *testing.T) {
	rec := fakeFFmpeg(t)
	out := filepath.Join(t.TempDir(), "clip.mp4")
	srt := "1\n00:00:00,000 --> 00:00:01,000\nline\n\n"
	res, err := Cut(context.Background(), "in.mp4", 1, 4, out, Captions{SRT: srt, ASS: "[Script Info]\n"})
	if err != nil {
		t.Fatal(err)
	}
	args, _ := os.ReadFile(rec + ".args")
	if res.Burned || strings.Contains(string(args), "-vf") {
		t.Errorf("captions burned without Burn:\n%s", args)
	}
	if b, err := os.ReadFile(res.SRT); err != nil || string(b) != srt {
		t.Errorf("no .srt beside the clip: %v %q", err, b)
	}
}
