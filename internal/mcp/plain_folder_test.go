package mcp

import (
	"strings"
	"testing"
)

// The rule for work folders in no repository, for every system, on every system: the rule is
// a function of the paths and of a few facts about the disk, which the tests state themselves.
// (New with the port. On macOS the rule is the Swift one, whose cases are the first table;
// the test with real folders is TestRepositoryPlacesThatHoldProjectsOrNoWorkAreNotTakenForOne.)

type plainCase struct {
	folder string
	want   Refusal
}

// judge applies the rule of system to folder, which exists and is a folder. markedHidden
// lists the paths the file system marks hidden.
func judge(system, home, folder string, markedHidden ...string) Refusal {
	question := plainFolder{system: system, isFolder: true, asked: folder, home: home, typedAsked: folder, typedHome: home}
	if system == "windows" {
		question.markedHidden = func(path string) bool {
			for _, hidden := range markedHidden {
				if strings.EqualFold(hidden, path) {
					return true
				}
			}
			return false
		}
	}
	return question.refusal()
}

func checkPlainCases(t *testing.T, system, home string, cases []plainCase, markedHidden ...string) {
	t.Helper()
	for _, c := range cases {
		if got := judge(system, home, c.folder, markedHidden...); got != c.want {
			t.Errorf("%s, home %s: %s is %v, want %v", system, home, c.folder, got, c.want)
		}
	}
}

func TestPlainFolderOnMacOS(t *testing.T) {
	checkPlainCases(t, "darwin", "/Users/me", []plainCase{
		// The home folder, the top, and the folders right in the home folder hold projects.
		{"/", HoldsProjects},
		{"/Users/me", HoldsProjects},
		{"/Users/me/dev", HoldsProjects},
		{"/Users/me/Documents", HoldsProjects},
		{"/Users/me/Library", HoldsProjects},
		// Two levels down is a work folder.
		{"/Users/me/dev/app", NoRefusal},
		{"/Users/me/Desktop/기획/deep", NoRefusal},
		{"/Users/me/Documents/Work/plan", NoRefusal},
		// Hidden anywhere on the way.
		{"/Users/me/.config", NotForWork},
		{"/Users/me/.config/tool", NotForWork},
		{"/Users/me/dev/.cache/x", NotForWork},
		// Application data, apart from the two places cloud drives are kept in.
		{"/Users/me/Library/Application Support/Claude/scratch/one", NotForWork},
		{"/Users/me/Library/Caches", NotForWork},
		{"/Users/me/Library/Mobile Documents", NotForWork},
		{"/Users/me/Library/Mobile Documents/com~apple~CloudDocs", HoldsProjects},
		{"/Users/me/Library/Mobile Documents/com~apple~CloudDocs/Work", HoldsProjects},
		{"/Users/me/Library/Mobile Documents/com~apple~CloudDocs/Work/기획", NoRefusal},
		{"/Users/me/Library/CloudStorage/Dropbox", HoldsProjects},
		{"/Users/me/Library/CloudStorage/Dropbox/work", HoldsProjects},
		{"/Users/me/Library/CloudStorage/Dropbox/work/site", NoRefusal},
		{"/Users/me/Library/CloudStorage/.provider/work/site", NotForWork},
		{"/Users/me/Library/cloudstorage/Dropbox/work/site", NotForWork},
		// A client's chats without a project, however the folder is stored.
		{"/Users/me/Documents/Codex", NotForWork},
		{"/Users/me/Documents/Codex/2026-11-10/new-chat", NotForWork},
		{"/Users/me/Documents/codex/2026-11-10/chat", NotForWork},
		{"/Users/me/documents/CODEX/x", NotForWork},
		// Outside the home folder only another volume counts, two levels below it.
		{"/Volumes", NotForWork},
		{"/Volumes/Disk", HoldsProjects},
		{"/Volumes/Disk/work", HoldsProjects},
		{"/Volumes/Disk/work/app", NoRefusal},
		{"/Volumes/Disk/work/app/src", NoRefusal},
		{"/Volumes/.hidden/work/app", NotForWork},
		{"/Volumes/Disk/.work/app", NotForWork},
		{"/usr/local", NotForWork},
		{"/private/tmp/a/b", NotForWork},
		{"/private/var/folders/xx/T/a/b", NotForWork},
		{"/Users/other/dev/app", NotForWork},
		{"/Users/meow/dev/app", NotForWork},
		// What other systems mount disks in is nothing here.
		{"/mnt/disk/a/b", NotForWork},
	})
}

func TestPlainFolderOnLinux(t *testing.T) {
	checkPlainCases(t, "linux", "/home/me", []plainCase{
		{"/", HoldsProjects},
		{"/home/me", HoldsProjects},
		{"/home/me/dev", HoldsProjects},
		{"/home/me/Documents", HoldsProjects},
		{"/home/me/dev/app", NoRefusal},
		{"/home/me/Documents/Work/plan", NoRefusal},
		// Application data is hidden there.
		{"/home/me/.config/tool", NotForWork},
		{"/home/me/.local/share/tool/x", NotForWork},
		{"/home/me/dev/.cache/x", NotForWork},
		// `Library` is a folder like any other.
		{"/home/me/Library/Application Support/x", NoRefusal},
		{"/home/me/Documents/Codex/2026-11-10/new-chat", NotForWork},
		{"/home/me/Documents/codex", NotForWork},
		// Outside the home folder only mounted disks count, two levels below the mount.
		{"/mnt", NotForWork},
		{"/mnt/disk", HoldsProjects},
		{"/mnt/disk/work", HoldsProjects},
		{"/mnt/disk/work/app", NoRefusal},
		{"/mnt/.disk/work/app", NotForWork},
		{"/mnt/disk/.work/app", NotForWork},
		{"/media", NotForWork},
		{"/media/me", NotForWork},
		{"/media/me/disk", HoldsProjects},
		{"/media/me/disk/work", HoldsProjects},
		{"/media/me/disk/work/app", NoRefusal},
		{"/media/me/disk/work/.app", NotForWork},
		{"/run/media", NotForWork},
		{"/run/media/me", NotForWork},
		{"/run/media/me/disk", HoldsProjects},
		{"/run/media/me/disk/work", HoldsProjects},
		{"/run/media/me/disk/work/app", NoRefusal},
		// System and temporary folders, and other people's.
		{"/run/user/1000/a/b", NotForWork},
		{"/tmp/a/b", NotForWork},
		{"/var/tmp/a/b", NotForWork},
		{"/usr/local/src", NotForWork},
		{"/opt/tool/x", NotForWork},
		{"/srv/www/site", NotForWork},
		{"/home/other/dev/app", NotForWork},
		{"/Volumes/Disk/a/b", NotForWork},
	})
	// Any other Unix follows the same rule.
	checkPlainCases(t, "freebsd", "/home/me", []plainCase{
		{"/home/me/dev/app", NoRefusal}, {"/home/me/dev", HoldsProjects}, {"/tmp/a/b", NotForWork},
	})
}

func TestPlainFolderOnWindows(t *testing.T) {
	// What Windows marks hidden on a usual machine, and one folder a person hid.
	hidden := []string{
		`C:\Users\me\AppData`, `C:\ProgramData`, `C:\$Recycle.Bin`, `D:\$Recycle.Bin`, `C:\System Volume Information`,
		`C:\Users\me\dev\secret`, `D:\private`,
	}
	checkPlainCases(t, "windows", `C:\Users\me`, []plainCase{
		// A drive, a share, the home folder and the folders right in them hold projects.
		{`C:\`, HoldsProjects},
		{`D:\`, HoldsProjects},
		{`\\server\share`, HoldsProjects},
		{`C:\Users\me`, HoldsProjects},
		{`C:\Users\me\dev`, HoldsProjects},
		{`C:\Users\me\Documents`, HoldsProjects},
		{`C:\Users\me\AppData`, HoldsProjects},
		{`C:\Users\me\dev\app`, NoRefusal},
		{`C:\Users\me\OneDrive\Documents\plan`, NoRefusal},
		// Names are compared without case, and `/` is a separator too.
		{`c:\users\ME\dev\app`, NoRefusal},
		{`C:/Users/me/dev/app`, NoRefusal},
		// Hidden by a dot or by the file system.
		{`C:\Users\me\.config\tool`, NotForWork},
		{`C:\Users\me\dev\.cache\x`, NotForWork},
		{`C:\Users\me\dev\secret`, NotForWork},
		{`C:\Users\me\dev\secret\x`, NotForWork},
		// Application data.
		{`C:\Users\me\AppData\Local\Temp\x`, NotForWork},
		{`C:\Users\me\AppData\Roaming`, NotForWork},
		{`C:\Users\me\appdata\Local\Programs\tool`, NotForWork},
		{`C:\Users\me\Documents\Codex\2026-11-10\new-chat`, NotForWork},
		{`C:\Users\me\documents\codex`, NotForWork},
		// Outside the home folder any drive is a volume, two levels below its root.
		{`D:\work`, HoldsProjects},
		{`D:\work\app`, NoRefusal},
		{`D:\work\app\src`, NoRefusal},
		{`C:\dev`, HoldsProjects},
		{`C:\dev\app`, NoRefusal},
		{`\\server\share\team`, HoldsProjects},
		{`\\server\share\team\app`, NoRefusal},
		{`D:\.hidden\app`, NotForWork},
		{`D:\private\app`, NotForWork},
		// The system's own folders, on any drive.
		{`C:\Windows`, NotForWork},
		{`C:\Windows\System32`, NotForWork},
		{`C:\WINDOWS\Temp\x`, NotForWork},
		{`C:\Program Files\Tool\data`, NotForWork},
		{`C:\Program Files (x86)\Tool\data`, NotForWork},
		{`C:\ProgramData\Tool\data`, NotForWork},
		{`C:\Users`, NotForWork},
		{`C:\Users\other\dev\app`, NotForWork},
		{`C:\Users\Public\Documents\x`, NotForWork},
		{`D:\$Recycle.Bin\a\b`, NotForWork},
		{`D:\System Volume Information\a\b`, NotForWork},
		{`D:\Users\someone\dev`, NotForWork},
		// What is no absolute path is nothing.
		{`dev\app`, NotForWork},
		{`\dev\app`, NotForWork},
		{`C:dev\app`, NotForWork},
		{`/home/me/dev/app`, NotForWork},
	}, hidden...)
	// A home folder kept on another drive.
	checkPlainCases(t, "windows", `D:\home\me`, []plainCase{
		{`D:\home\me`, HoldsProjects},
		{`D:\home\me\dev`, HoldsProjects},
		{`D:\home\me\dev\app`, NoRefusal},
		{`D:\home\me\AppData\Local\x`, NotForWork},
		{`C:\Users\me\dev\app`, NotForWork},
		{`C:\dev\app`, NoRefusal},
	}, hidden...)
}

func TestPlainFolderFactsAboutTheFolder(t *testing.T) {
	for _, system := range []string{"darwin", "linux", "windows"} {
		home, work := "/home/me", "/home/me/dev/app"
		if system == "windows" {
			home, work = `C:\Users\me`, `C:\Users\me\dev\app`
		}
		question := plainFolder{system: system, isFolder: true, asked: work, home: home, typedAsked: work, typedHome: home}
		expect(t, question.refusal() == NoRefusal, "%s: a work folder", system)
		// A folder that is not there, or is a file, is never one.
		missing := question
		missing.isFolder = false
		expect(t, missing.refusal() == NotForWork, "%s: a folder that is not there", system)
		// The chats folder under the spelling as typed, when the folder is a link out of it.
		typed := question
		typed.typedAsked = home + "/Documents/Codex/2026-11-10/talk"
		if system == "windows" {
			typed.typedAsked = home + `\Documents\Codex\2026-11-10\talk`
		}
		expect(t, typed.refusal() == NotForWork, "%s: the chats folder as it was typed", system)
		// Without a home folder nothing is below it; only the volumes are left, and neither
		// /home nor C:\Users is one.
		homeless := question
		homeless.home, homeless.typedHome = "", ""
		expect(t, homeless.refusal() == NotForWork, "%s: no home folder", system)
	}
	// The home folder at the top of the file system is no home folder: only mounted disks count.
	checkPlainCases(t, "linux", "/", []plainCase{{"/", HoldsProjects}, {"/srv", NotForWork}, {"/srv/app", NotForWork}, {"/tmp/a", NotForWork}, {"/mnt/disk/work/app", NoRefusal}, {"/srv/.x/app", NotForWork}})
}

func TestPlainFolderStyles(t *testing.T) {
	posix, windows := folderStyle{}, folderStyle{windows: true}
	below := func(style folderStyle, base, path string) string {
		names, ok := style.below(base, path)
		if !ok {
			return "<outside>"
		}
		return strings.Join(names, "|")
	}
	equal(t, below(posix, "/a/b", "/a/b"), "")
	equal(t, below(posix, "/a/b", "/a/b/c/d"), "c|d")
	equal(t, below(posix, "/a/b", "/a/bc"), "<outside>")
	equal(t, below(posix, "/a/b", "/a"), "<outside>")
	equal(t, below(posix, "/", "/a"), "a")
	equal(t, below(posix, "/A", "/a/b"), "<outside>")
	equal(t, below(posix, "", "/a"), "<outside>")
	equal(t, below(windows, `C:\a`, `c:\A\b`), "b")
	equal(t, below(windows, `C:\a`, `D:\a\b`), "<outside>")
	equal(t, below(windows, `C:\`, `C:\a\b`), "a|b")
	equal(t, below(windows, `\\server\share`, `\\SERVER\Share\a`), "a")
	equal(t, below(windows, `\\server\share`, `\\server\other\a`), "<outside>")
	equal(t, below(windows, `C:\a`, `C:\ab`), "<outside>")
	equal(t, windows.join(`C:\`, "a"), `C:\a`)
	equal(t, windows.join(`C:\a`, "b"), `C:\a\b`)
	equal(t, windows.join(`\\server\share`, "a"), `\\server\share\a`)
	equal(t, posix.join("/", "a"), "/a")
	equal(t, posix.join("/a", "b"), "/a/b")
}

// The sentence that refuses a folder names the places of the system it is said on; on macOS
// it is the Swift one.
func TestPlainFolderRefusalTexts(t *testing.T) {
	equal(t, saveRefusalFor("darwin", "/tmp/x", NotForWork),
		`Troy does not create a project for /tmp/x on its own: it is not in a git repository, and outside one Troy only takes an existing, visible folder at least two levels below the home folder, an iCloud Drive or cloud-storage folder, or another volume. Pass an existing project's id or name, or create one with troy_new_project and "path".`)
	equal(t, saveRefusalFor("linux", "/tmp/x", NotForWork),
		`Troy does not create a project for /tmp/x on its own: it is not in a git repository, and outside one Troy only takes an existing, visible folder at least two levels below the home folder or a mounted disk (/mnt, /media, /run/media). Pass an existing project's id or name, or create one with troy_new_project and "path".`)
	equal(t, saveRefusalFor("windows", `C:\Windows\x`, NotForWork),
		`Troy does not create a project for C:\Windows\x on its own: it is not in a git repository, and outside one Troy only takes an existing, visible folder at least two levels below the home folder or a drive. Pass an existing project's id or name, or create one with troy_new_project and "path".`)
	for _, system := range []string{"darwin", "linux", "windows"} {
		equal(t, saveRefusalFor(system, "/Users/me/dev", HoldsProjects),
			`Troy does not create a project for /Users/me/dev on its own: the home folder, a drive and the folders right in them hold projects, and Troy does not take them for one. Pass an existing project's id or name, or the folder of the project itself.`)
	}
}
