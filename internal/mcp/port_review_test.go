package mcp

import (
	"os"
	"strings"
	"testing"
	"time"
)

// Tests for the findings of the review of the MCP server port.

// Bytes that are not UTF-8 are replaced one U+FFFD per maximal part of an ill-formed
// sequence, as the Swift standard library does, not one per run of bad bytes.
func TestPortReviewInvalidUTF8IsRepairedPerSequence(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	reply, _ := h.server.Handle("{\"jsonrpc\":\"2.0\",\"id\":\"a\xff\xfeb\",\"method\":\"ping\"}")
	parsed, _ := ParseJSON(reply)
	equal(t, str(parsed, "id"), "a\uFFFD\uFFFDb")
	project := h.newProject("Bytes")
	line := JSONFrom(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{
		"name": "troy_save", "arguments": map[string]any{"project": project, "kind": "note", "title": "TITLE"}}}).Text()
	reply, _ = h.server.Handle(strings.Replace(line, "TITLE", strings.Repeat("\xff", 300), 1))
	parsed, _ = ParseJSON(reply)
	equal(t, str(parsed, "result", "content", 0, "text"), "Title is 300 characters long; the limit is 240.")

	for _, c := range []struct{ in, want string }{
		{"ok", "ok"},
		{"\xe2\x82", "\uFFFD"},                 // the start of a three-byte sequence, cut short
		{"\xe2\x82x", "\uFFFDx"},               // the same before a letter
		{"\xf0\x9f\x98", "\uFFFD"},             // the start of a four-byte sequence
		{"\xed\xa0\x80", "\uFFFD\uFFFD\uFFFD"}, // a surrogate: ED A0 is no valid start
		{"\xe0\x80", "\uFFFD\uFFFD"},           // E0 80 is no valid start either
		{"\xc0\xaf", "\uFFFD\uFFFD"},           // an overlong form
		{"\x80\x80", "\uFFFD\uFFFD"},           // stray continuation bytes
		{"a\xf4\x90\x80\x80b", "a\uFFFD\uFFFD\uFFFD\uFFFDb"},
	} {
		if got := repairUTF8(c.in); got != c.want {
			t.Errorf("repairUTF8(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// A program that finished within its limit is never reported as overrun, also when the
// caller gets to wait only after the program is done.
func TestPortReviewALateCallerStillGetsTheAnswer(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	pauseBeforeWaiting = func() { time.Sleep(300 * time.Millisecond) }
	defer func() { pauseBeforeWaiting = nil }()
	environment := append(os.Environ(), "TROY_TEST_PROGRAM=echo")
	failed := 0
	for range 5 {
		if output, ok := runProgram(self, nil, time.Minute, environment); !ok || output != "hello\n" {
			failed++
		}
	}
	if failed > 0 {
		t.Errorf("%d of 5 runs that finished in time came back as failed", failed)
	}
}

// WSL mounts the Windows drives at /mnt/<letter>: the Windows home folder there and the
// folders right in it hold projects, and the Windows system folders are not for work.
// From Windows, a WSL system's own rule applies below \\wsl.localhost\<distro>.
func TestPortReviewWSLDrivesAndSystems(t *testing.T) {
	checkPlainCases(t, "linux", "/home/me", []plainCase{
		{"/mnt/c", HoldsProjects},
		{"/mnt/c/Users/me", HoldsProjects}, {"/mnt/c/Users/me/Desktop", HoldsProjects},
		{"/mnt/c/Users/me/Documents", HoldsProjects}, {"/mnt/c/Users/me/dev", HoldsProjects},
		{"/mnt/c/Users/me/AppData/Local/Temp/x", NotForWork}, {"/mnt/c/Users/me/AppData", NotForWork},
		{"/mnt/c/Users", NotForWork}, {"/mnt/c/Windows/System32", NotForWork},
		{"/mnt/c/Program Files/Git", NotForWork}, {"/mnt/c/ProgramData/x", NotForWork},
		{"/mnt/c/Users/me/Documents/Codex/2026-11-10/new-chat", NotForWork},
		{"/mnt/c/Users/me/.config/x", NotForWork},
		{"/mnt/c/Users/me/dev/shop", NoRefusal}, {"/mnt/c/dev/shop", NoRefusal}, {"/mnt/c/dev", HoldsProjects},
		{"/mnt/c/Users/me/OneDrive/Documents", HoldsProjects}, {"/mnt/c/Users/me/OneDrive/Documents/plan", NoRefusal},
		// A disk that is not a drive letter keeps the rule for mounted disks.
		{"/mnt/data/work", HoldsProjects}, {"/mnt/data/work/app", NoRefusal},
	})
	checkPlainCases(t, "windows", `C:\Users\me`, []plainCase{
		{`\\wsl.localhost\Ubuntu\home\me`, HoldsProjects}, {`\\wsl.localhost\Ubuntu\home\me\dev`, HoldsProjects},
		{`\\wsl$\Ubuntu\home\me\dev\shop`, NoRefusal}, {`\\wsl.localhost\Ubuntu\home\me\.cache\x`, NotForWork},
		{`\\wsl.localhost\Ubuntu\etc\nginx`, NotForWork}, {`\\wsl.localhost\Ubuntu\tmp\x`, NotForWork},
		// Any other share is a volume as before.
		{`\\server\share\team\shop`, NoRefusal},
	})
	// A repository on the Windows drive or in the Windows home folder is never a root there.
	for path, want := range map[string]bool{
		"/mnt/c": true, "/mnt/c/Users/me": true, "/mnt/d": true,
		"/mnt/c/Users": false, "/mnt/c/Users/me/dev": false, "/mnt/data": false, "/home/me": false,
	} {
		if got := isMountedWindowsHolder(path); got != want {
			t.Errorf("isMountedWindowsHolder(%s) = %v, want %v", path, got, want)
		}
	}
}

// A Desktop or Documents folder that OneDrive moved into its own folder holds projects, as
// the ones in the home folder do. The OneDrive folder counts like a drive.
func TestPortReviewRedirectedDesktopAndDocuments(t *testing.T) {
	checkPlainCases(t, "windows", `C:\Users\me`, []plainCase{
		{`C:\Users\me\Desktop`, HoldsProjects}, {`C:\Users\me\Documents`, HoldsProjects},
		{`C:\Users\me\OneDrive`, HoldsProjects},
		{`C:\Users\me\OneDrive\Desktop`, HoldsProjects}, {`C:\Users\me\OneDrive\Documents`, HoldsProjects},
		{`C:\Users\me\OneDrive - Contoso\Documents`, HoldsProjects}, {`C:\Users\me\OneDrive\Documents\plan`, NoRefusal},
		{`C:\Users\me\OneDrive\Documents\Codex\2026-11-10\new-chat`, NotForWork},
		{`C:\Users\me\OneDriveBackup\x`, NoRefusal},
	})
	checkPlainCases(t, "darwin", "/Users/me", []plainCase{
		{"/Users/me/Library/CloudStorage/OneDrive-Personal/Documents", HoldsProjects},
		{"/Users/me/Library/CloudStorage/OneDrive-Personal/Documents/plan", NoRefusal},
	})
	// Where Windows names the cloud drive and the known folders (here on another drive).
	judgeWith := func(folder string) Refusal {
		return plainFolder{
			system: "windows", isFolder: true, asked: folder, home: `C:\Users\me`, typedAsked: folder, typedHome: `C:\Users\me`,
			markedHidden: func(string) bool { return false },
			cloudRoots:   []string{`D:\Cloud\OneDrive`},
			knownHolders: []string{`D:\Cloud\OneDrive\Bureau`, `E:\Papers`},
		}.refusal()
	}
	for folder, want := range map[string]Refusal{
		`D:\Cloud\OneDrive`: HoldsProjects, `D:\Cloud\OneDrive\Bureau`: HoldsProjects,
		`D:\Cloud\OneDrive\Bureau\plan`: NoRefusal, `E:\Papers`: HoldsProjects, `E:\Papers\thesis`: NoRefusal,
		`E:\Papers\Codex\2026-11-10`: NotForWork, `D:\Cloud\other`: NoRefusal,
	} {
		if got := judgeWith(folder); got != want {
			t.Errorf("%s is %v, want %v", folder, got, want)
		}
	}
}

// A home folder that is the top of the file system (a container gives `/` to a user it has
// no entry for) is no home folder: system and temporary folders are not for work there.
func TestPortReviewHomeAtTheTop(t *testing.T) {
	checkPlainCases(t, "linux", "/", []plainCase{
		{"/tmp/job-1", NotForWork}, {"/var/tmp/x", NotForWork}, {"/usr/local", NotForWork},
		{"/etc/nginx", NotForWork}, {"/proc/1", NotForWork}, {"/srv/app", NotForWork},
		{"/mnt/disk/work/app", NoRefusal}, {"/", HoldsProjects},
	})
}

// Durations in the usage log are measured below a millisecond on every system. On Windows
// the runtime's clock moves once per timer tick (15.6 ms), so short calls read as 0 there.
func TestPortReviewTheStopwatchMeasuresShortCalls(t *testing.T) {
	watch := StartStopwatch()
	busy := StartStopwatch()
	for busy.Micros() < 300 {
	}
	elapsed := watch.Micros()
	expect(t, elapsed >= 300 && elapsed < 1_000_000, "300 microseconds of work measure as %d", elapsed)
	expect(t, StartStopwatch().Micros() < 1_000, "nothing at all measures as almost nothing")
}
