//go:build unix && !darwin

package core

// fileSystemSpelling is the path the file system itself gives for an existing, resolved path.
// Outside macOS that is the path: names are what they are, and there are no firmlinks.
func fileSystemSpelling(path string) (string, bool) { return path, true }
