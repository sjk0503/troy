package cli

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/sjk0503/troy/internal/clients"
	"github.com/sjk0503/troy/internal/core"
	"github.com/sjk0503/troy/internal/mcp"
	"github.com/sjk0503/troy/internal/sessions"
	"github.com/sjk0503/troy/internal/usage"
)

// Commands returns every command, in the order `troy help` lists them. A new command is
// added here.
func Commands() []Command {
	return []Command{
		mcpCommand, uiCommand, appCommand, nowCommand, contextCommand, trailCommand, searchCommand, readCommand, projectsCommand, newProjectCommand,
		exportCommand, backupCommand, statsCommand, guideCommand, connectCommand, demoCommand,
		doctorCommand, serveCommand, versionCommand, remoteCommand,
	}
}

func find(name string) (Command, bool) {
	for _, command := range Commands() {
		if command.Name == name {
			return command, true
		}
	}
	return Command{}, false
}

// The label the command line writes with.
const cliAgent = "troy-cli"

// databasePath is the database the command line was told to use: `--db`, else `$TROY_DB`,
// else the default place of this system.
func databasePath(context Context) string {
	if context.DB != nil {
		return *context.DB
	}
	return core.DefaultPath()
}

func openStore(context Context) (*core.Store, error) {
	return core.Open(databasePath(context), core.Options{Agent: cliAgent})
}

// withRuntime runs body with the working context of this process on the database, and closes
// the database afterwards. A command that only reads lets go of the connection without
// `PRAGMA optimize` (Release), which may write and then waits for the write lock behind
// whichever agent is writing: reading must never wait on writers.
func withRuntime(context Context, writes bool, body func(runtime *mcp.ToolRuntime) error) error {
	store, err := openStore(context)
	if err != nil {
		return err
	}
	defer closeStore(store, writes)
	return body(mcp.NewRuntime(store, mcp.RuntimeOptions{HolderEnded: holderEnded(store.Path())}))
}

// closeStore closes a store: with `PRAGMA optimize` after writing, without it after reading.
func closeStore(store *core.Store, wrote bool) {
	if wrote {
		store.Close()
	} else {
		store.Release()
	}
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// hookOutput is what one run of the session-start hook printed and what the usage log notes
// about it.
type hookOutput struct {
	text      string
	projectID *int64
	// state is "project" (the project's state was considered), "pending" (a folder whose
	// first save creates its project) or "none".
	state string
	// listed are the records the text names.
	listed []int64
}

// hookText returns what the session-start hook prints. A hook must never break a session, and
// must not create a database as a side effect: without the file, a folder whose first save
// would create a project gets the hint and nothing is opened.
//
// What it prints depends on why the session started (payload.Source): a resumed session
// still has the earlier output in its conversation, so it gets nothing when the project did
// not change while it was away, and otherwise the state with a line that says it changed.
// Every other start gets the lean state.
//
// environment nil is the environment of this process, and an empty workingDirectory or home
// the folder it runs in and the person's home folder.
func hookText(
	path, project string, maxChars *int, environment map[string]string, workingDirectory, home string, payload hookPayload,
) hookOutput {
	folder := workingDirectory
	if folder == "" {
		folder = mcp.CurrentDirectory()
	}
	named := os.Getenv("TROY_PROJECT")
	if environment != nil {
		named = environment["TROY_PROJECT"]
	}
	options := mcp.ContextOptions{SessionStart: true}
	if maxChars != nil {
		options.MaxChars = *maxChars
	}
	if after, ok := payload.resumedAfter(time.Now()); ok {
		options.ResumedAfter = &after
	}
	explicit := strings.TrimSpace(project) != "" || strings.TrimSpace(named) != ""
	if !fileExists(path) {
		if explicit {
			return hookOutput{state: "none"}
		}
		root, isRepository, ok := mcp.FirstSaveRoot(folder, home)
		if !ok {
			return hookOutput{state: "none"}
		}
		if options.ResumedAfter != nil {
			// The hint was printed when the session started, and nothing was saved since.
			return hookOutput{state: "pending"}
		}
		return hookOutput{text: mcp.PendingText(root, isRepository, nil), state: "pending"}
	}
	store, err := core.Open(path, core.Options{Agent: cliAgent})
	if err != nil {
		return hookOutput{state: "none"}
	}
	// The hook only reads: it must not take the write lock, nor change data_version under the
	// sessions and the app that watch it.
	defer store.Release()
	note := mcp.NewUsageNote()
	runtime := mcp.NewRuntime(store, mcp.RuntimeOptions{
		Environment: environment, WorkingDirectory: folder, Home: home, Usage: note,
		HolderEnded: holderEnded(path),
	})
	text, err := runtime.Context(project, options)
	if err != nil {
		return hookOutput{state: "none"}
	}
	output := hookOutput{text: text, projectID: note.ProjectID, state: "project", listed: notedIDs(note)}
	if noted, ok := note.Field("state"); ok {
		if value, _ := noted.StringValue(); value == "pending" {
			output.state = "pending"
		}
	}
	return output
}

// holderEnded answers from the session registry next to the database whether the session
// that holds records under a label has ended.
func holderEnded(databasePath string) func(label string) bool {
	registry := sessions.Open(databasePath)
	if !registry.Enabled() {
		return nil
	}
	return func(label string) bool { return registry.State(label) == sessions.Ended }
}

// notedIDs are the record numbers a call noted for the usage log ("ids").
func notedIDs(note *mcp.UsageNote) []int64 {
	value, ok := note.Field("ids")
	if !ok {
		return nil
	}
	items, _ := value.ArrayValue()
	var ids []int64
	for _, item := range items {
		if id, ok := item.IntValue(); ok {
			ids = append(ids, id)
		}
	}
	return ids
}

// hookPayload is what Claude Code and Codex write to a session-start hook's standard input.
type hookPayload struct {
	// Source is why the session started: "startup", "resume", "clear", "compact" or "fork".
	Source string
	// SecondsAway: on resume, newer Claude Code versions say how long ago the last response
	// was. nil when not given.
	SecondsAway *float64
	// WholeSeconds: the number came without a fraction, so it may have been cut to whole
	// seconds and the time away may be up to a second longer.
	WholeSeconds bool
	// Event is `hook_event_name`: "SessionStart", "SessionEnd", "PreCompact" and so on.
	Event string
	// Folder is `cwd`, the session's working folder, as the client says it. The
	// session-start hook does not use it; the trail does (see trailRun).
	Folder string
}

// The hook takes the last response to have been a little earlier than the payload says.
// resumeMargin covers what the payload cannot know: the client measured the time away before
// it started this process, and the hook reads the clock after it has started and read the
// payload. resumeWholeSecond is added for a number of whole seconds, which may have lost up
// to a second. Looking back too far prints the state once more than needed, when this
// session's own last write falls inside the margin. Not looking back far enough hides what
// another session wrote just after the last response, and that is the worse mistake.
// Variables, so that a test need not wait them out.
var (
	resumeMargin      = time.Second
	resumeWholeSecond = time.Second
)

// longestAway is the longest time away the hook works with. A larger number is not a time a
// session was away, and does not fit the arithmetic of time either.
const longestAway = 10 * 365 * 24 * time.Hour

// resumedAfter is the moment from which a resumed session may have missed a change: when it
// went quiet according to the payload, less the margins above. ok is false when the payload
// does not say, and the hook then prints the state as for any other start.
func (p hookPayload) resumedAfter(now time.Time) (time.Time, bool) {
	if p.Source != "resume" || p.SecondsAway == nil || *p.SecondsAway < 0 || *p.SecondsAway > longestAway.Seconds() {
		return time.Time{}, false
	}
	away := time.Duration(*p.SecondsAway*float64(time.Second)) + resumeMargin
	if p.WholeSeconds {
		away += resumeWholeSecond
	}
	return now.Add(-away), true
}

// hookPayloadWait is how long the hook waits for its payload. A client writes it at once;
// one that writes nothing must not hold the session up.
const hookPayloadWait = 200 * time.Millisecond

// readHookPayload reads the payload from standard input when that is not a terminal. It never
// blocks for longer than hookPayloadWait, and anything that is not a JSON object counts as no
// payload.
func readHookPayload(input io.Reader) hookPayload {
	if input == nil {
		return hookPayload{}
	}
	if file, ok := input.(*os.File); ok {
		if info, err := file.Stat(); err != nil || info.Mode()&os.ModeCharDevice != 0 {
			return hookPayload{}
		}
	}
	type chunk struct {
		data []byte
		done bool
	}
	chunks := make(chan chunk, 16)
	go func() {
		buffer := make([]byte, 16*1024)
		total := 0
		for {
			count, err := input.Read(buffer)
			if count > 0 {
				chunks <- chunk{data: append([]byte(nil), buffer[:count]...)}
				total += count
			}
			// A payload is a few hundred bytes; a stream that goes on is not one.
			if err != nil || total > 1<<20 {
				chunks <- chunk{done: true}
				return
			}
		}
	}()
	var received []byte
	deadline := time.After(hookPayloadWait)
	for {
		select {
		case next := <-chunks:
			if next.done {
				return parseHookPayload(received)
			}
			received = append(received, next.data...)
			// A client that keeps its end open has written the whole object by now.
			if payload, ok := completeHookPayload(received); ok {
				return payload
			}
		case <-deadline:
			return parseHookPayload(received)
		}
	}
}

func completeHookPayload(data []byte) (hookPayload, bool) {
	value, ok := mcp.ParseJSON(string(data))
	if !ok {
		return hookPayload{}, false
	}
	if _, isObject := value.ObjectValue(); !isObject {
		return hookPayload{}, false
	}
	return payloadFrom(value), true
}

func parseHookPayload(data []byte) hookPayload {
	payload, _ := completeHookPayload(data)
	return payload
}

func payloadFrom(value mcp.JSON) hookPayload {
	var payload hookPayload
	if source, ok := value.Member("source"); ok {
		payload.Source, _ = source.StringValue()
	}
	if event, ok := value.Member("hook_event_name"); ok {
		payload.Event, _ = event.StringValue()
	}
	if folder, ok := value.Member("cwd"); ok {
		payload.Folder, _ = folder.StringValue()
	}
	if seconds, ok := value.Member("seconds_since_last_response"); ok {
		if number, ok := seconds.IntValue(); ok {
			away := float64(number)
			payload.SecondsAway, payload.WholeSeconds = &away, true
		} else if number, ok := seconds.DoubleValue(); ok {
			payload.SecondsAway = &number
		}
	}
	return payload
}

var mcpCommand = Command{
	Name: "mcp", Summary: "Run the MCP server on stdin and stdout (what AI clients start).",
	Run: func(_ Parsed, console *Console, context Context) (int, error) {
		if settings, active, err := activeRemote(context); err != nil {
			return 0, err
		} else if active {
			runBridge(settings, console)
			return 0, nil
		}
		options := mcp.ServerOptions{}
		if context.DB != nil {
			options.DBPath = *context.DB
		}
		mcp.NewServer(options).Serve(console.In, console.Stdout)
		return 0, nil
	},
}

var contextCommand = Command{
	Name: "context", Synopsis: "[--project <id|name|folder>] [--max-chars N] [--quiet]",
	Summary: "Print the project's state: in progress, ready, blocked, decisions. In a folder without a project whose first save creates one (a git repository, or a work folder at least two levels below the home folder), print how. --quiet prints nothing when neither applies and never fails (for session-start hooks).",
	Flags:   []string{"quiet"}, Options: []string{"project", "max-chars"},
	Run: func(parsed Parsed, console *Console, context Context) (int, error) {
		maxChars, err := parsed.Int("max-chars")
		if err != nil {
			return 0, err
		}
		if parsed.Flags["quiet"] {
			if settings, active, err := activeRemote(context); err == nil && active {
				if text := remoteHookText(settings, parsed.Options["project"], maxChars); text != "" {
					console.Out(text)
				}
				return 0, nil
			}
			started := mcp.StartStopwatch()
			payload := readHookPayload(console.In)
			path := core.ExpandTilde(databasePath(context))
			output := hookText(path, parsed.Options["project"], maxChars, nil, "", "", payload)
			if output.text != "" {
				console.Out(output.text)
			}
			micros := started.Micros()
			// Record does not wait for a busy log; Close does, briefly, so the row is not
			// lost when another process holds the log at that moment.
			if log := usage.ForDatabase(path, nil, false); log != nil {
				log.Record(usage.HookRunEvent(output.projectID, output.state, payload.Source, output.text, output.listed, micros))
				log.Close()
			}
			return 0, nil
		}
		return 0, withRuntime(context, false, func(runtime *mcp.ToolRuntime) error {
			options := mcp.ContextOptions{}
			if maxChars != nil {
				options.MaxChars = *maxChars
			}
			text, err := runtime.Context(parsed.Options["project"], options)
			if err == nil {
				console.Out(text)
			}
			return err
		})
	},
}

var searchCommand = Command{
	Name: "search", Synopsis: "<words…> [--project <id|name>] [--all] [--limit N]",
	Summary: "Find records whose title, tags or body contain every word.",
	Flags:   []string{"all"}, Options: []string{"project", "limit"},
	Run: func(parsed Parsed, console *Console, context Context) (int, error) {
		if len(parsed.Positionals) == 0 {
			return 0, &UsageError{Message: "search needs the words to look for."}
		}
		limit := 10
		if given, err := parsed.Int("limit"); err != nil {
			return 0, err
		} else if given != nil {
			limit = *given
		}
		return 0, withRuntime(context, false, func(runtime *mcp.ToolRuntime) error {
			text, err := runtime.Search(strings.Join(parsed.Positionals, " "), parsed.Options["project"], parsed.Flags["all"], nil, nil, "", limit)
			if err == nil {
				console.Out(text)
			}
			return err
		})
	},
}

var readCommand = Command{
	Name: "read", Synopsis: "<id>… [--max-chars N]", Summary: "Print records in full, with their links and warnings.",
	Options: []string{"max-chars"},
	Run: func(parsed Parsed, console *Console, context Context) (int, error) {
		if len(parsed.Positionals) == 0 {
			return 0, &UsageError{Message: "read needs at least one record number."}
		}
		ids, err := mcp.RecordIDs(parsed.Positionals)
		if err != nil {
			return 0, err
		}
		maxChars, err := parsed.Int("max-chars")
		if err != nil {
			return 0, err
		}
		return 0, withRuntime(context, false, func(runtime *mcp.ToolRuntime) error {
			text, err := runtime.Read(ids, maxChars)
			if err == nil {
				console.Out(text)
			}
			return err
		})
	},
}

var projectsCommand = Command{
	Name: "projects", Synopsis: "[--archived]", Summary: "List projects with record counts and linked folders.",
	Flags: []string{"archived"},
	Run: func(parsed Parsed, console *Console, context Context) (int, error) {
		return 0, withRuntime(context, false, func(runtime *mcp.ToolRuntime) error {
			text, err := runtime.Projects(parsed.Flags["archived"])
			if err == nil {
				console.Out(text)
			}
			return err
		})
	},
}

var newProjectCommand = Command{
	Name: "new-project", Synopsis: "<name> [--summary <text>] [--path <folder>]",
	Summary: "Create a project linked to a folder (default: the git root above this folder).",
	Options: []string{"summary", "path"},
	Run: func(parsed Parsed, console *Console, context Context) (int, error) {
		if len(parsed.Positionals) == 0 {
			return 0, &UsageError{Message: "new-project needs a name."}
		}
		return 0, withRuntime(context, true, func(runtime *mcp.ToolRuntime) error {
			text, err := runtime.NewProject(strings.Join(parsed.Positionals, " "), parsed.Options["summary"], parsed.Options["path"])
			if err == nil {
				console.Out(text)
			}
			return err
		})
	},
}

var exportCommand = Command{
	Name: "export", Synopsis: "[--project <id|name>] [--out <file>]",
	Summary: "Write every record and link as Markdown (all projects unless --project is given).",
	Options: []string{"project", "out"},
	Run: func(parsed Parsed, console *Console, context Context) (int, error) {
		store, err := openStore(context)
		if err != nil {
			return 0, err
		}
		defer store.Release()
		var projectID *int64
		if reference, ok := parsed.Options["project"]; ok {
			project, err := store.ResolveProject(reference, "", false)
			if err != nil {
				return 0, err
			}
			projectID = &project.ID
		}
		markdown, err := store.ExportMarkdown(projectID)
		if err != nil {
			return 0, err
		}
		out, ok := parsed.Options["out"]
		if !ok {
			console.Out(markdown)
			return 0, nil
		}
		path := core.ExpandTilde(out)
		if err := writeWhole(path, markdown); err != nil {
			return 0, &Failure{Message: "cannot write " + path + ": " + reason(err)}
		}
		console.Out(fmt.Sprintf("Wrote %d bytes to %s.", len(markdown), path))
		return 0, nil
	},
}

// writeWhole writes text to the file at path so that the file is either the old one or the
// whole new one: the text goes to a file next to it, which then takes its name.
//
// The file keeps the permissions of the one it replaces; a new file gets 0666 less the umask,
// as any program's new file does (Foundation's atomic write, which the Swift version used,
// does the same).
func writeWhole(path, text string) error {
	partial, err := createPartial(path)
	if err != nil {
		return err
	}
	_, err = partial.WriteString(text)
	if closing := partial.Close(); err == nil {
		err = closing
	}
	if err == nil {
		if info, statErr := os.Stat(path); statErr == nil && info.Mode().IsRegular() {
			err = os.Chmod(partial.Name(), info.Mode().Perm())
		}
	}
	if err == nil {
		err = os.Rename(partial.Name(), path)
	}
	if err != nil {
		os.Remove(partial.Name())
	}
	return err
}

// createPartial creates a new file next to path under a name nobody uses, with the
// permissions a new file gets (0666 less the umask; os.CreateTemp would make it 0600).
func createPartial(path string) (*os.File, error) {
	var err error
	for range 100 {
		name := filepath.Join(filepath.Dir(path), "."+filepath.Base(path)+"."+strconv.FormatUint(rand.Uint64(), 36))
		var file *os.File
		file, err = os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o666)
		if err == nil {
			return file, nil
		}
		if !errors.Is(err, fs.ErrExist) {
			return nil, err
		}
	}
	return nil, err
}

// reason is what the system said went wrong, without the path it said it about.
func reason(err error) string {
	var pathError *fs.PathError
	if errors.As(err, &pathError) {
		return pathError.Err.Error()
	}
	var linkError *os.LinkError
	if errors.As(err, &linkError) {
		return linkError.Err.Error()
	}
	return err.Error()
}

var backupCommand = Command{
	Name: "backup", Synopsis: "<file>",
	Summary: "Write a complete copy of the database to a new file, safe while agents are working.",
	Run: func(parsed Parsed, console *Console, context Context) (int, error) {
		if len(parsed.Positionals) != 1 {
			return 0, &UsageError{Message: "backup needs the file to write."}
		}
		// Opening a store creates the file, and an empty database is nothing to back up.
		source := core.ExpandTilde(databasePath(context))
		if !fileExists(source) {
			return 0, &Failure{Message: "there is no database at " + source + " yet."}
		}
		target := core.ExpandTilde(parsed.Positionals[0])
		store, err := openStore(context)
		if err != nil {
			return 0, err
		}
		defer store.Release()
		if err := store.Backup(target, false); err != nil {
			return 0, err
		}
		var size int64
		if info, err := os.Stat(target); err == nil {
			size = info.Size()
		}
		console.Out(fmt.Sprintf("Wrote %d bytes to %s.", size, target))
		return 0, nil
	},
}

// currentClients is the machine clients are registered on, and defaultBinary the `troy`
// binary they are told to start. Tests put made-up ones here, so that no test reads or
// changes a real client's settings or asks the person's login shell where troy is.
var (
	currentClients = clients.Current
	defaultBinary  = clients.DefaultBinary
)

var guideCommand = Command{
	Name: "guide", Synopsis: "[--hook]",
	Summary: "Print the section to paste into AGENTS.md or CLAUDE.md. --hook prints the session-start hook for this binary (and for the database, when --db or $TROY_DB names one): it goes into ~/.claude/settings.json for Claude Code and into ~/.codex/hooks.json for Codex.",
	Flags:   []string{"hook"},
	Run: func(parsed Parsed, console *Console, context Context) (int, error) {
		if !parsed.Flags["hook"] {
			console.Out(mcp.ProjectSnippet)
			return 0, nil
		}
		// A database named here is the one the server uses, so the hook has to read it too:
		// with the default one it would print another database's project numbers.
		database := os.Getenv("TROY_DB")
		if context.DB != nil {
			database = *context.DB
		}
		document, note, err := currentClients().SessionStartHook(defaultBinary(), database)
		if err != nil {
			return 0, err
		}
		console.Out(document)
		if note != "" {
			console.Err(note)
		}
		return 0, nil
	},
}

var connectCommand = Command{
	Name: "connect", Synopsis: "[<client>] [--remove]",
	Summary: "List the AI clients Troy can register with, or connect (or with --remove, disconnect) one by id. Connecting Claude Code or Codex also adds the session-start hook to its hooks file, and for Claude Code the session-trail hooks too; --remove takes them out again.",
	Flags:   []string{"remove"},
	Run: func(parsed Parsed, console *Console, _ Context) (int, error) {
		system := currentClients()
		binary := defaultBinary()
		guides := system.Guides(binary)
		if len(parsed.Positionals) == 0 {
			if parsed.Flags["remove"] {
				return 0, &UsageError{Message: "--remove needs a client id."}
			}
			for _, guide := range guides {
				facts := []string{"not installed", "unknown"}
				if system.IsInstalled(guide) {
					facts[0] = "installed"
				}
				if connected, known := system.IsConnected(guide); known {
					facts[1] = "not connected"
					if connected {
						facts[1] = "connected"
					}
				}
				if guide.Hooks != nil {
					hook := "session-start hook unknown"
					if has, known := system.HasHook(guide); known {
						hook = "no session-start hook"
						if has {
							hook = "session-start hook added"
						}
					}
					facts = append(facts, hook)
				}
				console.Out(fmt.Sprintf("%s  %s  (%s)", guide.ID, guide.Name, strings.Join(facts, ", ")))
				console.Out("    " + strings.ReplaceAll(guide.Manual, "\n", "\n    "))
			}
			console.Out("\nConnect one with: troy connect <client>")
			return 0, nil
		}
		if len(parsed.Positionals) != 1 {
			return 0, &UsageError{Message: "connect takes one client id."}
		}
		id := parsed.Positionals[0]
		var guide *clients.Guide
		ids := make([]string, len(guides))
		for index := range guides {
			ids[index] = guides[index].ID
			if guides[index].ID == id && guide == nil {
				guide = &guides[index]
			}
		}
		if guide == nil {
			return 0, &UsageError{Message: fmt.Sprintf("unknown client '%s'. Clients: %s.", id, strings.Join(ids, ", "))}
		}
		if parsed.Flags["remove"] {
			message, err := system.Disconnect(*guide)
			if err != nil {
				return 0, err
			}
			console.Out(message)
			return 0, nil
		}
		message, err := system.Connect(*guide, binary)
		if err != nil {
			return 0, err
		}
		console.Out(message)
		if guide.FollowUp != "" {
			console.Out("\n" + guide.FollowUp)
		}
		return 0, nil
	},
}

var demoCommand = Command{
	Name: "demo", Synopsis: "[--korean]", Summary: "Add the example project to the database.", Flags: []string{"korean"},
	Run: func(parsed Parsed, console *Console, context Context) (int, error) {
		store, err := openStore(context)
		if err != nil {
			return 0, err
		}
		defer store.Close()
		language := core.DemoEnglish
		if parsed.Flags["korean"] {
			language = core.DemoKorean
		}
		project, err := core.SeedDemoData(store, language)
		if err != nil {
			return 0, err
		}
		console.Out(fmt.Sprintf("Demo project #%d \"%s\" is in the database. Try: troy context --project %d", project.ID, project.Name, project.ID))
		return 0, nil
	},
}

var doctorCommand = Command{
	Name: "doctor", Summary: "Check the database and print where everything is.",
	Run: func(_ Parsed, console *Console, context Context) (int, error) {
		path := core.ExpandTilde(databasePath(context))
		console.Out("troy " + mcp.Version)
		console.Out("binary:   " + defaultBinary())
		console.Out("database: " + path)
		info, err := os.Stat(path)
		if err != nil {
			console.Out("          not created yet; Troy creates it the first time it is opened.")
			return 0, nil
		}
		console.Out(fmt.Sprintf("          %d bytes", info.Size()))
		store, err := core.Open(path, core.Options{Agent: cliAgent})
		if err != nil {
			return 0, &Failure{Message: "the database cannot be opened: " + err.Error()}
		}
		defer store.Release()
		projects, err := store.Projects(true)
		if err != nil {
			return 0, err
		}
		records := 0
		for _, project := range projects {
			records += project.Stats.Records
		}
		console.Out(fmt.Sprintf("schema:   version %d", core.SchemaCurrentVersion()))
		search := "LIKE only (this SQLite has no FTS5 trigram tokenizer)"
		if store.FTSAvailable() {
			search = "full-text index (trigram)"
		}
		console.Out("search:   " + search)
		console.Out(fmt.Sprintf("content:  %d project%s, %d record%s", len(projects), plural(len(projects)), records, plural(records)))
		return 0, nil
	},
}

// plural is the ending of a word that counts count things.
func plural(count int) string {
	if count == 1 {
		return ""
	}
	return "s"
}

var versionCommand = Command{
	Name: "version", Summary: "Print the version.",
	Run: func(_ Parsed, console *Console, _ Context) (int, error) {
		console.Out("troy " + mcp.Version)
		return 0, nil
	},
}
