package mcp

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/sjk0503/troy/internal/core"
)

// What the working context is made of when nothing is said. (New with the port: the Swift
// version read these from Foundation, and each system has its own way here.)

// The folder the process runs in is the one the person typed, where the system keeps that.
func TestRuntimeCurrentDirectoryPrefersThePathThatWasTyped(t *testing.T) {
	real := realPath(t.TempDir())
	target := filepath.Join(real, "target")
	check(t, os.Mkdir(target, 0o755))
	link := filepath.Join(real, "link")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("this account cannot make links here: %v", err)
	}
	t.Chdir(link)
	if runtime.GOOS == "windows" {
		// Windows has no $PWD: the working directory of the process is all there is.
		t.Setenv("PWD", fixedPath("elsewhere"))
		expect(t, sameFolder(CurrentDirectory(), target), "the working directory of the process: %s", CurrentDirectory())
		return
	}
	// $PWD names the same folder under the name that was typed: that one is kept, so a
	// project linked to the path with the link in it still matches.
	equal(t, CurrentDirectory(), link)
	// A $PWD that names another folder, or none, does not count.
	t.Setenv("PWD", real)
	equal(t, CurrentDirectory(), target)
	t.Setenv("PWD", "target")
	equal(t, CurrentDirectory(), target)
}

func TestRuntimeDefaultsAreThisProcess(t *testing.T) {
	folder := realPath(t.TempDir())
	t.Chdir(folder)
	t.Setenv("TROY_PROJECT", " from the environment ")
	runtime := NewRuntime(memoryStore(t, ""), RuntimeOptions{})
	expect(t, sameFolder(runtime.WorkingDirectory, folder), "the working folder: %s", runtime.WorkingDirectory)
	equal(t, runtime.Home, core.HomeDir())
	equal(t, runtime.named(""), "from the environment")
	equal(t, runtime.named(" given "), "given")
	expect(t, runtime.Usage != nil && runtime.Usage.ProjectID == nil && runtime.Usage.Detail() == "{}", "a note of its own")
	// An environment that is given is the whole environment.
	empty := NewRuntime(memoryStore(t, ""), RuntimeOptions{Environment: map[string]string{}})
	equal(t, empty.named(""), "")
}

func TestRuntimeEnvironmentNames(t *testing.T) {
	environment := map[string]string{"TROY_AGENT": "me/1", "Troy_Project": "shop"}
	equal(t, environmentValue(environment, "TROY_AGENT"), "me/1")
	equal(t, environmentValue(environment, "TROY_TRACE"), "")
	// Windows matches names without regard to case; the other systems do not.
	want := ""
	if runtime.GOOS == "windows" {
		want = "shop"
	}
	equal(t, environmentValue(environment, "TROY_PROJECT"), want)
	t.Setenv("TROY_TEST_VALUE", "a=b")
	equal(t, processEnvironment()["TROY_TEST_VALUE"], "a=b")
}

// The server takes its label, its project and its trace file from the environment it is given.
func TestRuntimeTraceNamesMethodsAndNothingTyped(t *testing.T) {
	trace := filepath.Join(t.TempDir(), "trace.txt")
	h := newHarness(t, harnessOptions{environment: map[string]string{"TROY_TRACE": trace}})
	project := h.newProject("Traced")
	h.rpc("initialize", args{"protocolVersion": "2025-06-18", "clientInfo": args{"name": "x"}})
	h.raw(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	h.rpc("tools/call", args{
		"name": "troy_save", "arguments": args{"project": project, "kind": "note", "title": "A secret title"},
		"_meta": args{"io.modelcontextprotocol/protocolVersion": "2026-07-28"},
	})
	h.raw(`{"jsonrpc":"2.0","id":9,"method":5}`)
	h.raw(`{"jsonrpc":"2.0","id":9,"result":{}}`)
	h.raw(`not json`)
	lines := splitLines(string(must(os.ReadFile(trace))(t)))
	if len(lines) != 5 || lines[4] != "" {
		t.Fatalf("want four lines, got %q", lines)
	}
	stamp := len("2026-12-02T16:20:00Z ")
	for index, want := range []string{"initialize [2025-06-18]", "notifications/initialized", "tools/call troy_save [2026-07-28]", "?"} {
		line := lines[index]
		expect(t, len(line) > stamp && line[10] == 'T' && line[stamp-2] == 'Z', "a line starts with the moment in UTC: %s", line)
		equal(t, line[min(stamp, len(line)):], want)
	}
}
