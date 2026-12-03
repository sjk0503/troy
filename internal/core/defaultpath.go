package core

import "strings"

// Where the database lives on each system, as plain functions of the environment and the home
// folder, so every system's rule is tested on every system.

// defaultDatabasePath picks the rule of a system by its GOOS name.
func defaultDatabasePath(system string, environment func(string) string, home string) string {
	switch system {
	case "darwin", "ios":
		return databasePathMacOS(home)
	case "windows":
		return databasePathWindows(environment, home)
	}
	return databasePathXDG(environment, home)
}

// macOS: ~/Library/Application Support/Troy/troy.db, where the Swift version kept it.
func databasePathMacOS(home string) string {
	return strings.TrimRight(home, "/") + "/Library/Application Support/Troy/troy.db"
}

// Windows: %LOCALAPPDATA%\Troy\troy.db; without the variable, the place it normally names.
func databasePathWindows(environment func(string) string, home string) string {
	base := strings.TrimRight(environment("LOCALAPPDATA"), `\/`)
	if base == "" {
		base = strings.TrimRight(home, `\/`) + `\AppData\Local`
	}
	return base + `\Troy\troy.db`
}

// Linux and the other Unix systems: $XDG_DATA_HOME/troy/troy.db. The variable counts only when
// it holds an absolute path, as the XDG base directory specification says; otherwise
// ~/.local/share stands in for it.
func databasePathXDG(environment func(string) string, home string) string {
	base := environment("XDG_DATA_HOME")
	if !strings.HasPrefix(base, "/") {
		base = strings.TrimRight(home, "/") + "/.local/share"
	}
	return strings.TrimRight(base, "/") + "/troy/troy.db"
}
