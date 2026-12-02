//go:build !windows

package mcp

// markedHidden is nil: outside Windows a folder is hidden by its name alone, a leading dot.
var markedHidden func(path string) bool
