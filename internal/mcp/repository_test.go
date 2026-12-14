package mcp

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/sjk0503/troy/internal/core"
)

// Port of Tests/TroyMCPTests/RepositoryTests.swift.

// separator is what stands between the names of a path on this system.
const separator = string(os.PathSeparator)

// topFolder is the top of the file system the temporary folder is on: `/`, or its drive.
func topFolder() string {
	return filepath.VolumeName(os.TempDir()) + separator
}

var linkedToPattern = regexp.MustCompile(`linked to (.*)\. Use "project"`)

// linkedTo is the folder a `troy_new_project` reply says it linked.
func linkedTo(t *testing.T, reply string) string {
	t.Helper()
	found := linkedToPattern.FindStringSubmatch(reply)
	if found == nil {
		t.Errorf("the reply names no linked folder: %s", reply)
		return ""
	}
	return found[1]
}

// pendingStart is the first line of the reply for a repository without a project.
func pendingStart(root string) string {
	return "No project yet for this repository: " + root + "\n"
}

// MARK: Repository identity

func TestRepositoryAGitFolderIsTheRootWithoutAskingGit(t *testing.T) {
	dir := newRepoDir(t)
	home := elsewhere(t)
	root := dir.folder("app", true)
	nested := dir.folder("app/Sources/Deep")
	expect(t, findRepository(nested, true, home) == repository{repositoryRoot, root}, "the folder with .git is the root")
	first, isRepository, ok := FirstSaveRoot(nested, home)
	expect(t, ok && first == root && isRepository, "the first save links the root: %q %v %v", first, isRepository, ok)
	expect(t, findRepository(dir.folder("plain"), true, home).kind == repositoryNone, "a plain folder is in no repository")
	// The home folder is never a repository root for the first-save rule.
	expect(t, findRepository(nested, true, root).kind == repositoryNone, "the home folder is no root")
	expect(t, findRepository(nested, false, root) == repository{repositoryRoot, root}, "unless the caller wants it")
}

func TestRepositoryAGitFileGitCannotReadIsUndetermined(t *testing.T) {
	dir := newRepoDir(t)
	home := elsewhere(t)
	worktree := dir.folder("wt")
	dir.gitFile(worktree, dir.at("missing/.git/worktrees/wt"))
	expect(t, findRepository(dir.folder("wt/src"), true, home) == repository{repositoryUndetermined, worktree}, "git cannot name the main folder")
	// Not even as a plain folder: a worktree belongs to a repository, wherever that is.
	_, _, ok := FirstSaveRoot(worktree, home)
	expect(t, !ok, "nothing is created for it")
	_, _, ok = FirstSaveRoot(worktree, dir.path)
	expect(t, !ok, "also not when it lies where work folders are")

	h := newHarness(t, harnessOptions{workingDirectory: worktree})
	save := h.fails("troy_save", args{"project": worktree, "kind": "note", "title": "x"})
	contains(t, save, "git worktree whose main repository Troy could not determine")
	contains(t, save, "troy_new_project")
	context := h.fails("troy_context", nil)
	contains(t, context, "No project is linked to")
	contains(t, context, "could not determine")
	expect(t, h.projectCount(false) == 0, "nothing was created")
	// An explicit link on the worktree folder still works.
	h.newProject("Linked", worktree)
	hasPrefix(t, h.ok("troy_context", nil), `Project #1 "Linked"`)
}

func TestRepositoryALinkedWorktreeBelongsToItsMainRepository(t *testing.T) {
	needsGit(t)
	dir := newRepoDir(t)
	home := elsewhere(t)
	main := dir.repository("main/app")
	worktree := dir.at("elsewhere/app-feature")
	dir.git(main, "worktree", "add", "-q", "-b", "feature", worktree)
	expect(t, isRoot(findRepository(worktree+separator, true, home), main), "the worktree's repository is its main folder")

	store := memoryStore(t, "")
	inWorktree := newHarness(t, harnessOptions{store: store, workingDirectory: worktree})
	hasPrefix(t, inWorktree.ok("troy_context", nil), pendingStart(main))
	expect(t, inWorktree.projectCount(false) == 0, "reading creates nothing")

	saved := inWorktree.ok("troy_save", args{"project": worktree, "kind": "note", "title": "From the worktree"})
	hasPrefix(t, saved, `Created project #1 "app", linked to `+main+".\nSaved #1 ")
	fromMain := newHarness(t, harnessOptions{store: store, workingDirectory: main})
	again := fromMain.ok("troy_save", args{"project": main, "kind": "note", "title": "From the main folder"})
	hasPrefix(t, again, `Saved #2 [note/open] in project #1 app.`)
	expect(t, inWorktree.projectCount(false) == 1, "one project for the repository")
	hasPrefix(t, inWorktree.ok("troy_context", nil), `Project #1 "app"`)
	// The main folder spelled through a link finds the same project.
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(dir.path, link); err == nil {
		spelled := filepath.Join(link, "main", "app")
		viaLink := newHarness(t, harnessOptions{store: store, workingDirectory: spelled})
		contains(t, viaLink.ok("troy_save", args{"project": spelled, "kind": "note", "title": "Via the link"}), "in project #1 app.")
		expect(t, inWorktree.projectCount(false) == 1, "still one project")
	} else {
		t.Logf("not checked through a link: %v", err)
	}
	contains(t, inWorktree.ok("troy_projects", nil), "← this folder")
	contains(t, inWorktree.ok("troy_search", args{"query": "worktree"}), "in project #1 app:")
	// troy_new_project from a worktree links the main folder too.
	other := newHarness(t, harnessOptions{workingDirectory: worktree})
	expect(t, sameFolder(linkedTo(t, other.ok("troy_new_project", args{"name": "Other"})), main), "troy_new_project links the main folder")
}

// A worktree may sit inside a folder that is linked to another project (a parent folder of
// several checkouts, or another repository). It still belongs to its main repository.
func TestRepositoryALinkAboveALinkedWorktreeDoesNotClaimIt(t *testing.T) {
	needsGit(t)
	dir := newRepoDir(t)
	main := dir.repository("main/app")
	enclosing := dir.folder("clients")
	worktree := filepath.Join(enclosing, "app-feature")
	dir.git(main, "worktree", "add", "-q", "-b", "feature", worktree)

	store := memoryStore(t, "")
	inMain := newHarness(t, harnessOptions{store: store, workingDirectory: main})
	inMain.newProject("Clients", enclosing)
	inWorktree := newHarness(t, harnessOptions{store: store, workingDirectory: worktree})
	// Nothing is linked to the main repository yet: the worktree waits for it, it is not part of "Clients".
	hasPrefix(t, inWorktree.ok("troy_context", nil), pendingStart(main))
	saved := inWorktree.ok("troy_save", args{"project": worktree, "kind": "note", "title": "From the worktree"})
	hasPrefix(t, saved, `Created project #2 "app", linked to `+main+".\n")
	hasPrefix(t, inWorktree.ok("troy_context", nil), `Project #2 "app"`)
	// A link inside the worktree itself is deliberate and wins.
	docs := dir.folder("clients/app-feature/docs")
	inMain.newProject("Docs", docs)
	hasPrefix(t, newHarness(t, harnessOptions{store: store, workingDirectory: docs}).ok("troy_context", nil), `Project #3 "Docs"`)
	// A plain folder next to the worktree still belongs to the enclosing project.
	notes := dir.folder("clients/notes")
	hasPrefix(t, newHarness(t, harnessOptions{store: store, workingDirectory: notes}).ok("troy_context", nil), `Project #1 "Clients"`)
}

func TestRepositoryASeparateGitDirIsNeverMistakenForItsMetadataFolder(t *testing.T) {
	needsGit(t)
	dir := newRepoDir(t)
	home := elsewhere(t)
	work := dir.folder("work/app")
	dir.folder("meta")
	dir.git("", "init", "-q", "--separate-git-dir", dir.at("meta/app.git"), work)
	dir.git(work, "commit", "-q", "--allow-empty", "-m", "init")
	worktree := dir.at("trees/app-two")
	dir.git(work, "worktree", "add", "-q", "-b", "two", worktree)
	// The work folder itself: its .git is a file, and git names the folder as the top level.
	expect(t, isRoot(findRepository(work+separator, true, home), work), "the work folder is its own root")
	h := newHarness(t, harnessOptions{workingDirectory: work})
	hasPrefix(t, h.ok("troy_save", args{"project": work, "kind": "note", "title": "x"}), `Created project #1 "app", linked to `+work+".")
	// A linked worktree: git lists the metadata folder as the main worktree, because nothing
	// records where the work folder is. That is no repository root, so nothing is created.
	expect(t, isUndetermined(findRepository(worktree, true, home), worktree), "the main folder of the worktree is not known")
	fromTree := newHarness(t, harnessOptions{store: h.store, workingDirectory: worktree})
	contains(t, fromTree.fails("troy_save", args{"project": worktree, "kind": "note", "title": "y"}), "could not determine")
	expect(t, h.projectCount(false) == 1, "nothing was created")
}

func TestRepositoryASubmoduleIsItsOwnRoot(t *testing.T) {
	needsGit(t)
	dir := newRepoDir(t)
	library := dir.repository("library")
	main := dir.repository("main")
	dir.git(main, "-c", "protocol.file.allow=always", "submodule", "add", "-q", library, "vendor/library")
	submodule := filepath.Join(main, "vendor", "library")
	expect(t, isRoot(findRepository(filepath.Join(submodule, "x"), true, elsewhere(t)), submodule), "a submodule is a repository of its own")
}

func TestRepositoryAWorktreeOfABareRepositoryCreatesNothing(t *testing.T) {
	needsGit(t)
	dir := newRepoDir(t)
	source := dir.repository("source")
	bare := dir.at("bare.git")
	dir.git("", "clone", "-q", "--bare", source, bare)
	worktree := dir.at("bare-tree")
	dir.git(bare, "worktree", "add", "-q", worktree, "main")
	expect(t, isUndetermined(findRepository(worktree, true, elsewhere(t)), worktree), "a bare repository has no main folder")
	h := newHarness(t, harnessOptions{workingDirectory: worktree})
	contains(t, h.fails("troy_save", args{"project": worktree, "kind": "note", "title": "x"}), "could not determine")
	h.fails("troy_context", nil)
	expect(t, h.projectCount(false) == 0, "nothing was created")
}

func TestRepositoryASlowProgramIsStoppedAtTheTimeLimit(t *testing.T) {
	// The test binary stands in for sleep, echo and false (see TestMain).
	self := must(os.Executable())(t)
	as := func(program string) []string { return append(os.Environ(), "TROY_TEST_PROGRAM="+program) }
	started := time.Now()
	_, ok := runProgram(self, nil, 300*time.Millisecond, as("sleep"))
	expect(t, !ok, "a program that overruns gives nothing")
	expect(t, time.Since(started) < 2*time.Second, "and is not waited for: %v", time.Since(started))
	output, ok := runProgram(self, nil, time.Minute, as("echo"))
	expect(t, ok && output == "hello\n", "what a program prints comes back: %q %v", output, ok)
	_, ok = runProgram(self, nil, time.Minute, as("false"))
	expect(t, !ok, "a program that fails gives nothing")
	_, ok = runProgram(filepath.Join(t.TempDir(), "no-such-program"), nil, time.Minute, as("echo"))
	expect(t, !ok, "a program that is not there gives nothing")
	_, ok = runProgram(self, nil, 0, as("echo"))
	expect(t, !ok, "no time at all gives nothing")
}

// MARK: First save and the pending reply

func TestRepositoryContextInARepositoryWithoutAProjectSaysHowToStart(t *testing.T) {
	dir := newRepoDir(t)
	root := dir.folder("my app", true)
	h := newHarness(t, harnessOptions{workingDirectory: dir.folder("my app/src")})
	tempOutsideWorkPlaces(t, dir.path, h.server.home)
	quotedRoot := JSONString(root).Text()
	equal(t, h.ok("troy_context", nil), "No project yet for this repository: "+root+"\n"+
		"Record this session's work without being asked: troy_save each decision (with its reason), finding and finished piece of work as it happens. The first save with \"project\": "+quotedRoot+" creates the project, named after the folder and linked to it.\n"+
		"There are no projects yet.")
	// Searching the folder before its first save finds nothing, and says why, without failing.
	equal(t, h.ok("troy_search", args{"query": "importer", "project": root}),
		"No results for \"importer\": this repository has no project yet, so nothing is saved for it. The first troy_save with \"project\": "+quotedRoot+" creates it. To search the other projects pass all_projects: true.")
	h.newProject("A")
	h.newProject("B")
	others := h.ok("troy_context", nil)
	expect(t, strings.HasSuffix(others, "\nOther projects: #2 B, #1 A.") || strings.HasSuffix(others, "\nOther projects: #1 A, #2 B."),
		"the other projects are listed: %s", others)
	// Reading created nothing.
	expect(t, h.projectCount(false) == 2, "reading creates nothing")
	// A name that matches nothing is an error, also from TROY_PROJECT. The repository's own
	// folder named outright is the same question as naming nothing, and gets the same hint.
	named := newHarness(t, harnessOptions{store: h.store, environment: map[string]string{"TROY_PROJECT": "nope"}, workingDirectory: root})
	named.fails("troy_context", nil)
	hasPrefix(t, h.ok("troy_context", args{"project": root}), pendingStart(root))
	hasPrefix(t, h.ok("troy_context", args{"project": filepath.Join(root, "src")}), pendingStart(root))
	byFolder := newHarness(t, harnessOptions{store: h.store, environment: map[string]string{"TROY_PROJECT": root}, workingDirectory: topFolder()})
	hasPrefix(t, byFolder.ok("troy_context", nil), pendingStart(root))
	// A folder outside any repository is still an error.
	h.fails("troy_context", args{"project": dir.path})
	expect(t, h.projectCount(false) == 2, "nothing was created")
}

func TestRepositoryFirstSaveCreatesTheProjectNamedAfterTheFolder(t *testing.T) {
	dir := newRepoDir(t)
	root := dir.folder("dev/app", true)
	h := newHarness(t, harnessOptions{workingDirectory: root})
	h.newProject("app")
	saved := h.ok("troy_save", args{"project": root + separator + "src" + separator, "kind": "task", "title": "First", "paths": list{"src"}})
	lines := strings.Split(saved, "\n")
	equal(t, lines[0], `Created project #2 "app (dev)", linked to `+root+".")
	if len(lines) > 1 {
		equal(t, lines[1], `Saved #1 [task/open] in project #2 app (dev).`)
	} else {
		t.Errorf("the reply has one line: %s", saved)
	}
	hasPrefix(t, h.ok("troy_context", nil), `Project #2 "app (dev)"`)
	hasPrefix(t, h.ok("troy_save", args{"project": root, "kind": "note", "title": "Second"}), "Saved #2 ")
	// Without "project" a save is still refused, even in the linked folder.
	contains(t, h.fails("troy_save", args{"kind": "note", "title": "x"}), `"project" is required`)
}

// MARK: Work folders in no repository

// A folder in no repository is a project too when it sits where work is kept: its first save
// creates the project, linked to the folder itself. (In real use a work folder that was no
// repository went a day of sessions without one record, because only repositories got a project.)
func TestRepositoryAWorkFolderInNoRepositoryGetsItsProjectOnTheFirstSave(t *testing.T) {
	dir := newRepoDir(t)
	work := dir.folder("dev/cs")
	h := newHarness(t, harnessOptions{workingDirectory: work, home: dir.path})
	quotedWork := JSONString(work).Text()
	equal(t, h.ok("troy_context", nil), "No project yet for this folder: "+work+"\n"+
		"Record this session's work without being asked: troy_save each decision (with its reason), finding and finished piece of work as it happens. The first save with \"project\": "+quotedWork+" creates the project, named after the folder and linked to it.\n"+
		"There are no projects yet.")
	equal(t, h.ok("troy_search", args{"query": "importer", "project": work}),
		"No results for \"importer\": this folder has no project yet, so nothing is saved for it. The first troy_save with \"project\": "+quotedWork+" creates it. To search the other projects pass all_projects: true.")
	expect(t, h.projectCount(false) == 0, "reading creates nothing")
	saved := h.ok("troy_save", args{"project": work, "kind": "note", "title": "First"})
	hasPrefix(t, saved, `Created project #1 "cs", linked to `+work+".\nSaved #1 ")
	hasPrefix(t, h.ok("troy_context", nil), `Project #1 "cs"`)
	hasPrefix(t, h.ok("troy_save", args{"project": work, "kind": "note", "title": "Second"}), "Saved #2 ")
	// A folder below it has no boundary of its own and belongs to the same project.
	below := newHarness(t, harnessOptions{store: h.store, workingDirectory: dir.folder("dev/cs/notes/2026"), home: dir.path})
	hasPrefix(t, below.ok("troy_context", nil), `Project #1 "cs"`)
	expect(t, h.projectCount(false) == 1, "one project")
	// The hook's answer before the database exists is the same folder.
	sibling := dir.folder("dev/other")
	first, isRepository, ok := FirstSaveRoot(sibling, dir.path)
	expect(t, ok && first == sibling && !isRepository, "the folder itself: %q %v %v", first, isRepository, ok)
}

// The folder a session runs in is taken as it is: nothing walks up, and a project made for a
// folder below does not stop the one above from getting its own.
func TestRepositoryASubfolderSavedFirstDoesNotBlockTheFolderAboveIt(t *testing.T) {
	dir := newRepoDir(t)
	notes := dir.folder("dev/cs/notes")
	cs := dir.folder("dev/cs")
	inNotes := newHarness(t, harnessOptions{workingDirectory: notes, home: dir.path})
	hasPrefix(t, inNotes.ok("troy_save", args{"project": notes, "kind": "note", "title": "n"}), `Created project #1 "notes"`)
	inCS := newHarness(t, harnessOptions{store: inNotes.store, workingDirectory: cs, home: dir.path})
	hasPrefix(t, inCS.ok("troy_context", nil), "No project yet for this folder: "+cs+"\n")
	hasPrefix(t, inCS.ok("troy_save", args{"project": cs, "kind": "note", "title": "c"}), `Created project #2 "cs"`)
	// Each keeps its own from then on: the closest link decides.
	hasPrefix(t, inNotes.ok("troy_context", nil), `Project #1 "notes"`)
	hasPrefix(t, inCS.ok("troy_context", nil), `Project #2 "cs"`)
}

// Where Troy makes no project on its own. The folders right in the home folder hold
// projects (a link there would take every plain folder below it); the rest are places nobody
// keeps work in. These are real folders, judged by the rule of the system the test runs on;
// plain_folder_test.go has the rule of every system.
func TestRepositoryPlacesThatHoldProjectsOrNoWorkAreNotTakenForOne(t *testing.T) {
	dir := newRepoDir(t)
	home := dir.path
	want := func(relative string, refusal Refusal) {
		t.Helper()
		if got := plainFolderRefusal(dir.folder(relative), home); got != refusal {
			t.Errorf("%s: got %v, want %v", relative, got, refusal)
		}
	}
	expect(t, plainFolderRefusal(home, home) == HoldsProjects, "the home folder holds projects")
	expect(t, plainFolderRefusal(topFolder(), home) == HoldsProjects, "the top of the file system holds projects")
	want("dev", HoldsProjects)
	want("Documents", HoldsProjects)
	want("dev/app", NoRefusal)
	want("Desktop/기획/deep", NoRefusal)
	// Hidden anywhere on the way, application data, and a client's project-less chats.
	want(".config/tool", NotForWork)
	want("dev/.cache/x", NotForWork)
	want("Documents/Codex/2026-11-10/new-chat", NotForWork)
	want("Documents/Codex", NotForWork)
	want("Documents/Work/plan", NoRefusal)
	// `~/Library` is a folder right in the home folder like any other.
	want("Library", HoldsProjects)
	switch runtime.GOOS {
	case "darwin":
		want("Library/Application Support/Claude/scratch/one", NotForWork)
		// Cloud drives live under Library, and count from the drive, like the home folder.
		want("Library/Mobile Documents/com~apple~CloudDocs", HoldsProjects)
		want("Library/Mobile Documents/com~apple~CloudDocs/Work", HoldsProjects)
		want("Library/Mobile Documents/com~apple~CloudDocs/Work/기획", NoRefusal)
		want("Library/CloudStorage/Dropbox/work/site", NoRefusal)
		want("Library/CloudStorage/Dropbox/work", HoldsProjects)
		want("Library/Mobile Documents", NotForWork)
		// A hidden drive is hidden.
		want("Library/CloudStorage/.provider/work/site", NotForWork)
	case "windows":
		want("AppData", HoldsProjects)
		want("AppData/Local/Tool/scratch", NotForWork)
	}
	// A missing folder is never one.
	expect(t, plainFolderRefusal(dir.at("dev/missing"), home) == NotForWork, "a folder that is not there")
	// Outside the home folder only another volume counts.
	away := elsewhere(t)
	if plainFolderRefusal(dir.path, away) != NoRefusal {
		expect(t, plainFolderRefusal(dir.folder("dev/app"), away) == NotForWork, "outside the home folder")
	}
	system := "/usr/local"
	if runtime.GOOS == "windows" {
		system = os.Getenv("SystemRoot")
	}
	expect(t, plainFolderRefusal(system, home) == NotForWork, "%s is a system folder", system)
	// A link is judged by where it leads.
	dir.link(dir.at("Documents/Codex/2026-11-10/new-chat"), dir.at("dev/chat"))
	dir.link(dir.at("Documents/Work/plan"), dir.at("dev/linked"))
	expect(t, plainFolderRefusal(dir.at("dev/chat"), home) == NotForWork, "a link into the chats folder")
	expect(t, plainFolderRefusal(dir.at("dev/linked"), home) == NoRefusal, "a link to a work folder")

	// The chats folder under another spelling: stored in lower case, or a link itself.
	lower := newRepoDir(t)
	expect(t, plainFolderRefusal(lower.folder("Documents/codex/2026-11-10/chat"), lower.path) == NotForWork, "the chats folder in lower case")
	moved := newRepoDir(t)
	chats := moved.folder("dev/chats/2026-11-10/talk")
	moved.folder("Documents")
	moved.link(moved.at("dev/chats"), moved.at("Documents/Codex"))
	expect(t, plainFolderRefusal(moved.at("Documents/Codex/2026-11-10/talk"), moved.path) == NotForWork, "the chats folder as a link")
	expect(t, plainFolderRefusal(chats, moved.path) == NoRefusal, "the same folder under its own name is a work folder")
}

func TestRepositoryAFolderTroyDoesNotTakeForAProjectSaysWhy(t *testing.T) {
	dir := newRepoDir(t)
	// Outside the home folder: the temporary folder the tests run in.
	plain := dir.folder("plain")
	h := newHarness(t, harnessOptions{workingDirectory: plain})
	tempOutsideWorkPlaces(t, plain, h.server.home)
	places := map[string]string{
		"darwin":  "the home folder, an iCloud Drive or cloud-storage folder, or another volume",
		"windows": "the home folder or a drive",
	}[runtime.GOOS]
	if places == "" {
		places = "the home folder or a mounted disk (/mnt, /media, /run/media)"
	}
	equal(t, h.fails("troy_save", args{"project": plain, "kind": "note", "title": "x"}),
		"Troy does not create a project for "+plain+" on its own: it is not in a git repository, and outside one Troy only takes an existing, visible folder at least two levels below "+places+". Pass an existing project's id or name, or create one with troy_new_project and \"path\".")
	context := h.fails("troy_context", nil)
	hasPrefix(t, context, "No project is linked to "+plain+". ")
	hasSuffix(t, context, `Pass "project", or link this folder with troy_new_project.`)
	expect(t, h.projectCount(false) == 0, "nothing was created")

	// A folder right in the home folder holds projects: nothing is created for it, and nothing
	// says to link it, because a project there would take every plain folder below it.
	dev := dir.folder("dev")
	top := newHarness(t, harnessOptions{workingDirectory: dev, home: dir.path})
	equal(t, top.fails("troy_save", args{"project": dev, "kind": "note", "title": "x"}),
		"Troy does not create a project for "+dev+" on its own: the home folder, a drive and the folders right in them hold projects, and Troy does not take them for one. Pass an existing project's id or name, or the folder of the project itself.")
	equal(t, top.fails("troy_context", nil),
		"No project is linked to "+dev+", and Troy does not create one here: the home folder, a drive and the folders right in them hold projects, and Troy does not take them for one. There are no active projects yet. Pass \"project\": an id or a name.")
	// troy_new_project there makes the project without linking the folder, unless a path asks for it.
	equal(t, top.ok("troy_new_project", args{"name": "Scratch"}),
		`Created project #1 "Scratch". It is not linked to a folder, because `+dev+` holds projects rather than being one; pass path to link a folder. Use "project": 1 in troy_save.`)
	hasPrefix(t, top.ok("troy_new_project", args{"name": "Asked", "path": dev}), `Created project #2 "Asked", linked to `+dev+".")
	// The same for `~/Library`, which holds every application's folders.
	library := dir.folder("Library")
	inLibrary := newHarness(t, harnessOptions{store: top.store, workingDirectory: library, home: dir.path})
	contains(t, inLibrary.ok("troy_new_project", args{"name": "Stray"}), "It is not linked to a folder, because "+library+" holds projects")
	// And for the home folder itself, which says so in its own words.
	atHome := newHarness(t, harnessOptions{store: top.store, workingDirectory: dir.path, home: dir.path})
	equal(t, atHome.ok("troy_new_project", args{"name": "Homely"}),
		`Created project #4 "Homely". It is not linked to a folder, because the working folder is your home folder; pass path to link one. Use "project": 4 in troy_save.`)
}

// When git does not answer for a `.git` file that is no linked worktree (a submodule, a
// separate git dir), the folder is still a repository: a plain folder's project above it
// does not take it, and nothing is created until git can name its root.
func TestRepositoryARepositoryGitCannotAnswerForIsStillABoundary(t *testing.T) {
	dir := newRepoDir(t)
	work := dir.folder("dev/work")
	api := dir.folder("dev/work/api")
	meta := dir.folder("meta/api.git")
	dir.gitFile(api, meta)
	rememberRepository(api, "", false)
	expect(t, findRepository(api, true, dir.path) == repository{repositoryUndetermined, api}, "git did not answer")
	_, linked := linkedWorktree(api)
	expect(t, !linked, "and it is no linked worktree")
	h := newHarness(t, harnessOptions{workingDirectory: api, home: dir.path})
	id := h.newProject("Work", work)
	context := h.fails("troy_context", nil)
	expect(t, !strings.HasPrefix(context, "Project #"), "the project above does not take it: %s", context)
	h.fails("troy_save", args{"project": api, "kind": "note", "title": "x"})
	expect(t, len(must(h.store.List(core.RecordQuery{ProjectID: &id}))(t)) == 0, "nothing was saved")
	// A link on the folder itself still claims it.
	own := h.newProject("API", api)
	hasPrefix(t, h.ok("troy_context", nil), fmt.Sprintf(`Project #%d "API"`, own))
}

// Above a linked worktree the enclosing repositories go on from the worktree's main
// repository, not from the repository the worktree happens to sit in, and a `.git` file
// that leads nowhere says nothing about its folder.
func TestRepositoryEnclosingRepositoriesFollowAWorktreeToItsMainRepository(t *testing.T) {
	dir := newRepoDir(t)
	// A worktree of `a` checked out inside the unrelated repository `b`, with a clone in it.
	a := dir.folder("dev/a", true)
	b := dir.folder("dev/b", true)
	wt := dir.folder("dev/b/wt")
	admin := dir.folder("dev/a/.git/worktrees/wt")
	dir.write(filepath.Join(admin, "commondir"), "../..\n")
	dir.gitFile(wt, admin)
	lib := dir.folder("dev/b/wt/lib", true)
	rememberRepository(wt, a, true)
	equal(t, strings.Join(enclosingRepositories(lib, dir.path), "|"), wt+"|"+a)
	h := newHarness(t, harnessOptions{workingDirectory: lib, home: dir.path})
	h.newProject("B", b)
	hasPrefix(t, h.ok("troy_context", nil), pendingStart(lib))
	// When git cannot name the main repository the walk ends at the worktree.
	rememberRepository(wt, "", false)
	equal(t, strings.Join(enclosingRepositories(lib, dir.path), "|"), wt)
	hasPrefix(t, h.ok("troy_context", nil), pendingStart(lib))
	// A link on the worktree itself reaches the repository nested in it.
	own := h.newProject("WT", wt)
	hasPrefix(t, h.ok("troy_context", nil), fmt.Sprintf(`Project #%d "WT"`, own))

	// The usual layout: the worktree sits inside its own main repository, whose link reaches in.
	other := newRepoDir(t)
	main := other.folder("dev/app", true)
	inside := other.folder("dev/app/.claude/worktrees/fix")
	entry := other.folder("dev/app/.git/worktrees/fix")
	other.write(filepath.Join(entry, "commondir"), "../..\n")
	other.gitFile(inside, entry)
	dep := other.folder("dev/app/.claude/worktrees/fix/vendor/dep", true)
	rememberRepository(inside, main, true)
	g := newHarness(t, harnessOptions{workingDirectory: dep, home: other.path})
	id := g.newProject("App", main)
	hasPrefix(t, g.ok("troy_context", nil), fmt.Sprintf(`Project #%d "App"`, id))

	// A plain folder with a stale `.git` file does not own the repositories below it.
	third := newRepoDir(t)
	work := third.folder("dev/work")
	third.gitFile(work, third.at("gone/.git/worktrees/work"))
	api := third.folder("dev/work/api", true)
	expect(t, len(enclosingRepositories(api, third.path)) == 0, "a stale .git file encloses nothing")
	k := newHarness(t, harnessOptions{workingDirectory: api, home: third.path})
	k.newProject("Work", work)
	hasPrefix(t, k.ok("troy_context", nil), pendingStart(api))
}

// A project linked to a plain folder never takes the repositories below it: a repository is
// its own project, whether it was there when the folder was linked or came later.
func TestRepositoryAPlainFoldersProjectDoesNotReachIntoARepositoryBelowIt(t *testing.T) {
	dir := newRepoDir(t)
	work := dir.folder("dev/work")
	h := newHarness(t, harnessOptions{workingDirectory: work, home: dir.path})
	hasPrefix(t, h.ok("troy_save", args{"project": work, "kind": "note", "title": "w"}), `Created project #1 "work"`)
	// `git init` below it, afterwards.
	api := dir.folder("dev/work/api", true)
	inAPI := newHarness(t, harnessOptions{store: h.store, workingDirectory: dir.folder("dev/work/api/src"), home: dir.path})
	hasPrefix(t, inAPI.ok("troy_context", nil), pendingStart(api))
	hasPrefix(t, inAPI.ok("troy_save", args{"project": api, "kind": "note", "title": "a"}), `Created project #2 "api", linked to `+api+".")
	hasPrefix(t, inAPI.ok("troy_context", nil), `Project #2 "api"`)
	// A plain folder next to it still belongs to the folder's project.
	notes := newHarness(t, harnessOptions{store: h.store, workingDirectory: dir.folder("dev/work/notes"), home: dir.path})
	hasPrefix(t, notes.ok("troy_context", nil), `Project #1 "work"`)
	// An archived project on the plain folder does not block the repository either.
	archive(t, h.store, 1)
	web := dir.folder("dev/work/web", true)
	inWeb := newHarness(t, harnessOptions{store: h.store, workingDirectory: web, home: dir.path})
	hasPrefix(t, inWeb.ok("troy_save", args{"project": web, "kind": "note", "title": "b"}), `Created project #3 "web"`)
	contains(t, notes.fails("troy_context", nil), "which is archived")
}

// A repository nested in a linked repository still belongs to that one (a vendored clone, a
// scratch checkout), and only a link on an enclosing repository's root reaches it.
func TestRepositoryARepositoryNestedInALinkedRepositoryStaysWithIt(t *testing.T) {
	dir := newRepoDir(t)
	outer := dir.folder("dev/app", true)
	inner := dir.folder("dev/app/vendor/lib", true)
	equal(t, strings.Join(enclosingRepositories(inner, dir.path), "|"), outer)
	expect(t, len(enclosingRepositories(outer, dir.path)) == 0, "the outer repository is nested in nothing")
	// The home folder is never an enclosing repository.
	expect(t, len(enclosingRepositories(inner, outer)) == 0, "the home folder encloses nothing")
	h := newHarness(t, harnessOptions{workingDirectory: inner, home: dir.path})
	id := h.newProject("App", outer)
	hasPrefix(t, h.ok("troy_context", nil), fmt.Sprintf(`Project #%d "App"`, id))

	// A link on a plain folder inside the outer repository is above the inner one and is not
	// a repository root, so it does not reach in; the outer root's link does.
	other := newRepoDir(t)
	area := other.folder("dev/mono/packages")
	mono := other.folder("dev/mono", true)
	pkg := other.folder("dev/mono/packages/pkg", true)
	g := newHarness(t, harnessOptions{workingDirectory: pkg, home: other.path})
	areaID := g.newProject("Area", area)
	hasPrefix(t, g.ok("troy_context", nil), pendingStart(pkg))
	monoID := g.newProject("Mono", mono)
	hasPrefix(t, g.ok("troy_context", nil), fmt.Sprintf(`Project #%d "Mono"`, monoID))
	// Plain folders of the outer repository still go to the closest link.
	inArea := newHarness(t, harnessOptions{store: g.store, workingDirectory: other.folder("dev/mono/packages/docs"), home: other.path})
	hasPrefix(t, inArea.ok("troy_context", nil), fmt.Sprintf(`Project #%d "Area"`, areaID))
}

func TestRepositoryAnArchivedRepositoryProjectIsNamedAndNotDuplicated(t *testing.T) {
	dir := newRepoDir(t)
	root := dir.folder("old", true)
	h := newHarness(t, harnessOptions{workingDirectory: root})
	id := h.newProject("Old", root)
	archive(t, h.store, id)
	save := h.fails("troy_save", args{"project": root, "kind": "note", "title": "x"})
	contains(t, save, fmt.Sprintf(`#%d "Old" is archived`, id))
	contains(t, save, "Unarchive it in the Troy app, or pass another project")
	lacks(t, h.fails("troy_context", nil), "No project yet")
	expect(t, h.projectCount(true) == 1, "no second project was made")
}

// MARK: Folder references

func TestRepositoryAFolderReferenceWorksInEveryToolThatTakesAProject(t *testing.T) {
	dir := newRepoDir(t)
	linked := dir.folder("linked")
	h := newHarness(t, harnessOptions{workingDirectory: dir.folder("elsewhere")})
	id := h.newProject("Linked", linked)
	h.newProject("Other")
	sub := linked + separator + "deep" + separator + ".." + separator + "deep"
	hasPrefix(t, h.ok("troy_context", args{"project": sub}), fmt.Sprintf(`Project #%d "Linked"`, id))
	contains(t, h.ok("troy_save", args{"project": sub, "kind": "note", "title": "Folder note"}), fmt.Sprintf("in project #%d Linked.", id))
	contains(t, h.ok("troy_search", args{"query": "folder", "project": linked}), fmt.Sprintf("in project #%d Linked:", id))
	missing := fixedPath("nowhere", "at", "all")
	contains(t, h.fails("troy_search", args{"query": "folder", "project": missing}), "No project is linked to "+missing)
	h.fails("troy_context", args{"project": fixedPath("nowhere")})
	// TROY_PROJECT may name a folder too.
	env := newHarness(t, harnessOptions{store: h.store, environment: map[string]string{"TROY_PROJECT": linked}})
	hasPrefix(t, env.ok("troy_context", nil), fmt.Sprintf(`Project #%d "Linked"`, id))
	// `~` is the home folder; a name is no folder.
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	folder, ok := folderReference("~" + separator + "x" + separator)
	expect(t, ok && folder == filepath.Join(core.HomeDir(), "x"), "~ is the home folder: %q", folder)
	_, ok = folderReference("app")
	expect(t, !ok, "a name is no folder")
}

// MARK: Usage note

// run calls a tool directly, with a note of its own, as the server does.
func runTool(t *testing.T, store *core.Store, folder, tool string, arguments args) (string, *UsageNote, error) {
	t.Helper()
	note := NewUsageNote()
	runtime := NewRuntime(store, RuntimeOptions{
		Environment: map[string]string{}, WorkingDirectory: folder, Home: elsewhere(t), Usage: note,
	})
	spec, ok := FindTool(tool)
	if !ok {
		t.Fatalf("no tool %s", tool)
	}
	members, _ := JSONFrom(arguments).ObjectValue()
	text, err := spec.Run(runtime, NewArguments(tool, members))
	return text, note, err
}

// noted reports whether the note holds every field with the value given (written as for JSONFrom).
func noted(t *testing.T, note *UsageNote, fields args) {
	t.Helper()
	for key, want := range fields {
		got, ok := note.Field(key)
		if !ok || !got.Equal(JSONFrom(want)) {
			t.Errorf("the note has %s = %s, want %s (all of it: %s)", key, got.Text(), JSONFrom(want).Text(), note.Detail())
		}
	}
}

func notedProject(t *testing.T, note *UsageNote, want int64) {
	t.Helper()
	switch {
	case want == 0 && note.ProjectID != nil:
		t.Errorf("the note names project %d, want none", *note.ProjectID)
	case want != 0 && (note.ProjectID == nil || *note.ProjectID != want):
		t.Errorf("the note names project %v, want %d", note.ProjectID, want)
	}
}

func TestRepositoryToolsFillTheUsageNote(t *testing.T) {
	dir := newRepoDir(t)
	root := dir.folder("app", true)
	store := memoryStore(t, "me/1")
	run := func(tool string, arguments args) *UsageNote {
		t.Helper()
		_, note, err := runTool(t, store, root, tool, arguments)
		check(t, err)
		return note
	}

	note := run("troy_context", nil)
	noted(t, note, args{"state": "pending"})
	notedProject(t, note, 0)

	note = run("troy_save", args{"project": root, "kind": "task", "title": "Export the graph", "paths": list{"src"}})
	notedProject(t, note, 1)
	noted(t, note, args{"id": 1, "kind": "task", "links": 0, "similar": 0, "advisories": list{}, "deduplicated": false, "created_project": true})

	// The parent is similar too, but a record the new one is linked to is not counted.
	note = run("troy_save", args{"project": 1, "kind": "task", "title": "Export the graph twice", "parent": 1, "paths": list{"src"}})
	noted(t, note, args{"created_project": false, "links": 1, "similar": 0})
	note = run("troy_save", args{"project": 1, "kind": "note", "title": "Export the graph thrice"})
	noted(t, note, args{"id": 3, "links": 0, "similar": 2})

	note = run("troy_context", nil)
	noted(t, note, args{"state": "project", "records": 3, "doing": 0, "advisories": 0})
	notedProject(t, note, 1)

	note = run("troy_update", args{"id": 1, "status": "doing"})
	noted(t, note, args{"id": 1, "status": "doing", "claim": "claimed"})
	notedProject(t, note, 1)

	// Another agent: refused, then takeover with a path-overlap advisory.
	store.SetAgent("you/2")
	_, refused, err := runTool(t, store, root, "troy_update", args{"id": 1, "status": "done"})
	expect(t, err != nil, "the claim is refused")
	noted(t, refused, args{"claim": "refused"})
	takeover := run("troy_update", args{"id": 1, "status": "doing", "takeover": true})
	noted(t, takeover, args{"claim": "takeover"})
	_, statusNoted := takeover.Field("status")
	expect(t, !statusNoted, "a takeover changes no status: %s", takeover.Detail())
	store.SetAgent("me/1")
	note = run("troy_update", args{"id": 2, "status": "doing"})
	noted(t, note, args{"advisories": list{"pathOverlap"}})

	note = run("troy_link", args{"from": 2, "to": 1, "relation": "relates_to"})
	noted(t, note, args{"added": 1, "removed": 0})
	notedProject(t, note, 1)
	note = run("troy_link", args{"from": 2, "to": 1, "relation": "relates_to", "remove": true})
	noted(t, note, args{"added": 0, "removed": 1})

	note = run("troy_search", args{"query": "export", "limit": 1})
	noted(t, note, args{"hits": 1, "all": false, "more": true})
	notedProject(t, note, 1)
	note = run("troy_search", args{"query": "export", "all_projects": true})
	noted(t, note, args{"all": true})
	notedProject(t, note, 0)

	note = run("troy_read", args{"ids": list{1, 2, 99}})
	// #1 was last written by you/2 (the takeover); #2 by me/1.
	noted(t, note, args{"ids": list{1, 2, 99}, "found": 2, "foreign": 1})

	note = run("troy_projects", nil)
	noted(t, note, args{"count": 1})
	note = run("troy_new_project", args{"name": "Second", "path": dir.at("second")})
	noted(t, note, args{"created_project": true})
	notedProject(t, note, 2)

	// Nothing that names a title, a query or a folder.
	text := note.Detail() + refused.Detail() + takeover.Detail()
	lacks(t, text, "/")
	lacks(t, text, `\`)
	lacks(t, text, "export")
}

// Work that moves to a repository of its own: the session still runs in the old project's
// folder, so the first save for the new folder says where the earlier records are and how
// to bring them over. Nothing moves on its own.
func TestRepositoryAProjectCreatedFromAnotherProjectsSessionSaysHowToMoveRecords(t *testing.T) {
	dir := newRepoDir(t)
	old := dir.folder("shop", true)
	fresh := dir.folder("shop-docs", true)
	h := newHarness(t, harnessOptions{workingDirectory: old})
	first := h.ok("troy_save", args{"project": old, "kind": "task", "title": "Write the upgrade guide"})
	hasPrefix(t, first, `Created project #1 "shop", linked to `+old+".\nSaved #1 ")

	split := h.ok("troy_save", args{"project": fresh, "kind": "result", "title": "Moved the guide to its own repository"})
	lines := strings.Split(split, "\n")
	if len(lines) != 3 {
		t.Fatalf("want three lines, got: %s", split)
	}
	equal(t, lines[0], `Created project #2 "shop-docs", linked to `+fresh+".")
	equal(t, lines[1], `This session runs in project #1 "shop". If records there belong to this project instead, move them with troy_update {"id": …, "project": 2}; link the ones both projects need.`)
	hasPrefix(t, lines[2], "Saved #2 ")
	// Following it.
	contains(t, h.ok("troy_update", args{"id": 1, "project": 2}), "moved from project #1 shop to #2 shop-docs")
	contains(t, h.ok("troy_context", args{"project": fresh}), "READY\n#1 Write the upgrade guide")

	// A session that runs in the new folder itself, or in no project's folder, is told nothing.
	third := dir.folder("third", true)
	inside := newHarness(t, harnessOptions{store: h.store, workingDirectory: third})
	lacks(t, inside.ok("troy_save", args{"project": third, "kind": "note", "title": "x"}), "This session runs")
	fourth := dir.folder("fourth", true)
	outside := newHarness(t, harnessOptions{store: h.store, workingDirectory: nowhere()})
	lacks(t, outside.ok("troy_save", args{"project": fourth, "kind": "note", "title": "y"}), "This session runs")
	// `TROY_PROJECT` says which project the session works in, as it does for troy_context: a
	// session that names the new folder there is not sent back to the folder it runs in.
	fifth := dir.folder("fifth", true)
	chosen := newHarness(t, harnessOptions{store: h.store, environment: map[string]string{"TROY_PROJECT": fifth}, workingDirectory: old})
	lacks(t, chosen.ok("troy_save", args{"project": fifth, "kind": "note", "title": "z"}), "This session runs")
}

// MARK: What git is asked, and how long its answer is kept

// Git's answer is kept for 30 seconds per folder and contents of its `.git` file. (New with
// the port: the Swift tests pinned the key, not the time.)
func TestRepositoryGitsAnswerIsKeptForHalfAMinute(t *testing.T) {
	dir := newRepoDir(t)
	home := elsewhere(t)
	main := dir.folder("main", true)
	worktree := dir.folder("wt")
	// The target is not there, so git, asked again, has no answer.
	dir.gitFile(worktree, dir.at("main/.git/worktrees/wt"))
	now := time.Now()
	gitMemo.Lock()
	gitMemo.now = func() time.Time { return now }
	gitMemo.Unlock()
	defer func() {
		gitMemo.Lock()
		gitMemo.now = time.Now
		gitMemo.Unlock()
	}()
	rememberRepository(worktree, main, true)
	expect(t, isRoot(findRepository(worktree, true, home), main), "the answer is remembered")
	now = now.Add(29 * time.Second)
	expect(t, isRoot(findRepository(worktree, true, home), main), "and still after 29 seconds")
	now = now.Add(2 * time.Second)
	expect(t, isUndetermined(findRepository(worktree, true, home), worktree), "after 30 seconds git is asked again")
}

func TestRepositoryTheEnvironmentGitRunsWith(t *testing.T) {
	clean := gitEnvironment(map[string]string{
		"GIT_DIR": "/elsewhere/.git", "GIT_WORK_TREE": "/elsewhere", "GIT_OPTIONAL_LOCKS": "1", "PATH": "/usr/bin:/bin", "GITHUB_TOKEN": "x",
	})
	_, hasDir := clean["GIT_DIR"]
	_, hasTree := clean["GIT_WORK_TREE"]
	expect(t, !hasDir && !hasTree, "the caller's GIT_ variables are gone: %v", clean)
	expect(t, clean["GIT_OPTIONAL_LOCKS"] == "0" && clean["GIT_TERMINAL_PROMPT"] == "0", "reading takes no locks and asks nothing: %v", clean)
	expect(t, clean["PATH"] == "/usr/bin:/bin" && clean["GITHUB_TOKEN"] == "x", "everything else stays: %v", clean)
	equal(t, strings.Join(outputLines("a\n\nb\n"), "|"), "a|b")
}

func TestRepositoryGitDoesNotInheritTheOwnerKeys(t *testing.T) {
	clean := gitEnvironment(map[string]string{"TROY_REMOTE_KEY": "k1", "TROY_OWNER_KEY": "k2", "TROY_DB": "/x.db"})
	_, hasRemote := clean["TROY_REMOTE_KEY"]
	_, hasOwner := clean["TROY_OWNER_KEY"]
	expect(t, !hasRemote && !hasOwner, "the keys are gone: %v", clean)
	expect(t, clean["TROY_DB"] == "/x.db", "other Troy variables stay: %v", clean)
}
