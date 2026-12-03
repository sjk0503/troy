//go:build windows

package core

import (
	"errors"
	"path/filepath"

	"golang.org/x/sys/windows"
)

// renameExclusive gives the file at from the name to, unless something has that name:
// MoveFileEx without MOVEFILE_REPLACE_EXISTING.
func renameExclusive(from, to string) error {
	source, err := windows.UTF16PtrFromString(longPath(from))
	if err != nil {
		return err
	}
	destination, err := windows.UTF16PtrFromString(longPath(to))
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

// longPath is a path in the form that is not limited to 260 characters, when it can be
// written that way; otherwise the path as it is.
func longPath(path string) string {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return path
	}
	normalized, ok := windowsPaths.normalize(absolute)
	if !ok {
		return path
	}
	return extendedLengthPath(normalized)
}
