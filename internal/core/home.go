package core

import (
	"os"
	"os/user"
	"runtime"
)

// HomeDir is the person's home folder, the one `~` stands for. Empty when it cannot be told.
//
// It is $HOME (on Windows %USERPROFILE%), and the home folder of the account only when that is
// not set. The Swift version asked NSHomeDirectory, which goes by the account and does not
// look at $HOME. The two differ only for a process whose HOME was pointed somewhere else on
// purpose, a test or a sandbox, and such a process gets the home folder it was given: it must
// never end up in the person's real database.
func HomeDir() string {
	if homeOverride != nil {
		return homeOverride()
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return home
	}
	if account, err := user.Current(); err == nil {
		return account.HomeDir
	}
	return ""
}

// Replaces the home folder in tests.
var homeOverride func() string

// DefaultPath is where the database lives unless told otherwise: `$TROY_DB` when set, else
//
//   - macOS: ~/Library/Application Support/Troy/troy.db
//   - Windows: %LOCALAPPDATA%\Troy\troy.db
//   - Linux: $XDG_DATA_HOME/troy/troy.db, which defaults to ~/.local/share/troy/troy.db
func DefaultPath() string {
	if custom := os.Getenv("TROY_DB"); custom != "" {
		return ExpandTilde(custom)
	}
	return defaultDatabasePath(runtime.GOOS, os.Getenv, HomeDir())
}
