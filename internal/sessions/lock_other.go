//go:build !unix && !windows

package sessions

import (
	"errors"
	"os"
)

// No file locks here: the registry knows nothing (Open and OpenFolder give an empty registry).
const lockSupported = false

var errNoLocks = errors.New("file locks are not supported on this system")

func lockExclusive(*os.File) error { return errNoLocks }

func lockShared(*os.File) error { return errNoLocks }

func unlock(*os.File) error { return errNoLocks }
