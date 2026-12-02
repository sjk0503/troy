package usage

import (
	"os"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

func TestHostSkipsShellsAndStopsAtLaunchd(t *testing.T) {
	table := map[int32]ProcessFacts{
		50: {Parent: 40, Name: "zsh", StartSeconds: 5},
		40: {Parent: 30, Name: "-bash", StartSeconds: 4},
		30: {Parent: 20, Name: "env", StartSeconds: 3},
		20: {Parent: 1, Name: "node", StartSeconds: 2},
		60: {Parent: 1, Name: "sh", StartSeconds: 6},
	}
	lookup := func(pid int32) *ProcessFacts {
		if facts, ok := table[pid]; ok {
			return &facts
		}
		return nil
	}
	cases := map[int32]string{50: "20@2", 20: "20@2", 60: "", 99: "", 1: ""}
	for pid, want := range cases {
		if got := host(pid, lookup); got != want {
			t.Errorf("host(%d) = %q, want %q", pid, got, want)
		}
	}
	// A loop in the table ends after the cap.
	loop := func(pid int32) *ProcessFacts { return &ProcessFacts{Parent: pid, Name: "sh"} }
	if got := host(5, loop); got != "" {
		t.Errorf("a loop gives %q", got)
	}
}

func TestLaunchersPerSystem(t *testing.T) {
	for _, name := range []string{"zsh", "-zsh", "BASH", "env", "caffeinate", "lockf"} {
		if !isLauncherOn(name, false) || !isLauncherOn(name, true) {
			t.Errorf("%q is not a launcher", name)
		}
	}
	for _, name := range []string{"cmd.exe", "CMD.EXE", "powershell.exe", "pwsh.exe", "conhost.exe", "wsl.exe", "bash.exe", "sh.exe", "env.exe", "cmd", "Zsh.exe"} {
		if !isLauncherOn(name, true) {
			t.Errorf("%q is not a launcher on Windows", name)
		}
	}
	for _, name := range []string{"cmd.exe", "powershell", "bash.exe"} {
		if isLauncherOn(name, false) {
			t.Errorf("%q is a launcher on macOS and Linux", name)
		}
	}
	for _, name := range []string{"node", "node.exe", "claude", "Code.exe", "python3"} {
		if isLauncherOn(name, false) || isLauncherOn(name, true) {
			t.Errorf("%q is a launcher", name)
		}
	}
}

func TestWindowsFactsRejectAParentThatStartedLater(t *testing.T) {
	const second = 10_000_000
	const at1970 = 116_444_736_000_000_000
	table := map[int32]windowsEntry{
		300: {parent: 200, name: "cmd.exe"},
		200: {parent: 100, name: "Claude.exe"}, // 100 exited and its pid was taken by a later process
		100: {parent: 4, name: "late.exe"},
		400: {parent: 999, name: "cmd.exe"}, // the parent is gone
	}
	starts := map[int32]int64{300: at1970 + 30*second, 200: at1970 + 20*second, 100: at1970 + 50*second, 400: at1970 + 40*second}
	start := func(pid int32) (int64, bool) {
		value, ok := starts[pid]
		return value, ok
	}
	lookup := func(pid int32) *ProcessFacts { return windowsFacts(pid, table, start) }
	if facts := lookup(300); facts == nil || *facts != (ProcessFacts{Parent: 200, Name: "cmd.exe", StartSeconds: 30}) {
		t.Errorf("facts of 300 = %+v", facts)
	}
	if facts := lookup(200); facts == nil || facts.Parent != 0 {
		t.Errorf("a parent that started later is accepted: %+v", facts)
	}
	if facts := lookup(400); facts == nil || facts.Parent != 0 {
		t.Errorf("a missing parent is kept: %+v", facts)
	}
	if lookup(999) != nil {
		t.Error("an unknown process has facts")
	}
	isWindowsLauncher := func(name string) bool { return isLauncherOn(name, true) }
	// The walk as Windows runs it.
	walk := func(pid int32) string {
		current := pid
		for range 32 {
			facts := lookup(current)
			if current <= 1 || facts == nil {
				return ""
			}
			if !isWindowsLauncher(facts.Name) {
				return strconv.Itoa(int(current)) + "@" + strconv.FormatInt(facts.StartSeconds, 10)
			}
			current = facts.Parent
		}
		return ""
	}
	if got := walk(300); got != "200@20" {
		t.Errorf("walk(300) = %q", got)
	}
	if got := walk(400); got != "" {
		t.Errorf("walk(400) = %q", got)
	}
}

func TestHostOfThisProcessIsAnAncestorThatIsNotAShell(t *testing.T) {
	switch runtime.GOOS {
	case "darwin", "linux", "windows":
	default:
		t.Skipf("no process lookup on %s", runtime.GOOS)
	}
	// The parent of a test binary is the go tool, a live process that is not a shell.
	if os.Getppid() <= 1 {
		t.Skip("this process has no parent to look up")
	}
	if processFacts(int32(os.Getppid())) == nil {
		t.Fatalf("no process facts for the parent %d on %s", os.Getppid(), runtime.GOOS)
	}
	hostName := HostProcess()
	parts := strings.Split(hostName, "@")
	if len(parts) != 2 {
		t.Fatalf("host is %q", hostName)
	}
	pid, err := strconv.ParseInt(parts[0], 10, 32)
	if err != nil {
		t.Fatalf("host is %q", hostName)
	}
	facts := processFacts(int32(pid))
	if facts == nil {
		t.Fatalf("no facts for %d", pid)
	}
	if isLauncher(facts.Name) {
		t.Errorf("the host %q is a launcher", facts.Name)
	}
	if strconv.FormatInt(facts.StartSeconds, 10) != parts[1] {
		t.Errorf("start %d, host %q", facts.StartSeconds, hostName)
	}
	// It is an ancestor of this process.
	current := int32(os.Getppid())
	found := false
	for range 32 {
		if current <= 1 {
			break
		}
		if current == int32(pid) {
			found = true
			break
		}
		up := processFacts(current)
		if up == nil {
			break
		}
		current = up.Parent
	}
	if !found {
		t.Errorf("%q is not an ancestor", hostName)
	}
	if again := HostProcess(); again != hostName {
		t.Errorf("host changed from %q to %q", hostName, again)
	}
}

// On Windows the parent pid of this process can belong to a newer process that took the pid
// of an exited parent; the first step of the walk is checked like every other one.
func TestWindowsFirstStepRejectsAParentThatStartedLater(t *testing.T) {
	const second = 10_000_000
	const at1970 = 116_444_736_000_000_000
	// This process is 500 and started at second 60. Its creator had pid 300 and has exited;
	// pid 300 now belongs to another program, started at second 90.
	table := map[int32]windowsEntry{500: {parent: 300, name: "troy.exe"}, 300: {parent: 4, name: "Unrelated.exe"}}
	starts := map[int32]int64{500: at1970 + 60*second, 300: at1970 + 90*second}
	start := func(pid int32) (int64, bool) {
		value, ok := starts[pid]
		return value, ok
	}
	lookup := func(pid int32) *ProcessFacts { return windowsFacts(pid, table, start) }
	getppid := table[500].parent // what os.Getppid() returns on Windows
	if got := hostOf(500, getppid, lookup, true); got != "" {
		t.Errorf("a process that started after this one is reported as its host: %q", got)
	}
	// A parent that started first is the host; and this process unknown means no host.
	starts[300] = at1970 + 30*second
	if got := hostOf(500, getppid, lookup, true); got != "300@30" {
		t.Errorf("hostOf = %q, want 300@30", got)
	}
	if got := hostOf(501, getppid, lookup, true); got != "" {
		t.Errorf("hostOf an unknown process = %q", got)
	}
	// Elsewhere the parent pid is taken as it is.
	if got := hostOf(500, 300, lookup, false); got != "300@30" {
		t.Errorf("hostOf on macOS and Linux = %q", got)
	}
}
