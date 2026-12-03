package usage

import (
	"os"
	"runtime"
	"strconv"
	"strings"
)

// MARK: Identity of this process

// launchers are the shells and launchers that sit between a client and the process it starts.
var launchers = map[string]bool{
	"sh": true, "bash": true, "zsh": true, "dash": true, "fish": true, "ksh": true, "mksh": true, "tcsh": true,
	"csh": true, "env": true, "nohup": true, "nice": true, "timeout": true, "gtimeout": true, "time": true,
	"script": true, "caffeinate": true, "login": true, "exec": true, "xargs": true, "lockf": true,
}

// windowsLaunchers are launchers on Windows besides the list above. Names there are compared
// without case and without the ".exe" suffix.
var windowsLaunchers = map[string]bool{
	"cmd": true, "powershell": true, "pwsh": true, "conhost": true, "wsl": true, "bash": true, "sh": true, "env": true,
}

// ProcessFacts is what the system says about one process.
type ProcessFacts struct {
	Parent int32
	Name   string
	// StartSeconds: when the process started. Seconds since 1970 on macOS and Windows; on Linux
	// seconds since boot when Boot is set (see host_linux.go).
	StartSeconds int64
	// Boot names the boot StartSeconds counts from, on Linux only; empty elsewhere. Then the
	// host is written "pid@<Boot>+<StartSeconds>".
	Boot string
}

// startText is the text after "@" in a host value.
func (facts *ProcessFacts) startText() string {
	seconds := strconv.FormatInt(facts.StartSeconds, 10)
	if facts.Boot != "" {
		return facts.Boot + "+" + seconds
	}
	return seconds
}

// HostProcess is the client process that started this one: the nearest ancestor that is not a
// shell, as "pid@startSeconds". Empty when it cannot tell, or when only shells lie between this
// process and the first process of the system.
//
// A best effort. It matches a hook run with the server of the same client only when the
// client starts both directly or through a shell, which is the form `troy guide --hook`
// prints. A hook wrapped in a script (Python, Node) reports the wrapper instead.
func HostProcess() string {
	return hostOf(int32(os.Getpid()), int32(os.Getppid()), processLookup(), runtime.GOOS == "windows")
}

// hostOf starts the walk at the parent of the process self. On Windows the parent pid the
// system keeps (what os.Getppid returns) can belong to a newer process that took the pid of an
// exited parent, so there the first step goes through the lookup of self, which accepts a
// parent only when it started before its child. Elsewhere the parent pid is always current.
func hostOf(self, parent int32, lookup func(int32) *ProcessFacts, windows bool) string {
	if windows {
		facts := lookup(self)
		if facts == nil {
			return ""
		}
		parent = facts.Parent
	}
	return host(parent, lookup)
}

// host is the walk behind HostProcess, with the lookup passed in so it can be tested without
// real processes.
func host(pid int32, lookup func(int32) *ProcessFacts) string {
	current := pid
	// A cap in case a process table changes under the walk and forms a loop.
	for range 32 {
		if current <= 1 {
			return ""
		}
		facts := lookup(current)
		if facts == nil {
			return ""
		}
		if !isLauncher(facts.Name) {
			return strconv.FormatInt(int64(current), 10) + "@" + facts.startText()
		}
		current = facts.Parent
	}
	return ""
}

// isLauncher reports whether a process of this name is a shell or launcher on this system.
func isLauncher(name string) bool { return isLauncherOn(name, runtime.GOOS == "windows") }

func isLauncherOn(name string, windows bool) bool {
	// A login shell is listed as "-zsh".
	name = strings.ToLower(name)
	name = strings.TrimPrefix(name, "-")
	if windows {
		name = strings.TrimSuffix(name, ".exe")
		if windowsLaunchers[name] {
			return true
		}
	}
	return launchers[name]
}

// processFacts looks up one process on this system; nil when it cannot.
func processFacts(pid int32) *ProcessFacts { return processLookup()(pid) }

// windowsEntry is one process of a Windows process snapshot.
type windowsEntry struct {
	parent int32
	name   string
}

// windowsFacts builds the facts of pid from a process snapshot and a start-time lookup (in
// 100-nanosecond intervals since 1601, as Windows keeps them). Windows keeps the parent pid of a
// process after the parent exits, and pids are reused, so the parent is accepted only when it
// started no later than the child; otherwise the walk ends here (Parent 0). Pure, so it is tested
// on every system.
func windowsFacts(pid int32, table map[int32]windowsEntry, start func(int32) (int64, bool)) *ProcessFacts {
	entry, ok := table[pid]
	if !ok {
		return nil
	}
	childStart, ok := start(pid)
	if !ok {
		return nil
	}
	parent := entry.parent
	if _, known := table[parent]; !known {
		parent = 0
	} else if parentStart, ok := start(parent); !ok || parentStart > childStart {
		parent = 0
	}
	// 100-nanosecond intervals from 1601-01-01 to 1970-01-01.
	const epochDelta = 116_444_736_000_000_000
	return &ProcessFacts{Parent: parent, Name: entry.name, StartSeconds: (childStart - epochDelta) / 10_000_000}
}
