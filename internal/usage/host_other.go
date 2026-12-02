//go:build !darwin && !linux && !windows

package usage

// processLookup knows no process on this system: the host is always empty.
func processLookup() func(int32) *ProcessFacts {
	return func(int32) *ProcessFacts { return nil }
}
