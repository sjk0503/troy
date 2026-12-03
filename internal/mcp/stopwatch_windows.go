//go:build windows

package mcp

import (
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// On Windows the runtime's clock reads the interrupt time, which moves once per timer tick
// (15.6 ms unless a program asked for more), so a call that takes less than a tick would be
// logged as 0 microseconds. The performance counter measures below a microsecond.
var (
	kernel32         = windows.NewLazySystemDLL("kernel32.dll")
	performanceCount = kernel32.NewProc("QueryPerformanceCounter")
	performanceRate  = kernel32.NewProc("QueryPerformanceFrequency")
	ticksPerSecond   = frequency()
	processStart     = time.Now()
)

func frequency() int64 {
	var rate int64
	if performanceRate.Find() != nil {
		return 0
	}
	if ok, _, _ := performanceRate.Call(uintptr(unsafe.Pointer(&rate))); ok == 0 {
		return 0
	}
	return rate
}

// clockTicks is the performance counter, or nanoseconds of the runtime's clock where the
// counter cannot be read.
func clockTicks() int64 {
	if ticksPerSecond > 0 {
		var count int64
		if ok, _, _ := performanceCount.Call(uintptr(unsafe.Pointer(&count))); ok != 0 {
			return count
		}
	}
	return int64(time.Since(processStart))
}

func ticksToMicros(ticks int64) int {
	if ticksPerSecond > 0 {
		// Whole seconds first, so that the product cannot overflow.
		seconds, rest := ticks/ticksPerSecond, ticks%ticksPerSecond
		return int(seconds*1_000_000 + rest*1_000_000/ticksPerSecond)
	}
	return int(ticks / int64(time.Microsecond))
}
