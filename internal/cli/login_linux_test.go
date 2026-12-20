package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLinuxLoginItemPlace(t *testing.T) {
	env := func(values map[string]string) func(string) string {
		return func(name string) string { return values[name] }
	}
	for _, c := range []struct {
		env  map[string]string
		home string
		want string
	}{
		{map[string]string{"XDG_CONFIG_HOME": "/home/me/cfg"}, "/home/me", "/home/me/cfg/autostart/troy.desktop"},
		{map[string]string{}, "/home/me", "/home/me/.config/autostart/troy.desktop"},
		{map[string]string{"XDG_CONFIG_HOME": "relative"}, "/home/me", "/home/me/.config/autostart/troy.desktop"},
	} {
		item, err := linuxLoginItem(env(c.env), c.home)
		if err != nil || item.path != c.want {
			t.Errorf("%v: %q, %v", c.env, item.path, err)
		}
	}
	if _, err := linuxLoginItem(env(nil), ""); err == nil {
		t.Error("a place without a home folder")
	}
}

// The autostart entry runs the command as it is, whatever its folders are called, and the
// desktop's own switch for it counts.
func TestAutostartEntry(t *testing.T) {
	item := loginItem{path: filepath.Join(t.TempDir(), "autostart", "troy.desktop")}
	if item.enabled() {
		t.Fatal("enabled before anything was written")
	}
	command := loginCommand("/home/me/my apps/troy", `/home/me/100% "real"/$HOME\troy.db`)
	check(t, item.set(true, command))
	if !item.enabled() {
		t.Fatal("not enabled")
	}
	data, err := os.ReadFile(item.path)
	check(t, err)
	contains(t, string(data), "\nExec=\"/home/me/my apps/troy\" \"--db\" \"/home/me/100%% \\\\\"real\\\\\"/\\\\$HOME\\\\\\\\troy.db\" \"app\" \"--no-open\"\n")
	contains(t, string(data), "\n"+loginMark+"\n")

	for _, off := range []string{"Hidden=true", "X-GNOME-Autostart-enabled=false"} {
		check(t, os.WriteFile(item.path, []byte(strings.Replace(string(data), "Terminal=false", off, 1)), 0o644))
		if item.enabled() {
			t.Errorf("enabled with %s", off)
		}
	}
	check(t, item.set(false, nil))
	if _, err := os.Stat(item.path); !os.IsNotExist(err) {
		t.Fatal("not removed")
	}
}

func TestAppLoginOnAndOff(t *testing.T) {
	config := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", config)
	database := filepath.Join(t.TempDir(), "troy.db")
	result := troy(t, "--db", database, "app", "--login", "on")
	if result.status != 0 {
		t.Fatalf("status %d: %s", result.status, result.stderr)
	}
	path := filepath.Join(config, "autostart", "troy.desktop")
	contains(t, result.stdout, "Troy's icon now starts when you log in ("+path+").")
	data, err := os.ReadFile(path)
	check(t, err)
	contains(t, string(data), `"--db" "`+database+`" "app" "--no-open"`)
	result = troy(t, "--db", database, "app", "--login", "OFF")
	if result.status != 0 || !strings.Contains(result.stdout, "Troy no longer starts when you log in.") {
		t.Fatalf("status %d: %s %s", result.status, result.stdout, result.stderr)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("not removed")
	}
}

// Without a desktop there is no place for the icon: at login `troy app` gives up quietly once
// it has waited.
func TestAppWithoutADesktop(t *testing.T) {
	t.Setenv("DISPLAY", "")
	t.Setenv("WAYLAND_DISPLAY", "")
	patience, retry := loginPatience, loginRetry
	loginPatience, loginRetry = 0, 0
	defer func() { loginPatience, loginRetry = patience, retry }()
	database := filepath.Join(t.TempDir(), "troy.db")
	result := troy(t, "--db", database, "app", "--no-open")
	if result.status != 0 {
		t.Fatalf("status %d: %s", result.status, result.stderr)
	}
	contains(t, result.stdout, "This desktop has no place for Troy's icon")
}
