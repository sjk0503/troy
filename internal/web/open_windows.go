//go:build windows

package web

import (
	"os/exec"
	"syscall"
)

// detach gives the command a process group of its own, so Ctrl+C in the console Troy runs in
// is not sent to it.
func detach(command *exec.Cmd) {
	command.SysProcAttr = &syscall.SysProcAttr{CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP}
}
