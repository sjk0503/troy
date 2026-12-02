package clients

import (
	"errors"

	"golang.org/x/sys/unix"
)

// On Linux the exchange is renameat2 with RENAME_EXCHANGE, and a new file appears with
// renameat2 and RENAME_NOREPLACE. File systems that cannot do either answer EINVAL (or the
// kernel ENOSYS); then the non-strict path falls back to compare-then-rename, as the Swift
// version does on a volume without renamex_np, and the strict path writes nothing.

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
	case unix.EINVAL, unix.ENOSYS, unix.EOPNOTSUPP:
		return &opError{kind: opUnsupported, err: err}
	}
	return &opError{kind: opOther, err: err}
}

func (diskFS) exchange(file, spare string, strict bool) error {
	return classifyErrno(unix.Renameat2(unix.AT_FDCWD, spare, unix.AT_FDCWD, file, unix.RENAME_EXCHANGE))
}

func (diskFS) moveNew(spare, file string) error {
	return classifyErrno(unix.Renameat2(unix.AT_FDCWD, spare, unix.AT_FDCWD, file, unix.RENAME_NOREPLACE))
}

func (diskFS) newSpare(spare string, data []byte, like string) (bool, error) {
	if err := writeExclusive(spare, data, 0o600); err != nil {
		return false, err
	}
	if like == "" {
		return true, nil
	}
	return carryAttributes(like, spare), nil
}

// posixACL is the extended attribute that holds a file's POSIX access control list.
const posixACL = "system.posix_acl_access"

// carryAttributes gives spare the owner, group, mode and POSIX access list of like, and nothing
// else: an access list the folder handed to the new file (a default ACL) is taken off again.
// False when any of that could not be done.
func carryAttributes(like, spare string) bool {
	var old, fresh unix.Stat_t
	if unix.Stat(like, &old) != nil || unix.Stat(spare, &fresh) != nil {
		return false
	}
	ok := true
	if old.Uid != fresh.Uid || old.Gid != fresh.Gid {
		if unix.Chown(spare, int(old.Uid), int(old.Gid)) != nil {
			ok = false
		}
	}
	list, err := getxattr(like, posixACL)
	switch {
	case err == nil:
		if unix.Setxattr(spare, posixACL, list, 0) != nil {
			ok = false
		}
	case errors.Is(err, unix.ENODATA):
		// No list on the file: then none on its replacement.
		if err := unix.Removexattr(spare, posixACL); err != nil && !errors.Is(err, unix.ENODATA) && !errors.Is(err, unix.EOPNOTSUPP) {
			ok = false
		}
	case errors.Is(err, unix.EOPNOTSUPP):
		// A file system that keeps no lists.
	default:
		ok = false
	}
	// After the list: setting the mode then sets the list's mask from the group bits, which
	// is what the old file's mask was.
	if unix.Chmod(spare, old.Mode&0o7777) != nil {
		ok = false
	}
	return ok
}

func getxattr(path, name string) ([]byte, error) {
	size, err := unix.Getxattr(path, name, nil)
	if err != nil {
		return nil, err
	}
	buffer := make([]byte, size)
	size, err = unix.Getxattr(path, name, buffer)
	if err != nil {
		return nil, err
	}
	return buffer[:size], nil
}

// retryTransient runs step once: on Linux a rename does not fail because a file is open.
func retryTransient(step func() error) error { return step() }

// beforeRemoval has nothing to do on Linux: deleting depends on the folder's permissions.
func beforeRemoval(path string) {}
