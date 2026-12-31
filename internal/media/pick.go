package media

import (
	"fmt"
	"math"
	"regexp"
	"strings"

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
		return fmt.Errorf("start and end are numbers of seconds")
	case start < 0:
		return fmt.Errorf("start is 0 or later, not %.1f", start)
	case end <= start:
		return fmt.Errorf("end is after start, and %.1f is not after %.1f", end, start)
	case end-start < MinPick:
		return fmt.Errorf("a clip is at least %.0f seconds long", MinPick)
	case end-start > MaxPick:
		return fmt.Errorf("a clip is at most %.0f seconds long", MaxPick)
	case sourceSec > 0 && end > sourceSec+0.5:
		return fmt.Errorf("end (%.1f) is past the end of the recording (%.1f seconds)", end, sourceSec)
	}
	return nil
}

// PickTitle is the title of a moment picked without --title.
const PickTitle = "Picked moment"

// evenTitle is the form of the titles SuggestMoments gives its windows.
var evenTitle = regexp.MustCompile(`^Moment [1-9][0-9]*$`)

// HasOwnTitle says whether a moment's title says something about it: not
// empty, and not one Trady gave in its place (PickTitle, or "Moment N" of
// an even window).
func HasOwnTitle(title string) bool {
	t := strings.TrimSpace(title)
	return t != "" && t != PickTitle && !evenTitle.MatchString(t)
}
