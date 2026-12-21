//go:build windows

package run

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// start starts the worker detached from the console in a new process
// group, and out of the job of this process when that job allows it, so
// closing the terminal does not end it.
func start(cmd *exec.Cmd) error {
	const flags = windows.DETACHED_PROCESS | windows.CREATE_NEW_PROCESS_GROUP
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: flags | windows.CREATE_BREAKAWAY_FROM_JOB, HideWindow: true}
	again := *cmd // a Cmd starts once, so a second try needs a fresh one
	err := cmd.Start()
	if errors.Is(err, windows.ERROR_ACCESS_DENIED) { // the job allows no breakaway
		again.SysProcAttr = &syscall.SysProcAttr{CreationFlags: flags, HideWindow: true}
		*cmd = again
		err = cmd.Start()
	}
	return err
}

// stop ends the worker at once. Windows has no request to end a process
// without a window; the worker's job object (TieChildren) ends ffmpeg and
// whisper-cli with it.
func stop(pid int, _ bool) error {
	p, err := os.FindProcess(pid)
	if err != nil {
		return nil // gone already
	}
	defer p.Release()
	if err := p.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
		return err
	}
	return nil
}

// TieChildren puts the worker in a job object that ends every process in
// it when the worker ends, so ffmpeg and whisper-cli stop with a stopped
// run. The handle stays open for the life of the worker on purpose.
func TieChildren() error {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return err
	}
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{
		BasicLimitInformation: windows.JOBOBJECT_BASIC_LIMIT_INFORMATION{LimitFlags: windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE},
	}
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
		windows.CloseHandle(job)
		return err
	}
	if err := windows.AssignProcessToJobObject(job, windows.CurrentProcess()); err != nil {
		windows.CloseHandle(job)
		return err
	}
	return nil
}
