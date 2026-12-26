package media

import (
	"math"
	"math/rand/v2"
	"testing"

	"github.com/sgnd/trady/internal/inventory"
)

// wordsSeg makes one segment of the words ws.
func wordsSeg(ws ...inventory.Word) inventory.Segment {
	return inventory.Segment{StartSec: ws[0].StartSec, EndSec: ws[len(ws)-1].EndSec, Text: "x", Words: ws}
}

func w(text string, start, end float64) inventory.Word {
	return inventory.Word{Text: text, StartSec: start, EndSec: end}
}

func sameSpan(a, b Span) bool {
	return math.Abs(a.Start-b.Start) < 1e-9 && math.Abs(a.End-b.End) < 1e-9
}

// The teaser is the 2 to 3 seconds that score highest by the moment rules:
// "never trust the plan?" has a cue word and a question; "so we went home
// today." has neither. It starts 0.2 s before its first word and ends at
// its last word's end.
func TestTeaserPicksTheStrongestWindow(t *testing.T) {
	segs := []inventory.Segment{
		wordsSeg(w("so", 4.0, 4.4), w("we", 4.4, 4.8), w("went", 4.8, 5.2), w("home", 5.2, 5.6), w("today.", 5.6, 6.0)),
		wordsSeg(w("never", 10.0, 10.5), w("trust", 10.5, 11.0), w("the", 11.0, 11.2), w("plan?", 11.2, 12.0)),
	}
	got, ok := Teaser(segs, "", 0, 30)
	if want := (Span{9.8, 12.0}); !ok || !sameSpan(got, want) {
		t.Errorf("Teaser = %v, %v; want %v", got, ok, want)
	}
}

// The clip shows its first seconds right after the teaser, so a window in
// the moment's first 3 seconds is taken only when no later one fits.
func TestTeaserSkipsTheMomentsFirstSeconds(t *testing.T) {
	strong := wordsSeg(w("never", 0.5, 0.9), w("trust", 0.9, 1.5), w("the", 1.5, 1.8), w("plan?", 1.8, 2.8))
	plain := wordsSeg(w("we", 20.0, 20.5), w("went", 20.5, 21.0), w("home", 21.0, 21.6), w("today.", 21.6, 22.4))
	if got, ok := Teaser([]inventory.Segment{strong, plain}, "", 0, 30); !ok || !sameSpan(got, Span{19.8, 22.4}) {
		t.Errorf("with a later window: %v, %v; want 19.8 to 22.4", got, ok)
	}
	if got, ok := Teaser([]inventory.Segment{strong}, "", 0, 10); !ok || !sameSpan(got, Span{0.3, 2.8}) {
		t.Errorf("only early words: %v, %v; want 0.3 to 2.8", got, ok)
	}
}

// A teaser stays inside the moment: a word that starts before it is not
// used, and the lead-in stops at the moment's start.
func TestTeaserStaysInTheMoment(t *testing.T) {
	segs := []inventory.Segment{wordsSeg(w("and", 9.5, 10.05), w("never", 10.1, 10.6), w("trust", 10.6, 11.0), w("it?", 11.0, 12.3))}
	if got, ok := Teaser(segs, "", 10, 30); !ok || !sameSpan(got, Span{10.0, 12.3}) {
		t.Errorf("Teaser = %v, %v; want 10 to 12.3", got, ok)
	}
}

// No teaser without words that have times, or when no 2 to 3 second run
// of words is in the moment.
func TestTeaserNone(t *testing.T) {
	cases := map[string][]inventory.Segment{
		"no transcript":      nil,
		"no word times":      {{StartSec: 1, EndSec: 9, Text: "Never trust the plan?"}},
		"one short word":     {wordsSeg(w("never", 5, 6))},
		"words far apart":    {wordsSeg(w("never", 5, 5.5), w("ever", 9, 9.5), w("again", 13, 13.5))},
		"words past the end": {wordsSeg(w("never", 31, 32), w("trust", 32, 33.5))},
		"one word too long":  {wordsSeg(w("neeeever", 5, 8.6))},
		"words before start": {wordsSeg(w("never", 1, 2), w("trust", 2, 3.5))},
	}
	for name, segs := range cases {
		if got, ok := Teaser(segs, "", 4, 30); ok {
			t.Errorf("%s: Teaser = %v, want none", name, got)
		}
	}
}

// Whatever the words, a teaser lies inside the moment, lasts 2 to 3
// seconds, ends at a word's end and starts at most 0.2 s before a word,
// to the millisecond.
func TestTeaserWindowProperty(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for n := 0; n < 500; n++ {
		start := r.Float64() * 20
		end := start + 5 + r.Float64()*40
		var ws []inventory.Word
		at := start - 2 + r.Float64()*2
		for at < end+2 {
			d := 0.1 + r.Float64()*1.2
			ws = append(ws, w([]string{"never", "how?", "so", "42", "the"}[r.IntN(5)], at, at+d))
			at += d + r.Float64()*r.Float64()*2
		}
		segs := []inventory.Segment{wordsSeg(ws...)}
		got, ok := Teaser(segs, "", start, end)
		if !ok {
			continue
		}
		d := got.End - got.Start
		if got.Start < start-1e-3 || got.End > end+1e-3 || d < 2-1e-3 || d > 3+1e-3 { // edges are whole milliseconds
			t.Fatalf("words %v in %.3f to %.3f: teaser %v", ws, start, end, got)
		}
		endsAtWord, startsNearWord := false, false
		for _, x := range ws {
			endsAtWord = endsAtWord || math.Abs(x.EndSec-got.End) < 1e-3
			startsNearWord = startsNearWord || x.StartSec-got.Start >= -1e-3 && x.StartSec-got.Start <= 0.2+1e-3
		}
		if !endsAtWord || !startsNearWord {
			t.Fatalf("teaser %v is not on word edges: %v", got, ws)
		}
	}
}

// Two windows that score the same: the earlier one wins.
func TestTeaserTieGoesToTheEarlier(t *testing.T) {
	segs := []inventory.Segment{
		wordsSeg(w("never", 10.0, 11.0), w("again?", 11.0, 12.2)),
		wordsSeg(w("never", 20.0, 21.0), w("again?", 21.0, 22.2)),
	}
	if got, ok := Teaser(segs, "", 0, 30); !ok || !sameSpan(got, Span{9.8, 12.2}) {
		t.Errorf("Teaser = %v, %v; want 9.8 to 12.2", got, ok)
	}
}
