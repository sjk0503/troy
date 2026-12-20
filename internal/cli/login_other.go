//go:build !darwin && !linux && !windows

package cli

// loginItem has no place on this system: "Open at login" is not offered.
type loginItem struct{}

func systemLoginItem() (loginItem, error) { return loginItem{}, errLoginUnsupported }

func (loginItem) enabled() bool { return false }

func (loginItem) where() string { return "" }

func (loginItem) set(bool, []string) error { return errLoginUnsupported }
