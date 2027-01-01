package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/sgnd/trady/internal/media"
	"github.com/sgnd/trady/internal/out"
)

// styleView is a style as `style list` and `style show` print it: its
// values, whether it ships with Trady, and the file it was read from.
type styleView struct {
	media.Style
	BuiltIn bool   `json:"built_in"`
	File    string `json:"file,omitempty"`
}

func viewOf(s media.Style, file string) styleView {
	return styleView{Style: s, BuiltIn: s.BuiltIn, File: file}
}

type styleListData struct {
	Styles []styleView `json:"styles"`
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
	d := styleListData{}
	for _, s := range media.Styles {
		d.Styles = append(d.Styles, viewOf(s, ""))
	}
	out.P.Print(d)
	return 0
}

type styleShowData struct {
	Style styleView `json:"style"`
	Note  string    `json:"note"`
}

func (d styleShowData) Text() string {
	s, h := d.Style, d.Style.Heading
	from := "built in"
	if !s.BuiltIn {
		from = "file " + pathLine(s.File)
	}
	return fmt.Sprintf("name: %s (%s)\nabout: %s\nfont: %s, %g%% of the video's shorter side, bold %v, capitals %v\n"+
		"colours: text %s, spoken word %s (%s), outline %s (%s), box %s\nposition: %s, %g%% of the height from the edge\nwords per line: %d\n"+
		"heading: %s, %g%%, bold %v, text %s on a %s box, %s s, fade %d ms\nnote: %s",
		s.Name, from, out.SafeText(s.About), s.Font, s.SizePercent, s.Bold, s.Capitals,
		s.Text, s.Spoken, s.Highlight, s.Outline, s.OutlineWidth, boxText(s.Box), s.Position, s.MarginPercent, s.WordsPerLine,
		h.Font, h.SizePercent, h.Bold, h.Text, h.Box, h.For(), h.FadeMS, d.Note)
}

func boxText(box string) string {
	if box == "" {
		return "none"
	}
	return box
}

// styleNote says what a style does not cover.
const styleNote = "a style shapes word-by-word captions and the heading; a transcript without word times gets one plain line per segment, and `trady transcript create` gives it word times"

func styleShow(c call) int {
	if err := c.want("STYLE"); err != nil {
		return c.fail(err)
	}
	s, file, err := findStyle(c.pos[0])
	if err != nil {
		return c.fail(err)
	}
	out.P.Print(styleShowData{Style: viewOf(s, file), Note: styleNote})
	return 0
}

type styleExportData struct {
	Style  string `json:"style"`
	File   string `json:"file"`
	dryRun bool
}

func (d styleExportData) Text() string {
	if d.dryRun {
		return fmt.Sprintf("would write the style %s to %s", d.Style, pathLine(d.File))
	}
	return fmt.Sprintf("wrote the style %s to %s\nnext: change it, then `trady clip create NAME --style %s`", d.Style, pathLine(d.File), fileQuote(d.File))
}

// styleExport writes a style to a new file, the form `--style FILE` reads,
// for a person to change. It never writes over a file.
func styleExport(c call) int {
	if err := c.want("STYLE"); err != nil {
		return c.fail(err)
	}
	to := c.vals["--to"]
	if to == "" {
		return c.fail(c.usage("--to FILE is the file to write the style to"))
	}
	s, _, err := findStyle(c.pos[0])
	if err != nil {
		return c.fail(err)
	}
	abs, aerr := filepath.Abs(to)
	if aerr != nil {
		return c.fail(aerr)
	}
	d := styleExportData{Style: s.Name, File: abs}
	if _, serr := os.Lstat(abs); serr == nil {
		return c.fail(errc(codeFileExists, "%s is there already; nothing was written", pathLine(abs)).
			WithHint("give another file with --to"))
	}
	if e := exportFolder(filepath.Dir(abs)); e != nil {
		return c.fail(e)
	}
	if c.on("--dry-run") {
		out.P.DryRun()
		d.dryRun = true
		out.P.Print(d)
		return 0
	}
	if werr := media.WriteFile(abs, s.JSON(), false); werr != nil {
		return c.fail(errc(codeWriteFailed, "%s", pathLine(werr.Error())))
	}
	out.P.Print(d)
	return 0
}

// findStyle finds the style that --style or a NAME word names: a built-in
// by its name, or a style file (media.IsStyleFile) by its path, which it
// returns made absolute.
func findStyle(v string) (media.Style, string, *out.Error) {
	if !media.IsStyleFile(v) {
		s, ok := media.StyleNamed(v)
		if !ok {
			return s, "", errc(codeStyleNotFound, "Trady has no caption style %q", out.SafeText(v))
		}
		return s, "", nil
	}
	abs, err := filepath.Abs(v)
	if err != nil {
		return media.Style{}, "", errc(codeFileNotFound, "%s: %v", out.SafeText(v), pathLine(err.Error()))
	}
	s, err := media.ReadStyleFile(abs)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return s, "", errc(codeFileNotFound, "no style file at %s", pathLine(abs)).
			WithHint("write one with `trady style export highlight --to FILE`, then change it")
	case errors.Is(err, media.ErrStyleInvalid):
		return s, "", errc(codeStyleInvalid, "%s: %v", pathLine(abs), pathLine(err.Error()))
	case err != nil:
		return s, "", errc(codeFileNotFound, "%s: %v", pathLine(abs), pathLine(err.Error()))
	}
	return s, abs, nil
}

// styleOf is the style in the flags of a run: the style file's values the
// command read when it started (--style-json), else the built-in named.
func styleOf(flags map[string]string) (media.Style, *out.Error) {
	if data, ok := flags["--style-json"]; ok {
		s, err := media.ParseStyle([]byte(data))
		if err != nil {
			return s, errc(codeStyleInvalid, "the run's style: %v", pathLine(err.Error()))
		}
		return s, nil
	}
	s, _, err := findStyle(flags["--style"])
	return s, err
}
