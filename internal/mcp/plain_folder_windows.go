//go:build windows

package mcp

import (
	"os"
	"syscall"

	"golang.org/x/sys/windows"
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

// placesOfThisSystem returns the cloud-drive folders Windows names (OneDrive sets these
// variables for a personal and a work account) and the Desktop and Documents folders as
// Windows reports them, which OneDrive's folder backup moves into its own folder.
func placesOfThisSystem() (cloudRoots, knownHolders []string) {
	for _, name := range []string{"OneDrive", "OneDriveConsumer", "OneDriveCommercial"} {
		if value := os.Getenv(name); value != "" {
			cloudRoots = append(cloudRoots, value)
		}
	}
	for _, id := range []*windows.KNOWNFOLDERID{windows.FOLDERID_Desktop, windows.FOLDERID_Documents} {
		if path, err := windows.KnownFolderPath(id, windows.KF_FLAG_DONT_VERIFY); err == nil && path != "" {
			knownHolders = append(knownHolders, path)
		}
	}
	return cloudRoots, knownHolders
}
