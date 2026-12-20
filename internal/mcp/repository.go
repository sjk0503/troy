package mcp

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/sjk0503/troy/internal/core"
)

// The git repository a folder belongs to, for the rule that a repository's first save creates
// its project (Swift: Repository).

type repositoryKind int

const (
	// The folder is in no repository.
	repositoryNone repositoryKind = iota
	// folder is the repository's main folder.
	repositoryRoot
	// The nearest `.git` above the folder is a file (a linked worktree, a submodule or a
	// separate git dir) and git could not name the main folder. folder holds that file.
	repositoryUndetermined
)

type repository struct {
	kind   repositoryKind
	folder string
}

// gitTimeLimit is how long git may take in all for one folder. Tests that run many git
// processes at once raise it.
var gitTimeLimit = 2 * time.Second

// findRepository returns the repository of directory. A `.git` folder needs no subprocess:
// that is the common case, and the session-start hook runs it before every session. Only a
// `.git` file asks git.
//
// With excludeHome the home folder and the top of a file system are never a root, as the
// first-save rule wants it.
func findRepository(directory string, excludeHome bool, home string) repository {
	top, isDirectory, ok := nearestGit(directory)
	if !ok {
		return repository{}
	}
	found := repository{kind: repositoryUndetermined, folder: top}
	if isDirectory {
		found = repository{kind: repositoryRoot, folder: top}
	} else if main, ok := rememberedMainWorktree(top); ok {
		found = repository{kind: repositoryRoot, folder: main}
	}
	if !excludeHome || found.kind != repositoryRoot {
		return found
	}
	if isHomeOrTop(found.folder, home) {
		return repository{}
	}
	return found
}

// isHomeOrTop reports whether folder is the home folder, under any spelling the file system
// has for it, or the top of a file system: `/`, and on Windows a drive root or a share root.
//
// On Windows the top of a file system is judged on the folder's final spelling as well, the
// one NewProject judges: a drive letter made with subst or a mapped drive that leads to a
// folder is not a drive root, and a junction that leads to a drive root is one. On Linux the
// Windows drives WSL mounts (`/mnt/c`) and the home folders on them (`/mnt/c/Users/me`) count
// as well.
func isHomeOrTop(folder, home string) bool {
	if runtime.GOOS == "windows" {
		spelled := core.CanonicalFolder(folder)
		if core.IsRootFolder(spelled) {
			return true
		}
		if core.SamePath(folder, home) {
			return true
		}
		return home != "" && core.SamePath(spelled, core.CanonicalFolder(home))
	}
	if core.IsRootFolder(folder) || core.SamePath(folder, home) {
		return true
	}
	if runtime.GOOS == "linux" && (isMountedWindowsHolder(folder) || isMountedWindowsHolder(core.CanonicalFolder(folder))) {
		return true
	}
	return home != "" && core.SamePath(core.CanonicalFolder(folder), core.CanonicalFolder(home))
}

// enclosingRepositories returns the roots of the repositories root is nested in, nearest
// first: a submodule's superproject, the repository a vendored clone or a scratch checkout
// sits in. A link on one of these still claims the nested repository; any other link above a
// repository does not. The home folder and the top of a file system never count, as for
// findRepository.
//
// A `.git` folder is taken as it is. A `.git` file is read first: one that leads nowhere
// readable ends the walk, because what its folder is cannot be told, and a plain folder with
// a stale `.git` file must not own the repositories below it. A linked worktree counts
// itself, and above it the walk goes on from its main repository (git is asked, as in
// findRepository), not from the folder the worktree happens to sit in.
func enclosingRepositories(root, home string) []string {
	found := []string{}
	seen := func(folder string) bool {
		for _, other := range found {
			if core.SamePath(other, folder) {
				return true
			}
		}
		return false
	}
	inner := root
	for {
		parent := parentFolder(inner)
		if parent == inner || parent == "" {
			return found
		}
		top, isDirectory, ok := nearestGit(parent)
		if !ok || isHomeOrTop(top, home) || core.SamePath(top, root) || seen(top) {
			return found
		}
		if isDirectory {
			found = append(found, top)
			inner = top
			continue
		}
		switch gitFile(top) {
		case gitFileUnknown:
			return found
		case gitFileStandalone:
			found = append(found, top)
			inner = top
		case gitFileWorktree:
			found = append(found, top)
			main, ok := rememberedMainWorktree(top)
			if !ok || isHomeOrTop(main, home) || core.SamePath(main, root) || seen(main) {
				return found
			}
			found = append(found, main)
			inner = main
		}
	}
}

// gitFileKind is what a `.git` file says its folder is, read from the file and its target alone.
type gitFileKind int

const (
	// The file or its target is missing, empty or cannot be looked into.
	gitFileUnknown gitFileKind = iota
	// A linked worktree: the `gitdir:` target has a `commondir` file.
	gitFileWorktree
	// A repository with its git dir elsewhere and no `commondir`: a submodule, or the main
	// folder of a separate git dir.
	gitFileStandalone
)

// readGitFile is the text of the `.git` file in folder; ok is false when there is none that
// can be read as text.
func readGitFile(folder string) (text string, ok bool) {
	data, err := os.ReadFile(joinFolder(folder, ".git"))
	if err != nil || !utf8.Valid(data) {
		return "", false
	}
	return string(data), true
}

func gitFile(folder string) gitFileKind {
	text, ok := readGitFile(folder)
	if !ok {
		return gitFileUnknown
	}
	line := ""
	for _, candidate := range splitLines(text) {
		if candidate != "" {
			line = candidate
			break
		}
	}
	rest, ok := strings.CutPrefix(line, "gitdir:")
	if !ok {
		return gitFileUnknown
	}
	target := trimmedBlanks(rest)
	if target == "" {
		return gitFileUnknown
	}
	// The target may be relative to the folder (a submodule), and on Windows git writes it
	// with a drive and forward slashes.
	gitDir := target
	if !isAbsolutePath(target) {
		gitDir = joinFolder(folder, target)
	}
	entries, err := os.ReadDir(gitDir)
	if err != nil {
		return gitFileUnknown
	}
	for _, entry := range entries {
		if entry.Name() == "commondir" {
			return gitFileWorktree
		}
	}
	return gitFileStandalone
}

// What git said about a folder with a `.git` file, kept for a short while. The session-start
// hook and a single tool call ask more than once, and a git that hangs must cost its time
// limit once, not on every call of a session.
const memoLifetime = 30 * time.Second

type gitAnswer struct {
	main  string
	known bool
	at    time.Time
}

var gitMemo = struct {
	sync.Mutex
	answers map[string]gitAnswer
	// now is the clock the answers are dated with. Tests replace it.
	now func() time.Time
}{answers: map[string]gitAnswer{}, now: time.Now}

// memoKey is the folder and what its `.git` file says, so a worktree replaced at the same
// path by one of another repository is asked about again.
func memoKey(folder string) string {
	pointer, _ := readGitFile(folder)
	return folder + "\x00" + pointer
}

func rememberedMainWorktree(folder string) (main string, known bool) {
	key := memoKey(folder)
	gitMemo.Lock()
	if hit, ok := gitMemo.answers[key]; ok && gitMemo.now().Sub(hit.at) < memoLifetime {
		gitMemo.Unlock()
		return hit.main, hit.known
	}
	gitMemo.Unlock()
	main, known = mainWorktree(folder, gitTimeLimit)
	gitMemo.Lock()
	gitMemo.answers[key] = gitAnswer{main: main, known: known, at: gitMemo.now()}
	gitMemo.Unlock()
	return main, known
}

// linkedWorktree returns the linked worktree directory is in, decided from its `.git` file
// alone, without git: the `gitdir:` target has a `commondir` file. A target that is missing or
// cannot be looked into counts as a worktree too, so a git that fails or is slow can never
// change which project a folder gets. ok is false for a `.git` folder, a submodule and the
// main folder of a separate git dir (no `commondir`).
func linkedWorktree(directory string) (worktree string, ok bool) {
	top, isDirectory, found := nearestGit(directory)
	if !found || isDirectory {
		return "", false
	}
	// Only a git dir that can be listed and has no `commondir` means no boundary; one that is
	// missing, not a folder or cannot be looked into is "cannot tell", and that is a boundary.
	if gitFile(top) == gitFileStandalone {
		return "", false
	}
	return top, true
}

// rememberRepository stores an answer as if git had given it. For tests: known false stands
// for a git that failed or timed out.
func rememberRepository(folder, main string, known bool) {
	key := memoKey(folder)
	gitMemo.Lock()
	gitMemo.answers[key] = gitAnswer{main: main, known: known, at: gitMemo.now()}
	gitMemo.Unlock()
}

// nearestGit returns the nearest folder at or above directory that holds `.git` (a file, or
// a folder with a `HEAD`), and whether that is a folder.
func nearestGit(directory string) (folder string, isDirectory bool, ok bool) {
	if directory == "" {
		return "", false, false
	}
	// Plain string work: cleaning the path through the file system would rewrite /private/var
	// to /var on macOS and the result would no longer match the folder the process runs in.
	current := directory
	for {
		pointer := joinFolder(current, ".git")
		if info, err := os.Stat(pointer); err == nil {
			// Every git dir has a HEAD. A leftover empty `.git` folder is not a repository,
			// and git itself looks past it to the enclosing one.
			if !info.IsDir() || pathExists(joinFolder(pointer, "HEAD")) {
				return current, info.IsDir(), true
			}
		}
		parent := parentFolder(current)
		if parent == current || parent == "" || core.IsRootFolder(current) {
			return "", false, false
		}
		current = parent
	}
}

// mainWorktree returns the main work folder of the repository whose `.git` file is in folder,
// as git reports it. known is false when git is missing, fails, takes longer than timeout in
// all, the repository is bare, or git itself does not know the main work folder.
//
// Git is asked instead of reading `gitdir` and `commondir` by hand: with `--separate-git-dir`
// the common dir's parent is the metadata folder, not the work tree.
//   - A folder that is not a linked worktree (a submodule, the main folder of a separate git
//     dir) has the same git dir and common dir; its root is the top level git reports.
//   - A linked worktree's main folder is the first entry of `git worktree list`, accepted
//     only when it is a work tree itself. For a separate git dir, git lists the metadata
//     folder there, because nothing records where the main work tree is.
func mainWorktree(folder string, timeout time.Duration) (main string, known bool) {
	git, ok := gitExecutable()
	if !ok {
		return "", false
	}
	deadline := time.Now().Add(timeout)
	environment := environmentList(gitEnvironment(processEnvironment()))
	paths, ok := runProgram(
		git, []string{"-C", folder, "rev-parse", "--path-format=absolute", "--git-dir", "--git-common-dir", "--show-toplevel"},
		time.Until(deadline), environment)
	if !ok {
		return "", false
	}
	lines := outputLines(paths)
	if len(lines) != 3 {
		return "", false
	}
	gitDir, commonDir, topLevel := normalized(lines[0]), normalized(lines[1]), lines[2]
	if core.SamePath(gitDir, commonDir) {
		if !isFolder(topLevel) {
			return "", false
		}
		return normalized(topLevel), true
	}
	listing, ok := runProgram(git, []string{"-C", folder, "worktree", "list", "--porcelain"}, time.Until(deadline), environment)
	if !ok {
		return "", false
	}
	first, _, _ := strings.Cut(unixLineEnds(listing), "\n\n")
	main = ""
	for _, line := range outputLines(first) {
		if line == "bare" {
			return "", false
		}
		if rest, ok := strings.CutPrefix(line, "worktree "); ok && main == "" {
			main = rest
		}
	}
	if !isAbsolutePath(main) || !isFolder(main) || !pathExists(joinFolder(main, ".git")) {
		return "", false
	}
	return normalized(main), true
}

// unixLineEnds is what a program printed with every line ending in a line feed alone. Only
// a git built for Windows may print anything else.
func unixLineEnds(output string) string {
	if runtime.GOOS != "windows" {
		return output
	}
	return strings.ReplaceAll(output, "\r\n", "\n")
}

// outputLines is the lines a program printed, without the empty ones.
func outputLines(output string) []string {
	lines := []string{}
	for _, line := range strings.Split(unixLineEnds(output), "\n") {
		if line != "" {
			lines = append(lines, line)
		}
	}
	return lines
}

// gitExecutable is the git to run. On macOS `/usr/bin/git` comes first: MCP servers started
// by apps get a short `PATH`, so the system location is tried before it. Elsewhere, and when
// that one is missing, it is the first `git` on `PATH` (`git.exe` on Windows).
func gitExecutable() (path string, ok bool) {
	if runtime.GOOS == "darwin" && isExecutableFile("/usr/bin/git") {
		return "/usr/bin/git", true
	}
	path, err := exec.LookPath("git")
	if err != nil {
		return "", false
	}
	return path, true
}

func isExecutableFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir() && info.Mode().Perm()&0o111 != 0
}

// processEnvironment is the environment of this process, by name, with every name as it is
// spelled there.
func processEnvironment() map[string]string {
	environment := map[string]string{}
	for _, pair := range os.Environ() {
		// A name may start with `=` on Windows (the current folder of each drive).
		equals := strings.IndexByte(pair[min(1, len(pair)):], '=')
		if equals < 0 {
			continue
		}
		environment[pair[:equals+1]] = pair[equals+2:]
	}
	return environment
}

// environmentValue is the value of a variable in an environment, or empty when it is not
// set. On Windows names are matched without regard to case, as Windows matches them.
func environmentValue(environment map[string]string, name string) string {
	if value, ok := environment[name]; ok {
		return value
	}
	if runtime.GOOS == "windows" {
		for key, value := range environment {
			if strings.EqualFold(key, name) {
				return value
			}
		}
	}
	return ""
}

func environmentList(environment map[string]string) []string {
	list := make([]string, 0, len(environment))
	for name, value := range environment {
		list = append(list, name+"="+value)
	}
	return list
}

// gitEnvironment is the environment git runs with: none of the caller's `GIT_*` variables.
// A server or hook started from a git hook, a rebase `exec` or a wrapper inherits `GIT_DIR`
// and `GIT_WORK_TREE` of another repository, and git would then answer for that one instead
// of the folder asked. The owner keys of remote mode are left out too.
func gitEnvironment(inherited map[string]string) map[string]string {
	environment := make(map[string]string, len(inherited)+2)
	for name, value := range inherited {
		prefix := name
		if runtime.GOOS == "windows" {
			prefix = strings.ToUpper(name)
		}
		if !strings.HasPrefix(prefix, "GIT_") && !core.IsSecretVariable(name) {
			environment[name] = value
		}
	}
	// Reading must not take locks or rewrite the index under another git process.
	environment["GIT_OPTIONAL_LOCKS"] = "0"
	environment["GIT_TERMINAL_PROMPT"] = "0"
	return environment
}

// pauseBeforeWaiting is nil outside tests. A test sets it to stand for a caller the system
// does not run for a moment right before it waits for the program.
var pauseBeforeWaiting func()

// runProgram runs a program with no stdin and returns its stdout when it exits 0 within
// timeout. A program that overruns is stopped, and the caller does not wait for it to go: the
// hook must never hold a session up. A nil environment is the one git runs with.
func runProgram(executable string, arguments []string, timeout time.Duration, environment []string) (output string, ok bool) {
	// Only this function cancels the limit, so limit.Done() below always means the time ran
	// out: a program that finished in time is never taken for one that overran.
	limit, cancel := context.WithTimeout(context.Background(), max(timeout, 0))
	defer cancel()
	command := exec.CommandContext(limit, executable, arguments...)
	if environment == nil {
		environment = environmentList(gitEnvironment(processEnvironment()))
	}
	command.Env = environment
	// Stdin and Stderr stay unset, which is the null device. Stdout is read while the program
	// runs, so a long listing cannot fill the pipe and stall it.
	var printed bytes.Buffer
	command.Stdout = &printed
	// At the time limit the program is asked to stop, and killed half a second later if it
	// is still there. On Windows it is ended with everything it started: git there is a
	// launcher that runs the real git as a child of its own (see contain).
	var group *processGroup
	stop := func() error {
		if runtime.GOOS == "windows" {
			if group != nil {
				return group.kill()
			}
			return command.Process.Kill()
		}
		return command.Process.Signal(syscall.SIGTERM)
	}
	command.Cancel = stop
	command.WaitDelay = 500 * time.Millisecond
	withoutWindow(command)
	if err := command.Start(); err != nil {
		return "", false
	}
	group = contain(command)
	defer group.close()
	finished := make(chan error, 1)
	go func() { finished <- command.Wait() }()
	if pauseBeforeWaiting != nil {
		pauseBeforeWaiting()
	}
	select {
	case err := <-finished:
		if err != nil || !utf8.Valid(printed.Bytes()) {
			return "", false
		}
		return printed.String(), true
	case <-limit.Done():
		// Asked to stop before this returns, not whenever the watcher of the time limit gets
		// to it: a hook that prints nothing and exits must not leave the program behind.
		_ = stop()
		return "", false
	}
}

// FirstSaveRoot returns the folder a first save in directory would link its project to, when
// nothing is linked yet: the repository root (never the home folder or the top of a file
// system), or the folder itself when it is in no repository and Troy takes it for a project
// (see plain_folder.go). ok is false when git could not name a linked worktree's main folder,
// and for a folder Troy makes no project for.
//
// For the session-start hook before the database exists; with a database, the runtime's
// folder state answers the same question and also knows the links. An empty home is the
// person's own home folder.
func FirstSaveRoot(directory, home string) (root string, isRepository bool, ok bool) {
	if home == "" {
		home = core.HomeDir()
	}
	switch found := findRepository(directory, true, home); found.kind {
	case repositoryRoot:
		return core.CanonicalFolder(found.folder), true, true
	case repositoryUndetermined:
		return "", false, false
	}
	if _, linked := linkedWorktree(directory); linked {
		return "", false, false
	}
	if plainFolderRefusal(directory, home) != NoRefusal {
		return "", false, false
	}
	return core.CanonicalFolder(directory), false, true
}
