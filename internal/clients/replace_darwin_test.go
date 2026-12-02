package clients

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

func runTool(t *testing.T, tool string, args ...string) string {
	t.Helper()
	output, _ := exec.Command(tool, args...).CombinedOutput()
	return string(output)
}

// An access rule set on the file itself goes to the file that replaces it (Swift
// theFilesAccessRulesAreKept). Here the spare file is a clone, made with CLONE_ACL.
func TestReplaceDarwinTheFilesAccessRulesAreKept(t *testing.T) {
	s := testSystem(t)
	home := t.TempDir()
	file := filepath.Join(home, "hooks.json")
	writeText(t, file, "{}")
	runTool(t, "/bin/chmod", "+a", "everyone allow read", file)
	if !strings.Contains(runTool(t, "/bin/ls", "-le", file), "everyone allow read") {
		t.Skip("this volume keeps no access lists")
	}
	place := HooksPlace{File: file}
	if change, _, err := s.AddHook(place, testBinary("x")); err != nil || change != HookAdded {
		t.Fatal(change, err)
	}
	if !strings.Contains(runTool(t, "/bin/ls", "-le", file), "everyone allow read") {
		t.Error("the rule did not come along")
	}
	// A file that may not be replaced at all is left as it is, and that is reported.
	runTool(t, "/bin/chmod", "+a", "everyone deny delete", file)
	before := readText(t, file)
	if _, _, err := s.RemoveHook(place); !isFailure(err) {
		t.Errorf("removing from a file that may not be deleted: %v", err)
	}
	if readText(t, file) != before {
		t.Error("changed")
	}
	runTool(t, "/bin/chmod", "-N", file)
	// The spare file carried the deny rule too; take it off so the folder can go.
	matches, _ := filepath.Glob(file + ".troy-*")
	for _, match := range matches {
		runTool(t, "/bin/chmod", "-N", match)
	}

	// A rule the folder hands to new files does not reach a file that is older than the
	// rule: the replacement is readable by exactly those who could read the file before.
	later := filepath.Join(home, "later.json")
	writeText(t, later, "{}")
	runTool(t, "/bin/chmod", "+a", "everyone allow read,file_inherit", home)
	defer runTool(t, "/bin/chmod", "-N", home)
	if strings.Contains(runTool(t, "/bin/ls", "-le", later), "everyone") {
		t.Fatal("the older file has the folder's rule")
	}
	if change, _, err := s.AddHook(HooksPlace{File: later}, testBinary("x")); err != nil || change != HookAdded {
		t.Fatal(change, err)
	}
	if strings.Contains(runTool(t, "/bin/ls", "-le", later), "everyone") {
		t.Error("the folder's rule reached the replacement")
	}
}

// The clone carries the file's extended attributes and a mode its owner may not write.
func TestReplaceDarwinExtendedAttributesAndModeAreKept(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.json")
	writeText(t, file, "old")
	if err := unix.Setxattr(file, "com.example.note", []byte("kept"), 0); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(file, 0o400); err != nil {
		t.Fatal(err)
	}
	if err := replaceFile(diskFS{}, file, []byte("new"), []byte("old"), true, "f", true, nil); err != nil {
		t.Fatal(err)
	}
	buffer := make([]byte, 16)
	n, err := unix.Getxattr(file, "com.example.note", buffer)
	if err != nil || string(buffer[:n]) != "kept" {
		t.Errorf("attribute %q %v", buffer[:n], err)
	}
	if info, _ := os.Stat(file); info.Mode().Perm() != 0o400 {
		t.Errorf("mode %v", info.Mode())
	}
	if readText(t, file) != "new" {
		t.Error("content")
	}
}
