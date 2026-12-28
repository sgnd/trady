package media

import (
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Style is how the captions and the heading of a clip look: the template
// of a clip's text layers. It is data only, read from a JSON file, so a
// style someone shares can change how text looks and nothing else. The
// built-in styles are such files too, embedded in Trady, and go through
// the same reader as a person's own. Sizes are shares of the video, so one
// style fits a portrait and a landscape video.
type Style struct {
	// Format is the form of the file, StyleFormat.
	Format int    `json:"format"`
	Name   string `json:"name"`
	About  string `json:"about"`
	Font   string `json:"font"`
	// SizePercent is the text height as a share of the video's shorter side.
	SizePercent float64 `json:"size_percent"`
	Bold        bool    `json:"bold"`
	// Capitals writes every word in capital letters.
	Capitals bool `json:"capitals"`
	// Text is the colour of a word before it is spoken, Spoken the colour it
	// turns while it is spoken, Outline the colour around the letters; each
	// as #RRGGBB.
	Text   string `json:"text"`
	Spoken string `json:"spoken"`
	// Highlight is how a word turns Spoken: fill (from left to right while
	// it is spoken), jump (at once when it starts) or none (it stays Text).
	Highlight string `json:"highlight"`
	Outline   string `json:"outline"`
	// OutlineWidth is none, thin, normal or thick.
	OutlineWidth string `json:"outline_width"`
	// Box is the colour of a box behind the words, or "" for none; a box
	// is drawn in place of the outline.
	Box string `json:"box"`
	// Position is where the lines stand: bottom, bottom-left, middle or
	// top; MarginPercent how far from that edge, as a share of the video's
	// height (not used in the middle).
	Position      string       `json:"position"`
	MarginPercent float64      `json:"margin_percent"`
	WordsPerLine  int          `json:"words_per_line"`
	Heading       HeadingStyle `json:"heading"`
	// BuiltIn is true for a style that ships with Trady; a file cannot set it.
	BuiltIn bool `json:"-"`
}

// HeadingStyle is how the heading (`clip create --heading on`) looks, and
// how long it stands: at the top of the clip, in a box.
type HeadingStyle struct {
	Font        string  `json:"font"`
	SizePercent float64 `json:"size_percent"`
	Bold        bool    `json:"bold"`
	Text        string  `json:"text"`
	Box         string  `json:"box"`
	// ForSec is how long it stands from where the moment starts, when
	// --heading-for does not say: 1 to 60 seconds, or 0 for the whole moment.
	ForSec float64 `json:"for_sec"`
	// FadeMS is how long it takes to fade in, and to fade out at its end.
	FadeMS int `json:"fade_ms"`
}

// StyleFormat is the form of a style file. A file of another form is refused.
const StyleFormat = 1

// MaxStyleFile is the largest style file Trady reads, in bytes.
const MaxStyleFile = 64 << 10

// ErrStyleInvalid is the error of a style file that is not one Trady reads.
var ErrStyleInvalid = errors.New("not a style file Trady reads")

//go:embed styles/*.json
var builtInFiles embed.FS

// builtInOrder is the order `style list` shows the built-in styles in,
// the default first.
var builtInOrder = []string{"highlight", "karaoke", "boxed", "lower-third", "minimal"}

// Styles are the built-in caption styles, read from their files.
var Styles = func() []Style {
	var all []Style
	for _, name := range builtInOrder {
		b, err := builtInFiles.ReadFile("styles/" + name + ".json")
		if err != nil {
			panic("trady: no built-in style file " + name)
		}
		s, err := ParseStyle(b)
		if err != nil || s.Name != name {
			panic(fmt.Sprintf("trady: built-in style %s: %v", name, err))
		}
		s.BuiltIn = true
		all = append(all, s)
	}
	return all
}()

// DefaultStyle is the look of word captions since trady first had them:
// white words that fill with yellow as each is spoken, with a black
// outline, at the bottom.
var DefaultStyle = Styles[0]

// StyleNamed finds a built-in style by its name.
func StyleNamed(name string) (Style, bool) {
	i := slices.IndexFunc(Styles, func(s Style) bool { return s.Name == name })
	if i < 0 {
		return Style{}, false
	}
	return Styles[i], true
}

// IsStyleFile says whether the value of --style names a file rather than
// a built-in style: it ends in .json or holds a / or \.
func IsStyleFile(v string) bool {
	return strings.HasSuffix(strings.ToLower(v), ".json") || strings.ContainsAny(v, `/\`)
}

// ReadStyleFile reads the style file at path. A path that is not there
// gives an error that is os.ErrNotExist; anything else that is not a
// style file gives ErrStyleInvalid. Only a regular file is read, so a
// pipe or a device cannot make it wait or read without end.
func ReadStyleFile(path string) (Style, error) {
	f, err := openStyleFile(path)
	if err != nil {
		return Style{}, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, MaxStyleFile+1))
	if err != nil {
		return Style{}, err
	}
	return ParseStyle(b)
}

// openStyleFile opens path without waiting for a writer (a pipe put there
// after a look would make a plain open wait), then checks on the open
// handle that it is a regular file.
func openStyleFile(path string) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|openNoWait, 0)
	if err != nil {
		return nil, err
	}
	fi, err := f.Stat()
	if err == nil && !fi.Mode().IsRegular() {
		err = fmt.Errorf("%w: it is not a regular file", ErrStyleInvalid)
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

// ParseStyle reads a style file: one JSON object of StyleFormat with every
// key of Style and no other, each value in its range. Text values that end
// up in an ASS file (fonts) take only letters, digits, spaces and . _ -,
// so they cannot add a field, a tag or a line, and are never a path.
func ParseStyle(b []byte) (Style, error) {
	if len(b) > MaxStyleFile {
		return Style{}, fmt.Errorf("%w: it is larger than %d KiB", ErrStyleInvalid, MaxStyleFile>>10)
	}
	if err := checkKeys(b); err != nil {
		return Style{}, err
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	var s Style
	if err := dec.Decode(&s); err != nil {
		return Style{}, decodeProblem(err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return Style{}, fmt.Errorf("%w: it holds more than one JSON object", ErrStyleInvalid)
	}
	if p := s.problem(); p != "" {
		return Style{}, fmt.Errorf("%w: %s", ErrStyleInvalid, p)
	}
	s.Text, s.Spoken, s.Outline, s.Box = strings.ToUpper(s.Text), strings.ToUpper(s.Spoken), strings.ToUpper(s.Outline), strings.ToUpper(s.Box)
	s.Heading.Text, s.Heading.Box = strings.ToUpper(s.Heading.Text), strings.ToUpper(s.Heading.Box)
	return s, nil
}

// keysOf are the JSON keys of the fields of struct v, in order.
func keysOf(v any) []string {
	var keys []string
	t := reflect.TypeOf(v)
	for i := range t.NumField() {
		if name, _, _ := strings.Cut(t.Field(i).Tag.Get("json"), ","); name != "" && name != "-" {
			keys = append(keys, name)
		}
	}
	return keys
}

var (
	styleKeys   = keysOf(Style{})
	headingKeys = keysOf(HeadingStyle{})
)

// unknownKeyHint is how to see every key of a style file.
const unknownKeyHint = "`trady style export highlight --to FILE` writes a file with every key"

// checkKeys reads the keys of a style file as they are written, which
// encoding/json does not: each key of Style and of its heading is there
// once, in the same capitals, and there is no other. A missing key would
// otherwise take its zero value without a word.
func checkKeys(b []byte) error {
	return objectKeys(json.NewDecoder(bytes.NewReader(b)), "", styleKeys)
}

func objectKeys(dec *json.Decoder, prefix string, want []string) error {
	notJSON := fmt.Errorf("%w: it is not JSON", ErrStyleInvalid)
	tok, err := dec.Token()
	if err != nil {
		return notJSON
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		if prefix == "" {
			return fmt.Errorf("%w: it is not one JSON object", ErrStyleInvalid)
		}
		return fmt.Errorf("%w: %s is an object", ErrStyleInvalid, strings.TrimSuffix(prefix, "."))
	}
	seen := map[string]bool{}
	for dec.More() {
		tok, err := dec.Token()
		key, ok := tok.(string)
		if err != nil || !ok {
			return notJSON
		}
		switch {
		case !slices.Contains(want, key):
			return fmt.Errorf("%w: unknown key %s; %s", ErrStyleInvalid, short(prefix+key), unknownKeyHint)
		case seen[key]:
			return fmt.Errorf("%w: the key %q is there twice", ErrStyleInvalid, prefix+key)
		}
		seen[key] = true
		if prefix == "" && key == "heading" {
			if err := objectKeys(dec, "heading.", headingKeys); err != nil {
				return err
			}
			continue
		}
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return notJSON
		}
	}
	if _, err := dec.Token(); err != nil {
		return notJSON
	}
	for _, k := range want {
		if !seen[k] {
			return fmt.Errorf("%w: missing key %q; %s", ErrStyleInvalid, prefix+k, unknownKeyHint)
		}
	}
	return nil
}

// decodeProblem says what is wrong with a file encoding/json refused,
// without quoting the file: a key it does not know, a value of the wrong
// kind, or no JSON at all.
func decodeProblem(err error) error {
	var syntax *json.SyntaxError
	var kind *json.UnmarshalTypeError
	switch {
	case errors.As(err, &kind) && kind.Field == "":
		return fmt.Errorf("%w: it is not one JSON object", ErrStyleInvalid)
	case errors.As(err, &kind):
		return fmt.Errorf("%w: %s is a %s, not a %s", ErrStyleInvalid, kind.Field, kind.Type, kind.Value)
	case errors.As(err, &syntax), errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return fmt.Errorf("%w: it is not JSON", ErrStyleInvalid)
	}
	return fmt.Errorf("%w: it is not JSON", ErrStyleInvalid)
}

var (
	styleName  = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)
	fontName   = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9 ._-]{0,62}[A-Za-z0-9])?$`)
	hexColour  = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)
	highlights = []string{"fill", "jump", "none"}
	widths     = []string{"none", "thin", "normal", "thick"}
	positions  = []string{"bottom", "bottom-left", "middle", "top"}
)

// problem is the first thing wrong with s as a style, or "".
func (s Style) problem() string {
	var p []string
	check := func(bad bool, format string, a ...any) {
		if bad {
			p = append(p, fmt.Sprintf(format, a...))
		}
	}
	check(s.Format != StyleFormat, "format is %d, not %d", StyleFormat, s.Format)
	check(!styleName.MatchString(s.Name), "name is a word of lower-case letters, digits and -, at most 32, starting with a letter, not %s", short(s.Name))
	check(s.About == "" || utf8.RuneCountInString(s.About) > 120 || strings.ContainsFunc(s.About, isHiddenRune),
		"about is one line of at most 120 characters, without control or direction marks")
	p = append(p, fontProblem("font", s.Font)...)
	check(outside(s.SizePercent, 2, 15), "size_percent is 2 to 15, not %g", s.SizePercent)
	p = append(p, colourProblem("text", s.Text, false)...)
	p = append(p, colourProblem("spoken", s.Spoken, false)...)
	p = append(p, colourProblem("outline", s.Outline, false)...)
	p = append(p, colourProblem("box", s.Box, true)...)
	check(!slices.Contains(highlights, s.Highlight), "highlight is fill, jump or none, not %s", short(s.Highlight))
	check(!slices.Contains(widths, s.OutlineWidth), "outline_width is none, thin, normal or thick, not %s", short(s.OutlineWidth))
	check(!slices.Contains(positions, s.Position), "position is bottom, bottom-left, middle or top, not %s", short(s.Position))
	check(outside(s.MarginPercent, 0, 45), "margin_percent is 0 to 45, not %g", s.MarginPercent)
	check(s.WordsPerLine < 1 || s.WordsPerLine > 8, "words_per_line is 1 to 8, not %d", s.WordsPerLine)
	h := s.Heading
	p = append(p, fontProblem("heading.font", h.Font)...)
	check(outside(h.SizePercent, 2, 15), "heading.size_percent is 2 to 15, not %g", h.SizePercent)
	p = append(p, colourProblem("heading.text", h.Text, false)...)
	p = append(p, colourProblem("heading.box", h.Box, false)...)
	check(h.ForSec != 0 && outside(h.ForSec, 1, 60), "heading.for_sec is 0 (the whole clip) or 1 to 60, not %g", h.ForSec)
	check(h.FadeMS < 0 || h.FadeMS > 1000, "heading.fade_ms is 0 to 1000, not %d", h.FadeMS)
	if len(p) == 0 {
		return ""
	}
	return p[0]
}

// isHiddenRune is a control character or a format mark (such as the
// marks that turn the direction of text), which would change how a line
// looks in a terminal.
func isHiddenRune(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }

func outside(v, lo, hi float64) bool { return math.IsNaN(v) || v < lo || v > hi }

func fontProblem(key, v string) []string {
	if fontName.MatchString(v) && !strings.Contains(v, "..") {
		return nil
	}
	return []string{fmt.Sprintf("%s is the name of an installed font, in letters, digits, spaces and . _ - (such as Arial), not %s", key, short(v))}
}

func colourProblem(key, v string, empty bool) []string {
	if hexColour.MatchString(v) || empty && v == "" {
		return nil
	}
	none := ""
	if empty {
		none = `, or "" for none`
	}
	return []string{fmt.Sprintf("%s is a colour as #RRGGBB%s, not %s", key, none, short(v))}
}

// short quotes a value for a message, cut at 40 characters.
func short(v string) string {
	if utf8.RuneCountInString(v) > 40 {
		v = string([]rune(v)[:40]) + "..."
	}
	return strconv.Quote(v)
}

// JSON is the style as a file, the form ParseStyle reads.
func (s Style) JSON() []byte {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	_ = enc.Encode(s) // a Style has strings, numbers and booleans only
	return b.Bytes()
}

// For is how long the heading stands as --heading-for writes it: seconds,
// or all for the whole clip.
func (h HeadingStyle) For() string {
	if h.ForSec == 0 {
		return "all"
	}
	return strconv.FormatFloat(h.ForSec, 'f', -1, 64)
}

// assColour turns #RRGGBB into ASS's &HAABBGGRR, fully opaque.
func assColour(hex string) string {
	if len(hex) != 7 || hex[0] != '#' {
		return "&H00FFFFFF"
	}
	return "&H00" + hex[5:7] + hex[3:5] + hex[1:3]
}

// assBold is ASS's bold field.
func assBold(b bool) int {
	if b {
		return -1
	}
	return 0
}

// alignment is the ASS alignment of a position (numpad: 1 bottom left,
// 2 bottom, 5 middle, 8 top).
func alignment(position string) int {
	switch position {
	case "top":
		return 8
	case "middle":
		return 5
	case "bottom-left":
		return 1
	}
	return 2
}

// pixels is pct per cent of n, rounded.
func pixels(n int, pct float64) int { return int(math.Round(float64(n) * pct / 100)) }

// outlinePixels is the outline around text size pixels high.
func outlinePixels(width string, size int) int {
	switch width {
	case "none":
		return 0
	case "thin":
		return max(1, size/30)
	case "thick":
		return max(3, size/10)
	}
	return max(2, size/18)
}

// assStyleLine is the Style line of an ASS file for a width x height video.
// Primary is the colour a word turns (\kf, \k), Secondary its colour
// before; with no highlight both are the text colour. Without a box the
// box behind the text stays as before (BackColour &H64000000); a box
// takes the outline and back colours, as renderers differ on which one
// border style 3 draws.
func (s Style) assStyleLine(width, height int) string {
	size := pixels(min(width, height), s.SizePercent)
	primary := s.Spoken
	if s.Highlight == "none" {
		primary = s.Text
	}
	border, outline, back, edge := 1, assColour(s.Outline), "&H64000000", outlinePixels(s.OutlineWidth, size)
	if s.Box != "" {
		border, outline, back, edge = 3, assColour(s.Box), assColour(s.Box), size/5
	}
	return fmt.Sprintf("Style: Default,%s,%d,%s,%s,%s,%s,%d,0,0,0,100,100,0,0,%d,%d,0,%d,%d,%d,%d,1\n",
		s.Font, size, assColour(primary), assColour(s.Text), outline, back, assBold(s.Bold),
		border, edge, alignment(s.Position), width/16, width/16, pixels(height, s.MarginPercent))
}

// wordTag is the ASS tag that turns a word the spoken colour over cs
// hundredths of a second, by the style's highlight.
func (s Style) wordTag(cs int) string {
	switch s.Highlight {
	case "jump":
		return fmt.Sprintf("{\\k%d}", cs)
	case "none":
		return ""
	}
	return fmt.Sprintf("{\\kf%d}", cs)
}
