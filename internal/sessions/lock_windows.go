//go:build windows

package sessions

import (
	"errors"
	"os"

	"golang.org/x/sys/windows"
)

const lockSupported = true

// The locked byte lies far beyond the content, so the lock never covers a byte anyone reads and
// the file stays readable by every process. Windows allows locking bytes past the end of a file.
const (
	lockOffsetHigh = 0x40000000 // byte offset 1<<62
	lockLength     = 1
)

func lockExclusive(file *os.File) error {
	return lockRange(file, windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY)
}

func lockShared(file *os.File) error {
	return lockRange(file, windows.LOCKFILE_FAIL_IMMEDIATELY)
}

func lockRange(file *os.File, flags uint32) error {
	overlapped := windows.Overlapped{Offset: 0, OffsetHigh: lockOffsetHigh}
	err := windows.LockFileEx(windows.Handle(file.Fd()), flags, 0, lockLength, 0, &overlapped)
	if errors.Is(err, windows.ERROR_LOCK_VIOLATION) || errors.Is(err, windows.ERROR_IO_PENDING) {
		return errBusy
	}
	return err
}

func unlock(file *os.File) error {
	overlapped := windows.Overlapped{Offset: 0, OffsetHigh: lockOffsetHigh}
	return windows.UnlockFileEx(windows.Handle(file.Fd()), 0, lockLength, 0, &overlapped)
}
