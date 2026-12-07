//go:build !windows

package cli

import (
	"os"
	"os/exec"
	"syscall"
)

func interruptSignals() []os.Signal { return []os.Signal{os.Interrupt, syscall.SIGTERM} }

// detach makes the command a session of its own, so it outlives the terminal or the launcher
// that started it. Its output goes nowhere.
func detach(command *exec.Cmd) {
	command.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}

// StartedByDoubleClick is a Windows matter: there a program opened from the file explorer
// gets a console window of its own.
func StartedByDoubleClick() bool { return false }

// freeConsole is a Windows matter.
func freeConsole() {}
