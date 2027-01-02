// Package media probes and cuts local video with ffprobe/ffmpeg when present.
package media

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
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

// ErrNotMedia is the error of Probe for a file that ffprobe read and found
// to be no recording: it cannot read it, or it has no sound and no picture.
var ErrNotMedia = errors.New("not a recording")

// ErrUnreadable is the error of Probe for a file Trady may not open, such
// as one without read permission.
var ErrUnreadable = errors.New("cannot open the file")

// ErrProbeFailed is the error of Probe when ffprobe ends in a way that
// says nothing of the file: it would not start, or it crashed.
var ErrProbeFailed = errors.New("ffprobe stopped before it read the file")

// Probe reads the length, size (upright, as it is shown) and codec of the
// recording at path with ffprobe. Without ffprobe, or when its output cannot be read, the
// recording is kept with a note. A file ffprobe cannot read, or one with
// no audio and no video stream, gives ErrNotMedia, with what it found; a
// file Trady may not open gives ErrUnreadable, and an ffprobe that would
// not start or crashed gives ErrProbeFailed.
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
	// a named pipe or a device can block an open with no time limit, so
	// only a regular file is opened
	if !st.Mode().IsRegular() {
		return inventory.Source{}, fmt.Errorf("%w: it is not a regular file", ErrUnreadable)
	}
	f, err := os.Open(abs)
	if err != nil {
		var pe *fs.PathError
		if errors.As(err, &pe) {
			err = pe.Err // the caller names the path
		}
		return inventory.Source{}, fmt.Errorf("%w: %v", ErrUnreadable, err)
	}
	f.Close()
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
		if ctx.Err() != nil { // stopped or out of time: says nothing of the file
			out.ProbeNote = "ffprobe failed: " + ctx.Err().Error()
			return out, nil
		}
		// ffprobe exits 1 on a file it cannot read; anything else (it would
		// not start, or a signal ended it) is about ffprobe, not the file
		var ee *exec.ExitError
		if !errors.As(err, &ee) || ee.ExitCode() != 1 {
			return out, fmt.Errorf("%w: %v", ErrProbeFailed, err)
		}
		out.ProbeNote = "ffprobe cannot read it as video or audio"
		return out, fmt.Errorf("%w: %s", ErrNotMedia, out.ProbeNote)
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
			rotation
		} `json:"streams"`
	}
	if err := json.Unmarshal(buf.Bytes(), &raw); err != nil {
		out.ProbeNote = "ffprobe json parse failed"
		return out, nil
	}
	if d, err := strconv.ParseFloat(raw.Format.Duration, 64); err == nil {
		out.DurationSec = d
	}
	hasStream := false
	for _, s := range raw.Streams {
		hasStream = hasStream || s.CodecType == "audio" || s.CodecType == "video"
		if s.CodecType == "video" {
			out.Width, out.Height, out.Codec = s.Width, s.Height, s.CodecName
			if s.quarterTurn() {
				out.Width, out.Height = s.Height, s.Width
			}
			break
		}
	}
	if !hasStream {
		out.ProbeNote = "it has no sound and no picture"
		return out, fmt.Errorf("%w: %s", ErrNotMedia, out.ProbeNote)
	}
	return out, nil
}

// rotation is how a player turns a stored picture, as ffprobe prints it:
// a phone stores a portrait recording as a landscape picture with a
// quarter turn. It is the display matrix only: ffmpeg does not turn a
// file that has just a rotate tag.
type rotation struct {
	SideData []struct {
		Rotation *float64 `json:"rotation"`
	} `json:"side_data_list"`
}

// quarterTurn says whether the picture is shown turned by 90 degrees
// either way. ffmpeg turns it upright before any filter, so the size
// Trady works with is the upright one.
func (r rotation) quarterTurn() bool {
	deg := 0.0
	for _, d := range r.SideData {
		if d.Rotation != nil {
			deg = *d.Rotation
		}
	}
	return math.Abs(math.Mod(math.Abs(deg), 180)-90) < 1 // the tolerance ffmpeg turns by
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

// CutResult says where the clip is, whether its captions are burned into
// it, where the .srt beside it is when there is one, and whether its
// heading is in it.
type CutResult struct {
	Clip    string // the clip's path once it is in place, also when its .srt then failed
	Burned  bool
	SRT     string
	Heading bool
	// PausesUnchecked says ffprobe gave no length, so whether ffmpeg took
	// job.Cuts out is not known.
	PausesUnchecked bool
}

// SRTPath is the path of the .srt beside the clip at clipPath.
func SRTPath(clipPath string) string {
	return strings.TrimSuffix(clipPath, filepath.Ext(clipPath)) + ".srt"
}

// CutJob is one clip to cut.
type CutJob struct {
	Src string // the recording
	// Parts are the spans of the recording the clip plays, in order: the
	// moment, or a teaser and then the moment.
	Parts []Span
	// Cuts are the pauses to take out of the parts (Pauses), in order, on
	// the recording's clock. The captions and the heading are timed on what
	// is left (Played).
	Cuts     []Span
	Out      string
	Frame    Frame
	Captions Captions // timed on the clip's own clock (ASS, SRT)
	Heading  string   // the heading as an ASS file (HeadingASS); "" for none
	// NoPicture says ffprobe found no picture in the recording: parts are
	// joined as sound only, and nothing is drawn.
	NoPicture bool
	// NoSound says the recording has a picture but no sound: parts are
	// joined as picture only, and there is no sound to bring to a level.
	NoSound  bool
	Loudness bool // the sound is brought to one level (Loudnorm)
	Replace  bool // a file at Out (and at its .srt) may be replaced
}

// Loudnorm is the ffmpeg filter of `clip create --loudness on`: one pass
// to -14 LUFS, true peak -1.5 dB, a common level for short clips in feeds.
const Loudnorm = "loudnorm=I=-14:TP=-1.5:LRA=11,aresample=48000"

// Cut cuts job.Out as MP4 (re-encode for reliability) in one ffmpeg run:
// the spans of job.Parts, joined in order when there are more than one,
// in frame job.Frame, with the captions and then the heading drawn on that
// frame. job.Cuts are taken out of the parts first. The .srt beside the
// clip is written only once the cut worked, so a failed cut leaves no file.
//
// ffmpeg and the .srt write into a new folder of trady's own beside the
// clip, and the finished files are then moved into place (place): no write
// goes through a link that is at, or comes to, the clip's or the .srt's
// name. A file there is replaced only with job.Replace.
func Cut(ctx context.Context, job CutJob) (CutResult, error) {
	var res CutResult
	ffmpeg, _ := LookPath()
	if ffmpeg == "" {
		return res, fmt.Errorf("ffmpeg not found in PATH")
	}
	if len(job.Parts) == 0 {
		return res, fmt.Errorf("a clip needs a span of the recording")
	}
	for _, p := range job.Parts {
		if p.End <= p.Start {
			return res, fmt.Errorf("end is not after start")
		}
	}
	if err := os.MkdirAll(filepath.Dir(job.Out), 0o755); err != nil {
		return res, err
	}
	absOut, err := filepath.Abs(job.Out)
	if err != nil {
		return res, err
	}
	work, err := os.MkdirTemp(filepath.Dir(absOut), ".trady-cut-")
	if err != nil {
		return res, err
	}
	defer os.RemoveAll(work)
	tmpOut := filepath.Join(work, "clip"+filepath.Ext(absOut))
	caps := job.Captions
	draws := !job.NoPicture || len(job.Parts) == 1 // one span keeps the -vf it always had
	canBurn := draws && (caps.Burn && (caps.ASS != "" || caps.SRT != "") || job.Heading != "") && CanBurnCaptions(ctx)
	burn := canBurn && caps.Burn && (caps.ASS != "" || caps.SRT != "")
	heading := canBurn && job.Heading != "" && !job.NoPicture
	// ffmpeg filter arguments need escaping for most paths, so the
	// captions and the heading get plain names in a folder of their own
	dir := ""
	files := map[string]string{}
	var filters []string
	if vf := job.Frame.Filter(); vf != "" {
		filters = append(filters, vf)
	}
	if burn {
		if caps.ASS != "" {
			files["captions.ass"] = caps.ASS
			filters = append(filters, "ass=captions.ass")
		} else {
			files["captions.srt"] = caps.SRT
			filters = append(filters, "subtitles=captions.srt:force_style='"+job.Frame.lineCaptionStyle()+"'")
		}
	}
	if heading {
		files["heading.ass"] = job.Heading
		filters = append(filters, "ass=heading.ass")
	}
	if len(files) > 0 {
		if dir, err = os.MkdirTemp("", "trady-captions-"); err != nil {
			return res, err
		}
		defer os.RemoveAll(dir)
		for name, body := range files {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
				return res, err
			}
		}
	}
	// the frame first, so the captions and the heading are drawn on the
	// clip's picture
	chain := strings.Join(filters, ",")
	// only errors: what ffmpeg says of its progress and its encoders after a
	// failure would push the cause out of the part run keeps
	args := []string{"-y", "-v", "error"}
	rate := 0.0
	if len(job.Cuts) > 0 && !job.NoPicture {
		rate = pictureRate(ctx, job.Src)
	}
	if len(job.Parts) == 1 {
		p := job.Parts[0]
		args = append(args, "-ss", fmt.Sprintf("%.3f", p.Start))
		length := []string{"-t", fmt.Sprintf("%.3f", p.End-p.Start)}
		if len(job.Cuts) > 0 {
			// the length of what is read, so a pause that stays makes the
			// clip longer and checkPauses sees it
			args = append(append(args, length...), input(job.Src)...)
		} else {
			args = append(append(args, input(job.Src)...), length...)
		}
		video, audio := pauseFilters(p, job.Cuts, rate, 0)
		if job.NoPicture {
			video = ""
		}
		if chain = joinFilters(video, chain); chain != "" {
			args = append(args, "-vf", chain)
		}
		if job.Loudness {
			audio = joinFilters(audio, Loudnorm)
		}
		if audio != "" && !job.NoSound {
			args = append(args, "-af", audio)
		}
	} else {
		for _, p := range job.Parts {
			args = append(args, "-ss", fmt.Sprintf("%.3f", p.Start), "-t", fmt.Sprintf("%.3f", p.End-p.Start))
			args = append(args, input(job.Src)...)
		}
		if !draws {
			chain = ""
		}
		args = append(args, joinParts(job.Parts, job.Cuts, rate, job.NoPicture, job.NoSound, chain, job.Loudness)...)
	}
	if !job.NoPicture && !job.NoSound && soundLost(ctx, ffmpeg, job.Src, job.Parts) {
		args = soundFromStart(args, job.Src, job.Parts)
	}
	args = append(args,
		"-c:v", "libx264", "-preset", "veryfast", "-crf", "23",
		"-c:a", "aac", "-movflags", "+faststart",
		tmpOut,
	)
	if err := run(ctx, dir, ffmpeg, args...); err != nil {
		return res, err
	}
	if len(job.Cuts) > 0 {
		checked, err := checkPauses(ctx, tmpOut, job.Parts, job.Cuts)
		if err != nil {
			return res, err
		}
		res.PausesUnchecked = !checked
	}
	if err := place(tmpOut, absOut, job.Replace); err != nil {
		return res, err
	}
	res.Clip = absOut
	res.Heading = heading
	if burn {
		res.Burned = true
		return res, nil
	}
	if caps.SRT != "" {
		tmp := filepath.Join(work, "captions.srt")
		if err := os.WriteFile(tmp, []byte(caps.SRT), 0o600); err != nil {
			return res, err
		}
		if err := place(tmp, SRTPath(absOut), job.Replace); err != nil {
			return res, err
		}
		res.SRT = SRTPath(absOut)
	}
	return res, nil
}

// joinParts are ffmpeg's arguments that take cuts out of the inputs, one
// of the parts of the recording each, join them in order with concat, then
// draw chain (the frame, the captions, the heading; "" for none) on the
// joined picture, and with loudness bring the joined sound to one level (Loudnorm). A recording
// without a picture is joined as sound only, and one without sound as
// picture only: concat fails when it asks for a stream that is not there.
func joinParts(parts, cuts []Span, rate float64, noPicture, noSound bool, chain string, loudness bool) []string {
	n := len(parts)
	var pre, in strings.Builder
	for i, p := range parts {
		v, a := fmt.Sprintf("[%d:v]", i), fmt.Sprintf("[%d:a]", i)
		video, sound := pauseFilters(p, cuts, rate, i)
		if video != "" && !noPicture {
			fmt.Fprintf(&pre, "%s%s[pv%d];", v, video, i)
			v = fmt.Sprintf("[pv%d]", i)
		}
		if sound != "" && !noSound {
			fmt.Fprintf(&pre, "%s%s[pa%d];", a, sound, i)
			a = fmt.Sprintf("[pa%d]", i)
		}
		switch {
		case noPicture:
			in.WriteString(a)
		case noSound:
			in.WriteString(v)
		default:
			in.WriteString(v + a)
		}
	}
	inputs := pre.String() + in.String()
	audio, level := "[a]", ""
	if loudness {
		audio, level = "[a0]", ";[a0]"+Loudnorm+"[a]"
	}
	switch {
	case noSound && chain == "":
		return []string{"-filter_complex", fmt.Sprintf("%sconcat=n=%d:v=1:a=0[v]", inputs, n), "-map", "[v]"}
	case noSound:
		return []string{"-filter_complex", fmt.Sprintf("%sconcat=n=%d:v=1:a=0[c];[c]%s[v]", inputs, n, chain), "-map", "[v]"}
	case noPicture:
		return []string{"-filter_complex", fmt.Sprintf("%sconcat=n=%d:v=0:a=1%s%s", inputs, n, audio, level), "-map", "[a]"}
	case chain == "":
		return []string{"-filter_complex", fmt.Sprintf("%sconcat=n=%d:v=1:a=1[v]%s%s", inputs, n, audio, level), "-map", "[v]", "-map", "[a]"}
	}
	return []string{"-filter_complex", fmt.Sprintf("%sconcat=n=%d:v=1:a=1[c]%s%s;[c]%s[v]", inputs, n, audio, level, chain), "-map", "[v]", "-map", "[a]"}
}

// TeaserGraph is the -filter_complex of a clip with a teaser in frame f,
// as `clip create --dry-run` shows it: the join, the frame and the
// loudness, without the pauses cut out, the captions and the heading, which
// each clip has or not.
func TeaserGraph(f Frame, noPicture, loudness bool) string {
	return joinParts(make([]Span, 2), nil, 0, noPicture, false, f.Filter(), loudness)[1]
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

// NoCategory is the category of a window nothing analysed.
const NoCategory = "none"

// SuggestMoments builds evenly spaced windows when nothing could score the
// recording. Nothing analysed them, so they get no score (0) and the
// category NoCategory.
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
	for i := 0; i < n; i++ {
		start := float64(i) * (durationSec / float64(n))
		end := start + clipLen
		if end > durationSec {
			end = durationSec
		}
		if end-start < 5 {
			continue
		}
		out = append(out, inventory.Moment{
			SourceID: sourceID,
			Title:    fmt.Sprintf("Moment %d", i+1), // evenTitle
			Category: NoCategory,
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
