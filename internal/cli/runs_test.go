package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/sgnd/trady/internal/inventory"
	"github.com/sgnd/trady/internal/link/linktest"
	"github.com/sgnd/trady/internal/out"
	"github.com/sgnd/trady/internal/run"
	"github.com/sgnd/trady/internal/store"
)

// TestMain lets this test binary be the worker of a run: the tests start
// real worker processes, as trady does. With TRADY_TEST_WORK=hold the work
// of every run waits until the file TRADY_TEST_RELEASE is there, or the
// run is stopped; TRADY_TEST_WORK=block does the same and leaves a
// store that takes no write. Started as yt-dlp, it is the stand-in yt-dlp (package
// linktest).
func TestMain(m *testing.M) {
	linktest.Main()
	// no test reaches the terminal of the person running the tests
	openTerminalDevice = func() (io.ReadWriteCloser, error) { return nil, errors.New("no terminal device in tests") }
	if id := os.Getenv("TRADY_TEST_WORKER"); id != "" {
		if w, ok := testWork[os.Getenv("TRADY_TEST_WORK")]; ok {
			for k, v := range runKinds {
				v.work = w
				runKinds[k] = v
			}
		}
		os.Exit(runWorker(id))
	}
	os.Exit(m.Run())
}

var testWork = map[string]func(context.Context, inventory.Source, map[string]string, *runLog) workResult{
	"hold":  holdWork,
	"block": blockWork,
}

// blockStore makes every write of the store fail, on every system: a folder
// stands where a write puts its new file. Reading still works.
func blockStore() error { return os.Mkdir(store.Path(store.DBFile+".tmp"), 0o700) }

func blockWork(ctx context.Context, src inventory.Source, flags map[string]string, log *runLog) workResult {
	res := holdWork(ctx, src, flags, log)
	if err := blockStore(); err != nil {
		return failed(err)
	}
	return res
}

func holdWork(ctx context.Context, src inventory.Source, _ map[string]string, log *runLog) workResult {
	log.line("holding")
	for {
		if _, err := os.Stat(os.Getenv("TRADY_TEST_RELEASE")); err == nil {
			log.line("released")
			return workResult{status: "done", data: clipCreateData{Source: src.Name, Selection: "held", Files: []string{"/clips/held.mp4"}}}
		}
		select {
		case <-ctx.Done():
			return workResult{status: "failed"}
		case <-time.After(20 * time.Millisecond):
		}
	}
}

// useWorkers makes every run of the test start this test binary as its
// worker, and stops every worker that still runs when the test ends.
func useWorkers(t *testing.T) {
	t.Helper()
	old := workerCommand
	workerCommand = func(id string) (*exec.Cmd, error) {
		cmd := exec.Command(os.Args[0], "-test.run=^$")
		cmd.Env = append(os.Environ(), "TRADY_TEST_WORKER="+id)
		return cmd, nil
	}
	t.Cleanup(func() {
		workerCommand = old
		folders, _ := run.Folders()
		for _, f := range folders {
			if alive, _ := run.Alive(f.ID); !alive {
				continue
			}
			// a worker writes its process ID a moment after its first line
			r, err := inventory.GetRun(context.Background(), f.ID)
			for end := time.Now().Add(20 * time.Second); err == nil && r.PID == 0 && time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
				r, err = inventory.GetRun(context.Background(), f.ID)
			}
			if err != nil || r.PID == 0 {
				t.Errorf("run %s still runs and has no process ID to stop", f.ID)
				continue
			}
			if !stopAndWait(f.ID, r.PID, true) {
				t.Errorf("run %s did not stop", f.ID)
			}
		}
	})
}

// holdRuns makes the runs of the test wait for release, and returns it.
func holdRuns(t *testing.T) (release func()) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "release")
	t.Setenv("TRADY_TEST_WORK", "hold")
	t.Setenv("TRADY_TEST_RELEASE", path)
	return func() { writeFile(t, path, "") }
}

// startHeld starts a held run of `clip create ep1` with --wait 0, the way
// clip create does once its checks pass, so it needs no ffmpeg and runs on
// every system. It returns the run ID.
func startHeld(t *testing.T, src inventory.Source) string {
	t.Helper()
	code, env := startClipRun(t, src)
	c, _, hint := errorOf(env)
	id, _ := dataOf(env)["run"].(string)
	if code != out.ExitTimeout || c != codeRunWaitTimeout || !run.ValidID(id) || !strings.Contains(hint, "--attach "+id+" --offset ") {
		t.Fatalf("a held run with --wait 0: exit %d, %v", code, env)
	}
	return id
}

// startClipRun starts a clip run on src without the checks clip create makes
// first, so it needs no ffmpeg, and returns the answer with --wait 0.
func startClipRun(t *testing.T, src inventory.Source) (int, map[string]any) {
	t.Helper()
	cmd, _ := lookup([]string{"clip", "create"})
	old := out.P
	var buf bytes.Buffer
	out.P = &out.Printer{Out: &buf, Err: &bytes.Buffer{}, Format: "json"}
	out.P.Reset(cmd.Path)
	code := startRun(call{ctx: context.Background(), cmd: cmd, pos: []string{src.Name}, vals: map[string]string{}},
		src, map[string]string{"--to": t.TempDir()}, 0)
	out.P = old
	var env map[string]any
	if err := json.Unmarshal(buf.Bytes(), &env); err != nil {
		t.Fatalf("not JSON: %q", buf.String())
	}
	return code, env
}

func waitUntil(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatalf("waited 20 s: %s", what)
}

// waitRunning waits until run id works. Its worker writes "run <id>
// started" before the run is queued, and only marks it running once it
// holds the heavy place, so a slow computer still shows it queued at first.
func waitRunning(t *testing.T, id string) {
	t.Helper()
	waitUntil(t, "run "+id+" works", func() bool {
		r, _ := inventory.GetRun(context.Background(), id)
		return r.Status == "running"
	})
}

func alive(t *testing.T, id string) bool {
	t.Helper()
	a, err := run.Alive(id)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// A run outlives the command that started it: --wait 0 returns at once
// with exit 7, the run ID and the way back, and the worker goes on. An
// --attach later reads the log to its end and returns how the run ended;
// a log read to its end goes, and the record stays for `trady status`.
func TestRunOutlivesItsCommand(t *testing.T) {
	_, src := withRecording(t, 600)
	release := holdRuns(t)
	id := startHeld(t, src)
	if !regexp.MustCompile(`^[a-z2-7]{52}$`).MatchString(id) {
		t.Fatalf("run ID %q", id)
	}
	if !alive(t, id) {
		t.Fatal("the worker ended with the command that started it")
	}
	dir, _ := run.Dir(id)
	if runtime.GOOS != "windows" {
		for path, want := range map[string]os.FileMode{dir: 0o700, filepath.Join(dir, run.LogFile): 0o600} {
			if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != want {
				t.Errorf("%s: %v, want %v", path, fi.Mode().Perm(), want)
			}
		}
	}

	waitRunning(t, id)
	code, env := trady(t, "clip", "create", "ep1", "--attach", id, "--wait", "0")
	d := dataOf(env)
	from, _ := d["next_from"].(float64)
	if code != out.ExitTimeout || d["status"] != "running" || !strings.Contains(d["log"].(string), "run "+id+" started") || from == 0 {
		t.Fatalf("attach while it runs: exit %d, %v", code, env)
	}
	release()
	code, env = trady(t, "clip", "create", "ep1", "--attach", id, "--offset", strconv.FormatInt(int64(from), 10), "--wait", "20s")
	d = dataOf(env)
	result, _ := d["result"].(map[string]any)
	if code != 0 || d["status"] != "done" || d["exit_code"] != 0.0 || result["selection"] != "held" ||
		strings.Contains(d["log"].(string), "started") || !strings.Contains(d["log"].(string), "released") {
		t.Fatalf("attach to the end: exit %d, %v", code, env)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("the log of a run read to its end is still there: %v", err)
	}
	_, env = trady(t, "status")
	runs, _ := dataOf(env)["runs"].([]any)
	if len(runs) != 1 || runs[0].(map[string]any)["id"] != id || runs[0].(map[string]any)["status"] != "done" {
		t.Errorf("status after the run: %v", env)
	}
	if code, env := trady(t, "clip", "create", "ep1", "--attach", id); code != 0 || dataOf(env)["log"] != "" {
		t.Errorf("attach after the log went: exit %d, %v", code, env)
	}
}

// --attach ID --stop ends a running run and the programs it started; a run
// that is not running cannot be stopped; the stopped run says so.
func TestStopARun(t *testing.T) {
	ctx, src := withRecording(t, 600)
	holdRuns(t)
	id := startHeld(t, src)
	if code, env := trady(t, "clip", "create", "ep1", "--attach", id, "--stop", "--dry-run"); code != 0 || !alive(t, id) {
		t.Fatalf("--stop --dry-run: exit %d, %v; the run must still run", code, env)
	}
	if code, env := trady(t, "clip", "create", "ep1", "--attach", id, "--stop"); code != 0 || dataOf(env)["status"] != "stopped" {
		t.Fatalf("--stop: exit %d, %v", code, env)
	}
	if alive(t, id) {
		t.Fatal("the run still runs after --stop")
	}
	r, _ := inventory.GetRun(ctx, id)
	if r.Status != "stopped" || r.FinishedAt == nil || r.ExitCode == nil || *r.ExitCode != out.ExitError {
		t.Errorf("record after --stop: %+v", r)
	}
	code, env := trady(t, "clip", "create", "ep1", "--attach", id, "--stop")
	if c, _, _ := errorOf(env); code != out.ExitNotFound || c != codeRunProcessMissing {
		t.Errorf("a second --stop: exit %d, %v", code, env)
	}
	code, env = trady(t, "clip", "create", "ep1", "--attach", id)
	if c, _, _ := errorOf(env); code != out.ExitError || c != codeRunStopped || dataOf(env)["status"] != "stopped" {
		t.Errorf("attach to a stopped run: exit %d, %v", code, env)
	}
}

// --attach ID --remove takes away a run that ended, and refuses one that
// still runs.
func TestRemoveARun(t *testing.T) {
	ctx, src := withRecording(t, 600)
	holdRuns(t)
	id := startHeld(t, src)
	code, env := trady(t, "clip", "create", "ep1", "--attach", id, "--remove")
	if c, _, hint := errorOf(env); code != out.ExitConflict || c != codeRunBusy || !strings.Contains(hint, "--stop") || !alive(t, id) {
		t.Fatalf("--remove while it runs: exit %d, %v", code, env)
	}
	if code, _ := trady(t, "clip", "create", "ep1", "--attach", id, "--stop"); code != 0 {
		t.Fatal("--stop")
	}
	dir, _ := run.Dir(id)
	if code, env := trady(t, "clip", "create", "ep1", "--attach", id, "--remove", "--dry-run"); code != 0 {
		t.Fatalf("--remove --dry-run: exit %d, %v", code, env)
	}
	if _, err := os.Stat(dir); err != nil {
		t.Fatalf("--dry-run removed the run: %v", err)
	}
	if code, env := trady(t, "clip", "create", "ep1", "--attach", id, "--remove"); code != 0 {
		t.Fatalf("--remove: exit %d, %v", code, env)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("the run's folder is still there: %v", err)
	}
	if _, err := inventory.GetRun(ctx, id); !isNotFound(err) {
		t.Errorf("the run's record is still there: %v", err)
	}
	code, env = trady(t, "clip", "create", "ep1", "--attach", id)
	if c, _, _ := errorOf(env); code != out.ExitNotFound || c != codeRunNotFound {
		t.Errorf("attach to a removed run: exit %d, %v", code, env)
	}
}

// What --attach accepts: a run ID of this command on this recording, and
// only the flags that act on a run.
func TestAttachChecks(t *testing.T) {
	ctx, src := withRecording(t, 600)
	if _, err := inventory.AddSource(ctx, "ep2", "/media/ep2.mp4", inventory.Source{DurationSec: 600}); err != nil {
		t.Fatal(err)
	}
	id, _ := run.NewID()
	if err := inventory.AddRun(ctx, inventory.Run{ID: id, Kind: "clip create", SourceID: src.ID, Status: "done"}); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		args []string
		code string
	}{
		{[]string{"clip", "create", "ep1", "--attach", "../../x"}, codeUsage},
		{[]string{"clip", "create", "ep1", "--attach", strings.Repeat("a", 52)}, codeRunNotFound},
		{[]string{"clip", "create", "ep2", "--attach", id}, codeRunNotFound},
		{[]string{"transcript", "create", "ep1", "--attach", id}, codeRunNotFound},
		{[]string{"clip", "create", "ep1", "--attach", id, "--to", "x"}, codeUsage},
		{[]string{"clip", "create", "ep1", "--attach", id, "--stop", "--remove"}, codeUsage},
		{[]string{"clip", "create", "ep1", "--attach", id, "--stop", "--wait", "1s"}, codeUsage},
		{[]string{"clip", "create", "ep1", "--attach", id, "--dry-run"}, codeUsage},
		{[]string{"clip", "create", "ep1", "--attach", id, "--offset", "-1"}, codeUsage},
		{[]string{"clip", "create", "ep1", "--attach", id, "--wait", "soon"}, codeUsage},
		{[]string{"clip", "create", "ep1", "--offset", "10"}, codeUsage},
		{[]string{"clip", "create", "ep1", "--stop"}, codeUsage},
		{[]string{"transcript", "create", "ep1", "--remove"}, codeUsage},
	}
	for _, c := range cases {
		code, env := trady(t, c.args...)
		if got, _, _ := errorOf(env); got != c.code || code != catalog[c.code].Exit {
			t.Errorf("%v: exit %d, %v; want %s", c.args, code, env, c.code)
		}
	}
}

// One heavy run works at a time: a second run waits, `trady status` says
// it is queued, and it starts once the first ended.
func TestOneHeavyRunAtATime(t *testing.T) {
	_, src := withRecording(t, 600)
	release := holdRuns(t)
	first := startHeld(t, src)
	waitRunning(t, first)
	second := startHeld(t, src)
	waitUntil(t, "status shows the second run queued", func() bool {
		_, env := trady(t, "status")
		for _, r := range dataOf(env)["runs"].([]any) {
			if m := r.(map[string]any); m["id"] == second && m["status"] == "queued" {
				return true
			}
		}
		return false
	})
	release()
	for _, id := range []string{first, second} {
		if code, env := trady(t, "clip", "create", "ep1", "--attach", id, "--wait", "20s"); code != 0 {
			t.Errorf("run %s: exit %d, %v", id, code, env)
		}
	}
}

// A run whose worker ended without writing how shows as lost, and an
// attach says it ended without a result.
func TestLostRun(t *testing.T) {
	ctx, src := withRecording(t, 600)
	id, _ := run.NewID()
	if err := run.Make(id); err != nil {
		t.Fatal(err)
	}
	if err := inventory.AddRun(ctx, inventory.Run{ID: id, Kind: "clip create", SourceID: src.ID, Status: "running"}); err != nil {
		t.Fatal(err)
	}
	_, env := trady(t, "status")
	if runs := dataOf(env)["runs"].([]any); runs[0].(map[string]any)["status"] != "lost" {
		t.Errorf("status of a run with no worker: %v", env)
	}
	code, env := trady(t, "clip", "create", "ep1", "--attach", id)
	if c, _, _ := errorOf(env); code != out.ExitNotFound || c != codeRunProcessMissing {
		t.Errorf("attach to a lost run: exit %d, %v", code, env)
	}
}

// A worker that did its work but could not write the result says so as the
// last line of its log, and never that the run ended well, so the attach
// that finds the run lost shows the reason.
func TestResultThatCannotBeKept(t *testing.T) {
	_, src := withRecording(t, 600)
	release := holdRuns(t)
	t.Setenv("TRADY_TEST_WORK", "block")
	id := startHeld(t, src)
	release()
	code, env := trady(t, "clip", "create", "ep1", "--attach", id, "--wait", "20s")
	c, msg, _ := errorOf(env)
	log, _ := dataOf(env)["log"].(string)
	if code != out.ExitNotFound || c != codeRunProcessMissing || !strings.Contains(msg, "could not keep the result") || !strings.Contains(msg, store.DBFile) {
		t.Errorf("attach: exit %d, %s %q; want the reason the result was not kept", code, c, msg)
	}
	if strings.Contains(log, "ended: done") {
		t.Errorf("the log says the run ended well: %q", log)
	}
	if !strings.Contains(log, "\nwrote /clips/held.mp4\n") {
		t.Errorf("the log does not name the file the run wrote: %q", log)
	}
}

// --stop that ends the run but cannot write that says so, and how to go on.
func TestStopThatCannotBeKept(t *testing.T) {
	_, src := withRecording(t, 600)
	holdRuns(t)
	id := startHeld(t, src)
	waitRunning(t, id)
	if err := blockStore(); err != nil {
		t.Fatal(err)
	}
	code, env := trady(t, "clip", "create", "ep1", "--attach", id, "--stop")
	if c, msg, hint := errorOf(env); code != out.ExitError || c != codeWriteFailed || !strings.Contains(msg, "was stopped") ||
		!strings.Contains(hint, "`trady clip create ep1 --attach "+id+"`") {
		t.Errorf("--stop: exit %d, %v", code, env)
	}
	if alive(t, id) {
		t.Error("the run still runs after --stop")
	}
}

// A store that is busy or locked keeps its own code when --stop cannot
// write that the run was stopped, and the hint says what to do next.
func TestStopNotKeptNamesTheStoreFailure(t *testing.T) {
	attach := "trady clip create ep1 --attach ID"
	for _, tc := range []struct {
		err  error
		code string
		exit int
		hint string
	}{
		{fmt.Errorf("x: %w", store.ErrBusy), "STORE_BUSY", 8, "trady status"},
		{fmt.Errorf("x: %w", store.ErrLocked), "STORE_LOCKED", 1, "TRADY_VAULT_PASS"},
		{errors.New("no space left"), "WRITE_FAILED", 1, "disk has space"},
	} {
		e := stopNotKept("ID", attach, tc.err)
		if e.Code != tc.code || e.Exit != tc.exit || !strings.Contains(e.Message, "run ID was stopped") ||
			!strings.Contains(e.Hint, tc.hint) || !strings.Contains(e.Hint, "`"+attach+"`") {
			t.Errorf("%v: %+v, want %s, exit %d", tc.err, e, tc.code, tc.exit)
		}
	}
}

// A run that ended more than 7 days ago goes, log and record, when the
// next run starts; a newer one and a running one stay.
func TestOldRunsAreSwept(t *testing.T) {
	ctx, src := withRecording(t, 600)
	holdRuns(t)
	old := time.Now().Add(-8 * 24 * time.Hour)
	recent := time.Now().Add(-time.Hour)
	ids := map[string]*time.Time{}
	for _, at := range []*time.Time{&old, &recent} {
		id, _ := run.NewID()
		if err := run.Make(id); err != nil {
			t.Fatal(err)
		}
		if err := inventory.AddRun(ctx, inventory.Run{ID: id, Kind: "clip create", SourceID: src.ID, Status: "done", StartedAt: *at, FinishedAt: at}); err != nil {
			t.Fatal(err)
		}
		ids[id] = at
	}
	running := startHeld(t, src)
	for id, at := range ids {
		_, err := inventory.GetRun(ctx, id)
		dir, _ := run.Dir(id)
		_, statErr := os.Stat(dir)
		if gone := isNotFound(err) && os.IsNotExist(statErr); gone != (at == &old) {
			t.Errorf("run that ended %s ago: gone %v", time.Since(*at).Round(time.Hour), gone)
		}
	}
	if !alive(t, running) {
		t.Error("the new run does not run")
	}
}

// While a run of a recording goes, its worker reads and writes the
// recording's records, so no command removes or replaces them: the
// recording, its transcript or its moments, nor adds a moment. Each stops
// with SOURCE_BUSY, a dry run too, and the records stay.
func TestRecordsWaitForTheirRun(t *testing.T) {
	ctx, src := withRecording(t, 600)
	if _, err := inventory.SaveTranscript(ctx, src.ID, "test", "", []inventory.Segment{{StartSec: 1, EndSec: 2, Text: "hello"}}); err != nil {
		t.Fatal(err)
	}
	pickWindow(t, src, 10, 40)
	ms, _ := inventory.ListMoments(ctx, src.ID)
	holdRuns(t)
	startHeld(t, src)
	subs := subtitleFile(t, "ep1.srt", talkSRT)
	for _, args := range [][]string{
		{"source", "remove", "ep1"},
		{"source", "remove", "ep1", "--dry-run"},
		{"transcript", "import", "ep1", "--from", subs},
		{"transcript", "import", "ep1", "--from", subs, "--dry-run"},
		{"transcript", "remove", "ep1"},
		{"moment", "remove", "ep1", shortID(ms[0].ID)},
		{"moment", "remove", "ep1", "--picked"},
		{"moment", "remove", "ep1", "--all"},
		{"moment", "create", "ep1"},
		{"moment", "create", "ep1", "--dry-run"},
		{"moment", "add", "ep1", "--start", "100", "--end", "130"},
		{"moment", "add", "ep1", "--start", "100", "--end", "130", "--dry-run"},
	} {
		code, env := trady(t, args...)
		if c, _, hint := errorOf(env); code != out.ExitConflict || c != codeSourceBusy || !strings.Contains(hint, "trady status") {
			t.Errorf("%v during a run: exit %d, %v", args, code, env)
		}
	}
	if _, err := inventory.GetSource(ctx, src.ID); err != nil {
		t.Errorf("the recording is gone: %v", err)
	}
	if _, err := inventory.GetTranscript(ctx, src.ID); err != nil {
		t.Errorf("the transcript is gone: %v", err)
	}
	if got, _ := inventory.ListMoments(ctx, src.ID); len(got) != 1 || got[0].ID != ms[0].ID {
		t.Errorf("moments %+v, want the one pick", got)
	}
}

// A worker does only a run that is starting: one started again for a run
// that ended, or that another worker took, changes nothing and fails.
func TestWorkerRefusesARunThatIsNotStarting(t *testing.T) {
	ctx, src := withRecording(t, 600)
	for _, status := range []string{"done", "running", "queued"} {
		id, err := run.NewID()
		if err != nil {
			t.Fatal(err)
		}
		if err := run.Make(id); err != nil {
			t.Fatal(err)
		}
		r := inventory.Run{ID: id, Kind: "clip create", SourceID: src.ID, Status: status, Message: "as it was", StartedAt: time.Now().UTC()}
		if err := inventory.AddRun(ctx, r); err != nil {
			t.Fatal(err)
		}
		if code := runWorker(id); code == 0 {
			t.Errorf("%s: the worker went on", status)
		}
		got, err := inventory.GetRun(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if got.Status != status || got.Message != "as it was" || got.PID != 0 {
			t.Errorf("%s: the record changed: %+v", status, got)
		}
	}
}

// A worker that does not start fails the command with RUN_START_FAILED,
// and the message does not blame the run's record, which was written.
func TestRunStartFailureNamesOnlyItsCause(t *testing.T) {
	_, src := withRecording(t, 600)
	old := workerCommand
	workerCommand = func(string) (*exec.Cmd, error) { return nil, errors.New("no worker here") }
	t.Cleanup(func() { workerCommand = old })
	code, env := startClipRun(t, src)
	c, msg, _ := errorOf(env)
	if code != catalog[codeRunStartFailed].Exit || c != codeRunStartFailed || !strings.Contains(msg, "no worker here") || strings.Contains(msg, "could not write") {
		t.Fatalf("exit %d, %v", code, env)
	}
}

// The signal of --stop can end ffmpeg before the worker sees it: the work
// then fails while its context still goes. The record said before the
// signal that the person asked, so the run reads as stopped, its clip says
// so, and no other clip is started.
func TestStoppedRunWhoseProgramEndedFirst(t *testing.T) {
	ctx, src := withRecording(t, 600)
	fakeFFmpegWithLibass(t)
	pickWindow(t, src, 10, 40)
	pickWindow(t, src, 100, 130)
	t.Setenv("FAKE_FAIL_START", "10.000")
	id, err := run.NewID()
	if err == nil {
		err = run.Make(id)
	}
	if err != nil {
		t.Fatal(err)
	}
	flags := map[string]string{"--to": t.TempDir(), "--style": "highlight", "--captions": captionsOff}
	if err := inventory.AddRun(ctx, inventory.Run{ID: id, Kind: "clip create", SourceID: src.ID, Flags: flags, Status: "starting", StartedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	// the stop comes while the first clip is cut
	old := runKinds["clip create"]
	t.Cleanup(func() { runKinds["clip create"] = old })
	kind := old
	kind.work = func(ctx context.Context, src inventory.Source, flags map[string]string, log *runLog) workResult {
		log.w = &cancelAt{mark: "cutting clip 1 of 2", cancel: func() {
			if _, err := inventory.UpdateRun(ctx, id, func(r *inventory.Run) error { r.StopAsked = true; return nil }); err != nil {
				t.Error(err)
			}
		}}
		return old.work(ctx, src, flags, log)
	}
	runKinds["clip create"] = kind
	runWorker(id)
	r, err := inventory.GetRun(ctx, id)
	if err != nil || r.Status != "stopped" || !strings.Contains(string(r.Error), codeRunStopped) {
		t.Errorf("%v, status %s, error %s; want stopped with RUN_STOPPED", err, r.Status, r.Error)
	}
	clips, _ := inventory.ListClips(ctx, src.ID)
	if len(clips) != 1 || clips[0].Note != "the run was stopped before this clip was done" {
		t.Errorf("clips %+v; want the first only, stopped", clips)
	}
}

// --stop writes that it was asked before it sends the signal.
func TestStopIsRecordedBeforeTheSignal(t *testing.T) {
	ctx, src := withRecording(t, 600)
	holdRuns(t)
	id := startHeld(t, src)
	waitRunning(t, id)
	old := stopProcess
	t.Cleanup(func() { stopProcess = old })
	asked := false
	stopProcess = func(pid int, hard bool) error {
		if r, err := inventory.GetRun(ctx, id); err == nil {
			asked = r.StopAsked
		}
		return old(pid, hard)
	}
	if code, env := trady(t, "clip", "create", "ep1", "--attach", id, "--stop"); code != 0 {
		t.Fatalf("exit %d: %v", code, env)
	}
	if !asked {
		t.Error("the signal was sent before the record said the person asked")
	}
}

// cancelledAfter is a context that is cancelled once its Err was read, as
// one whose signal comes right after that look.
type cancelledAfter struct {
	context.Context
	looked bool
}

func (c *cancelledAfter) Done() <-chan struct{} {
	done := make(chan struct{})
	close(done)
	return done
}

func (c *cancelledAfter) Err() error {
	if !c.looked {
		c.looked = true
		return nil
	}
	return context.Canceled
}

// A signal that comes while the worker reads the record counts as a stop,
// whether the record says so or not; without either the run goes on.
func TestStoppedWhenTheSignalComesDuringTheRead(t *testing.T) {
	ctx, src := withRecording(t, 600)
	for _, asked := range []bool{false, true} {
		id, err := run.NewID()
		if err != nil {
			t.Fatal(err)
		}
		if err := inventory.AddRun(ctx, inventory.Run{ID: id, Kind: "clip create", SourceID: src.ID, Status: "running", StopAsked: asked, StartedAt: time.Now().UTC()}); err != nil {
			t.Fatal(err)
		}
		log := &runLog{w: io.Discard, id: id}
		if !log.stopped(&cancelledAfter{Context: ctx}) {
			t.Errorf("asked %v: the signal during the read does not count", asked)
		}
		if got := log.stopped(ctx); got != asked {
			t.Errorf("asked %v, no signal: stopped %v", asked, got)
		}
	}
}
