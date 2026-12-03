package clients

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func runTool(t *testing.T, tool string, args ...string) string {
	t.Helper()
	output, _ := exec.Command(tool, args...).CombinedOutput()
	return string(output)
}

// An access rule set on the file itself goes to the file that replaces it (Swift
// theFilesAccessRulesAreKept), and so does one the file inherited from a rule its folder no
// longer has, while a rule the folder hands to new files does not reach the replacement.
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
	// The spare file got the deny rule too; Troy takes it off again and removes the spare
	// (review of file replacement, 6).
	if matches, _ := filepath.Glob(file + ".troy-*-*"); len(matches) != 0 {
		t.Errorf("left behind: %v", matches)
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

// The spare is a new file, as in the Swift version: it takes the old file's mode, also one
// its owner may not write.
func TestReplaceDarwinModeIsKept(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.json")
	writeText(t, file, "old")
	if err := os.Chmod(file, 0o400); err != nil {
		t.Fatal(err)
	}
	if err := replaceFile(diskFS{}, file, []byte("new"), []byte("old"), true, "f", true, nil); err != nil {
		t.Fatal(err)
	}
	if info, _ := os.Stat(file); info.Mode().Perm() != 0o400 {
		t.Errorf("mode %v", info.Mode())
	}
	if readText(t, file) != "new" {
		t.Error("content")
	}
}

// An entry the file inherited from its folder, whose rule the folder no longer has, stays:
// the replacement has neither less nor more than the old file.
func TestReplaceDarwinAnInheritedRuleStays(t *testing.T) {
	s := testSystem(t)
	home := t.TempDir()
	runTool(t, "/bin/chmod", "+a", "everyone allow read,file_inherit", home)
	file := filepath.Join(home, "hooks.json")
	writeText(t, file, "{}")
	runTool(t, "/bin/chmod", "-N", home)
	before := runTool(t, "/bin/ls", "-le", file)
	if !strings.Contains(before, "inherited allow read") {
		t.Skip("this volume keeps no access lists: " + before)
	}
	if change, _, err := s.AddHook(HooksPlace{File: file}, testBinary("x")); err != nil || change != HookAdded {
		t.Fatal(change, err)
	}
	after := runTool(t, "/bin/ls", "-le", file)
	if !strings.Contains(after, "everyone inherited allow read") {
		t.Errorf("the inherited rule is gone:\n%s", after)
	}
	list, err := readFilesec(file)
	if err != nil || aclPart(list) == nil {
		t.Errorf("getattrlist reads no list: %v", err)
	}
}

// What JSONSerialization writes on this Mac with prettyPrinted, sortedKeys and
// withoutEscapingSlashes, asked through JavaScript for Automation, is what prettyJSON writes.
func TestDarwinFoundationWritesJSONLikePrettyJSON(t *testing.T) {
	input := `{"Theme":"dark","mcpServers":{"server10":{},"server9":{"args":["mcp"],"command":"/x/troy"},"GitHub":{"env":{}},"filesystem":{"n":1.5},"A":true,"a":null,"Ab":1,"aB":2,"x01":3,"x1":4,"B":5},"list":[],"b":"/x\u00e9\n\t\u0001"}`
	script := `ObjC.import('Foundation'); function run(argv) { var d = $(argv[0]).dataUsingEncoding($.NSUTF8StringEncoding); var o = $.NSJSONSerialization.JSONObjectWithDataOptionsError(d, 0, null); var out = $.NSJSONSerialization.dataWithJSONObjectOptionsError(o, 1 | 2 | 8, null); return $.NSString.alloc.initWithDataEncoding(out, $.NSUTF8StringEncoding).js; }`
	output, err := exec.Command("/usr/bin/osascript", "-l", "JavaScript", "-e", script, input).Output()
	if err != nil {
		t.Skip("osascript:", err)
	}
	foundation := strings.TrimSuffix(string(output), "\n")
	root, _ := parseObject([]byte(input))
	if got := prettyJSON(root); got != foundation {
		t.Errorf("Foundation writes\n%s\nprettyJSON writes\n%s", foundation, got)
	}
	t.Logf("Foundation:\n%s", foundation)
}
