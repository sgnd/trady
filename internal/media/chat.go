package media

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"strconv"
	"strings"
)

// The chat file formats Trady reads.
const (
	ChatYtDlp = "yt-dlp live_chat.json" // JSON Lines, as yt-dlp writes a stream's chat replay
	ChatText  = "text"                  // one message a line, its time first
)

// MaxChatBytes is the largest chat file Trady reads: 1 GiB.
const MaxChatBytes = 1 << 30

// What is wrong with a chat file.
var (
	ErrChatTooLarge = fmt.Errorf("the chat file is larger than %d MiB", MaxChatBytes>>20)
	ErrChatUnknown  = errors.New("no line of the chat file is a chat message in a form Trady reads")
	ErrChatNotFile  = errors.New("the chat path is not a file")
)

// ChatCounts are the messages of a chat file, counted per second of the
// recording. Only the times are read: no name and no text is kept.
type ChatCounts struct {
	PerSecond []float64 // the messages of each second
	Messages  int       // the messages counted
	Skipped   int       // the lines in the file's form that Trady could not count
	Format    string    // ChatYtDlp or ChatText
}

// ReadChat counts the messages of the chat file at path: yt-dlp's
// live_chat.json, or a text file with one message a line that starts with
// its time (parseChat). The file is at most MaxChatBytes.
func ReadChat(path string) (ChatCounts, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return ChatCounts{}, err
	}
	if !fi.Mode().IsRegular() {
		return ChatCounts{}, ErrChatNotFile // a pipe or a device could block or never end
	}
	if fi.Size() > MaxChatBytes {
		return ChatCounts{}, ErrChatTooLarge
	}
	f, err := os.Open(path) // #nosec G304 -- the user names their own chat file; it is only counted
	if err != nil {
		return ChatCounts{}, err
	}
	defer f.Close()
	return parseChat(f, MaxChatBytes)
}

// parseChat counts the messages in r, which holds at most limit bytes. The
// first line that is not blank decides the form: a line that starts with
// { is yt-dlp's live_chat.json, else text.
//
// In live_chat.json each line is one replay action; each chat item it adds
// (addChatItemAction) is one message, at videoOffsetTimeMsec: inside the
// action in a chat replay, or beside it on the line when yt-dlp saved the
// chat while the stream was live.
//
// In text, each line is one message: its time in seconds (12.5) or as
// [H:]MM:SS (1:02:03), maybe in brackets ([0:01:23]), then a tab or a space
// and the message. Blank lines and lines that start with # are skipped.
//
// A line Trady cannot count (broken, a time before the recording or past 48
// hours, longer than 1 MiB) is skipped and counted in Skipped. A file in
// which no line is in either form gives ErrChatUnknown; a file with no
// message line gives no messages.
func parseChat(r io.Reader, limit int64) (ChatCounts, error) {
	var c ChatCounts
	lr := &io.LimitedReader{R: r, N: limit + 1}
	recognised, lines := 0, 0
	err := eachLine(lr, func(line []byte, err error) error {
		if lr.N <= 0 {
			return ErrChatTooLarge
		}
		if err != nil {
			c.Skipped++
			lines++
			return nil
		}
		if c.Format == "" {
			line = bytes.TrimPrefix(line, []byte("\ufeff"))
		}
		text := strings.TrimSpace(string(line))
		if text == "" {
			return nil
		}
		if c.Format == "" {
			c.Format = ChatText
			if strings.HasPrefix(text, "{") {
				c.Format = ChatYtDlp
			}
		}
		var times []float64
		var known bool
		switch {
		case c.Format == ChatYtDlp:
			times, known = ytDlpChatLine(text)
		case strings.HasPrefix(text, "#"):
			return nil
		default:
			var t float64
			t, known = textChatTime(text)
			times = []float64{t}
		}
		lines++
		if !known {
			c.Skipped++
			return nil
		}
		recognised++
		for _, t := range times {
			if t < 0 || t >= maxSignalSeconds {
				c.Skipped++
				continue
			}
			sec := int(t)
			for len(c.PerSecond) <= sec {
				c.PerSecond = append(c.PerSecond, 0)
			}
			c.PerSecond[sec]++
			c.Messages++
		}
		return nil
	})
	if err == nil && lr.N <= 0 {
		err = ErrChatTooLarge
	}
	if err != nil {
		return ChatCounts{}, err
	}
	if recognised == 0 && lines > 0 {
		return ChatCounts{}, ErrChatUnknown
	}
	return c, nil
}

// ytDlpLine is the part of a live_chat.json line Trady reads: the time and
// how many chat items it adds. Every other field, the names and the text
// among them, is skipped as it is decoded. A chat replay has the time in
// the action; a chat saved live has it on the line.
type ytDlpLine struct {
	Replay *struct {
		Actions []struct {
			Add *struct{} `json:"addChatItemAction"`
		} `json:"actions"`
		Offset json.RawMessage `json:"videoOffsetTimeMsec"`
	} `json:"replayChatItemAction"`
	Offset json.RawMessage `json:"videoOffsetTimeMsec"`
}

// ytDlpChatLine gives the time, in seconds, of each message a line of
// live_chat.json adds, and whether the line is a replay action with a time.
// A line that adds no chat item (a ticker, a banner) gives no time.
func ytDlpChatLine(line string) ([]float64, bool) {
	var l ytDlpLine
	if json.Unmarshal([]byte(line), &l) != nil || l.Replay == nil {
		return nil, false
	}
	offset := l.Replay.Offset
	if len(offset) == 0 {
		offset = l.Offset
	}
	ms, err := strconv.ParseFloat(strings.Trim(string(offset), `"`), 64)
	if err != nil || math.IsNaN(ms) || math.IsInf(ms, 0) {
		return nil, false
	}
	var times []float64
	for _, a := range l.Replay.Actions {
		if a.Add != nil {
			times = append(times, ms/1000)
		}
	}
	return times, true
}

// textChatTime is the time, in seconds, at the start of a text chat line,
// and whether it has one: seconds, or [H:]MM:SS, maybe in brackets, then
// the end of the line, a tab or a space.
func textChatTime(line string) (float64, bool) {
	word := line
	if i := strings.IndexAny(line, "\t "); i >= 0 {
		word = line[:i]
	}
	if strings.HasPrefix(word, "[") {
		end := strings.IndexByte(line, ']')
		if end < 0 {
			return 0, false
		}
		word = line[1:end]
	}
	parts := strings.Split(word, ":")
	if len(parts) > 3 {
		return 0, false
	}
	t := 0.0
	for i, p := range parts {
		last := i == len(parts)-1
		v, ok := plainNumber(p, last)
		if !ok || i > 0 && v >= 60 {
			return 0, false
		}
		t = t*60 + v
	}
	return t, true
}

// plainNumber reads s as digits, with one decimal point when frac: no sign,
// no exponent, no NaN.
func plainNumber(s string, frac bool) (float64, bool) {
	if s == "" || len(s) > 20 {
		return 0, false
	}
	dots := 0
	for _, r := range s {
		switch {
		case r == '.' && frac:
			dots++
		case r < '0' || r > '9':
			return 0, false
		}
	}
	if dots > 1 || s == "." {
		return 0, false
	}
	v, err := strconv.ParseFloat(s, 64)
	return v, err == nil
}
