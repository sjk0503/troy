package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/sjk0503/troy/internal/core"
	"github.com/sjk0503/troy/internal/mcp"
	"github.com/sjk0503/troy/internal/sessions"
	"github.com/sjk0503/troy/internal/usage"
)

// The session trail as a hook: `troy trail --quiet` runs when a session ends (`SessionEnd`) or
// its context is about to be compacted (`PreCompact`), in Claude Code (connect adds it there only), and writes
// on each task the session holds in progress what it left behind (core/trail.go). No agent has
// to call anything.

var trailCommand = Command{
	Name: "trail", Synopsis: "[--quiet]",
	Summary: "Record what this session left behind on the tasks it holds in progress: that it ended or was compacted, when, and the files left changed in the working tree. " +
		"Reads the client's hook payload (SessionEnd or PreCompact) from stdin. --quiet prints nothing and never fails (for hooks).",
	Flags: []string{"quiet"},
	Run: func(parsed Parsed, console *Console, context Context) (int, error) {
		quiet := parsed.Flags["quiet"]
		// A remote Troy keeps the database on a server, and the session registry it would
		// need is there too: nothing to do here.
		if _, active, err := activeRemote(context); err != nil || active {
			if !quiet {
				console.Out("Nothing recorded: this Troy uses a remote server.")
			}
			return 0, nil
		}
		payload := readHookPayload(console.In)
		outcome := trailRun(core.ExpandTilde(databasePath(context)), payload, usage.HostProcess(), "", "")
		if !quiet {
			console.Out(outcome.text())
		}
		return 0, nil
	},
}

// trailGitTime is how long `git status` may take. The trail hooks have a time limit of three
// seconds (Codex allows a SessionEnd hook no more), and everything else the hook does takes a
// few milliseconds. On macOS `/usr/bin/git` is a shim that can take a second or more when it
// has not run for a while, so a shorter limit would lose the trail there. A variable, so that
// a test on a slow machine can wait longer.
var trailGitTime = 2 * time.Second

// trailOutcome is what one run did, and why when it did nothing.
type trailOutcome struct {
	written []int64
	// reason is why nothing was written, when nothing was.
	reason string
}

func (o trailOutcome) text() string {
	if len(o.written) == 0 {
		return "Nothing recorded: " + o.reason + "."
	}
	ids := make([]string, len(o.written))
	for index, id := range o.written {
		ids[index] = fmt.Sprintf("#%d", id)
	}
	return "Recorded the session trail on " + strings.Join(ids, ", ") + "."
}

// trailEvent is the trail's word for a hook event, and false for an event it does not record.
func trailEvent(event string) (string, bool) {
	switch event {
	case "SessionEnd":
		return core.TrailEnded, true
	case "PreCompact":
		return core.TrailCompacted, true
	}
	return "", false
}

// trailRun records the trail of the session whose client process is host. Each step that
// finds nothing to do stops before the next, dearer one: the event, the database file, the
// session's labels in the registry (no database opened yet), the folder's project, tasks in
// progress under those labels, and only then git. It never creates the database, never reads
// the transcript the payload names, and touches no record that another session holds.
//
// An empty workingDirectory or home is the folder this process runs in and the person's home.
func trailRun(path string, payload hookPayload, host, workingDirectory, home string) trailOutcome {
	event, ok := trailEvent(payload.Event)
	if !ok {
		if payload.Event == "" {
			return trailOutcome{reason: "no hook payload on stdin (SessionEnd or PreCompact)"}
		}
		return trailOutcome{reason: "the hook event " + payload.Event + " is not one the trail records"}
	}
	if !fileExists(path) {
		return trailOutcome{reason: "there is no database yet"}
	}
	labels := sessions.Open(path).LabelsOfHost(host)
	if len(labels) == 0 {
		return trailOutcome{reason: "no Troy server of this session is known (the client's server registers its process when it starts)"}
	}
	folder := sessionFolder(payload.Folder, workingDirectory)
	store, err := core.Open(path, core.Options{Agent: cliAgent})
	if err != nil {
		return trailOutcome{reason: "the database could not be opened"}
	}
	// Closed without `PRAGMA optimize`, which may wait for the write lock: the client is
	// waiting for this hook.
	defer store.Release()
	runtime := mcp.NewRuntime(store, mcp.RuntimeOptions{WorkingDirectory: folder, Home: home})
	project, ok, err := runtime.HookProject()
	if err != nil || !ok {
		return trailOutcome{reason: "no project for " + folder}
	}
	holds, err := store.HoldsInProgress(project.ID, labels)
	if err != nil {
		return trailOutcome{reason: "the database could not be read"}
	}
	if !holds {
		return trailOutcome{reason: "this session holds no task in progress in project #" + fmt.Sprint(project.ID)}
	}
	files, ok := mcp.ChangedFiles(folder, trailGitTime)
	if !ok {
		return trailOutcome{reason: folder + " is in no git repository, or git did not answer"}
	}
	written, err := store.RecordTrail(project.ID, labels, core.TrailMark{Event: event, At: time.Now(), Files: files})
	if err != nil {
		return trailOutcome{reason: "the trail could not be written"}
	}
	if len(written) == 0 {
		return trailOutcome{reason: "nothing new since the last trail"}
	}
	return trailOutcome{written: written}
}

// sessionFolder is the session's folder: the payload's `cwd` when that is an absolute path to
// a folder, else workingDirectory, else the folder this process runs in. A client starts its
// hooks in the session's folder, but says it in the payload as well.
func sessionFolder(fromPayload, workingDirectory string) string {
	if fromPayload != "" && filepath.IsAbs(fromPayload) {
		if info, err := os.Stat(fromPayload); err == nil && info.IsDir() {
			return fromPayload
		}
	}
	if workingDirectory != "" {
		return workingDirectory
	}
	return mcp.CurrentDirectory()
}
