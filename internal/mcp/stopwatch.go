package mcp

// Stopwatch measures how long a call took, for the usage log. Started with StartStopwatch.
type Stopwatch struct {
	started int64
}

// StartStopwatch starts measuring now.
func StartStopwatch() Stopwatch { return Stopwatch{started: clockTicks()} }

// Micros is the time since the stopwatch started, in whole microseconds.
func (s Stopwatch) Micros() int {
	return ticksToMicros(clockTicks() - s.started)
}
