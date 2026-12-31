package media

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sgnd/trady/internal/inventory"
)

// TestCutPhoneRecordingReal cuts a portrait recording as a phone stores
// it, a 640x360 picture with a quarter-turn rotation, with captions of
// long words. Probe and the clip are both 360x640, and the captions stay
// between the side margins on more than one line. Laid out for 640x360 on
// one line, they ran off both sides. CI sets TRADY_REQUIRE_FFMPEG=1, so
// the test runs there; its ffmpeg has libass.
func TestCutPhoneRecordingReal(t *testing.T) {
	ffmpeg, ffprobe := LookPath()
	if ffmpeg == "" || ffprobe == "" {
		if os.Getenv("TRADY_REQUIRE_FFMPEG") == "1" {
			t.Fatal("ffmpeg and ffprobe are required here")
		}
		t.Skip("ffmpeg or ffprobe not installed")
	}
	freshFilters(t)
	dir := t.TempDir()
	flat, src, clip := filepath.Join(dir, "flat.mp4"), filepath.Join(dir, "phone.mp4"), filepath.Join(dir, "clip.mp4")
	for _, args := range [][]string{
		{"-y", "-f", "lavfi", "-i", "color=black:size=640x360:rate=25:duration=3", "-c:v", "libx264", "-pix_fmt", "yuv420p", flat},
		{"-y", "-display_rotation:v:0", "90", "-i", flat, "-c", "copy", src},
	} {
		if b, err := exec.Command(ffmpeg, args...).CombinedOutput(); err != nil {
			t.Fatalf("make the recording: %v\n%s", err, b)
		}
	}
	got, err := Probe(context.Background(), src)
	if err != nil || got.Width != 360 || got.Height != 640 {
		t.Fatalf("the recording: %+v, %v; want 360x640", got, err)
	}
	var words []inventory.Word
	for i := range 4 {
		words = append(words, inventory.Word{Text: "internationalization", StartSec: 0.5 * float64(i), EndSec: 0.5 * float64(i+1)})
	}
	segs := []inventory.Segment{{EndSec: 2, Text: "x", Words: words}}
	parts := []Span{{0, 2}}
	res, err := Cut(context.Background(), CutJob{Src: src, Parts: parts, Out: clip, Frame: FrameOriginal, NoSound: true,
		Captions: Captions{ASS: ASS(segs, parts, got.Width, got.Height, DefaultStyle), Burn: true}})
	if err != nil {
		t.Fatal(err)
	}
	cut, err := Probe(context.Background(), clip)
	if err != nil || cut.Width != 360 || cut.Height != 640 {
		t.Fatalf("the clip: %+v, %v; want 360x640", cut, err)
	}
	if !res.Burned {
		if os.Getenv("TRADY_REQUIRE_FFMPEG") == "1" {
			t.Fatal("CI's ffmpeg has libass: captions must be burned in")
		}
		t.Skip("this ffmpeg has no libass")
	}
	frame, err := exec.Command(ffmpeg, "-v", "error", "-ss", "1", "-i", clip, "-frames:v", "1", "-f", "rawvideo", "-pix_fmt", "gray", "-").Output()
	if err != nil || len(frame) != 360*640 {
		t.Fatalf("read a frame: %v, %d bytes", err, len(frame))
	}
	left, right, top, bottom := 360, -1, 640, -1
	for i, v := range frame {
		if v > 120 {
			x, y := i%360, i/360
			left, right, top, bottom = min(left, x), max(right, x), min(top, y), max(bottom, y)
		}
	}
	box := fmt.Sprintf("the captions cover x %d to %d, y %d to %d of 360x640", left, right, top, bottom)
	size := pixels(360, DefaultStyle.SizePercent)
	if left < 360/16-2 || right > 360-360/16+2 || bottom-top < 2*size {
		t.Errorf("%s; want them between the side margins, on more than one line", box)
	}
}

// TestProbeSizeIsTheClipsReal cuts a Matroska recording that has a ROTATE
// tag and no display matrix: ffmpeg does not turn it, so Probe gives the
// size the clip has. Same skip rule as TestCutPhoneRecordingReal.
func TestProbeSizeIsTheClipsReal(t *testing.T) {
	ffmpeg, ffprobe := LookPath()
	if ffmpeg == "" || ffprobe == "" {
		if os.Getenv("TRADY_REQUIRE_FFMPEG") == "1" {
			t.Fatal("ffmpeg and ffprobe are required here")
		}
		t.Skip("ffmpeg or ffprobe not installed")
	}
	dir := t.TempDir()
	src, clip := filepath.Join(dir, "tagged.mkv"), filepath.Join(dir, "clip.mp4")
	if b, err := exec.Command(ffmpeg, "-y", "-f", "lavfi", "-i", "color=black:size=320x180:rate=25:duration=1",
		"-c:v", "libx264", "-pix_fmt", "yuv420p", "-metadata:s:v:0", "ROTATE=90", src).CombinedOutput(); err != nil {
		t.Fatalf("make the recording: %v\n%s", err, b)
	}
	tags, err := exec.Command(ffprobe, "-v", "error", "-show_entries", "stream_tags", src).Output()
	if err != nil || !strings.Contains(strings.ToUpper(string(tags)), "ROTATE=90") {
		t.Fatalf("the recording has no ROTATE tag: %v %s", err, tags)
	}
	if _, err := Cut(context.Background(), CutJob{Src: src, Parts: []Span{{0, 1}}, Out: clip, Frame: FrameOriginal, NoSound: true}); err != nil {
		t.Fatal(err)
	}
	got, err := Probe(context.Background(), src)
	cut, cerr := Probe(context.Background(), clip)
	if err != nil || cerr != nil || got.Width != cut.Width || got.Height != cut.Height {
		t.Errorf("Probe says %dx%d (%v), the clip is %dx%d (%v)", got.Width, got.Height, err, cut.Width, cut.Height, cerr)
	}
}
