package media

import (
	"fmt"
	"math"

	"github.com/sgnd/trady/internal/inventory"
)

// Length limits for a moment picked by hand or by an agent, in seconds.
// They are wider than the scorer's own (minClip, maxClip): the picker knows
// what the clip is for.
const (
	MinPick = 5.0
	MaxPick = 180.0
)

// ValidatePickAmong checks a new window against the picks already made for
// the recording: it may not overlap one (the same window twice is an overlap;
// windows that only touch are fine) and the picks may not pass MaxMoments.
func ValidatePickAmong(start, end float64, picked []inventory.Moment) error {
	if len(picked) >= MaxMoments {
		return fmt.Errorf("%d moments are already picked, the most one run cuts; remove one with `trady moment remove NAME ITEM`, or all of them with `trady moment remove NAME --picked`", len(picked))
	}
	for _, m := range picked {
		if start < m.EndSec && end > m.StartSec {
			return fmt.Errorf("%.1f to %.1f overlaps the picked moment %.1f to %.1f", start, end, m.StartSec, m.EndSec)
		}
	}
	return nil
}

// ValidatePick checks a picked window. sourceSec is the recording's length,
// or 0 when it is not known.
func ValidatePick(start, end, sourceSec float64) error {
	switch {
	case math.IsNaN(start) || math.IsNaN(end) || math.IsInf(start, 0) || math.IsInf(end, 0):
		return fmt.Errorf("start and end must be numbers of seconds")
	case start < 0:
		return fmt.Errorf("start must not be negative")
	case end <= start:
		return fmt.Errorf("end must be after start")
	case end-start < MinPick:
		return fmt.Errorf("a clip must be at least %.0f seconds long", MinPick)
	case end-start > MaxPick:
		return fmt.Errorf("a clip must be at most %.0f seconds long", MaxPick)
	case sourceSec > 0 && end > sourceSec+0.5:
		return fmt.Errorf("end (%.1f) is past the end of the recording (%.1f seconds)", end, sourceSec)
	}
	return nil
}
