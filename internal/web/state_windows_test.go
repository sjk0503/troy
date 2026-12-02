//go:build windows

package web

import (
	"os"
	"path/filepath"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The state file holds the sign-in token. On Windows "for its owner only" is an access list
// that names the one account and inherits nothing.
func TestStateFileIsOpenToItsOwnerOnly(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ui.json")
	if err := writeState(path, uiState{PID: 1, Port: 4780, Token: "0123456789abcdef0123456789abcdef", Database: `C:\Users\me\troy.db`}); err != nil {
		t.Fatal(err)
	}
	descriptor, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	control, _, err := descriptor.Control()
	if err != nil {
		t.Fatal(err)
	}
	if control&windows.SE_DACL_PROTECTED == 0 {
		t.Error("the access list is not protected: the folder's entries are inherited on top of it")
	}
	list, _, err := descriptor.DACL()
	if err != nil || list == nil {
		t.Fatalf("no access list: %v", err)
	}
	if list.AceCount != 1 {
		t.Fatalf("the access list has %d entries, want the one for the owner", list.AceCount)
	}
	var entry *windows.ACCESS_ALLOWED_ACE
	if err := windows.GetAce(list, 0, &entry); err != nil {
		t.Fatal(err)
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	if who := (*windows.SID)(unsafe.Pointer(&entry.SidStart)); !who.Equals(user.User.Sid) {
		t.Errorf("the entry is for %s, want the account the test runs as (%s)", who, user.User.Sid)
	}
	if entry.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE {
		t.Errorf("the entry is of type %d, want one that allows", entry.Header.AceType)
	}

	// The owner can still read it, replace it and remove it.
	if _, found := readState(path); !found {
		t.Error("the owner cannot read the file back")
	}
	if err := writeState(path, uiState{PID: 2, Port: 4781, Token: "fedcba9876543210fedcba9876543210"}); err != nil {
		t.Errorf("the owner cannot replace the file: %v", err)
	}
	if err := os.Remove(path); err != nil {
		t.Errorf("the owner cannot remove the file: %v", err)
	}
}
