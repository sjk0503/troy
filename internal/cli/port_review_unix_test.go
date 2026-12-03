//go:build !windows

// Windows has no permission bits for other accounts: a file there takes the access list of
// its folder, so this test is for the other systems.

package cli

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// `troy export --out` kept no permissions: it made every file 0644, an existing private one
// and a new one under a strict umask alike.
func TestPortReviewExportKeepsThePermissionsOfTheFile(t *testing.T) {
	folder := workFolder(t)
	database := filepath.Join(folder, "troy.db")
	succeeded(t, troy(t, "--db", database, "demo"))
	private := filepath.Join(folder, "private.md")
	check(t, os.WriteFile(private, []byte("old"), 0o600))
	check(t, os.Chmod(private, 0o600))
	succeeded(t, troy(t, "--db", database, "export", "--out", private))
	info, err := os.Stat(private)
	check(t, err)
	expect(t, info.Mode().Perm() == 0o600, "an existing private file stays private: %v", info.Mode().Perm())

	old := syscall.Umask(0o077)
	defer syscall.Umask(old)
	fresh := filepath.Join(folder, "fresh.md")
	succeeded(t, troy(t, "--db", database, "export", "--out", fresh))
	info, err = os.Stat(fresh)
	check(t, err)
	expect(t, info.Mode().Perm() == 0o600, "a new file follows the umask: %v", info.Mode().Perm())
}
