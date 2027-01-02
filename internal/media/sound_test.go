package media

import (
	"context"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
)

func TestPacketTime(t *testing.T) {
	for _, tc := range []struct {
		name, out string
		want      float64
	}{
		{"a packet after the start", "#software: Lavf\n#tb 0: 1/1000\n#media_type 0: audio\n0,      11900,      12005,       23,      182, 0x1234\n", 12.005},
		{"a packet before the start", "#tb 0: 1/44100\n0, -1024, -1024, 1024, 182, 0x1234\n", -1024.0 / 44100},
		{"the first of two", "#tb 0: 1/10\n0, 5, 5, 1, 1, 0x1\n0, 9, 9, 1, 1, 0x1\n", 0.5},
		{"no packet", "#tb 0: 1/1000\n", math.Inf(1)},
		{"no time base", "0, 5, 5, 1, 1, 0x1\n", math.Inf(1)},
		{"nothing", "", math.Inf(1)},
	} {
		if got := packetTime([]byte(tc.out)); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestSoundFromStart(t *testing.T) {
	again := func(end string) []string {
		return []string{"-vn", "-t", end, "-protocol_whitelist", "file", "-i", "in.mkv"}
	}
	one := []string{"-y", "-ss", "5.000", "-protocol_whitelist", "file", "-i", "in.mkv", "-t", "3.000"}
	oneWant := append([]string{"-y", "-an", "-ss", "5.000", "-protocol_whitelist", "file", "-i", "in.mkv"}, append(again("8.000"), "-t", "3.000")...)
	const trim = "atrim=start=5.000:end=8.000,asetpts=PTS-5.000/TB"
	for _, tc := range []struct {
		name  string
		args  []string
		parts []Span
		want  []string
	}{
		{"no filter", one, []Span{{5, 8}}, append(slices.Clone(oneWant), "-af", trim)},
		{"a sound filter", append(slices.Clone(one), "-af", "loudnorm"), []Span{{5, 8}}, append(slices.Clone(oneWant), "-af", trim+",loudnorm")},
		{"a teaser, which ends last", []string{"-y", "-ss", "7.000", "-t", "2.000", "-i", "in.mkv", "-ss", "5.000", "-t", "3.000", "-i", "in.mkv",
			"-filter_complex", "[0:v][0:a][1:v][1:a]concat=n=2:v=1:a=1[v][a]", "-map", "[v]", "-map", "[a]"}, []Span{{7, 9}, {5, 8}},
			slices.Concat([]string{"-y", "-an", "-ss", "7.000", "-t", "2.000", "-i", "in.mkv", "-ss", "5.000", "-t", "3.000", "-i", "in.mkv"}, again("9.000"),
				[]string{"-filter_complex", "[2:a]atrim=start=7.000:end=9.000,asetpts=PTS-7.000/TB[whole0];[2:a]" + trim + "[whole1];" +
					"[0:v][whole0][1:v][whole1]concat=n=2:v=1:a=1[v][a]", "-map", "[v]", "-map", "[a]"})},
	} {
		if got := soundFromStart(tc.args, "in.mkv", tc.parts); !slices.Equal(got, tc.want) {
			t.Errorf("%s:\n%q\nwant\n%q", tc.name, got, tc.want)
		}
	}
}

// TestCutKeepsSoundReal cuts recordings whose picture makes ffmpeg's seek
// land after the sound: one whose first frame comes 5 s late, and one with
// a frame every 10 s, stored after the sound of its time. The sound beeps
// in every even second, so the clip shows which seconds it plays. CI sets
// TRADY_REQUIRE_FFMPEG=1, so the test runs there.
func TestCutKeepsSoundReal(t *testing.T) {
	ffmpeg, ffprobe := LookPath()
	if ffmpeg == "" || ffprobe == "" {
		if os.Getenv("TRADY_REQUIRE_FFMPEG") == "1" {
			t.Fatal("ffmpeg and ffprobe are required here")
		}
		t.Skip("ffmpeg or ffprobe not installed")
	}
	freshFilters(t)
	dir := t.TempDir()
	ctx := context.Background()
	beeps := []string{"-f", "lavfi", "-i", "aevalsrc=exprs='0.5*sin(880*2*PI*t)*lt(mod(t,2),1)':s=44100:d=40"}
	encode := []string{"-map", "0:v", "-map", "1:a", "-c:v", "libx264", "-pix_fmt", "yuv420p", "-c:a", "aac", "-fps_mode", "passthrough"}
	steady := []string{"-f", "lavfi", "-i", "testsrc=size=160x90:rate=10:duration=35"}
	slides := []string{"-f", "lavfi", "-i", "testsrc=size=160x90:rate=1/10:duration=40"}
	late := append([]string{"-itsoffset", "5"}, steady...)
	for _, rec := range []struct {
		name    string
		picture []string
		mux     []string
		lost    bool
	}{
		{"late.mp4", late, nil, true},
		{"late.mkv", late, nil, true},
		{"slides.mkv", slides, []string{"-max_interleave_delta", "1"}, true},
		{"steady.mp4", steady, nil, false},
		{"steady.mkv", steady, nil, false},
	} {
		t.Run(rec.name, func(t *testing.T) {
			src := filepath.Join(dir, rec.name)
			if b, err := exec.Command(ffmpeg, slices.Concat([]string{"-y", "-v", "error"}, rec.picture, beeps, encode, rec.mux, []string{src})...).CombinedOutput(); err != nil {
				t.Fatalf("make the recording: %v\n%s", err, b)
			}
			for _, tc := range []struct {
				name   string
				parts  []Span
				job    CutJob
				silent []Span
			}{
				{"from the start", []Span{{0, 7}}, CutJob{Frame: FrameOriginal}, []Span{{1, 2}, {3, 4}, {5, 6}}},
				{"from second 1", []Span{{1, 7}}, CutJob{Frame: FrameCrop}, []Span{{0, 1}, {2, 3}, {4, 5}}},
				{"with a teaser", []Span{{22, 24}, {1, 6}}, CutJob{Frame: FrameOriginal}, []Span{{1, 3}, {4, 5}, {6, 7}}},
				{"with one sound level", []Span{{1, 7}}, CutJob{Frame: FrameOriginal, Loudness: true}, []Span{{0, 1}, {2, 3}, {4, 5}}},
			} {
				if got := soundLost(ctx, ffmpeg, src, tc.parts); got != rec.lost {
					t.Errorf("%s: the seek loses sound: %v, want %v", tc.name, got, rec.lost)
				}
				job := tc.job
				job.Src, job.Parts, job.Out, job.Replace = src, tc.parts, filepath.Join(dir, "clip-"+rec.name+".mp4"), true
				if _, err := Cut(ctx, job); err != nil {
					t.Errorf("%s: %v", tc.name, err)
					continue
				}
				got, err := Silences(ctx, job.Out, 0, 7)
				same := err == nil && len(got) == len(tc.silent)
				for i := 0; same && i < len(got); i++ {
					same = math.Abs(got[i].Start-tc.silent[i].Start) < 0.15 && math.Abs(got[i].End-tc.silent[i].End) < 0.15
				}
				if !same {
					t.Errorf("%s: the clip is silent in %v (%v), want %v", tc.name, got, err, tc.silent)
				}
			}
		})
	}
}
