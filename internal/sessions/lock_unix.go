//go:build unix

package sessions

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

// flock, not fcntl locks: fcntl locks belong to the process, so two files of one process never
// conflict and closing any descriptor of the file drops them. flock locks belong to the open
// file, so a probe from the holding process sees the lock like any other.
const lockSupported = true

func lockExclusive(file *os.File) error { return flock(file, unix.LOCK_EX|unix.LOCK_NB) }

func lockShared(file *os.File) error { return flock(file, unix.LOCK_SH|unix.LOCK_NB) }

func unlock(file *os.File) error { return flock(file, unix.LOCK_UN) }

func flock(file *os.File, how int) error {
	conn, err := file.SyscallConn()
	if err != nil {
		return err
	}
	var lockErr error
	err = conn.Control(func(fd uintptr) {
		for {
			lockErr = unix.Flock(int(fd), how)
			if !errors.Is(lockErr, unix.EINTR) {
				return
			}
		}
	})
	if err != nil {
		return err
	}
	if errors.Is(lockErr, unix.EWOULDBLOCK) || errors.Is(lockErr, unix.EAGAIN) {
		return errBusy
	}
	return lockErr
}
