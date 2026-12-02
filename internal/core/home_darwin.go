//go:build darwin

package core

import (
	"os"
	"os/user"
)

func systemHomeDir() string {
	if account, err := user.Current(); err == nil && account.HomeDir != "" {
		return account.HomeDir
	}
	return os.Getenv("HOME")
}

func defaultDatabasePath(environment func(string) string, home string) string {
	return databasePathMacOS(home)
}
