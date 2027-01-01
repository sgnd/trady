package media

import (
	"context"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/sgnd/trady/internal/inventory"
)

// pauseTalk says two words from 10 to 12 s and three from 15 to 18 s.
func pauseTalk() []inventory.Segment {
	return []inventory.Segment{
		{StartSec: 10, EndSec: 12, Text: "One secret.", Words: []inventory.Word{{Text: "One", StartSec: 10, EndSec: 11}, {Text: "secret.", StartSec: 11, EndSec: 12}}},
		{StartSec: 15, EndSec: 18, Text: "Never four five.", Words: []inventory.Word{{Text: "Never", StartSec: 15, EndSec: 16}, {Text: "four", StartSec: 16, EndSec: 17}, {Text: "five.", StartSec: 17, EndSec: 18}}},
	}
}

func TestPauses(t *testing.T) {
	timed := pauseTalk()
	// whisper-cli stretches a word over the pause after or before it
	stretched := pauseTalk()
	stretched[0].Words[1].EndSec, stretched[0].EndSec = 15, 15
	soft := pauseTalk()
	soft[1].Words[0].StartSec = 12.5
	soft[1].Words[0].EndSec = 13.5
	imported := []inventory.Segment{{StartSec: 10, EndSec: 18, Text: "One secret. Never four five."}}
	mixed := append(pauseTalk(), inventory.Segment{StartSec: 13, EndSec: 14, Text: "no times"})
	cut := []Span{{12.1505, 14.8405}} // 0.15 s stay on each side, and the length is whole hundredths
	for _, c := range []struct {
		name   string
		segs   []inventory.Segment
		silent []Span
		want   []Span
	}{
		{"a pause between words", timed, []Span{{12, 15}}, cut},
		{"a word stretched over it", stretched, []Span{{12, 15}}, cut},
		{"shorter than a pause", timed, []Span{{12, 12.69}}, nil},
		{"just a pause", timed, []Span{{12, 12.71}}, []Span{{12.1505, 12.5505}}},
		{"no silence", timed, nil, nil},
		{"at the start of the clip", timed, []Span{{5, 9.9}}, nil},
		{"at the end of the clip", timed, []Span{{18.1, 20}}, nil},
		{"a soft word in it", soft, []Span{{12, 15}}, nil},
		{"no word times", imported, []Span{{12, 15}}, nil},
		{"a segment without word times in it", mixed, []Span{{12, 15}}, nil},
		{"no transcript", nil, []Span{{12, 15}}, nil},
	} {
		got := Pauses(c.segs, 5, 20, c.silent)
		if !slices.EqualFunc(got, c.want, func(a, b Span) bool { return near(a.Start, b.Start) && near(a.End, b.End) }) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

// A time after a cut plays earlier by its length, one inside it plays
// where the cut is, and the way back gives the time in the recording.
func TestPlayedAndRecorded(t *testing.T) {
	cuts := []Span{{12, 14}, {20, 21}}
	for _, c := range [][2]float64{{5, 5}, {12, 12}, {13, 12}, {14, 12}, {15, 13}, {20.5, 18}, {30, 27}} {
		if got := playedAt(c[0], cuts); !near(got, c[1]) {
			t.Errorf("%v s plays at %v, want %v", c[0], got, c[1])
		}
	}
	for _, c := range [][2]float64{{5, 5}, {13, 15}, {17.5, 19.5}, {27, 30}} {
		if got := recordedAt(c[0], cuts); !near(got, c[1]) {
			t.Errorf("%v s was recorded at %v, want %v", c[0], got, c[1])
		}
	}
	if p := Played(Span{5, 30}, cuts); !near(p.End-p.Start, 22) {
		t.Errorf("played %v, want 22 s", p)
	}
}

// Captions run on the clock of what is left: the words after a pause come
// earlier by its length, each once, and the transcript itself stays.
func TestCaptionsWithoutPauses(t *testing.T) {
	segs := pauseTalk()
	cuts := []Span{{12.1505, 14.8405}}
	segsPlayed := PlayedSegments(segs, 5, 20, cuts)
	parts := []Span{Played(Span{5, 20}, cuts)}
	want := "1\n00:00:05,000 --> 00:00:07,000\nOne secret.\n\n2\n00:00:07,310 --> 00:00:10,310\nNever four five.\n\n"
	if got := SRT(segsPlayed, parts); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	ass := ASS(segsPlayed, parts, 0, 0, DefaultStyle)
	if !strings.Contains(ass, "Dialogue: 0,0:00:07.31,0:00:10.31,") || strings.Count(ass, "Never") != 1 {
		t.Errorf("word captions:\n%s", ass)
	}
	if segs[1].StartSec != 15 || segs[1].Words[0].StartSec != 15 {
		t.Error("PlayedSegments changed the transcript")
	}
}

const (
	pauseVideo = "select='not(gte(t,7.1505)*lt(t,9.8405))',setpts='PTS-gte(T,9.8405)*2.69/TB'"
	pauseAudio = "aresample=48000:async=1:first_pts=0,asetnsamples=480,aselect='not(gte(n,715.05)*lt(n,984.05))',asetpts=N/SR/TB"
)

// The pauses go before the frame, the captions and the loudness, in one
// span and in each part of a joined clip.
func TestCutPausesArguments(t *testing.T) {
	rec := fakeFFmpeg(t)
	cut := func(job CutJob) []string {
		t.Helper()
		job.Src, job.Out, job.Cuts = "in.mp4", filepath.Join(t.TempDir(), "clip.mp4"), []Span{{12.1505, 14.8405}}
		_ = os.Remove(rec + ".args")
		if _, err := Cut(context.Background(), job); err != nil {
			t.Fatal(err)
		}
		return argLines(t, rec+".args")
	}
	after := func(args []string, flag string) string {
		if i := slices.Index(args, flag); i >= 0 && i+1 < len(args) {
			return args[i+1]
		}
		return ""
	}
	args := cut(CutJob{Parts: []Span{{5, 20}}, Frame: FrameCrop, Loudness: true})
	if !slices.Equal(args[3:7], []string{"-ss", "5.000", "-t", "15.000"}) || after(args, "-vf") != pauseVideo+","+FrameCrop.Filter() || after(args, "-af") != pauseAudio+","+Loudnorm {
		t.Errorf("one span:\n%s", strings.Join(args, "\n"))
	}
	args = cut(CutJob{Parts: []Span{{5, 20}}, NoPicture: true})
	if after(args, "-vf") != "" || after(args, "-af") != pauseAudio {
		t.Errorf("no picture:\n%s", strings.Join(args, "\n"))
	}
	// the teaser from 16 s on has no pause; the moment has
	args = cut(CutJob{Parts: []Span{{16, 18}, {5, 20}}})
	want := "[1:v]" + pauseVideo + "[pv1];[1:a]" + pauseAudio + "[pa1];[0:v][0:a][pv1][pa1]concat=n=2:v=1:a=1[v][a]"
	if got := after(args, "-filter_complex"); got != want {
		t.Errorf("joined:\n%s\nwant\n%s", got, want)
	}
}

// ffmpeg refuses an expression nested about 100 deep, so the sum of many
// pauses is built in pairs.
func TestManyPausesStayShallow(t *testing.T) {
	var cuts []Span
	for i := range 200 {
		cuts = append(cuts, Span{float64(i) + 0.2005, float64(i) + 0.6005})
	}
	video, _ := pauseFilters(Span{0, 300}, cuts)
	depth, deepest := 0, 0
	for _, r := range video {
		switch r {
		case '(':
			depth++
			deepest = max(deepest, depth)
		case ')':
			depth--
		}
	}
	if deepest > 12 || depth != 0 || strings.Count(video, "lt(t,") != 200 {
		t.Errorf("%d deep, %d open, %d pauses", deepest, depth, strings.Count(video, "lt(t,"))
	}
}

// A clip whose sound or picture kept the pauses fails and is not put in
// place; one ffprobe gives no length of is kept, and says it was not
// checked.
func TestCutChecksThatThePausesAreOut(t *testing.T) {
	for _, c := range []struct {
		name, streams string
		unchecked     bool
		fails         string
	}{
		{"both are out", `{"codec_type":"video","duration":"12.36","nb_frames":"309"},{"codec_type":"audio","duration":"12.33"}`, false, ""},
		{"the sound kept them", `{"codec_type":"video","duration":"12.36","nb_frames":"309"},{"codec_type":"audio","duration":"15.0"}`, false, "its sound is 15.0 s long, not 12.3 s"},
		{"the picture kept them", `{"codec_type":"video","duration":"15.0","nb_frames":"375"},{"codec_type":"audio","duration":"12.33"}`, false, "its picture is 15.0 s long, not 12.3 s"},
		{"one frame a second", `{"codec_type":"video","duration":"13.0","nb_frames":"13"}`, false, ""},
		{"no length", ``, true, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			fakeFFmpeg(t)
			bin := t.TempDir()
			if err := os.WriteFile(filepath.Join(bin, "ffprobe"), []byte("#!/bin/sh\necho '{\"streams\":["+c.streams+"]}'\n"), 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
			out := filepath.Join(t.TempDir(), "clip.mp4")
			res, err := Cut(context.Background(), CutJob{Src: "in.mp4", Parts: []Span{{5, 20}}, Cuts: []Span{{12.1505, 14.8405}}, Out: out})
			_, there := os.Stat(out)
			if c.fails != "" {
				if err == nil || !strings.Contains(err.Error(), c.fails) || there == nil {
					t.Errorf("error %v, clip in place: %v; want %q and none", err, there == nil, c.fails)
				}
				return
			}
			if err != nil || there != nil || res.PausesUnchecked != c.unchecked {
				t.Errorf("%v, %+v; want unchecked %v", err, res, c.unchecked)
			}
		})
	}
}

// With a real ffmpeg, picture and sound stay together after each cut. The
// recording is a tone at 0 to 2, 4 to 6 and 8 to 12 s, and white while the
// second tone sounds. CI sets TRADY_REQUIRE_FFMPEG=1 so the test runs there.
func TestCutPausesReal(t *testing.T) {
	ffmpeg, _ := LookPath()
	if ffmpeg == "" {
		if os.Getenv("TRADY_REQUIRE_FFMPEG") == "1" {
			t.Fatal("ffmpeg is required here")
		}
		t.Skip("ffmpeg not installed")
	}
	ctx, dir := context.Background(), t.TempDir()
	src := filepath.Join(dir, "in.mp4")
	gen := exec.Command(ffmpeg, "-y", "-f", "lavfi", "-i", "color=black:size=320x240:rate=25:duration=12,drawbox=color=white:t=fill:enable='between(t,4,5.99)'",
		"-f", "lavfi", "-i", "sine=frequency=440:sample_rate=44100:duration=12,volume='1-between(t,2,4)-between(t,6,8)':eval=frame",
		"-c:v", "libx264", "-c:a", "aac", src)
	if b, err := gen.CombinedOutput(); err != nil {
		t.Fatalf("make sample: %v\n%s", err, b)
	}
	word := func(from, to float64) inventory.Segment {
		return inventory.Segment{StartSec: from, EndSec: to, Text: "la", Words: []inventory.Word{{Text: "la", StartSec: from, EndSec: to}}}
	}
	segs := []inventory.Segment{word(0.5, 2), word(4, 6), word(8, 11)}
	silent, err := Silences(ctx, src, 0, 12)
	if err != nil {
		t.Fatal(err)
	}
	cuts := Pauses(segs, 0, 12, silent)
	if len(cuts) != 2 {
		t.Fatalf("pauses %v in the silences %v, want 2", cuts, silent)
	}
	for name, c := range map[string]struct {
		parts []Span
		shift float64 // where the moment starts in the clip
	}{"one span": {[]Span{{0, 12}}, 0}, "after a teaser": {[]Span{{8.5, 10.5}, {0, 12}}, 2}} {
		clip := filepath.Join(dir, strings.ReplaceAll(name, " ", "-")+".mp4")
		if res, err := Cut(ctx, CutJob{Src: src, Parts: c.parts, Cuts: cuts, Out: clip}); err != nil || res.PausesUnchecked {
			t.Fatalf("%s: %+v, %v", name, res, err)
		}
		played := Played(Span{0, 12}, cuts)
		got, err := Probe(ctx, clip)
		if err != nil || math.Abs(got.DurationSec-c.shift-played.End) > 0.1 {
			t.Errorf("%s: %v s, %v; want %.2f", name, got.DurationSec, err, c.shift+played.End)
		}
		on, off := c.shift+playedAt(4, cuts), c.shift+playedAt(6, cuts)
		heard, err := Silences(ctx, clip, 0, 14)
		if err != nil || len(heard) < 2 || math.Abs(heard[0].End-on) > 0.08 || math.Abs(heard[1].Start-off) > 0.08 {
			t.Errorf("%s: silences %v, %v; want the second tone from %.2f to %.2f", name, heard, err, on, off)
		}
		b, err := exec.Command(ffmpeg, "-hide_banner", "-nostats", "-i", clip, "-vf", "blackdetect=d=0.1", "-an", "-f", "null", "-").CombinedOutput()
		black := regexp.MustCompile(`black_start:([0-9.]+) black_end:([0-9.]+)`).FindAllStringSubmatch(string(b), -1)
		if err != nil || len(black) != 2 {
			t.Fatalf("%s: black %v, %v", name, black, err)
		}
		white, _ := strconv.ParseFloat(black[0][2], 64)
		dark, _ := strconv.ParseFloat(black[1][1], 64)
		if math.Abs(white-on) > 0.08 || math.Abs(dark-off) > 0.08 {
			t.Errorf("%s: white from %v to %v; want %s", name, white, dark, fmt.Sprintf("%.2f to %.2f", on, off))
		}
	}
}
