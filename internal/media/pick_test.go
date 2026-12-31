package media

import (
	"math"
	"strings"
	"testing"

	"github.com/sgnd/trady/internal/inventory"
)

func TestValidatePick(t *testing.T) {
	cases := []struct {
		name               string
		start, end, source float64
		ok                 bool
	}{
		{"normal", 10, 40, 600, true},
		{"from the start", 0, 30, 600, true},
		{"unknown source length", 10, 40, 0, true},
		{"until the very end", 570, 600, 600, true},
		{"too short", 10, 12, 600, false},
		{"too long", 0, 200, 600, false},
		{"backwards", 40, 10, 600, false},
		{"negative start", -5, 20, 600, false},
		{"past the end", 590, 620, 600, false},
		{"not a number", 0, nan(), 600, false},
	}
	for _, c := range cases {
		err := ValidatePick(c.start, c.end, c.source)
		if (err == nil) != c.ok {
			t.Errorf("%s: ValidatePick(%v, %v, %v) = %v, want ok=%v", c.name, c.start, c.end, c.source, err, c.ok)
		}
	}
}

func TestValidatePickAmong(t *testing.T) {
	picked := []inventory.Moment{{StartSec: 100, EndSec: 130}}
	cases := []struct {
		name       string
		start, end float64
		ok         bool
	}{
		{"apart", 10, 40, true},
		{"touches the end of a pick", 70, 100, true},
		{"touches the start of a pick", 130, 160, true},
		{"same window", 100, 130, false},
		{"inside a pick", 105, 120, false},
		{"around a pick", 90, 140, false},
		{"overlaps the start", 80, 110, false},
		{"overlaps the end", 120, 150, false},
	}
	for _, c := range cases {
		if err := ValidatePickAmong(c.start, c.end, picked); (err == nil) != c.ok {
			t.Errorf("%s: ValidatePickAmong(%v, %v) = %v, want ok=%v", c.name, c.start, c.end, err, c.ok)
		}
	}

	var full []inventory.Moment
	for i := range MaxMoments {
		full = append(full, inventory.Moment{StartSec: float64(i * 100), EndSec: float64(i*100 + 30)})
	}
	if err := ValidatePickAmong(5000, 5030, full[:MaxMoments-1]); err != nil {
		t.Errorf("pick number %d: %v", MaxMoments, err)
	}
	if err := ValidatePickAmong(5000, 5030, full); err == nil {
		t.Errorf("pick number %d was accepted", MaxMoments+1)
	} else if !strings.Contains(err.Error(), "trady moment remove NAME --picked") || strings.Contains(err.Error(), "--clear") {
		// the way out names the command that removes the picks, not a removed flag
		t.Errorf("pick number %d: %q does not name `trady moment remove NAME --picked`", MaxMoments+1, err)
	}
}

func nan() float64 { var z float64; return z / z }

// The refusals say what a pick is, without blame.
func TestPickMessagesSayTheRule(t *testing.T) {
	for _, c := range []struct {
		start, end, length float64
		want               string
	}{
		{math.NaN(), 10, 0, "start and end are numbers of seconds"},
		{-1, 10, 0, "start is 0 or later, not -1.0"},
		{10, 10, 0, "end is after start, and 10.0 is not after 10.0"},
		{10, 12, 0, "a clip is at least 5 seconds long"},
		{0, 181, 0, "a clip is at most 180 seconds long"},
		{590, 640, 600, "end (640.0) is past the end of the recording (600.0 seconds)"},
	} {
		if err := ValidatePick(c.start, c.end, c.length); err == nil || err.Error() != c.want {
			t.Errorf("%g to %g: %v, want %q", c.start, c.end, err, c.want)
		}
	}
}
