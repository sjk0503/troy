package clients

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

// On macOS the exchange is renamex_np with RENAME_SWAP and a new file appears with
// RENAME_EXCL, as in the Swift version. Only ENOTSUP sends the non-strict path to
// compare-then-rename.
//
// The Swift version gives the spare file the old file's access list with the acl_* functions,
// which need cgo. Here the spare file is a clone of the old one (clonefile with CLONE_ACL), so
// it starts with the old file's mode, owner, extended attributes and access list and nothing
// the folder hands to new files; the new content is then written into it. Where the volume
// cannot clone (not APFS), the spare file is a new file with the old file's mode, and its access
// list is not known to be the old one's: the strict path then writes nothing.

// cloneACL is CLONE_ACL from <sys/clonefile.h> (macOS 13 and later): copy the source's access
// control list. golang.org/x/sys/unix does not define it.
const cloneACL = 0x0004

func classifyErrno(err error) error {
	if err == nil {
		return nil
	}
	var errno unix.Errno
	if !errors.As(err, &errno) {
		return &opError{kind: opOther, err: err}
	}
	switch errno {
	case unix.ENOENT:
		return &opError{kind: opNotExist, err: err}
	case unix.EEXIST:
		return &opError{kind: opExist, err: err}
	case unix.ENOTSUP:
		return &opError{kind: opUnsupported, err: err}
	}
	return &opError{kind: opOther, err: err}
}

func (diskFS) exchange(file, spare string, strict bool) error {
	return classifyErrno(unix.RenamexNp(spare, file, unix.RENAME_SWAP))
}

func (diskFS) moveNew(spare, file string) error {
	return classifyErrno(unix.RenamexNp(spare, file, unix.RENAME_EXCL))
}

func (diskFS) newSpare(spare string, data []byte, like string) (bool, error) {
	if like != "" {
		err := unix.Clonefile(like, spare, unix.CLONE_NOFOLLOW|cloneACL)
		if errors.Is(err, unix.EINVAL) {
			// A system that does not know CLONE_ACL: a plain clone carries the access list as
			// one of the file's attributes.
			err = unix.Clonefile(like, spare, unix.CLONE_NOFOLLOW)
		}
		if err == nil {
			if overwrite(spare, data) == nil {
				return true, nil
			}
			_ = os.Remove(spare)
		}
	}
	if err := writeExclusive(spare, data, 0o600); err != nil {
		return false, err
	}
	if like == "" {
		return true, nil
	}
	if info, err := os.Stat(like); err == nil {
		_ = os.Chmod(spare, info.Mode().Perm())
	}
	return false, nil
}

// overwrite replaces the content of a clone. A clone of a file its owner may not write is made
// writable for the moment it takes.
func overwrite(path string, data []byte) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_TRUNC, 0)
	if errors.Is(err, os.ErrPermission) {
		info, statErr := os.Stat(path)
		if statErr != nil {
			return err
		}
		mode := info.Mode().Perm()
		if os.Chmod(path, mode|0o200) != nil {
			return err
		}
		defer func() { _ = os.Chmod(path, mode) }()
		file, err = os.OpenFile(path, os.O_WRONLY|os.O_TRUNC, 0)
	}
	if err != nil {
		return err
	}
	if _, err := file.Write(data); err != nil {
		_ = file.Close()
		return err
	}
	return file.Close()
}
