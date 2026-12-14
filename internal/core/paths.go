package core

import (
	"strings"
)

// Folder paths. The rules that are only text are methods of pathStyle, which stands for the
// way one operating system writes paths, so the Windows rules are tested on every system.
// What needs the disk (the canonical spelling of a folder) is in the files for each system.

// pathStyle is how an operating system writes folder paths.
//
//   - POSIX (macOS, Linux): `/` separates, a path is absolute when it starts with `/`, and two
//     paths are the same folder only when they are the same text. These are the rules of the
//     Swift version, kept as they were.
//   - Windows: `\` separates and `/` is accepted for it, a path is absolute when it starts with
//     a drive (`C:\`) or a share (`\\server\share`), and names are compared without case.
type pathStyle struct {
	windows bool
}

var (
	posixPaths   = pathStyle{}
	windowsPaths = pathStyle{windows: true}
)

// MARK: The exported rules, for the running system

// CanonicalFolder is the one spelling of a folder the file system itself uses: symlinks
// resolved, names as stored on disk. Folder links are compared by this on both sides, so two
// spellings of one folder never become two projects, and a repository's project is created
// under it. For a path that does not exist, its closest existing ancestor is made canonical and
// the rest kept as typed. A path that is not absolute is returned as it is.
//
//   - macOS: realpath, then the file system's own path (case as stored, firmlinks such as
//     `/System/Volumes/Data/Users` → `/Users`).
//   - Linux: realpath.
//   - Windows: drive letter or share root, `\` separators, symlinks and junctions resolved,
//     long names in their true case, no `\\?\` prefix, no trailing separator except `C:\`.
func CanonicalFolder(path string) string { return canonicalFolder(path) }

// IsFolderReference reports whether a project reference names a folder rather than an id or a
// name: a value that starts with `/` or `~`, and on Windows also `C:\`, `C:/` or `\\server\share`.
// The value is taken as given; trim it first.
func IsFolderReference(value string) bool { return hostPaths.isFolderReference(value) }

// ExpandTilde replaces a leading `~` or `~/` (on Windows also `~\`) by the home folder.
// Anything else, `~name` included, is returned as it is.
func ExpandTilde(path string) string { return hostPaths.expandTilde(path, HomeDir()) }

// PathContains reports whether directory is ancestor or lies below it, compared by path
// components: `/a/b` contains `/a/b/c` and not `/a/bc`. On Windows names are compared without
// case and `/` counts as `\`. Both paths should be absolute and clean (ProjectPath, CanonicalFolder).
func PathContains(ancestor, directory string) bool { return hostPaths.contains(ancestor, directory) }

// SamePath reports whether two clean absolute paths are the same text for this system: equal,
// or on Windows equal without case.
func SamePath(a, b string) bool { return hostPaths.same(a, b) }

// PathBelow returns the components of path below ancestor: none for ancestor itself, and
// ok false when path is not inside it.
func PathBelow(ancestor, path string) (components []string, ok bool) {
	return hostPaths.below(ancestor, path)
}

// IsRootFolder reports whether a clean absolute path is the top of a file system: `/`, or on
// Windows a drive root (`C:\`) or a share (`\\server\share`).
func IsRootFolder(path string) bool { return hostPaths.isRoot(path) }

// MARK: Text rules by style

func isDriveLetter(letter byte) bool {
	return (letter >= 'a' && letter <= 'z') || (letter >= 'A' && letter <= 'Z')
}

func (s pathStyle) separator() byte {
	if s.windows {
		return '\\'
	}
	return '/'
}

// example is the path the "not an absolute path" error shows.
func (s pathStyle) example() string {
	if s.windows {
		return `C:\Users\me\dev\app`
	}
	return "/Users/me/dev/app"
}

func (s pathStyle) isFolderReference(value string) bool {
	if strings.HasPrefix(value, "/") || strings.HasPrefix(value, "~") {
		return true
	}
	if !s.windows {
		return false
	}
	if strings.HasPrefix(value, `\\`) {
		return true
	}
	return len(value) >= 3 && isDriveLetter(value[0]) && value[1] == ':' && (value[2] == '\\' || value[2] == '/')
}

func (s pathStyle) expandTilde(path, home string) string {
	if home == "" || !strings.HasPrefix(path, "~") {
		return path
	}
	if path == "~" {
		return home
	}
	if s.windows {
		if path[1] != '\\' && path[1] != '/' {
			return path
		}
		return strings.TrimRight(home, `\/`) + `\` + path[2:]
	}
	if path[1] != '/' {
		return path
	}
	return strings.TrimRight(home, "/") + path[1:]
}

// normalize cleans an absolute path as text: `.` and `..` resolved (never above the root),
// repeated and trailing separators removed. ok is false when the path is not absolute.
func (s pathStyle) normalize(path string) (normalized string, ok bool) {
	if !s.windows {
		if !strings.HasPrefix(path, "/") {
			return "", false
		}
		return "/" + strings.Join(cleanComponents(strings.Split(path, "/")), "/"), true
	}
	root, rest, ok := windowsRoot(path)
	if !ok {
		return "", false
	}
	return joinWindows(root, cleanComponents(strings.Split(rest, `\`))), true
}

// cleanComponents drops empty components and `.`, and lets `..` take back the one before it.
func cleanComponents(parts []string) []string {
	stack := make([]string, 0, len(parts))
	for _, part := range parts {
		switch part {
		case "", ".":
		case "..":
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		default:
			stack = append(stack, part)
		}
	}
	return stack
}

func nonEmpty(parts []string) []string {
	kept := make([]string, 0, len(parts))
	for _, part := range parts {
		if part != "" {
			kept = append(kept, part)
		}
	}
	return kept
}

// windowsRoot splits an absolute Windows path into its root (`C:\`, with the letter in upper
// case, or `\\server\share`) and what follows, with every separator written as `\`.
// The prefix `\\?\`, which only lifts the length limit, is dropped. ok is false for anything
// else: a relative path, `C:` without a separator, a path without a drive, a device path.
func windowsRoot(path string) (root, rest string, ok bool) {
	path = strings.ReplaceAll(path, "/", `\`)
	if len(path) >= 8 && strings.EqualFold(path[:8], `\\?\UNC\`) {
		path = `\\` + path[8:]
	} else if strings.HasPrefix(path, `\\?\`) {
		path = path[4:]
	}
	if len(path) >= 3 && isDriveLetter(path[0]) && path[1] == ':' && path[2] == '\\' {
		return strings.ToUpper(path[:1]) + `:\`, path[3:], true
	}
	if !strings.HasPrefix(path, `\\`) {
		return "", "", false
	}
	parts := strings.Split(path[2:], `\`)
	var names []string
	index := 0
	for index < len(parts) && len(names) < 2 {
		if parts[index] != "" {
			names = append(names, parts[index])
		}
		index++
	}
	if len(names) < 2 || names[0] == "." || names[0] == "?" {
		return "", "", false
	}
	return `\\` + names[0] + `\` + names[1], strings.Join(parts[index:], `\`), true
}

func joinWindows(root string, components []string) string {
	if len(components) == 0 {
		return root
	}
	if strings.HasSuffix(root, `\`) {
		return root + strings.Join(components, `\`)
	}
	return root + `\` + strings.Join(components, `\`)
}

// windowsParts is a Windows path as its root and components, for comparing. A path that is
// not absolute has no root and is compared as written.
func windowsParts(path string) (root string, components []string) {
	if root, rest, ok := windowsRoot(path); ok {
		return root, nonEmpty(strings.Split(rest, `\`))
	}
	return "", nonEmpty(strings.Split(strings.ReplaceAll(path, "/", `\`), `\`))
}

// contains: true when directory is ancestor or lies below it, compared by path components.
func (s pathStyle) contains(ancestor, directory string) bool {
	if !s.windows {
		return ancestor == "/" || directory == ancestor || strings.HasPrefix(directory, ancestor+"/")
	}
	_, ok := s.below(ancestor, directory)
	return ok
}

func (s pathStyle) same(a, b string) bool {
	if !s.windows {
		return a == b
	}
	components, ok := s.below(a, b)
	return ok && len(components) == 0
}

// below: the components of path below ancestor; none for ancestor itself, ok false when path
// is not inside it.
func (s pathStyle) below(ancestor, path string) (components []string, ok bool) {
	if !s.windows {
		if path == ancestor {
			return []string{}, true
		}
		prefix := ancestor
		if !strings.HasSuffix(prefix, "/") {
			prefix += "/"
		}
		if !strings.HasPrefix(path, prefix) {
			return nil, false
		}
		return nonEmpty(strings.Split(path[len(prefix):], "/")), true
	}
	ancestorRoot, ancestorParts := windowsParts(ancestor)
	pathRoot, pathParts := windowsParts(path)
	if !strings.EqualFold(ancestorRoot, pathRoot) || len(ancestorParts) > len(pathParts) {
		return nil, false
	}
	for index, part := range ancestorParts {
		if !strings.EqualFold(part, pathParts[index]) {
			return nil, false
		}
	}
	return append([]string{}, pathParts[len(ancestorParts):]...), true
}

func (s pathStyle) isRoot(path string) bool {
	if !s.windows {
		return path == "/"
	}
	root, rest, ok := windowsRoot(path)
	return ok && root != "" && len(nonEmpty(strings.Split(rest, `\`))) == 0
}

// lastComponent is the name of the folder a path ends in. A root is its own name.
// (Swift: NSString.lastPathComponent.)
func (s pathStyle) lastComponent(path string) string {
	if s.windows {
		if root, rest, ok := windowsRoot(path); ok {
			parts := nonEmpty(strings.Split(rest, `\`))
			if len(parts) == 0 {
				return root
			}
			return parts[len(parts)-1]
		}
		path = strings.ReplaceAll(path, `\`, "/")
	}
	trimmed := strings.TrimRight(path, "/")
	if trimmed == "" {
		if path == "" {
			return ""
		}
		return "/"
	}
	return trimmed[strings.LastIndexByte(trimmed, '/')+1:]
}

// parent is the folder a path lies in. A root is its own parent.
// (Swift: NSString.deletingLastPathComponent.)
func (s pathStyle) parent(path string) string {
	if s.windows {
		root, rest, ok := windowsRoot(path)
		if !ok {
			return ""
		}
		parts := nonEmpty(strings.Split(rest, `\`))
		if len(parts) == 0 {
			return root
		}
		return joinWindows(root, parts[:len(parts)-1])
	}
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

// join puts components typed by a person below a clean absolute path.
func (s pathStyle) join(base string, rest []string) string {
	if len(rest) == 0 {
		return base
	}
	if s.windows {
		if strings.HasSuffix(base, `\`) {
			return base + strings.Join(rest, `\`)
		}
		return base + `\` + strings.Join(rest, `\`)
	}
	if base == "/" {
		return "/" + strings.Join(rest, "/")
	}
	return base + "/" + strings.Join(rest, "/")
}

// recordPath: see RecordPath. Record paths are relative to a project and always stored with `/`.
func (s pathStyle) recordPath(raw string) string {
	if s.windows {
		raw = strings.ReplaceAll(raw, `\`, "/")
	}
	path := trimWhitespace(raw)
	if wildcard := strings.IndexAny(path, "*?["); wildcard >= 0 {
		prefix := path[:wildcard]
		slash := strings.LastIndexByte(prefix, '/')
		if slash < 0 {
			return ""
		}
		path = prefix[:slash]
		if path == "" && strings.HasPrefix(strings.TrimFunc(raw, isBlank), "/") {
			return ""
		}
	}
	absolute := strings.HasPrefix(path, "/")
	components := nonEmpty(strings.Split(path, "/"))
	for len(components) > 0 && components[0] == "." {
		components = components[1:]
	}
	joined := strings.Join(components, "/")
	if joined == "" || joined == "." {
		return ""
	}
	if absolute {
		return "/" + joined
	}
	return joined
}

// styleOf is the path style of a system named by its GOOS value; anything but "windows" (an
// empty name included) writes paths as POSIX does.
func styleOf(system string) pathStyle {
	if system == "windows" {
		return windowsPaths
	}
	return posixPaths
}

// IsCleanAbsolutePathFor reports whether path is absolute and already clean (equal to its
// cleaned form) in the style of the named system (a GOOS value), whatever system this runs on.
func IsCleanAbsolutePathFor(system, path string) bool {
	clean, ok := styleOf(system).normalize(path)
	return ok && clean == path
}

// IsRootFolderFor is IsRootFolder in the style of the named system (a GOOS value).
func IsRootFolderFor(system, path string) bool { return styleOf(system).isRoot(path) }

// SamePathFor is SamePath in the style of the named system (a GOOS value).
func SamePathFor(system, a, b string) bool { return styleOf(system).same(a, b) }
