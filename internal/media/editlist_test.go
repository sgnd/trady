package media

import (
	"encoding/csv"
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/sgnd/trady/internal/inventory"
)

func TestEDL(t *testing.T) {
	ms := []inventory.Moment{
		{Title: "Why\r\n* the\x1b plan", StartSec: 30, EndSec: 62.5},
		{Title: "Café", StartSec: 3600, EndSec: 3610.04},
	}
	got, err := EDL("ep1", "talk.mp4", 25, ms)
	want := "TITLE: ep1\r\nFCM: NON-DROP FRAME\r\n" +
		"\r\n001  AX       B     C        00:00:30:00 00:01:02:13 00:00:00:00 00:00:32:13\r\n* FROM CLIP NAME: talk.mp4\r\n* COMMENT: Why * the plan\r\n" +
		"\r\n002  AX       B     C        01:00:00:00 01:00:10:01 00:00:32:13 00:00:42:14\r\n* FROM CLIP NAME: talk.mp4\r\n* COMMENT: Café\r\n"
	if err != nil || got != want {
		t.Errorf("%v\n got %q\nwant %q", err, got, want)
	}
	// 29.97: an hour of real time is 107892 frames, 59:56:12 on a clock of 30
	got, err = EDL("ep1", "talk.mp4", 30000.0/1001, []inventory.Moment{{StartSec: 3600, EndSec: 3601.001}})
	if err != nil || !strings.Contains(got, "00:59:56:12 00:59:57:12 00:00:00:00 00:00:01:00") {
		t.Errorf("29.97: %v\n%s", err, got)
	}
	if _, err := EDL("ep1", "talk.mp4", 25, []inventory.Moment{{StartSec: 86390, EndSec: 86401}}); !errors.Is(err, ErrPastOneDay) {
		t.Errorf("past 24 hours: %v", err)
	}
	if _, err := EDL("ep1", "talk.mp4", 25, []inventory.Moment{{StartSec: 86390, EndSec: 86400}}); err != nil {
		t.Errorf("to 24 hours: %v", err)
	}
}

func TestEditRate(t *testing.T) {
	for rate, want := range map[string]float64{
		"25/1": 25, "30000/1001": 30000.0 / 1001, "30/1": 30, "24000/1001": 24000.0 / 1001, "2997/100": 30000.0 / 1001,
		"2982/100": 30000.0 / 1001, "15/1": 15, "99/1": 99, "100/1": 0, "1/2": 0, "0/0": 0, "25": 0, "NaN/1": 0, "x/y": 0, "": 0,
	} {
		got, err := parseAverageRate([]byte(`{"streams":[{"avg_frame_rate":"` + rate + `"}]}`))
		if err == nil {
			got, err = editRate(got)
		}
		if math.Abs(got-want) > 1e-9 || (want == 0) != errors.Is(err, ErrNoFrameRate) {
			t.Errorf("%q: %v, %v; want %v", rate, got, err, want)
		}
	}
	if _, err := parseAverageRate([]byte(`{"streams":[]}`)); !errors.Is(err, ErrNoFrameRate) {
		t.Errorf("no picture: %v", err)
	}
}

func TestMomentsCSV(t *testing.T) {
	got, err := MomentsCSV("talk.mp4", []inventory.Moment{
		{ID: "a1", Title: "One, \"two\"\nthree", Category: "picked", Score: 100, Picked: true, StartSec: 30, EndSec: 3662.5},
		{ID: "b2", Title: "=HYPERLINK(\"x\")", Category: "story", Score: 40, StartSec: 0, EndSec: 15},
	})
	if err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(strings.NewReader(got)).ReadAll()
	if err != nil || len(rows) != 3 {
		t.Fatalf("%v: %q", err, got)
	}
	for i, want := range []string{
		"moment|title|category|score|picked|start_sec|end_sec|duration_sec|start|end|file",
		"a1|One, \"two\" three|picked|100|true|30.000|3662.500|3632.500|0:00:30.000|1:01:02.500|talk.mp4",
		"b2|'=HYPERLINK(\"x\")|story|40|false|0.000|15.000|15.000|0:00:00.000|0:00:15.000|talk.mp4",
	} {
		if g := strings.Join(rows[i], "|"); g != want {
			t.Errorf("row %d: %q, want %q", i, g, want)
		}
	}
	for in, want := range map[string]string{
		"x;=1+1": "x;'=1+1", `x; "=1+1"`: `x;' "=1+1"`, "a;b;@c": "a;b;'@c", "=a;=b": "'=a;'=b",
		"": "", "one; two = 2": "one; two = 2", "C++ - a talk; part 2": "C++ - a talk; part 2",
	} {
		if got := cell(in); got != want {
			t.Errorf("cell(%q) = %q, want %q", in, got, want)
		}
	}
	for _, s := range []string{"+1", "-1", "@x", "\t=1", "\u202e=1"} {
		if c := cell(s); !strings.HasPrefix(c, "'") {
			t.Errorf("cell(%q) = %q", s, c)
		}
	}
}
