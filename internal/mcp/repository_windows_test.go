//go:build windows

package mcp

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// running reports whether the process with this id has not exited.
func running(pid int) bool {
	process, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return false
	}
	defer windows.CloseHandle(process)
	var code uint32
	if windows.GetExitCodeProcess(process, &code) != nil {
		return false
	}
	const stillActive = 259
	return code == stillActive
}

// Review finding: at the time limit only git's launcher was killed, and the git it started
// kept running. The launcher and what it started go together now.
func TestRunProgramEndsWhatTheProgramStartedOnWindows(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "child.pid")
	environment := append(os.Environ(), "TROY_TEST_PROGRAM=launcher", "TROY_TEST_PID_FILE="+pidFile)
	if _, ok := runProgram(os.Args[0], nil, 2*time.Second, environment); ok {
		t.Fatal("the launcher waits five seconds for its child, so it overruns the limit")
	}
	text, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatalf("the launcher did not say which process it started: %v", err)
	}
	pid, err := strconv.Atoi(string(text))
	if err != nil {
		t.Fatalf("pid file: %q", text)
	}
	deadline := time.Now().Add(3 * time.Second)
	for running(pid) && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if running(pid) {
		t.Errorf("the program the launcher started (pid %d) is still running after the time limit", pid)
	}
}

// Review finding: "a drive root is never a root" was tested on the spelling as typed, so a
// repository reached through a drive letter made with subst was no repository. The final
// spelling decides now, as it does in NewProject.
func TestRepositoryBehindASubstDriveIsARepository(t *testing.T) {
	folder := t.TempDir()
	if err := os.MkdirAll(filepath.Join(folder, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	// Every git dir has a HEAD; a `.git` folder without one is looked past.
	if err := os.WriteFile(filepath.Join(folder, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(folder, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	letter := ""
	for _, candidate := range "QRSTUVWXYZ" {
		if _, err := os.Stat(string(candidate) + `:\`); err != nil {
			letter = string(candidate) + ":"
			break
		}
	}
	if letter == "" {
		t.Skip("no free drive letter")
	}
	if output, err := exec.Command("subst", letter, folder).CombinedOutput(); err != nil {
		t.Skipf("subst is not available here: %v %s", err, output)
	}
	defer exec.Command("subst", letter, "/D").Run()
	found := findRepository(letter+`\src`, true, t.TempDir())
	if found.kind != repositoryRoot {
		t.Fatalf("the repository at %s (%s) was not found from %s\\src: %+v", letter, folder, letter, found)
	}
	// A real drive root stays excluded.
	if !isHomeOrTop(`C:\`, t.TempDir()) {
		t.Error(`C:\ is the top of a file system`)
	}
}
