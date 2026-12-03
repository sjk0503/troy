package clients

import (
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

// batchCommand starts cmd.exe with exactly line after its own name, bypassing Go's quoting,
// which follows CommandLineToArgvW and not cmd's rules (see batchCommandLine).
func (s *System) batchCommand(line string) *exec.Cmd {
	comspec := s.comspec()
	cmd := exec.Command(comspec)
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: syscall.EscapeArg(comspec) + " " + line}
	return cmd
}

// shortPathName is the 8.3 short name Windows has for an existing path, or "" when it has none
// (8.3 names switched off on the volume, or the path is not there).
func shortPathName(path string) string {
	long, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return ""
	}
	buffer := make([]uint16, 1024)
	n, err := windows.GetShortPathName(long, &buffer[0], uint32(len(buffer)))
	if err != nil || n == 0 || int(n) > len(buffer) {
		return ""
	}
	short := windows.UTF16ToString(buffer[:n])
	if short == path {
		return ""
	}
	return short
}
