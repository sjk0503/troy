package usage

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

// processLookup reads /proc.
//
// The start of a process is field 22 of /proc/<pid>/stat, in clock ticks since boot, a number
// the kernel keeps fixed for the life of the process. It is NOT turned into seconds since 1970
// with the btime line of /proc/stat: the kernel computes btime from the wall clock each time it
// is read, so a step of the clock (date -s, an NTP step, a virtual machine or WSL guest whose
// clock is set after a pause) would give a running process another start, and one client two
// host values. The host is "pid@<boot>+<seconds since boot>", where boot is the first 8 hex
// digits of /proc/sys/kernel/random/boot_id (the seconds alone would repeat across boots). Only
// when boot_id cannot be read does it fall back to btime and whole seconds since 1970.
func processLookup() func(int32) *ProcessFacts {
	return linuxFacts
}

func linuxFacts(pid int32) *ProcessFacts {
	folder := "/proc/" + strconv.FormatInt(int64(pid), 10)
	data, err := os.ReadFile(folder + "/stat")
	if err != nil {
		return nil
	}
	parent, comm, ticks, ok := parseProcStat(string(data))
	if !ok {
		return nil
	}
	exe, _ := os.Readlink(folder + "/exe")
	facts, ok := linuxProcessFacts(parent, comm, exe, ticks, clockTicks(), bootID(), bootSeconds)
	if !ok {
		return nil
	}
	return facts
}

// linuxProcessFacts builds the facts of one process from what /proc says. Pure, so it is
// tested without real processes.
//
// The name is the command name (comm), except that a process whose executable is a shell or
// launcher is named after it: Linux sets comm to the file that was run, which for a script
// started through its "#!" line is the script, while macOS names the process after the
// interpreter. exe is the target of /proc/<pid>/exe, empty when it cannot be read.
func linuxProcessFacts(parent int32, comm, exe string, ticks, hertz int64, boot string, btime func() (int64, bool)) (*ProcessFacts, bool) {
	name := comm
	if exe != "" {
		base := filepath.Base(strings.TrimSuffix(exe, " (deleted)"))
		if !isLauncherOn(comm, false) && isLauncherOn(base, false) {
			name = base
		}
	}
	if hertz <= 0 {
		hertz = 100
	}
	if boot != "" {
		return &ProcessFacts{Parent: parent, Name: name, StartSeconds: ticks / hertz, Boot: boot}, true
	}
	seconds, ok := btime()
	if !ok {
		return nil, false
	}
	return &ProcessFacts{Parent: parent, Name: name, StartSeconds: seconds + ticks/hertz}, true
}

// bootID is the first 8 hex digits of this boot's id, read once; empty when it cannot be read.
var bootID = sync.OnceValue(func() string {
	data, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil {
		return ""
	}
	return parseBootID(string(data))
})

// parseBootID returns the first 8 hex digits of a boot_id text, or "" when it does not start
// with 8 of them.
func parseBootID(text string) string {
	text = strings.TrimSpace(text)
	if len(text) < 8 {
		return ""
	}
	for _, c := range text[:8] {
		if !('0' <= c && c <= '9' || 'a' <= c && c <= 'f') {
			return ""
		}
	}
	return text[:8]
}

// parseProcStat reads the parent pid, the command name and the start time in clock ticks from
// the text of /proc/<pid>/stat. The name sits in parentheses and may itself hold spaces and
// parentheses, so it ends at the LAST ")".
func parseProcStat(stat string) (parent int32, name string, startTicks int64, ok bool) {
	open := strings.IndexByte(stat, '(')
	end := strings.LastIndexByte(stat, ')')
	if open < 0 || end < open {
		return 0, "", 0, false
	}
	name = stat[open+1 : end]
	// After the name: state (field 3), ppid (4), ... starttime (22).
	fields := strings.Fields(stat[end+1:])
	if len(fields) < 20 {
		return 0, "", 0, false
	}
	ppid, err := strconv.ParseInt(fields[1], 10, 32)
	if err != nil {
		return 0, "", 0, false
	}
	start, err := strconv.ParseInt(fields[19], 10, 64)
	if err != nil {
		return 0, "", 0, false
	}
	return int32(ppid), name, start, true
}

var bootOnce = sync.OnceValues(func() (int64, bool) {
	data, err := os.ReadFile("/proc/stat")
	if err != nil {
		return 0, false
	}
	return parseBootTime(string(data))
})

func bootSeconds() (int64, bool) { return bootOnce() }

// parseBootTime finds the "btime" line of /proc/stat: the boot time in seconds since 1970.
func parseBootTime(stat string) (int64, bool) {
	for line := range strings.SplitSeq(stat, "\n") {
		if rest, found := strings.CutPrefix(line, "btime "); found {
			seconds, err := strconv.ParseInt(strings.TrimSpace(rest), 10, 64)
			return seconds, err == nil
		}
	}
	return 0, false
}

// clockTicks is the kernel's USER_HZ, read from the auxiliary vector (AT_CLKTCK) without cgo;
// 100, the value on every common Linux system, when it cannot be read.
var clockTicks = sync.OnceValue(func() int64 {
	data, err := os.ReadFile("/proc/self/auxv")
	if err != nil {
		return 100
	}
	if ticks := parseAuxvClockTicks(data, strconv.IntSize/8); ticks > 0 {
		return ticks
	}
	return 100
})

// parseAuxvClockTicks returns the AT_CLKTCK (17) value of an auxiliary vector of native-endian
// words of the given size, or 0.
func parseAuxvClockTicks(auxv []byte, word int) int64 {
	const atClockTicks = 17
	order := binary.NativeEndian
	reader := bytes.NewReader(auxv)
	for reader.Len() >= 2*word {
		var key, value uint64
		if word == 8 {
			_ = binary.Read(reader, order, &key)
			_ = binary.Read(reader, order, &value)
		} else {
			var k, v uint32
			_ = binary.Read(reader, order, &k)
			_ = binary.Read(reader, order, &v)
			key, value = uint64(k), uint64(v)
		}
		if key == 0 {
			return 0
		}
		if key == atClockTicks {
			return int64(value)
		}
	}
	return 0
}
