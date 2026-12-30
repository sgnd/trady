package media

import (
	"strings"
	"testing"
)

// The heading of a landscape clip, written out by hand: a 1920x1080 canvas
// that wraps long lines, the caption style's font at its size (6% of 1080
// is 65 px), white bold text in a black box with 13 px of padding, at the
// top centre, 65 px (6%) below the top, 120 px from each side; shown from
// 0 to 3 s, fading in and out.
func TestHeadingASSLandscape(t *testing.T) {
	want := "[Script Info]\nScriptType: v4.00+\nPlayResX: 1920\nPlayResY: 1080\nWrapStyle: 0\nScaledBorderAndShadow: yes\n\n" +
		"[V4+ Styles]\nFormat: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, OutlineColour, BackColour, Bold, Italic, Underline, StrikeOut, ScaleX, ScaleY, Spacing, Angle, BorderStyle, Outline, Shadow, Alignment, MarginL, MarginR, MarginV, Encoding\n" +
		"Style: Heading,Arial,65,&H00FFFFFF,&H00FFFFFF,&H00000000,&H00000000,-1,0,0,0,100,100,0,0,3,13,0,8,120,120,65,1\n\n" +
		"[Events]\nFormat: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\n" +
		"Dialogue: 0,0:00:00.00,0:00:03.00,Heading,,0,0,0,,{\\fad(200,200)}The plan & why\n"
	if got := HeadingASS("The plan & why", 0, 3, 1920, 1080, FrameOriginal, DefaultStyle); got != want {
		t.Errorf("heading:\n got %q\nwant %q", got, want)
	}
}

// In a vertical frame the heading stands 12% of the height (230 px) below
// the top, clear of the bar a phone app lays over it; the text is 6% of the
// width, as the captions are.
func TestHeadingASSVertical(t *testing.T) {
	for _, f := range []Frame{FrameCrop, FrameBlur} {
		w, h := f.Size(1920, 1080)
		got := HeadingASS("Why the plan failed", 0, 37.2, w, h, f, DefaultStyle.ForFrame(f))
		for _, want := range []string{"PlayResX: 1080\nPlayResY: 1920\n", "Style: Heading,Arial,65,", ",3,13,0,8,67,67,230,1\n",
			"Dialogue: 0,0:00:00.00,0:00:37.20,Heading,,0,0,0,,{\\fad(200,200)}Why the plan failed\n"} {
			if !strings.Contains(got, want) {
				t.Errorf("%s: heading lacks %q:\n%s", f, want, got)
			}
		}
	}
}

// Words in a title cannot restyle the heading or start a new line of the
// file: style blocks and braces go, a backslash stays as a plain
// character (a word joiner after it keeps \N from breaking the line),
// < and > stay (libass does not read them), line breaks become spaces.
// A title with nothing left, or a heading that lasts no time, gives none.
func TestHeadingASSText(t *testing.T) {
	got := HeadingASS("{\\an2}Big <b>news</b>\nnow\\N, ok", 0, 3, 1920, 1080, FrameOriginal, DefaultStyle)
	if !strings.HasSuffix(got, "{\\fad(200,200)}Big <b>news</b> now\\\u2060N, ok\n") || strings.Count(got, "Dialogue:") != 1 {
		t.Errorf("heading text:\n%q", got)
	}
	if got := HeadingASS("a < b > c \\ d", 0, 3, 1920, 1080, FrameOriginal, DefaultStyle); !strings.HasSuffix(got, "}a < b > c \\\u2060 d\n") {
		t.Errorf("plain characters: %q", got)
	}
	if got := HeadingASS("Q&A } live {", 0, 3, 1920, 1080, FrameOriginal, DefaultStyle); !strings.HasSuffix(got, "}Q&A live\n") {
		t.Errorf("lone braces: %q, want them gone", got)
	}
	for _, text := range []string{"", "  ", "{\\b1}", "{}", "{", "}"} {
		if got := HeadingASS(text, 0, 3, 1920, 1080, FrameOriginal, DefaultStyle); got != "" {
			t.Errorf("%q: heading %q, want none", text, got)
		}
	}
	if got := HeadingASS("Title", 2, 2, 1920, 1080, FrameOriginal, DefaultStyle); got != "" {
		t.Errorf("a heading of 0 s: %q, want none", got)
	}
	if got := HeadingASS("Title", 0, 3, 0, 0, FrameOriginal, DefaultStyle); !strings.Contains(got, "PlayResX: 1920\nPlayResY: 1080\n") {
		t.Errorf("unknown size: %q, want the 1920x1080 canvas captions use", got)
	}
}

// After a teaser the heading starts when the moment does: from 2.2 s to
// 3 s later.
func TestHeadingASSAfterATeaser(t *testing.T) {
	got := HeadingASS("Watch", 2.2, 5.2, 1920, 1080, FrameOriginal, DefaultStyle)
	if !strings.HasSuffix(got, "Dialogue: 0,0:00:02.20,0:00:05.20,Heading,,0,0,0,,{\\fad(200,200)}Watch\n") {
		t.Errorf("heading after a teaser:\n%s", got)
	}
}

// A moment has a title of its own unless it is empty or one Trady gave in
// its place: a pick without --title, or an even window.
func TestHasOwnTitle(t *testing.T) {
	cases := map[string]bool{
		"Why the plan failed": true, "Moment of truth": true, "Moment 1a": true, "Picked moments": true,
		"": false, "  ": false, PickTitle: false, "Moment 1": false, "Moment 8": false, "Moment 12": false,
	}
	for title, want := range cases {
		if got := HasOwnTitle(title); got != want {
			t.Errorf("HasOwnTitle(%q) = %v, want %v", title, got, want)
		}
	}
	for _, m := range SuggestMoments("s", 1200) {
		if HasOwnTitle(m.Title) {
			t.Errorf("even window titled %q counts as a title of its own", m.Title)
		}
	}
}

// HeadingUntil is how long the heading stands: the seconds asked, or the
// whole clip (0 asks for it), never past the clip's end.
func TestHeadingUntil(t *testing.T) {
	cases := []struct{ forSec, clip, want float64 }{
		{3, 35, 3},
		{3, 2.5, 2.5},
		{0, 37.2, 37.2},
		{60, 59.9, 59.9},
		{1.5, 10, 1.5},
	}
	for _, c := range cases {
		if got := HeadingUntil(c.forSec, c.clip); got != c.want {
			t.Errorf("HeadingUntil(%v, %v) = %v, want %v", c.forSec, c.clip, got, c.want)
		}
	}
}
