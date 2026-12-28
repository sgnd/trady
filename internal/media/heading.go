package media

import (
	"fmt"
	"math"
	"regexp"
	"strings"
)

// assBlocks are the override blocks of an ASS line, such as {\an8}.
var assBlocks = regexp.MustCompile(`\{[^}]*\}`)

// HeadingUntil is how long the heading over a moment momentSec long
// stands, in seconds from the moment's start: forSec, or the whole moment
// when forSec is 0 or longer than the moment.
func HeadingUntil(forSec, momentSec float64) float64 {
	if forSec <= 0 {
		return momentSec
	}
	return math.Min(forSec, momentSec)
}

// headingText makes a title safe for the heading's ASS line and keeps
// what it can as plain characters: style blocks ({\b1}) and braces go,
// since libass reads them as override tags; a backslash stays, with a
// word joiner after it so \N, \n and \h cannot turn into a line break
// or a hard space; < and > stay, since libass does not read them; line
// breaks and other control characters become spaces.
func headingText(s string) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case r == '{' || r == '}':
			return -1
		case r < 0x20 || r == 0x7f || r == '\u2028' || r == '\u2029':
			return ' '
		}
		return r
	}, assBlocks.ReplaceAllString(s, ""))
	s = strings.Join(strings.Fields(s), " ")
	return strings.ReplaceAll(s, `\`, "\\\u2060")
}

// HeadingASS is the heading of a clip as an Advanced SubStation file: the
// text at the top of frame f, wrapped when it is long, in the heading look
// of style st (font, size, bold, text colour, in a box of its box colour);
// shown from from to until, in seconds from the clip's start (from is
// where the moment starts, after a teaser), fading in and out over the
// style's fade.
// width and height are the video's size (0 when unknown). Words in the
// text cannot restyle it (headingText). It returns "" when no text is left
// or until is not after from.
func HeadingASS(text string, from, until float64, width, height int, f Frame, st Style) string {
	text = headingText(text)
	if text == "" || until <= from {
		return ""
	}
	if width <= 0 || height <= 0 {
		width, height = 1920, 1080
	}
	h := st.Heading
	size := pixels(min(width, height), h.SizePercent)
	var b strings.Builder
	fmt.Fprintf(&b, "[Script Info]\nScriptType: v4.00+\nPlayResX: %d\nPlayResY: %d\nWrapStyle: 0\nScaledBorderAndShadow: yes\n\n", width, height)
	b.WriteString("[V4+ Styles]\nFormat: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, OutlineColour, BackColour, Bold, Italic, Underline, StrikeOut, ScaleX, ScaleY, Spacing, Angle, BorderStyle, Outline, Shadow, Alignment, MarginL, MarginR, MarginV, Encoding\n")
	// BorderStyle 3 draws a box behind the text; renderers differ on whether
	// it takes the outline or the back colour, so both are the same
	fmt.Fprintf(&b, "Style: Heading,%s,%d,%s,%s,%s,%s,%d,0,0,0,100,100,0,0,3,%d,0,8,%d,%d,%d,1\n\n",
		h.Font, size, assColour(h.Text), assColour(h.Text), assColour(h.Box), assColour(h.Box), assBold(h.Bold),
		size/5, width/16, width/16, pixels(height, f.headingMarginPercent()))
	b.WriteString("[Events]\nFormat: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\n")
	fmt.Fprintf(&b, "Dialogue: 0,%s,%s,Heading,,0,0,0,,{\\fad(%d,%d)}%s\n", assTime(from), assTime(until), h.FadeMS, h.FadeMS, text)
	return b.String()
}
