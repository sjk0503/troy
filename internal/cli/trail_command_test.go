package cli

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sjk0503/troy/internal/core"
	"github.com/sjk0503/troy/internal/sessions"
)

// The session trail as the hook runs it (trailRun): which session it is, which project, what
// git says, and when it writes nothing.

const trailHost = "4242@1000"

// A cold git on a CI machine (the macOS shim) can take longer than the hook's limit allows.
func init() { trailGitTime = 30 * time.Second }

// realGit makes folder a real git repository with one commit, or skips the test without git.
func realGit(t *testing.T, folder string) {
	t.Helper()
	executable, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git is not installed")
	}
	check(t, os.MkdirAll(folder, 0o755))
	for _, arguments := range [][]string{{"init", "-q"}, {"commit", "-q", "--allow-empty", "-m", "init"}} {
		command := exec.Command(executable, append([]string{
			"-c", "user.name=Troy Test", "-c", "user.email=test@example.invalid", "-c", "commit.gpgsign=false", "-c", "init.defaultBranch=main",
		}, arguments...)...)
		command.Dir = folder
		command.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", arguments, err, output)
		}
	}
}

// trailSetup is a database next to a session registry in which the server of claude-code/a3f
// was started by trailHost and has ended, and a project linked to folder in which that label
// holds one task in progress.
func trailSetup(t *testing.T, folder string) (database string, task int64) {
	t.Helper()
	database = filepath.Join(t.TempDir(), "troy.db")
	registry := sessions.Open(database)
	registry.SetHost(trailHost)
	session, err := registry.Register("claude-code/a3f")
	check(t, err)
	check(t, session.Close())
	store, err := core.Open(database, core.Options{Agent: "claude-code/a3f"})
	check(t, err)
	defer store.Close()
	project, err := store.CreateProject("shop", "", []string{folder})
	check(t, err)
	saved, err := store.Create(core.RecordDraft{ProjectID: project.ID, Kind: core.KindTask, Title: "Checkout page", Body: "Build it.", Status: core.StatusDoing})
	check(t, err)
	return database, saved.Record.ID
}

func taskBody(t *testing.T, database string, id int64) string {
	t.Helper()
	store, err := core.Open(database, core.Options{Agent: "test"})
	check(t, err)
	defer store.Release()
	record, err := store.Record(id)
	check(t, err)
	return record.Body
}

func TestTrailRecordsWhatTheSessionLeftAndNothingTwice(t *testing.T) {
	home := workFolder(t)
	folder := filepath.Join(home, "dev", "shop")
	realGit(t, folder)
	database, task := trailSetup(t, folder)
	check(t, os.WriteFile(filepath.Join(folder, "cart.go"), []byte("package shop\n"), 0o644))

	payload := hookPayload{Event: "PreCompact", Folder: folder}
	outcome := trailRun(database, payload, trailHost, home, home)
	equal(t, outcome.text(), fmt.Sprintf("Recorded the session trail on #%d.", task))
	body := taskBody(t, database, task)
	expect(t, strings.HasPrefix(body, "Build it.\n\nSession trail: claude-code/a3f compacted ") && strings.HasSuffix(body, " UTC; left changed: cart.go"), "%q", body)

	// The same session firing again with nothing new writes nothing.
	again := trailRun(database, payload, trailHost, home, home)
	equal(t, again.text(), "Nothing recorded: nothing new since the last trail.")
	equal(t, taskBody(t, database, task), body)

	// The session ends: the line says so, in place of the last one.
	ended := trailRun(database, hookPayload{Event: "SessionEnd", Folder: folder}, trailHost, home, home)
	expect(t, len(ended.written) == 1, "%s", ended.text())
	body = taskBody(t, database, task)
	expect(t, strings.Count(body, core.TrailPrefix) == 1 && strings.Contains(body, "claude-code/a3f ended "), "%q", body)

	// Without the payload's folder the folder the hook runs in counts, here the working folder.
	more := trailRun(database, hookPayload{Event: "SessionEnd"}, trailHost, folder, home)
	equal(t, more.text(), "Nothing recorded: nothing new since the last trail.")
}

func TestTrailCapsTheFilesItNames(t *testing.T) {
	home := workFolder(t)
	folder := filepath.Join(home, "dev", "shop")
	realGit(t, folder)
	database, task := trailSetup(t, folder)
	for index := 1; index <= core.TrailFiles+5; index++ {
		check(t, os.WriteFile(filepath.Join(folder, fmt.Sprintf("f%02d.go", index)), []byte("package shop\n"), 0o644))
	}
	outcome := trailRun(database, hookPayload{Event: "SessionEnd", Folder: folder}, trailHost, home, home)
	expect(t, len(outcome.written) == 1, "%s", outcome.text())
	body := taskBody(t, database, task)
	expect(t, strings.HasSuffix(body, "f11.go, f12.go +5"), "%q", body)
}

func TestTrailWritesNothingOutsideGitOrForAnotherSession(t *testing.T) {
	home := workFolder(t)
	// A work folder in no repository: it has a project, but no working tree to report.
	notes := filepath.Join(home, "dev", "notes")
	check(t, os.MkdirAll(notes, 0o755))
	database, task := trailSetup(t, notes)
	outside := trailRun(database, hookPayload{Event: "SessionEnd", Folder: notes}, trailHost, home, home)
	expect(t, len(outside.written) == 0 && strings.Contains(outside.text(), "is in no git repository"), "%s", outside.text())
	equal(t, taskBody(t, database, task), "Build it.")

	// Another client process: not this session's task.
	other := trailRun(database, hookPayload{Event: "SessionEnd", Folder: notes}, "5151@1000", home, home)
	expect(t, len(other.written) == 0 && strings.Contains(other.text(), "no Troy server of this session"), "%s", other.text())
	// An event the trail does not record, and no payload at all.
	stop := trailRun(database, hookPayload{Event: "Stop", Folder: notes}, trailHost, home, home)
	equal(t, stop.text(), "Nothing recorded: the hook event Stop is not one the trail records.")
	none := trailRun(database, hookPayload{}, trailHost, home, home)
	equal(t, none.text(), "Nothing recorded: no hook payload on stdin (SessionEnd or PreCompact).")
	equal(t, taskBody(t, database, task), "Build it.")

	// No database: nothing is created.
	missing := filepath.Join(t.TempDir(), "absent", "troy.db")
	absent := trailRun(missing, hookPayload{Event: "SessionEnd", Folder: notes}, trailHost, home, home)
	equal(t, absent.text(), "Nothing recorded: there is no database yet.")
	expect(t, !fileExists(missing) && !fileExists(filepath.Dir(missing)), "the database was created")
}

func TestTrailHookIsSilentAndAlwaysSucceeds(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "absent", "troy.db")
	for _, stdin := range []string{"", "not json", `{"hook_event_name":"SessionEnd","cwd":"/Users/me/dev/shop","session_id":"x","transcript_path":"/nowhere/t.jsonl"}`} {
		result := troyWith(t, stdin, "--db", missing, "trail", "--quiet")
		expect(t, result.status == 0 && result.stdout == "" && result.stderr == "", "%q: %+v", stdin, result)
	}
	said := troyWith(t, `{"hook_event_name":"PreCompact"}`, "--db", missing, "trail")
	expect(t, said.status == 0 && said.stdout == "Nothing recorded: there is no database yet.\n", "%+v", said)
	expect(t, !fileExists(missing), "the database was created")
}
