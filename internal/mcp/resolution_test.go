package mcp

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/sjk0503/troy/internal/core"
)

// Port of Tests/TroyMCPTests/ResolutionTests.swift (ResolutionTests and ResolutionEdgeTests).
//
// One resolution path for a folder, whatever git answers. These build linked worktrees by
// hand and tell the repository code what git "said", so no git is needed and the failure
// case is exact.

// worktreeLayout is a main repository at `main/app` and a linked worktree of it at
// `clients/app-feature`, inside a folder linked to the project "Clients".
type worktreeLayout struct {
	t         *testing.T
	dir       *repoDir
	main      string
	enclosing string
	worktree  string
	store     *core.Store
}

func newWorktreeLayout(t *testing.T) *worktreeLayout {
	t.Helper()
	dir := newRepoDir(t)
	layout := &worktreeLayout{t: t, dir: dir}
	layout.main = dir.folder("main/app", true)
	meta := dir.folder("main/app/.git/worktrees/app-feature")
	dir.write(filepath.Join(meta, "commondir"), "../..\n")
	layout.enclosing = dir.folder("clients")
	layout.worktree = dir.folder("clients/app-feature")
	dir.gitFile(layout.worktree, meta)
	layout.store = memoryStore(t, "")
	must(layout.store.CreateProject("Clients", "", []string{layout.enclosing}))(t)
	return layout
}

func (l *worktreeLayout) gitAnswers() { rememberRepository(l.worktree, l.main, true) }
func (l *worktreeLayout) gitFails()   { rememberRepository(l.worktree, "", false) }
func (l *worktreeLayout) harness() *harness {
	return newHarness(l.t, harnessOptions{store: l.store, workingDirectory: l.worktree})
}

func TestResolutionTheWorktreeBoundaryComesFromTheGitFileNotFromGit(t *testing.T) {
	layout := newWorktreeLayout(t)
	boundary := func(directory string) string {
		worktree, _ := linkedWorktree(directory)
		return worktree
	}
	equal(t, boundary(filepath.Join(layout.worktree, "src")), layout.worktree)
	equal(t, boundary(layout.main), "")
	// A target that is missing counts as a boundary too.
	lost := layout.dir.folder("clients/lost")
	layout.dir.gitFile(lost, fixedPath("no", "such", "git", "dir"))
	equal(t, boundary(lost), lost)
	// No commondir: a submodule or the main folder of a separate git dir. No boundary.
	module := layout.dir.folder("main/app/.git/modules/lib")
	sub := layout.dir.folder("clients/sub")
	layout.dir.gitFile(sub, module)
	equal(t, boundary(sub), "")
	// Git writes a submodule's target relative to its folder, and a `.git` file may come
	// with other line ends or an empty first line; none of that changes what it says.
	layout.dir.write(filepath.Join(sub, ".git"), "gitdir: ../../main/app/.git/modules/lib\n")
	equal(t, boundary(sub), "")
	layout.dir.write(filepath.Join(layout.worktree, ".git"), "\r\ngitdir:  ../../main/app/.git/worktrees/app-feature \r\n")
	equal(t, boundary(layout.worktree), layout.worktree)
	expect(t, gitFile(layout.worktree) == gitFileWorktree, "the target with a commondir is a worktree")
	// What is no pointer at all cannot be told.
	layout.dir.write(filepath.Join(sub, ".git"), "not a pointer\n")
	equal(t, boundary(sub), sub)
	layout.dir.write(filepath.Join(sub, ".git"), "gitdir:   \n")
	equal(t, boundary(sub), sub)
}

func TestResolutionAGitFailureNeverSendsTheWorktreeToTheEnclosingProject(t *testing.T) {
	layout := newWorktreeLayout(t)
	layout.gitAnswers()
	h := layout.harness()
	hasPrefix(t, h.ok("troy_save", args{"project": layout.worktree, "kind": "note", "title": "First"}), `Created project #2 "app"`)

	layout.gitFails()
	context := h.fails("troy_context", nil)
	lacks(t, context, "Project #1")
	contains(t, context, "could not determine")
	contains(t, h.fails("troy_save", args{"project": layout.worktree, "kind": "note", "title": "While git fails"}), "could not determine")
	contains(t, h.ok("troy_search", args{"query": "first"}), "in all projects")
	lacks(t, h.ok("troy_projects", nil), "← this folder")
	expect(t, len(must(layout.store.List(core.RecordQuery{ProjectID: core.Ptr(int64(1))}))(t)) == 0, "nothing went to the enclosing project")

	layout.gitAnswers()
	hasPrefix(t, h.ok("troy_context", nil), `Project #2 "app"`)
}

func TestResolutionAnArchivedRepositoryProjectIsNotReplacedByTheEnclosingOne(t *testing.T) {
	layout := newWorktreeLayout(t)
	layout.gitAnswers()
	archived := must(layout.store.CreateProject("app", "", []string{layout.main}))(t)
	archive(t, layout.store, archived.ID)
	for _, folder := range []string{layout.worktree, layout.main} {
		h := newHarness(t, harnessOptions{store: layout.store, workingDirectory: folder})
		context := h.fails("troy_context", nil)
		contains(t, context, fmt.Sprintf(`#%d "app"`, archived.ID))
		contains(t, context, "archived")
		expect(t, !strings.HasPrefix(context, "Project #1"), "the enclosing project does not take it: %s", context)
		contains(t, h.fails("troy_save", args{"project": folder, "kind": "note", "title": "x"}), "is archived")
		contains(t, h.ok("troy_search", args{"query": "x"}), "in all projects")
		lacks(t, h.ok("troy_projects", nil), "← this folder")
	}
	// The main folder sits under no link here, so put one above it as well.
	outer := layout.dir.folder("main")
	must(layout.store.CreateProject("Outer", "", []string{outer}))(t)
	fromMain := newHarness(t, harnessOptions{store: layout.store, workingDirectory: layout.main})
	fromMain.fails("troy_context", nil)
	expect(t, len(must(layout.store.List(core.RecordQuery{}))(t)) == 0, "nothing was saved")
}

func TestResolutionASaveWithStatusDoingReportsTheClaim(t *testing.T) {
	store := memoryStore(t, "me/1")
	project := must(store.CreateProject("Claims", "", nil))(t)
	_, note, err := runTool(t, store, nowhere(), "troy_save", args{
		"project": project.ID, "kind": "task", "title": "Started at once", "status": "doing",
	})
	check(t, err)
	noted(t, note, args{"claim": "claimed"})
	_, plain, err := runTool(t, store, nowhere(), "troy_save", args{"project": project.ID, "kind": "task", "title": "Later"})
	check(t, err)
	_, claimed := plain.Field("claim")
	expect(t, !claimed, "a save that claims nothing notes no claim: %s", plain.Detail())
}

func TestResolutionASeparateGitDirNamedDotGitIsAKnownLimitation(t *testing.T) {
	needsGit(t)
	// Pins the documented limitation: nothing records the real work folder, and the metadata
	// folder has a `.git` folder, so git's answer is taken.
	dir := newRepoDir(t)
	home := elsewhere(t)
	work := dir.folder("work/app")
	dir.folder("meta/app")
	dir.git("", "init", "-q", "--separate-git-dir", dir.at("meta/app/.git"), work)
	dir.git(work, "commit", "-q", "--allow-empty", "-m", "init")
	worktree := dir.at("trees/app-two")
	dir.git(work, "worktree", "add", "-q", "-b", "two", worktree)
	expect(t, isRoot(findRepository(work, true, home), work), "the work folder is its own root")
	expect(t, isRoot(findRepository(worktree, true, home), dir.at("meta/app")), "the worktree gets the metadata folder")
}

// The last review round: inherited git variables, worktree defaults, `..` after a link,
// empty `.git` folders, a replaced worktree and a git dir that cannot be looked into.

func TestResolutionEdgeInheritedGitVariablesDoNotRedirectGit(t *testing.T) {
	needsGit(t)
	dir := newRepoDir(t)
	asked := dir.repository("asked")
	other := dir.repository("other")
	git, _ := gitExecutable()
	inherited := processEnvironment()
	inherited["GIT_DIR"] = filepath.Join(other, ".git")
	inherited["GIT_WORK_TREE"] = other
	arguments := []string{"-C", asked, "rev-parse", "--show-toplevel"}
	answer := func(environment map[string]string) string {
		output, ok := runProgram(git, arguments, time.Minute, environmentList(environment))
		expect(t, ok && strings.HasSuffix(output, "\n"), "git answers with one line: %q", output)
		return strings.TrimSpace(output)
	}
	// Unfiltered, git answers for the other repository: the case being guarded against.
	expect(t, sameFolder(answer(inherited), other), "with the inherited variables git answers for the other repository")
	clean := gitEnvironment(inherited)
	_, hasDir := clean["GIT_DIR"]
	_, hasTree := clean["GIT_WORK_TREE"]
	expect(t, !hasDir && !hasTree && clean["GIT_OPTIONAL_LOCKS"] == "0", "the variables are gone")
	expect(t, sameFolder(answer(clean), asked), "without them git answers for the folder asked")
}

func TestResolutionEdgeNewProjectInAnUndeterminedWorktreeAsksForAPath(t *testing.T) {
	dir := newRepoDir(t)
	worktree := dir.folder("wt")
	dir.gitFile(worktree, dir.at("gone/.git/worktrees/wt"))
	rememberRepository(worktree, "", false)
	h := newHarness(t, harnessOptions{workingDirectory: worktree})
	equal(t, h.fails("troy_new_project", args{"name": "Split"}),
		worktree+" is a git worktree whose main repository Troy could not determine, so troy_new_project does not link it on its own. Pass \"path\": the main repository's folder, or this worktree's folder if it should have a project of its own.")
	expect(t, h.projectCount(false) == 0, "nothing was created")
	contains(t, h.ok("troy_new_project", args{"name": "Own", "path": worktree}), "linked to "+worktree+".")
}

func TestResolutionEdgeDotDotAfterASymlinkFollowsTheFileSystem(t *testing.T) {
	dir := newRepoDir(t)
	deep := dir.folder("arch/debug")
	dir.link(deep, dir.at("debug"))
	folder := func(reference string) string {
		found, _ := folderReference(reference)
		return found
	}
	// `debug/..` is the folder the link points into, not the folder the link sits in. Windows
	// reads `..` as text before it looks at the disk, for every program, so there it is the
	// folder the link sits in.
	behind := dir.at("arch")
	if runtime.GOOS == "windows" {
		behind = dir.path
	}
	equal(t, folder(dir.at("debug")+separator+".."), behind)
	equal(t, folder(dir.at("missing")+separator+".."+separator+"x"), dir.at("x"))
	store := memoryStore(t, "")
	arch := must(store.CreateProject("Arch", "", []string{behind}))(t)
	h := newHarness(t, harnessOptions{store: store, workingDirectory: nowhere()})
	hasPrefix(t, h.ok("troy_context", args{"project": dir.at("debug") + separator + ".."}), fmt.Sprintf(`Project #%d "Arch"`, arch.ID))
	relative := newHarness(t, harnessOptions{store: store, workingDirectory: dir.path})
	contains(t, relative.ok("troy_new_project", args{"name": "Deep", "path": "debug"}), "linked to "+deep+".")
}

func TestResolutionEdgeAnEmptyDotGitFolderIsNotARepository(t *testing.T) {
	dir := newRepoDir(t)
	home := elsewhere(t)
	root := dir.folder("app", true)
	leftover := dir.folder("app/vendor/old")
	dir.folder("app/vendor/old/.git")
	expect(t, findRepository(filepath.Join(leftover, "src"), true, home) == repository{repositoryRoot, root}, "git looks past an empty .git folder")
	expect(t, findRepository(dir.folder("plain/.git")+separator+"..", true, home).kind == repositoryNone, "an empty .git folder is no repository")
}

func TestResolutionEdgeAReplacedWorktreeIsAskedAboutAgain(t *testing.T) {
	dir := newRepoDir(t)
	home := elsewhere(t)
	first := dir.folder("first", true)
	worktree := dir.folder("wt")
	dir.gitFile(worktree, filepath.Join(first, ".git", "worktrees", "wt"))
	rememberRepository(worktree, first, true)
	expect(t, findRepository(worktree, true, home) == repository{repositoryRoot, first}, "the answer is remembered")
	// Same path, now a worktree of another (here: unreachable) repository.
	dir.gitFile(worktree, dir.at("second/.git/worktrees/wt"))
	expect(t, findRepository(worktree, true, home) == repository{repositoryUndetermined, worktree}, "another .git file is asked about again")
}

func TestResolutionEdgeAGitDirThatCannotBeLookedIntoIsABoundary(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a folder is closed to its owner with POSIX permissions, which Windows does not have")
	}
	dir := newRepoDir(t)
	locked := dir.folder("meta/locked")
	worktree := dir.folder("wt")
	dir.gitFile(worktree, locked)
	check(t, os.Chmod(locked, 0o000))
	defer os.Chmod(locked, 0o755)
	if _, err := os.ReadDir(locked); err == nil {
		t.Skip("this account can look into every folder (it is root)")
	}
	found, _ := linkedWorktree(worktree)
	equal(t, found, worktree)
	// A readable git dir without commondir is a submodule: no boundary.
	check(t, os.Chmod(locked, 0o755))
	_, linked := linkedWorktree(worktree)
	expect(t, !linked, "a git dir that can be listed and has no commondir is no worktree")
}
