//go:build unix

package link

import (
	"errors"
	"os/exec"
	"syscall"
)

// tree is yt-dlp with the programs it starts (ffmpeg for the merge, Deno
// for a site's player script). On Unix yt-dlp leads a new process group,
// and kill ends the whole group.
type tree struct{ cmd *exec.Cmd }

func newTree(cmd *exec.Cmd) *tree {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return &tree{cmd: cmd}
}

func (t *tree) started() {}

func (t *tree) release() {}

func (t *tree) kill() error {
	if t.cmd.Process == nil {
		return nil
	}
	if err := syscall.Kill(-t.cmd.Process.Pid, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
		return err
	}
	return nil
}
