//go:build linux

package core

import (
	"errors"

	"golang.org/x/sys/unix"
)

// renameExclusive gives the file at from the name to, unless something has that name:
// renameat2 with RENAME_NOREPLACE.
func renameExclusive(from, to string) error {
	err := unix.Renameat2(unix.AT_FDCWD, from, unix.AT_FDCWD, to, unix.RENAME_NOREPLACE)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, unix.EEXIST):
		return errNameTaken
	case errors.Is(err, unix.ENOSYS), errors.Is(err, unix.EINVAL), errors.Is(err, unix.ENOTSUP):
		// An old kernel, or a file system that does not know the flag.
		return errNoExclusiveRename
	}
	return err
}
