package cli

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/sgnd/trady/internal/inventory"
	"github.com/sgnd/trady/internal/out"
	"github.com/sgnd/trady/internal/run"
)

// runRow is one run as `trady status` shows it.
type runRow struct {
	ID         string     `json:"id"`
	Kind       string     `json:"kind"`
	Source     string     `json:"source,omitempty"`
	Status     string     `json:"status"`
	Message    string     `json:"message,omitempty"`
	StartedAt  time.Time  `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
	ExitCode   *int       `json:"exit_code,omitempty"`
}

// clock is a time as text shows it: this computer's time, with its zone,
// the same in every command.
func clock(t time.Time) string { return t.Local().Format("2006-01-02 15:04 MST") }

type statusData struct {
	Count int      `json:"count"`
	Runs  []runRow `json:"runs"`
}

func (d statusData) Text() string {
	if d.Count == 0 {
		return "no runs yet: trady clip create NAME"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%-52s  %-17s %-16s %-8s %-22s %s\n", "RUN", "KIND", "RECORDING", "STATUS", "STARTED", "MESSAGE")
	for _, r := range d.Runs {
		fmt.Fprintf(&b, "%-52s  %-17s %-16s %-8s %-22s %s\n", r.ID, r.Kind, out.SafeText(r.Source), r.Status,
			clock(r.StartedAt), pathLine(r.Message))
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// cmdStatus lists the runs that go now and those that ended in the last 7
// days, by the time each started, oldest first, with the name of the
// recording of each. --limit N keeps the N newest. It only looks.
func cmdStatus(c call) int {
	if err := c.want(); err != nil {
		return c.fail(err)
	}
	n, lerr := c.limit()
	if lerr != nil {
		return c.fail(lerr)
	}
	runs, err := inventory.ListRuns(c.ctx)
	if err != nil {
		return c.fail(storeErr(err))
	}
	sources, err := inventory.ListSources(c.ctx)
	if err != nil {
		return c.fail(storeErr(err))
	}
	name := map[string]string{}
	for _, s := range sources {
		name[s.ID] = s.Name
	}
	slices.SortStableFunc(runs, func(a, b inventory.Run) int { return a.StartedAt.Compare(b.StartedAt) })
	if n > 0 && len(runs) > n {
		out.P.Truncated(n, "newest")
		runs = runs[len(runs)-n:]
	}
	rows := []runRow{}
	for _, r := range runs {
		alive := false
		if r.FinishedAt == nil {
			alive, _ = run.Alive(r.ID)
		}
		rows = append(rows, runRow{ID: r.ID, Kind: r.Kind, Source: name[r.SourceID], Status: runState(r, alive),
			Message: r.Message, StartedAt: r.StartedAt, FinishedAt: r.FinishedAt, ExitCode: r.ExitCode})
	}
	out.P.Print(statusData{Count: len(rows), Runs: rows})
	return 0
}
