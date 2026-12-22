package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/sjk0503/troy/internal/clients"
	"github.com/sjk0503/troy/internal/core"
	"github.com/sjk0503/troy/internal/mcp"
)

// The Swift package had no tests of its command line; these pin what `troy` prints, where it
// prints it and the status it exits with, for the texts Sources/TroyCLI holds.

// TestMain keeps the tests away from the person's own Troy: no TROY_ variable of the session
// that runs them counts, the home folder is an empty temporary one (so a default database
// path could only lead there), and no test asks the login shell or a real client anything.
func TestMain(m *testing.M) {
	for _, pair := range os.Environ() {
		if name, _, _ := strings.Cut(pair, "="); strings.HasPrefix(strings.ToUpper(name), "TROY_") {
			os.Unsetenv(name)
		}
	}
	home, err := os.MkdirTemp("", "troy-cli-home-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	for _, name := range []string{"HOME", "USERPROFILE", "XDG_DATA_HOME", "LOCALAPPDATA", "APPDATA"} {
		os.Setenv(name, home)
	}
	defaultBinary = func() string { return testBinary() }
	currentClients = func() *clients.System {
		return &clients.System{OS: runtime.GOOS, Home: home, Env: map[string]string{}}
	}
	status := m.Run()
	os.RemoveAll(home)
	os.Exit(status)
}

// testBinary is where the tests say troy is installed.
func testBinary() string {
	if runtime.GOOS == "windows" {
		return `C:\Tools\troy.exe`
	}
	return "/usr/local/bin/troy"
}

// ran is what one run of the command line did.
type ran struct {
	status int
	stdout string
	stderr string
}

// troy runs the command line with nothing on its standard input.
func troy(t *testing.T, arguments ...string) ran {
	t.Helper()
	return troyWith(t, "", arguments...)
}

func troyWith(t *testing.T, stdin string, arguments ...string) ran {
	t.Helper()
	var stdout, stderr strings.Builder
	status := Main(arguments, strings.NewReader(stdin), &stdout, &stderr)
	return ran{status: status, stdout: stdout.String(), stderr: stderr.String()}
}

func expect(t *testing.T, condition bool, format string, values ...any) {
	t.Helper()
	if !condition {
		t.Errorf(format, values...)
	}
}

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

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

// succeeded checks that a run exited with 0 and wrote nothing to the standard error, and
// returns what it printed.
func succeeded(t *testing.T, run ran) string {
	t.Helper()
	if run.status != 0 || run.stderr != "" {
		t.Errorf("exit status %d, standard error: %q", run.status, run.stderr)
	}
	return run.stdout
}

// failed checks the exit status of a run that printed nothing, and returns its standard error.
func failed(t *testing.T, run ran, status int) string {
	t.Helper()
	if run.status != status || run.stdout != "" {
		t.Errorf("exit status %d (want %d), standard output: %q", run.status, status, run.stdout)
	}
	return run.stderr
}

// workFolder is a temporary folder, as the file system spells it.
func workFolder(t *testing.T) string {
	t.Helper()
	return core.CanonicalFolder(t.TempDir())
}

// repository makes folder a git repository as far as Troy looks: a `.git` folder with a HEAD.
func repository(t *testing.T, folder string) string {
	t.Helper()
	check(t, os.MkdirAll(filepath.Join(folder, ".git"), 0o755))
	check(t, os.WriteFile(filepath.Join(folder, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0o644))
	return folder
}

// The line every help text ends with, for the system the tests run on.
func globalLine() string {
	place := map[string]string{
		"darwin":  "~/Library/Application Support/Troy/troy.db",
		"windows": `%LOCALAPPDATA%\Troy\troy.db`,
	}[runtime.GOOS]
	if place == "" {
		place = "$XDG_DATA_HOME/troy/troy.db, usually ~/.local/share/troy/troy.db"
	}
	return "Global: --db <path> selects the database (default: $TROY_DB or " + place + ")."
}

func TestVersionIsTheOneInTheVersionFile(t *testing.T) {
	// The repository's VERSION file is what releases are cut from; the binary must say the same.
	data, err := os.ReadFile(filepath.Join("..", "..", "VERSION"))
	if err != nil {
		t.Fatalf("the repository has no VERSION file: %v", err)
	}
	if file := strings.TrimSpace(string(data)); file != mcp.Version {
		t.Errorf("VERSION says %q and the binary says %q (mcp.Version in internal/mcp/mcp_server.go)", file, mcp.Version)
	}
	for _, word := range []string{"version", "--version", "-V"} {
		equal(t, succeeded(t, troy(t, word)), "troy "+mcp.Version+"\n")
	}
	equal(t, succeeded(t, troy(t, "version")), "troy 0.5.0\n")
}

func TestOverviewListsEveryCommand(t *testing.T) {
	computer := "computer"
	if runtime.GOOS == "darwin" {
		computer = "Mac"
	}
	want := "troy 0.5.0: coordination for parallel coding agent sessions\n" +
		"\n" +
		"usage: troy [--db <path>] <command> [options]\n" +
		"\n" +
		"commands:\n" +
		"  mcp          Run the MCP server on stdin and stdout (what AI clients start).\n" +
		"  ui           Open the Troy app in your browser: what is in progress, the graph, records and settings. It runs a small server on this computer only, until you stop it (Ctrl+C). --detach starts it in the background, where it stops by itself some minutes after its window is closed.\n" +
		"  app          Keep Troy running with its icon in the menu bar (macOS), the notification area (Windows) or the system tray (Linux). The icon's menu shows what is in progress and opens the app. --no-open starts it without opening the app, --detach starts it in the background, and --login on or off sets whether it starts when you log in.\n" +
		"  now          Show what is in progress and what can start, in every active project.\n" +
		"  context      Print the project's state: in progress, ready, blocked, decisions. In a folder without a project whose first save creates one (a git repository, or a work folder at least two levels below the home folder), print how. --quiet prints nothing when neither applies and never fails (for session-start hooks).\n" +
		"  trail        " + trailCommand.Summary + "\n" +
		"  search       Find records whose title, tags or body contain every word.\n" +
		"  read         Print records in full, with their links and warnings.\n" +
		"  projects     List projects with record counts and linked folders.\n" +
		"  new-project  Create a project linked to a folder (default: the git root above this folder).\n" +
		"  export       Write every record and link as Markdown (all projects unless --project is given).\n" +
		"  backup       Write a complete copy of the database to a new file, safe while agents are working.\n" +
		"  stats        Summarize how agents used Troy and what it cost, from the usage log on this " + computer + ".\n" +
		"  guide        Print the section to paste into AGENTS.md or CLAUDE.md. --hook prints the session-start hook for this binary (and for the database, when --db or $TROY_DB names one): it goes into ~/.claude/settings.json for Claude Code and into ~/.codex/hooks.json for Codex.\n" +
		"  connect      List the AI clients Troy can register with, or connect (or with --remove, disconnect) one by id. Connecting Claude Code or Codex also adds the session-start hook to its hooks file, and for Claude Code the session-trail hooks too; --remove takes them out again.\n" +
		"  demo         Add the example project to the database.\n" +
		"  doctor       Check the database and print where everything is.\n" +
		"  serve        Serve the database to AI clients over HTTP (remote mode), behind the owner key in $TROY_OWNER_KEY (at least 32 characters, never printed). --listen is the address, default :$PORT, else :8080. Stops on SIGTERM or Ctrl+C. See docs/REMOTE.md.\n" +
		"  version      Print the version.\n" +
		"  remote       " + remoteCommand.Summary + "\n" +
		"  help         show this list, or 'troy help <command>'\n" +
		"\n" +
		"Every command accepts --help.\n"
	for _, word := range []string{"help", "--help", "-h"} {
		equal(t, succeeded(t, troy(t, word)), want)
	}
	// A name that is no command gets the list too.
	equal(t, succeeded(t, troy(t, "help", "nothing")), want)
	// Without a command the list goes to the standard error, with status 2.
	equal(t, failed(t, troy(t), 2), want)
	equal(t, failed(t, troy(t, "--db", "x.db"), 2), want)
}

func TestHelpForOneCommand(t *testing.T) {
	search := "usage: troy [--db <path>] search <words…> [--project <id|name>] [--all] [--limit N]\n" +
		"\n" +
		"Find records whose title, tags or body contain every word.\n" +
		"\n" +
		"Options: --all, --project <value>, --limit <value>\n" +
		globalLine() + "\n"
	equal(t, succeeded(t, troy(t, "help", "search")), search)
	equal(t, succeeded(t, troy(t, "search", "--help")), search)
	equal(t, succeeded(t, troy(t, "search", "words", "-h")), search)
	// A command without options has no Options line.
	equal(t, succeeded(t, troy(t, "help", "mcp")),
		"usage: troy [--db <path>] mcp\n\nRun the MCP server on stdin and stdout (what AI clients start).\n"+globalLine()+"\n")
	equal(t, succeeded(t, troy(t, "backup", "--help")),
		"usage: troy [--db <path>] backup <file>\n\nWrite a complete copy of the database to a new file, safe while agents are working.\n"+globalLine()+"\n")
}

// Help that names a place names the one of the system it runs on.
func TestHelpNamesThePlacesOfEachSystem(t *testing.T) {
	equal(t, defaultDatabaseText("darwin"), "~/Library/Application Support/Troy/troy.db")
	equal(t, defaultDatabaseText("windows"), `%LOCALAPPDATA%\Troy\troy.db`)
	equal(t, defaultDatabaseText("linux"), "$XDG_DATA_HOME/troy/troy.db, usually ~/.local/share/troy/troy.db")
	equal(t, statsSummary("darwin"), "Summarize how agents used Troy and what it cost, from the usage log on this Mac.")
	equal(t, statsSummary("windows"), "Summarize how agents used Troy and what it cost, from the usage log on this computer.")
	equal(t, statsSummary("linux"), "Summarize how agents used Troy and what it cost, from the usage log on this computer.")
}

func TestWrongCommandLinesExitWithTwo(t *testing.T) {
	equal(t, failed(t, troy(t, "frobnicate"), 2), "troy: unknown command 'frobnicate'.\nRun 'troy help' for the list of commands.\n")
	equal(t, failed(t, troy(t, "projects", "--db"), 2), "troy: --db needs a file path.\n")
	// After `--` nothing is the database option any more, so the separator itself is the command.
	equal(t, failed(t, troy(t, "--", "projects"), 2), "troy: unknown command '--'.\nRun 'troy help' for the list of commands.\n")
	usage := "usage: troy [--db <path>] search <words…> [--project <id|name>] [--all] [--limit N]\n"
	equal(t, failed(t, troy(t, "search"), 2), "troy: search needs the words to look for.\n"+usage)
	equal(t, failed(t, troy(t, "search", "x", "--nope"), 2), "troy: unknown option --nope for 'search'.\n"+usage)
	equal(t, failed(t, troy(t, "search", "x", "-n"), 2), "troy: unknown option -n for 'search'.\n"+usage)
	equal(t, failed(t, troy(t, "search", "x", "--limit"), 2), "troy: --limit needs a value.\n"+usage)
	equal(t, failed(t, troy(t, "search", "x", "--all=yes"), 2), "troy: --all takes no value.\n"+usage)
	equal(t, failed(t, troy(t, "search", "x", "--limit", "many"), 2), "troy: --limit needs a whole number, got \"many\".\n"+usage)
	equal(t, failed(t, troy(t, "read"), 2), "troy: read needs at least one record number.\nusage: troy [--db <path>] read <id>… [--max-chars N]\n")
	equal(t, failed(t, troy(t, "new-project"), 2), "troy: new-project needs a name.\nusage: troy [--db <path>] new-project <name> [--summary <text>] [--path <folder>]\n")
	equal(t, failed(t, troy(t, "backup"), 2), "troy: backup needs the file to write.\nusage: troy [--db <path>] backup <file>\n")
	equal(t, failed(t, troy(t, "backup", "a", "b"), 2), "troy: backup needs the file to write.\nusage: troy [--db <path>] backup <file>\n")
	equal(t, failed(t, troy(t, "context", "--max-chars", "1e3"), 2),
		"troy: --max-chars needs a whole number, got \"1e3\".\nusage: troy [--db <path>] context [--project <id|name|folder>] [--max-chars N] [--quiet]\n")
	equal(t, failed(t, troy(t, "stats", "--days", "0"), 2),
		"troy: --days must be between 1 and 90 (the log keeps 90 days), got 0.\nusage: troy [--db <path>] stats [--days N] [--json]\n")
	equal(t, failed(t, troy(t, "stats", "--days", "91"), 2),
		"troy: --days must be between 1 and 90 (the log keeps 90 days), got 91.\nusage: troy [--db <path>] stats [--days N] [--json]\n")
}

func TestCommandLinesAreTakenApart(t *testing.T) {
	command := Command{Name: "demo", Flags: []string{"all", "quiet"}, Options: []string{"project", "limit"}}
	parsed, err := command.parse([]string{"one", "--all", "--project", "a b", "--limit=5", "-", "two", "--", "--quiet", "-x"})
	check(t, err)
	equal(t, strings.Join(parsed.Positionals, "|"), "one|-|two|--quiet|-x")
	expect(t, parsed.Flags["all"] && !parsed.Flags["quiet"], "flags: %v", parsed.Flags)
	equal(t, parsed.Options["project"], "a b")
	limit, err := parsed.Int("limit")
	check(t, err)
	expect(t, limit != nil && *limit == 5, "the limit is a number")
	missing, err := parsed.Int("days")
	expect(t, missing == nil && err == nil, "an option that was not given is nil")
	// An option given twice keeps the last value; a value may be empty or start with a dash.
	parsed, err = command.parse([]string{"--project=", "--project", "-1", "--limit", " 7 "})
	check(t, err)
	equal(t, parsed.Options["project"], "-1")
	limit, err = parsed.Int("limit")
	expect(t, err == nil && limit != nil && *limit == 7, "spaces around a number are fine")
	equal(t, command.Usage(), "usage: troy [--db <path>] demo")
}

// `--db` may stand anywhere before the command's own `--`, in either form.
func TestTheDatabaseOptionMayStandAnywhere(t *testing.T) {
	folder := workFolder(t)
	t.Chdir(folder)
	database := filepath.Join(folder, "troy.db")
	empty := "No projects yet. Create one with troy_new_project {\"name\":\"…\"}.\n"
	equal(t, succeeded(t, troy(t, "--db", database, "projects")), empty)
	equal(t, succeeded(t, troy(t, "projects", "--db", database)), empty)
	equal(t, succeeded(t, troy(t, "projects", "--db="+database, "--archived")), empty)
	expect(t, fileExists(database), "the database was made at the path given")
	// The last one counts.
	other := filepath.Join(folder, "other.db")
	succeeded(t, troy(t, "--db", other, "projects", "--db", database))
	expect(t, !fileExists(other), "an earlier --db is not used")
	// After the separator the words are the command's own.
	run := troy(t, "--db", database, "search", "--", "--db", "words")
	equal(t, succeeded(t, run), "No results for \"--db words\" in all projects. Try fewer or different words, or search every project with all_projects: true.\n")
}
