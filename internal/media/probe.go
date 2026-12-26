// Package media probes and cuts local video with ffprobe/ffmpeg when present.
package media

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/sgnd/trady/internal/inventory"
	"github.com/sgnd/trady/internal/store"
)

func LookPath() (ffmpeg, ffprobe string) {
	ffmpeg, _ = exec.LookPath("ffmpeg")
	ffprobe, _ = exec.LookPath("ffprobe")
	return ffmpeg, ffprobe
}

func Probe(ctx context.Context, path string) (inventory.Source, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return inventory.Source{}, err
	}
	st, err := os.Stat(abs)
	if err != nil {
		return inventory.Source{}, err
	}
	if st.IsDir() {
		return inventory.Source{}, fmt.Errorf("path is a directory: %s", abs)
	}
	out := inventory.Source{Path: abs}
	_, ffprobe := LookPath()
	if ffprobe == "" {
		out.ProbeNote = "ffprobe not found; duration unknown"
		return out, nil
	}
	cmd := exec.CommandContext(ctx, ffprobe, "-v", "quiet", "-protocol_whitelist", "file", "-print_format", "json", "-show_format", "-show_streams", abs)
	cmd.Env = store.ChildEnv()
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	if err := cmd.Run(); err != nil {
		out.ProbeNote = "ffprobe failed: " + strings.TrimSpace(buf.String())
		return out, nil
	}
	var raw struct {
		Format struct {
			Duration string `json:"duration"`
		} `json:"format"`
		Streams []struct {
			CodecType string `json:"codec_type"`
			CodecName string `json:"codec_name"`
			Width     int    `json:"width"`
			Height    int    `json:"height"`
		} `json:"streams"`
	}
	if err := json.Unmarshal(buf.Bytes(), &raw); err != nil {
		out.ProbeNote = "ffprobe json parse failed"
		return out, nil
	}
	if d, err := strconv.ParseFloat(raw.Format.Duration, 64); err == nil {
		out.DurationSec = d
	}
	for _, s := range raw.Streams {
		if s.CodecType == "video" {
			out.Width, out.Height, out.Codec = s.Width, s.Height, s.CodecName
			break
		}
	}
	return out, nil
}

// input are ffmpeg's arguments that read the recording src: through the
// file protocol only, so a recording that is a playlist cannot make ffmpeg
// open anything but local files.
func input(src string) []string {
	return []string{"-protocol_whitelist", "file", "-i", src}
}

// Captions are the captions of one clip: ASS (word by word) when it is
// not empty, else SRT (one line per spoken segment). With Burn they go into
// the picture when this ffmpeg has libass, else, and without Burn, the SRT
// is saved beside the clip.
type Captions struct {
	ASS  string
	SRT  string
	Burn bool
}

// CutResult says where the captions of a clip went: burned into it, or the
// .srt beside it (its path), or nowhere.
type CutResult struct {
	Burned bool
	SRT    string
}

// SRTPath is the path of the .srt beside the clip at clipPath.
func SRTPath(clipPath string) string {
	return strings.TrimSuffix(clipPath, filepath.Ext(clipPath)) + ".srt"
}

// Cut extracts [start,end) seconds to outPath as MP4 (re-encode for
// reliability) in frame f, with its captions drawn on that frame. The .srt beside the clip is written only
// once the cut worked, so a failed cut leaves no file.
//
// ffmpeg and the .srt write into a new folder of trady's own beside the
// clip, and the finished files are then moved into place (place): no write
// goes through a link that is at, or comes to, the clip's or the .srt's
// name. A file there is replaced only with replace.
func Cut(ctx context.Context, src string, start, end float64, outPath string, f Frame, caps Captions, replace bool) (CutResult, error) {
	var res CutResult
	ffmpeg, _ := LookPath()
	if ffmpeg == "" {
		return res, fmt.Errorf("ffmpeg not found in PATH")
	}
	if end <= start {
		return res, fmt.Errorf("end must be after start")
	}
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return res, err
	}
	absOut, err := filepath.Abs(outPath)
	if err != nil {
		return res, err
	}
	work, err := os.MkdirTemp(filepath.Dir(absOut), ".trady-cut-")
	if err != nil {
		return res, err
	}
	defer os.RemoveAll(work)
	tmpOut := filepath.Join(work, "clip"+filepath.Ext(absOut))
	args := append([]string{"-y", "-ss", fmt.Sprintf("%.3f", start)}, input(src)...)
	args = append(args, "-t", fmt.Sprintf("%.3f", end-start))
	dir := ""
	var filters []string
	if vf := f.Filter(); vf != "" {
		filters = append(filters, vf)
	}
	burn := caps.Burn && (caps.ASS != "" || caps.SRT != "") && CanBurnCaptions(ctx)
	if burn {
		// ffmpeg filter arguments need escaping for most paths, so the
		// captions file gets a plain name in its own folder instead.
		dir, err = os.MkdirTemp("", "trady-captions-")
		if err != nil {
			return res, err
		}
		defer os.RemoveAll(dir)
		if caps.ASS != "" {
			if err := os.WriteFile(filepath.Join(dir, "captions.ass"), []byte(caps.ASS), 0o600); err != nil {
				return res, err
			}
			filters = append(filters, "ass=captions.ass")
		} else {
			if err := os.WriteFile(filepath.Join(dir, "captions.srt"), []byte(caps.SRT), 0o600); err != nil {
				return res, err
			}
			filters = append(filters, "subtitles=captions.srt:force_style='"+f.lineCaptionStyle()+"'")
		}
	}
	if len(filters) > 0 {
		// the frame first, so the captions are drawn on the clip's picture
		args = append(args, "-vf", strings.Join(filters, ","))
	}
	args = append(args,
		"-c:v", "libx264", "-preset", "veryfast", "-crf", "23",
		"-c:a", "aac", "-movflags", "+faststart",
		tmpOut,
	)
	if err := run(ctx, dir, ffmpeg, args...); err != nil {
		return res, err
	}
	if err := place(tmpOut, absOut, replace); err != nil {
		return res, err
	}
	if burn {
		res.Burned = true
		return res, nil
	}
	if caps.SRT != "" {
		tmp := filepath.Join(work, "captions.srt")
		if err := os.WriteFile(tmp, []byte(caps.SRT), 0o600); err != nil {
			return res, err
		}
		if err := place(tmp, SRTPath(absOut), replace); err != nil {
			return res, err
		}
		res.SRT = SRTPath(absOut)
	}
	return res, nil
}

// WriteFile writes data to path the way Cut writes a clip: into a new
// folder of Trady's own beside it first (.trady-cut-*), then moved into
// place, never through a link. A file at path is replaced only with
// replace. The file is the owner's only (0600), as the .srt is.
func WriteFile(path string, data []byte, replace bool) error {
	work, err := os.MkdirTemp(filepath.Dir(path), ".trady-cut-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	tmp := filepath.Join(work, filepath.Base(path))
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return place(tmp, path, replace)
}

// afterLook runs in place between the look at path and the move; a test
// puts a file there at that moment.
var afterLook = func(path string) {}

// place moves the finished file tmp to path, and never writes through a
// link at path. A regular file at path is replaced only with replace;
// anything else there stops it, and stays as it is.
func place(tmp, path string, replace bool) error {
	fi, err := os.Lstat(path)
	switch {
	case err == nil && !fi.Mode().IsRegular():
		return fmt.Errorf("%s is not a regular file, so Trady does not write over it", path)
	case err == nil && !replace:
		return fmt.Errorf("%s is there already, so Trady does not write over it", path)
	case err != nil && !errors.Is(err, fs.ErrNotExist):
		return err
	}
	afterLook(path)
	if replace {
		// a rename replaces the name, a link too, and writes through none
		return os.Rename(tmp, path)
	}
	// a hard link is made only where no name is, so a file or link that
	// came after the look above stays as it is
	err = os.Link(tmp, path)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, fs.ErrExist):
		return fmt.Errorf("%s is there already, so Trady does not write over it", path)
	}
	// a file system without hard links
	return os.Rename(tmp, path)
}

// Silences gives the silent spans of src between from and to seconds, as
// ffmpeg's silencedetect finds them: below -35 dB for 0.1 s or more.
func Silences(ctx context.Context, src string, from, to float64) ([]Span, error) {
	ffmpeg, _ := LookPath()
	if ffmpeg == "" {
		return nil, fmt.Errorf("ffmpeg not found in PATH")
	}
	args := append([]string{"-hide_banner", "-nostats", "-ss", fmt.Sprintf("%.3f", from)}, input(src)...)
	args = append(args, "-t", fmt.Sprintf("%.3f", to-from), "-vn", "-af", "silencedetect=n=-35dB:d=0.1", "-f", "null", "-")
	cmd := exec.CommandContext(ctx, ffmpeg, args...)
	cmd.Env = store.ChildEnv()
	var errb bytes.Buffer
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("ffmpeg silencedetect: %w", err)
	}
	return parseSilences(errb.String(), from, to), nil
}

// parseSilences reads the silencedetect lines in the stderr of an ffmpeg
// run over [from, to] of a recording, as spans of that recording. A
// silence still going at the end of the run ends at to.
func parseSilences(stderr string, from, to float64) []Span {
	var spans []Span
	open := false
	clamp := func(v float64) float64 { return min(max(from+v, from), to) }
	for _, line := range strings.Split(stderr, "\n") {
		if !strings.HasPrefix(line, "[silencedetect") {
			continue // the recording's own metadata tags are printed too
		}
		if v, ok := silenceValue(line, "silence_start: "); ok {
			spans = append(spans, Span{clamp(v), to})
			open = true
		} else if v, ok := silenceValue(line, "silence_end: "); ok && open {
			spans[len(spans)-1].End = clamp(v)
			open = false
		}
	}
	return spans
}

// silenceValue is the number after key in line.
func silenceValue(line, key string) (float64, bool) {
	_, rest, ok := strings.Cut(line, key)
	if !ok {
		return 0, false
	}
	f := strings.Fields(rest)
	if len(f) == 0 {
		return 0, false
	}
	v, err := strconv.ParseFloat(f[0], 64)
	return v, err == nil
}

// SuggestMoments builds evenly spaced placeholder moments when AI scoring is not available.
func SuggestMoments(sourceID string, durationSec float64) []inventory.Moment {
	if durationSec <= 0 {
		durationSec = 60
	}
	const clipLen = 45.0
	var out []inventory.Moment
	n := int(durationSec / 90)
	if n < 1 {
		n = 1
	}
	if n > MaxMoments {
		n = MaxMoments
	}
	cats := []string{"story", "quotable", "informational", "hot take"}
	for i := 0; i < n; i++ {
		start := float64(i) * (durationSec / float64(n))
		end := start + clipLen
		if end > durationSec {
			end = durationSec
		}
		if end-start < 5 {
			continue
		}
		score := 90 - i*5
		if score < 50 {
			score = 50
		}
		out = append(out, inventory.Moment{
			SourceID: sourceID,
			Title:    fmt.Sprintf("Moment %d", i+1),
			Category: cats[i%len(cats)],
			Score:    score,
			StartSec: start,
			EndSec:   end,
		})
	}
	return out
}

// Default timeout for probe/cut.
func WithTimeout(parent context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(parent, 10*time.Minute)
}

var (
	filtersMu sync.Mutex
	filters   = map[string]bool{} // by the path of the ffmpeg that answered
)

// CanBurnCaptions reports whether the ffmpeg on PATH has the ass and
// subtitles filters (libass). The answer is kept for the life of the
// process, per ffmpeg, except one from a probe that ctx cancelled: that says
// nothing about ffmpeg.
func CanBurnCaptions(ctx context.Context) bool {
	ffmpeg, _ := LookPath()
	if ffmpeg == "" {
		return false
	}
	filtersMu.Lock()
	defer filtersMu.Unlock()
	if ok, known := filters[ffmpeg]; known {
		return ok
	}
	cmd := exec.CommandContext(ctx, ffmpeg, "-hide_banner", "-filters") // #nosec G204 -- ffmpeg from PATH, fixed arguments
	cmd.Env = store.ChildEnv()
	b, err := cmd.Output()
	if ctx.Err() != nil {
		return false
	}
	ok := err == nil && hasFilter(string(b), "ass") && hasFilter(string(b), "subtitles")
	filters[ffmpeg] = ok
	return ok
}

// hasFilter finds name as the second field of a line of `ffmpeg -filters`.
func hasFilter(list, name string) bool {
	for _, line := range strings.Split(list, "\n") {
		if f := strings.Fields(line); len(f) >= 2 && f[1] == name {
			return true
		}
	}
	return false
}
