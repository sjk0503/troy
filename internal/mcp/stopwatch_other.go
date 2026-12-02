//go:build !windows

package mcp

import "time"

// The monotonic clock of the runtime, which counts nanoseconds here.
var processStart = time.Now()

func clockTicks() int64 { return int64(time.Since(processStart)) }

func ticksToMicros(ticks int64) int { return int(ticks / int64(time.Microsecond)) }
