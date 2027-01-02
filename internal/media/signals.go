package media

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"sort"
	"strings"

	"github.com/sgnd/trady/internal/inventory"
)

// Signal is one thing moment scoring reads to find a moment: the words of
// the transcript, or a local signal beside them.
type Signal string

const (
	SignalWords    Signal = "words"    // cue words, questions, numbers, pace (scoreText)
	SignalLoudness Signal = "loudness" // peaks of loudness: laughter, shouting, applause
	SignalChat     Signal = "chat"     // spikes of a chat file's messages
	SignalScene    Signal = "scene"    // changes of the picture: cuts, a new scene
	SignalTopic    Signal = "topic"    // edges where the talk moves to another topic (TopicChanges)
)

// AllSignals are the signals in the order they are named and scored.
var AllSignals = []Signal{SignalWords, SignalLoudness, SignalChat, SignalScene, SignalTopic}

// signalWeight is how many points a signal at its strongest (part 1) adds
// to a window's score. The words add their own points (scoreText).
var signalWeight = map[Signal]float64{SignalLoudness: 15, SignalChat: 20, SignalScene: 10, SignalTopic: 30}

// baseScore is the score of a window with nothing in it.
const baseScore = 40.0

// maxSignalSeconds is the longest recording, in seconds, a signal is read
// for: 48 hours. Later times are skipped.
const maxSignalSeconds = 48 * 3600

// ParseSignals reads the value of --signals: signal names joined by
// commas. It gives them once each, in the order of AllSignals.
func ParseSignals(s string) ([]Signal, error) {
	named := map[Signal]bool{}
	for _, w := range strings.Split(s, ",") {
		w = strings.TrimSpace(w)
		if !slices.Contains(AllSignals, Signal(w)) {
			return nil, fmt.Errorf("takes words, loudness, chat, scene and topic, joined by commas; not %q", w)
		}
		named[Signal(w)] = true
	}
	var out []Signal
	for _, sig := range AllSignals {
		if named[sig] {
			out = append(out, sig)
		}
	}
	return out, nil
}

// Signals are what a scoring reads besides the transcript. The zero value
// is the words alone: the scoring as it was before signals came. A Parts
// that is not nil, even empty, says signals were asked for, so the moments
// name what scored them.
type Signals struct {
	NoWords bool                 // the words do not score (--signals without words)
	Parts   map[Signal][]float64 // per second of the recording, 0 to 1, for each local signal that was read
	Topics  []float64            // how clearly the topic changes at each edge of the segments (TopicChanges); nil when it does not score
}

// extra says whether signals were asked for, so the moments name theirs.
func (s Signals) extra() bool { return s.NoWords || s.Parts != nil || s.Topics != nil }

// Local are the local signals that were read per second, in the order of
// AllSignals. The topic is none: it scores the edges of a window, and has
// no peak a moment could sit on.
func (s Signals) Local() []Signal {
	var out []Signal
	for _, sig := range AllSignals[1:] {
		if _, ok := s.Parts[sig]; ok {
			out = append(out, sig)
		}
	}
	return out
}

// Beside are the signals that score beside the words: the local ones, and
// the topic.
func (s Signals) Beside() []Signal {
	out := s.Local()
	if s.Topics != nil {
		out = append(out, SignalTopic)
	}
	return out
}

// topicPart is the topic's part in a window of the segments i to j, and
// the points it adds: half for a clear change at each of its two edges.
func (s Signals) topicPart(i, j int) (part, points float64) {
	if s.Topics == nil {
		return 0, 0
	}
	part = (s.Topics[i] + s.Topics[j+1]) / 2
	return part, signalWeight[SignalTopic] * part
}

// windowParts are the parts of the local signals in the window from start
// to end, and the points they add.
func (s Signals) windowParts(start, end float64) ([]inventory.MomentSignal, float64) {
	var parts []inventory.MomentSignal
	sum := 0.0
	for _, sig := range s.Local() {
		p := windowPart(s.Parts[sig], start, end)
		points := signalWeight[sig] * p
		sum += points
		part := round(p, 100)
		parts = append(parts, inventory.MomentSignal{Signal: string(sig), Part: &part, Points: round(points, 10)})
	}
	return parts, sum
}

// windowPart is a signal's part in the window from start to end: its
// highest second among the seconds the window touches.
func windowPart(parts []float64, start, end float64) float64 {
	best := 0.0
	for i := max(int(math.Floor(start)), 0); i < len(parts) && float64(i) < end; i++ {
		best = max(best, parts[i])
	}
	return best
}

func round(v, by float64) float64 { return math.Round(v*by) / by }

func clamp01(v float64) float64 { return min(max(v, 0), 1) }

// median is the middle value of vs (the upper one of the two middles of an
// even count); vs is not changed.
func median(vs []float64) float64 {
	s := slices.Clone(vs)
	sort.Float64s(s)
	return s[len(s)/2]
}

// loudnessParts turns the loudest momentary loudness of each second, in
// LUFS, into parts: a second up to 3 LU over the recording's usual
// loudness (the median of its seconds above -70 LUFS, the silence gate of
// EBU R128) is 0, and 12 LU or more over it is 1. Without a second above
// the gate it gives nil: the recording is silent.
func loudnessParts(lufs []float64) []float64 {
	var heard []float64
	for _, v := range lufs {
		if v > -70 {
			heard = append(heard, v)
		}
	}
	if len(heard) == 0 {
		return nil
	}
	usual := median(heard)
	parts := make([]float64, len(lufs))
	for i, v := range lufs {
		if v > -70 {
			parts[i] = clamp01((v - usual - 3) / 9)
		}
	}
	return parts
}

// ChatParts turns the messages of each second into parts: the messages of
// the 10 seconds around a second (5 before it, the second and 4 after)
// against the median of those counts over the recording; a rise of twice
// the median (at least 5 messages) or more is 1. Without a message it
// gives nil.
func ChatParts(counts []float64) []float64 {
	if !slices.ContainsFunc(counts, func(n float64) bool { return n > 0 }) {
		return nil
	}
	near := make([]float64, len(counts))
	for i := range counts {
		for k := max(i-5, 0); k <= min(i+4, len(counts)-1); k++ {
			near[i] += counts[k]
		}
	}
	usual := median(near)
	parts := make([]float64, len(near))
	for i, n := range near {
		parts[i] = clamp01((n - usual) / max(2*usual, 5))
	}
	return parts
}

// sceneParts turns the highest scene score of each second (scdet's, 0 to
// 100) into parts: 10 or less (the small changes of a moving picture) is
// 0, 40 or more (a cut, a new scene) is 1.
func sceneParts(scores []float64) []float64 {
	parts := make([]float64, len(scores))
	for i, s := range scores {
		parts[i] = clamp01((s - 10) / 30)
	}
	return parts
}

// peakLen is the length of a moment found on a peak, and peakLead how long
// it runs before the peak: what is reacted to comes before the reaction.
const (
	peakLen  = 30.0
	peakLead = 20.0
)

// PeakMoments finds up to most moments of a recording of durationSec
// seconds on the peaks of the local signals, for a recording whose
// transcript gives no window: each is peakLen seconds from peakLead
// before a peak, kept inside the recording, the strongest peaks first,
// none overlapping, and none where every signal is 0. A moment's category
// is the signal that adds the most points to it. A recording shorter than
// a clip (minClip) has none.
func PeakMoments(sourceID string, sig Signals, durationSec float64, most int) []inventory.Moment {
	if len(sig.Local()) == 0 {
		return nil
	}
	// the peaks are in the signals, so their seconds are all there is to
	// look at, whatever length the recording claims
	n := 0
	for _, p := range sig.Parts {
		n = max(n, min(len(p), maxSignalSeconds))
	}
	if known := SignalSeconds(durationSec); known > 0 {
		n = min(n, known) // a peak after the recording's end is not in it
	}
	total := float64(SignalSeconds(durationSec))
	if total == 0 {
		total = float64(n)
	} else {
		total = min(durationSec, total) // the end of a recording that is not a whole number of seconds long
	}
	if total < minClip {
		return nil
	}
	sum := make([]float64, n)
	for _, s := range sig.Local() {
		for i, p := range sig.Parts[s] {
			if i < n {
				sum[i] += signalWeight[s] * p
			}
		}
	}
	order := make([]int, n)
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool { return sum[order[a]] > sum[order[b]] })

	length := min(peakLen, total)
	var out []inventory.Moment
	for _, at := range order {
		if len(out) == most || sum[at] <= 0 {
			break
		}
		at = flatTopMiddle(sum, at)
		start := min(max(float64(at)-peakLead, 0), total-length)
		end := start + length
		if slices.ContainsFunc(out, func(m inventory.Moment) bool { return start < m.EndSec && m.StartSec < end }) {
			continue
		}
		parts, points := sig.windowParts(start, end)
		cat, best := "", -1.0
		for _, p := range parts {
			if p.Points > best {
				cat, best = p.Signal, p.Points
			}
		}
		out = append(out, inventory.Moment{
			SourceID: sourceID,
			Title:    "Moment at " + clock(at),
			Category: cat,
			Score:    clamp(int(baseScore+points), 1, 99),
			StartSec: start,
			EndSec:   end,
			Signals:  parts,
		})
	}
	sort.Slice(out, func(a, b int) bool { return out[a].StartSec < out[b].StartSec })
	return out
}

// flatTopMiddle is the middle second of the run of seconds around at
// whose sums equal sum[at]: a smoothed and clamped signal (ChatParts)
// gives a flat top that starts before the spike, and its middle is
// nearer the spike than its first second. A second without a tie is
// itself.
func flatTopMiddle(sum []float64, at int) int {
	lo, hi := at, at
	for lo > 0 && sum[lo-1] == sum[at] {
		lo--
	}
	for hi < len(sum)-1 && sum[hi+1] == sum[at] {
		hi++
	}
	return (lo + hi) / 2
}

// SignalSeconds is how many seconds of a recording of durationSec a
// signal covers: the seconds it starts, at most 48 hours, and 0 for a
// length that is unknown, not a number or not finite.
func SignalSeconds(durationSec float64) int {
	if !(durationSec > 0) || math.IsInf(durationSec, 0) {
		return 0
	}
	return int(min(math.Ceil(durationSec), maxSignalSeconds))
}

// clock writes a second of a recording as M:SS, or H:MM:SS from an hour.
func clock(sec int) string {
	if sec >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", sec/3600, sec/60%60, sec%60)
	}
	return fmt.Sprintf("%d:%02d", sec/60, sec%60)
}

// maxLine is the longest line Trady reads from ffmpeg or a chat file: 1
// MiB. A longer line is skipped whole.
const maxLine = 1 << 20

// errLongLine says a line was longer than maxLine.
var errLongLine = errors.New("line too long")

// eachLine calls fn with each line of r, without its line end; a line
// longer than maxLine comes as nil with errLongLine. It stops at the end
// of r, at a read error, or when fn returns an error, and gives that error.
func eachLine(r io.Reader, fn func(line []byte, err error) error) error {
	br := bufio.NewReaderSize(r, 64<<10)
	var buf []byte
	long := false
	for {
		chunk, isPrefix, err := br.ReadLine()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if !long {
			buf = append(buf, chunk...)
			if len(buf) > maxLine {
				long, buf = true, buf[:0]
			}
		}
		if isPrefix {
			continue
		}
		var ferr error
		if long {
			ferr = fn(nil, errLongLine)
		} else {
			ferr = fn(buf, nil)
		}
		if ferr != nil {
			return ferr
		}
		buf, long = buf[:0], false
	}
}
