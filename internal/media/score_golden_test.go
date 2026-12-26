package media

import (
	"strings"
	"testing"

	"github.com/sgnd/trady/internal/inventory"
)

// goldenTalk is a 4-minute transcript of 6-second sentences with word
// times, lively in three places, for the golden values of the default
// scoring.
func goldenTalk() []inventory.Segment {
	lines := []string{
		"Welcome back to the show everyone.", "Today we talk about money.", "We have a guest with us.",
		"Why does everyone get saving wrong?", "Honestly, the secret is simple.", "Stop buying coffee and learn the rule.",
		"It saved me 40 percent of my budget!", "That is the first part.", "We had some lunch after that.",
		"The weather was fine all week.", "Then we drove home slowly.", "Nothing much happened there.",
		"Here is the worst mistake I ever made.", "I never checked the numbers.", "What would you do instead?",
		"The truth is nobody tells you this.", "Step one is to write it down.", "That changed everything for me!",
		"We went for a walk.", "The park was quiet.", "Then we sat for a while.",
		"Is this the best advice ever?", "Three things matter most.", "First, spend less than you earn.",
		"Second, never borrow for fun.", "Third, the biggest win is time!", "Thanks for listening today.",
		"See you next week.", "Bye for now.", "The end of the show.",
		"We talked a little more.", "About the weather again.", "And some lunch plans.",
		"Then it was dark outside.", "We closed the studio.", "Everyone went home.",
		"The lights went off.", "That was all.", "Good night.", "The last line.",
	}
	segs := make([]inventory.Segment, len(lines))
	for i, l := range lines {
		start := float64(i * 6)
		ws := strings.Fields(l)
		words := make([]inventory.Word, len(ws))
		for k, w := range ws {
			s := start + float64(k)*0.5
			words[k] = inventory.Word{Text: w, StartSec: s, EndSec: s + 0.5}
		}
		segs[i] = inventory.Segment{StartSec: start, EndSec: words[len(words)-1].EndSec, Text: l, Words: words}
	}
	return segs
}

// goldenQuiet has a silence from 1 s to 0.1 s before each 6-second
// sentence starts.
func goldenQuiet(from, to float64) []Span {
	var spans []Span
	for s := 6.0; s < 300; s += 6 {
		if s-1 < to && s-0.1 > from {
			spans = append(spans, Span{max(s-1, from), min(s-0.1, to)})
		}
	}
	return spans
}

// The default scoring (words only, the zero Signals) gives what it gave
// before signals came: these values are from main at v1.3.0.
func TestScoreMomentsDefaultUnchanged(t *testing.T) {
	type golden struct {
		title, category string
		score           int
		start, end      float64
	}
	want := map[string][]golden{
		"no quiet": {
			{"Why does everyone get saving wrong?", "quotable", 99, 17.75, 76},
			{"The truth is nobody tells you this.", "informational", 99, 89.75, 146.5},
			{"And some lunch plans.", "story", 56, 191.75, 211.5},
		},
		"quiet": {
			{"Why does everyone get saving wrong?", "quotable", 99, 17.65, 77.25},
			{"The truth is nobody tells you this.", "informational", 99, 89.65, 146.5},
			{"And some lunch plans.", "story", 56, 191.65, 211.5},
		},
	}
	for name, quiet := range map[string]Quiet{"no quiet": nil, "quiet": goldenQuiet} {
		got := ScoreMoments("g", goldenTalk(), "", 3, quiet, Signals{})
		if len(got) != len(want[name]) {
			t.Fatalf("%s: got %d moments, want %d", name, len(got), len(want[name]))
		}
		for i, w := range want[name] {
			m := got[i]
			if m.Title != w.title || m.Category != w.category || m.Score != w.score || m.StartSec != w.start || m.EndSec != w.end || m.SourceID != "g" || m.Signals != nil {
				t.Errorf("%s %d: got %+v\nwant %+v and no signals", name, i, m, w)
			}
		}
	}
}
