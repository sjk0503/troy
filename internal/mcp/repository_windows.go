//go:build windows

package mcp

import (
	"os/exec"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// withoutWindow keeps a program from opening a console window of its own. A server that an
// app started has no console to share, and without this every question to git would flash
// one on the screen.
func withoutWindow(command *exec.Cmd) {
	const createNoWindow = 0x08000000
	command.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
}

// processGroup is a job object that holds a started program and every program it starts.
// Git for Windows puts a launcher first on PATH (`cmd\git.exe`) that runs the real git as a
// child and waits for it; ending the launcher alone would leave that git running. A nil
// group holds nothing.
type processGroup struct {
	job windows.Handle
}

// contain puts a program that was just started into a job object that ends every process in
// it when the job is closed. nil when the system refuses (the program then runs as before,
// and only it is killed at the time limit). A child the program starts before it is in the
// job stays outside it; the launcher takes far longer than this to start git.
func contain(command *exec.Cmd) *processGroup {
	if command.Process == nil {
		return nil
	}
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return nil
	}
	var limits windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits))); err != nil {
		_ = windows.CloseHandle(job)
		return nil
	}
	process, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(command.Process.Pid))
	if err != nil {
		_ = windows.CloseHandle(job)
		return nil
	}
	defer windows.CloseHandle(process)
	if err := windows.AssignProcessToJobObject(job, process); err != nil {
		_ = windows.CloseHandle(job)
		return nil
	}
	return &processGroup{job: job}
}

// kill ends every process in the group.
func (g *processGroup) kill() error {
	return windows.TerminateJobObject(g.job, 1)
}

// close lets go of the group; what is still running in it ends.
func (g *processGroup) close() {
	if g != nil {
		_ = windows.CloseHandle(g.job)
	}
}
