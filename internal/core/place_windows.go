//go:build windows

package core

import (
	"errors"

	"golang.org/x/sys/windows"
)

// renameExclusive gives the file at from the name to, unless something has that name:
// MoveFileEx without MOVEFILE_REPLACE_EXISTING.
func renameExclusive(from, to string) error {
	source, err := windows.UTF16PtrFromString(from)
	if err != nil {
		return err
	}
	destination, err := windows.UTF16PtrFromString(to)
	if err != nil {
		return err
	}
	err = windows.MoveFileEx(source, destination, 0)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, windows.ERROR_ALREADY_EXISTS), errors.Is(err, windows.ERROR_FILE_EXISTS):
		return errNameTaken
	}
	return err
}
