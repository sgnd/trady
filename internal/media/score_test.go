package media

import (
	"math"
	"os"
	"path/filepath"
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
	ms := ScoreMoments("p", talk(lines...), "", 1, nil, Signals{})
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
	ms := ScoreMoments("p", talk(lines...), "", 5, nil, Signals{})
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
	if ms := ScoreMoments("p", nil, "", 3, nil, Signals{}); len(ms) != 0 {
		t.Fatalf("no transcript: got %d", len(ms))
	}
	// too short for a clip
	if ms := ScoreMoments("p", talk("Hello.", "Bye."), "", 3, nil, Signals{}); len(ms) != 0 {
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

// The rule docs/features/clips.md gives: one moment for each full 2
// minutes, at least 1 and at most 8.
func TestMomentCount(t *testing.T) {
	for dur, want := range map[float64]int{0: 1, 119: 1, 239: 1, 240: 2, 300: 2, 959: 7, 960: 8, 3600: 8} {
		if got := MomentCount(dur); got != want {
			t.Errorf("%v: got %d want %d", dur, got, want)
		}
	}
	b, err := os.ReadFile(filepath.Join("..", "..", "docs", "features", "clips.md"))
	if err != nil {
		t.Fatal(err)
	}
	if want := "one for each full 2 minutes, at least 1 and at most 8"; !strings.Contains(strings.Join(strings.Fields(string(b)), " "), want) {
		t.Errorf("clips.md does not say %q", want)
	}
}

// A window opens a short lead-in before its first word, so the cut does
// not start inside that word: never before the start of the word before
// it, and never before 0. The last window of a transcript ends on its last
// word's end.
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
			{StartSec: 0, EndSec: 46, Text: "and so on", Words: []inventory.Word{
				{Text: "and", StartSec: 0, EndSec: 1}, {Text: "on", StartSec: 45.95, EndSec: 46}}},
			{StartSec: 46.1, EndSec: 51, Text: "Why is it"},
			{StartSec: 51, EndSec: 61.2, Text: "hard to stop?"},
		}, 45.95, 61.2},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ms := ScoreMoments("p", c.segs, "", 3, nil, Signals{})
			if len(ms) != 1 {
				t.Fatalf("got %d moments, want 1: %+v", len(ms), ms)
			}
			if got := ms[0]; math.Abs(got.StartSec-c.start) > 1e-9 || got.EndSec != c.end {
				t.Errorf("moment %v to %v, want %v to %v", got.StartSec, got.EndSec, c.start, c.end)
			}
		})
	}
}

// touching is speech as whisper-cli writes it with -ml 1: each word ends
// where the next one starts, so the segments touch and their end times say
// nothing of the pause between them. The window that scores is "Why is it
// hard to stop?", from 41 to 62.
func touching(lastWord float64) []inventory.Segment {
	w := func(text string, start, end float64) inventory.Word {
		return inventory.Word{Text: text, StartSec: start, EndSec: end}
	}
	return []inventory.Segment{
		{StartSec: 0, EndSec: 41, Text: "and so on", Words: []inventory.Word{w("and", 0, 1), w("so", 1, 40), w("on", 40, 41)}},
		{StartSec: 41, EndSec: 50, Text: "Why is it", Words: []inventory.Word{w("Why", 41, 42), w("is", 42, 46), w("it", 46, 50)}},
		{StartSec: 50, EndSec: 62, Text: "hard to stop?", Words: []inventory.Word{w("hard", 50, 52), w("to", 52, lastWord), w("stop?", lastWord, 62)}},
		{StartSec: 62, EndSec: 130, Text: "and then more", Words: []inventory.Word{w("and", 62, 63), w("then", 63, 129), w("more", 129, 130)}},
	}
}

// quietAt answers like Silences would for a recording that is silent in
// spans: the parts of spans between from and to.
func quietAt(spans ...Span) Quiet {
	return func(from, to float64) []Span {
		var out []Span
		for _, s := range spans {
			if s.End > from && s.Start < to {
				out = append(out, Span{max(s.Start, from), min(s.End, to)})
			}
		}
		return out
	}
}

// On touching segments a window still starts a lead-in before its first
// word, and ends a lead-out before the next segment's first word, but
// never before its own last word starts.
func TestScoreMomentsEdgesOnTouchingSegments(t *testing.T) {
	cases := []struct {
		name       string
		lastWord   float64
		quiet      Quiet
		start, end float64
	}{
		{"no audio: lead-in and lead-out", 55, nil, 40.75, 61.75},
		{"no audio: the last word starts late", 61.9, nil, 40.75, 61.9},
		// the word before really ends at 40.3 and "Why" starts at 40.6;
		// "stop?" really ends at 57 and the next word starts at 61.9
		{"in the silences of the audio", 55, quietAt(Span{40.3, 40.6}, Span{57, 61.9}), 40.35, 57.25},
		{"a short silence before the first word", 55, quietAt(Span{40.5, 40.6}, Span{57, 61.9}), 40.5, 57.25},
		// a soft recording is all below the threshold: no silence says
		// where the last word ends, so the transcript edges stay
		{"all quiet", 55, quietAt(Span{0, 130}), 40.75, 61.75},
		{"no silence found", 55, quietAt(), 40.75, 61.75},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ms := ScoreMoments("p", touching(c.lastWord), "", 3, c.quiet, Signals{})
			if len(ms) != 1 {
				t.Fatalf("got %d moments, want 1: %+v", len(ms), ms)
			}
			if got := ms[0]; math.Abs(got.StartSec-c.start) > 1e-9 || math.Abs(got.EndSec-c.end) > 1e-9 {
				t.Errorf("moment %v to %v, want %v to %v", got.StartSec, got.EndSec, c.start, c.end)
			}
		})
	}
}

// Two moments that share one short pause do not overlap once both move
// into it.
func TestScoreMomentsSharedPauseNoOverlap(t *testing.T) {
	var lines []string
	for i := 0; i < 60; i++ {
		lines = append(lines, "Why is this the secret rule everyone gets wrong?")
	}
	// every pause is 0.3 s, around each segment edge
	var spans []Span
	for i := 1; i < 60; i++ {
		spans = append(spans, Span{float64(i*5) - 0.2, float64(i*5) + 0.1})
	}
	ms := ScoreMoments("p", talk(lines...), "", 5, quietAt(spans...), Signals{})
	if len(ms) != 5 {
		t.Fatalf("got %d moments", len(ms))
	}
	for i := 1; i < len(ms); i++ {
		if ms[i].StartSec < ms[i-1].EndSec {
			t.Fatalf("moments overlap: %+v and %+v", ms[i-1], ms[i])
		}
	}
}

func TestParseSilences(t *testing.T) {
	stderr := `Input #0, wav, from 'a.wav':
[silencedetect @ 0x1] silence_start: 0.12
[silencedetect @ 0x1] silence_end: 0.5 | silence_duration: 0.38
size=N/A time=00:00:01.50
[silencedetect @ 0x1] silence_start: 1.2
`
	got := parseSilences(stderr, 10, 11.5)
	want := []Span{{10.12, 10.5}, {11.2, 11.5}}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if math.Abs(got[i].Start-want[i].Start) > 1e-9 || math.Abs(got[i].End-want[i].End) > 1e-9 {
			t.Errorf("span %d: got %v, want %v", i, got[i], want[i])
		}
	}
	if got := parseSilences("no silence here\n", 0, 1); len(got) != 0 {
		t.Errorf("no silence: got %v", got)
	}
	// A recording's own metadata tags are printed too; only silencedetect lines count.
	tags := "    comment         : silence_start: 0\n    title           : silence_end: 900\n"
	if got := parseSilences(tags, 10, 11.5); len(got) != 0 {
		t.Errorf("metadata tags read as silence: %v", got)
	}
	// Times outside the span read are clamped to it.
	odd := "[silencedetect @ 0x1] silence_start: -0.02\n[silencedetect @ 0x1] silence_end: 9\n"
	got = parseSilences(odd, 10, 11.5)
	if len(got) != 1 || got[0].Start != 10 || got[0].End != 11.5 {
		t.Errorf("not clamped to the span: %v", got)
	}
}
