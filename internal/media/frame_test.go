package media

import (
	"context"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sgnd/trady/internal/inventory"
)

func TestParseFrame(t *testing.T) {
	cases := []struct {
		in   string
		want Frame
		ok   bool
	}{
		{"", FrameOriginal, true},
		{"original", FrameOriginal, true},
		{"crop", FrameCrop, true},
		{"blur", FrameBlur, true},
		{"source", "", false},
		{"vertical", "", false},
		{"Crop", "", false},
		{"crop ", "", false},
	}
	for _, c := range cases {
		got, ok := ParseFrame(c.in)
		if got != c.want || ok != c.ok {
			t.Errorf("ParseFrame(%q) = %q, %v; want %q, %v", c.in, got, ok, c.want, c.ok)
		}
	}
}

// The filter of each frame, written out by hand: the recording's own frame
// has none, crop fills 1080x1920 and cuts the sides off, blur puts the whole
// picture in the middle of a blurred copy of itself that fills 1080x1920.
// Both first make the pixels square (scale=iw*sar:ih), so a recording with
// wide pixels (1440x1080 shown as 16:9) is not squeezed.
func TestFrameFilter(t *testing.T) {
	cases := map[Frame]string{
		FrameOriginal: "",
		"":            "",
		FrameCrop:     "scale=iw*sar:ih,setsar=1,scale=1080:1920:force_original_aspect_ratio=increase,crop=1080:1920,setsar=1",
		FrameBlur: "scale=iw*sar:ih,setsar=1,split[back][front];" +
			"[back]scale=1080:1920:force_original_aspect_ratio=increase,crop=1080:1920,boxblur=20:2[blurred];" +
			"[front]scale=1080:1920:force_original_aspect_ratio=decrease[sharp];" +
			"[blurred][sharp]overlay=(W-w)/2:(H-h)/2,setsar=1",
	}
	for f, want := range cases {
		if got := f.Filter(); got != want {
			t.Errorf("%q filter:\n got %s\nwant %s", f, got, want)
		}
	}
}

func TestFrameSize(t *testing.T) {
	cases := []struct {
		f          Frame
		w, h       int
		wantW, wnH int
	}{
		{FrameOriginal, 1920, 1080, 1920, 1080},
		{FrameOriginal, 0, 0, 0, 0},
		{FrameCrop, 1920, 1080, 1080, 1920},
		{FrameBlur, 640, 480, 1080, 1920},
		{FrameBlur, 0, 0, 1080, 1920},
	}
	for _, c := range cases {
		if w, h := c.f.Size(c.w, c.h); w != c.wantW || h != c.wnH {
			t.Errorf("%q.Size(%d, %d) = %dx%d, want %dx%d", c.f, c.w, c.h, w, h, c.wantW, c.wnH)
		}
	}
}

// In a vertical frame the captions stand a quarter of the height above the
// bottom, clear of the buttons a phone app lays over the lower part, and
// over the blurred band under the picture in blur. A style that stands
// higher keeps its own margin; the recording's own frame keeps the style.
func TestStyleForFrame(t *testing.T) {
	if got := DefaultStyle.ForFrame(FrameOriginal); got != DefaultStyle {
		t.Errorf("source frame changed the style: %+v", got)
	}
	for _, f := range []Frame{FrameCrop, FrameBlur} {
		if got := DefaultStyle.ForFrame(f).MarginPercent; got != 25 {
			t.Errorf("%q: margin %v%%, want 25%%", f, got)
		}
	}
	high := DefaultStyle
	high.MarginPercent = 40
	if got := high.ForFrame(FrameCrop).MarginPercent; got != 40 {
		t.Errorf("a style at 40%% moved to %v%%", got)
	}
	if DefaultStyle.MarginPercent != 8 {
		t.Errorf("ForFrame changed the built-in style: %+v", DefaultStyle)
	}
}

// Word captions of a vertical clip are laid out on a 1080x1920 canvas: text
// 6% of the width (65 px) high, 480 px above the bottom.
func TestVerticalWordCaptions(t *testing.T) {
	segs := []inventory.Segment{{StartSec: 1, EndSec: 3, Text: "Hello there", Words: []inventory.Word{
		{Text: "Hello", StartSec: 1, EndSec: 2}, {Text: "there", StartSec: 2, EndSec: 3}}}}
	w, h := FrameCrop.Size(1920, 1080)
	ass := ASS(segs, 0, 5, w, h, DefaultStyle.ForFrame(FrameCrop))
	for _, want := range []string{"PlayResX: 1080\n", "PlayResY: 1920\n", "Style: Default,Arial,65,", ",2,67,67,480,1\n"} {
		if !strings.Contains(ass, want) {
			t.Errorf("ASS lacks %q:\n%s", want, ass)
		}
	}
}

// The frame's filter comes before the captions, so the captions are drawn
// on the vertical picture, in one -vf.
func TestCutFrameFilterBeforeCaptions(t *testing.T) {
	cases := []struct {
		name string
		f    Frame
		caps Captions
		want string
	}{
		{"crop, no captions", FrameCrop, Captions{}, FrameCrop.Filter()},
		{"blur, no captions", FrameBlur, Captions{}, FrameBlur.Filter()},
		{"crop, word captions", FrameCrop, Captions{ASS: "[Script Info]\n", Burn: true}, FrameCrop.Filter() + ",ass=captions.ass"},
		{"blur, line captions", FrameBlur, Captions{SRT: "1\n00:00:00,000 --> 00:00:01,000\nline\n\n", Burn: true},
			FrameBlur.Filter() + ",subtitles=captions.srt:force_style='FontSize=10,Outline=1,MarginV=72'"},
		{"crop, captions as a file", FrameCrop, Captions{SRT: "1\n00:00:00,000 --> 00:00:01,000\nline\n\n"}, FrameCrop.Filter()},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rec := fakeFFmpeg(t)
			out := filepath.Join(t.TempDir(), "clip.mp4")
			if _, err := Cut(context.Background(), "in.mp4", 1, 4, out, c.f, c.caps, false); err != nil {
				t.Fatal(err)
			}
			args := argLines(t, rec+".args")
			i := slices.Index(args, "-vf")
			if i < 0 || i+1 >= len(args) || args[i+1] != c.want {
				t.Fatalf("ffmpeg arguments:\n%s\nwant -vf %s", strings.Join(args, "\n"), c.want)
			}
			if strings.Count(strings.Join(args, "\n"), "-vf") != 1 {
				t.Errorf("more than one -vf:\n%s", strings.Join(args, "\n"))
			}
		})
	}
}

// The recording's own frame passes ffmpeg the whole argument list it got
// before frames existed, written out by hand: with line captions, with word
// captions and without captions. The last argument is the clip in Trady's
// own folder beside the target.
func TestCutOriginalFrameKeepsTheOldArguments(t *testing.T) {
	const srt = "1\n00:00:00,000 --> 00:00:01,000\nline\n\n"
	head := []string{"-y", "-ss", "1.000", "-protocol_whitelist", "file", "-i", "in.mp4", "-t", "3.000"}
	tail := []string{"-c:v", "libx264", "-preset", "veryfast", "-crf", "23", "-c:a", "aac", "-movflags", "+faststart"}
	cases := []struct {
		name string
		caps Captions
		vf   []string
	}{
		{"line captions", Captions{SRT: srt, Burn: true}, []string{"-vf", "subtitles=captions.srt:force_style='FontSize=18,Outline=2,MarginV=40'"}},
		{"word captions", Captions{ASS: "[Script Info]\n", SRT: srt, Burn: true}, []string{"-vf", "ass=captions.ass"}},
		{"no captions", Captions{}, nil},
		{"captions as a file", Captions{SRT: srt}, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rec := fakeFFmpeg(t)
			out := filepath.Join(t.TempDir(), "clip.mp4")
			if _, err := Cut(context.Background(), "in.mp4", 1, 4, out, FrameOriginal, c.caps, false); err != nil {
				t.Fatal(err)
			}
			args := argLines(t, rec+".args")
			want := slices.Concat(head, c.vf, tail)
			last := args[len(args)-1]
			if !slices.Equal(args[:len(args)-1], want) || filepath.Base(last) != "clip.mp4" ||
				!strings.HasPrefix(filepath.Base(filepath.Dir(last)), ".trady-cut-") || filepath.Dir(filepath.Dir(last)) != filepath.Dir(out) {
				t.Errorf("ffmpeg arguments:\n%s\nwant:\n%s\n<%s/.trady-cut-*/clip.mp4>", strings.Join(args, "\n"), strings.Join(want, "\n"), filepath.Dir(out))
			}
		})
	}
}

// TestCutVerticalReal cuts a 4:3 and a 16:9 recording into both vertical
// frames with a real ffmpeg, with word captions, and reads back a 1080x1920
// clip. CI sets TRADY_REQUIRE_FFMPEG=1 so the test runs there, and its
// ffmpeg has libass, so the captions are burned in after the frame's filter;
// elsewhere it is skipped when ffmpeg is missing.
func TestCutVerticalReal(t *testing.T) {
	cutVerticalReal(t, []string{"320x240", "640x360"}, "")
}

// TestCutVerticalRealWidePixels cuts a recording of 1440x1080 wide pixels
// (sample aspect 4:3, shown as 16:9) into both vertical frames. Its picture
// is a white disc, round when its pixels are shown 4:3 wide, in the middle.
// In the clip the disc must be as wide as it is high: a picture whose pixels
// were taken as square comes out squeezed, 3/4 as wide as high. It is cut
// without captions, so nothing is drawn over the disc. Same skip rule as
// TestCutVerticalReal.
func TestCutVerticalRealWidePixels(t *testing.T) {
	cutVerticalReal(t, []string{"1440x1080"}, "setsar=4/3")
}

func cutVerticalReal(t *testing.T, sizes []string, sar string) {
	t.Helper()
	ffmpeg, ffprobe := LookPath()
	if ffmpeg == "" || ffprobe == "" {
		if os.Getenv("TRADY_REQUIRE_FFMPEG") == "1" {
			t.Fatal("ffmpeg and ffprobe are required here")
		}
		t.Skip("ffmpeg or ffprobe not installed")
	}
	freshFilters(t)
	dir := t.TempDir()
	segs := []inventory.Segment{{StartSec: 0.5, EndSec: 2, Text: "Hello there", Words: []inventory.Word{
		{Text: "Hello", StartSec: 0.5, EndSec: 1.2}, {Text: "there.", StartSec: 1.2, EndSec: 2}}}}
	for _, size := range sizes {
		src := filepath.Join(dir, size+".mp4")
		video := "testsrc=size=" + size + ":rate=25:duration=3"
		if sar != "" {
			// a white disc on black, half the height across when the pixels are shown 4:3 wide
			video = "color=black:size=" + size + ":rate=25:duration=3,format=gray," +
				"geq=lum='if(lte(hypot((X-W/2)*4/3\\,Y-H/2)\\,H/4)\\,255\\,0)'," + sar
		}
		gen := exec.Command(ffmpeg, "-y", "-f", "lavfi", "-i", video,
			"-f", "lavfi", "-i", "sine=frequency=440:duration=3", "-shortest",
			"-c:v", "libx264", "-pix_fmt", "yuv420p", "-c:a", "aac", src)
		if b, err := gen.CombinedOutput(); err != nil {
			t.Fatalf("make sample: %v\n%s", err, b)
		}
		for _, f := range []Frame{FrameCrop, FrameBlur} {
			clip := filepath.Join(dir, "out", size+"-"+string(f)+".mp4")
			w, h := f.Size(0, 0)
			caps := Captions{ASS: ASS(segs, 0.5, 2, w, h, DefaultStyle.ForFrame(f)), Burn: true}
			if sar != "" {
				// burned captions would cover the disc where it crosses
				// the caption band (in crop it reaches y 1440), and cut
				// the white run the disc is measured by
				caps = Captions{}
			}
			res, err := Cut(context.Background(), src, 0.5, 2, clip, f, caps, false)
			if err != nil {
				t.Fatalf("%s %s: %v", size, f, err)
			}
			if caps.Burn && !res.Burned && os.Getenv("TRADY_REQUIRE_FFMPEG") == "1" {
				t.Fatalf("%s %s: CI's ffmpeg has libass: captions must be burned in", size, f)
			}
			got, err := Probe(context.Background(), clip)
			if err != nil || got.Width != 1080 || got.Height != 1920 || got.DurationSec < 1 || got.DurationSec > 2 {
				t.Errorf("%s %s: clip %+v, %v; want 1080x1920, 1.5 s", size, f, got, err)
			}
			if sar != "" {
				checkRoundCircle(t, ffmpeg, clip, f)
			}
		}
	}
}

// checkRoundCircle reads the middle row and the middle column of the
// clip's first frame and measures the white disc on each, the run of white
// through the centre (so caption text further down does not count). A round
// disc is as wide as it is high, give or take 3%.
func checkRoundCircle(t *testing.T, ffmpeg, clip string, f Frame) {
	t.Helper()
	width := whiteRun(t, ffmpeg, clip, "crop=1080:1:0:960", 540)
	height := whiteRun(t, ffmpeg, clip, "crop=1:1920:540:0", 960)
	if height == 0 || math.Abs(float64(width-height)) > 0.03*float64(height) {
		t.Errorf("%s: the disc is %d wide and %d high: the picture is squeezed", f, width, height)
	}
}

// whiteRun is the length of the run of white pixels through centre on the
// one-pixel line crop cuts out of the clip's first frame.
func whiteRun(t *testing.T, ffmpeg, clip, crop string, centre int) int {
	t.Helper()
	line := filepath.Join(t.TempDir(), "line.gray")
	cmd := exec.Command(ffmpeg, "-y", "-protocol_whitelist", "file", "-i", clip, "-frames:v", "1",
		"-vf", "format=gray,"+crop, "-f", "rawvideo", line)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("read %s: %v\n%s", crop, err, b)
	}
	px, err := os.ReadFile(line)
	if err != nil || centre >= len(px) {
		t.Fatalf("%s: %d pixels, %v", crop, len(px), err)
	}
	lo, hi := centre, centre
	for lo > 0 && px[lo-1] > 128 {
		lo--
	}
	for hi < len(px)-1 && px[hi+1] > 128 {
		hi++
	}
	if px[centre] <= 128 {
		return 0
	}
	return hi - lo + 1
}
