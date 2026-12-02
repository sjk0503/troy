package usage

import "golang.org/x/sys/unix"

// processLookup asks sysctl (kern.proc.pid), as the Swift version does.
func processLookup() func(int32) *ProcessFacts {
	return darwinFacts
}

func darwinFacts(pid int32) *ProcessFacts {
	info, err := unix.SysctlKinfoProc("kern.proc.pid", int(pid))
	if err != nil || info == nil {
		return nil
	}
	comm := info.Proc.P_comm[:]
	for index, b := range comm {
		if b == 0 {
			comm = comm[:index]
			break
		}
	}
	return &ProcessFacts{
		Parent:       info.Eproc.Ppid,
		Name:         string(comm),
		StartSeconds: int64(info.Proc.P_starttime.Sec),
	}
}
