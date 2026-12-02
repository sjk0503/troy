package clients

import (
	"bytes"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

// posixACLValue is a POSIX access list as the kernel stores it in system.posix_acl_access:
// version 2, then (tag, permissions, id) entries sorted by tag.
func posixACLValue(user uint32) []byte {
	var out bytes.Buffer
	_ = binary.Write(&out, binary.LittleEndian, uint32(2))
	entry := func(tag, perm uint16, id uint32) {
		_ = binary.Write(&out, binary.LittleEndian, tag)
		_ = binary.Write(&out, binary.LittleEndian, perm)
		_ = binary.Write(&out, binary.LittleEndian, id)
	}
	const undefined = 0xFFFFFFFF
	entry(0x01, 6, undefined) // user::rw-
	entry(0x02, 4, user)      // user:<id>:r--
	entry(0x04, 4, undefined) // group::r--
	entry(0x10, 4, undefined) // mask::r--
	entry(0x20, 0, undefined) // other::---
	return out.Bytes()
}

// An access list set on the file itself goes to the file that replaces it, and one the folder
// hands to new files does not reach the replacement of a file that is older than that rule
// (Swift theFilesAccessRulesAreKept, with POSIX lists).
func TestReplaceLinuxTheFilesAccessRulesAreKept(t *testing.T) {
	s := testSystem(t)
	home := t.TempDir()
	file := filepath.Join(home, "hooks.json")
	writeText(t, file, "{}")
	list := posixACLValue(4242)
	if err := unix.Setxattr(file, posixACL, list, 0); err != nil {
		t.Skip("this file system keeps no POSIX access lists:", err)
	}
	place := HooksPlace{File: file, Note: "Note."}
	if change, _, err := s.AddHook(place, testBinary("x")); err != nil || change != HookAdded {
		t.Fatal(change, err)
	}
	got, err := getxattr(file, posixACL)
	if err != nil || !bytes.Equal(got, list) {
		t.Errorf("the list did not come along: %v %v", got, err)
	}

	later := filepath.Join(home, "later.json")
	writeText(t, later, "{}")
	defaultList := posixACLValue(4343)
	if err := unix.Setxattr(home, "system.posix_acl_default", defaultList, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := getxattr(later, posixACL); !errors.Is(err, unix.ENODATA) {
		t.Fatal("the older file has a list:", err)
	}
	if change, _, err := s.AddHook(HooksPlace{File: later}, testBinary("x")); err != nil || change != HookAdded {
		t.Fatal(change, err)
	}
	if _, err := getxattr(later, posixACL); !errors.Is(err, unix.ENODATA) {
		t.Errorf("the folder's rule reached the replacement: %v", err)
	}
}

// Owner, group and mode come along (as root the owner can be another user).
func TestReplaceLinuxOwnerAndModeAreKept(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.json")
	writeText(t, file, "old")
	if err := os.Chmod(file, 0o640); err != nil {
		t.Fatal(err)
	}
	owner := os.Getuid()
	if owner == 0 {
		if err := os.Chown(file, 1234, 5678); err != nil {
			t.Fatal(err)
		}
	}
	if err := replaceFile(diskFS{}, file, []byte("new"), []byte("old"), true, "f", true, nil); err != nil {
		t.Fatal(err)
	}
	var stat unix.Stat_t
	if err := unix.Stat(file, &stat); err != nil {
		t.Fatal(err)
	}
	if stat.Mode&0o7777 != 0o640 {
		t.Errorf("mode %o", stat.Mode&0o7777)
	}
	if owner == 0 && (stat.Uid != 1234 || stat.Gid != 5678) {
		t.Errorf("owner %d:%d", stat.Uid, stat.Gid)
	}
	if readText(t, file) != "new" || readText(t, file+".troy-backup") != "old" {
		t.Error("content")
	}
}

// A file that may not be replaced is left as it is, and that is reported (the middle step of
// Swift theFilesAccessRulesAreKept; on Linux an immutable file, which only root can mark).
func TestReplaceLinuxAFileThatMayNotBeReplacedIsLeftAlone(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("only root marks a file immutable")
	}
	s := testSystem(t)
	file := filepath.Join(t.TempDir(), "hooks.json")
	writeText(t, file, "{}")
	if change, _, err := s.AddHook(HooksPlace{File: file}, testBinary("x")); err != nil || change != HookAdded {
		t.Fatal(change, err)
	}
	handle, err := os.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	flags, err := unix.IoctlGetInt(int(handle.Fd()), unix.FS_IOC_GETFLAGS)
	if err == nil {
		err = unix.IoctlSetPointerInt(int(handle.Fd()), unix.FS_IOC_SETFLAGS, flags|fsImmutableFlag)
	}
	_ = handle.Close()
	if err != nil {
		t.Skip("this file system marks no file immutable:", err)
	}
	defer func() {
		if handle, err := os.Open(file); err == nil {
			_ = unix.IoctlSetPointerInt(int(handle.Fd()), unix.FS_IOC_SETFLAGS, flags)
			_ = handle.Close()
		}
	}()
	before := readText(t, file)
	_, _, err = s.RemoveHook(HooksPlace{File: file})
	if !isFailure(err) || err.Error() != file+" could not be written: Operation not permitted." {
		t.Errorf("%v", err)
	}
	if readText(t, file) != before {
		t.Error("changed")
	}
	matches, _ := filepath.Glob(file + ".troy-*-*")
	if len(matches) != 0 {
		t.Errorf("left behind: %v", matches)
	}
}

// fsImmutableFlag is FS_IMMUTABLE_FL from <linux/fs.h>; golang.org/x/sys/unix does not define it.
const fsImmutableFlag = 0x00000010

// noExchangeFS is the disk of a volume that refuses renameat2's flags (NFS, for one).
type noExchangeFS struct{ diskFS }

func (noExchangeFS) exchange(file, spare string, strict bool) error {
	return classifyErrno(unix.EINVAL)
}
func (noExchangeFS) moveNew(spare, file string) error { return classifyErrno(unix.EINVAL) }

// Review of file replacement, 4: without an exchange the backup is a copy with the old file's
// mode, and a new settings file is readable by its owner only, whatever the umask.
func TestReplaceLinuxWithoutAnExchangeModesAreKept(t *testing.T) {
	old := unix.Umask(0o022)
	defer unix.Umask(old)
	file := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(file, []byte("old with a token"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := replaceFile(noExchangeFS{}, file, []byte("new"), []byte("old with a token"), true, "f", false, nil); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{file, file + ".troy-backup"} {
		if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("%s: %v %v", path, info.Mode(), err)
		}
	}
	fresh := filepath.Join(t.TempDir(), "mcp.json")
	if err := replaceFile(noExchangeFS{}, fresh, []byte("new"), nil, false, "f", false, nil); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(fresh); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("new file: %v %v", info.Mode(), err)
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(fresh), "*troy-*")); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
}
