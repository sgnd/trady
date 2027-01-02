package media

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os/exec"
	"regexp"
	"strconv"
	"strings"

	"github.com/sgnd/trady/internal/inventory"
	"github.com/sgnd/trady/internal/store"
)

// The forms of an edit list.
const (
	EditListEDL = "edl" // CMX 3600, which video editors import
	EditListCSV = "csv" // a table, one moment a line
)

// What keeps moments out of an .edl.
var (
	ErrNoFFprobe   = errors.New("ffprobe is not installed")
	ErrNoFrameRate = errors.New("the recording has no picture with a frame rate an .edl can count, 1 to 99 frames a second")
	ErrPastOneDay  = errors.New("a moment ends after 24 hours, where the clock of an .edl starts again")
)

// commonRates are the frame rates cameras and editors use. The average
// ffprobe gives can be a little off one of them.
var commonRates = []float64{24000.0 / 1001, 24, 25, 30000.0 / 1001, 30, 48, 50, 60000.0 / 1001, 60}

// FrameRate reads the frames a second of the picture of src with ffprobe.
func FrameRate(ctx context.Context, src string) (float64, error) {
	rate, err := averageRate(ctx, src)
	if err != nil {
		return 0, err
	}
	return editRate(rate)
}

// averageRate is the frames a second ffprobe counts over the picture of src.
func averageRate(ctx context.Context, src string) (float64, error) {
	_, ffprobe := LookPath()
	if ffprobe == "" {
		return 0, ErrNoFFprobe
	}
	args := append([]string{"-v", "quiet", "-print_format", "json", "-select_streams", "v:0", "-show_entries", "stream=avg_frame_rate"}, input(src)...)
	cmd := exec.CommandContext(ctx, ffprobe, args...) // #nosec G204 -- ffprobe from PATH, an argument list
	cmd.Env = store.ChildEnv()
	b, err := cmd.Output()
	if err != nil {
		return 0, fmt.Errorf("ffprobe: %w", err)
	}
	return parseAverageRate(b)
}

func parseAverageRate(b []byte) (float64, error) {
	var raw struct {
		Streams []struct {
			Rate string `json:"avg_frame_rate"`
		} `json:"streams"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return 0, fmt.Errorf("ffprobe: %w", err)
	}
	if len(raw.Streams) == 0 {
		return 0, ErrNoFrameRate
	}
	num, den, _ := strings.Cut(raw.Streams[0].Rate, "/")
	n, err1 := strconv.ParseFloat(num, 64)
	d, err2 := strconv.ParseFloat(den, 64)
	if err1 != nil || err2 != nil || !(n > 0) || !(d > 0) {
		return 0, ErrNoFrameRate
	}
	return n / d, nil
}

// commonRate is the one of commonRates that rate is within 1% of, else rate.
func commonRate(rate float64) float64 {
	near, off := rate, rate/100
	for _, c := range commonRates {
		if d := math.Abs(c - rate); d < off {
			near, off = c, d
		}
	}
	return near
}

// editRate is rate as an edit list counts in it: 1 to 99 frames a second.
func editRate(rate float64) (float64, error) {
	near := commonRate(rate)
	if near < 1 || near > 99 {
		return 0, ErrNoFrameRate
	}
	return near, nil
}

// EDL is moments as a CMX 3600 edit list of the recording in the file
// clip: one cut each of picture and sound, one after the other on the
// timeline. Times are counted in frames at rate frames a second, as
// non-drop timecode, and the recording's own clock starts at 00:00:00:00.
func EDL(title, clip string, rate float64, moments []inventory.Moment) (string, error) {
	base := int64(math.Round(rate))
	frames := func(sec float64) int64 { return int64(math.Round(sec * rate)) }
	code := func(n int64) string {
		s := n / base
		return fmt.Sprintf("%02d:%02d:%02d:%02d", s/3600, s/60%60, s%60, n%base)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "TITLE: %s\r\nFCM: NON-DROP FRAME\r\n", OneLine(title))
	at := int64(0)
	for i, m := range moments {
		in, out := frames(m.StartSec), frames(m.EndSec)
		if out > 24*3600*base {
			return "", ErrPastOneDay
		}
		fmt.Fprintf(&b, "\r\n%03d  AX       B     C        %s %s %s %s\r\n", i+1, code(in), code(out), code(at), code(at+out-in))
		fmt.Fprintf(&b, "* FROM CLIP NAME: %s\r\n* COMMENT: %s\r\n", OneLine(clip), OneLine(m.Title))
		at += out - in
	}
	return b.String(), nil
}

// OneLine is s on one line, without control or hidden characters.
func OneLine(s string) string { return strings.Join(strings.Fields(plainRunes(s)), " ") }

// MomentsCSV is moments as a table with a header line: times in seconds
// and as H:MM:SS.mmm.
func MomentsCSV(clip string, moments []inventory.Moment) (string, error) {
	var b bytes.Buffer
	w := csv.NewWriter(&b)
	rows := [][]string{{"moment", "title", "category", "score", "picked", "start_sec", "end_sec", "duration_sec", "start", "end", "file"}}
	sec := func(v float64) string { return strconv.FormatFloat(v, 'f', 3, 64) }
	for _, m := range moments {
		rows = append(rows, []string{m.ID, cell(m.Title), cell(m.Category), strconv.Itoa(m.Score), strconv.FormatBool(m.Picked),
			sec(m.StartSec), sec(m.EndSec), sec(m.EndSec - m.StartSec), clockMS(m.StartSec), clockMS(m.EndSec), cell(clip)})
	}
	if err := w.WriteAll(rows); err != nil {
		return "", err
	}
	return b.String(), nil
}

// formulaStart is where a text, or its part after a semicolon, starts with
// = + - or @, spaces and double quotes aside.
var formulaStart = regexp.MustCompile(`(^|;)([ "]*[=+@-])`)

// cell is s as the text of a table cell. A spreadsheet runs a cell that
// starts with = + - or @ as a formula, and in many countries it takes a
// semicolon for the end of a cell, so such a start gets a ' in front.
func cell(s string) string { return formulaStart.ReplaceAllString(OneLine(s), "${1}'${2}") }

func clockMS(sec float64) string {
	n := int64(math.Round(sec * 1000))
	return fmt.Sprintf("%d:%02d:%02d.%03d", n/3600000, n/60000%60, n/1000%60, n%1000)
}
