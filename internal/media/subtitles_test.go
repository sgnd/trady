package media

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/sgnd/trady/internal/inventory"
)

// shown is a segment as "start-end text".
func shown(segs []inventory.Segment) string {
	var lines []string
	for _, s := range segs {
		lines = append(lines, fmt.Sprintf("%g-%g %s", s.StartSec, s.EndSec, s.Text))
	}
	return strings.Join(lines, "|")
}

func utf16File(order binary.AppendByteOrder, s string) string {
	b := order.AppendUint16(nil, 0xfeff)
	for _, u := range utf16.Encode([]rune(s)) {
		b = order.AppendUint16(b, u)
	}
	return string(b)
}

// Each form of file, and each thing an outside file gets wrong, with what
// Trady keeps of it.
func TestParseSubtitles(t *testing.T) {
	const srt = "1\n00:00:01,000 --> 00:00:02,500\nHello there.\nSecond line\n\n2\n00:01:00,250 --> 00:01:02,000\nBye.\n"
	const srtShown = "1-2.5 Hello there. Second line|60.25-62 Bye."
	cases := []struct {
		name, file, want string
		check            func(Subtitles) bool
	}{
		{"srt", srt, srtShown, func(s Subtitles) bool { return s.Format == "srt" && s.Skipped == 0 }},
		{"srt with a byte order mark and Windows line ends", "\ufeff" + strings.ReplaceAll(srt, "\n", "\r\n"), srtShown, nil},
		{"srt with old Mac line ends", strings.ReplaceAll(srt, "\n", "\r"), srtShown, nil},
		{"UTF-16 little endian", utf16File(binary.LittleEndian, srt), srtShown, nil},
		{"UTF-16 big endian", utf16File(binary.BigEndian, srt), srtShown, nil},
		{"srt without empty lines", "1\n00:00:01,000 --> 00:00:02,000\none\n2\n00:00:02,000 --> 00:00:03,000\ntwo", "1-2 one|2-3 two", nil},
		{"srt whose text is a number", "1\n00:00:01,000 --> 00:00:02,000\n1984\n\n2\n00:00:02,000 --> 00:00:03,000\n2001\n", "1-2 1984|2-3 2001", nil},
		{"srt with an empty line inside a cue", "1\n00:00:01,000 --> 00:00:02,000\none\n\nmore\n\n2\n00:00:02,000 --> 00:00:03,000\ntwo", "1-2 one more|2-3 two", nil},
		{"vtt", "WEBVTT - a title\nKind: captions\n\nSTYLE\n::cue { color: red }\n\nNOTE no cue\n\nintro\n00:01.000 --> 00:02.000 align:start position:0%\n<v Ann>Fish &amp; <i>chips</i>\n\n01:00:00.500 --> 01:00:02.000\nlate\n",
			"1-2 Fish & chips|3600.5-3602 late", func(s Subtitles) bool { return s.Format == "vtt" }},
		{"tags, style blocks and hidden characters", "1\n00:00:01,000 --> 00:00:02,000\n{\\an8}<font color=\"red\">a\x1b[31m\u202eb</font> 3 < 4 > 2\x00c\u200d\n", "1-2 a [31mb 3 < 4 > 2 c\u200d", nil},
		{"a character reference that gives a control character", "WEBVTT\n\n00:01.000 --> 00:02.000\na&#27;[2Jb\n", "1-2 a [2Jb", nil},
		{"out of order", "00:00:05,000 --> 00:00:06,000\nb\n\n00:00:01,000 --> 00:00:02,000\na\n", "1-2 a|5-6 b", func(s Subtitles) bool { return s.Moved == 1 }},
		{"overlapping", "00:00:01,000 --> 00:00:04,000\na\n\n00:00:03,000 --> 00:00:05,000\nb\n", "1-3 a|3-5 b", func(s Subtitles) bool { return s.Overlaps == 1 }},
		{"two cues at one time", "00:00:01,000 --> 00:00:04,000\na\n\n00:00:01,000 --> 00:00:05,000\nb\n", "1-5 a b", func(s Subtitles) bool { return s.Overlaps == 1 }},
		{"broken, backward and endless times", "00:00:02,000 --> 00:00:01,000\nx\n\n00:99:00,000 --> 00:99:01,000\nx\n\n99999999:00:00,000 --> 99999999:00:01,000\nx\n\n00:00:01,000 -->\nx\n\n00:00:01,000 --> 00:00:02,000\nok --> fine\n",
			"1-2 ok --> fine", func(s Subtitles) bool { return s.Skipped == 4 }},
		{"a backward cue at the time of a good one", "00:00:01,000 --> 00:00:02,000\na\n\n00:00:01,000 --> 00:00:00,500\nx\n", "1-2 a", func(s Subtitles) bool { return s.Skipped == 1 }},
		{"a time before the start", "1\n00:00:01,000 --> 00:00:02,000\na\n\n2\n-00:00:01,000 --> 00:00:03,000\nx\n\n3\n00:00:03,000 --> 00:00:04,000\nb\n", "1-2 a|3-4 b", func(s Subtitles) bool { return s.Skipped == 1 }},
		{"sounds and empty cues", "00:00:01,000 --> 00:00:02,000\n[Music]\n\n00:00:02,000 --> 00:00:03,000\n\n00:00:03,000 --> 00:00:04,000\n(low) yes (loud)\n\n00:00:04,000 --> 00:00:05,000\n...\n",
			"3-4 (low) yes (loud)", func(s Subtitles) bool { return s.Skipped == 3 }},
		{"past the end of the recording", "00:01:39,000 --> 00:01:45,000\nlast\n\n00:01:40,000 --> 00:01:41,000\ngone\n", "99-100 last", func(s Subtitles) bool { return s.Outside == 1 }},
		{"a cue with more text than a cue holds", "00:00:01,000 --> 00:00:02,000\n" + strings.Repeat("a", maxCueText+1) + "\n\n00:00:02,000 --> 00:00:03,000\n" + strings.Repeat("b", maxCueText) + "\n",
			"2-3 " + strings.Repeat("b", maxCueText), func(s Subtitles) bool { return s.Skipped == 1 }},
		// the automatic captions of a video site: each cue shows the line before it again
		{"rolling captions", "WEBVTT\n\n00:00:00.080 --> 00:00:02.389 align:start\n \nhello<00:00:00.320><c> everyone</c>\n\n00:00:02.389 --> 00:00:02.399 align:start\nhello everyone\n \n\n00:00:02.399 --> 00:00:04.000 align:start\nhello everyone\nwelcome<00:00:03.000><c> back</c>\n\n00:00:04.000 --> 00:00:04.010\nwelcome back\n \n",
			"0.08-2.399 hello everyone|2.399-4.01 welcome back", nil},
		{"the same words said again later", "00:00:01,000 --> 00:00:02,000\nNo.\n\n00:00:03,000 --> 00:00:04,000\nNo.\n", "1-2 No.|3-4 No.", nil},
	}
	for _, c := range cases {
		s, err := parseSubtitles([]byte(c.file), 0)
		if c.name == "past the end of the recording" {
			s, err = parseSubtitles([]byte(c.file), 100)
		}
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if got := shown(s.Segments); got != c.want {
			t.Errorf("%s:\n got  %q\n want %q", c.name, got, c.want)
		}
		if c.check != nil && !c.check(s) {
			t.Errorf("%s: %+v", c.name, s)
		}
		for i, seg := range s.Segments {
			if seg.Words != nil {
				t.Errorf("%s: segment %d has word times, which the file does not give", c.name, i)
			}
		}
	}
}

// manyWords is an .srt with n cues of words words each, one every sec
// seconds, each a sentence.
func manyWords(n int, every float64, words int) string {
	return strings.ReplaceAll(manyCues(n, every), "\nword ", "\n"+strings.Repeat("why ", words-1))
}

func manyCues(n int, every float64) string {
	var b strings.Builder
	for i := range n {
		at := float64(i) * every
		fmt.Fprintf(&b, "%d\n%s --> %s\nword %d.\n\n", i+1, srtTime(at), srtTime(at+every), i)
	}
	return b.String()
}

func TestParseSubtitlesRefuses(t *testing.T) {
	for _, c := range []struct {
		name, file string
		want       error
	}{
		{"empty", "", ErrSubtitleUnknown},
		{"another text", "just some words\nand --> an arrow\n", ErrSubtitleUnknown},
		{"not UTF-8", "00:00:01,000 --> 00:00:02,000\ncaf\xe9\n", ErrSubtitleEncoding},
		{"half a UTF-16 character", "\xff\xfea", ErrSubtitleEncoding},
		{"no spoken text", "00:00:01,000 --> 00:00:02,000\n[Music]\n", ErrSubtitleNoneInUse},
		{"too large", strings.Repeat("a", MaxSubtitleBytes+1), ErrSubtitleTooLarge},
		{"too many cues", strings.Repeat("0:1-->0:2\n", maxCues+1), ErrSubtitleTooMany},
		{"too much text in a minute", manyWords(400, 0.16, 41), ErrSubtitleTooMany},
		{"too many cues in a minute", manyCues(maxCuesPerMinute+1, 0.06), ErrSubtitleTooMany},
	} {
		if s, err := parseSubtitles([]byte(c.file), 0); !errors.Is(err, c.want) || !SubtitleError(err) {
			t.Errorf("%s: %v (%d segments), want %v", c.name, err, len(s.Segments), c.want)
		}
	}
}

// Thousands of cues, as a long recording has, are read and scored.
func TestManyCues(t *testing.T) {
	s, err := parseSubtitles([]byte(manyCues(3_000, 2)), 0)
	if err != nil || len(s.Segments) != 3_000 {
		t.Fatalf("%d segments, %v", len(s.Segments), err)
	}
	if ms := ScoreMoments("s", s.Segments, "en", 8, nil, Signals{}); len(ms) != 8 {
		t.Errorf("%d moments", len(ms))
	}
}

// The densest file Trady takes is scored without reading its text again for
// each window: what it allocates grows with the segments, not with the
// windows, of which each segment opens over a hundred.
func TestScoringReadsEachSegmentOnce(t *testing.T) {
	s, err := parseSubtitles([]byte(manyWords(1200, 0.16, 3)), 0)
	if err != nil {
		t.Fatal(err)
	}
	n := testing.AllocsPerRun(1, func() { ScoreMoments("s", s.Segments, "en", 8, nil, Signals{}) })
	if most := float64(20 * len(s.Segments)); n > most {
		t.Errorf("%.0f allocations for %d segments, want at most %.0f", n, len(s.Segments), most)
	}
}

// Cues that touch: a moment runs from the start of its first cue to the end
// of its last one, so two moments can touch too.
func TestMomentEndsWithItsCue(t *testing.T) {
	segs := []inventory.Segment{{StartSec: 0, EndSec: 20, Text: "and so"}, {StartSec: 20, EndSec: 40, Text: "Why is it hard?"}, {StartSec: 40, EndSec: 110, Text: "more"}}
	ms := ScoreMoments("s", segs, "", 1, nil, Signals{})
	if len(ms) != 1 || ms[0].StartSec != 20 || ms[0].EndSec != 40 {
		t.Errorf("%+v, want 20 to 40", ms)
	}
}

func TestReadSubtitlesReadsAFileOnly(t *testing.T) {
	dir := t.TempDir()
	if _, err := ReadSubtitles(filepath.Join(dir, "none.srt"), 0); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("no file: %v", err)
	}
	if _, err := ReadSubtitles(dir, 0); err == nil || SubtitleError(err) {
		t.Errorf("a folder: %v", err)
	}
}

// Segments without word times: a pause inside a cue is not taken for the
// end of its speech, nor a pause inside the cue before for the start of a
// moment, so no word of a cue is cut away.
func TestQuietEdgesWithoutWordTimes(t *testing.T) {
	seg := func(from, to float64, text string) inventory.Segment {
		return inventory.Segment{StartSec: from, EndSec: to, Text: text}
	}
	segs := []inventory.Segment{seg(0, 40, "and so on"), seg(41, 60, "Why is it hard to stop?"), seg(62, 130, "and then more")}
	for _, c := range []struct {
		name       string
		quiet      []Span
		start, end float64
	}{
		{"pauses inside the cues", []Span{{39.6, 39.9}, {50, 51}}, 40.75, 60},
		{"silence around the cues", []Span{{40.2, 40.9}, {59, 61}}, 40.65, 59.25},
	} {
		ms := ScoreMoments("s", segs, "", 3, quietAt(c.quiet...), Signals{})
		if len(ms) != 1 || ms[0].StartSec != c.start || ms[0].EndSec != c.end {
			t.Errorf("%s: %+v, want %g to %g", c.name, ms, c.start, c.end)
		}
	}
}

// Without word times there is no teaser and no word-by-word caption: the
// caller uses one line per segment.
func TestNoWordTimesNoWordCaptions(t *testing.T) {
	s, err := parseSubtitles([]byte(manyCues(20, 1)), 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := Teaser(s.Segments, "en", 0, 20); ok {
		t.Error("a teaser without word times")
	}
	if ass := ASS(s.Segments, []Span{{0, 20}}, 0, 0, DefaultStyle); ass != "" {
		t.Errorf("word-by-word captions without word times:\n%s", ass)
	}
	if srt := SRT(s.Segments, []Span{{0, 20}}); strings.Count(srt, "-->") != 20 {
		t.Errorf("one line per segment:\n%s", srt)
	}
}
