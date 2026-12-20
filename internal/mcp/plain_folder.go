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
	cloudRoots, knownHolders := placesOfThisSystem()
	return plainFolder{
		system:       runtime.GOOS,
		isFolder:     isFolder(folder),
		asked:        core.CanonicalFolder(folder),
		home:         core.CanonicalFolder(home),
		typedAsked:   normalized(folder),
		typedHome:    normalized(home),
		markedHidden: markedHidden,
		cloudRoots:   canonicalFolders(cloudRoots),
		knownHolders: canonicalFolders(knownHolders),
	}.refusal()
}

// canonicalFolders is every folder of the list in its canonical spelling; empty ones are left out.
func canonicalFolders(folders []string) []string {
	var spelled []string
	for _, folder := range folders {
		if folder != "" {
			spelled = append(spelled, core.CanonicalFolder(folder))
		}
	}
	return spelled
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
	// cloudRoots are the folders of cloud drives the system names (Windows: %OneDrive% and
	// its two siblings). Each counts like a drive: it and the folders right in it hold
	// projects. A folder named `OneDrive` or `OneDrive - <organisation>` right in the home
	// folder counts so too, whether named here or not.
	cloudRoots []string
	// knownHolders are folders the system says are the person's Desktop and Documents
	// (Windows). They hold projects wherever they lie, also when OneDrive moved them.
	knownHolders []string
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
	for _, known := range f.knownHolders {
		if style.same(known, f.asked) || sameFolderNames(style, known, f.asked) {
			return HoldsProjects
		}
		if inside, ok := style.below(known, f.asked); ok && isChatsFolder(inside) {
			return NotForWork
		}
	}
	for _, cloud := range f.cloudRoots {
		if inside, ok := style.below(cloud, f.asked); ok {
			return f.inCloudDrive(style, cloud, inside)
		}
	}
	below, inHome := style.below(f.home, f.asked)
	// A home folder at the top of a file system (a container gives `/` to a user it has no
	// entry for) is no home folder: everything would be below it, system folders included.
	if _, homeNames, ok := style.split(f.home); ok && len(homeNames) == 0 {
		inHome = false
	}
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
		// OneDrive keeps its folder right in the home folder, and with folder backup the
		// Desktop and the Documents folder are inside it: it counts like a drive.
		if isOneDriveName(below[0]) {
			return f.inCloudDrive(style, style.join(f.home, below[0]), below[1:])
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

// inCloudDrive is the rule inside a cloud drive's folder (root), names being the names below
// it: the drive and the folders right in it hold projects, deeper is a work folder, nothing
// hidden on the way and no client's chats folder.
func (f plainFolder) inCloudDrive(style folderStyle, root string, names []string) Refusal {
	if f.hidden(style, root, names, false) {
		return NotForWork
	}
	if len(names) < 2 {
		return HoldsProjects
	}
	if isChatsFolder(names[1:]) || isClientChats(names) {
		return NotForWork
	}
	return NoRefusal
}

// isOneDriveName: the folder OneDrive makes in the home folder, `OneDrive` for a personal
// account and `OneDrive - <organisation>` for a work one.
func isOneDriveName(name string) bool {
	lower := strings.ToLower(name)
	return lower == "onedrive" || strings.HasPrefix(lower, "onedrive - ")
}

// isChatsFolder: names below a Documents folder that lead into Codex Desktop's folder of
// chats without a project (see isClientChats).
func isChatsFolder(names []string) bool {
	return len(names) >= 1 && strings.ToLower(names[0]) == "codex"
}

// sameFolderNames compares two clean paths by their names, so that a trailing separator does not count.
func sameFolderNames(style folderStyle, a, b string) bool {
	names, ok := style.below(a, b)
	return ok && len(names) == 0
}

// outsideHome is the rule for a folder that is not below the home folder. names are the
// names of the folder below root, and there is at least one.
func (f plainFolder) outsideHome(style folderStyle, root string, names []string) Refusal {
	switch f.system {
	case "darwin":
		// Only another volume counts: /Volumes/<disk>/<a>/<b>.
		return f.onDisk(style, "/Volumes", 1)
	case "windows":
		// A Linux system of WSL, seen from Windows: its own rule applies inside it.
		if wslServer(root) != "" {
			return f.linuxInside(style, root, names)
		}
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
	// WSL mounts the Windows drives at /mnt/<letter>: the names below one are judged by the
	// Windows rule, with its home folders under Users.
	if len(names) >= 2 && names[0] == "mnt" && isDriveLetterName(names[1]) {
		return f.windowsDriveInside(style, "/mnt/"+names[1], names[2:])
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

// windowsDriveInside is the Windows rule for a drive mounted at drive (WSL's /mnt/c), names
// being the names below it: the drive holds projects; `Users/<name>` is a home folder, which
// with the folders right in it holds projects (`AppData` is application data); the system's
// own folders are not for work; anything else qualifies two levels below the drive.
func (f plainFolder) windowsDriveInside(style folderStyle, drive string, names []string) Refusal {
	if len(names) == 0 {
		return HoldsProjects
	}
	if f.hidden(style, drive, names, false) {
		return NotForWork
	}
	if strings.EqualFold(names[0], "Users") && len(names) >= 2 {
		below := names[2:]
		if len(below) < 2 {
			if len(below) == 1 && strings.EqualFold(below[0], "AppData") {
				return NotForWork
			}
			return HoldsProjects
		}
		if strings.EqualFold(below[0], "AppData") || isClientChats(below) {
			return NotForWork
		}
		if isOneDriveName(below[0]) {
			cloud := style.join(style.join(style.join(drive, names[0]), names[1]), below[0])
			return f.inCloudDrive(style, cloud, below[1:])
		}
		return NoRefusal
	}
	if isWindowsSystemFolder(names[0]) {
		return NotForWork
	}
	if len(names) < 2 {
		return HoldsProjects
	}
	return NoRefusal
}

// linuxInside is the Linux rule for a WSL system reached from Windows at root
// (`\\wsl.localhost\<distro>`), names being the names below it: only `home/<user>/<a>/<b>`
// qualifies; `home`, a home folder and the folders right in it hold projects; nothing hidden.
func (f plainFolder) linuxInside(style folderStyle, root string, names []string) Refusal {
	if names[0] != "home" {
		return NotForWork
	}
	if f.hidden(style, root, names, false) {
		return NotForWork
	}
	if len(names) < 4 {
		return HoldsProjects
	}
	if isClientChats(names[2:]) {
		return NotForWork
	}
	return NoRefusal
}

// wslServer is the server of a share root that is a WSL system (`\\wsl.localhost\Ubuntu`,
// `\\wsl$\Ubuntu`), or empty.
func wslServer(root string) string {
	if !strings.HasPrefix(root, `\\`) {
		return ""
	}
	server, _, _ := strings.Cut(root[2:], `\`)
	if lower := strings.ToLower(server); lower == "wsl.localhost" || lower == "wsl$" {
		return lower
	}
	return ""
}

// isDriveLetterName: a name of one letter, as WSL names the Windows drives under /mnt.
func isDriveLetterName(name string) bool {
	return len(name) == 1 && (name[0] >= 'a' && name[0] <= 'z' || name[0] >= 'A' && name[0] <= 'Z')
}

// isMountedWindowsHolder reports whether a Linux path is a Windows drive mounted by WSL
// (`/mnt/c`) or a home folder on one (`/mnt/c/Users/me`): places that hold projects, so they
// are never a repository root either.
func isMountedWindowsHolder(path string) bool {
	_, names, ok := folderStyle{}.split(path)
	if !ok || len(names) < 2 || names[0] != "mnt" || !isDriveLetterName(names[1]) {
		return false
	}
	return len(names) == 2 || (len(names) == 4 && strings.EqualFold(names[2], "Users"))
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

// saveRefusal is the reply of `troy_save` for a folder that gets no project on its own, in the
// words of the system the folder is on: a server's client may run another one.
func (r *ToolRuntime) saveRefusal(folder string, refusal Refusal) string {
	system := runtime.GOOS
	if r.Remote && r.Place != nil && r.Place.System != "" {
		system = r.Place.System
	}
	return saveRefusalFor(system, folder, refusal)
}

func saveRefusalFor(system, folder string, refusal Refusal) string {
	if refusal == HoldsProjects {
		return "Troy does not create a project for " + folder + " on its own: " + holdsProjectsReason + ". Pass an existing project's id or name, or the folder of the project itself."
	}
	return "Troy does not create a project for " + folder + " on its own: it is not in a git repository, and outside one Troy only takes an existing, visible folder at least two levels below " + workPlaces(system) + ". Pass an existing project's id or name, or create one with troy_new_project and \"path\"."
}
