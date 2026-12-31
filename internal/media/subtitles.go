package media

import (
	"encoding/binary"
	"errors"
	"fmt"
	"html"
	"io"
	"math"
	"os"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/sgnd/trady/internal/inventory"
)

// The subtitle file formats Trady reads.
const (
	SubtitlesSRT = "srt" // SubRip
	SubtitlesVTT = "vtt" // WebVTT
)

// Limits of a subtitle file. Speech stays far below each: two days of it
// are about 80,000 cues, and a cue is a line or two; a file with one word
// a cue has about 200 a minute.
const (
	MaxSubtitleBytes = 16 << 20
	maxCues          = 100_000
	maxCueText       = 1000 // characters
	maxCuesPerMinute = 400
	maxTextPerMinute = 6000 // characters; fast speech has about 1,500, and a file can hold two languages
)

// minCue is the shortest cue Trady keeps, in seconds: SRT leaves out a
// shorter one.
const minCue = 0.05

// What is wrong with a subtitle file.
var (
	ErrNotRegular        = errors.New("it is not a regular file")
	ErrSubtitleTooLarge  = fmt.Errorf("it is larger than %d MiB", MaxSubtitleBytes>>20)
	ErrSubtitleEncoding  = errors.New("its text is not UTF-8, or UTF-16 with a byte order mark")
	ErrSubtitleUnknown   = errors.New("it has no cue with times in the form of an .srt or .vtt file")
	ErrSubtitleTooMany   = fmt.Errorf("it has more than %d cues, or more than %d cues or %d characters in one minute", maxCues, maxCuesPerMinute, maxTextPerMinute)
	ErrSubtitleNoneInUse = errors.New("none of its cues has spoken text within the recording")
)

// Subtitles are the cues of a subtitle file as transcript segments, in
// order and without overlap. The file has no word times that Trady reads,
// so no segment has Words.
type Subtitles struct {
	Segments []inventory.Segment
	Format   string // SubtitlesSRT or SubtitlesVTT
	Skipped  int    // cues without spoken text, with broken times, too short or too long
	Outside  int    // cues that start after the end of the recording
	Moved    int    // cues that came out of order
	Overlaps int    // cues cut short or joined because the next one starts before they end
}

// SubtitleError says whether err is about what a subtitle file holds,
// not about opening it.
func SubtitleError(err error) bool {
	for _, e := range []error{ErrSubtitleTooLarge, ErrSubtitleEncoding, ErrSubtitleUnknown, ErrSubtitleTooMany, ErrSubtitleNoneInUse} {
		if errors.Is(err, e) {
			return true
		}
	}
	return false
}

// OpenRegular opens path for reading without waiting for a writer (a pipe
// would make a plain open wait), then checks on the open file that it is a
// regular one; anything else gives ErrNotRegular.
func OpenRegular(path string) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|openNoWait, 0) // #nosec G304 -- the person names their own file
	if err != nil {
		return nil, err
	}
	fi, err := f.Stat()
	if err == nil && !fi.Mode().IsRegular() {
		err = ErrNotRegular
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

// ReadSubtitles reads the .srt or .vtt file at path for a recording of
// durationSec seconds (0 when not known). What the file holds decides its
// form, not its name.
func ReadSubtitles(path string, durationSec float64) (Subtitles, error) {
	f, err := OpenRegular(path)
	if err != nil {
		return Subtitles{}, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, MaxSubtitleBytes+1))
	if err != nil {
		return Subtitles{}, err
	}
	return parseSubtitles(b, durationSec)
}

// cue is one cue of a file: its times and its lines of plain text.
type cue struct {
	start, end float64
	lines      []string
}

// parseSubtitles reads the bytes of a subtitle file. The cues come out
// sorted by start and cut so that none overlaps the next; text that a
// rolling caption repeats from the cue before it is kept once.
func parseSubtitles(b []byte, durationSec float64) (Subtitles, error) {
	if len(b) > MaxSubtitleBytes {
		return Subtitles{}, ErrSubtitleTooLarge
	}
	text, err := decodeText(b)
	if err != nil {
		return Subtitles{}, err
	}
	s := Subtitles{Format: SubtitlesSRT}
	if strings.HasPrefix(text, "WEBVTT") {
		s.Format = SubtitlesVTT
	}
	cues, err := s.readCues(text)
	if err != nil {
		return Subtitles{}, err
	}
	for i := 1; i < len(cues); i++ {
		if cues[i].start < cues[i-1].start {
			s.Moved++
		}
	}
	slices.SortStableFunc(cues, func(a, b cue) int {
		switch {
		case a.start < b.start:
			return -1
		case a.start > b.start:
			return 1
		}
		return 0
	})
	s.addSegments(cues, durationSec)
	if len(s.Segments) == 0 {
		return Subtitles{}, ErrSubtitleNoneInUse
	}
	if tooDense(s.Segments) {
		return Subtitles{}, ErrSubtitleTooMany
	}
	return s, nil
}

// tooDense says whether more cues or characters than speech has start
// within one minute.
func tooDense(segs []inventory.Segment) bool {
	first, chars := 0, 0
	for i, seg := range segs {
		chars += utf8.RuneCountInString(seg.Text)
		for seg.StartSec-segs[first].StartSec >= 60 {
			chars -= utf8.RuneCountInString(segs[first].Text)
			first++
		}
		if i-first+1 > maxCuesPerMinute || chars > maxTextPerMinute {
			return true
		}
	}
	return false
}

// decodeText is the text of b, UTF-8 or UTF-16 with a byte order mark,
// with every line end as \n.
func decodeText(b []byte) (string, error) {
	var order binary.ByteOrder
	switch {
	case len(b) >= 2 && b[0] == 0xff && b[1] == 0xfe:
		order = binary.LittleEndian
	case len(b) >= 2 && b[0] == 0xfe && b[1] == 0xff:
		order = binary.BigEndian
	}
	text := ""
	if order != nil {
		if len(b)%2 != 0 {
			return "", ErrSubtitleEncoding
		}
		units := make([]uint16, 0, len(b)/2-1)
		for i := 2; i < len(b); i += 2 {
			units = append(units, order.Uint16(b[i:]))
		}
		text = string(utf16.Decode(units))
	} else {
		if !utf8.Valid(b) {
			return "", ErrSubtitleEncoding
		}
		text = strings.TrimPrefix(string(b), "\ufeff")
	}
	return strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n"), nil
}

// readCues reads the cues of text in the order of the file. A line with
// --> starts a cue; other lines outside a cue (numbers, the WEBVTT header,
// NOTE and STYLE blocks) are left out. An empty line ends a cue of a .vtt;
// in an .srt the text goes on to the next cue's number.
func (s *Subtitles) readCues(text string) ([]cue, error) {
	var cues []cue
	var cur cue
	in, seen, number := false, 0, false // number: the last line is a cue number, right before this one
	flush := func() {
		if !in {
			return
		}
		in = false
		n := 0
		for _, l := range cur.lines {
			n += utf8.RuneCountInString(l)
		}
		if len(cur.lines) == 0 || n > maxCueText || notSpoken(strings.Join(cur.lines, " ")) {
			s.Skipped++
			return
		}
		cues = append(cues, cur)
	}
	for rest := text; rest != ""; {
		var line string
		line, rest, _ = strings.Cut(rest, "\n")
		start, end, isTiming, ok := cueTimes(line)
		switch {
		case isTiming:
			if in && number && len(cur.lines) > 0 {
				cur.lines = cur.lines[:len(cur.lines)-1]
			}
			flush()
			number = false
			if seen++; seen > maxCues {
				return nil, ErrSubtitleTooMany
			}
			if !ok {
				s.Skipped++
				continue
			}
			cur, in = cue{start: start, end: end}, true
		case line == "":
			if s.Format == SubtitlesVTT {
				flush()
			}
			number = false
		case in:
			if l := cueLine(line, s.Format == SubtitlesVTT); l != "" {
				cur.lines = append(cur.lines, l)
				number = s.Format == SubtitlesSRT && strings.Trim(l, "0123456789") == ""
			}
		}
	}
	flush()
	if seen == 0 {
		return nil, ErrSubtitleUnknown
	}
	return cues, nil
}

// cueTimes reads a line that gives a cue's times, START --> END, with
// what a .vtt or .srt may put after them (settings, a place). isTiming
// says the line is meant as one; ok that its times are in order and
// within 48 hours.
func cueTimes(line string) (start, end float64, isTiming, ok bool) {
	from, to, found := strings.Cut(line, "-->")
	from = strings.TrimSpace(from)
	digits := strings.TrimPrefix(from, "-") // a time before the start is a broken one
	if !found || digits == "" || digits[0] < '0' || digits[0] > '9' {
		return 0, 0, false, false
	}
	after := strings.Fields(to)
	if len(after) == 0 {
		return 0, 0, true, false
	}
	start, ok1 := cueTime(from)
	end, ok2 := cueTime(after[0])
	return start, end, true, ok1 && ok2 && end > start && end <= maxSignalSeconds
}

// cueTime reads [H:]MM:SS.mmm, with a comma or a point, in seconds.
func cueTime(s string) (float64, bool) {
	if !strings.Contains(s, ":") || strings.ContainsAny(s, " \t") {
		return 0, false
	}
	t, ok := textChatTime(strings.Replace(s, ",", ".", 1))
	return ms(t), ok
}

// cueTags are the tags of a cue: <i>, </font>, <v Name>, the word times
// <00:00:01.000> of a .vtt, and style blocks such as {\an8}.
var cueTags = regexp.MustCompile(`</?[A-Za-z][^<>]*>|<[0-9][0-9:.]*>|\{\\[^{}]*\}`)

// cueLine is a line of a cue as plain text: without tags, and in a .vtt
// with its character references (&amp;) read.
func cueLine(s string, vtt bool) string {
	s = cueTags.ReplaceAllString(plainRunes(s), "")
	if vtt {
		s = plainRunes(html.UnescapeString(s))
	}
	return strings.Join(strings.Fields(s), " ")
}

// plainRunes makes control characters spaces, and drops characters that
// show nothing or turn the direction of the text, but the two joiners that
// some scripts are spelled with.
func plainRunes(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case unicode.IsControl(r) || r == '\u2028' || r == '\u2029':
			return ' '
		case r == '\u200c' || r == '\u200d':
			return r
		case unicode.Is(unicode.Cf, r):
			return -1
		}
		return r
	}, s)
}

var soundTag = regexp.MustCompile(`^(\[[^\[\]]*\]|\([^()]*\))$`)

// notSpoken says whether a cue's text is no speech: a sound such as
// [Music] or (laughs), or no letter and no digit.
func notSpoken(text string) bool {
	return soundTag.MatchString(text) || isPunctuation(text) || text == ""
}

// maxRoll is how many lines a rolling caption repeats at most.
const maxRoll = 4

// rolled is how many of the first lines of next are the last lines of prev.
func rolled(prev, next []string) int {
	for n := min(len(prev), len(next), maxRoll); n > 0; n-- {
		if slices.Equal(prev[len(prev)-n:], next[:n]) {
			return n
		}
	}
	return 0
}

// addSegments makes the sorted cues into segments within the recording.
func (s *Subtitles) addSegments(cues []cue, durationSec float64) {
	var prev cue
	for _, c := range cues {
		if durationSec > 0 {
			if c.start >= durationSec {
				s.Outside++
				continue
			}
			c.end = math.Min(c.end, durationSec)
		}
		lines := c.lines
		var last *inventory.Segment
		if n := len(s.Segments); n > 0 {
			last = &s.Segments[n-1]
			if c.start <= prev.end+minCue {
				lines = lines[rolled(prev.lines, lines):]
			}
		}
		prev = c
		text := strings.Join(lines, " ")
		switch {
		case text == "": // it only repeats the cue before it, which stands on
			last.EndSec = math.Max(last.EndSec, c.end)
			continue
		case last != nil && c.start-last.StartSec < minCue:
			s.Overlaps++
			if utf8.RuneCountInString(last.Text)+utf8.RuneCountInString(text) >= maxCueText {
				s.Skipped++
				continue
			}
			last.Text += " " + text
			last.EndSec = math.Max(last.EndSec, c.end)
			continue
		case c.end-c.start < minCue:
			s.Skipped++
			continue
		case last != nil && c.start < last.EndSec:
			s.Overlaps++
			last.EndSec = c.start
		}
		s.Segments = append(s.Segments, inventory.Segment{StartSec: c.start, EndSec: c.end, Text: text})
	}
}
