package run

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sgnd/trady/internal/lockfile"
)

// TestMain lets this test binary stand in for a worker and for a program
// the worker starts (ffmpeg, say), so the tests start real processes.
func TestMain(m *testing.M) {
	switch os.Getenv("RUN_TEST_ROLE") {
	case "worker":
		os.Exit(fakeWorker())
	case "child":
		os.Exit(fakeChild())
	}
	os.Exit(m.Run())
}

// fakeWorker holds its run, starts a child, says both are up, and waits to
// be stopped.
func fakeWorker() int {
	release, err := Hold(os.Getenv("RUN_TEST_ID"))
	if err != nil {
		fmt.Println("hold:", err)
		return 1
	}
	defer release()
	if err := TieChildren(); err != nil {
		fmt.Println("tie:", err)
		return 1
	}
	child := exec.Command(os.Args[0], "-test.run=^$")
	child.Env = append(os.Environ(), "RUN_TEST_ROLE=child")
	child.Stdout = os.Stdout
	if err := child.Start(); err != nil {
		fmt.Println("child:", err)
		return 1
	}
	fmt.Println("worker up")
	time.Sleep(time.Minute)
	return 0
}

// fakeChild holds a lock while it lives, so the test sees when it ends.
func fakeChild() int {
	unlock, ok, err := lockfile.TryLock(os.Getenv("RUN_TEST_CHILD_LOCK"))
	if err != nil || !ok {
		fmt.Println("child lock:", ok, err)
		return 1
	}
	defer unlock()
	fmt.Println("child up")
	time.Sleep(time.Minute)
	return 0
}

// waitFor polls cond for up to 10 seconds.
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatalf("waited 10 s: %s", what)
}

// A started worker is alive while it holds its run, its run cannot be
// removed then, and Stop ends it together with the program it started.
// Then the run is not alive, and Remove takes its folder.
//
// The test reaps the worker itself, and only after its last Stop: until
// then the worker's process ID, and so its process group, cannot pass to
// another process, so no signal of this test reaches a process that is not
// its own. A Stop of a process that is gone is not tried for that reason.
func TestStartAliveStop(t *testing.T) {
	id := newRun(t)
	childLock := filepath.Join(t.TempDir(), "child.lock")
	cmd := exec.Command(os.Args[0], "-test.run=^$")
	cmd.Env = append(os.Environ(), "RUN_TEST_ROLE=worker", "RUN_TEST_ID="+id, "RUN_TEST_CHILD_LOCK="+childLock)
	p, err := Start(id, cmd)
	if err != nil {
		t.Fatal(err)
	}
	reaped := false
	t.Cleanup(func() {
		if !reaped {
			_ = Stop(p.Pid, true)
			_, _ = p.Wait()
		}
	})

	waitFor(t, "the worker and its child say they are up", func() bool {
		text, _, _ := Read(id, 0, true)
		return strings.Contains(text, "worker up") && strings.Contains(text, "child up")
	})
	if alive, err := Alive(id); err != nil || !alive {
		t.Fatalf("Alive of a running worker: %v %v", alive, err)
	}
	if err := Remove(id); !errors.Is(err, ErrAlive) {
		t.Fatalf("Remove of a running run: %v, want ErrAlive", err)
	}
	if err := Stop(p.Pid, false); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the worker ends", func() bool { alive, _ := Alive(id); return !alive })
	// After Wait returns, even with an error, the process ID may belong to
	// another process: the cleanup must not signal it.
	_, err = p.Wait()
	reaped = true
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the child ends with its worker", func() bool {
		unlock, ok, _ := lockfile.TryLock(childLock)
		if ok {
			unlock()
		}
		return ok
	})
	if err := Remove(id); err != nil {
		t.Fatalf("Remove after the stop: %v", err)
	}
}

// Only one heavy run works at a time: a second waits until the first is
// done.
func TestHeavyIsOneAtATime(t *testing.T) {
	t.Setenv("TRADY_HOME", t.TempDir())
	if HeavyBusy() {
		t.Fatal("busy before any run")
	}
	release, err := WaitHeavy(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if !HeavyBusy() {
		t.Fatal("not busy while one run holds it")
	}
	got := make(chan error, 1)
	go func() {
		r, err := WaitHeavy(t.Context())
		if err == nil {
			r()
		}
		got <- err
	}()
	select {
	case err := <-got:
		t.Fatalf("a second heavy run did not wait: %v", err)
	case <-time.After(200 * time.Millisecond):
	}
	release()
	if err := <-got; err != nil {
		t.Fatal(err)
	}
}
