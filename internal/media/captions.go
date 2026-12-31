package media

import (
	"fmt"
	"math"
	"regexp"
	"strings"

	"github.com/sgnd/trady/internal/inventory"
)

// SRT builds captions for the spans of the source a clip plays, in order
// (a teaser, then the moment). Times in the file are the clip's own: they
// start at 0, and each span starts where the one before it ends.
// It returns "" when no segment with text falls in a span.
func SRT(segs []inventory.Segment, parts []Span) string {
	var b strings.Builder
	n, offset := 0, 0.0
	for _, p := range parts {
		for _, s := range segs {
			from := math.Max(s.StartSec, p.Start)
			to := math.Min(s.EndSec, p.End)
			text := plainCaption(s.Text)
			if to-from < 0.05 || text == "" {
				continue
			}
			n++
			fmt.Fprintf(&b, "%d\n%s --> %s\n%s\n\n", n, srtTime(from-p.Start+offset), srtTime(to-p.Start+offset), text)
		}
		offset += p.End - p.Start
	}
	return b.String()
}

// WholeSRT is the transcript segs as one .srt on the recording's own
// clock, one cue per segment as SRT makes them, and how many cues it has.
func WholeSRT(segs []inventory.Segment) (string, int) {
	end := 0.0
	for _, s := range segs {
		end = math.Max(end, s.EndSec)
	}
	srt := SRT(segs, []Span{{0, end}})
	return srt, strings.Count(srt, " --> ") // plainCaption leaves no > in the text
}

// SpokenText is the text spoken in the window [start,end) of the source,
// as one line of plain words: each word whose middle falls in the window,
// or, for a segment without word times, its text when it overlaps the
// window as SRT counts it. It returns "" when nothing is spoken there.
func SpokenText(segs []inventory.Segment, start, end float64) string {
	var words []string
	for _, s := range segs {
		if len(s.Words) == 0 {
			if math.Min(s.EndSec, end)-math.Max(s.StartSec, start) >= 0.05 {
				words = append(words, plainCaption(s.Text))
			}
			continue
		}
		for _, w := range s.Words {
			if mid := (w.StartSec + w.EndSec) / 2; mid >= start && mid < end {
				words = append(words, plainCaption(w.Text))
			}
		}
	}
	return strings.Join(strings.Fields(strings.Join(words, " ")), " ")
}

func srtTime(sec float64) string {
	ms := int64(math.Round(sec * 1000))
	h := ms / 3600000
	m := ms / 60000 % 60
	s := ms / 1000 % 60
	return fmt.Sprintf("%02d:%02d:%02d,%03d", h, m, s, ms%1000)
}

// plainCaption drops the characters libass reads as style tags ({\...} and
// <font>), so words in a recording cannot restyle or hide the captions, and
// turns line breaks and other control characters into spaces, so a word
// cannot end a caption line or start a new line of the captions file.
func plainCaption(s string) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case r == '{' || r == '}' || r == '<' || r == '>' || r == '\\':
			return -1
		case r < 0x20 || r == 0x7f || r == '\u2028' || r == '\u2029':
			return ' '
		}
		return r
	}, s)
	return strings.Join(strings.Fields(s), " ")
}

var styleBlocks = regexp.MustCompile(`\{[^}]*\}|<[^>]*>`)

// cleanWord makes a spoken word safe for an ASS file: style blocks such as
// {\an8} and <b> are removed first, then any character libass reads as markup.
func cleanWord(s string) string {
	return plainCaption(styleBlocks.ReplaceAllString(s, ""))
}

// ASS builds word-by-word captions for the spans of the source a clip
// plays, in order (a teaser, then the moment), as an Advanced SubStation
// file in style st: each line shows up to the style's words per line, ends
// at a sentence end, a pause of more than wordPause or the end of a span,
// and every word turns the spoken colour as the style's highlight says. Times are the
// clip's own: they start at 0, and each span starts where the one before
// it ends. A line wider than the room between the side margins wraps.
// width and height are the video's upright size (0 when unknown).
// It returns "" when no word with a time falls in a span, so the caller
// can use SRT instead.
func ASS(segs []inventory.Segment, parts []Span, width, height int, st Style) string {
	type word struct {
		inventory.Word
		part int
	}
	var words []word
	offset := 0.0
	for k, p := range parts {
		for _, s := range segs {
			for _, w := range s.Words {
				if w.EndSec <= p.Start || w.StartSec >= p.End {
					continue
				}
				text := cleanWord(w.Text)
				if text == "" {
					continue
				}
				words = append(words, word{inventory.Word{Text: text, StartSec: math.Max(w.StartSec, p.Start) - p.Start + offset,
					EndSec: math.Min(w.EndSec, p.End) - p.Start + offset}, k})
			}
		}
		offset += p.End - p.Start
	}
	if len(words) == 0 {
		return ""
	}
	if width <= 0 || height <= 0 {
		width, height = 1920, 1080
	}
	var b strings.Builder
	fmt.Fprintf(&b, "[Script Info]\nScriptType: v4.00+\nPlayResX: %d\nPlayResY: %d\nWrapStyle: 0\nScaledBorderAndShadow: yes\n\n", width, height)
	b.WriteString("[V4+ Styles]\nFormat: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, OutlineColour, BackColour, Bold, Italic, Underline, StrikeOut, ScaleX, ScaleY, Spacing, Angle, BorderStyle, Outline, Shadow, Alignment, MarginL, MarginR, MarginV, Encoding\n")
	b.WriteString(st.assStyleLine(width, height) + "\n")
	b.WriteString("[Events]\nFormat: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\n")
	for i := 0; i < len(words); {
		j := i + 1
		for j < len(words) && j-i < max(1, st.WordsPerLine) && !sentenceEnd(words[j-1].Text) && words[j].StartSec-words[j-1].EndSec <= wordPause &&
			words[j].part == words[i].part {
			j++
		}
		line := words[i:j]
		var text strings.Builder
		for k, w := range line {
			dur := w.EndSec - w.StartSec
			if k+1 < len(line) {
				dur = line[k+1].StartSec - w.StartSec // a pause belongs to the word before it
			}
			sep := " "
			if k == len(line)-1 {
				sep = ""
			}
			word := w.Text
			if st.Capitals {
				word = strings.ToUpper(word)
			}
			fmt.Fprintf(&text, "%s%s%s", st.wordTag(int(math.Round(dur*100))), word, sep)
		}
		fmt.Fprintf(&b, "Dialogue: 0,%s,%s,Default,,0,0,0,,%s\n", assTime(line[0].StartSec), assTime(line[len(line)-1].EndSec), text.String())
		i = j
	}
	return b.String()
}

func assTime(sec float64) string {
	cs := int64(math.Round(sec * 100))
	return fmt.Sprintf("%d:%02d:%02d.%02d", cs/360000, cs/6000%60, cs/100%60, cs%100)
}
