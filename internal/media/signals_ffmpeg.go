package media

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"os/exec"
	"strconv"
	"strings"

	"github.com/sgnd/trady/internal/store"
)

// ErrNoFFmpeg says ffmpeg is not on PATH.
var ErrNoFFmpeg = errors.New("ffmpeg not found in PATH")

// Why a local signal could not be read. Each wraps what ffmpeg said.
var (
	ErrNoSound   = errors.New("ffmpeg could not read the sound of the recording")
	ErrNoPicture = errors.New("ffmpeg could not read the picture of the recording")
	ErrSilent    = errors.New("the recording has no sound above silence")
	// ffmpeg ran but printed nothing Trady reads: never silent zeros
	ErrNoLoudness = errors.New("ffmpeg gave no loudness reading for the recording")
	ErrNoScenes   = errors.New("ffmpeg gave no scene score for the recording")
)

// Loudness reads the loudness signal of the recording src in one ffmpeg
// run: ebur128's momentary loudness (every 100 ms over the last 400 ms),
// the loudest of each second, as parts (loudnessParts).
func Loudness(ctx context.Context, src string) ([]float64, error) {
	var lufs []float64
	err := ffmpegLines(ctx, loudnessArgs(src), func(r io.Reader) { lufs = parseLoudness(r) })
	if err != nil {
		return nil, signalErr(ErrNoSound, err)
	}
	if len(lufs) == 0 {
		return nil, ErrNoLoudness
	}
	parts := loudnessParts(lufs)
	if parts == nil {
		return nil, ErrSilent
	}
	return parts, nil
}

// SceneChanges reads the scene signal of the recording src in one ffmpeg
// run: scdet's scene score of every frame, the highest of each second, as
// parts (sceneParts). A run that gives no score at all is ErrNoScenes.
func SceneChanges(ctx context.Context, src string) ([]float64, error) {
	var scores []float64
	err := ffmpegLines(ctx, sceneArgs(src), func(r io.Reader) { scores = parseScenes(r) })
	if err != nil {
		return nil, signalErr(ErrNoPicture, err)
	}
	if len(scores) == 0 {
		return nil, ErrNoScenes
	}
	return sceneParts(scores), nil
}

// signalErr is the error of a signal ffmpeg could not read: ErrNoFFmpeg as
// it is, else why with what ffmpeg said.
func signalErr(why, err error) error {
	if errors.Is(err, ErrNoFFmpeg) {
		return err
	}
	return fmt.Errorf("%w: %v", why, err)
}

// loudnessArgs are ffmpeg's arguments that print the momentary loudness
// of src's sound, and decode nothing else.
func loudnessArgs(src string) []string {
	args := append([]string{"-hide_banner", "-nostats"}, input(src)...)
	return append(args, "-vn", "-sn", "-dn", "-af", "ebur128", "-f", "null", "-")
}

// sceneArgs are ffmpeg's arguments that print the scene score of every
// frame of src's picture, and decode nothing else. scdet prints a frame
// whose score reaches its threshold; at 0 that is every frame (ffmpeg 6.1
// on; before 6.1 a frame with a score of exactly 0 is left out), so a run
// that read the picture always prints scores.
func sceneArgs(src string) []string {
	args := append([]string{"-hide_banner", "-nostats"}, input(src)...)
	return append(args, "-an", "-sn", "-dn", "-vf", "scdet=threshold=0", "-f", "null", "-")
}

// ffmpegLines runs ffmpeg with args and hands its stderr to read as it
// comes, so a long recording's lines are never held at once. A failed
// run gives the end of what ffmpeg said.
func ffmpegLines(ctx context.Context, args []string, read func(io.Reader)) error {
	ffmpeg, _ := LookPath()
	if ffmpeg == "" {
		return ErrNoFFmpeg
	}
	cmd := exec.CommandContext(ctx, ffmpeg, args...) // #nosec G204 -- ffmpeg from PATH, an argument list, no shell
	cmd.Env = store.ChildEnv()
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	tail := &tailBuffer{max: 500}
	read(io.TeeReader(stderr, tail))
	_, _ = io.Copy(tail, stderr) // read keeps the pipe open to its end; this drains what is left
	if err := cmd.Wait(); err != nil {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(tail.String()))
	}
	return nil
}

// tailBuffer keeps the last max bytes written to it.
type tailBuffer struct {
	bytes.Buffer
	max int
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	n, _ := t.Buffer.Write(p)
	if over := t.Len() - t.max; over > 0 {
		t.Next(over)
	}
	return n, nil
}

// parseLoudness reads ebur128's lines in ffmpeg's stderr as the loudest
// momentary loudness of each second, in LUFS; a second without a reading
// is -Inf. Other lines (the recording's own tags among them) and readings
// that are not finite or not in the first 48 hours are skipped.
func parseLoudness(r io.Reader) []float64 {
	var lufs []float64
	_ = eachLine(r, func(line []byte, err error) error {
		if err != nil || !filterLine(line, "ebur128") {
			return nil
		}
		s := string(line)
		t, ok1 := numberAfter(s, " t:")
		m, ok2 := numberAfter(s, " M:")
		if !ok1 || !ok2 || t < 0 || t >= maxSignalSeconds {
			return nil
		}
		sec := int(t)
		for len(lufs) <= sec {
			lufs = append(lufs, math.Inf(-1))
		}
		lufs[sec] = max(lufs[sec], m)
		return nil
	})
	return lufs
}

// parseScenes reads scdet's lines in ffmpeg's stderr as the highest scene
// score of each second, 0 where none is. Other lines, scores outside 0 to
// 100 and times not in the first 48 hours are skipped.
func parseScenes(r io.Reader) []float64 {
	var scores []float64
	_ = eachLine(r, func(line []byte, err error) error {
		if err != nil || !filterLine(line, "scdet") {
			return nil
		}
		s := string(line)
		score, ok1 := numberAfter(s, "lavfi.scd.score:")
		t, ok2 := numberAfter(s, "lavfi.scd.time:")
		if !ok1 || !ok2 || score < 0 || score > 100 || t < 0 || t >= maxSignalSeconds {
			return nil
		}
		sec := int(t)
		for len(scores) <= sec {
			scores = append(scores, 0)
		}
		scores[sec] = max(scores[sec], score)
		return nil
	})
	return scores
}

// filterLine says whether line is one the filter printed itself. ffmpeg
// names the filter in its log as [Parsed_scdet_0 @ 0x...] or, where the
// filter logs with its own context (scdet up to ffmpeg 8), as
// [scdet @ 0x...]. A tag of the recording is printed indented, so it
// cannot start a line this way.
func filterLine(line []byte, filter string) bool {
	return bytes.HasPrefix(line, []byte("[Parsed_"+filter+"_")) || bytes.HasPrefix(line, []byte("["+filter+" @ "))
}

// numberAfter is the finite number after key in line, before the next
// space or comma.
func numberAfter(line, key string) (float64, bool) {
	_, rest, ok := strings.Cut(line, key)
	if !ok {
		return 0, false
	}
	f := strings.Fields(rest)
	if len(f) == 0 {
		return 0, false
	}
	v, err := strconv.ParseFloat(strings.TrimSuffix(f[0], ","), 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, false
	}
	return v, true
}
