package cli

import (
	"fmt"
	"path/filepath"
	"testing"

	"github.com/sjk0503/troy/internal/core"
)

// Tests for the findings of the review of the command line port.

// The session-start hook only reads: it ended with `PRAGMA optimize`, which wrote statistics
// to the database (and waited for the write lock behind a writing agent). The Swift command
// line let go of the connection without it.
func TestPortReviewTheHookOnlyReadsTheDatabase(t *testing.T) {
	folder := workFolder(t)
	repo := repository(t, filepath.Join(folder, "shop"))
	database := filepath.Join(folder, "troy.db")
	server, err := core.Open(database, core.Options{Agent: "claude-code/a1b"}) // a session still running
	check(t, err)
	defer server.Close()
	project, err := server.CreateProject("Shop", "", []string{repo})
	check(t, err)
	for number := 1; number <= 12; number++ {
		_, err := server.Create(core.RecordDraft{ProjectID: project.ID, Kind: core.KindTask, Title: fmt.Sprintf("Task number %d", number)})
		check(t, err)
	}
	before, err := server.DataVersion()
	check(t, err)
	output := hookText(database, "", nil, map[string]string{}, repo, folder, hookPayload{})
	expect(t, output.state == "project" && output.text != "", "the hook printed the state")
	after, err := server.DataVersion()
	check(t, err)
	if after != before {
		t.Errorf("the hook committed a write to the database: data_version seen by the running server went from %d to %d", before, after)
	}
	// The same for the commands that only read.
	for _, arguments := range [][]string{
		{"context", "--project", "1"}, {"search", "Task", "--project", "1"}, {"read", "1"},
		{"projects"}, {"export", "--project", "1"}, {"doctor"}, {"now"},
	} {
		succeeded(t, troy(t, append([]string{"--db", database}, arguments...)...))
		now, err := server.DataVersion()
		check(t, err)
		if now != before {
			t.Errorf("troy %v wrote to the database: data_version went from %d to %d", arguments, before, now)
			before = now
		}
	}
}
