//go:build !windows

package mcp

// markedHidden is nil: outside Windows a folder is hidden by its name alone, a leading dot.
var markedHidden func(path string) bool

// placesOfThisSystem: only Windows names cloud drives and moved Desktop and Documents folders.
// On macOS the cloud drives have a fixed place in ~/Library, which the rule knows.
func placesOfThisSystem() (cloudRoots, knownHolders []string) { return nil, nil }
