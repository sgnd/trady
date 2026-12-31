package media

import (
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The built-in styles, in the order `style list` shows them: the default
// first, then four that look clearly different.
func TestBuiltInStyles(t *testing.T) {
	var names []string
	for _, s := range Styles {
		names = append(names, s.Name)
		if !s.BuiltIn || s.About == "" || s.Format != StyleFormat {
			t.Errorf("%s: built in %v, about %q, format %d", s.Name, s.BuiltIn, s.About, s.Format)
		}
	}
	if want := []string{"highlight", "karaoke", "boxed", "lower-third", "minimal"}; !slices.Equal(names, want) {
		t.Fatalf("built-in styles %v, want %v", names, want)
	}
	if Styles[0] != DefaultStyle {
		t.Errorf("the first style is not the default: %+v", Styles[0])
	}
}

// Each built-in style draws its own Style line and its own word tags. The
// expected lines are worked out by hand from the style's values on a
// 1080x1920 frame: the size is a share of 1080, the margins of 1080/16 and
// of 1920.
func TestBuiltInStylesDrawTheirLook(t *testing.T) {
	cases := []struct {
		name, style, first string
	}{
		{"highlight", "Style: Default,Arial,65,&H0000D4FF,&H00FFFFFF,&H00000000,&H64000000,-1,0,0,0,100,100,0,0,1,3,0,2,67,67,154,1",
			"{\\kf60}Hello {\\kf50}big {\\kf60}world."},
		// capitals, a word turns green at once (\k), two a line, in the middle
		{"karaoke", "Style: Default,Arial,81,&H006EFF3C,&H00FFFFFF,&H00000000,&H64000000,-1,0,0,0,100,100,0,0,1,8,0,5,67,67,0,1",
			"{\\k60}HELLO {\\k50}BIG"},
		// dark words on a white box (border style 3, the box in the outline and back colours)
		{"boxed", "Style: Default,Arial,59,&H005E24E0,&H00111111,&H00FFFFFF,&H00FFFFFF,-1,0,0,0,100,100,0,0,3,11,0,2,67,67,154,1",
			"{\\kf60}Hello {\\kf50}big {\\kf60}world."},
		// plain white words, no colour change, bottom left, not bold
		{"lower-third", "Style: Default,Arial,54,&H00FFFFFF,&H00FFFFFF,&H00000000,&H64000000,0,0,0,0,100,100,0,0,1,3,0,1,67,67,192,1",
			"Hello big world."},
		// small plain words with a thin outline
		{"minimal", "Style: Default,Arial,49,&H00FFFFFF,&H00FFFFFF,&H00000000,&H64000000,0,0,0,0,100,100,0,0,1,1,0,2,67,67,115,1",
			"Hello big world."},
	}
	for _, c := range cases {
		st, ok := StyleNamed(c.name)
		if !ok {
			t.Errorf("no built-in style %s", c.name)
			continue
		}
		ass := ASS(pinWords, []Span{{0.5, 4}}, 1080, 1920, st)
		lines := strings.Split(ass, "\n")
		if i := slices.IndexFunc(lines, func(l string) bool { return strings.HasPrefix(l, "Style: ") }); i < 0 || lines[i] != c.style {
			t.Errorf("%s: style line\n%q\nwant\n%q", c.name, lines[i], c.style)
		}
		i := slices.IndexFunc(lines, func(l string) bool { return strings.HasPrefix(l, "Dialogue: ") })
		if i < 0 || !strings.HasSuffix(lines[i], ",,"+c.first) {
			t.Errorf("%s: first line %q, want text %q", c.name, lines[i], c.first)
		}
	}
}

// The karaoke style shows at most two words a line; minimal five.
func TestWordsPerLineComeFromTheStyle(t *testing.T) {
	for name, want := range map[string]int{"karaoke": 2, "minimal": 5, "highlight": 4} {
		st, _ := StyleNamed(name)
		most := 0
		for _, l := range strings.Split(ASS(pinWords, []Span{{0.5, 4}}, 1080, 1920, st), "\n") {
			if strings.HasPrefix(l, "Dialogue: ") {
				_, text, _ := strings.Cut(l, ",,0,0,0,,")
				most = max(most, len(strings.Fields(text)))
			}
		}
		if most != min(want, 5) { // the longest run of words without a sentence end or pause is 5
			t.Errorf("%s: at most %d words a line, want %d", name, most, min(want, 5))
		}
	}
}

// Each built-in style's heading is drawn in its own look and fades as
// long as the style says.
func TestBuiltInHeadings(t *testing.T) {
	cases := map[string]struct{ style, fade string }{
		"highlight":   {"Style: Heading,Arial,65,&H00FFFFFF,&H00FFFFFF,&H00000000,&H00000000,-1,0,0,0,100,100,0,0,3,13,0,8,67,67,230,1", "{\\fad(200,200)}"},
		"karaoke":     {"Style: Heading,Arial,70,&H00000000,&H00000000,&H006EFF3C,&H006EFF3C,-1,0,0,0,100,100,0,0,3,14,0,8,67,67,230,1", "{\\fad(150,150)}"},
		"boxed":       {"Style: Heading,Arial,59,&H00111111,&H00111111,&H00FFFFFF,&H00FFFFFF,-1,0,0,0,100,100,0,0,3,11,0,8,67,67,230,1", "{\\fad(200,200)}"},
		"lower-third": {"Style: Heading,Arial,49,&H00FFFFFF,&H00FFFFFF,&H008C4E1F,&H008C4E1F,-1,0,0,0,100,100,0,0,3,9,0,8,67,67,230,1", "{\\fad(300,300)}"},
		"minimal":     {"Style: Heading,Arial,49,&H00FFFFFF,&H00FFFFFF,&H00000000,&H00000000,0,0,0,0,100,100,0,0,3,9,0,8,67,67,230,1", "{\\fad(400,400)}"},
	}
	for name, want := range cases {
		st, _ := StyleNamed(name)
		ass := HeadingASS("Why it failed", 0, 3, 1080, 1920, FrameCrop, st)
		if !strings.Contains(ass, want.style+"\n") || !strings.Contains(ass, want.fade+"Why it failed\n") {
			t.Errorf("%s: heading\n%s\nwant %q and %q", name, ass, want.style, want.fade)
		}
	}
}

// A style's heading stands for_sec seconds; 0 is the whole clip.
func TestHeadingForSec(t *testing.T) {
	for name, want := range map[string]string{"highlight": "3", "lower-third": "4", "minimal": "2.5"} {
		st, _ := StyleNamed(name)
		if got := st.Heading.For(); got != want {
			t.Errorf("%s: heading for %q, want %q", name, got, want)
		}
	}
	st := DefaultStyle
	st.Heading.ForSec = 0
	if got := st.Heading.For(); got != "all" {
		t.Errorf("for_sec 0: %q, want all", got)
	}
}

// A built-in written out as a file and read back is the same style, but
// no longer built in.
func TestStyleFileRoundTrip(t *testing.T) {
	for _, s := range Styles {
		b := s.JSON()
		if !strings.HasSuffix(string(b), "}\n") || strings.Contains(string(b), "built_in") {
			t.Errorf("%s: file %s", s.Name, b)
		}
		got, err := ParseStyle(b)
		want := s
		want.BuiltIn = false
		if err != nil || got != want {
			t.Errorf("%s: read back %+v, %v; want %+v", s.Name, got, err, want)
		}
	}
}

// edit is the default style's file with one change made by the caller.
func edit(t *testing.T, from, to string) []byte {
	t.Helper()
	b := string(DefaultStyle.JSON())
	if !strings.Contains(b, from) {
		t.Fatalf("the style file has no %q:\n%s", from, b)
	}
	return []byte(strings.Replace(b, from, to, 1))
}

// A style file is read strictly: every hostile or broken value is refused
// with ErrStyleInvalid and a message that names the field. No value can
// put a comma, a brace, a backslash or a line break into the ASS file, and
// no font name is a path.
func TestParseStyleRefuses(t *testing.T) {
	cases := []struct {
		name string
		file []byte
		want string
	}{
		{"not JSON", []byte("font: Arial"), "not JSON"},
		{"empty", []byte(""), "not JSON"},
		{"a list", []byte("[]"), "one JSON object"},
		{"two objects", append(DefaultStyle.JSON(), []byte("{}")...), "one JSON object"},
		{"unknown key", edit(t, `"format": 1,`, `"format": 1, "script": "rm -rf ~",`), `unknown key "script"`},
		{"unknown heading key", edit(t, `"fade_ms": 200`, `"fade_ms": 200, "x": 1`), `unknown key "heading.x"`},
		{"built_in is Trady's", edit(t, `"format": 1,`, `"format": 1, "built_in": true,`), `unknown key "built_in"`},
		{"format 2", edit(t, `"format": 1`, `"format": 2`), "format is 1"},
		{"no format", edit(t, `"format": 1,`, ``), `missing key "format"`},
		{"name with a space", edit(t, `"name": "highlight"`, `"name": "my style"`), "name"},
		{"name in capitals", edit(t, `"name": "highlight"`, `"name": "Bold"`), "name"},
		{"no name", edit(t, `"name": "highlight"`, `"name": ""`), "name"},
		{"about with a line break", edit(t, `"about": "`, `"about": "line\nbreak `), "about"},
		{"about with a direction mark", edit(t, `"about": "`, `"about": "\u202e`), "about"},
		{"about too long", edit(t, `"about": "`, `"about": "`+strings.Repeat("x", 121)), "about"},
		{"font with a comma", edit(t, `"font": "Arial"`, `"font": "Arial,99,&H00FFFFFF"`), "font"},
		{"font with only a comma", edit(t, `"font": "Arial"`, `"font": "Arial,Bold"`), "font"},
		{"font with a brace", edit(t, `"font": "Arial"`, `"font": "Arial{\\an8}"`), "font"},
		{"font as a path", edit(t, `"font": "Arial"`, `"font": "../../etc/passwd"`), "font"},
		{"font as a Windows path", edit(t, `"font": "Arial"`, `"font": "C:\\Windows\\Fonts\\x.ttf"`), "font"},
		{"font with dots", edit(t, `"font": "Arial"`, `"font": "Ari..al"`), "font"},
		{"heading font with a line break", edit(t, `"heading": {
    "font": "Arial"`, `"heading": {
    "font": "Arial\n[Events]"`), "heading.font"},
		{"size 0", edit(t, `"size_percent": 6,`, `"size_percent": 0,`), "size_percent is 2 to 15"},
		{"size 40", edit(t, `"size_percent": 6,`, `"size_percent": 40,`), "size_percent is 2 to 15"},
		{"negative margin", edit(t, `"margin_percent": 8`, `"margin_percent": -1`), "margin_percent is 0 to 45"},
		{"words 0", edit(t, `"words_per_line": 4`, `"words_per_line": 0`), "words_per_line is 1 to 8"},
		{"words 99", edit(t, `"words_per_line": 4`, `"words_per_line": 99`), "words_per_line is 1 to 8"},
		{"words as text", edit(t, `"words_per_line": 4`, `"words_per_line": "4"`), "words_per_line"},
		{"short colour", edit(t, `"text": "#FFFFFF"`, `"text": "#FFF"`), "text is a colour"},
		{"colour with ASS markup", edit(t, `"spoken": "#FFD400"`, `"spoken": "&H00FF00&"`), "spoken is a colour"},
		{"colour name", edit(t, `"outline": "#000000"`, `"outline": "black"`), "outline is a colour"},
		{"box colour", edit(t, `"box": ""`, `"box": "#12345G"`), "box is a colour"},
		{"highlight", edit(t, `"highlight": "fill"`, `"highlight": "blink"`), "highlight is fill, jump or none"},
		{"outline width", edit(t, `"outline_width": "normal"`, `"outline_width": "huge"`), "outline_width is none, thin, normal or thick"},
		{"position", edit(t, `"position": "bottom"`, `"position": "left"`), "position is bottom, bottom-left, middle or top"},
		{"heading size", edit(t, `"heading": {
    "font": "Arial",
    "size_percent": 6`, `"heading": {
    "font": "Arial",
    "size_percent": 1`), "heading.size_percent is 2 to 15"},
		{"heading text colour", edit(t, `"box": "#000000"`, `"box": ""`), "heading.box is a colour"},
		{"heading for 61", edit(t, `"for_sec": 3`, `"for_sec": 61`), "heading.for_sec is 0 (the whole clip) or 1 to 60"},
		{"heading for 0.5", edit(t, `"for_sec": 3`, `"for_sec": 0.5`), "heading.for_sec is 0 (the whole clip) or 1 to 60"},
		{"fade too long", edit(t, `"fade_ms": 200`, `"fade_ms": 5000`), "heading.fade_ms is 0 to 1000"},
		{"too large", append(DefaultStyle.JSON(), make([]byte, MaxStyleFile)...), "larger than"},
	}
	for _, c := range cases {
		_, err := ParseStyle(c.file)
		if !errors.Is(err, ErrStyleInvalid) || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want ErrStyleInvalid with %q", c.name, err, c.want)
		}
	}
}

// A colour is read in either case and kept in capitals.
func TestParseStyleColourCase(t *testing.T) {
	st, err := ParseStyle(edit(t, `"spoken": "#FFD400"`, `"spoken": "#ffd400"`))
	if err != nil || st.Spoken != "#FFD400" {
		t.Errorf("%+v, %v", st, err)
	}
}

// ReadStyleFile reads a regular file only, and tells a missing file from a
// broken one.
func TestReadStyleFile(t *testing.T) {
	dir := t.TempDir()
	good := filepath.Join(dir, "mine.json")
	if err := os.WriteFile(good, edit(t, `"name": "highlight"`, `"name": "mine"`), 0o600); err != nil {
		t.Fatal(err)
	}
	if st, err := ReadStyleFile(good); err != nil || st.Name != "mine" || st.BuiltIn {
		t.Errorf("good file: %+v, %v", st, err)
	}
	if _, err := ReadStyleFile(filepath.Join(dir, "none.json")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("missing file: %v, want os.ErrNotExist", err)
	}
	if _, err := ReadStyleFile(dir); !errors.Is(err, ErrStyleInvalid) || !strings.Contains(err.Error(), "not a regular file") {
		t.Errorf("a folder: %v", err)
	}
}

// IsStyleFile tells a file from the name of a built-in style.
func TestIsStyleFile(t *testing.T) {
	for v, want := range map[string]bool{
		"highlight": false, "lower-third": false, "mine.json": true, "./mine": true,
		"/abs/style.json": true, `C:\styles\x`: true, "STYLE.JSON": true,
	} {
		if got := IsStyleFile(v); got != want {
			t.Errorf("IsStyleFile(%q) = %v, want %v", v, got, want)
		}
	}
}

// assLineStarts are how the lines of Trady's ASS files start.
var assLineStarts = []string{"[Script Info]", "ScriptType: ", "PlayResX: ", "PlayResY: ", "WrapStyle: ", "ScaledBorderAndShadow: ",
	"[V4+ Styles]", "[Events]", "Format: ", "Style: Default,", "Style: Heading,", "Dialogue: 0,"}

// FuzzParseStyle: whatever a file holds, a style Trady accepts draws ASS
// whose Style lines have exactly the 23 fields of the Format line, and
// whose lines are the ones Trady wrote: no value adds a line or a tag.
func FuzzParseStyle(f *testing.F) {
	for _, s := range Styles {
		f.Add(s.JSON())
	}
	f.Add([]byte(`{"format":1,"name":"x","font":"A,B"}`))
	f.Fuzz(func(t *testing.T, b []byte) {
		st, err := ParseStyle(b)
		if err != nil {
			return
		}
		for _, ass := range []string{
			ASS(pinWords, []Span{{0.5, 4}}, 1080, 1920, st),
			HeadingASS("Why it failed", 0, 3, 1080, 1920, FrameCrop, st),
		} {
			for _, l := range strings.Split(ass, "\n") {
				known := l == "" || slices.ContainsFunc(assLineStarts, func(p string) bool { return strings.HasPrefix(l, p) })
				if !known {
					t.Fatalf("a line Trady did not write: %q in\n%s", l, ass)
				}
				if strings.HasPrefix(l, "Style: ") && strings.Count(l, ",") != 22 {
					t.Fatalf("style line with %d fields: %q", strings.Count(l, ",")+1, l)
				}
			}
		}
	})
}

// Every key of a style file is needed: a file without one is refused with
// the key's name, also for the keys whose zero value would look valid
// (false, "", 0).
func TestParseStyleNeedsEveryKey(t *testing.T) {
	var full map[string]any
	if err := json.Unmarshal(DefaultStyle.JSON(), &full); err != nil {
		t.Fatal(err)
	}
	heading := full["heading"].(map[string]any)
	var keys []string
	for k := range full {
		keys = append(keys, k)
	}
	for k := range heading {
		keys = append(keys, "heading."+k)
	}
	if len(keys) != 24 {
		t.Fatalf("%d keys, want 24 (17 and 7 of the heading): %v", len(keys), keys)
	}
	for _, key := range keys {
		var m map[string]any
		_ = json.Unmarshal(DefaultStyle.JSON(), &m)
		if sub, ok := strings.CutPrefix(key, "heading."); ok {
			delete(m["heading"].(map[string]any), sub)
		} else {
			delete(m, key)
		}
		b, _ := json.Marshal(m)
		_, err := ParseStyle(b)
		if !errors.Is(err, ErrStyleInvalid) || !strings.Contains(err.Error(), `missing key "`+key+`"`) {
			t.Errorf("without %s: %v", key, err)
		}
	}
}

// Keys are matched as written: a key in other capitals is unknown, a key
// given twice is refused, and the hint names `style export`.
func TestParseStyleKeysAsWritten(t *testing.T) {
	cases := []struct {
		name string
		file []byte
		want string
	}{
		{"capital key", edit(t, `"font": "Arial"`, `"Font": "Arial"`), `unknown key "Font"`},
		{"capital heading key", edit(t, `"fade_ms": 200`, `"Fade_MS": 200`), `unknown key "heading.Fade_MS"`},
		{"key twice", edit(t, `"font": "Arial"`, `"font": "Arial", "font": "Arial"`), `key "font" is there twice`},
		{"heading key twice", edit(t, `"fade_ms": 200`, `"fade_ms": 200, "fade_ms": 200`), `key "heading.fade_ms" is there twice`},
		{"heading not an object", edit(t, `"heading": {`, `"heading": [], "x": {`), "heading is an object"},
		{"negative fade", edit(t, `"fade_ms": 200`, `"fade_ms": -1`), "heading.fade_ms is 0 to 1000"},
	}
	for _, c := range cases {
		_, err := ParseStyle(c.file)
		if !errors.Is(err, ErrStyleInvalid) || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want ErrStyleInvalid with %q", c.name, err, c.want)
		}
	}
	_, err := ParseStyle(edit(t, `"format": 1,`, `"format": 1, "colour": "red",`))
	if err == nil || !strings.Contains(err.Error(), "trady style export highlight --to FILE") {
		t.Errorf("unknown key hint: %v", err)
	}
}

// lower-third stands at the bottom left: in a vertical frame it is raised
// as captions at the bottom are; in the middle nothing moves.
func TestForFrameBottomLeftAndMiddle(t *testing.T) {
	lt, _ := StyleNamed("lower-third")
	if got := lt.ForFrame(FrameCrop).MarginPercent; got != verticalMarginPercent {
		t.Errorf("lower-third in crop: margin %g, want %d", got, verticalMarginPercent)
	}
	k, _ := StyleNamed("karaoke")
	if got := k.ForFrame(FrameBlur).MarginPercent; got != k.MarginPercent {
		t.Errorf("karaoke in blur: margin %g, want %g", got, k.MarginPercent)
	}
}

// Average advances of Arial in ems, weighted by how often each letter is
// used in English: bold capitals, bold small letters, regular small
// letters, and the space. Measured from the font's advance widths
// (A .722, E .667, T .611 ...; a .556, e .556, t .333 ...).
const (
	emCapitalBold = 0.68
	emSmallBold   = 0.52
	emSmall       = 0.48
	emSpace       = 0.28
)

// lineWidth estimates the width in pixels of a caption line of the style
// st: words_per_line words of six letters (a long, common word), at the
// style's size in a frame whose shorter side is short, with its box.
func lineWidth(st Style, short int) int {
	size := float64(pixels(short, st.SizePercent))
	em := emSmall
	switch {
	case st.Capitals && st.Bold, st.Capitals:
		em = emCapitalBold
	case st.Bold:
		em = emSmallBold
	}
	n := float64(st.WordsPerLine)
	w := size * (n*6*em + (n-1)*emSpace)
	if st.Box != "" {
		w += 2 * float64(size/5)
	}
	return int(math.Ceil(w))
}

// A caption line wraps only when its words are longer than usual: the
// widest likely line of each built-in style fits between the side margins
// of a vertical and an original frame, with 5% to spare.
func TestBuiltInLinesFitTheFrame(t *testing.T) {
	for _, st := range Styles {
		for _, f := range []struct{ w, h int }{{1080, 1920}, {1920, 1080}, {1280, 720}} {
			room := float64(f.w-2*(f.w/16)) * 0.95
			if got := lineWidth(st, min(f.w, f.h)); float64(got) > room {
				t.Errorf("%s in %dx%d: a line is about %d px wide, the room %d px", st.Name, f.w, f.h, got, int(room))
			}
		}
	}
	// the estimate is not loose: the old karaoke (8%, three a line) did not fit
	old, _ := StyleNamed("karaoke")
	old.SizePercent, old.WordsPerLine = 8, 3
	if room := float64(1080-2*67) * 0.95; float64(lineWidth(old, 1080)) <= room {
		t.Error("the estimate lets the old karaoke fit")
	}
}
