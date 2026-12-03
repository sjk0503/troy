package cli

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/sjk0503/troy/internal/clients"
	"github.com/sjk0503/troy/internal/core"
	"github.com/sjk0503/troy/internal/mcp"
	"github.com/sjk0503/troy/internal/usage"
)

// hookRows is the rows the session-start hook logged next to database.
func hookRows(t *testing.T, database string) []usage.Logged {
	t.Helper()
	rows, err := usage.Read(usage.PathForDatabase(database), time.Unix(0, 0))
	check(t, err)
	return rows
}

func TestCommandsFromAnEmptyDatabaseToAnExport(t *testing.T) {
	folder := workFolder(t)
	t.Chdir(folder)
	database := filepath.Join(folder, "data", "troy.db")
	db := func(arguments ...string) ran { return troy(t, append([]string{"--db", database}, arguments...)...) }

	equal(t, succeeded(t, db("projects")), "No projects yet. Create one with troy_new_project {\"name\":\"…\"}.\n")
	linked := filepath.Join(folder, "shop docs")
	check(t, os.MkdirAll(linked, 0o755))
	equal(t, succeeded(t, db("new-project", "Shop", "Docs", "--summary", "The guide", "--path", linked)),
		"Created project #1 \"Shop Docs\", linked to "+linked+". Use \"project\": 1 in troy_save.\n")
	equal(t, succeeded(t, db("demo")), "Demo project #2 \"Mango Notes (demo)\" is in the database. Try: troy context --project 2\n")
	// Adding it again finds it.
	equal(t, succeeded(t, db("demo")), "Demo project #2 \"Mango Notes (demo)\" is in the database. Try: troy context --project 2\n")
	equal(t, succeeded(t, db("demo", "--korean")), "Demo project #3 \"망고 노트 (예시)\" is in the database. Try: troy context --project 3\n")

	listing := succeeded(t, db("projects"))
	contains(t, listing, "3 projects:\n")
	contains(t, listing, "#1 Shop Docs: 0 records, 0 open, 0 in progress\n   folders: "+linked+"\n")
	contains(t, listing, "#2 Mango Notes (demo): ")

	state := succeeded(t, db("context", "--project", "2"))
	expect(t, strings.HasPrefix(state, "Project #2 \"Mango Notes (demo)\": 19 records, "), "the state of the demo project: %s", state)
	contains(t, state, "\nIN PROGRESS\n")
	contains(t, state, "\nDECISIONS IN EFFECT\n")
	expect(t, strings.HasSuffix(state, "Read bodies with troy_read {\"ids\":[…]}.\n"), "the last line: %s", state)
	// By name, by folder, and cut to a budget.
	expect(t, strings.HasPrefix(succeeded(t, db("context", "--project", "mango")), "Project #2 "), "a part of the name is enough for reading")
	expect(t, strings.HasPrefix(succeeded(t, db("context", "--project", linked)), "Project #1 \"Shop Docs\": 0 records, 0 open tasks, 0 in progress, no activity yet\nFolders: "+linked+"\n"), "a folder names its project")
	small := succeeded(t, db("context", "--project=2", "--max-chars=1000"))
	expect(t, len([]rune(small)) <= 1001 && strings.Contains(small, "Left out to stay within max_chars"), "the budget is kept: %d characters", len([]rune(small)))

	found := succeeded(t, db("search", "offline", "mode", "--project", "2"))
	expect(t, strings.HasPrefix(found, "1 result for \"offline mode\" in project #2 Mango Notes (demo):\n1. #1 [task/open] Ship offline mode, 10d\n   Notes must stay editable"), "search: %s", found)
	limited := succeeded(t, db("search", "sync", "--project", "2", "--limit", "1"))
	expect(t, strings.HasPrefix(limited, "1 result for \"sync\" in project #2 Mango Notes (demo):\n"), "search with a limit: %s", limited)
	contains(t, limited, "\nThere may be more results. Narrow the query, or raise limit (now 1, at most 50).\n")
	everywhere := succeeded(t, db("search", "SQLite", "--all"))
	contains(t, everywhere, " in all projects:\n")

	both := succeeded(t, db("read", "1,", "#2", "--max-chars", "200"))
	expect(t, strings.HasPrefix(both, "#1 [task/open] Ship offline mode\nproject #2 Mango Notes (demo); tags: offline, v2; created "), "read: %s", both)
	contains(t, both, "\n\n---\n\n#2 [note/open] Benchmark: SQLite against one file per note\n")
	equal(t, failed(t, db("read", "999"), 1), "troy: #999 does not exist.\n")
	equal(t, failed(t, db("read", "abc"), 1), "troy: \"id\" must be a record number such as 42 or \"#42\"; got \"abc\".\n")
	contains(t, failed(t, db("context", "--project", "nothing-like-it"), 1), "troy: No project matches \"nothing-like-it\".")

	// Export: to the standard output, or whole into a file.
	markdown := succeeded(t, db("export", "--project", "2"))
	contains(t, markdown, "## Project #2 Mango Notes (demo)\n")
	out := filepath.Join(folder, "export.md")
	printed := succeeded(t, db("export", "--project", "2", "--out", out))
	written, err := os.ReadFile(out)
	check(t, err)
	equal(t, printed, "Wrote "+strconv.Itoa(len(written))+" bytes to "+out+".\n")
	// The same text both ways, apart from the moment it says it was made.
	moment := regexp.MustCompile(`(?m)^Exported [^.]*\.`)
	equal(t, moment.ReplaceAllString(string(written), "Exported."), moment.ReplaceAllString(markdown, "Exported."))
	all := succeeded(t, db("export"))
	expect(t, len(all) > len(markdown) && strings.Contains(all, "망고 노트 (예시)"), "without --project every project is exported")
	gone := filepath.Join(folder, "no", "such", "folder", "export.md")
	refused := failed(t, db("export", "--out", gone), 1)
	expect(t, strings.HasPrefix(refused, "troy: cannot write "+gone+": "), "a file that cannot be written: %s", refused)
	names, err := os.ReadDir(folder)
	check(t, err)
	for _, entry := range names {
		expect(t, !strings.HasPrefix(entry.Name(), ".export"), "a partial file was left behind: %s", entry.Name())
	}
}

func TestBackupWritesACompleteCopyOnce(t *testing.T) {
	folder := workFolder(t)
	t.Chdir(folder)
	database := filepath.Join(folder, "troy.db")
	target := filepath.Join(folder, "copy.db")
	// Opening a store creates the file, and an empty database is nothing to back up.
	equal(t, failed(t, troy(t, "--db", database, "backup", target), 1), "troy: there is no database at "+database+" yet.\n")
	expect(t, !fileExists(database) && !fileExists(target), "nothing was created")
	succeeded(t, troy(t, "--db", database, "demo"))
	info := func(path string) int64 {
		stat, err := os.Stat(path)
		check(t, err)
		return stat.Size()
	}
	printed := succeeded(t, troy(t, "--db", database, "backup", target))
	equal(t, printed, "Wrote "+strconv.FormatInt(info(target), 10)+" bytes to "+target+".\n")
	// The copy is a database of its own, with the same content.
	contains(t, succeeded(t, troy(t, "--db", target, "projects")), "#1 Mango Notes (demo): ")
	// A name that is taken is not replaced.
	again := failed(t, troy(t, "--db", database, "backup", target), 1)
	equal(t, again, "troy: "+target+" already exists. Choose another name, or remove it first.\n")
}

func TestDoctorSaysWhereEverythingIs(t *testing.T) {
	folder := workFolder(t)
	t.Chdir(folder)
	database := filepath.Join(folder, "troy.db")
	equal(t, succeeded(t, troy(t, "--db", database, "doctor")),
		"troy 0.3.0\n"+
			"binary:   "+testBinary()+"\n"+
			"database: "+database+"\n"+
			"          not created yet; Troy creates it the first time it is opened.\n")
	expect(t, !fileExists(database), "looking creates nothing")
	// One project with one record, then more of both.
	store, err := core.Open(database, core.Options{Agent: "tester/1"})
	check(t, err)
	project, err := store.CreateProject("Shop", "", nil)
	check(t, err)
	_, err = store.Create(core.RecordDraft{ProjectID: project.ID, Kind: core.KindNote, Title: "One"})
	check(t, err)
	check(t, store.Close())
	report := func(content string) string {
		stat, err := os.Stat(database)
		check(t, err)
		return "troy 0.3.0\n" +
			"binary:   " + testBinary() + "\n" +
			"database: " + database + "\n" +
			"          " + strconv.FormatInt(stat.Size(), 10) + " bytes\n" +
			"schema:   version 1\n" +
			"search:   full-text index (trigram)\n" +
			"content:  " + content + "\n"
	}
	equal(t, succeeded(t, troy(t, "--db", database, "doctor")), report("1 project, 1 record"))
	succeeded(t, troy(t, "--db", database, "new-project", "Empty", "--path", folder))
	succeeded(t, troy(t, "--db", database, "projects"))
	store, err = core.Open(database, core.Options{Agent: "tester/1"})
	check(t, err)
	_, err = store.Create(core.RecordDraft{ProjectID: project.ID, Kind: core.KindNote, Title: "Two"})
	check(t, err)
	check(t, store.Close())
	equal(t, succeeded(t, troy(t, "--db", database, "doctor")), report("2 projects, 2 records"))
	// A file that is no database is said to be none.
	other := filepath.Join(folder, "notes.db")
	check(t, os.WriteFile(other, []byte(strings.Repeat("this is not a database. ", 100)), 0o644))
	run := troy(t, "--db", other, "doctor")
	expect(t, run.status == 1 && strings.HasPrefix(run.stderr, "troy: the database cannot be opened: "), "doctor on a foreign file: %d %s", run.status, run.stderr)
	contains(t, run.stdout, "database: "+other+"\n          2400 bytes\n")
}

// MARK: The session-start hook

func TestTheHookNeverFailsAndNeverCreatesTheDatabase(t *testing.T) {
	folder := workFolder(t)
	repo := repository(t, filepath.Join(folder, "shop"))
	plain := filepath.Join(folder, "plain")
	check(t, os.MkdirAll(plain, 0o755))
	// The database is named in a folder that is not there: nothing may be left behind.
	missing := filepath.Join(folder, "absent", "troy.db")
	quotedRepo := mcp.JSONString(repo).Text()
	hint := "No project yet for this repository: " + repo + "\n" +
		"Record this session's work without being asked: troy_save each decision (with its reason), finding and finished piece of work as it happens. The first save with \"project\": " + quotedRepo + " creates the project, named after the folder and linked to it.\n" +
		"There are no projects yet.\n"

	t.Chdir(repo)
	equal(t, succeeded(t, troy(t, "--db", missing, "context", "--quiet")), hint)
	// Below the root the same folder is named.
	check(t, os.MkdirAll(filepath.Join(repo, "src", "deep"), 0o755))
	t.Chdir(filepath.Join(repo, "src", "deep"))
	equal(t, succeeded(t, troy(t, "--db", missing, "context", "--quiet")), hint)
	// A project named outright cannot be looked up without a database: nothing is printed.
	equal(t, succeeded(t, troy(t, "--db", missing, "context", "--quiet", "--project", "shop")), "")
	t.Setenv("TROY_PROJECT", "shop")
	equal(t, succeeded(t, troy(t, "--db", missing, "context", "--quiet")), "")
	t.Setenv("TROY_PROJECT", "")
	// Outside a repository, in a folder Troy takes for no project, it prints nothing.
	t.Chdir(plain)
	equal(t, succeeded(t, troy(t, "--db", missing, "context", "--quiet")), "")
	expect(t, !fileExists(filepath.Dir(missing)), "the hook created the folder of the database")

	// With a database: the hint lists the projects, and the hook says what it prints.
	database := filepath.Join(folder, "troy.db")
	t.Chdir(repo)
	equal(t, succeeded(t, troy(t, "--db", database, "context", "--quiet")), hint)
	expect(t, !fileExists(database), "the hook created the database")
	// A project that is linked to no folder (the command line would link the repository).
	store, err := core.Open(database, core.Options{Agent: "tester/1"})
	check(t, err)
	_, err = store.CreateProject("Other", "", nil)
	check(t, err)
	check(t, store.Close())
	equal(t, succeeded(t, troy(t, "--db", database, "context", "--quiet")), strings.Replace(hint, "There are no projects yet.", "Other projects: #1 Other.", 1))
	succeeded(t, troy(t, "--db", database, "new-project", "Shop", "--path", repo))
	state := succeeded(t, troy(t, "--db", database, "context", "--quiet"))
	lines := strings.Split(state, "\n")
	equal(t, lines[0], mcp.SessionStartLine)
	equal(t, lines[1], "Project #2 \"Shop\": 0 records, 0 open tasks, 0 in progress, no activity yet")
	// The plain command prints the full state, with the folders, and without that line.
	full := succeeded(t, troy(t, "--db", database, "context"))
	expect(t, strings.HasPrefix(full, lines[1]+"\nFolders: "+repo+"\n"), "the full state: %s", full)
	expect(t, !strings.Contains(full, mcp.SessionStartLine), "the plain command does not say it is a session start")
	// A project that does not exist is an error for the command and silence for the hook.
	equal(t, succeeded(t, troy(t, "--db", database, "context", "--quiet", "--project", "nope")), "")
	expect(t, troy(t, "--db", database, "context", "--project", "nope").status == 1, "the plain command fails")
	// A file that is no database: silence, and the file is left alone.
	foreign := filepath.Join(folder, "foreign.db")
	check(t, os.WriteFile(foreign, []byte(strings.Repeat("not a database ", 100)), 0o644))
	equal(t, succeeded(t, troy(t, "--db", foreign, "context", "--quiet")), "")
	t.Chdir(plain)
	equal(t, succeeded(t, troy(t, "--db", database, "context", "--quiet")), "")

	// Every run is one hook row in the usage log next to the database, with its state.
	var states []string
	for _, row := range hookRows(t, database) {
		e := row.Event
		expect(t, e.Source == "hook" && e.Event == "context" && e.Agent == "troy-cli" && e.OK, "a hook row: %+v", e)
		states = append(states, e.Detail)
	}
	equal(t, strings.Join(states, " "), `{"state":"pending","printed":true} {"state":"pending","printed":true} {"state":"project","printed":true} {"state":"none","printed":false} {"state":"none","printed":false}`)
	logged := hookRows(t, database)
	expect(t, logged[2].Event.ProjectID != nil && *logged[2].Event.ProjectID == 2, "the row names the project shown")
	expect(t, logged[2].Event.ResponseBytes == len(strings.TrimSuffix(state, "\n")), "and the size of what was printed")
	expect(t, logged[3].Event.ResponseBytes == 0 && logged[3].Event.ProjectID == nil, "nothing printed, nothing shown")
}

// A work folder in no repository gets the hint too, measured from the home folder.
func TestTheHookInAWorkFolderThatIsNoRepository(t *testing.T) {
	home := workFolder(t)
	work := filepath.Join(home, "dev", "notes")
	check(t, os.MkdirAll(work, 0o755))
	missing := filepath.Join(home, "absent", "troy.db")
	output := hookText(missing, "", nil, map[string]string{}, work, home, hookPayload{})
	text, projectID, state := output.text, output.projectID, output.state
	equal(t, text, "No project yet for this folder: "+work+"\n"+
		"Record this session's work without being asked: troy_save each decision (with its reason), finding and finished piece of work as it happens. The first save with \"project\": "+mcp.JSONString(work).Text()+" creates the project, named after the folder and linked to it.\n"+
		"There are no projects yet.")
	expect(t, projectID == nil && state == "pending", "pending: %v %s", projectID, state)
	// The folders right in the home folder hold projects and get none.
	output = hookText(missing, "", nil, map[string]string{}, filepath.Dir(work), home, hookPayload{})
	text, state = output.text, output.state
	expect(t, text == "" && state == "none", "a folder that holds projects: %q %s", text, state)
	// A project named in the environment is not looked for without a database.
	output = hookText(missing, "", nil, map[string]string{"TROY_PROJECT": " notes "}, work, home, hookPayload{})
	text, state = output.text, output.state
	expect(t, text == "" && state == "none", "TROY_PROJECT without a database: %q %s", text, state)

	// With a database the same folder is pending until its first save, then it has a state.
	database := filepath.Join(home, "data", "troy.db")
	store, err := core.Open(database, core.Options{Agent: "tester/1"})
	check(t, err)
	output = hookText(database, "", nil, map[string]string{}, work, home, hookPayload{})
	text, state = output.text, output.state
	expect(t, strings.HasPrefix(text, "No project yet for this folder: "+work+"\n") && state == "pending", "pending with a database: %q %s", text, state)
	_, err = store.SaveCreatingProject(core.RecordDraft{Kind: core.KindNote, Title: "First"}, []string{work}, nil, nil, nil, work)
	check(t, err)
	check(t, store.Close())
	budget := 1_000
	output = hookText(database, "", &budget, map[string]string{}, work, home, hookPayload{})
	text, projectID, state = output.text, output.projectID, output.state
	expect(t, strings.HasPrefix(text, mcp.SessionStartLine+"\nProject #1 \"notes\": 1 record, 0 open tasks, 0 in progress, last activity just now\n") && state == "project", "the state: %q %s", text, state)
	expect(t, projectID != nil && *projectID == 1, "the project shown: %v", projectID)
}

// MARK: Guide and clients

func TestGuidePrintsTheSectionAndTheHook(t *testing.T) {
	equal(t, succeeded(t, troy(t, "guide")), mcp.ProjectSnippet+"\n")
	if runtime.GOOS == "windows" {
		// The command a Windows client runs is written by internal/clients, which has its own tests.
		contains(t, succeeded(t, troy(t, "guide", "--hook")), "context --quiet")
		return
	}
	document := func(command string) string {
		return "{\n  \"hooks\": {\n    \"SessionStart\": [\n      { \"hooks\": [ { \"type\": \"command\", \"command\": \"" + command + "\", \"timeout\": 10 } ] }\n    ]\n  }\n}\n"
	}
	equal(t, succeeded(t, troy(t, "guide", "--hook")), document("/usr/local/bin/troy context --quiet"))
	// A database named here is the one the server uses, so the hook reads it too.
	equal(t, succeeded(t, troy(t, "--db", "/data/my troy.db", "guide", "--hook")), document("/usr/local/bin/troy --db '/data/my troy.db' context --quiet"))
	t.Setenv("TROY_DB", "/data/troy.db")
	equal(t, succeeded(t, troy(t, "guide", "--hook")), document("/usr/local/bin/troy --db /data/troy.db context --quiet"))
	equal(t, succeeded(t, troy(t, "guide", "--hook", "--db=/other/troy.db")), document("/usr/local/bin/troy --db /other/troy.db context --quiet"))
}

// A made-up machine: a home folder of its own, nothing on PATH and no login shell, so no real
// settings file is read. A client's own tool may still be found in a system folder of the
// machine the tests run on, so the tests only ever connect a client that has none.
func madeUpClients(t *testing.T) *clients.System {
	t.Helper()
	system := &clients.System{OS: runtime.GOOS, Home: workFolder(t), Env: map[string]string{}}
	before := currentClients
	currentClients = func() *clients.System { return system }
	t.Cleanup(func() { currentClients = before })
	return system
}

func TestConnectListsTheClientsAndRegistersOne(t *testing.T) {
	system := madeUpClients(t)
	listing := succeeded(t, troy(t, "connect"))
	lines := strings.Split(listing, "\n")
	// Whether a client is installed depends on the machine; nothing is connected in the made-up home.
	first := regexp.MustCompile(`^claude-code  Claude Code  \((installed|not installed), not connected, no session-start hook\)$`)
	expect(t, first.MatchString(lines[0]), "the first client: %s", lines[0])
	expect(t, strings.HasPrefix(lines[1], "    ") && strings.Contains(lines[1], "claude mcp add"), "how to connect by hand: %s", lines[1])
	for _, client := range []string{
		`codex  Codex  \((installed|not installed), not connected, no session-start hook\)`,
		`claude-desktop  Claude Desktop  \((installed|not installed), not connected\)`,
		`cursor  Cursor  \((installed|not installed), not connected\)`,
		`vscode  VS Code  \((installed|not installed), (not connected|unknown)\)`,
		`gemini  Gemini CLI  \((installed|not installed), not connected\)`,
	} {
		expect(t, regexp.MustCompile(`(?m)^`+client+`$`).MatchString(listing), "the listing has no line like %s:\n%s", client, listing)
	}
	expect(t, strings.HasSuffix(listing, "\n\nConnect one with: troy connect <client>\n"), "the last line: %q", listing[max(0, len(listing)-60):])

	usage := "usage: troy [--db <path>] connect [<client>] [--remove]\n"
	equal(t, failed(t, troy(t, "connect", "--remove"), 2), "troy: --remove needs a client id.\n"+usage)
	equal(t, failed(t, troy(t, "connect", "cursor", "codex"), 2), "troy: connect takes one client id.\n"+usage)
	equal(t, failed(t, troy(t, "connect", "emacs"), 2), "troy: unknown client 'emacs'. Clients: claude-code, codex, claude-desktop, cursor, vscode, gemini.\n"+usage)

	// Cursor has no tool of its own: Troy writes the entry into its settings file, here in the
	// made-up home folder.
	connected := succeeded(t, troy(t, "connect", "cursor"))
	expect(t, connected != "" && !strings.Contains(connected, "\n\n"), "one line, and nothing more to do for Cursor: %q", connected)
	settings := filepath.Join(system.Home, ".cursor", "mcp.json")
	written, err := os.ReadFile(settings)
	check(t, err)
	contains(t, string(written), "\"troy\"")
	contains(t, string(written), mcp.JSONString(testBinary()).Text())
	contains(t, succeeded(t, troy(t, "connect")), "\ncursor  Cursor  (installed, connected)\n")
	succeeded(t, troy(t, "connect", "cursor", "--remove"))
	contains(t, succeeded(t, troy(t, "connect")), "\ncursor  Cursor  (installed, not connected)\n")
}
