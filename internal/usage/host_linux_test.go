package usage

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

func TestParseProcStat(t *testing.T) {
	fields := " S 42 1 1 0 -1 4194560 100 0 0 0 1 2 0 0 20 0 1 0 98765 1000 100"
	// The name runs to the last ")": it may hold spaces and parentheses itself.
	parent, name, ticks, ok := parseProcStat("1234 (a b) c)" + fields)
	if !ok || parent != 42 || name != "a b) c" || ticks != 98765 {
		t.Errorf("parseProcStat = %d %q %d %v", parent, name, ticks, ok)
	}
	if _, _, _, ok := parseProcStat("1234 (short) S 1"); ok {
		t.Error("a short line parsed")
	}
	if seconds, ok := parseBootTime("cpu 1 2 3\nbtime 1700000000\nprocesses 5\n"); !ok || seconds != 1700000000 {
		t.Errorf("btime = %d %v", seconds, ok)
	}
	auxv := []byte{}
	put := func(v uint64) {
		for i := range 8 {
			auxv = append(auxv, byte(v>>(8*i)))
		}
	}
	put(6)
	put(4096)
	put(17)
	put(250)
	put(0)
	put(0)
	if runtime.GOARCH == "amd64" || runtime.GOARCH == "arm64" {
		if ticks := parseAuxvClockTicks(auxv, 8); ticks != 250 {
			t.Errorf("AT_CLKTCK = %d", ticks)
		}
	}
}

// The start of a process must not move when the wall clock does: btime in /proc/stat is
// recomputed from the wall clock on every read, so it is not part of the value when the boot
// can be named.
func TestLinuxStartDoesNotDependOnBtime(t *testing.T) {
	btimes := []int64{1_700_000_000, 1_700_000_437}
	values := []string{}
	for _, seconds := range btimes {
		btime := func() (int64, bool) { return seconds, true }
		facts, ok := linuxProcessFacts(10, "node", "/usr/bin/node", 12_345, 100, "cf120f33", btime)
		if !ok {
			t.Fatal("no facts")
		}
		values = append(values, facts.startText())
	}
	if values[0] != values[1] || values[0] != "cf120f33+123" {
		t.Errorf("start texts %q", values)
	}
	if got := host(10, func(int32) *ProcessFacts {
		facts, _ := linuxProcessFacts(1, "node", "", 12_345, 100, "cf120f33", nil)
		return facts
	}); got != "10@cf120f33+123" {
		t.Errorf("host = %q", got)
	}
	// Without a boot id: btime plus the seconds since boot, as before.
	facts, ok := linuxProcessFacts(10, "node", "", 12_345, 100, "", func() (int64, bool) { return 1_700_000_000, true })
	if !ok || facts.StartSeconds != 1_700_000_123 || facts.Boot != "" || facts.startText() != "1700000123" {
		t.Errorf("facts without a boot id = %+v", facts)
	}
	if _, ok := linuxProcessFacts(10, "node", "", 12_345, 100, "", func() (int64, bool) { return 0, false }); ok {
		t.Error("facts without a boot id and without btime")
	}
	for text, want := range map[string]string{
		"cf120f33-0236-4738-b3fa-5d393481b1bf\n": "cf120f33",
		"":                                       "", "cf12": "", "XYZ00000-1111": "",
	} {
		if got := parseBootID(text); got != want {
			t.Errorf("parseBootID(%q) = %q, want %q", text, got, want)
		}
	}
}

// A shell started through a script's "#!" line has the script as its comm; it is still a shell.
func TestLinuxScriptShellIsALauncher(t *testing.T) {
	cases := []struct {
		comm, exe, want string
	}{
		{"session-start.s", "/usr/bin/dash", "dash"},
		{"hook.sh", "/usr/bin/bash (deleted)", "bash"},
		{"bash", "/usr/bin/bash", "bash"},
		{"node", "/usr/bin/node", "node"},
		{"claude", "", "claude"},
		{"session-start.s", "", "session-start.s"},
	}
	for _, c := range cases {
		facts, ok := linuxProcessFacts(1, c.comm, c.exe, 0, 100, "cf120f33", nil)
		if !ok || facts.Name != c.want {
			t.Errorf("name of comm %q exe %q = %+v, want %q", c.comm, c.exe, facts, c.want)
		}
	}
}

// The real lookup, through a "#!/bin/sh" script: the script's shell is skipped and the host is
// this test process, as it is when the same script runs as "sh script".
func TestLinuxHostThroughAShebangScript(t *testing.T) {
	if os.Getenv("TROY_USAGE_HOST_HELPER") == "1" {
		fmt.Printf("host=%s\n", HostProcess())
		return
	}
	if _, err := os.Stat("/bin/sh"); err != nil {
		t.Skip("no /bin/sh")
	}
	self, err := os.Executable()
	if err != nil {
		t.Skip(err)
	}
	script := filepath.Join(t.TempDir(), "session-start.sh")
	// "true" after the helper keeps the shell from replacing itself with the last command.
	body := "#!/bin/sh\n'" + self + "' -test.run='^TestLinuxHostThroughAShebangScript$'\ntrue\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	want := "host=" + strconv.Itoa(os.Getpid()) + "@"
	for _, command := range [][]string{{script}, {"/bin/sh", script}} {
		cmd := exec.Command(command[0], command[1:]...)
		cmd.Env = append(os.Environ(), "TROY_USAGE_HOST_HELPER=1")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %v\n%s", command, err, out)
		}
		if !strings.Contains(string(out), want) {
			t.Errorf("%v: want %s..., got\n%s", command, want, out)
		}
	}
}
