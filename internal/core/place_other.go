//go:build !darwin && !linux && !windows

package core

// renameExclusive: this system has no rename that fails when the name is taken; the name is
// claimed with an empty file instead (see place).
func renameExclusive(from, to string) error { return errNoExclusiveRename }
