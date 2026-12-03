//go:build !windows

package mcp

import "os/exec"

// withoutWindow does nothing here: only Windows opens a window for a program that has no
// console.
func withoutWindow(command *exec.Cmd) {}

// processGroup is used on Windows only, where a program is ended with the programs it started
// (see repository_windows.go). Here the program is asked to stop with a signal.
type processGroup struct{}

func contain(command *exec.Cmd) *processGroup { return nil }

func (g *processGroup) kill() error { return nil }

func (g *processGroup) close() {}
