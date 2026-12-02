package mcp

import (
	"runtime"
	"strings"

	"github.com/sjk0503/troy/internal/core"
)

// A working folder that is in no git repository, for the rule that its first save creates its
// project too (Swift: PlainFolder).
//
// A repository names its own root. A plain folder does not, so the folder a session runs in
// is taken as it is, and the rule only says where Troy does not do that. A project claims
// every plain folder below its link that has no link of its own, so a folder that holds
// projects must not become one: the home folder, a drive, and the folders right in them
// (`~/dev`, `~/Documents`). The rest of the rule leaves out places nobody keeps work in.
// Depth is a stand-in for intent: `~/dev/clients` qualifies as readily as `~/dev/app`, and a
// save there takes the client folders below it that have no project yet. Repositories are
// never taken that way (the store's folder matching keeps them apart).
//
// The principle is the same on every system: at least two levels below a place that holds
// projects, nothing hidden on the way, and never application data, system or temporary
// folders, or a client's folder for chats without a project. Where those places are differs:
//
//   - macOS: below the home folder; `~/Library` is application data, apart from the two
//     places cloud drives are kept in (`Library/Mobile Documents/<container>/<a>/<b>` for
//     iCloud Drive, `Library/CloudStorage/<provider>/<a>/<b>`). Outside the home folder only
//     another volume counts: `/Volumes/<disk>/<a>/<b>`.
//   - Linux: below the home folder. Outside it only mounted disks count, two levels below
//     the mount: `/mnt/<disk>/<a>/<b>`, `/media/<user>/<disk>/<a>/<b>`,
//     `/run/media/<user>/<disk>/<a>/<b>`.
//   - Windows: below the home folder; `AppData` is application data. A name is hidden when
//     it starts with a dot or the file system marks it hidden. Outside the home folder any
//     drive (or share) counts as a volume, two levels below its root (`D:\work\app`), except
//     the system's own folders on any drive.

// Refusal is why Troy makes no project for a folder on its own.
type Refusal int

const (
	// NoRefusal: the folder gets a project on its first save.
	NoRefusal Refusal = iota
	// HoldsProjects: the home folder, a drive, or a folder right in one: a place that holds projects.
	HoldsProjects
	// NotForWork: not a place work is kept in: missing, hidden, a system, temporary or
	// application folder, or a client's folder for chats without a project.
	NotForWork
)

// plainFolderRefusal says why folder gets no project on its first save, or NoRefusal when it
// does. This is the thin layer that asks the file system; the rule is plainFolder.refusal.
//
// Every test is made on the path the file system resolves the folder to, so a link into an
// excluded place is excluded as well.
func plainFolderRefusal(folder, home string) Refusal {
	return plainFolder{
		system:       runtime.GOOS,
		isFolder:     isFolder(folder),
		asked:        core.CanonicalFolder(folder),
		home:         core.CanonicalFolder(home),
		typedAsked:   normalized(folder),
		typedHome:    normalized(home),
		markedHidden: markedHidden,
	}.refusal()
}

// plainFolder is one folder and everything the rule looks at, so that the rule of each
// system is a plain function that every system can test.
type plainFolder struct {
	// system is a GOOS value: "darwin", "windows", and anything else follows the Linux rule.
	system string
	// isFolder: the folder exists and is a folder.
	isFolder bool
	// asked and home are the folder and the home folder as the file system spells them.
	asked, home string
	// typedAsked and typedHome are the same two cleaned up as text only, as they were typed.
	typedAsked, typedHome string
	// markedHidden reports whether the file system marks the folder at a path hidden
	// (Windows). nil when the system has no such mark.
	markedHidden func(path string) bool
}

// refusal: at least two levels below the home folder, the drive or the volume, and nothing
// hidden on the way, the drive's and the volume's own names included.
func (f plainFolder) refusal() Refusal {
	if !f.isFolder {
		return NotForWork
	}
	style := folderStyle{windows: f.system == "windows"}
	root, names, ok := style.split(f.asked)
	if !ok {
		return NotForWork
	}
	// The top of a file system: `/`, a drive or a share.
	if len(names) == 0 {
		return HoldsProjects
	}
	below, inHome := style.below(f.home, f.asked)
	if !inHome {
		return f.outsideHome(style, root, names)
	}
	if f.hidden(style, f.home, below, f.system == "windows") {
		return NotForWork
	}
	// The home folder and the folders right in it, application data among them.
	if len(below) < 2 {
		return HoldsProjects
	}
	switch f.system {
	case "darwin":
		if below[0] == "Library" {
			// Application data, apart from the two places cloud drives are kept in:
			// Mobile Documents/<container>/<a>/<b> (iCloud Drive) and CloudStorage/<provider>/<a>/<b>.
			if len(below) < 3 || (below[1] != "Mobile Documents" && below[1] != "CloudStorage") {
				return NotForWork
			}
			if len(below) < 5 {
				return HoldsProjects
			}
			return NoRefusal
		}
	case "windows":
		if strings.EqualFold(below[0], "AppData") {
			return NotForWork
		}
	}
	// Under either spelling: the folder may be reached through a link, or be one itself.
	if isClientChats(below) {
		return NotForWork
	}
	if typed, ok := style.below(f.typedHome, f.typedAsked); ok && isClientChats(typed) {
		return NotForWork
	}
	return NoRefusal
}

// outsideHome is the rule for a folder that is not below the home folder. names are the
// names of the folder below root, and there is at least one.
func (f plainFolder) outsideHome(style folderStyle, root string, names []string) Refusal {
	switch f.system {
	case "darwin":
		// Only another volume counts: /Volumes/<disk>/<a>/<b>.
		return f.onDisk(style, "/Volumes", 1)
	case "windows":
		// Any drive counts as a volume, apart from the system's own folders on it.
		if isWindowsSystemFolder(names[0]) || f.hidden(style, root, names, false) {
			return NotForWork
		}
		// The folders right in a drive root hold projects and never become one.
		if len(names) < 2 {
			return HoldsProjects
		}
		return NoRefusal
	}
	// Linux: only mounted disks count. Below /media and /run/media every user has a folder
	// of their own that the disks are in.
	for _, mounts := range []struct {
		folder string
		levels int
	}{{"/mnt", 1}, {"/media", 2}, {"/run/media", 2}} {
		if _, inside := style.below(mounts.folder, f.asked); inside {
			return f.onDisk(style, mounts.folder, mounts.levels)
		}
	}
	return NotForWork
}

// onDisk is the rule for a folder below a place disks are mounted in. The disk's own name
// is the last of the first levels names below that place, and the folder has to lie at
// least two levels below the disk.
func (f plainFolder) onDisk(style folderStyle, mounts string, levels int) Refusal {
	names, inside := style.below(mounts, f.asked)
	// The place the disks are in is no disk itself.
	if !inside || len(names) < levels {
		return NotForWork
	}
	if f.hidden(style, mounts, names, false) {
		return NotForWork
	}
	if len(names) < levels+2 {
		return HoldsProjects
	}
	return NoRefusal
}

// hidden reports whether one of names, the names of a folder below base, is hidden: it
// starts with a dot, or the file system marks it hidden. With appData the folder `AppData`
// right in base is not asked about: Windows marks it hidden, and it is judged as
// application data instead, the way `~/Library` is on macOS.
func (f plainFolder) hidden(style folderStyle, base string, names []string, appData bool) bool {
	path := base
	for index, name := range names {
		if strings.HasPrefix(name, ".") {
			return true
		}
		path = style.join(path, name)
		if f.markedHidden == nil || (appData && index == 0 && strings.EqualFold(name, "AppData")) {
			continue
		}
		if f.markedHidden(path) {
			return true
		}
	}
	return false
}

// isClientChats: Codex Desktop keeps the chats that have no project in
// `~/Documents/Codex/<date>/<name>`. Compared without case: on a volume that ignores case the
// folder may be stored as `codex`.
func isClientChats(below []string) bool {
	return len(below) >= 2 && strings.ToLower(below[0]) == "documents" && strings.ToLower(below[1]) == "codex"
}

// isWindowsSystemFolder reports whether a folder right in a drive root is one of the
// system's own, on whichever drive it is.
func isWindowsSystemFolder(name string) bool {
	switch strings.ToLower(name) {
	case "windows", "program files", "program files (x86)", "programdata", "users", "$recycle.bin", "system volume information":
		return true
	}
	return false
}

// folderStyle is how a system writes folder paths, as far as the rule needs it: where a
// path starts and which names follow. The paths it is given are clean (CanonicalFolder).
type folderStyle struct {
	windows bool
}

// split returns the place a clean absolute path starts at (`/`, a drive such as `C:\` or a
// share such as `\\server\share`) and the names below it. ok is false for a path that is not
// absolute.
func (s folderStyle) split(path string) (root string, names []string, ok bool) {
	if !s.windows {
		if !strings.HasPrefix(path, "/") {
			return "", nil, false
		}
		return "/", nonEmpty(strings.Split(path, "/")), true
	}
	path = strings.ReplaceAll(path, "/", `\`)
	if len(path) >= 3 && path[1] == ':' && path[2] == '\\' &&
		((path[0] >= 'a' && path[0] <= 'z') || (path[0] >= 'A' && path[0] <= 'Z')) {
		return path[:3], nonEmpty(strings.Split(path[3:], `\`)), true
	}
	if !strings.HasPrefix(path, `\\`) {
		return "", nil, false
	}
	parts := nonEmpty(strings.Split(path[2:], `\`))
	if len(parts) < 2 {
		return "", nil, false
	}
	return `\\` + parts[0] + `\` + parts[1], parts[2:], true
}

// below returns the names of path below base: none for base itself, and ok false when path
// is not inside it. Names are compared as written, and without case on Windows.
func (s folderStyle) below(base, path string) (names []string, ok bool) {
	baseRoot, baseNames, ok := s.split(base)
	if !ok {
		return nil, false
	}
	pathRoot, pathNames, ok := s.split(path)
	if !ok || !s.same(baseRoot, pathRoot) || len(baseNames) > len(pathNames) {
		return nil, false
	}
	for index, name := range baseNames {
		if !s.same(name, pathNames[index]) {
			return nil, false
		}
	}
	return pathNames[len(baseNames):], true
}

func (s folderStyle) same(a, b string) bool {
	if s.windows {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// join is the path of name inside the folder base.
func (s folderStyle) join(base, name string) string {
	separator := "/"
	if s.windows {
		separator = `\`
	}
	if strings.HasSuffix(base, separator) {
		return base + name
	}
	return base + separator + name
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

// MARK: The replies that refuse

// holdsProjectsReason is what HoldsProjects means, for the replies that refuse on it.
const holdsProjectsReason = "the home folder, a drive and the folders right in them hold projects, and Troy does not take them for one"

// workPlaces names where a folder in no repository gets a project, in the sentence that
// refuses one that does not. The places are the rule's, so they differ by system.
func workPlaces(system string) string {
	switch system {
	case "darwin":
		return "the home folder, an iCloud Drive or cloud-storage folder, or another volume"
	case "windows":
		return "the home folder or a drive"
	}
	return "the home folder or a mounted disk (/mnt, /media, /run/media)"
}

// saveRefusal is the reply of `troy_save` for a folder that gets no project on its own.
func saveRefusal(folder string, refusal Refusal) string {
	return saveRefusalFor(runtime.GOOS, folder, refusal)
}

func saveRefusalFor(system, folder string, refusal Refusal) string {
	if refusal == HoldsProjects {
		return "Troy does not create a project for " + folder + " on its own: " + holdsProjectsReason + ". Pass an existing project's id or name, or the folder of the project itself."
	}
	return "Troy does not create a project for " + folder + " on its own: it is not in a git repository, and outside one Troy only takes an existing, visible folder at least two levels below " + workPlaces(system) + ". Pass an existing project's id or name, or create one with troy_new_project and \"path\"."
}
