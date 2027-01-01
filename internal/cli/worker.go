package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"syscall"

	"github.com/sgnd/trady/internal/inventory"
	"github.com/sgnd/trady/internal/out"
	"github.com/sgnd/trady/internal/run"
)

// workerArg is the first word that makes trady the worker of a run. It is
// not a command: only trady starts a worker, `trady schema` does not list
// it, and a worker does nothing but what its run's sealed record says.
const workerArg = "__worker"

// workerCommand is the command that starts the worker of run id: this
// trady again, with all of its environment, since the worker opens the
// store (every other program gets store.ChildEnv). Tests replace it.
var workerCommand = func(id string) (*exec.Cmd, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	return exec.Command(exe, workerArg, id), nil // #nosec G204 -- this program, and a checked run ID
}

// workResult is how the work of a run ended: done, partial or failed, the
// command's data, and its error when it did not end well.
type workResult struct {
	status string
	data   any
	err    *out.Error
}

// runKind is one kind of run: the work its worker does, and how its result
// reads for a person.
type runKind struct {
	work func(ctx context.Context, src inventory.Source, flags map[string]string, log *runLog) workResult
	text func(result json.RawMessage) string
}

// runKinds are keyed by the command that starts the run.
var runKinds map[string]runKind

func init() {
	runKinds = map[string]runKind{
		"clip create":       {work: clipWork, text: resultText[clipCreateData]},
		"transcript create": {work: transcriptWork, text: resultText[transcriptCreateData]},
	}
}

// resultText reads a stored result as T and gives its text.
func resultText[T out.Texter](b json.RawMessage) string {
	var d T
	if err := json.Unmarshal(b, &d); err != nil {
		return ""
	}
	return d.Text()
}

// runLog is what a worker prints: its log, one line per step. A step also
// becomes the message `trady status` shows.
type runLog struct {
	w  io.Writer
	id string
}

func (l *runLog) line(format string, a ...any) {
	fmt.Fprintf(l.w, format+"\n", a...)
}

func (l *runLog) step(ctx context.Context, format string, a ...any) {
	msg := fmt.Sprintf(format, a...)
	l.line("%s", msg)
	_, _ = inventory.UpdateRun(ctx, l.id, func(r *inventory.Run) error {
		r.Message = msg
		return nil
	})
}

// stopped says whether the run was told to stop: by its signal, or by the
// record, which --stop writes before it sends the signal.
func (l *runLog) stopped(ctx context.Context) bool {
	if ctx.Err() != nil {
		return true
	}
	// the signal can come during the read: it must not break the read, and
	// it counts too
	r, err := inventory.GetRun(context.WithoutCancel(ctx), l.id)
	return ctx.Err() != nil || err == nil && r.StopAsked
}

// keep writes what the work has done up to now into the run's record. The
// end of the run replaces it; a run that is killed leaves it.
func (l *runLog) keep(ctx context.Context, data any) {
	_, _ = inventory.UpdateRun(ctx, l.id, func(r *inventory.Run) error {
		b, err := json.Marshal(data)
		if err == nil {
			r.Result = b
		}
		return err
	})
}

// runWorker is the worker of run id: it holds the run, waits its turn
// behind another heavy run, does the work its record names, and writes how
// it ended. A request to end (SIGTERM, Ctrl-C) stops the work and its
// ffmpeg or whisper-cli; the run then ends as stopped.
func runWorker(id string) int {
	log := &runLog{w: os.Stdout, id: id}
	if !run.ValidID(id) {
		log.line("trady: %q is not a run ID", id)
		return out.ExitUsage
	}
	release, err := run.Hold(id)
	if err != nil {
		log.line("trady: run %s: %v", id, pathLine(err.Error()))
		return out.ExitError
	}
	defer release()
	log.line("run %s started", id)
	if err := run.TieChildren(); err != nil {
		log.line("note: ffmpeg may outlive a stop of this run: %v", pathLine(err.Error()))
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	r, err := inventory.UpdateRun(ctx, id, func(r *inventory.Run) error {
		// only the worker that startRun started does a run, once
		if r.Status != "starting" {
			return fmt.Errorf("the run is %s, not starting; this worker does nothing", r.Status)
		}
		r.PID, r.Status = os.Getpid(), "queued"
		return nil
	})
	if err != nil {
		log.line("trady: run %s: %v", id, pathLine(storeErr(err).Error()))
		return out.ExitError
	}
	res := work(ctx, r, log)
	if res.status != "done" && log.stopped(ctx) {
		// the data stays: it names the files the run wrote before the stop
		res = workResult{status: "stopped", data: res.data, err: errc(codeRunStopped, "run %s was stopped", id)}
	}
	kept := endRun(context.Background(), id, res.status, res.data, res.err)
	exit := 0
	if res.err != nil {
		exit = res.err.Exit
		// one line, so the message is never cut off from its code
		log.line("Error: %s (code %s, exit %d)", res.err.Message, res.err.Code, res.err.Exit)
	}
	if kept != nil {
		if d, ok := res.data.(clipCreateData); ok { // the log is all that can name them now
			for _, f := range d.Files {
				log.line("%s", wroteLine(f))
			}
		}
		// the last line: the command that finds the run lost shows it
		log.line("trady: run %s ended (%s), but Trady could not keep the result: %v", id, res.status, pathLine(storeErr(kept).Error()))
		return out.ExitError
	}
	log.line("run %s ended: %s", id, res.status)
	return exit
}

// work waits for the heavy place and does the work of run r.
func work(ctx context.Context, r inventory.Run, log *runLog) workResult {
	kind, ok := runKinds[r.Kind]
	if !ok {
		return workResult{status: "failed", err: errc(codeError, "Trady has no run of kind %q", r.Kind)}
	}
	src, err := inventory.GetSource(ctx, r.SourceID)
	if err != nil {
		return failed(sourceErr(r.SourceID, err))
	}
	if run.HeavyBusy() {
		log.step(ctx, "waits for the run that works now (see `trady status`)")
	}
	release, err := run.WaitHeavy(ctx)
	if err != nil {
		return failed(err)
	}
	defer release()
	if _, err := inventory.UpdateRun(ctx, r.ID, func(r *inventory.Run) error {
		r.Status = "running"
		return nil
	}); err != nil {
		return failed(storeErr(err))
	}
	return kind.work(ctx, src, r.Flags, log)
}

// failed is a run that ended with err and no result.
func failed(err error) workResult {
	var e *out.Error
	if !errors.As(err, &e) {
		e = errc(codeError, "%v", pathLine(err.Error()))
	}
	return workResult{status: "failed", err: e}
}
