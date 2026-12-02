//go:build !darwin && !windows

package core

import (
	"os"
	"os/user"
)

func systemHomeDir() string {
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return home
	}
	if account, err := user.Current(); err == nil {
		return account.HomeDir
	}
	return ""
}

func defaultDatabasePath(environment func(string) string, home string) string {
	return databasePathXDG(environment, home)
}
