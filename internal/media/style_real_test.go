package media

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestCutStylesReal cuts a generated recording once per built-in style
// with a real ffmpeg, with word captions and a heading in that style, in a
// vertical frame, and reads back a 1080x1920 clip. CI sets
// TRADY_REQUIRE_FFMPEG=1 so the test runs there, and its ffmpeg has
// libass, so both layers must be burned in: libass accepts each style's
// file. Elsewhere it is skipped when ffmpeg is missing, and an ffmpeg
// without libass cuts without burning. Where the text lands in the picture
// is not measured.
func TestCutStylesReal(t *testing.T) {
	ffmpeg, ffprobe := LookPath()
	if ffmpeg == "" || ffprobe == "" {
		if os.Getenv("TRADY_REQUIRE_FFMPEG") == "1" {
			t.Fatal("ffmpeg and ffprobe are required here")
		}
		t.Skip("ffmpeg or ffprobe not installed")
	}
	freshFilters(t)
	dir := t.TempDir()
	src := filepath.Join(dir, "src.mp4")
	gen := exec.Command(ffmpeg, "-y", "-f", "lavfi", "-i", "testsrc=size=640x360:rate=25:duration=4",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=4", "-shortest",
		"-c:v", "libx264", "-pix_fmt", "yuv420p", "-c:a", "aac", src)
	if b, err := gen.CombinedOutput(); err != nil {
		t.Fatalf("make sample: %v\n%s", err, b)
	}
	w, h := FrameCrop.Size(0, 0)
	for _, st := range Styles {
		t.Run(st.Name, func(t *testing.T) {
			st := st.ForFrame(FrameCrop)
			clip := filepath.Join(dir, "out", st.Name+".mp4")
			job := CutJob{Src: src, Parts: []Span{{0.5, 4}}, Out: clip, Frame: FrameCrop,
				Captions: Captions{ASS: ASS(pinWords, []Span{{0.5, 4}}, w, h, st), Burn: true},
				Heading:  HeadingASS("Why it failed", 0, HeadingUntil(st.Heading.ForSec, 3.5), w, h, FrameCrop, st)}
			res, err := Cut(context.Background(), job)
			if err != nil {
				t.Fatal(err)
			}
			if os.Getenv("TRADY_REQUIRE_FFMPEG") == "1" && (!res.Burned || !res.Heading) {
				t.Fatalf("CI's ffmpeg has libass: captions burned %v, heading burned %v", res.Burned, res.Heading)
			}
			got, err := Probe(context.Background(), clip)
			if err != nil || got.Width != 1080 || got.Height != 1920 || got.DurationSec < 3 || got.DurationSec > 4 {
				t.Errorf("clip %+v, %v; want 1080x1920, 3.5 s", got, err)
			}
		})
	}
}
