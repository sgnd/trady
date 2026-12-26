package media

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// needFFmpeg skips a test without ffmpeg, except where CI sets
// TRADY_REQUIRE_FFMPEG=1: there it fails.
func needFFmpeg(t *testing.T) string {
	t.Helper()
	ffmpeg, _ := LookPath()
	if ffmpeg == "" {
		if os.Getenv("TRADY_REQUIRE_FFMPEG") == "1" {
			t.Fatal("ffmpeg is required here")
		}
		t.Skip("ffmpeg not installed")
	}
	return ffmpeg
}

func makeSample(t *testing.T, ffmpeg, path string, args ...string) {
	t.Helper()
	cmd := exec.Command(ffmpeg, append(append([]string{"-hide_banner", "-loglevel", "error", "-y"}, args...), path)...)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("make %s: %v\n%s", filepath.Base(path), err, b)
	}
}

// Burst and cut are where the 10-minute sample is loud and where its
// picture changes, in seconds.
const (
	sampleBurst = 200
	sampleCut   = 420
)

// TestSignalsOnATenMinuteRecording reads loudness and scene changes of a
// generated 10-minute recording with one ffmpeg run each, and the moments
// they find cover the loud burst (200 to 203 s) and the cut (420 s). The
// time of each run is logged.
func TestSignalsOnATenMinuteRecording(t *testing.T) {
	ffmpeg := needFFmpeg(t)
	src := filepath.Join(t.TempDir(), "ten.mp4")
	makeSample(t, ffmpeg, src,
		"-f", "lavfi", "-i", "testsrc2=size=640x360:rate=25:duration=420,format=yuv420p[a];testsrc=size=640x360:rate=25:duration=180,format=yuv420p[b];[a][b]concat=n=2:v=1:a=0",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=600,volume='if(between(t,200,203),1,0.05)':eval=frame",
		"-shortest", "-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p", "-c:a", "aac")
	ctx := context.Background()

	began := time.Now()
	loud, err := Loudness(ctx, src)
	t.Logf("loudness of 10 minutes: %v", time.Since(began).Round(time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	began = time.Now()
	scene, err := SceneChanges(ctx, src)
	t.Logf("scene changes of 10 minutes: %v", time.Since(began).Round(time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	if len(loud) < 599 || len(loud) > 601 || loud[sampleBurst+1] != 1 {
		t.Fatalf("loudness: %d seconds, %v at the burst; want 600 and 1", len(loud), loud[sampleBurst+1])
	}
	for i, p := range loud {
		if (i < sampleBurst-1 || i > sampleBurst+4) && p > 0 {
			t.Fatalf("loudness: %v at %d s, away from the burst", p, i)
		}
	}
	// scdet scores every frame, so the scene signal covers the recording;
	// a run that read nothing fails here, not with zeros
	if len(scene) < 599 || len(scene) > 601 || scene[sampleCut] <= 0.5 {
		t.Fatalf("scene: %d seconds, %v at the cut; want 600 and over 0.5", len(scene), scene[min(sampleCut, len(scene)-1)])
	}
	for i, p := range scene {
		if i != sampleCut && p > 0 {
			t.Fatalf("scene: %v at %d s, away from the cut", p, i)
		}
	}

	segs := flatTalk(600)
	for name, c := range map[string]struct {
		sig Signals
		at  float64
	}{
		"loudness": {Signals{Parts: map[Signal][]float64{SignalLoudness: loud}}, sampleBurst + 1},
		"scene":    {Signals{Parts: map[Signal][]float64{SignalScene: scene}}, sampleCut},
	} {
		ms := ScoreMoments("p", segs, "", 1, nil, c.sig)
		if len(ms) != 1 || ms[0].StartSec > c.at || ms[0].EndSec <= c.at+0.5 {
			t.Errorf("%s: moments %+v; want one over %v s", name, ms, c.at)
		}
	}
	both := Signals{Parts: map[Signal][]float64{SignalLoudness: loud, SignalScene: scene}}
	peaks := PeakMoments("p", both, 600, 3)
	if len(peaks) != 2 || peaks[0].StartSec > sampleBurst || peaks[0].EndSec < sampleBurst+3 || peaks[1].StartSec > sampleCut || peaks[1].EndSec <= sampleCut {
		t.Errorf("peaks %+v; want one over the burst and one over the cut", peaks)
	}
}

// A recording without sound has no loudness, and one without a picture no
// scene changes: each is an error that says why, not a crash.
func TestSignalsOfAMissingStream(t *testing.T) {
	ffmpeg := needFFmpeg(t)
	dir := t.TempDir()
	picture, sound := filepath.Join(dir, "picture.mp4"), filepath.Join(dir, "sound.m4a")
	makeSample(t, ffmpeg, picture, "-f", "lavfi", "-i", "testsrc=size=160x120:rate=10:duration=3", "-c:v", "libx264", "-pix_fmt", "yuv420p")
	makeSample(t, ffmpeg, sound, "-f", "lavfi", "-i", "anullsrc=duration=3", "-c:a", "aac")
	ctx := context.Background()
	if _, err := Loudness(ctx, picture); !errors.Is(err, ErrNoSound) {
		t.Errorf("loudness of a picture only: %v, want ErrNoSound", err)
	}
	if _, err := Loudness(ctx, sound); !errors.Is(err, ErrSilent) {
		t.Errorf("loudness of silence: %v, want ErrSilent", err)
	}
	if _, err := SceneChanges(ctx, sound); !errors.Is(err, ErrNoPicture) {
		t.Errorf("scene of sound only: %v, want ErrNoPicture", err)
	}
}

// Without ffmpeg on PATH, a signal says so.
func TestSignalsWithoutFFmpeg(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	if _, err := Loudness(context.Background(), "x.mp4"); !errors.Is(err, ErrNoFFmpeg) {
		t.Errorf("loudness: %v, want ErrNoFFmpeg", err)
	}
	if _, err := SceneChanges(context.Background(), "x.mp4"); !errors.Is(err, ErrNoFFmpeg) {
		t.Errorf("scene: %v, want ErrNoFFmpeg", err)
	}
}
