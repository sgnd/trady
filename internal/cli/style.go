package cli

import (
	"fmt"
	"strings"

	"github.com/sgnd/trady/internal/media"
	"github.com/sgnd/trady/internal/out"
)

type styleListData struct {
	Styles []media.Style `json:"styles"`
}

func (d styleListData) Text() string {
	var b strings.Builder
	for _, s := range d.Styles {
		def := ""
		if s.Name == media.DefaultStyle.Name {
			def = " (default)"
		}
		fmt.Fprintf(&b, "%-12s %s%s\n", s.Name, s.About, def)
	}
	return strings.TrimSuffix(b.String(), "\n")
}

func styleList(c call) int {
	if err := c.want(); err != nil {
		return c.fail(err)
	}
	out.P.Print(styleListData{Styles: media.Styles})
	return 0
}

type styleShowData struct {
	Style media.Style `json:"style"`
	Note  string      `json:"note"`
}

func (d styleShowData) Text() string {
	s := d.Style
	return fmt.Sprintf("name: %s\nabout: %s\nfont: %s, %g%% of the video's shorter side\ncolours: text %s, spoken word %s, outline %s\nposition: %s, %g%% of the height from the edge\nwords per line: %d\nbuilt in: %v\nnote: %s",
		s.Name, s.About, s.Font, s.SizePercent, s.Text, s.Spoken, s.Outline, s.Position, s.MarginPercent, s.WordsPerLine, s.BuiltIn, d.Note)
}

// styleNote says what a style does not cover.
const styleNote = "a style shapes word-by-word captions; a transcript without word times gets one plain line per segment, and `trady transcript create` again gives it word times"

func styleShow(c call) int {
	if err := c.want("NAME"); err != nil {
		return c.fail(err)
	}
	s, err := styleNamed(c.pos[0])
	if err != nil {
		return c.fail(err)
	}
	out.P.Print(styleShowData{Style: s, Note: styleNote})
	return 0
}

// styleNamed finds a built-in style, or says how to see them.
func styleNamed(name string) (media.Style, *out.Error) {
	s, ok := media.StyleNamed(name)
	if !ok {
		return s, errc(codeStyleNotFound, "Trady has no caption style %q", name)
	}
	return s, nil
}
