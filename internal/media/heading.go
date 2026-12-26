package media

import (
	"fmt"
	"math"
	"strings"
)

// headingFade is how long, in milliseconds, the heading takes to fade in,
// and to fade out at its end.
const headingFade = 200

// HeadingUntil is how long the heading over a moment momentSec long
// stands, in seconds from the moment's start: forSec, or the whole moment
// when forSec is 0 or longer than the moment.
func HeadingUntil(forSec, momentSec float64) float64 {
	if forSec <= 0 {
		return momentSec
	}
	return math.Min(forSec, momentSec)
}

// HeadingASS is the heading of a clip as an Advanced SubStation file: the
// text at the top of frame f, wrapped when it is long, in the font and the
// text colour of style st at its size, bold, in a box of its outline
// colour; shown from from to until, in seconds from the clip's start (from
// is where the moment starts, after a teaser), fading in and out.
// width and height are the video's size (0 when unknown). Words in the
// text cannot restyle it (cleanWord). It returns "" when no text is left
// or until is not after from.
func HeadingASS(text string, from, until float64, width, height int, f Frame, st Style) string {
	text = cleanWord(text)
	if text == "" || until <= from {
		return ""
	}
	if width <= 0 || height <= 0 {
		width, height = 1920, 1080
	}
	size := int(math.Round(float64(min(width, height)) * st.SizePercent / 100))
	var b strings.Builder
	fmt.Fprintf(&b, "[Script Info]\nScriptType: v4.00+\nPlayResX: %d\nPlayResY: %d\nWrapStyle: 0\nScaledBorderAndShadow: yes\n\n", width, height)
	b.WriteString("[V4+ Styles]\nFormat: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, OutlineColour, BackColour, Bold, Italic, Underline, StrikeOut, ScaleX, ScaleY, Spacing, Angle, BorderStyle, Outline, Shadow, Alignment, MarginL, MarginR, MarginV, Encoding\n")
	// BorderStyle 3 draws a box behind the text; renderers differ on whether
	// it takes the outline or the back colour, so both are the same
	fmt.Fprintf(&b, "Style: Heading,%s,%d,%s,%s,%s,%s,-1,0,0,0,100,100,0,0,3,%d,0,8,%d,%d,%d,1\n\n",
		st.Font, size, assColour(st.Text), assColour(st.Text), assColour(st.Outline), assColour(st.Outline),
		size/5, width/16, width/16, int(math.Round(float64(height)*f.headingMarginPercent()/100)))
	b.WriteString("[Events]\nFormat: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\n")
	fmt.Fprintf(&b, "Dialogue: 0,%s,%s,Heading,,0,0,0,,{\\fad(%d,%d)}%s\n", assTime(from), assTime(until), headingFade, headingFade, text)
	return b.String()
}
