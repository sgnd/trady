package run

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
)

// Start starts the worker cmd of run id so that it outlives this process:
// in its own session (Unix) or its own process group without a console
// (Windows), with no input, and its output appended to the run's log. The
// worker runs in trady's home folder, so it keeps no other folder in use.
func Start(id string, cmd *exec.Cmd) (*os.Process, error) {
	dir, err := Dir(id)
	if err != nil {
		return nil, err
	}
	log, err := os.OpenFile(filepath.Join(dir, LogFile), os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, err
	}
	defer log.Close()
	cmd.Stdin, cmd.Stdout, cmd.Stderr = nil, log, log
	cmd.Dir = filepath.Dir(filepath.Dir(dir))
	if err := start(cmd); err != nil {
		return nil, err
	}
	return cmd.Process, nil
}

// Stop ends the worker with process ID pid and the programs it started:
// a request to end on Unix (SIGTERM to its process group; hard sends
// SIGKILL), the end at once on Windows. A process that is gone already is
// no error. The caller proves first that pid is the run's worker (Alive).
// Process ID 1 is never a worker, and on Unix its group, -1, would be
// every process of the user: Stop refuses it.
func Stop(pid int, hard bool) error {
	if pid <= 0 {
		return os.ErrProcessDone
	}
	if pid == 1 {
		return errors.New("run: process ID 1 is not a worker; trady does not stop it")
	}
	return stop(pid, hard)
}
