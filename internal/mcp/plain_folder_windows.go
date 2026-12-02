//go:build windows

package mcp

import (
	"os"
	"syscall"
)

// markedHidden reports whether the file system marks the folder at path hidden: the
// attribute Explorer shows as "Hidden". A link is asked about itself, not about its target.
func markedHidden(path string) bool {
	info, err := os.Lstat(path)
	if err != nil {
		return false
	}
	attributes, ok := info.Sys().(*syscall.Win32FileAttributeData)
	return ok && attributes.FileAttributes&syscall.FILE_ATTRIBUTE_HIDDEN != 0
}
