//go:build !unix && !windows

package web

import "os/exec"

// detach has nothing to do on a system without sessions or process groups.
func detach(command *exec.Cmd) {}
