package mcp

import (
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/sjk0503/troy/internal/core"
)

// Helpers shared by the tests (Tests/TroyMCPTests/Harness.swift, and RepoDir from
// RepositoryTests.swift).

// TestMain lets the test binary stand in for other programs, so the tests that start a
// process need nothing but themselves on any system: a program that runs too long, one that
// prints a line, one that fails, and a Troy MCP server on stdin and stdout.
func TestMain(m *testing.M) {
	switch os.Getenv("TROY_TEST_PROGRAM") {
	case "sleep":
		time.Sleep(5 * time.Second)
		os.Exit(0)
	case "echo":
		fmt.Print("hello\n")
		os.Exit(0)
	case "false":
		os.Exit(1)
	case "launcher":
		// Like Git for Windows' launcher: starts the program that does the work, says which
		// process that is, and waits for it.
		child := exec.Command(os.Args[0])
		child.Env = append(os.Environ(), "TROY_TEST_PROGRAM=sleep")
		if child.Start() != nil {
			os.Exit(1)
		}
		_ = os.WriteFile(os.Getenv("TROY_TEST_PID_FILE"), []byte(strconv.Itoa(child.Process.Pid)), 0o600)
		_ = child.Wait()
		os.Exit(0)
	case "server":
		NewServer(ServerOptions{DBPath: os.Getenv("TROY_TEST_DB")}).Serve(os.Stdin, os.Stdout)
		os.Exit(0)
	}
	// The whole test run starts many processes at once; the hook's two seconds are for one session.
	gitTimeLimit = 30 * time.Second
	os.Exit(m.Run())
}

// object and list write JSON values down plainly (see JSONFrom).
type list = []any

// get follows names and positions into a JSON value. ok is false when something on the way
// is not there.
func get(value JSON, path ...any) (JSON, bool) {
	for _, step := range path {
		switch step := step.(type) {
		case string:
			member, ok := value.Member(step)
			if !ok {
				return JSON{}, false
			}
			value = member
		case int:
			items, ok := value.ArrayValue()
			if !ok || step < 0 || step >= len(items) {
				return JSON{}, false
			}
			value = items[step]
		default:
			panic(fmt.Sprintf("get: a path holds names and positions, not a %T", step))
		}
	}
	return value, true
}

// has reports whether something is at the path, null included.
func has(value JSON, path ...any) bool {
	_, ok := get(value, path...)
	return ok
}

// str is the string at the path; "<missing>" when nothing is there or it is no string.
func str(value JSON, path ...any) string {
	found, ok := get(value, path...)
	if !ok {
		return "<missing>"
	}
	text, ok := found.StringValue()
	if !ok {
		return "<missing>"
	}
	return text
}

// num is the whole number at the path; math.MinInt64 when nothing is there or it is none.
func num(value JSON, path ...any) int64 {
	found, ok := get(value, path...)
	if !ok {
		return math.MinInt64
	}
	number, ok := found.IntValue()
	if !ok {
		return math.MinInt64
	}
	return number
}

// is reports whether the value at the path equals want (written as for JSONFrom).
func is(value JSON, want any, path ...any) bool {
	found, ok := get(value, path...)
	return ok && found.Equal(JSONFrom(want))
}

// expect reports a failed expectation with what was being checked.
func expect(t *testing.T, condition bool, format string, values ...any) {
	t.Helper()
	if !condition {
		t.Errorf(format, values...)
	}
}

// equal reports two texts that should be the same and are not.
func equal(t *testing.T, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func contains(t *testing.T, text, part string) {
	t.Helper()
	if !strings.Contains(text, part) {
		t.Errorf("%q is not in:\n%s", part, text)
	}
}

func lacks(t *testing.T, text, part string) {
	t.Helper()
	if strings.Contains(text, part) {
		t.Errorf("%q is in:\n%s", part, text)
	}
}

func hasPrefix(t *testing.T, text, prefix string) {
	t.Helper()
	if !strings.HasPrefix(text, prefix) {
		t.Errorf("want it to start with:\n%s\ngot:\n%s", prefix, text)
	}
}

func hasSuffix(t *testing.T, text, suffix string) {
	t.Helper()
	if !strings.HasSuffix(text, suffix) {
		t.Errorf("want it to end with:\n%s\ngot:\n%s", suffix, text)
	}
}

func must[T any](value T, err error) func(t *testing.T) T {
	return func(t *testing.T) T {
		t.Helper()
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		return value
	}
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

// memoryStore opens a private in-memory store that is closed when the test ends.
func memoryStore(t *testing.T, agent string) *core.Store {
	t.Helper()
	return openStore(t, ":memory:", agent)
}

func openStore(t *testing.T, path, agent string) *core.Store {
	t.Helper()
	store, err := core.Open(path, core.Options{Agent: agent})
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	t.Cleanup(func() { store.Close() })
	return store
}

// fixedPath is an absolute path that is the same in every run and that nothing is at:
// `/tmp/a` from ("tmp", "a"), and the same below the drive of the temporary folder on Windows.
func fixedPath(names ...string) string {
	if runtime.GOOS == "windows" {
		return filepath.VolumeName(os.TempDir()) + `\` + strings.Join(names, `\`)
	}
	return "/" + strings.Join(names, "/")
}

// nowhere is the folder a server runs in when the test does not care: it does not exist.
func nowhere() string { return fixedPath("nonexistent", "folder") }

// elsewhere is a home folder for tests whose folders are not in anybody's home. The real
// home folder is never used: what a test sees must not depend on where it runs.
func elsewhere(t *testing.T) string {
	t.Helper()
	return realPath(t.TempDir())
}

// harness is one server over a store, driven line by line.
type harness struct {
	t      *testing.T
	server *Server
	store  *core.Store
	nextID int64
}

// harnessOptions: the zero value is a private store, an empty environment, a working folder
// that does not exist, a home folder that holds none of the test's folders, and the tag "abc".
type harnessOptions struct {
	store       *core.Store
	environment map[string]string
	// workingDirectory is the folder the server runs in.
	workingDirectory string
	// home is the home folder the server measures from. Test folders live in the temporary
	// folder, which is outside it, so a test of plain work folders names the folder its tree
	// hangs in.
	home string
	tag  string
}

func newHarness(t *testing.T, options harnessOptions) *harness {
	t.Helper()
	if options.store == nil {
		options.store = memoryStore(t, "")
	}
	if options.environment == nil {
		options.environment = map[string]string{}
	}
	if options.workingDirectory == "" {
		options.workingDirectory = nowhere()
	}
	if options.home == "" {
		options.home = elsewhere(t)
	}
	if options.tag == "" {
		options.tag = "abc"
	}
	server := NewServer(ServerOptions{
		Store: options.store, Environment: options.environment, WorkingDirectory: options.workingDirectory,
		Home: options.home, Tag: options.tag,
	})
	// Before the temporary folders go: on Windows an open file cannot be removed.
	t.Cleanup(server.Close)
	return &harness{t: t, server: server, store: options.store, nextID: 1}
}

// rpc sends one request and returns the parsed reply. params is nil or written as for JSONFrom.
func (h *harness) rpc(method string, params any) JSON {
	h.t.Helper()
	message := map[string]any{"jsonrpc": "2.0", "id": h.nextID, "method": method}
	if params != nil {
		message["params"] = params
	}
	h.nextID++
	line, ok := h.server.Handle(JSONFrom(message).Text())
	if !ok {
		return JSON{}
	}
	reply, _ := ParseJSON(line)
	return reply
}

// raw sends one line as it is. ok is false when the server writes nothing back.
func (h *harness) raw(line string) (reply JSON, ok bool) {
	h.t.Helper()
	answer, ok := h.server.Handle(line)
	if !ok {
		return JSON{}, false
	}
	return ParseJSON(answer)
}

// call calls a tool and returns its text and whether it was an error.
func (h *harness) call(tool string, arguments map[string]any) (text string, isError bool) {
	h.t.Helper()
	if arguments == nil {
		arguments = map[string]any{}
	}
	reply := h.rpc("tools/call", map[string]any{"name": tool, "arguments": arguments})
	content, ok := get(reply, "result", "content", 0, "text")
	if !ok {
		return "<no text: " + reply.Text() + ">", true
	}
	text, _ = content.StringValue()
	failed, ok := get(reply, "result", "isError")
	if !ok {
		return text, true
	}
	isError, _ = failed.BoolValue()
	return text, isError
}

// ok calls a tool that must succeed.
func (h *harness) ok(tool string, arguments map[string]any) string {
	h.t.Helper()
	text, isError := h.call(tool, arguments)
	if isError {
		h.t.Errorf("%s failed: %s", tool, text)
		return "UNEXPECTED ERROR: " + text
	}
	return text
}

// fails calls a tool that must be refused and returns what it said.
func (h *harness) fails(tool string, arguments map[string]any) string {
	h.t.Helper()
	text, isError := h.call(tool, arguments)
	if !isError {
		h.t.Errorf("%s should have been refused; it said: %s", tool, text)
	}
	return text
}

// newProject creates a project directly in the store, linked to path when given.
func (h *harness) newProject(name string, path ...string) int64 {
	h.t.Helper()
	project, err := h.store.CreateProject(name, "", path)
	if err != nil {
		h.t.Errorf("create project %q: %v", name, err)
		return -1
	}
	return project.ID
}

var recordNumberPattern = regexp.MustCompile(`#\d+`)

// save saves a record and returns its id.
func (h *harness) save(project int64, kind, title string, extra map[string]any) int64 {
	h.t.Helper()
	arguments := map[string]any{"project": project, "kind": kind, "title": title}
	for key, value := range extra {
		arguments[key] = value
	}
	text := h.ok("troy_save", arguments)
	found := recordNumberPattern.FindString(text)
	if found == "" {
		return -1
	}
	id, err := strconv.ParseInt(found[1:], 10, 64)
	if err != nil {
		return -1
	}
	return id
}

// projectCount is the number of projects in the store.
func (h *harness) projectCount(includeArchived bool) int {
	h.t.Helper()
	return len(must(h.store.Projects(includeArchived))(h.t))
}

// MARK: Folder trees

// repoDir is a folder tree for repository tests, with links resolved up front so the paths
// git reports (/private/var/… on macOS) match the ones the test uses.
type repoDir struct {
	t    *testing.T
	path string
}

func newRepoDir(t *testing.T) *repoDir {
	t.Helper()
	return &repoDir{t: t, path: realPath(t.TempDir())}
}

// at is the path of a folder in the tree, named with `/` between its parts.
func (d *repoDir) at(relative string) string {
	return filepath.Join(d.path, filepath.FromSlash(relative))
}

// folder creates a folder in the tree and returns its path. With git it gets a `.git`
// folder with a HEAD: an empty `.git` folder does not count as a repository.
func (d *repoDir) folder(relative string, git ...bool) string {
	d.t.Helper()
	full := d.at(relative)
	check(d.t, os.MkdirAll(full, 0o755))
	if len(git) > 0 && git[0] {
		check(d.t, os.MkdirAll(filepath.Join(full, ".git"), 0o755))
		check(d.t, os.WriteFile(filepath.Join(full, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0o644))
	}
	return full
}

// write puts text into a file of the tree.
func (d *repoDir) write(path, text string) {
	d.t.Helper()
	check(d.t, os.WriteFile(path, []byte(text), 0o644))
}

// gitFile makes folder a place whose `.git` is a file that points at target.
func (d *repoDir) gitFile(folder, target string) {
	d.t.Helper()
	d.write(filepath.Join(folder, ".git"), "gitdir: "+target+"\n")
}

// link makes a link at path that leads to target, or skips the test where the system does
// not let this account make one.
func (d *repoDir) link(target, path string) {
	d.t.Helper()
	if err := os.Symlink(target, path); err != nil {
		d.t.Skipf("this account cannot make links here: %v", err)
	}
}

// needsGit skips the test when there is no git to run.
func needsGit(t *testing.T) {
	t.Helper()
	if _, ok := gitExecutable(); !ok {
		t.Skip("git is not installed")
	}
}

// git runs git in a folder of the tree with no user or system configuration, so hooks and
// signing settings stay out.
func (d *repoDir) git(folder string, arguments ...string) {
	d.t.Helper()
	executable, ok := gitExecutable()
	if !ok {
		d.t.Fatal("git is not installed")
	}
	if folder == "" {
		folder = d.path
	}
	command := exec.Command(executable, append([]string{
		"-c", "user.name=Troy Test", "-c", "user.email=test@example.invalid", "-c", "commit.gpgsign=false",
		"-c", "init.defaultBranch=main",
	}, arguments...)...)
	command.Dir = folder
	command.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
	if output, err := command.CombinedOutput(); err != nil {
		d.t.Fatalf("git %s failed: %v\n%s", strings.Join(arguments, " "), err, output)
	}
}

// repository makes a repository with one commit at relative.
func (d *repoDir) repository(relative string) string {
	d.t.Helper()
	folder := d.folder(relative)
	d.git(folder, "init", "-q")
	d.git(folder, "commit", "-q", "--allow-empty", "-m", "init")
	return folder
}

// sameFolder reports whether two paths are one folder, however each is spelled.
func sameFolder(a, b string) bool {
	return core.SamePath(core.CanonicalFolder(a), core.CanonicalFolder(b))
}

// isRoot reports whether found is a repository with its root at folder.
func isRoot(found repository, folder string) bool {
	return found.kind == repositoryRoot && sameFolder(found.folder, folder)
}

// isUndetermined reports whether found is a `.git` file at folder that git could not answer for.
func isUndetermined(found repository, folder string) bool {
	return found.kind == repositoryUndetermined && sameFolder(found.folder, folder)
}

// tempOutsideWorkPlaces skips a test that needs the temporary folder to be a place Troy
// takes no work folder from, on a machine where it is one (a temporary folder kept on
// another volume, for example).
func tempOutsideWorkPlaces(t *testing.T, folder, home string) {
	t.Helper()
	if plainFolderRefusal(folder, home) == NoRefusal {
		t.Skipf("the temporary folder %s is where Troy takes work folders from on this machine", folder)
	}
}
