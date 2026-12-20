package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The launch agent runs the command as it is, once at login, and only Troy's agent counts.
func TestLaunchAgent(t *testing.T) {
	item := loginItem{path: filepath.Join(t.TempDir(), "LaunchAgents", loginAgentLabel+".plist")}
	if item.enabled() {
		t.Fatal("enabled before anything was written")
	}
	command := loginCommand("/Users/me/my apps/troy", "/Users/me/R&D <x>/troy.db")
	check(t, item.set(true, command))
	if !item.enabled() {
		t.Fatal("not enabled")
	}
	data, err := os.ReadFile(item.path)
	check(t, err)
	text := string(data)
	for _, part := range []string{
		"<string>/Users/me/my apps/troy</string>",
		"<string>/Users/me/R&amp;D &lt;x&gt;/troy.db</string>",
		"<string>app</string>\n    <string>--no-open</string>",
		"<key>Label</key><string>dev.troy.app</string>",
		"<key>RunAtLoad</key><true/>",
		loginMark,
	} {
		contains(t, text, part)
	}
	if strings.Contains(text, "KeepAlive") {
		t.Error("launchd would start Troy again after Quit")
	}
	if plutil, err := exec.LookPath("plutil"); err == nil {
		if output, err := exec.Command(plutil, "-lint", item.path).CombinedOutput(); err != nil {
			t.Errorf("plutil: %v: %s", err, output)
		}
	}
	check(t, item.set(false, nil))
	if _, err := os.Stat(item.path); !os.IsNotExist(err) {
		t.Fatal("not removed")
	}
}
