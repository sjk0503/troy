//go:build !windows

package mcp

import "strings"

// normalized is a path with `.` and `..` resolved and repeated and trailing `/` removed.
// Plain string work, like the store's own rule, so the result matches the paths projects are
// linked to.
func normalized(path string) string {
	var stack []string
	for _, component := range strings.Split(path, "/") {
		switch component {
		case "", ".":
		case "..":
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		default:
			stack = append(stack, component)
		}
	}
	return "/" + strings.Join(stack, "/")
}

// isAbsolutePath reports whether a path starts at the top of the file system.
func isAbsolutePath(path string) bool { return strings.HasPrefix(path, "/") }

// parentFolder is the folder a path lies in, as text: the path without its last name.
// `/` is its own parent, and a single name has none (the result is empty).
func parentFolder(path string) string {
	trimmed := strings.TrimRight(path, "/")
	if trimmed == "" {
		if path == "" {
			return ""
		}
		return "/"
	}
	slash := strings.LastIndexByte(trimmed, '/')
	if slash < 0 {
		return ""
	}
	if parent := strings.TrimRight(trimmed[:slash], "/"); parent != "" {
		return parent
	}
	return "/"
}

// joinFolder is the path of name inside the folder base. Plain string work: the folder is
// not cleaned, so `..` in it keeps meaning what the file system makes of it.
func joinFolder(base, name string) string { return base + "/" + name }
