package media

import (
	"strings"
	"testing"

	"github.com/sgnd/trady/internal/inventory"
)

// whisper-cli with -ml 1 -sow writes one entry per word.
const perWordJSON = `{"transcription":[
 {"offsets":{"from":0,"to":400},"text":" [_BEG_]"},
 {"offsets":{"from":400,"to":900},"text":" Why"},
 {"offsets":{"from":900,"to":1300},"text":" is"},
 {"offsets":{"from":1300,"to":2000},"text":" this"},
 {"offsets":{"from":2000,"to":2600},"text":" hard"},
 {"offsets":{"from":2600,"to":2700},"text":"?"},
 {"offsets":{"from":2700,"to":3000},"text":" (music)"},
 {"offsets":{"from":3000,"to":3500},"text":" Because"},
 {"offsets":{"from":3500,"to":4000},"text":" nobody"},
 {"offsets":{"from":6000,"to":6500},"text":" checks"},
 {"offsets":{"from":6500,"to":7000},"text":" first."}]}`

func TestParseWhisperWordsGroupsIntoSentences(t *testing.T) {
	segs, err := ParseWhisperJSON([]byte(perWordJSON))
	if err != nil {
		t.Fatal(err)
	}
	if len(segs) != 3 {
		t.Fatalf("want 3 segments (a question, a clause cut by a 2 s pause, the rest), got %d: %+v", len(segs), segs)
	}
	if segs[0].Text != "Why is this hard?" || segs[0].StartSec != 0.4 || segs[0].EndSec != 2.7 {
		t.Errorf("first segment %+v", segs[0])
	}
	if got := len(segs[0].Words); got != 4 {
		t.Fatalf("first segment has %d words, want 4: %+v", got, segs[0].Words)
	}
	if w := segs[0].Words[3]; w.Text != "hard?" || w.StartSec != 2.0 || w.EndSec != 2.7 {
		t.Errorf("the question mark joins its word: %+v", w)
	}
	if segs[1].Text != "Because nobody" || segs[2].Text != "checks first." {
		t.Errorf("segments %q, %q", segs[1].Text, segs[2].Text)
	}
}

// A line must not stay on screen through a long silence: two words, a gap
// longer than wordPause, two words are two lines, and the first ends with its
// own last word.
func TestASSBreaksTheLineAtALongPause(t *testing.T) {
	segs := []inventory.Segment{{StartSec: 0, EndSec: 6, Text: "one two three four", Words: []inventory.Word{
		{Text: "one", StartSec: 0, EndSec: 0.5}, {Text: "two", StartSec: 0.5, EndSec: 1},
		{Text: "three", StartSec: 5, EndSec: 5.5}, {Text: "four", StartSec: 5.5, EndSec: 6}}}}
	var lines []string
	for _, l := range strings.Split(ASS(segs, []Span{{0, 6}}, 1080, 1920, DefaultStyle), "\n") {
		if strings.HasPrefix(l, "Dialogue:") {
			lines = append(lines, l)
		}
	}
	want := []string{
		"Dialogue: 0,0:00:00.00,0:00:01.00,Default,,0,0,0,,{\\kf50}one {\\kf50}two",
		"Dialogue: 0,0:00:05.00,0:00:06.00,Default,,0,0,0,,{\\kf50}three {\\kf50}four",
	}
	if strings.Join(lines, "\n") != strings.Join(want, "\n") {
		t.Errorf("lines:\n%s\nwant:\n%s", strings.Join(lines, "\n"), strings.Join(want, "\n"))
	}

	// a pause of exactly wordPause does not break the line
	short := []inventory.Segment{{Words: []inventory.Word{
		{Text: "one", StartSec: 0, EndSec: 0.5}, {Text: "two", StartSec: 1.5, EndSec: 2}}}}
	if n := strings.Count(ASS(short, []Span{{0, 3}}, 1080, 1920, DefaultStyle), "Dialogue:"); n != 1 {
		t.Errorf("a pause of %v s made %d lines, want 1", wordPause, n)
	}
}

func TestParseWhisperSegmentsHaveNoWords(t *testing.T) {
	segs, err := ParseWhisperJSON([]byte(`{"transcription":[{"offsets":{"from":0,"to":2500},"text":" Hello there."}]}`))
	if err != nil || len(segs) != 1 || len(segs[0].Words) != 0 {
		t.Fatalf("%+v %v", segs, err)
	}
}

func TestASSCaptionsForAWindow(t *testing.T) {
	segs, _ := ParseWhisperJSON([]byte(perWordJSON))
	ass := ASS(segs, []Span{{0.4, 4.0}}, 1080, 1920, DefaultStyle)
	for _, want := range []string{
		"PlayResX: 1080", "PlayResY: 1920", "Style: Default,",
		"Dialogue: 0,0:00:00.00,0:00:02.30,Default,,0,0,0,,{\\kf50}Why {\\kf40}is {\\kf70}this {\\kf70}hard?",
	} {
		if !strings.Contains(ass, want) {
			t.Errorf("ASS lacks %q:\n%s", want, ass)
		}
	}
	if !strings.Contains(ass, "Because") || !strings.Contains(ass, "nobody") {
		t.Error("words after the first sentence are missing")
	}
	if strings.Contains(ass, "checks") {
		t.Error("a word after the window is in the captions")
	}
	if ASS(segs, []Span{{100, 130}}, 1080, 1920, DefaultStyle) != "" {
		t.Error("a window with no speech must give no captions")
	}
	if ASS([]inventory.Segment{{StartSec: 0, EndSec: 5, Text: "no word times"}}, []Span{{0, 5}}, 1080, 1920, DefaultStyle) != "" {
		t.Error("a transcript without word times has no word captions")
	}
}

func TestASSGroupsAtMostFourWords(t *testing.T) {
	var words []inventory.Word
	for i := 0; i < 9; i++ {
		words = append(words, inventory.Word{Text: "w", StartSec: float64(i) * 0.3, EndSec: float64(i)*0.3 + 0.3})
	}
	ass := ASS([]inventory.Segment{{StartSec: 0, EndSec: 2.7, Text: "x", Words: words}}, []Span{{0, 2.7}}, 1920, 1080, DefaultStyle)
	if n := strings.Count(ass, "Dialogue:"); n != 3 {
		t.Errorf("9 words in lines of 4: want 3 dialogue lines, got %d\n%s", n, ass)
	}
}

// Words in a recording must not restyle the captions or run libass commands.
func TestASSDropsStyleTagsFromWords(t *testing.T) {
	seg := inventory.Segment{StartSec: 0, EndSec: 2, Text: "x", Words: []inventory.Word{
		{Text: `{\an8\fs500}Hello`, StartSec: 0, EndSec: 1},
		{Text: `<b>world\N</b>`, StartSec: 1, EndSec: 2},
	}}
	ass := ASS([]inventory.Segment{seg}, []Span{{0, 2}}, 1920, 1080, DefaultStyle)
	body := ass[strings.Index(ass, "Dialogue:"):]
	if strings.Contains(body, `\an8`) || strings.Contains(body, `\fs500`) || strings.Contains(body, "<b>") || strings.Contains(body, `\N`) {
		t.Errorf("a word restyled the captions: %s", body)
	}
	if !strings.Contains(body, "Hello") || !strings.Contains(body, "world") {
		t.Errorf("the words themselves are gone: %s", body)
	}
}

func TestASSScalesTextWithTheVideo(t *testing.T) {
	seg := inventory.Segment{StartSec: 0, EndSec: 1, Text: "x", Words: []inventory.Word{{Text: "hi", StartSec: 0, EndSec: 1}}}
	if p, l := ASS([]inventory.Segment{seg}, []Span{{0, 1}}, 1080, 1920, DefaultStyle), ASS([]inventory.Segment{seg}, []Span{{0, 1}}, 1920, 1080, DefaultStyle); p == l {
		t.Error("portrait and landscape videos need different canvas sizes")
	}
	if !strings.Contains(ASS([]inventory.Segment{seg}, []Span{{0, 1}}, 0, 0, DefaultStyle), "PlayResY: 1080") {
		t.Error("an unknown size falls back to 1920x1080")
	}
}

// A word or a segment holding a line break must not end the caption line:
// in an ASS file the next line could be read as a new Style.
func TestCaptionsDropLineBreaksAndControlCharacters(t *testing.T) {
	evil := "a\nStyle: Default,Arial,400,&H00FFFFFF\r\n\u2028b\u2029c\x07d"
	seg := inventory.Segment{StartSec: 0, EndSec: 2, Text: evil, Words: []inventory.Word{{Text: evil, StartSec: 0, EndSec: 2}}}

	ass := ASS([]inventory.Segment{seg}, []Span{{0, 2}}, 1920, 1080, DefaultStyle)
	if strings.Count(ass, "\nStyle:") != 1 {
		t.Errorf("a word started a second Style line:\n%s", ass)
	}
	dialogue := ass[strings.Index(ass, "Dialogue:"):]
	if strings.Count(strings.TrimRight(dialogue, "\n"), "\n") != 0 {
		t.Errorf("the dialogue spans several lines: %q", dialogue)
	}
	if strings.ContainsAny(dialogue, "\x07\u2028\u2029\r") {
		t.Errorf("control characters left: %q", dialogue)
	}

	srt := SRT([]inventory.Segment{seg}, []Span{{0, 2}})
	blocks := strings.Split(strings.TrimSpace(srt), "\n\n")
	if len(blocks) != 1 || strings.Count(blocks[0], "\n") != 2 {
		t.Errorf("the SRT block was broken: %q", srt)
	}
}

// The built-in style writes the look trady always had: the same Style
// line, value for value, as before styles had names.
func TestDefaultStyleKeepsTheLook(t *testing.T) {
	want := "Style: Default,Arial,65,&H0000D4FF,&H00FFFFFF,&H00000000,&H64000000,-1,0,0,0,100,100,0,0,1,3,0,2,67,67,154,1\n"
	if got := DefaultStyle.assStyleLine(1080, 1920); got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
	if s, ok := StyleNamed("highlight"); !ok || s != DefaultStyle {
		t.Error("highlight is not the built-in style")
	}
	if _, ok := StyleNamed("neon"); ok {
		t.Error("a style trady does not have")
	}
}

// words makes one-word entries, 0.5 s each with no pause, from texts.
func words(from float64, texts ...string) []inventory.Segment {
	es := make([]inventory.Segment, len(texts))
	for i, s := range texts {
		es[i] = inventory.Segment{StartSec: from + float64(i)*0.5, EndSec: from + float64(i)*0.5 + 0.5, Text: s}
	}
	return es
}

// A span with commas and no full stop must not become one long segment: a
// segment that has passed segmentSoft ends at its next comma. 80 s of
// "word," gives no segment much longer than segmentSoft.
func TestGroupWordsSplitsALongSpanAtAComma(t *testing.T) {
	var texts []string
	for i := 0; i < 160; i++ {
		if i%10 == 9 {
			texts = append(texts, "word,")
		} else {
			texts = append(texts, "word")
		}
	}
	texts[len(texts)-1] = "end."
	segs := groupWords(words(0, texts...))
	if len(segs) < 2 {
		t.Fatalf("got %d segments for 80 s of speech", len(segs))
	}
	for i, s := range segs {
		if d := s.EndSec - s.StartSec; d > segmentSoft+5 {
			t.Errorf("segment %d is %v s long", i, d)
		}
		if i < len(segs)-1 && !strings.HasSuffix(s.Text, ",") {
			t.Errorf("segment %d does not end at a comma: %q", i, s.Text)
		}
	}
	// the span now holds windows that end on its full stop
	if ms := ScoreMoments("p", segs, "", 3, nil, Signals{}); len(ms) == 0 {
		t.Error("no moment scored in 80 s of speech")
	}
	// a short span keeps its commas inside
	if segs := groupWords(words(0, "one,", "two,", "three.")); len(segs) != 1 {
		t.Errorf("a 1.5 s sentence split into %d", len(segs))
	}
}

// Without any comma, a segment that reaches segmentHard is split at its
// longest pause, so no segment is longer than segmentHard.
func TestGroupWordsSplitsAtTheLongestPause(t *testing.T) {
	var es []inventory.Segment
	at := 0.0
	for i := 0; i < 100; i++ {
		es = append(es, inventory.Segment{StartSec: at, EndSec: at + 0.5, Text: "word"})
		at += 0.5
		if i == 39 {
			at += 0.8 // the longest pause, under wordPause, after 20 s
		} else if i%7 == 0 {
			at += 0.2
		}
	}
	segs := groupWords(es)
	if len(segs) < 2 {
		t.Fatalf("got %d segments for %v s of speech", len(segs), at)
	}
	if segs[0].Words[len(segs[0].Words)-1].EndSec != es[39].EndSec {
		t.Errorf("first segment ends at %v, want the longest pause after %v", segs[0].EndSec, es[39].EndSec)
	}
	for i, s := range segs {
		if d := s.EndSec - s.StartSec; d > segmentHard {
			t.Errorf("segment %d is %v s long, over %v", i, d, segmentHard)
		}
	}
	n := 0
	for _, s := range segs {
		n += len(s.Words)
	}
	if n != len(es) {
		t.Errorf("segments hold %d words, want %d", n, len(es))
	}
	// one entry longer than segmentHard stays one segment
	if segs := groupWords([]inventory.Segment{{StartSec: 0, EndSec: 40, Text: "word"}}); len(segs) != 1 {
		t.Errorf("one long word gave %d segments", len(segs))
	}
}

// A clip that plays two spans of the recording (a teaser, then the moment)
// has captions for both, on the clip's own clock: the second span starts
// where the first ends. A caption line never runs from one span into the
// next, and .srt numbers run on.
func TestCaptionsOverParts(t *testing.T) {
	segs := []inventory.Segment{
		wordsSeg(w("So", 5.0, 5.5), w("here", 5.5, 6.0)),
		wordsSeg(w("never", 10.0, 10.5), w("trust", 10.5, 11.0), w("it", 11.0, 12.0)),
	}
	parts := []Span{{9.8, 12.0}, {5, 11}}
	ass := ASS(segs, parts, 1920, 1080, DefaultStyle)
	for _, want := range []string{
		"Dialogue: 0,0:00:00.20,0:00:02.20,Default,,0,0,0,,{\\kf50}never {\\kf50}trust {\\kf100}it\n",
		"Dialogue: 0,0:00:02.20,0:00:03.20,Default,,0,0,0,,{\\kf50}So {\\kf50}here\n",
		"Dialogue: 0,0:00:07.20,0:00:08.20,Default,,0,0,0,,{\\kf50}never {\\kf50}trust\n",
	} {
		if !strings.Contains(ass, want) {
			t.Errorf("ASS lacks %q:\n%s", want, ass)
		}
	}
	if n := strings.Count(ass, "Dialogue:"); n != 3 {
		t.Errorf("%d lines, want 3:\n%s", n, ass)
	}
	srt := SRT(segs, parts)
	want := "1\n00:00:00,200 --> 00:00:02,200\nx\n\n" +
		"2\n00:00:02,200 --> 00:00:03,200\nx\n\n" +
		"3\n00:00:07,200 --> 00:00:08,200\nx\n\n"
	if srt != want {
		t.Errorf("SRT:\n got %q\nwant %q", srt, want)
	}
}
