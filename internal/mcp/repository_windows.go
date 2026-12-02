//go:build windows

package mcp

import (
	"os/exec"
	"syscall"
)

// withoutWindow keeps a program from opening a console window of its own. A server that an
// app started has no console to share, and without this every question to git would flash
// one on the screen.
func withoutWindow(command *exec.Cmd) {
	const createNoWindow = 0x08000000
	command.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
}
