package clients

import (
	"os/exec"
	"syscall"
)

// batchCommand starts cmd.exe with exactly line after its own name, bypassing Go's quoting,
// which follows CommandLineToArgvW and not cmd's rules (see batchCommandLine).
func (s *System) batchCommand(line string) *exec.Cmd {
	comspec := s.comspec()
	cmd := exec.Command(comspec)
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: syscall.EscapeArg(comspec) + " " + line}
	return cmd
}
