package core

import "os"

// HomeDir is the person's home folder, the one `~` stands for. Empty when it cannot be told.
//
//   - macOS: the home folder of the user's account (what the Swift version's NSHomeDirectory
//     gave), and $HOME only when the account has none.
//   - Linux: $HOME, else the account's home folder.
//   - Windows: %USERPROFILE%.
func HomeDir() string {
	if homeOverride != nil {
		return homeOverride()
	}
	return systemHomeDir()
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
	return defaultDatabasePath(os.Getenv, HomeDir())
}
