package usage

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// processLookup takes one process snapshot (parent pid and executable name of every process)
// for the whole walk, and asks GetProcessTimes for start times.
func processLookup() func(int32) *ProcessFacts {
	table := snapshotProcesses()
	return func(pid int32) *ProcessFacts {
		if table == nil {
			return nil
		}
		return windowsFacts(pid, table, processStart)
	}
}

func snapshotProcesses() map[int32]windowsEntry {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil
	}
	defer windows.CloseHandle(snapshot)
	table := map[int32]windowsEntry{}
	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	for err = windows.Process32First(snapshot, &entry); err == nil; err = windows.Process32Next(snapshot, &entry) {
		table[int32(entry.ProcessID)] = windowsEntry{
			parent: int32(entry.ParentProcessID),
			name:   windows.UTF16ToString(entry.ExeFile[:]),
		}
	}
	return table
}

// processStart is the creation time of a process in 100-nanosecond intervals since 1601.
func processStart(pid int32) (int64, bool) {
	handle, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return 0, false
	}
	defer windows.CloseHandle(handle)
	var creation, exit, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(handle, &creation, &exit, &kernel, &user); err != nil {
		return 0, false
	}
	return int64(creation.HighDateTime)<<32 | int64(creation.LowDateTime), true
}
