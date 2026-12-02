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
