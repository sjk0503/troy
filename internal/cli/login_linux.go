package cli

import (
	"bufio"
	"bytes"
	"os"
	"path/filepath"
	"strings"

	"github.com/sjk0503/troy/internal/core"
)

// loginMark is a line of every autostart entry Troy writes.
const loginMark = "X-Troy-Login-Item=1"

// loginItem is the autostart entry that starts `troy app` at login.
type loginItem struct {
	// The entry's file.
	path string
}

func systemLoginItem() (loginItem, error) {
	return linuxLoginItem(os.Getenv, core.HomeDir())
}

// linuxLoginItem is where the XDG autostart rules put the entry: $XDG_CONFIG_HOME/autostart,
// else ~/.config/autostart. A relative XDG_CONFIG_HOME is not one, by the same rules.
func linuxLoginItem(getenv func(string) string, home string) (loginItem, error) {
	config := getenv("XDG_CONFIG_HOME")
	if !filepath.IsAbs(config) {
		if home == "" {
			return loginItem{}, errLoginUnsupported
		}
		config = filepath.Join(home, ".config")
	}
	return loginItem{path: filepath.Join(config, "autostart", "troy.desktop")}, nil
}

// enabled reports whether Troy's entry is in place and the desktop has not been told to skip
// it (Hidden=true, or a GNOME setting that turned it off).
func (l loginItem) enabled() bool {
	data, err := os.ReadFile(l.path)
	if err != nil || !bytes.Contains(data, []byte(loginMark)) {
		return false
	}
	lines := bufio.NewScanner(bytes.NewReader(data))
	for lines.Scan() {
		switch strings.TrimSpace(lines.Text()) {
		case "Hidden=true", "X-GNOME-Autostart-enabled=false":
			return false
		}
	}
	return true
}

// where is what a message names: the entry's file.
func (l loginItem) where() string { return l.path }

// set puts the entry in place to run command, or removes it.
func (l loginItem) set(enabled bool, command []string) error {
	return setLoginFile(l.path, enabled, loginMark, autostartEntry(command))
}

// autostartEntry is the desktop entry that runs command at login.
func autostartEntry(command []string) []byte {
	quoted := make([]string, len(command))
	for index, argument := range command {
		quoted[index] = desktopArgument(argument)
	}
	return []byte(`[Desktop Entry]
Type=Application
Name=Troy
Comment=Troy's icon in the system tray
Exec=` + strings.Join(quoted, " ") + `
Terminal=false
NoDisplay=true
X-GNOME-Autostart-enabled=true
` + loginMark + "\n")
}

// desktopArgument quotes an argument for the Exec key of a desktop entry: in double quotes,
// with ", `, $ and \ escaped by a backslash, and % doubled (a field code otherwise). Then the
// whole value is escaped as a string of the file, which doubles each backslash again.
func desktopArgument(argument string) string {
	var quoted strings.Builder
	quoted.WriteByte('"')
	for _, character := range argument {
		switch character {
		case '"', '`', '$', '\\':
			quoted.WriteByte('\\')
			quoted.WriteRune(character)
		case '%':
			quoted.WriteString("%%")
		case '\n', '\r', '\t':
			quoted.WriteByte(' ')
		default:
			quoted.WriteRune(character)
		}
	}
	quoted.WriteByte('"')
	return strings.ReplaceAll(quoted.String(), `\`, `\\`)
}
