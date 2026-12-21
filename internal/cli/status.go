package cli

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/sgnd/trady/internal/inventory"
	"github.com/sgnd/trady/internal/out"
)

// runRow is one clip run as `trady status` shows it.
type runRow struct {
	ID         string     `json:"id"`
	Kind       string     `json:"kind"`
	Source     string     `json:"source,omitempty"`
	Status     string     `json:"status"`
	Message    string     `json:"message,omitempty"`
	StartedAt  time.Time  `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
}

type statusData struct {
	Count int   `json:"count"`
	Runs  []runRow `json:"runs"`
}

func (d statusData) Text() string {
	if d.Count == 0 {
		return "no runs yet: trady clip create NAME"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%-12s %-20s %-8s %-17s %s\n", "KIND", "RECORDING", "STATUS", "STARTED", "MESSAGE")
	for _, r := range d.Runs {
		fmt.Fprintf(&b, "%-12s %-20s %-8s %-17s %s\n", r.Kind, out.SafeText(r.Source), r.Status,
			r.StartedAt.Local().Format("2006-01-02 15:04"), out.SafeText(r.Message))
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// cmdStatus lists the clip runs by the time each started, oldest first,
// with the name of the recording each one cut. --limit N keeps the N
// newest.
func cmdStatus(c call) int {
	if err := c.want(); err != nil {
		return c.fail(err)
	}
	n, lerr := c.limit()
	if lerr != nil {
		return c.fail(lerr)
	}
	jobs, err := inventory.ListRuns(c.ctx)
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
	slices.SortStableFunc(jobs, func(a, b inventory.Run) int { return a.StartedAt.Compare(b.StartedAt) })
	if n > 0 && len(jobs) > n {
		out.P.Truncated(n)
		jobs = jobs[len(jobs)-n:]
	}
	runs := []runRow{}
	for _, j := range jobs {
		runs = append(runs, runRow{ID: j.ID, Kind: j.Kind, Source: name[j.SourceID], Status: j.Status,
			Message: j.Message, StartedAt: j.StartedAt, FinishedAt: j.FinishedAt})
	}
	out.P.Print(statusData{Count: len(runs), Runs: runs})
	return 0
}
