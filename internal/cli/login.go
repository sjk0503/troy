package cli

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
)

// Starting `troy app` when the person logs in: "Open at login" in the icon's menu and
// `troy app --login on|off`. Each system keeps the entry where its own settings show it:
//
//   - macOS: a launch agent, ~/Library/LaunchAgents/dev.troy.app.plist (login_darwin.go),
//     listed in System Settings under General, Login Items.
//   - Windows: the value "Troy" of HKEY_CURRENT_USER\Software\Microsoft\Windows\CurrentVersion\Run
//     (login_windows.go), listed in Settings under Apps, Startup.
//   - Linux: an autostart entry, $XDG_CONFIG_HOME/autostart/troy.desktop (login_linux.go), which
//     the desktops that follow the XDG autostart rules start.
//
// The entry runs `troy --db <database> app --no-open`: the icon without a window, on the
// database it was set up for. Every entry carries a mark of Troy's, and only a marked entry is
// changed or removed; the installers remove a marked entry on --uninstall.

// errLoginUnsupported is what a system without a known place for login items answers.
var errLoginUnsupported = errors.New("this system has no place Troy knows for programs started at login")

// loginCommand is what the entry runs: the program and its arguments.
func loginCommand(program, database string) []string {
	return []string{program, "--db", database, "app", "--no-open"}
}

// loginProgram is this program as the entry should name it: the running binary, with links
// resolved, so the entry keeps working when a link to it moves.
func loginProgram() (string, error) {
	program, err := os.Executable()
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(program); err == nil {
		program = resolved
	}
	return program, nil
}

// setLoginFile writes content to path, which the system reads at login, or removes it. A file
// that is there without mark is someone else's: it is neither replaced nor removed.
func setLoginFile(path string, enabled bool, mark string, content []byte) error {
	existing, err := os.ReadFile(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		if !enabled {
			return nil
		}
	case err != nil:
		return err
	case !bytes.Contains(existing, []byte(mark)):
		return errors.New(path + " was not written by Troy, so it is left as it is")
	case !enabled:
		return os.Remove(path)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	// Written under another name and renamed, so the system never reads half a file.
	partial, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	defer os.Remove(partial.Name())
	if _, err := partial.Write(content); err != nil {
		partial.Close()
		return err
	}
	if err := partial.Chmod(0o644); err != nil {
		partial.Close()
		return err
	}
	if err := partial.Close(); err != nil {
		return err
	}
	return os.Rename(partial.Name(), path)
}
