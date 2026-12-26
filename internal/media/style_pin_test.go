package media

import (
	"fmt"
	"testing"

	"github.com/sgnd/trady/internal/inventory"
)

// pinWords are eight spoken words: a sentence end after the third, a
// pause before the fourth, and a word with a style block that must not
// reach the file.
var pinWords = []inventory.Segment{{StartSec: 0.5, EndSec: 4, Text: "x", Words: []inventory.Word{
	{Text: "Hello", StartSec: 0.5, EndSec: 1.0}, {Text: "{\\an8}big", StartSec: 1.1, EndSec: 1.6},
	{Text: "world.", StartSec: 1.6, EndSec: 2.2}, {Text: "Next", StartSec: 2.4, EndSec: 2.8},
	{Text: "line", StartSec: 2.8, EndSec: 3.1}, {Text: "here", StartSec: 3.1, EndSec: 3.4},
	{Text: "and", StartSec: 3.4, EndSec: 3.6}, {Text: "more", StartSec: 3.6, EndSec: 4}}}}

var sprintf = fmt.Sprintf

const assHead = "[Script Info]\nScriptType: v4.00+\nPlayResX: %d\nPlayResY: %d\nWrapStyle: %d\nScaledBorderAndShadow: yes\n\n" +
	"[V4+ Styles]\nFormat: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, OutlineColour, BackColour, Bold, Italic, Underline, StrikeOut, ScaleX, ScaleY, Spacing, Angle, BorderStyle, Outline, Shadow, Alignment, MarginL, MarginR, MarginV, Encoding\n"

const assEvents = "[Events]\nFormat: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\n"

// The default style's files are the ones Trady wrote before styles came
// from files: written out here by hand, byte for byte, so a change to how
// a style is read or drawn cannot change the default clip.
func TestDefaultStyleFilesUnchanged(t *testing.T) {
	const events = assEvents +
		"Dialogue: 0,0:00:00.00,0:00:01.70,Default,,0,0,0,,{\\kf60}Hello {\\kf50}big {\\kf60}world.\n" +
		"Dialogue: 0,0:00:01.90,0:00:03.10,Default,,0,0,0,,{\\kf40}Next {\\kf30}line {\\kf30}here {\\kf20}and\n" +
		"Dialogue: 0,0:00:03.10,0:00:03.50,Default,,0,0,0,,{\\kf40}more\n"
	cases := []struct {
		name string
		got  string
		want string
	}{
		{"captions, landscape", ASS(pinWords, []Span{{0.5, 4}}, 1920, 1080, DefaultStyle),
			sprintf(assHead, 1920, 1080, 2) + "Style: Default,Arial,65,&H0000D4FF,&H00FFFFFF,&H00000000,&H64000000,-1,0,0,0,100,100,0,0,1,3,0,2,120,120,86,1\n\n" + events},
		{"captions, vertical", ASS(pinWords, []Span{{0.5, 4}}, 1080, 1920, DefaultStyle.ForFrame(FrameCrop)),
			sprintf(assHead, 1080, 1920, 2) + "Style: Default,Arial,65,&H0000D4FF,&H00FFFFFF,&H00000000,&H64000000,-1,0,0,0,100,100,0,0,1,3,0,2,67,67,480,1\n\n" + events},
		{"heading, landscape", HeadingASS("Why it {\\b1}failed", 2.5, 5.5, 1920, 1080, FrameOriginal, DefaultStyle),
			sprintf(assHead, 1920, 1080, 0) + "Style: Heading,Arial,65,&H00FFFFFF,&H00FFFFFF,&H00000000,&H00000000,-1,0,0,0,100,100,0,0,3,13,0,8,120,120,65,1\n\n" +
				assEvents + "Dialogue: 0,0:00:02.50,0:00:05.50,Heading,,0,0,0,,{\\fad(200,200)}Why it failed\n"},
		{"heading, vertical", HeadingASS("Why it failed", 0, 3, 1080, 1920, FrameCrop, DefaultStyle.ForFrame(FrameCrop)),
			sprintf(assHead, 1080, 1920, 0) + "Style: Heading,Arial,65,&H00FFFFFF,&H00FFFFFF,&H00000000,&H00000000,-1,0,0,0,100,100,0,0,3,13,0,8,67,67,230,1\n\n" +
				assEvents + "Dialogue: 0,0:00:00.00,0:00:03.00,Heading,,0,0,0,,{\\fad(200,200)}Why it failed\n"},
	}
	for _, c := range cases {
		if c.got != c.want {
			t.Errorf("%s:\ngot  %q\nwant %q", c.name, c.got, c.want)
		}
	}
}
