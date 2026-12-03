//go:build windows

package core

import (
	"os"
	"strings"

	"golang.org/x/sys/windows"
)

// hostPaths is the path style of the system this build runs on.
var hostPaths = windowsPaths

func pathExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// canonicalFolder: see CanonicalFolder. Windows resolves `.` and `..` as text before it asks
// the file system, so the path is cleaned first; then the closest existing ancestor is asked
// for its final name, which has symlinks, junctions and mapped drives resolved and every
// component in its long form and true case.
func canonicalFolder(path string) string {
	normalized, err := normalizeDirectory(path)
	if err != nil {
		return path
	}
	existing := normalized
	var rest []string
	for !windowsPaths.isRoot(existing) {
		if pathExists(existing) {
			break
		}
		rest = append([]string{windowsPaths.lastComponent(existing)}, rest...)
		existing = windowsPaths.parent(existing)
	}
	final, ok := finalPathName(existing)
	if !ok {
		return normalized
	}
	base, ok := windowsPaths.normalize(final)
	if !ok {
		return normalized
	}
	if joined, ok := windowsPaths.normalize(windowsPaths.join(base, rest)); ok {
		return joined
	}
	return normalized
}

// finalPathName asks Windows for the name of what a clean absolute path leads to
// (GetFinalPathNameByHandle), as `\\?\C:\...` or `\\?\UNC\server\share\...`.
func finalPathName(path string) (string, bool) {
	name, err := windows.UTF16PtrFromString(extendedLengthPath(path))
	if err != nil {
		return "", false
	}
	// No access is asked for: the handle is only there to be asked its name.
	// FILE_FLAG_BACKUP_SEMANTICS is what opens a folder.
	handle, err := windows.CreateFile(
		name, 0, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil,
		windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return "", false
	}
	defer windows.CloseHandle(handle)
	buffer := make([]uint16, 512)
	for attempt := 0; attempt < 4; attempt++ {
		// Flags 0: the normalized name, with a drive letter.
		length, err := windows.GetFinalPathNameByHandle(handle, &buffer[0], uint32(len(buffer)), 0)
		if err != nil || length == 0 {
			return "", false
		}
		if int(length) < len(buffer) {
			return windows.UTF16ToString(buffer[:length]), true
		}
		// Too small: the length is then the size needed, the closing NUL included.
		buffer = make([]uint16, int(length)+1)
	}
	return "", false
}

// extendedLengthPath puts `\\?\` in front of a clean absolute path, so that its length is not
// limited to 260 characters.
func extendedLengthPath(path string) string {
	if strings.HasPrefix(path, `\\`) {
		return `\\?\UNC\` + path[2:]
	}
	return `\\?\` + path
}
