package media

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os/exec"
	"slices"
	"strconv"
	"strings"

	"github.com/sgnd/trady/internal/inventory"
	"github.com/sgnd/trady/internal/store"
)

// A pause is a silence of the audio of PauseMin seconds or more between the
// words of a moment. pauseSide seconds of it stay after the word before it
// and before the word after it, so PauseKeep seconds are left, and a soft
// start or end of a word is not cut off.
const (
	PauseMin  = 0.7
	pauseSide = 0.15
	PauseKeep = 2 * pauseSide
)

// pauseStep is what the length of every cut is a multiple of, in seconds,
// and pauseRate the sound's samples a second while pauses are cut: a cut is
// then a whole number of samples, so picture, sound and captions stay
// together over any number of cuts.
const (
	pauseStep = 0.01
	pauseRate = 48000
)

// MaxPauses is the most pauses cut out of one moment, the longest ones: the
// filter grows with each, and a command line on Windows holds 32,767
// characters.
const MaxPauses = 150

// soundRoom is how much longer, in seconds, than half of its cuts a clip may
// be and still have lost them: the encoder and loudnorm add to the end. The
// smallest cut is 0.39 s, so half of it and this stay under it.
const soundRoom = 0.05

// The frame rates a picture gets when pauses are cut (pictureRate).
const (
	minPictureRate = 25.0
	maxPictureRate = 120.0
)

// Pauses are the stretches to cut out of the moment [start,end) of a
// transcript, in order: the middle of each pause among silent, the silences
// of the recording's audio there. The word times say what is a pause: a
// silence that holds a whole word is soft speech, and one that touches a
// segment without word times may be, so both stay. So does a silence at an
// edge of the moment, which was put there on purpose. A moment without a
// word that has a time has no pauses. Of more than MaxPauses the longest
// are cut, and left is how many stay.
func Pauses(segs []inventory.Segment, start, end float64, silent []Span) (cuts []Span, left int) {
	if !HasTimedWords(segs, start, end) {
		return nil, 0
	}
	near := within(segs, start, end)
	for _, s := range silent {
		if s.Start <= start || s.End >= end || s.End-s.Start < PauseMin || speechIn(near, s) {
			continue
		}
		// half a millisecond off the whole ones, so a frame at a whole one is
		// never exactly where a cut starts, and rounding cannot move it across
		from := ms(s.Start+pauseSide) + 0.0005
		n := math.Floor((s.End-pauseSide-from)/pauseStep + 1e-6)
		cuts = append(cuts, Span{from, from + n*pauseStep})
	}
	if left = max(len(cuts)-MaxPauses, 0); left > 0 {
		slices.SortStableFunc(cuts, func(a, b Span) int { return cmp.Compare(b.End-b.Start, a.End-a.Start) })
		cuts = cuts[:MaxPauses]
		slices.SortFunc(cuts, func(a, b Span) int { return cmp.Compare(a.Start, b.Start) })
	}
	return cuts, left
}

// HasTimedWords says whether a word with its own time is in [start,end).
func HasTimedWords(segs []inventory.Segment, start, end float64) bool {
	for _, s := range segs {
		for _, w := range s.Words {
			if w.EndSec > start && w.StartSec < end {
				return true
			}
		}
	}
	return false
}

// within are the segments that overlap [start,end).
func within(segs []inventory.Segment, start, end float64) []inventory.Segment {
	var in []inventory.Segment
	for _, s := range segs {
		if s.EndSec > start && s.StartSec < end {
			in = append(in, s)
		}
	}
	return in
}

// speechIn says whether the transcript has speech in the silence s: a whole
// word, or a part of a segment without word times.
func speechIn(segs []inventory.Segment, s Span) bool {
	for _, seg := range segs {
		if len(seg.Words) == 0 && seg.EndSec > s.Start && seg.StartSec < s.End {
			return true
		}
		for _, w := range seg.Words {
			if w.StartSec >= s.Start && w.EndSec <= s.End {
				return true
			}
		}
	}
	return false
}

// playedAt is the second at of the recording on the clock of the moment
// with cuts taken out: a time inside a cut is where the cut is. A moved
// time is rounded to a tenth of a millisecond, so two times that met in the
// recording still do.
func playedAt(at float64, cuts []Span) float64 {
	gone := 0.0
	for _, c := range cuts {
		if at <= c.Start {
			break
		}
		gone += min(at, c.End) - c.Start
	}
	if gone == 0 {
		return at
	}
	return round(at-gone, 10_000)
}

// recordedAt is the second of the recording that plays at second at of the
// clock of playedAt.
func recordedAt(at float64, cuts []Span) float64 {
	for _, c := range cuts {
		if at <= c.Start {
			break
		}
		at += c.End - c.Start
	}
	return at
}

// Played is the span p of the recording on the clock without cuts, on
// which captions, a teaser and a heading are timed.
func Played(p Span, cuts []Span) Span {
	return Span{playedAt(p.Start, cuts), playedAt(p.End, cuts)}
}

// Recorded is where the span p of the clock without cuts is in the
// recording.
func Recorded(p Span, cuts []Span) Span {
	return Span{recordedAt(p.Start, cuts), recordedAt(p.End, cuts)}
}

// PlayedSegments are the segments that overlap [start,end) with their times
// on the clock without cuts. segs is not changed.
func PlayedSegments(segs []inventory.Segment, start, end float64, cuts []Span) []inventory.Segment {
	near := within(segs, start, end)
	for i, s := range near {
		near[i].StartSec, near[i].EndSec = playedAt(s.StartSec, cuts), playedAt(s.EndSec, cuts)
		near[i].Words = make([]inventory.Word, len(s.Words))
		for k, w := range s.Words {
			w.StartSec, w.EndSec = playedAt(w.StartSec, cuts), playedAt(w.EndSec, cuts)
			near[i].Words[k] = w
		}
	}
	return near
}

// pauseFilters are the ffmpeg filters that take cuts out of the part p of
// the recording, read from its start, for the picture at rate frames a
// second and for the sound; the sound has none when no cut is in p. id
// keeps the labels of the parts of one graph apart.
//
// The picture first gets a steady rate: in a recording of slides a frame
// stands for seconds, and a slide that came inside a cut would be lost with
// its one frame; trim ends the last slide with the part, however long the
// file says it stands. Its frames after a cut then move up by its length. The
// sound runs from second 0 without a gap, and its kept stretches, counted
// in samples, are joined. It is not cut with aselect, which lets everything
// through in ffmpeg 8.0 and 8.0.1.
func pauseFilters(p Span, cuts []Span, rate float64, id int) (video, audio string) {
	if len(cuts) == 0 {
		return "", ""
	}
	video = fmt.Sprintf("fps=%.7g,trim=end=%.3f", rate, p.End-p.Start)
	var gone, moved, kept []string
	after := "" // where the stretch after the last cut starts
	for _, c := range cuts {
		if c.Start <= p.Start || c.End >= p.End {
			continue
		}
		from, to := c.Start-ms(p.Start), c.End-ms(p.Start)
		gone = append(gone, fmt.Sprintf("gte(t,%.4f)*lt(t,%.4f)", from, to))
		moved = append(moved, fmt.Sprintf("gte(T,%.4f)*%.2f", to, to-from))
		kept = append(kept, fmt.Sprintf("atrim=%send_sample=%d", after, samples(from)))
		after = fmt.Sprintf("start_sample=%d:", samples(to))
	}
	if len(gone) == 0 {
		return video, ""
	}
	kept = append(kept, "atrim="+strings.TrimSuffix(after, ":"))
	video += ",select='not(" + balancedSum(gone) + ")',setpts='PTS-" + balancedSum(moved) + "/TB'"
	var split, trims, join strings.Builder
	for k, trim := range kept {
		fmt.Fprintf(&split, "[s%da%d]", id, k)
		fmt.Fprintf(&trims, "[s%da%d]%s,asetpts=PTS-STARTPTS[k%da%d];", id, k, trim, id, k)
		fmt.Fprintf(&join, "[k%da%d]", id, k)
	}
	audio = fmt.Sprintf("aresample=%d:async=1:first_pts=0,asplit=%d%s;%s%sconcat=n=%d:v=0:a=1",
		pauseRate, len(kept), split.String(), trims.String(), join.String(), len(kept))
	return video, audio
}

// samples is the second sec of the sound as a count of samples.
func samples(sec float64) int64 { return int64(math.Round(sec * pauseRate)) }

// pictureRate is the steady frame rate the picture of src gets when pauses
// are cut: its own, and at least minPictureRate, also when ffprobe gives
// none.
func pictureRate(ctx context.Context, src string) float64 {
	rate, err := averageRate(ctx, src)
	if err != nil {
		return minPictureRate
	}
	return min(max(commonRate(rate), minPictureRate), maxPictureRate)
}

// checkPauses says whether the clip at path, cut from parts, lost its cuts:
// a sound or a picture that is longer than what is left means ffmpeg kept
// them, and would play out of step with the captions. checked is false
// when ffprobe gives no length to compare.
func checkPauses(ctx context.Context, path string, parts, cuts []Span) (checked bool, err error) {
	want, gone := 0.0, 0.0
	for _, p := range parts {
		played := Played(p, cuts)
		want += played.End - played.Start
		gone += p.End - p.Start - (played.End - played.Start)
	}
	if gone < pauseStep {
		return true, nil // the cuts are in none of the parts
	}
	_, ffprobe := LookPath()
	if ffprobe == "" {
		return false, nil
	}
	cmd := exec.CommandContext(ctx, ffprobe, "-v", "quiet", "-protocol_whitelist", "file", "-print_format", "json", "-show_entries", "stream=codec_type,duration,nb_frames", path) // #nosec G204 -- ffprobe from PATH, a file Trady made
	cmd.Env = store.ChildEnv()
	b, err := cmd.Output()
	var raw struct {
		Streams []struct {
			Type     string `json:"codec_type"`
			Duration string `json:"duration"`
			Frames   string `json:"nb_frames"`
		} `json:"streams"`
	}
	if err != nil || json.Unmarshal(b, &raw) != nil {
		return false, ctx.Err()
	}
	for _, s := range raw.Streams {
		long, err := strconv.ParseFloat(s.Duration, 64)
		if err != nil || s.Type != "audio" && s.Type != "video" {
			continue
		}
		checked = true
		room := gone/2 + soundRoom
		if n, err := strconv.ParseFloat(s.Frames, 64); err == nil && n > 0 && s.Type == "video" {
			room += float64(1+len(parts)) * long / n // the last frame of a part ends after it
		}
		if long > want+room {
			what := map[string]string{"audio": "sound", "video": "picture"}[s.Type]
			return true, fmt.Errorf("the pauses are still in the clip: its %s is %.1f s long, not %.1f s, with this ffmpeg; cut it without --cut-pauses, or install a newer ffmpeg", what, long, want)
		}
	}
	return checked, nil
}

// balancedSum adds terms in pairs, in brackets: ffmpeg refuses an
// expression nested about 100 deep, and a plain a+b+c nests once a term.
func balancedSum(terms []string) string {
	if len(terms) == 1 {
		return terms[0]
	}
	half := len(terms) / 2
	return "(" + balancedSum(terms[:half]) + "+" + balancedSum(terms[half:]) + ")"
}

// joinFilters joins the filters that are not empty.
func joinFilters(filters ...string) string {
	var out []string
	for _, f := range filters {
		if f != "" {
			out = append(out, f)
		}
	}
	return strings.Join(out, ",")
}
