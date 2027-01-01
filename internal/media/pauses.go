package media

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os/exec"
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
// and pauseRate the sound's samples a second while pauses are cut: the
// sound is cut in blocks of pauseStep, so each cut takes exactly its
// length out, and picture, sound and captions stay together over any
// number of cuts.
const (
	pauseStep = 0.01
	pauseRate = 48000
)

// Pauses are the stretches to cut out of the moment [start,end) of a
// transcript, in order: the middle of each pause among silent, the silences
// of the recording's audio there. The word times say what is a pause: a
// silence that holds a whole word is soft speech, and one that touches a
// segment without word times may be, so both stay. So does a silence at an
// edge of the moment, which was put there on purpose. A moment without a
// word that has a time has no pauses.
func Pauses(segs []inventory.Segment, start, end float64, silent []Span) []Span {
	if !HasTimedWords(segs, start, end) {
		return nil
	}
	near := within(segs, start, end)
	var cuts []Span
	for _, s := range silent {
		if s.Start <= start || s.End >= end || s.End-s.Start < PauseMin || speechIn(near, s) {
			continue
		}
		// half a millisecond off the whole ones, so no block of sound starts
		// exactly where a cut does, and rounding cannot move it across
		from := ms(s.Start+pauseSide) + 0.0005
		n := math.Floor((s.End-pauseSide-from)/pauseStep + 1e-6)
		cuts = append(cuts, Span{from, from + n*pauseStep})
	}
	return cuts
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
// the recording, read from its start, for the picture and for the sound;
// both are "" when no cut is in p. The picture's frames after a cut move
// up by its length. The sound is made of blocks of pauseStep from second 0
// on, without a gap, and loses the blocks in a cut. They are counted (n),
// not read by their time: with ffmpeg 8.0.1 no block was cut by its time.
func pauseFilters(p Span, cuts []Span) (video, audio string) {
	var frames, blocks, moved []string
	for _, c := range cuts {
		if c.Start <= p.Start || c.End >= p.End {
			continue
		}
		from, to := c.Start-ms(p.Start), c.End-ms(p.Start)
		frames = append(frames, fmt.Sprintf("gte(t,%.4f)*lt(t,%.4f)", from, to))
		blocks = append(blocks, fmt.Sprintf("gte(n,%.2f)*lt(n,%.2f)", from/pauseStep, to/pauseStep))
		moved = append(moved, fmt.Sprintf("gte(T,%.4f)*%.2f", to, to-from))
	}
	if len(frames) == 0 {
		return "", ""
	}
	not := func(terms []string) string { return "'not(" + balancedSum(terms) + ")'" }
	video = "select=" + not(frames) + ",setpts='PTS-" + balancedSum(moved) + "/TB'"
	audio = fmt.Sprintf("aresample=%d:async=1:first_pts=0,asetnsamples=%d,aselect=%s,asetpts=N/SR/TB", pauseRate, int(math.Round(pauseRate*pauseStep)), not(blocks))
	return video, audio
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
		room := gone / 2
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
