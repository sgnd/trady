package media

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestSuggestMoments(t *testing.T) {
	cases := []struct {
		dur  float64
		want int
	}{
		{0, 1}, // unknown duration falls back to 60s
		{60, 1},
		{900, 8}, // capped at 8
		{10000, 8},
	}
	for _, c := range cases {
		ms := SuggestMoments("p", c.dur)
		if len(ms) != c.want {
			t.Fatalf("dur %v: got %d moments, want %d", c.dur, len(ms), c.want)
		}
		for _, m := range ms {
			// a window nothing analysed gets no score and no category
			if m.SourceID != "p" || m.EndSec <= m.StartSec || m.Score != 0 || m.Category != NoCategory {
				t.Fatalf("dur %v: bad moment %+v", c.dur, m)
			}
			if c.dur > 0 && m.EndSec > c.dur {
				t.Fatalf("dur %v: moment ends past the source: %+v", c.dur, m)
			}
		}
	}
}

func TestSuggestMomentsTooShort(t *testing.T) {
	if ms := SuggestMoments("p", 3); len(ms) != 0 {
		t.Fatalf("3s source: want no moments, got %d", len(ms))
	}
}

// probeWith puts an ffprobe on PATH that runs body, and returns a file to
// probe.
func probeWith(t *testing.T, body string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell script stand-in")
	}
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "ffprobe"), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	file := filepath.Join(t.TempDir(), "talk.mp4")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	return file
}

// ffprobe exits 1 on a file it cannot read: the file is no recording. Any
// other code is about ffprobe, not the file.
func TestProbeExitCode(t *testing.T) {
	for _, c := range []struct {
		code string
		want error
	}{
		{"1", ErrNotMedia},
		{"2", ErrProbeFailed},
	} {
		file := probeWith(t, "exit "+c.code)
		if _, err := Probe(context.Background(), file); !errors.Is(err, c.want) {
			t.Errorf("exit %s: %v, want %v", c.code, err, c.want)
		}
	}
}

// A probe stopped by its context says nothing of the file: the recording
// is kept with a note, and no error.
func TestProbeCancelled(t *testing.T) {
	file := probeWith(t, "exit 2")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	got, err := Probe(ctx, file)
	if err != nil || got.ProbeNote != "ffprobe failed: context canceled" {
		t.Errorf("cancelled probe: %+v, %v", got, err)
	}
}

// ffprobe gives the stored size and, for a phone recording, a rotation:
// ffmpeg turns the picture upright, so a quarter turn swaps width and
// height. An older ffprobe has the rotate tag only.
func TestProbeTurnsTheSizeUpright(t *testing.T) {
	for _, c := range []struct {
		name, stream string
		w, h         int
	}{
		{"no rotation", ``, 1920, 1080},
		{"-90", `,"side_data_list":[{"side_data_type":"Display Matrix","rotation":-90}]`, 1080, 1920},
		{"90 after other side data", `,"side_data_list":[{"side_data_type":"CPB properties"},{"side_data_type":"Display Matrix","rotation":90}]`, 1080, 1920},
		{"270", `,"side_data_list":[{"side_data_type":"Display Matrix","rotation":270}]`, 1080, 1920},
		{"180", `,"side_data_list":[{"side_data_type":"Display Matrix","rotation":180}]`, 1920, 1080},
		{"the tag of an older ffprobe", `,"tags":{"rotate":"90"}`, 1080, 1920},
		{"the matrix before the tag", `,"tags":{"rotate":"90"},"side_data_list":[{"side_data_type":"Display Matrix","rotation":0}]`, 1920, 1080},
		{"a tag that is no number", `,"tags":{"rotate":"up"}`, 1920, 1080},
	} {
		file := probeWith(t, `echo '{"format":{"duration":"12"},"streams":[{"codec_type":"video","codec_name":"hevc","width":1920,"height":1080`+c.stream+`}]}'`)
		got, err := Probe(context.Background(), file)
		if err != nil || got.Width != c.w || got.Height != c.h || got.DurationSec != 12 {
			t.Errorf("%s: %+v, %v; want %dx%d", c.name, got, err, c.w, c.h)
		}
	}
}
