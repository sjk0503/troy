package cli

import (
	"errors"
	"strings"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// The key below HKEY_CURRENT_USER whose values Windows runs at sign-in, and Troy's value.
const (
	loginRunKey   = `Software\Microsoft\Windows\CurrentVersion\Run`
	loginRunValue = "Troy"
)

// loginMark ends the command line of every Run value Troy writes. The command is all the
// value holds, so the mark is its last arguments.
const loginMark = " app --no-open"

// loginItem is the Run value that starts `troy app` at sign-in.
type loginItem struct {
	// The key below HKEY_CURRENT_USER; tests use one of their own.
	key string
}

func systemLoginItem() (loginItem, error) { return loginItem{key: loginRunKey}, nil }

// enabled reports whether Troy's value is there. Whether Settings turned it off (under Apps,
// Startup) is kept elsewhere by Windows; then the value is there and does not run.
func (l loginItem) enabled() bool {
	value, found := l.read()
	return found && strings.HasSuffix(value, loginMark)
}

// where is what a message names: the key and the value.
func (l loginItem) where() string {
	return `HKEY_CURRENT_USER\` + l.key + `, value "` + loginRunValue + `"`
}

// set writes the value to run command, or deletes it. A value of that name that Troy did not
// write is left as it is.
func (l loginItem) set(enabled bool, command []string) error {
	value, found := l.read()
	if found && !strings.HasSuffix(value, loginMark) {
		return errors.New(l.where() + " was not written by Troy, so it is left as it is")
	}
	if !enabled {
		if !found {
			return nil
		}
		key, err := registry.OpenKey(registry.CURRENT_USER, l.key, registry.SET_VALUE)
		if err != nil {
			return err
		}
		defer key.Close()
		return key.DeleteValue(loginRunValue)
	}
	key, _, err := registry.CreateKey(registry.CURRENT_USER, l.key, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer key.Close()
	return key.SetStringValue(loginRunValue, windows.ComposeCommandLine(command))
}

func (l loginItem) read() (string, bool) {
	key, err := registry.OpenKey(registry.CURRENT_USER, l.key, registry.QUERY_VALUE)
	if err != nil {
		return "", false
	}
	defer key.Close()
	value, _, err := key.GetStringValue(loginRunValue)
	if err != nil {
		return "", false
	}
	return value, true
}
