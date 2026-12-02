package usage

import (
	"runtime"
	"testing"
)

func TestParseProcStat(t *testing.T) {
	fields := " S 42 1 1 0 -1 4194560 100 0 0 0 1 2 0 0 20 0 1 0 98765 1000 100"
	// The name runs to the last ")": it may hold spaces and parentheses itself.
	parent, name, ticks, ok := parseProcStat("1234 (a b) c)" + fields)
	if !ok || parent != 42 || name != "a b) c" || ticks != 98765 {
		t.Errorf("parseProcStat = %d %q %d %v", parent, name, ticks, ok)
	}
	if _, _, _, ok := parseProcStat("1234 (short) S 1"); ok {
		t.Error("a short line parsed")
	}
	if seconds, ok := parseBootTime("cpu 1 2 3\nbtime 1700000000\nprocesses 5\n"); !ok || seconds != 1700000000 {
		t.Errorf("btime = %d %v", seconds, ok)
	}
	auxv := []byte{}
	put := func(v uint64) {
		for i := range 8 {
			auxv = append(auxv, byte(v>>(8*i)))
		}
	}
	put(6)
	put(4096)
	put(17)
	put(250)
	put(0)
	put(0)
	if runtime.GOARCH == "amd64" || runtime.GOARCH == "arm64" {
		if ticks := parseAuxvClockTicks(auxv, 8); ticks != 250 {
			t.Errorf("AT_CLKTCK = %d", ticks)
		}
	}
}
