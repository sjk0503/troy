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
// The spare file is a new file, as in the Swift version, with the old file's mode and exactly
// its access list (acl_darwin.go): what was set on the file goes along, and what the folder
// hands to new files is taken off again. The list is read back and compared; when it differs
// the strict path writes nothing. (A clone made with clonefile(CLONE_ACL) is not enough: the
// kernel adds the folder's inheritable rules to it and leaves out the source's inherited ones.)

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
	if err := writeExclusive(spare, data, 0o600); err != nil {
		return false, err
	}
	if like == "" {
		return true, nil
	}
	if info, err := os.Stat(like); err == nil {
		_ = os.Chmod(spare, info.Mode().Perm())
	}
	return copyAccessList(like, spare), nil
}

// retryTransient runs step once: on macOS a rename does not fail because a file is open.
func retryTransient(step func() error) error { return step() }

// beforeRemoval takes the access list off a spare file before it is removed. The spare got
// the old file's list, and an entry there that denies delete wins over the folder's rules
// (xnu vnode_authorize_delete), so the spare could not be removed; its owner may always
// change its list.
func beforeRemoval(path string) { _ = writeFilesec(path, nil) }
