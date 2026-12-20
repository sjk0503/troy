//go:build !windows

package remote

import "os"

// restrictToOwner leaves the file at path readable and writable by its owner and by nobody
// else.
func restrictToOwner(path string) error {
	return os.Chmod(path, 0o600)
}
