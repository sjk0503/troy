//go:build darwin

package core

import (
	"errors"

	"golang.org/x/sys/unix"
)

// renameExclusive gives the file at from the name to, unless something has that name:
// renamex_np with RENAME_EXCL, as the Swift version did.
func renameExclusive(from, to string) error {
	err := unix.RenamexNp(from, to, unix.RENAME_EXCL)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, unix.EEXIST):
		return errNameTaken
	case errors.Is(err, unix.ENOTSUP):
		return errNoExclusiveRename
	}
	return err
}
