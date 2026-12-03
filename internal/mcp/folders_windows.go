//go:build windows

package mcp

import (
	"path/filepath"
	"strings"

	"github.com/sjk0503/troy/internal/core"
)

// normalized is a path cleaned as text: `.` and `..` resolved, `/` written as `\`, the drive
// letter in upper case, no trailing separator except for a drive root. A path that is not
// absolute (no drive and no share) is returned as it is.
func normalized(path string) string {
	clean, err := core.NormalizeFolder(path)
	if err != nil {
		return path
	}
	return clean
}

// isAbsolutePath reports whether a path starts at a drive (`C:\`, `C:/`) or a share.
func isAbsolutePath(path string) bool { return filepath.IsAbs(path) }

// parentFolder is the folder a path lies in. A drive root and a share root are their own
// parent, and a path that is not absolute has none (the result is empty).
func parentFolder(path string) string {
	clean, err := core.NormalizeFolder(path)
	if err != nil {
		return ""
	}
	if core.IsRootFolder(clean) {
		return clean
	}
	parent, err := core.NormalizeFolder(filepath.Dir(clean))
	if err != nil {
		return ""
	}
	return parent
}

// joinFolder is the path of name inside the folder base.
func joinFolder(base, name string) string {
	if strings.HasSuffix(base, `\`) || strings.HasSuffix(base, "/") {
		return base + name
	}
	return base + `\` + name
}
