//go:build unix

package run

import (
	"errors"
	"os/exec"
	"syscall"
)

// start makes the worker the leader of a new session: no terminal, and its
// process group ID is its process ID, so Stop reaches ffmpeg and
// whisper-cli too.
func start(cmd *exec.Cmd) error {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return cmd.Start()
}

// kill sends a signal; tests replace it, so no signal of a test reaches a
// process.
var kill = syscall.Kill

func stop(pid int, hard bool) error {
	sig := syscall.SIGTERM
	if hard {
		sig = syscall.SIGKILL
	}
	if err := kill(-pid, sig); err != nil && !errors.Is(err, syscall.ESRCH) {
		return err
	}
	return nil
}

// TieChildren is for Windows; on Unix the process group does that job.
func TieChildren() error { return nil }
