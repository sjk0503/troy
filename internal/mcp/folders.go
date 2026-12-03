package mcp

import (
	"os"

	"github.com/sjk0503/troy/internal/core"
)

// Folder paths as text. What differs between the systems is in folders_unix.go and
// folders_windows.go: how a path is cleaned, what its parent is, and when it is absolute.
// Comparing, containment and the one spelling a file system has for a folder come from
// internal/core.

// pathExists reports whether something is at path. A link counts when what it leads to is there.
func pathExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// isFolder reports whether path is a folder, or a link to one.
func isFolder(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// realPath is the path with every link resolved, as the file system spells it. The path
// itself when it does not exist.
func realPath(path string) string {
	if !pathExists(path) {
		return path
	}
	return core.CanonicalFolder(path)
}

// folderReference is a project reference that names a folder, made absolute and clean.
// ok is false for ids and names.
func folderReference(reference string) (folder string, ok bool) {
	text := trimmed(reference)
	if !core.IsFolderReference(text) {
		return "", false
	}
	return resolved(core.ExpandTilde(text)), true
}

// resolved is an absolute path as the file system reads it: the real path of the path as
// typed when it exists, because `..` right after a link leaves the link's target, not the
// folder the link sits in. Only a path that does not exist is cleaned up as text.
func resolved(absolute string) string {
	if pathExists(absolute) {
		if real := realPath(absolute); isAbsolutePath(real) {
			return normalized(real)
		}
	}
	return normalized(absolute)
}
