package clients

import (
	"errors"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Windows has no exchange of two files. ReplaceFileW puts the replacement file's content in
// place of the replaced file (Microsoft: it "combines several steps within a single function",
// so it is not one step of the file system as renamex_np is), keeps the replaced file's security descriptor,
// attributes and identity on the result, and leaves the replaced file's old content under a
// backup name. exchange is ReplaceFileW followed by renaming that backup to the spare file's
// name: afterwards the file holds what the spare held and the spare what the file held, which
// is the state renamex_np with RENAME_SWAP leaves, so replaceFile's comparing and putting back
// work unchanged. In strict mode ACL errors are not ignored: a security descriptor that cannot
// be carried over makes ReplaceFileW fail and nothing is written. The exchange is therefore
// two steps (twoStepExchange in replace.go), and what happens when the second fails is there.
// Source: learn.microsoft.com/windows/win32/api/winbase/nf-winbase-replacefilew.

var procReplaceFileW = windows.NewLazySystemDLL("kernel32.dll").NewProc("ReplaceFileW")

const (
	replaceFileIgnoreMergeErrors = 0x00000002
	replaceFileIgnoreACLErrors   = 0x00000004

	errorUnableToRemoveReplaced   = windows.Errno(1175)
	errorUnableToMoveReplacement  = windows.Errno(1176)
	errorUnableToMoveReplacement2 = windows.Errno(1177)
)

func replaceFileW(replaced, replacement, backup string, flags uint32) error {
	a, err := windows.UTF16PtrFromString(replaced)
	if err != nil {
		return err
	}
	b, err := windows.UTF16PtrFromString(replacement)
	if err != nil {
		return err
	}
	c, err := windows.UTF16PtrFromString(backup)
	if err != nil {
		return err
	}
	if err := procReplaceFileW.Find(); err != nil {
		return err
	}
	r, _, callErr := procReplaceFileW.Call(uintptr(unsafe.Pointer(a)), uintptr(unsafe.Pointer(b)), uintptr(unsafe.Pointer(c)), uintptr(flags), 0, 0)
	if r == 0 {
		return callErr
	}
	return nil
}

func moveFile(from, to string, flags uint32) error {
	a, err := windows.UTF16PtrFromString(from)
	if err != nil {
		return err
	}
	b, err := windows.UTF16PtrFromString(to)
	if err != nil {
		return err
	}
	return windows.MoveFileEx(a, b, flags)
}

func classifyWindows(err error) error {
	if err == nil {
		return nil
	}
	var errno windows.Errno
	if !errors.As(err, &errno) {
		return &opError{kind: opOther, err: err}
	}
	switch errno {
	case windows.ERROR_FILE_NOT_FOUND, windows.ERROR_PATH_NOT_FOUND:
		return &opError{kind: opNotExist, err: err}
	case windows.ERROR_ALREADY_EXISTS, windows.ERROR_FILE_EXISTS:
		return &opError{kind: opExist, err: err}
	case windows.ERROR_NOT_SUPPORTED, windows.ERROR_INVALID_FUNCTION, windows.ERROR_INVALID_PARAMETER:
		return &opError{kind: opUnsupported, err: err}
	}
	return &opError{kind: opOther, err: err}
}

// transient reports whether a Windows error may pass when tried again a moment later: another
// program has the file open, or is scanning it (the errors Go's own tools retry renames on).
func transient(err error) bool {
	return errors.Is(err, windows.ERROR_ACCESS_DENIED) || errors.Is(err, windows.ERROR_SHARING_VIOLATION) || errors.Is(err, windows.ERROR_LOCK_VIOLATION)
}

func windowsSteps(strict bool) twoStepExchange {
	flags := uint32(replaceFileIgnoreMergeErrors | replaceFileIgnoreACLErrors)
	if strict {
		flags = 0
	}
	return twoStepExchange{
		replace: func(file, spare, backup string) error { return replaceFileW(file, spare, backup, flags) },
		halfWay: func(err error) bool { return errors.Is(err, errorUnableToMoveReplacement2) },
		classify: func(err error) error {
			if errors.Is(err, errorUnableToRemoveReplaced) || errors.Is(err, errorUnableToMoveReplacement) {
				// Both files keep their names: nothing changed.
				return &opError{kind: opOther, err: err}
			}
			return classifyWindows(err)
		},
		move: func(from, to string) error { return moveFile(from, to, windows.MOVEFILE_REPLACE_EXISTING) },
		fill: func(from, to string) error { return moveFile(from, to, 0) },
		taken: func(err error) bool {
			return errors.Is(err, windows.ERROR_ALREADY_EXISTS) || errors.Is(err, windows.ERROR_FILE_EXISTS)
		},
		retryable: transient,
		pause:     func() { time.Sleep(25 * time.Millisecond) },
	}
}

// retryTransient runs a rename or a removal again while it fails for a moment (see transient).
func retryTransient(step func() error) error {
	var err error
	for attempt := 0; attempt < stepsTried; attempt++ {
		if err = step(); err == nil || !transient(err) {
			return err
		}
		time.Sleep(25 * time.Millisecond)
	}
	return err
}

// beforeRemoval has nothing to do on Windows: the spare keeps its own security descriptor.
func beforeRemoval(path string) {}

func (diskFS) exchange(file, spare string, strict bool) error {
	return windowsSteps(strict).exchange(file, spare)
}

func (diskFS) moveNew(spare, file string) error {
	return classifyWindows(moveFile(spare, file, 0))
}

func (diskFS) newSpare(spare string, data []byte, like string) (bool, error) {
	if err := writeExclusive(spare, data, 0o600); err != nil {
		return false, err
	}
	if like == "" {
		return true, nil
	}
	// ReplaceFileW gives the new content the old file's security descriptor and attributes.
	return true, nil
}
