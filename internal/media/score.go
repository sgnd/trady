package media

import (
	"slices"
	"sort"
	"strings"
	"unicode"

	"github.com/sgnd/trady/internal/inventory"
)

// Clip length limits, in seconds.
const (
	minClip = 15.0
	maxClip = 60.0
)

// leadIn is how far, in seconds, a scored window starts before its first
// word, and ends before the next segment's first word: whisper-cli's word
// times put a start up to about a quarter second late, and with -ml 1 a
// word ends where the next one starts.
const leadIn = 0.25

// search is how far, in seconds, the audio is searched for the silence
// before a window's first word and after its last one.
const search = 1.5

// ScoreMoments picks up to most moments from a transcript in the language
// lang. It runs locally and needs no model: it builds windows on sentence
// edges, scores each by the cue words of lang (cuesFor), questions,
// numbers and how dense the speech is, and keeps the
// best windows that do not overlap. A window starts leadIn before its
// first word and ends leadIn before the next segment's first word (see
// windowStart and windowEnd). With quiet, each kept window then moves its
// edges into the silence of the audio around them (quietStart, quietEnd).
// With local signals (sig), each window also gets the points of their
// parts in it (Signals.windowParts) and of the topic changes at its edges
// (Signals.topicPart), and without the words (sig.NoWords) it starts from
// baseScore; the moments then name what each signal added.
// The zero Signals scores by the words alone, as before signals came.
// Without segments it returns nil.
func ScoreMoments(sourceID string, segs []inventory.Segment, lang string, most int, quiet Quiet, sig Signals) []inventory.Moment {
	texts := make([]string, len(segs))
	for i, seg := range segs {
		texts[i] = seg.Text
	}
	counts := countCues(texts, cuesFor(lang))
	type cand struct {
		start, end float64
		score      float64
		i, j       int
		ok         bool
	}
	var picked []cand
	// bestFrom is the first of the best windows that open on segs[i] and
	// overlap none of the picked ones
	bestFrom := func(i int) (best cand) {
		start := windowStart(segs, i)
		for j := i; j < len(segs); j++ {
			end := windowEnd(segs, j)
			dur := end - start
			if dur > maxClip {
				break
			}
			if dur < minClip || !sentenceEnd(segs[j].Text) {
				continue
			}
			if slices.ContainsFunc(picked, func(p cand) bool { return start < p.end && p.start < end }) {
				continue
			}
			score := baseScore
			if !sig.NoWords {
				score, _ = counts.score(i, j+1, dur)
			}
			if sig.extra() {
				_, points := sig.windowParts(start, end)
				_, topic := sig.topicPart(i, j)
				score += points + topic
			}
			if !best.ok || score > best.score {
				best = cand{start, end, score, i, j, true}
			}
		}
		return best
	}
	bests := make([]cand, len(segs))
	for i := range segs {
		bests[i] = bestFrom(i)
	}
	for len(picked) < most {
		var top cand
		for _, c := range bests {
			if c.ok && (!top.ok || c.score > top.score) {
				top = c
			}
		}
		if !top.ok {
			break
		}
		picked = append(picked, top)
		for i, c := range bests {
			if c.ok && c.start < top.end && top.start < c.end {
				bests[i] = bestFrom(i)
			}
		}
	}
	sort.Slice(picked, func(a, b int) bool { return picked[a].start < picked[b].start })

	out := make([]inventory.Moment, 0, len(picked))
	for k, c := range picked {
		words, cat := counts.score(c.i, c.j+1, c.end-c.start)
		var signals []inventory.MomentSignal
		if sig.extra() {
			if !sig.NoWords {
				signals = append(signals, inventory.MomentSignal{Signal: string(SignalWords), Points: round(words-baseScore, 10)})
			}
			parts, _ := sig.windowParts(c.start, c.end)
			signals = append(signals, parts...)
			if sig.Topics != nil {
				p, points := sig.topicPart(c.i, c.j)
				part := round(p, 100)
				signals = append(signals, inventory.MomentSignal{Signal: string(SignalTopic), Part: &part, Points: round(points, 10)})
			}
		}
		if quiet != nil {
			c.start = quietStart(segs, c.i, c.start, quiet)
			c.end = quietEnd(segs, c.j, c.end, quiet)
			// two windows can move into one short pause
			if k > 0 {
				c.start = max(c.start, out[k-1].EndSec)
			}
		}
		out = append(out, inventory.Moment{
			SourceID: sourceID,
			Title:    title(strings.Join(texts[c.i:c.j+1], " ")),
			Category: cat,
			Score:    clamp(int(c.score), 1, 99),
			StartSec: c.start,
			EndSec:   c.end,
			Signals:  signals,
		})
	}
	return out
}

// windowStart is where a window that opens on segs[i] starts: leadIn
// before its first word, but not before the start of the word before it
// or before 0, and not before the end of a segment without word times: its
// speech can last to there. Else the end time of the word before says nothing: with -ml 1 it
// is the start of the next word.
func windowStart(segs []inventory.Segment, i int) float64 {
	start := max(segs[i].StartSec-leadIn, 0)
	if i > 0 {
		start = max(start, min(lastWordStart(segs[i-1]), segs[i].StartSec))
		if len(segs[i-1].Words) == 0 {
			start = max(start, min(segs[i-1].EndSec, segs[i].StartSec))
		}
	}
	return start
}

// windowEnd is where a window that closes on segs[j] ends: at its last
// word's end, but leadIn before the next segment's first word, and never
// before its own last word starts.
//
// leadIn is for the late start of a word time: a segment without word times
// ends at its own end.
func windowEnd(segs []inventory.Segment, j int) float64 {
	end := segs[j].EndSec
	if j+1 < len(segs) && len(segs[j].Words) > 0 {
		end = max(min(end, segs[j+1].StartSec-leadIn), lastWordStart(segs[j]))
	}
	return end
}

// quietStart moves the start of a window that opens on segs[i] into the
// last silence of the audio before its first word, after the start of the
// word before: leadIn before the speech starts, or the start of that
// silence when it is shorter. Without such a silence the start stays. When
// the segment before has no word times, a silence inside it may be a pause
// between its words, so only the time after its end is searched.
func quietStart(segs []inventory.Segment, i int, start float64, quiet Quiet) float64 {
	word, from := segs[i].StartSec, max(segs[i].StartSec-search, 0)
	if i > 0 {
		from = max(from, min(lastWordStart(segs[i-1]), word))
		if len(segs[i-1].Words) == 0 {
			from = max(from, min(segs[i-1].EndSec, word))
		}
	}
	if from >= word {
		return start
	}
	spans := quiet(from, word)
	if len(spans) == 0 {
		return start
	}
	s := spans[len(spans)-1]
	return max(s.Start, s.End-leadIn)
}

// quietEnd moves the end of a window that closes on segs[j] into the last
// silence of the audio after its last word starts and before the next
// segment: leadIn after the speech ends, or the end of that silence when
// it is shorter. A silence from the last word's start on (a soft
// recording) does not show where the word ends, so the end stays. When
// segs[j] has no word times, a silence that ends inside it may be a pause
// between its words, so the end stays too.
func quietEnd(segs []inventory.Segment, j int, end float64, quiet Quiet) float64 {
	from, to := lastWordStart(segs[j]), segs[j].EndSec+search
	if j+1 < len(segs) {
		to = min(to, segs[j+1].StartSec)
	}
	spans := quiet(from, to)
	if len(spans) == 0 || spans[len(spans)-1].Start <= from {
		return end
	}
	s := spans[len(spans)-1]
	if len(segs[j].Words) == 0 && s.End < min(segs[j].EndSec, to) {
		return end
	}
	return min(s.Start+leadIn, s.End)
}

// lastWordStart is when the last word of seg starts, or seg's start when
// it has no word times.
func lastWordStart(seg inventory.Segment) float64 {
	if len(seg.Words) == 0 {
		return seg.StartSec
	}
	return seg.Words[len(seg.Words)-1].StartSec
}

// scoreText scores a window of text that lasts dur seconds, and names its
// category: the one with the most cue words, story when it has none.
func scoreText(text string, dur float64, cues cueList) (float64, string) {
	return countCues([]string{text}, cues).score(0, 1, dur)
}

// maxPhrase is the most words a cue phrase has.
const maxPhrase = 3

// cueCounts are what the texts of a transcript's segments hold, added up
// from the first one, so any window of them is scored by subtraction and
// no text is read twice. Entry k of each is the sum before segment k, or
// for hits before word k.
type cueCounts struct {
	words, questions, shouts, digits []int
	// opens[k] says whether the first sentence end from segment k on is a
	// question mark
	opens []bool
	// hits are, by category and by the words in the phrase less one, the
	// cue phrases that start before word k
	hits [][maxPhrase][]int
}

func countCues(texts []string, cues cueList) *cueCounts {
	n := len(texts)
	c := &cueCounts{words: make([]int, n+1), questions: make([]int, n+1), shouts: make([]int, n+1), digits: make([]int, n+1),
		opens: make([]bool, n+1), hits: make([][maxPhrase][]int, len(categories))}
	var words []string // without the punctuation around them
	for i, text := range texts {
		for _, w := range strings.Fields(strings.ToLower(text)) {
			words = append(words, strings.TrimFunc(w, notLetter))
		}
		c.words[i+1] = len(words)
		c.questions[i+1] = c.questions[i] + strings.Count(text, "?")
		c.shouts[i+1] = c.shouts[i] + strings.Count(text, "!")
		c.digits[i+1] = c.digits[i]
		if strings.IndexFunc(text, unicode.IsDigit) >= 0 {
			c.digits[i+1]++
		}
	}
	for i := n - 1; i >= 0; i-- {
		c.opens[i] = c.opens[i+1]
		if k := strings.IndexAny(texts[i], ".?!"); k >= 0 {
			c.opens[i] = texts[i][k] == '?'
		}
	}
	for k, cat := range categories {
		for l := range maxPhrase {
			c.hits[k][l] = make([]int, len(words)+1)
		}
		for _, cue := range cues.words[cat] {
			p := strings.Fields(cue)
			hits := c.hits[k][len(p)-1]
			for w := 0; w+len(p) <= len(words); w++ {
				if phraseAt(words[w:], p, cues.endings) {
					hits[w+1]++
				}
			}
		}
		for l := range maxPhrase {
			for w := range words {
				c.hits[k][l][w+1] += c.hits[k][l][w]
			}
		}
	}
	return c
}

// score scores the window of segments from to before end, which lasts dur
// seconds, and names its category.
func (c *cueCounts) score(from, end int, dur float64) (float64, string) {
	score := baseScore
	best, bestHits := "story", 0
	first, last := c.words[from], c.words[end]
	for k, cat := range categories {
		hits := 0
		for l := range maxPhrase {
			if last-l > first { // the phrase ends in the window too
				hits += c.hits[k][l][last-l] - c.hits[k][l][first]
			}
		}
		score += float64(min(hits, 4)) * 6
		if hits > bestHits {
			best, bestHits = cat, hits
		}
	}
	questions := c.questions[end] - c.questions[from]
	score += float64(min(questions, 2)) * 5
	score += float64(min(c.shouts[end]-c.shouts[from], 2)) * 3
	if c.digits[end] > c.digits[from] {
		score += 5
	}
	// lively speech (about 2.5 words per second or more) scores higher
	rate := float64(last-first) / dur
	score += min(rate, 3) * 5
	// a window that opens with a question or a cue word hooks the viewer
	if questions > 0 && c.opens[from] {
		score += 6
	}
	return score, best
}

// phraseAt says whether words start with phrase. A word matches its cue
// word as it is, or with one of endings after it.
func phraseAt(words, phrase, endings []string) bool {
	for i, w := range phrase {
		if !cueMatch(words[i], w, endings) {
			return false
		}
	}
	return true
}

func cueMatch(word, cue string, endings []string) bool {
	if word == cue {
		return true
	}
	rest, ok := strings.CutPrefix(word, cue)
	return ok && slices.Contains(endings, rest)
}

func notLetter(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }

func sentenceEnd(s string) bool {
	s = strings.TrimSpace(s)
	return strings.HasSuffix(s, ".") || strings.HasSuffix(s, "?") || strings.HasSuffix(s, "!")
}

func firstSentence(s string) string {
	if i := strings.IndexAny(s, ".?!"); i >= 0 {
		return s[:i+1]
	}
	return s
}

// title is the first sentence, cut to 60 characters on a word edge.
func title(text string) string {
	t := strings.TrimSpace(firstSentence(text))
	if len([]rune(t)) <= 60 {
		return t
	}
	r := []rune(t)[:60]
	if i := strings.LastIndex(string(r), " "); i > 20 {
		return strings.TrimSpace(string(r)[:i]) + "…"
	}
	return string(r) + "…"
}

func clamp(v, lo, hi int) int {
	return max(lo, min(v, hi))
}

// MaxMoments is the most moments one run cuts, scored or picked.
const MaxMoments = 8

// MomentCount is how many moments to look for in a source of this length.
func MomentCount(durationSec float64) int {
	return clamp(int(durationSec/120), 1, MaxMoments)
}

// Span is a stretch of a recording, in seconds.
type Span struct{ Start, End float64 }

// Quiet gives the silent spans of a recording between from and to.
type Quiet func(from, to float64) []Span
