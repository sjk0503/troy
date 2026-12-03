//go:build unix

package core

import (
	"os"
	"path/filepath"
	"strings"
)

// hostPaths is the path style of the system this build runs on.
var hostPaths = posixPaths

func pathExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// canonicalFolder: see CanonicalFolder. The Swift rule, step for step: realpath, then the file
// system's own spelling of the result.
func canonicalFolder(path string) string { return canonicalFrom(path, 0) }

func canonicalFrom(path string, depth int) string {
	// An existing path is resolved as typed first: `..` right after a symlink leaves the
	// symlink's target, which textual clean-up would get wrong.
	expanded := ExpandTilde(path)
	if depth < 16 && strings.HasPrefix(expanded, "/") && pathExists(expanded) {
		if real, err := filepath.EvalSymlinks(expanded); err == nil {
			if clean, ok := posixPaths.normalize(real); ok {
				if typed, _ := posixPaths.normalize(expanded); clean != typed {
					return canonicalFrom(clean, depth+1)
				}
			}
		}
	}
	normalized, err := normalizeDirectory(path)
	if err != nil {
		return path
	}
	existing := normalized
	var rest []string
	for existing != "/" {
		if pathExists(existing) {
			break
		}
		rest = append([]string{posixPaths.lastComponent(existing)}, rest...)
		existing = posixPaths.parent(existing)
	}
	// realpath resolves every symlink, the last component's too, which the file system's own
	// spelling leaves alone; the spelling then fixes case and firmlinks.
	resolved := existing
	if real, err := filepath.EvalSymlinks(existing); err == nil {
		resolved = real
	}
	base, ok := fileSystemSpelling(resolved)
	if !ok || !strings.HasPrefix(base, "/") {
		return normalized
	}
	if joined, ok := posixPaths.normalize(posixPaths.join(base, rest)); ok {
		return joined
	}
	return normalized
}
