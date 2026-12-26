package media

import (
	"math"
	"strings"

	"github.com/sgnd/trady/internal/inventory"
)

// The length of a teaser, in seconds.
const (
	teaserMin = 2.0
	teaserMax = 3.0
)

// teaserLead is how far, in seconds, a teaser starts before its first
// word: whisper-cli puts a word's start up to about a quarter second late
// (leadIn), and a teaser is too short to lose the start of its first word.
const teaserLead = 0.2

// teaserSkip is how many seconds at the start of a moment a teaser does not
// start in while a later window fits: the clip plays them right after it.
const teaserSkip = 3.0

// Teaser chooses the teaser of the moment [start,end) of a transcript in
// the language lang: the 2 to 3 seconds of its spoken words that score
// highest by the rules moments are scored with (scoreText: cue words, a
// question or an exclamation, a number, lively speech). A window starts teaserLead before a word, never before
// the moment, and ends at the end of the same or a later word; it uses
// only words wholly in the moment, with times. A window that starts in the
// moment's first teaserSkip seconds is taken only when no later one fits.
// On a tie the earlier window wins. The edges are whole milliseconds. It
// returns false when no window fits: no words with times in the moment, or
// none that make 2 to 3 seconds.
func Teaser(segs []inventory.Segment, lang string, start, end float64) (Span, bool) {
	cues := cuesFor(lang)
	var words []inventory.Word
	for _, s := range segs {
		for _, w := range s.Words {
			if w.StartSec >= start && w.EndSec <= end && w.EndSec > w.StartSec {
				words = append(words, w)
			}
		}
	}
	type best struct {
		span  Span
		score float64
		ok    bool
	}
	var late, early best
	for i := range words {
		from := math.Max(start, words[i].StartSec-teaserLead)
		var text strings.Builder
		for j := i; j < len(words); j++ {
			text.WriteString(words[j].Text)
			text.WriteString(" ")
			d := words[j].EndSec - from
			if d > teaserMax {
				break
			}
			if d < teaserMin {
				continue
			}
			score, _ := scoreText(strings.TrimSpace(text.String()), d, cues)
			b := &late
			if from < start+teaserSkip {
				b = &early
			}
			if !b.ok || score > b.score {
				*b = best{Span{ms(from), ms(words[j].EndSec)}, score, true}
			}
		}
	}
	if late.ok {
		return late.span, true
	}
	return early.span, early.ok
}

// ms rounds sec to whole milliseconds, as ffmpeg gets times.
func ms(sec float64) float64 { return math.Round(sec*1000) / 1000 }
