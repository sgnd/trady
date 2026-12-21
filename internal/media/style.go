package media

import (
	"fmt"
	"math"
	"slices"
)

// Style is how word-by-word captions look in a clip. Sizes are shares of
// the video, so one style fits a portrait and a landscape video.
type Style struct {
	Name  string `json:"name"`
	About string `json:"about"`
	Font  string `json:"font"`
	// SizePercent is the text height as a share of the video's shorter side.
	SizePercent float64 `json:"size_percent"`
	// Text is the colour of a word before it is spoken, Spoken the colour it
	// fills with while it is spoken, Outline the colour around the letters;
	// each as #RRGGBB.
	Text    string `json:"text"`
	Spoken  string `json:"spoken"`
	Outline string `json:"outline"`
	// Position is where the lines stand; MarginPercent how far from that
	// edge, as a share of the video's height.
	Position      string  `json:"position"`
	MarginPercent float64 `json:"margin_percent"`
	WordsPerLine  int     `json:"words_per_line"`
	BuiltIn       bool    `json:"built_in"`
}

// DefaultStyle is the look of word captions since trady first had them:
// white words that fill with yellow as each is spoken, with a black
// outline, at the bottom.
var DefaultStyle = Style{
	Name: "highlight", About: "white words that fill with yellow as each is spoken, black outline, at the bottom",
	Font: "Arial", SizePercent: 6, Text: "#FFFFFF", Spoken: "#FFD400", Outline: "#000000",
	Position: "bottom", MarginPercent: 8, WordsPerLine: 4, BuiltIn: true,
}

// Styles are the built-in caption styles.
var Styles = []Style{DefaultStyle}

// StyleNamed finds a built-in style by its name.
func StyleNamed(name string) (Style, bool) {
	i := slices.IndexFunc(Styles, func(s Style) bool { return s.Name == name })
	if i < 0 {
		return Style{}, false
	}
	return Styles[i], true
}

// assColour turns #RRGGBB into ASS's &HAABBGGRR, fully opaque.
func assColour(hex string) string {
	if len(hex) != 7 || hex[0] != '#' {
		return "&H00FFFFFF"
	}
	return "&H00" + hex[5:7] + hex[3:5] + hex[1:3]
}

// assStyleLine is the Style line of an ASS file for a width x height video.
// Primary is the colour a word fills with (\kf), Secondary its colour
// before; the box behind the text stays as before (BackColour &H64000000).
func (s Style) assStyleLine(width, height int) string {
	size := int(math.Round(float64(min(width, height)) * s.SizePercent / 100))
	align := 2 // bottom centre
	if s.Position == "top" {
		align = 8
	}
	return fmt.Sprintf("Style: Default,%s,%d,%s,%s,%s,&H64000000,-1,0,0,0,100,100,0,0,1,%d,0,%d,%d,%d,%d,1\n",
		s.Font, size, assColour(s.Spoken), assColour(s.Text), assColour(s.Outline),
		max(2, size/18), align, width/16, width/16, int(math.Round(float64(height)*s.MarginPercent/100)))
}
