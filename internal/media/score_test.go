package media

import (
	"math"
	"strings"
	"testing"

	"github.com/sgnd/trady/internal/inventory"
)

// talk builds a transcript of 5-second sentences.
func talk(lines ...string) []inventory.Segment {
	segs := make([]inventory.Segment, len(lines))
	for i, l := range lines {
		segs[i] = inventory.Segment{StartSec: float64(i * 5), EndSec: float64(i*5 + 5), Text: l}
	}
	return segs
}

func TestScoreMomentsPicksTheLivelyPart(t *testing.T) {
	var lines []string
	for i := 0; i < 12; i++ {
		lines = append(lines, "We talked about the weather a bit.")
	}
	lines = append(lines,
		"Why does everyone get this wrong?",
		"Honestly, the secret is simple.",
		"Stop doing the first step and learn the rule.",
		"It saved me 40 percent of my time!",
	)
	for i := 0; i < 12; i++ {
		lines = append(lines, "And then we had some lunch.")
	}
	ms := ScoreMoments("p", talk(lines...), 1)
	if len(ms) != 1 {
		t.Fatalf("got %d moments", len(ms))
	}
	m := ms[0]
	// the lively part runs from 60s to 80s
	if m.StartSec > 60 || m.EndSec < 80 {
		t.Fatalf("moment %v-%v misses the lively part: %+v", m.StartSec, m.EndSec, m)
	}
	if m.EndSec-m.StartSec < minClip || m.EndSec-m.StartSec > maxClip {
		t.Fatalf("bad length: %+v", m)
	}
	if m.SourceID != "p" || m.Title == "" || m.Score < 1 || m.Score > 99 {
		t.Fatalf("bad moment: %+v", m)
	}
}

func TestScoreMomentsNoOverlap(t *testing.T) {
	var lines []string
	for i := 0; i < 60; i++ {
		lines = append(lines, "Why is this the secret rule everyone gets wrong?")
	}
	ms := ScoreMoments("p", talk(lines...), 5)
	if len(ms) != 5 {
		t.Fatalf("got %d moments", len(ms))
	}
	for i := 1; i < len(ms); i++ {
		if ms[i].StartSec < ms[i-1].EndSec {
			t.Fatalf("moments overlap: %+v and %+v", ms[i-1], ms[i])
		}
	}
}

func TestScoreMomentsEmpty(t *testing.T) {
	if ms := ScoreMoments("p", nil, 3); len(ms) != 0 {
		t.Fatalf("no transcript: got %d", len(ms))
	}
	// too short for a clip
	if ms := ScoreMoments("p", talk("Hello.", "Bye."), 3); len(ms) != 0 {
		t.Fatalf("10s transcript: got %d", len(ms))
	}
}

func TestTitle(t *testing.T) {
	if got := title("Short one. More text."); got != "Short one." {
		t.Fatalf("got %q", got)
	}
	long := strings.Repeat("word ", 30)
	if got := title(long); len([]rune(got)) > 61 || !strings.HasSuffix(got, "…") {
		t.Fatalf("got %q", got)
	}
}

func TestMomentCount(t *testing.T) {
	for dur, want := range map[float64]int{0: 1, 300: 2, 3600: 8} {
		if got := MomentCount(dur); got != want {
			t.Errorf("%v: got %d want %d", dur, got, want)
		}
	}
}

// A window opens a short lead-in before its first word, so the cut does
// not start inside that word: never before the end of the word before it,
// and never before 0. The end stays on the last word's end.
func TestScoreMomentsStartsWithALeadIn(t *testing.T) {
	cases := []struct {
		name       string
		segs       []inventory.Segment
		start, end float64
	}{
		{"near the start of the recording", []inventory.Segment{
			{StartSec: 0.1, EndSec: 6, Text: "Why is it"},
			{StartSec: 6, EndSec: 16.1, Text: "hard to stop?"},
		}, 0, 16.1},
		{"far from the word before", []inventory.Segment{
			{StartSec: 0, EndSec: 3, Text: "and so on"},
			{StartSec: 46.1, EndSec: 51, Text: "Why is it"},
			{StartSec: 51, EndSec: 61.2, Text: "hard to stop?"},
		}, 45.85, 61.2},
		{"close to the word before", []inventory.Segment{
			{StartSec: 0, EndSec: 46, Text: "and so on"},
			{StartSec: 46.1, EndSec: 51, Text: "Why is it"},
			{StartSec: 51, EndSec: 61.2, Text: "hard to stop?"},
		}, 46, 61.2},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ms := ScoreMoments("p", c.segs, 3)
			if len(ms) != 1 {
				t.Fatalf("got %d moments, want 1: %+v", len(ms), ms)
			}
			if got := ms[0]; math.Abs(got.StartSec-c.start) > 1e-9 || got.EndSec != c.end {
				t.Errorf("moment %v to %v, want %v to %v", got.StartSec, got.EndSec, c.start, c.end)
			}
		})
	}
}
