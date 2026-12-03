package core

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/sjk0503/troy/internal/sqlitedb"
)

// Helpers shared by the tests (Tests/TroyCoreTests/Support.swift and Support+Seed.swift).

// tempDir is a database file in a temporary folder that disappears with the test.
type tempDir struct {
	t      *testing.T
	folder string
}

func newTempDir(t *testing.T) *tempDir {
	t.Helper()
	// The folder as the file system spells it, so paths made from it compare equal to what
	// the store reports (on macOS the temporary folder is reached through a symlink).
	return &tempDir{t: t, folder: canonicalFolder(t.TempDir())}
}

func (d *tempDir) file() string { return filepath.Join(d.folder, "troy.db") }

func (d *tempDir) path(name string) string { return filepath.Join(d.folder, name) }

// store opens a store on the folder's database. It is closed when the test ends.
func (d *tempDir) store(agent string) *Store {
	d.t.Helper()
	return openStore(d.t, d.file(), Options{Agent: agent})
}

func (d *tempDir) plainStore(agent string) *Store {
	d.t.Helper()
	return openStore(d.t, d.file(), Options{Agent: agent, NoSearchIndex: true})
}

// names lists what is in a folder, sorted.
func names(t *testing.T, folder string) []string {
	t.Helper()
	entries, err := os.ReadDir(folder)
	if err != nil {
		t.Fatal(err)
	}
	list := make([]string, len(entries))
	for index, entry := range entries {
		list[index] = entry.Name()
	}
	sort.Strings(list)
	return list
}

func openStore(t *testing.T, path string, options Options) *Store {
	t.Helper()
	store, err := Open(path, options)
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	t.Cleanup(func() { store.Close() })
	return store
}

func memoryStore(t *testing.T, agent string) *Store {
	t.Helper()
	return openStore(t, ":memory:", Options{Agent: agent})
}

// must stops the test when err is not nil and returns the value otherwise.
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

// expect reports a failed expectation with what was being checked.
func expect(t *testing.T, condition bool, format string, args ...any) {
	t.Helper()
	if !condition {
		t.Errorf(format, args...)
	}
}

// wantKind checks that err is a Troy error of the given kind and returns its message.
func wantKind(t *testing.T, err error, kind ErrorKind) string {
	t.Helper()
	if err == nil {
		t.Errorf("expected a %v error, got none", kind)
		return ""
	}
	if KindOf(err) != kind {
		t.Errorf("expected a %v error, got %v: %v", kind, KindOf(err), err)
	}
	if _, ok := err.(*Error); !ok {
		t.Errorf("the error is a %T, not an *Error", err)
	}
	return err.Error()
}

// sql runs SQL straight on the connection (tests only).
func (s *Store) sql(statement string) error {
	return s.read(func(db *sqlitedb.DB) error { return db.Execute(statement) })
}

func (s *Store) count(statement string) (int, error) {
	return readValue(s, func(db *sqlitedb.DB) (int, error) {
		value, err := db.Int(statement)
		return int(value), err
	})
}

func runSQL(t *testing.T, store *Store, statement string) {
	t.Helper()
	if err := store.sql(statement); err != nil {
		t.Fatalf("%s: %v", statement, err)
	}
}

func countSQL(t *testing.T, store *Store, statement string) int {
	t.Helper()
	value, err := store.count(statement)
	if err != nil {
		t.Fatalf("%s: %v", statement, err)
	}
	return value
}

func makeProject(t *testing.T, store *Store, name string, paths ...string) Project {
	t.Helper()
	if name == "" {
		name = "demo"
	}
	project, err := store.CreateProject(name, "", paths)
	if err != nil {
		t.Fatalf("create project %s: %v", name, err)
	}
	return project
}

// add saves one record. The optional draft carries everything but the project and the title;
// a draft without a kind is a task.
func add(t *testing.T, store *Store, project Project, title string, more ...RecordDraft) Record {
	t.Helper()
	var draft RecordDraft
	if len(more) > 0 {
		draft = more[0]
	}
	draft.ProjectID = project.ID
	draft.Title = title
	if draft.Kind == "" {
		draft.Kind = KindTask
	}
	saved, err := store.Create(draft)
	if err != nil {
		t.Fatalf("add %q: %v", title, err)
	}
	return saved.Record
}

func update(t *testing.T, store *Store, id int64, patch RecordPatch) UpdateResult {
	t.Helper()
	result, err := store.Update(id, patch)
	if err != nil {
		t.Fatalf("update #%d: %v", id, err)
	}
	return result
}

func link(t *testing.T, store *Store, from, to int64, relation Relation, note ...string) RecordLink {
	t.Helper()
	made, err := store.Link(from, to, relation, strings.Join(note, ""))
	if err != nil {
		t.Fatalf("link #%d %s #%d: %v", from, relation, to, err)
	}
	return made
}

func ids[T any](items []T, id func(T) int64) []int64 {
	list := make([]int64, len(items))
	for index, item := range items {
		list[index] = id(item)
	}
	return list
}

func summaryIDs(records []RecordSummary) []int64 {
	return ids(records, func(record RecordSummary) int64 { return record.ID })
}

func hitIDs(hits []SearchHit) []int64 {
	return ids(hits, func(hit SearchHit) int64 { return hit.Record.ID })
}

func sameIDs(a, b []int64) bool {
	if len(a) != len(b) {
		return false
	}
	for index := range a {
		if a[index] != b[index] {
			return false
		}
	}
	return true
}

func idSet(list []int64) map[int64]bool {
	set := make(map[int64]bool, len(list))
	for _, id := range list {
		set[id] = true
	}
	return set
}

func sameIDSet(a, b []int64) bool {
	left, right := idSet(a), idSet(b)
	if len(left) != len(right) {
		return false
	}
	for id := range left {
		if !right[id] {
			return false
		}
	}
	return true
}

func sameStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for index := range a {
		if a[index] != b[index] {
			return false
		}
	}
	return true
}

// osPath is a made-up absolute folder of the Swift tests in the spelling of this system:
// "/work/a" stays as it is, and is `C:\work\a` on Windows.
func osPath(path string) string {
	if runtime.GOOS != "windows" {
		return path
	}
	return "C:" + strings.ReplaceAll(path, "/", `\`)
}

// seed inserts count varied records straight through SQL in one transaction (for size tests).
func (s *Store) seed(project Project, count int) error {
	words := []string{"scheduler", "retry", "token", "limit", "export", "graph", "layout", "store", "search", "index", "claim", "agent",
		"link", "cycle", "overview", "advisory", "migration", "schema", "trigger", "version", "panel", "window", "hotkey",
		"settings", "cache", "backup", "toss", "payment", "auth", "session", "server", "client", "protocol", "stream"}
	state := uint64(0x9E37_79B9_7F4A_7C15)
	next := func(bound int) int {
		state = state*6_364_136_223_846_793_005 + 1_442_695_040_888_963_407
		return int((state >> 33) % uint64(bound))
	}
	pick := func(count int) string {
		picked := make([]string, count)
		for index := range picked {
			picked[index] = words[next(len(words))]
		}
		return strings.Join(picked, " ")
	}
	kinds := []string{"task", "task", "task", "decision", "note", "result"}
	statuses := []string{"open", "open", "done", "doing", "dropped"}
	return s.read(func(db *sqlitedb.DB) error {
		return db.Transaction(func() error {
			now := time.Now().UnixMilli()
			for index := 0; index < count; index++ {
				title := pick(3 + next(4))
				body := pick(40 + next(60))
				kind := kinds[next(len(kinds))]
				status := statuses[next(len(statuses))]
				if kind != "task" && status == "doing" {
					status = "open"
				}
				tags := encodeStrings([]string{words[next(len(words))], words[next(len(words))]})
				var assignee, claimed any
				if status == "doing" {
					assignee, claimed = fmt.Sprintf("seed/%d", index%3), now
				}
				_, err := db.Run(
					"INSERT INTO records (project_id, kind, status, title, body, tags, paths, source, assignee, claimed_at, created_at, updated_at, updated_by)\n"+
						"VALUES (?, ?, ?, ?, ?, ?, '[]', 'seed', ?, ?, ?, ?, 'seed')",
					project.ID, kind, status, title, body, tags, assignee, claimed,
					now-int64(index)*1000, now-int64(index)*1000)
				if err != nil {
					return err
				}
			}
			return nil
		})
	})
}
