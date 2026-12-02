package clients

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// diskFS is replaceFS on the real file system. newSpare, exchange and moveNew are per
// operating system (replace_darwin.go, replace_linux.go, replace_windows.go).
type diskFS struct{}

func (diskFS) read(path string) ([]byte, bool) {
	data, err := os.ReadFile(path)
	return data, err == nil
}

func (diskFS) exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func (diskFS) rename(from, to string) error {
	return retryTransient(func() error { return os.Rename(from, to) })
}

func (diskFS) writeNew(path string, data []byte) error {
	return writeExclusive(path, data, 0o600)
}

func (diskFS) remove(path string) bool {
	if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) {
		return true
	}
	beforeRemoval(path)
	err := retryTransient(func() error { return os.Remove(path) })
	return err == nil || errors.Is(err, fs.ErrNotExist)
}

// writeAtomic writes path through a temporary file next to it and a rename, with mode. The
// mode is set past the umask only when it was given from an existing file.
func (diskFS) writeAtomic(path string, data []byte, mode os.FileMode) error {
	temporary := filepath.Join(filepath.Dir(path), "."+filepath.Base(path)+".troy-"+newTag())
	if err := writeExclusive(temporary, data, mode); err != nil {
		return err
	}
	if err := os.Chmod(temporary, mode); err != nil {
		_ = os.Remove(temporary)
		return err
	}
	if err := os.Rename(temporary, path); err != nil {
		_ = os.Remove(temporary)
		return err
	}
	return nil
}

// writeExclusive writes a new file; it fails when something is at path.
func writeExclusive(path string, data []byte, mode os.FileMode) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	if _, err := file.Write(data); err != nil {
		_ = file.Close()
		_ = os.Remove(path)
		return err
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(path)
		return err
	}
	return nil
}

func (diskFS) mode(path string) (os.FileMode, bool) {
	info, err := os.Stat(path)
	if err != nil {
		return 0, false
	}
	return info.Mode().Perm(), true
}
