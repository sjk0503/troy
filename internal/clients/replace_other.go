//go:build !darwin && !linux && !windows

package clients

import (
	"errors"
	"os"
)

// Elsewhere there is no exchange in one step: the non-strict path compares and then renames,
// and the strict path writes nothing.

var errNoExchange = errors.New("no atomic exchange on this system")

func (diskFS) exchange(file, spare string, strict bool) error {
	return &opError{kind: opUnsupported, err: errNoExchange}
}

func (diskFS) moveNew(spare, file string) error {
	return &opError{kind: opUnsupported, err: errNoExchange}
}

func (diskFS) newSpare(spare string, data []byte, like string) (bool, error) {
	if err := writeExclusive(spare, data, 0o600); err != nil {
		return false, err
	}
	if like != "" {
		if info, err := os.Stat(like); err == nil {
			_ = os.Chmod(spare, info.Mode().Perm())
		}
		return false, nil
	}
	return true, nil
}

func retryTransient(step func() error) error { return step() }

func beforeRemoval(path string) {}
