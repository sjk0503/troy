//go:build !windows

package clients

import "os/exec"

// batchCommand exists on Windows only; elsewhere no batch file is ever run.
func (s *System) batchCommand(line string) *exec.Cmd {
	return exec.Command(s.comspec(), "/d", "/s", "/c", line)
}

// shortPathName exists on Windows only.
func shortPathName(path string) string { return "" }
