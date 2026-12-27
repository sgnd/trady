package cli

import (
	"io"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sgnd/trady/internal/inventory"
	"github.com/sgnd/trady/internal/media"
	"github.com/sgnd/trady/internal/out"
)

// A wrong value of --loudness stops before a run starts, with USAGE.
func TestClipCreateLoudnessFlag(t *testing.T) {
	ctx, _ := withVideo(t)
	fakeFFmpegWithLibass(t)
	for _, v := range []string{"yes", "ON", "-14"} {
		code, env := trady(t, "clip", "create", "ep1", "--loudness", v)
		cd, msg, _ := errorOf(env)
		if code != out.ExitUsage || cd != codeUsage || !strings.Contains(msg, "--loudness is on or off, not") {
			t.Errorf("--loudness %q: exit %d, %v", v, code, env)
		}
	}
	if runs, _ := inventory.ListRuns(ctx); len(runs) != 0 {
		t.Errorf("a wrong flag started a run: %v", runs)
	}
}

// The dry run says the loudness: off by default, with no text line; on,
// with the filter, and a teaser's graph brings the joined sound to it.
func TestClipCreateLoudnessDryRun(t *testing.T) {
	withVideo(t)
	fakeFFmpegWithLibass(t)
	to := filepath.Join(t.TempDir(), "out")
	code, env := trady(t, "clip", "create", "ep1", "--to", to, "--dry-run")
	if d := dataOf(env); code != 0 || d["loudness"] != "off" {
		t.Fatalf("default: exit %d, %v", code, env)
	}
	if _, text, _ := tradyText(t, "clip", "create", "ep1", "--to", to, "--dry-run"); strings.Contains(text, "loudness") {
		t.Errorf("default dry run text:\n%s", text)
	}
	args := []string{"clip", "create", "ep1", "--to", to, "--loudness", "on", "--teaser", "on", "--dry-run"}
	code, env = trady(t, args...)
	graph := media.TeaserGraph(media.FrameOriginal, false, true)
	if d := dataOf(env); code != 0 || d["loudness"] != "on" || d["graph"] != graph || !strings.Contains(graph, "[a0]"+media.Loudnorm+"[a]") {
		t.Errorf("--loudness on: exit %d, %v", code, env)
	}
	if _, text, _ := tradyText(t, args...); !strings.Contains(text, "\nloudness: one level, ffmpeg filter "+media.Loudnorm) {
		t.Errorf("dry run text:\n%s", text)
	}
}

// --loudness on passes loudnorm to ffmpeg; the result and the sidecar say
// so. Without it the sidecar has no loudness.
func TestClipCreateLoudnessRun(t *testing.T) {
	_, m, to := withSpeech(t)
	rec := recordArgs(t)
	code, env := trady(t, "clip", "create", "ep1", "--to", to, "--loudness", "on")
	if code != 0 || resultOf(env)["loudness"] != "on" {
		t.Fatalf("exit %d: %v", code, env)
	}
	args := argsOf(t, rec)
	if i := slices.Index(args, "-af"); i < 0 || args[i+1] != media.Loudnorm {
		t.Errorf("ffmpeg arguments:\n%s", strings.Join(args, "\n"))
	}
	if sc := sidecarOf(t, to, m); sc.Loudness != media.Loudnorm {
		t.Errorf("sidecar loudness %q", sc.Loudness)
	}
	if code, env := trady(t, "clip", "create", "ep1", "--to", to, "--overwrite"); code != 0 || resultOf(env)["loudness"] != "off" {
		t.Fatalf("exit %d: %v", code, env)
	}
	if sc := sidecarOf(t, to, m); sc.Loudness != "" {
		t.Errorf("sidecar loudness %q without --loudness", sc.Loudness)
	}
}

// A run started before --loudness existed has no --loudness in its flags:
// its sound stays as it is.
func TestClipWorkWithoutLoudnessFlag(t *testing.T) {
	ctx, src := withVideo(t)
	fakeFFmpegWithLibass(t)
	rec := recordArgs(t)
	flags := map[string]string{"--to": filepath.Join(t.TempDir(), "out"), "--style": media.DefaultStyle.Name, "--captions": captionsOff}
	res := clipWork(ctx, src, flags, &runLog{w: io.Discard})
	if res.err != nil || res.data.(clipCreateData).Loudness != modeOff {
		t.Fatalf("result %+v", res)
	}
	if args := argsOf(t, rec); slices.Contains(args, "-af") {
		t.Errorf("ffmpeg arguments:\n%s", strings.Join(args, "\n"))
	}
}
