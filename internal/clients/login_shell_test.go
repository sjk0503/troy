package clients

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The path the Swift tests take (`true` and `false` run through `$SHELL -lic`): run, Locate
// and clientEnvironment with LoginShell on, through a fake login shell (from the first review).
func TestLoginShellPath(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no login shell on Windows")
	}
	s := testSystem(t)
	folder := t.TempDir()
	shellLog := filepath.Join(folder, "shell.log")
	toolLog := filepath.Join(folder, "tool.log")
	elsewhere := filepath.Join(folder, "elsewhere")
	if err := os.Mkdir(elsewhere, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := copyExecutable(filepath.Join(fakeTools, "succeed"), filepath.Join(elsewhere, "succeed-elsewhere")); err != nil {
		t.Fatal(err)
	}
	shell := filepath.Join(folder, "fake-shell")
	// A login shell whose profile prints a banner, sets a profile folder and has one more folder on PATH.
	script := "#!/bin/sh\nprintf '%s\\n' \"$1\" \"$2\" >> " + shellLog + "\necho 'banner from the profile'\nexport CLAUDE_CONFIG_DIR=/work/claude\nPATH=\"$PATH:" + elsewhere + "\"\nexec /bin/sh -c \"$2\"\n"
	if err := os.WriteFile(shell, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	s.LoginShell = true
	s.Env["SHELL"] = shell
	s.Env["TROY_CLIENTS_FAKE_LOG"] = toolLog

	argv := []string{"succeed", "mcp", "add", "troy", "--", "/opt/my tools/troy", "it's", "a&b|c", "mcp"}
	if err := s.run(argv); err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(readText(t, toolLog)); got != `["mcp","add","troy","--","/opt/my tools/troy","it's","a`+"\\"+`u0026b|c","mcp"]` {
		t.Errorf("the tool got %q", got)
	}
	lines := strings.Split(strings.TrimSpace(readText(t, shellLog)), "\n")
	if len(lines) != 2 || lines[0] != "-lic" || lines[1] != `succeed mcp add troy -- '/opt/my tools/troy' 'it'\''s' 'a&b|c' mcp` {
		t.Errorf("the shell got %q", lines)
	}
	// A failing tool: its status and output, the banner included, as the Swift version reports them.
	err := s.run([]string{"fail", "x"})
	if err == nil || err.Error() != "\"fail\" exited with status 1.\nbanner from the profile\nfake tool failed" {
		t.Errorf("failure %v", err)
	}
	// A tool only the login shell finds.
	if got := s.Locate("succeed-elsewhere"); got != filepath.Join(elsewhere, "succeed-elsewhere") {
		t.Errorf("locate %q", got)
	}
	if got := s.Locate("no-such-tool"); got != "" {
		t.Errorf("locate of nothing %q", got)
	}
	// The profile's CLAUDE_CONFIG_DIR.
	if got := s.clientEnvironment()["CLAUDE_CONFIG_DIR"]; got != "/work/claude" {
		t.Errorf("CLAUDE_CONFIG_DIR %q", got)
	}
	guides := s.Guides("/x/troy")
	settled := s.settled(guides[0], s.Env, s.clientEnvironment)
	if settled.Hooks.File != "/work/claude/settings.json" || settled.StatusFile != "/work/claude/.claude.json" {
		t.Errorf("settled %+v %s", settled.Hooks, settled.StatusFile)
	}
}
