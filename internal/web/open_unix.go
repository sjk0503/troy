//go:build unix

package web

import (
	"os/exec"
	"syscall"
)

// detach gives the command a session of its own: it is no longer part of the terminal's
// foreground group, so Ctrl+C there does not reach it.
func detach(command *exec.Cmd) {
	command.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}
