package usage

import (
	"bytes"
	"encoding/binary"
	"os"
	"strconv"
	"strings"
	"sync"
)

// processLookup reads /proc. The start time is the system's boot time (btime in /proc/stat)
// plus the process's start in clock ticks after boot (field 22 of /proc/<pid>/stat), in whole
// seconds since 1970, like the macOS p_starttime.
func processLookup() func(int32) *ProcessFacts {
	return linuxFacts
}

func linuxFacts(pid int32) *ProcessFacts {
	data, err := os.ReadFile("/proc/" + strconv.FormatInt(int64(pid), 10) + "/stat")
	if err != nil {
		return nil
	}
	parent, name, ticks, ok := parseProcStat(string(data))
	if !ok {
		return nil
	}
	boot, ok := bootSeconds()
	if !ok {
		return nil
	}
	return &ProcessFacts{Parent: parent, Name: name, StartSeconds: boot + ticks/clockTicks()}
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
