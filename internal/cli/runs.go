package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/sgnd/trady/internal/inventory"
	"github.com/sgnd/trady/internal/out"
	"github.com/sgnd/trady/internal/run"
	"github.com/sgnd/trady/internal/sealdb"
)

// A long run (spec section 6): `transcript create` and `clip create` record
// a run, start a worker process that outlives the command, and follow its
// log for --wait. A run still going after that ends the command with exit
// 7 and the way back: `--attach ID --offset N`.

var (
	flagWait   = flag{"--wait", "DURATION", "how long to wait for the run: 1m when not given, 0 returns at once; a duration such as 90s or 5m"}
	flagAttach = flag{"--attach", "ID", "come back to the run with this ID: read its log from --offset and wait for its end"}
	flagOffset = flag{"--offset", "N", "with --attach: start at this byte of the log (next_from of the last read)"}
	flagStop   = flag{"--stop", "", "with --attach: stop the run, and the ffmpeg or whisper-cli it started"}
	flagRemove = flag{"--remove", "", "with --attach: remove the run's log and record; refused while it runs"}
)

// runFlags are the flags of every command that starts a run.
var runFlags = []flag{flagWait, flagAttach, flagOffset, flagStop, flagRemove, flagDryRun}

const (
	defaultWait = time.Minute
	keepRuns    = 7 * 24 * time.Hour     // a finished run's log and record stay this long
	pollEvery   = 200 * time.Millisecond // how often a wait reads the log
	startWait   = 10 * time.Second       // how long a new worker may take to say it is up
	stopWait    = 10 * time.Second       // how long a stopped worker may take to end
	startingFor = time.Minute            // a run recorded this recently may not have its worker yet
	runIDHint   = "a run ID is 52 letters, a to z and 2 to 7, as `trady status` shows it"
)

// wait reads --wait: komando's duration, 1m when not given.
func (c call) wait() (time.Duration, *out.Error) {
	v, ok := c.vals["--wait"]
	if !ok {
		return defaultWait, nil
	}
	if v == "0" {
		return 0, nil
	}
	d, err := time.ParseDuration(v)
	if err != nil || d < 0 {
		return 0, c.usage("--wait is a duration such as 30s, 2m or 0, not %q", v)
	}
	return d, nil
}

// runData is what a command that started or came back to a run prints.
// The run ID comes first.
type runData struct {
	Run      string          `json:"run"`
	Kind     string          `json:"kind"`
	Source   string          `json:"source"`
	Status   string          `json:"status"`
	ExitCode *int            `json:"exit_code,omitempty"`
	Log      string          `json:"log"`
	NextFrom *int64          `json:"next_from,omitempty"` // where --attach reads on while the run may still write
	Result   json.RawMessage `json:"result,omitempty"`
	text     string          // the result for a person
}

func (d runData) Text() string {
	if d.text != "" {
		return d.text
	}
	return fmt.Sprintf("run %s: %s", d.Run, d.Status)
}

// runState is how a run stands: its record's status, "starting" while a
// run recorded a moment ago has no worker yet, and "lost" for a run whose
// worker ended without writing how.
func runState(r inventory.Run, alive bool) string {
	switch {
	case r.FinishedAt != nil, alive:
		return r.Status
	case r.Status == "starting" && time.Since(r.StartedAt) < startingFor:
		return "starting"
	}
	return "lost"
}

// runPlan is what a dry run of a command that starts a run says.
type runPlan struct {
	Kind   string            `json:"kind"`
	Source string            `json:"source"`
	Flags  map[string]string `json:"flags,omitempty"`
	Queued bool              `json:"queued"` // another heavy run works now, so this one would wait
	text   string
}

func (p runPlan) Text() string { return p.text }

// planRun prints what startRun would do, and does nothing.
func planRun(c call, src inventory.Source, flags map[string]string, what string) int {
	out.P.DryRun()
	p := runPlan{Kind: c.cmd.Path, Source: src.Name, Flags: flags, Queued: run.HeavyBusy()}
	p.text = "would start a run that " + what
	if p.Queued {
		p.text += "; it would wait for the run that works now"
	}
	out.P.Print(p)
	return 0
}

// startRun records a run of the command c on src with the flags its worker
// needs, starts the worker, and follows it for wait.
func startRun(c call, src inventory.Source, flags map[string]string, wait time.Duration) int {
	sweepRuns(c.ctx)
	id, err := run.NewID()
	if err != nil {
		return c.fail(err)
	}
	if err := run.Make(id); err != nil {
		return c.fail(errc(codeRunStartFailed, "could not make the folder of the run: %v", pathLine(err.Error())))
	}
	r := inventory.Run{ID: id, Kind: c.cmd.Path, SourceID: src.ID, Flags: flags, Status: "starting", StartedAt: time.Now().UTC()}
	if run.HeavyBusy() {
		r.Message = "waits for the run that works now"
	}
	if err := inventory.AddRun(c.ctx, r); err != nil {
		_ = run.Remove(id)
		return c.fail(storeErr(err))
	}
	cmd, err := workerCommand(id)
	if err == nil {
		p, serr := run.Start(id, cmd)
		if serr == nil {
			exited := make(chan struct{})
			go func() { _, _ = p.Wait(); close(exited) }() // reaps the worker if it ends while this command waits
			waitStarted(id, exited)
			return follow(c, r, src, 0, wait)
		}
		err = serr
	}
	e := errc(codeRunStartFailed, "the worker of the run did not start: %v", pathLine(err.Error()))
	if err := endRun(c.ctx, id, "failed", nil, e); err != nil {
		e.Message += fmt.Sprintf("; Trady could not write that in the run's record: %v", pathLine(err.Error()))
	}
	return c.fail(e)
}

// waitStarted waits until the worker of run id has written its first line,
// which it writes once it holds the run, or has ended, or startWait passed.
func waitStarted(id string, exited <-chan struct{}) {
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	end := time.After(startWait)
	for {
		if text, _, _ := run.Read(id, 0, true); text != "" {
			return
		}
		select {
		case <-exited:
			return
		case <-end:
			return
		case <-tick.C:
		}
	}
}

// follow reads the log of run r from byte from until the run ends or wait
// passes. Text output shows the log as it comes; JSON puts it in the
// result. A finished run read to its end loses its log; its record stays
// for `trady status`.
func follow(c call, r inventory.Run, src inventory.Source, from int64, wait time.Duration) int {
	deadline := time.Now().Add(wait)
	stream := !out.P.JSON()
	var log strings.Builder
	show := func(s string) {
		if stream {
			fmt.Fprint(out.P.Out, out.SafeText(s))
		} else {
			log.WriteString(s)
		}
	}
	pause := time.NewTimer(0)
	defer pause.Stop()
	<-pause.C
	for {
		alive, err := run.Alive(r.ID)
		if err != nil {
			return c.fail(err)
		}
		cur, err := inventory.GetRun(c.ctx, r.ID)
		if err != nil {
			return c.fail(runErr(r.ID, err))
		}
		state := runState(cur, alive)
		going := alive || state == "starting"
		text, next, err := run.Read(r.ID, from, !going)
		if errors.Is(err, run.ErrOffset) {
			return c.fail(c.usage("--offset %d: %v", from, err))
		}
		if err != nil {
			return c.fail(err)
		}
		show(text)
		from = next
		if !going {
			for text != "" { // a whole read stops at 1 MiB
				if text, from, err = run.Read(r.ID, from, true); err != nil {
					return c.fail(err)
				}
				show(text)
			}
			return ended(c, cur, src, state, log.String())
		}
		if !time.Now().Before(deadline) {
			d := runData{Run: r.ID, Kind: r.Kind, Source: src.Name, Status: state, Log: log.String(), NextFrom: &from}
			d.text = fmt.Sprintf("run %s: %s", r.ID, state)
			return out.P.FailData(errc(codeRunWaitTimeout, "run %s is still %s after %s", r.ID, state, wait).
				WithHint(fmt.Sprintf("`trady %s %s --attach %s --offset %d` reads on; `trady status` shows every run%s", r.Kind, shellQuote(src.Name), r.ID, from, nameNote(src.Name))), d)
		}
		pause.Reset(pollEvery)
		select {
		case <-c.ctx.Done():
			return c.fail(c.ctx.Err())
		case <-pause.C:
		}
	}
}

// ended prints how run r ended: its result, or its error. Its log was read
// to the end, so the log goes.
func ended(c call, r inventory.Run, src inventory.Source, state, log string) int {
	d := runData{Run: r.ID, Kind: r.Kind, Source: src.Name, Status: state, ExitCode: r.ExitCode, Log: log, Result: r.Result, text: runText(r)}
	if state == "lost" {
		last := lastLine(log)
		e := errc(codeRunProcessMissing, "run %s ended without a result", r.ID)
		if last != "" {
			e.Message += "; its last line: " + last
		}
		folder, folderNote := toFlag(givenTo(src, r.Flags["--to"]))
		e.Hint = "run `trady " + r.Kind + " " + shellQuote(src.Name) + folder + "` again; `trady doctor` checks this computer" + nameNote(src.Name) + folderNote
		_ = endRun(c.ctx, r.ID, "lost", nil, e) // without the record the run still shows as lost
		return out.P.FailData(e, d)
	}
	_ = run.Remove(r.ID)
	if len(r.Error) > 0 {
		var e out.Error
		if err := json.Unmarshal(r.Error, &e); err == nil {
			e.Exit = out.ExitError
			if r.ExitCode != nil {
				e.Exit = *r.ExitCode
			}
			return out.P.FailData(&e, d)
		}
	}
	out.P.Print(d)
	return 0
}

// runText is the result in the record of run r for a person, or "" when it
// has none.
func runText(r inventory.Run) string {
	if k, ok := runKinds[r.Kind]; ok && len(r.Result) > 0 {
		return k.text(r.Result)
	}
	return ""
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

// errEnded stops endRun from writing over how a run ended.
var errEnded = errors.New("ended already")

// endRun writes how run id ended, unless it ended already. An error means
// the record does not say how, so the run will show as lost.
func endRun(ctx context.Context, id, status string, result any, e *out.Error) error {
	_, err := inventory.UpdateRun(ctx, id, func(r *inventory.Run) error {
		if r.FinishedAt != nil {
			return errEnded
		}
		now := time.Now().UTC()
		exit := 0
		r.Status, r.FinishedAt, r.Message = status, &now, status
		if result != nil {
			r.Result, _ = json.Marshal(result)
		}
		if e != nil {
			exit = e.Exit
			r.Error, _ = json.Marshal(e)
			r.Message = e.Message
		}
		r.ExitCode = &exit
		return nil
	})
	if errors.Is(err, errEnded) || errors.Is(err, sealdb.ErrNotSynced) { // the record says how, also when only the folder sync failed
		return nil
	}
	return err
}

func runErr(id string, err error) error {
	if isNotFound(err) {
		return errc(codeRunNotFound, "no run %s", id)
	}
	return storeErr(err)
}

// attachRun comes back to the run --attach names: it reads on, or stops it
// (--stop), or removes it (--remove). The run must be one of this command
// on this recording.
func attachRun(c call, src inventory.Source) int {
	id := c.vals["--attach"]
	if !run.ValidID(id) {
		return c.fail(c.usage("--attach %q: %s", id, runIDHint))
	}
	for name := range c.vals {
		switch name {
		case "--attach", "--offset", "--wait", "--stop", "--remove", "--dry-run":
		default:
			return c.fail(c.usage("with --attach give only --offset, --wait, --stop or --remove, not %s", name))
		}
	}
	stop, remove := c.on("--stop"), c.on("--remove")
	if stop && remove {
		return c.fail(c.usage("give --stop or --remove, not both"))
	}
	if (stop || remove) && (c.vals["--offset"] != "" || c.vals["--wait"] != "") {
		return c.fail(c.usage("--offset and --wait go with reading a run, not with --stop or --remove"))
	}
	if c.on("--dry-run") && !stop && !remove {
		return c.fail(c.usage("--dry-run goes with --stop or --remove: reading a run changes nothing"))
	}
	r, err := inventory.GetRun(c.ctx, id)
	if err == nil && (r.Kind != c.cmd.Path || r.SourceID != src.ID) {
		err = errc(codeRunNotFound, "recording %q has no %s run %s", src.Name, c.cmd.Path, id)
	}
	if err != nil {
		return c.fail(runErr(id, err))
	}
	switch {
	case stop:
		return stopRun(c, r, src)
	case remove:
		return removeRun(c, r, src)
	}
	from := int64(0)
	if v := c.vals["--offset"]; v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 0 {
			return c.fail(c.usage("--offset is a byte of the log, 0 or more, not %q", v))
		}
		from = n
	}
	wait, werr := c.wait()
	if werr != nil {
		return c.fail(werr)
	}
	return follow(c, r, src, from, wait)
}

// stopRun stops a running run: a request to end, then the end at once
// after stopWait. The process ID comes from the run's record, written by
// its worker, and only while the worker holds its run: a process ID that
// was used again never gets the signal.
func stopRun(c call, r inventory.Run, src inventory.Source) int {
	alive, err := run.Alive(r.ID)
	if err != nil {
		return c.fail(err)
	}
	attach := "trady " + r.Kind + " " + shellQuote(src.Name) + " --attach " + r.ID
	if !alive {
		return c.fail(errc(codeRunProcessMissing, "run %s is not running", r.ID).
			WithHint("`" + attach + "` reads how it ended; `" + attach + " --remove` removes it" + nameNote(src.Name)))
	}
	for end := time.Now().Add(startWait); r.PID == 0 && time.Now().Before(end); time.Sleep(pollEvery) {
		if r, err = inventory.GetRun(c.ctx, r.ID); err != nil { // a worker that is starting writes its PID first
			return c.fail(runErr(r.ID, err))
		}
	}
	d := runData{Run: r.ID, Kind: r.Kind, Source: src.Name, Status: "stopped"}
	if c.on("--dry-run") {
		out.P.DryRun()
		d.Status = runState(r, true)
		d.text = fmt.Sprintf("would stop run %s (process %d) and the programs it started", r.ID, r.PID)
		out.P.Print(d)
		return 0
	}
	if r.PID == 0 {
		return c.fail(errc(codeRunStopFailed, "run %s has no process ID yet", r.ID).WithHint("run it again in a moment"))
	}
	// the signal ends the worker's ffmpeg too, maybe before the worker sees
	// it was told to stop: the record says so first. A store that does not
	// take it does not keep the run going.
	_, _ = inventory.UpdateRun(c.ctx, r.ID, func(r *inventory.Run) error {
		if r.FinishedAt != nil {
			return errEnded
		}
		r.StopAsked = true
		return nil
	})
	if !stopAndWait(r.ID, r.PID, false) && !stopAndWait(r.ID, r.PID, true) {
		return c.fail(errc(codeRunStopFailed, "run %s still runs after it was told to stop", r.ID).
			WithHint("see it with `trady status`; if it stays, end process " + strconv.Itoa(r.PID) + " yourself"))
	}
	if err := endRun(c.ctx, r.ID, "stopped", nil, errc(codeRunStopped, "run %s was stopped", r.ID)); err != nil {
		e := stopNotKept(r.ID, attach, err)
		return c.fail(e.WithHint(e.Hint + nameNote(src.Name)))
	}
	d.text = "stopped run " + r.ID
	if r, err := inventory.GetRun(c.ctx, r.ID); err == nil { // what it did before the stop
		d.Result = r.Result
		if t := runText(r); t != "" {
			d.text += "\n" + t
		}
	}
	out.P.Print(d)
	return 0
}

// stopNotKept is the error of a run that was stopped when the store did
// not take that: a store failure keeps its own code, any other is
// WRITE_FAILED. attach is the command that comes back to the run.
func stopNotKept(id, attach string, err error) *out.Error {
	code, first := codeWriteFailed, "check that the disk has space and that you may write to Trady's folder"
	var e *out.Error
	if errors.As(storeErr(err), &e) {
		code, first = e.Code, e.Hint
	}
	return errc(code, "run %s was stopped, but Trady could not write that in its record: %v", id, pathLine(err.Error())).
		WithHint(first + "; the run does not go on, and `" + attach + "` reads how far it got")
}

// stopProcess sends the signal of --stop; a test looks at the record then.
var stopProcess = run.Stop

// stopAndWait stops pid and says whether run id ended within stopWait.
func stopAndWait(id string, pid int, hard bool) bool {
	if err := stopProcess(pid, hard); err != nil {
		return false
	}
	for end := time.Now().Add(stopWait); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if alive, err := run.Alive(id); err == nil && !alive {
			return true
		}
	}
	return false
}

// removeRun removes the log and the record of a run that has ended.
func removeRun(c call, r inventory.Run, src inventory.Source) int {
	alive, err := run.Alive(r.ID)
	if err != nil {
		return c.fail(err)
	}
	if alive || runState(r, false) == "starting" {
		return c.fail(errc(codeRunBusy, "run %s is still running", r.ID).
			WithHint("stop it first with `trady " + r.Kind + " " + shellQuote(src.Name) + " --attach " + r.ID + " --stop`" + nameNote(src.Name)))
	}
	d := removedData{Source: src.Name, Removed: "run " + r.ID, Count: 1}
	if c.on("--dry-run") {
		out.P.DryRun()
		d.note = "would remove run " + r.ID + ": its log and its record"
		out.P.Print(d)
		return 0
	}
	if err := run.Remove(r.ID); err != nil {
		return c.fail(err)
	}
	if err := inventory.RemoveRun(c.ctx, r.ID); err != nil && !isNotFound(err) {
		return c.fail(storeErr(err))
	}
	d.note = "removed run " + r.ID + ": its log and its record"
	out.P.Print(d)
	return 0
}

// sweepRuns removes the runs that ended more than keepRuns ago, and run
// folders with no record that old. A running run is never removed. A
// failure here does not stop the command that called it.
func sweepRuns(ctx context.Context) {
	runs, err := inventory.ListRuns(ctx)
	if err != nil {
		return
	}
	known := map[string]bool{}
	for _, r := range runs {
		known[r.ID] = true
		last := r.StartedAt
		if r.FinishedAt != nil {
			last = *r.FinishedAt
		}
		if time.Since(last) < keepRuns {
			continue
		}
		if alive, err := run.Alive(r.ID); err != nil || alive {
			continue
		}
		if run.Remove(r.ID) == nil {
			_ = inventory.RemoveRun(ctx, r.ID)
		}
	}
	folders, err := run.Folders()
	if err != nil {
		return
	}
	for _, f := range folders {
		if !known[f.ID] && time.Since(f.ModTime) >= keepRuns {
			_ = run.Remove(f.ID) // refuses a running run
		}
	}
}

// sourceBusy is SOURCE_BUSY while a run of src goes, and nil when none
// does. A command that removes or replaces records of src checks it
// first: the run's worker reads and writes them.
func sourceBusy(ctx context.Context, src inventory.Source) error {
	id, err := sourceRunning(ctx, src)
	if err != nil {
		return storeErr(err)
	}
	if id == "" {
		return nil
	}
	return errc(codeSourceBusy, "run %s of %q is still going", id, src.Name).
		WithHint("wait for it, or stop it: `trady status` shows it")
}

// sourceRunning names a run of src that is going now, or "".
func sourceRunning(ctx context.Context, src inventory.Source) (string, error) {
	runs, err := inventory.ListRuns(ctx)
	if err != nil {
		return "", err
	}
	for _, r := range runs {
		if r.SourceID != src.ID || r.FinishedAt != nil {
			continue
		}
		alive, err := run.Alive(r.ID)
		if err != nil {
			return "", err
		}
		if s := runState(r, alive); s != "lost" {
			return r.ID, nil
		}
	}
	return "", nil
}
