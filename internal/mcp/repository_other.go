//go:build !windows

package mcp

import "os/exec"

// withoutWindow does nothing here: only Windows opens a window for a program that has no
// console.
func withoutWindow(command *exec.Cmd) {}
