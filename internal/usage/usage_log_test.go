package usage

import (
	"errors"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sjk0503/troy/internal/sqlitedb"
)

// lockHolder is a connection that holds the log's write lock, the way a person running sqlite3 would.
type lockHolder struct{ db *sqlitedb.DB }

func holdLock(t *testing.T, path string) *lockHolder {
	t.Helper()
	db, err := sqlitedb.Open(path, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Execute("PRAGMA busy_timeout = 2000"); err != nil {
		t.Fatal(err)
	}
	if err := db.Execute("BEGIN IMMEDIATE"); err != nil {
		t.Fatal(err)
	}
	return &lockHolder{db: db}
}

func (h *lockHolder) release(t *testing.T) {
	t.Helper()
	if err := h.db.Execute("COMMIT"); err != nil {
		t.Fatal(err)
	}
	_ = h.db.Close()
}

func usageEvent(event string) Event { return usageEventWith(event, "s1", "mcp", "{}") }

func usageEventWith(event, session, source, detail string) Event {
	e := NewEvent(session, "1@2", "tester/1", "test", source, event)
	e.Detail = detail
	return e
}

func allRows(t *testing.T, path string) []Logged {
	t.Helper()
	rows, err := Read(path, time.Unix(0, 0))
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func eventNames(rows []Logged) []string {
	names := []string{}
	for _, row := range rows {
		names = append(names, row.Event.Event)
	}
	return names
}

func noEnv(string) string { return "" }

// tempFolder is a folder that does not exist yet (Swift TempDir), inside the test's temp dir.
func tempFolder(t *testing.T) string { return filepath.Join(t.TempDir(), "troy-tests") }

func logIn(t *testing.T) (folder, path string) {
	folder = tempFolder(t)
	return folder, filepath.Join(folder, "troy-usage.db")
}

// closeAll closes the logs when the test ends, so Windows can remove the temp dir.
func closeAll(t *testing.T, logs ...*Log) {
	t.Cleanup(func() {
		for _, log := range logs {
			if log != nil {
				log.Close()
			}
		}
	})
}

func usageErrorKind(err error) ErrorKind {
	var usageErr *Error
	if errors.As(err, &usageErr) {
		return usageErr.Kind
	}
	return 0
}

func TestPathSitsNextToTheDatabase(t *testing.T) {
	cases := map[string]string{
		"/a/troy.db":                   "/a/troy-usage.db",
		"/a/Other.DB":                  "/a/Other-usage.db",
		"/a/data":                      "/a/data-usage.db",
		`C:\Users\me\dev\shop\troy.db`: `C:\Users\me\dev\shop\troy-usage.db`,
	}
	for database, want := range cases {
		if got := PathForDatabase(database); got != want {
			t.Errorf("PathForDatabase(%q) = %q, want %q", database, got, want)
		}
	}
	if ForDatabase(":memory:", noEnv, true) != nil {
		t.Error("an in-memory database has a log")
	}
	if ForDatabase("", noEnv, true) != nil {
		t.Error("an empty path has a log")
	}
	if home := homeDir(); home != "" {
		if got, want := PathForDatabase("~/troy.db"), filepath.Join(home, "troy-usage.db"); got != want {
			t.Errorf("PathForDatabase(~/troy.db) = %q, want %q", got, want)
		}
	}
}

func TestRecordsAndReadsBack(t *testing.T) {
	folder := tempFolder(t)
	database := filepath.Join(folder, "troy.db")
	log := ForDatabase(database, noEnv, true)
	if log == nil {
		t.Fatal("no log")
	}
	closeAll(t, log)
	event := usageEventWith("troy_save", "s1", "mcp", `{"id":4}`)
	project := int64(3)
	event.ProjectID = &project
	event.OK = false
	event.RequestChars, event.RequestBytes, event.ResponseChars, event.ResponseBytes, event.Micros = 10, 12, 20, 30, 1234
	log.Record(event)
	log.Record(usageEvent("tools/list"))
	rows := allRows(t, log.Path())
	if len(rows) != 2 || !rows[0].Event.Equal(event) || !rows[1].Event.Equal(usageEvent("tools/list")) {
		t.Fatalf("rows = %+v", rows)
	}
	if age := time.Since(rows[0].Time()); age < -time.Minute || age > time.Minute {
		t.Errorf("row time is %v away", age)
	}
	// The file is the log's own, not a Troy database, and the database itself was not made.
	if _, err := os.Stat(database); !os.IsNotExist(err) {
		t.Error("the database file was made")
	}
	db, err := sqlitedb.Open(log.Path(), false)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if id, _ := db.Int("PRAGMA application_id"); id != 0x54525955 {
		t.Errorf("application_id = %#x", id)
	}
	if v, _ := db.Int("PRAGMA user_version"); v != 1 {
		t.Errorf("user_version = %d", v)
	}
	mode, _, err := sqlitedb.First(db, "PRAGMA journal_mode", nil, func(r *sqlitedb.Row) string { return r.Text() })
	if err != nil || mode != "wal" {
		t.Errorf("journal_mode = %q, %v", mode, err)
	}
	// The schema as the Swift version writes it, byte for byte.
	tables, err := sqlitedb.Collect(db, "SELECT sql FROM sqlite_master ORDER BY name", nil, func(r *sqlitedb.Row) string { return r.Text() })
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"CREATE TABLE sqlite_sequence(name,seq)",
		strings.TrimSuffix(strings.SplitN(schema, ";\n", 2)[0], ";"),
		"CREATE INDEX usage_at ON usage(at)",
	}
	if !reflect.DeepEqual(tables, want) {
		t.Errorf("sqlite_master = %q", tables)
	}
}

func TestOffInTheEnvironment(t *testing.T) {
	env := func(value string) func(string) string {
		return func(name string) string {
			if name == "TROY_USAGE" {
				return value
			}
			return ""
		}
	}
	if ForDatabase("/x/troy.db", env("off"), true) != nil {
		t.Error("off")
	}
	if ForDatabase("/x/troy.db", env("OFF"), true) != nil {
		t.Error("OFF")
	}
	if ForDatabase("/x/troy.db", env("on"), true) == nil {
		t.Error("on")
	}
}

func TestWithoutCreateFolderNothingIsCreated(t *testing.T) {
	folder := tempFolder(t)
	database := filepath.Join(folder, "deeper", "troy.db")
	log := ForDatabase(database, noEnv, false)
	if log == nil {
		t.Fatal("no log")
	}
	closeAll(t, log)
	if other := ForDatabase(database, noEnv, false); other != nil {
		other.Record(HookEvent(nil, "none", "", 5))
	}
	log.Record(usageEventWith("context", "s1", "hook", "{}"))
	if log.IsOn() {
		t.Error("the log is on")
	}
	if _, err := os.Stat(folder); !os.IsNotExist(err) {
		t.Error("a folder was created")
	}
}

func TestAForeignFileIsLeftAlone(t *testing.T) {
	folder := tempFolder(t)
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(folder, "troy-usage.db")
	// A Troy database where the log should be ('TROY' and a project, made by hand: the core is
	// not imported here).
	store, err := sqlitedb.Open(path, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Execute("PRAGMA application_id = 1414680409; CREATE TABLE projects (id INTEGER PRIMARY KEY, name TEXT); INSERT INTO projects (name) VALUES ('kept'); PRAGMA user_version = 7"); err != nil {
		t.Fatal(err)
	}
	_ = store.Close()
	log := New(path, true, 0)
	closeAll(t, log)
	log.Record(usageEvent("initialize"))
	if log.IsOn() {
		t.Error("the log is on in a Troy database")
	}
	reopened, err := sqlitedb.Open(path, false)
	if err != nil {
		t.Fatal(err)
	}
	names, _ := sqlitedb.Collect(reopened, "SELECT name FROM projects", nil, func(r *sqlitedb.Row) string { return r.Text() })
	if !reflect.DeepEqual(names, []string{"kept"}) {
		t.Errorf("projects = %v", names)
	}
	if n, _ := reopened.Int("SELECT count(*) FROM sqlite_master WHERE name = 'usage'"); n != 0 {
		t.Error("a usage table was added")
	}
	if id, _ := reopened.Int("PRAGMA application_id"); id != 1414680409 {
		t.Errorf("application_id changed to %d", id)
	}
	_ = reopened.Close()
	_, err = Read(path, time.Unix(0, 0))
	if usageErrorKind(err) != KindDatabase {
		t.Errorf("Read = %v", err)
	} else if want := path + " is not a Troy usage log. Move it away and Troy starts a new one."; err.Error() != want {
		t.Errorf("message = %q", err.Error())
	}

	// Some other SQLite file without an application id.
	other := filepath.Join(folder, "other.db")
	plain, err := sqlitedb.Open(other, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := plain.Execute("CREATE TABLE notes (x TEXT); INSERT INTO notes VALUES ('mine')"); err != nil {
		t.Fatal(err)
	}
	_ = plain.Close()
	second := New(other, true, 0)
	closeAll(t, second)
	second.Record(usageEvent("initialize"))
	if second.IsOn() {
		t.Error("the log is on in another SQLite file")
	}
	check, err := sqlitedb.Open(other, false)
	if err != nil {
		t.Fatal(err)
	}
	defer check.Close()
	if n, _ := check.Int("SELECT count(*) FROM sqlite_master"); n != 1 {
		t.Errorf("sqlite_master has %d entries", n)
	}
}

func TestANewerLogFormatIsLeftAlone(t *testing.T) {
	_, path := logIn(t)
	first := New(path, true, 0)
	first.Record(usageEvent("initialize"))
	first.Close()
	db, err := sqlitedb.Open(path, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Execute("PRAGMA user_version = 2"); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	log := New(path, true, 0)
	closeAll(t, log)
	log.Record(usageEvent("tools/list"))
	if log.IsOn() {
		t.Error("the log is on")
	}
	_, err = Read(path, time.Unix(0, 0))
	want := path + " was written by a newer version of Troy (log format 2; this build reads 1). Update Troy to read it."
	if usageErrorKind(err) != KindDatabase || err.Error() != want {
		t.Errorf("Read = %v", err)
	}
}

func TestOldRowsArePrunedWhenAServerOpensTheLog(t *testing.T) {
	folder := tempFolder(t)
	database := filepath.Join(folder, "troy.db")
	path := PathForDatabase(database)
	writer := New(path, true, 0)
	now := time.Now().UnixMilli()
	writer.RecordAt(usageEvent("old"), now-91*86_400_000)
	writer.RecordAt(usageEvent("recent"), now-89*86_400_000)
	writer.Close()
	// The hook does not prune.
	if hook := ForDatabase(database, noEnv, false); hook != nil {
		hook.Record(usageEventWith("context", "s1", "hook", "{}"))
		hook.Close()
	}
	if got := eventNames(allRows(t, path)); !reflect.DeepEqual(got, []string{"old", "recent", "context"}) {
		t.Errorf("after the hook: %v", got)
	}
	server := ForDatabase(database, noEnv, true)
	server.Record(usageEvent("initialize"))
	server.Close()
	if got := eventNames(allRows(t, path)); !reflect.DeepEqual(got, []string{"recent", "context", "initialize"}) {
		t.Errorf("after the server: %v", got)
	}
}

func TestManyThreadsOpeningANewLogAllWrite(t *testing.T) {
	_, path := logIn(t)
	logs := make([]*Log, 8)
	for index := range logs {
		logs[index] = New(path, true, 0)
	}
	var group sync.WaitGroup
	for index, log := range logs {
		group.Go(func() {
			for row := range 25 {
				log.Record(usageEventWith(fmt.Sprintf("e%d", row), fmt.Sprintf("t%d", index), "mcp", "{}"))
			}
		})
	}
	group.Wait()
	for _, log := range logs {
		log.Close()
	}
	for index, log := range logs {
		if !log.IsOn() {
			t.Errorf("log %d is off", index)
		}
	}
	rows := allRows(t, path)
	if len(rows) != 200 {
		t.Fatalf("%d rows", len(rows))
	}
	for index := range 8 {
		var got, want []string
		for _, row := range rows {
			if row.Event.Session == fmt.Sprintf("t%d", index) {
				got = append(got, row.Event.Event)
			}
		}
		for row := range 25 {
			want = append(want, fmt.Sprintf("e%d", row))
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("session t%d: %v", index, got)
		}
	}
}

func TestALockedLogQueuesRowsAndWritesThemInOrderLater(t *testing.T) {
	_, path := logIn(t)
	log := New(path, true, 0)
	closeAll(t, log)
	log.Record(usageEvent("first"))
	holder := holdLock(t, path)
	start := time.Now()
	for index := 1; index <= 5; index++ {
		log.Record(usageEvent(fmt.Sprintf("queued%d", index)))
	}
	// A call never waits for the log: a few milliseconds each, then the row is queued.
	if waited := time.Since(start); waited >= 150*time.Millisecond {
		t.Errorf("five calls on a locked log took %v", waited)
	}
	if !log.IsOn() {
		t.Error("the log is off")
	}
	if n := log.queued(); n != 5 {
		t.Errorf("queued = %d", n)
	}
	holder.release(t)
	log.Record(usageEvent("after"))
	if n := log.queued(); n != 0 {
		t.Errorf("queued after = %d", n)
	}
	want := []string{"first", "queued1", "queued2", "queued3", "queued4", "queued5", "after"}
	if got := eventNames(allRows(t, path)); !reflect.DeepEqual(got, want) {
		t.Errorf("rows = %v", got)
	}
}

// TestRecordOnALockedLogReturnsWithinItsBound checks the bounded wait on the pure-Go driver: a
// second connection holds the write lock, and each Record must give up after about
// callTimeoutMillis, never waiting for SQLite's own busy handler.
func TestRecordOnALockedLogReturnsWithinItsBound(t *testing.T) {
	_, path := logIn(t)
	log := New(path, true, 0)
	closeAll(t, log)
	log.Record(usageEvent("first"))
	holder := holdLock(t, path)
	defer holder.release(t)
	slowest := time.Duration(0)
	for index := range 20 {
		start := time.Now()
		log.Record(usageEvent(fmt.Sprintf("q%d", index)))
		slowest = max(slowest, time.Since(start))
	}
	// 5 ms of budget plus one sleep that may overshoot; generous for slow CI machines.
	if slowest > 60*time.Millisecond {
		t.Errorf("the slowest Record on a locked log took %v", slowest)
	}
	if n := log.queued(); n != 20 {
		t.Errorf("queued = %d", n)
	}
}

func TestAFullQueueDropsTheOldestAndSaysHowMany(t *testing.T) {
	_, path := logIn(t)
	log := New(path, true, 0)
	closeAll(t, log)
	log.queueLimit = 3
	log.Record(usageEvent("first"))
	holder := holdLock(t, path)
	for index := 1; index <= 6; index++ {
		log.Record(usageEventWith(fmt.Sprintf("q%d", index), "s1", "mcp", fmt.Sprintf(`{"id":%d}`, index)))
	}
	if n := log.queued(); n != 3 {
		t.Errorf("queued = %d", n)
	}
	holder.release(t)
	log.Record(usageEvent("after"))
	rows := allRows(t, path)
	// The newest row counts against the limit too, so "after" pushed q4 out as well;
	// the first row that got through says how many went.
	if got := eventNames(rows); !reflect.DeepEqual(got, []string{"first", "q5", "q6", "after"}) {
		t.Fatalf("rows = %v", got)
	}
	if rows[1].Event.Detail != `{"dropped":4,"id":5}` {
		t.Errorf("detail = %s", rows[1].Event.Detail)
	}
	if rows[2].Event.Detail != `{"id":6}` {
		t.Errorf("detail = %s", rows[2].Event.Detail)
	}
}

func TestOnlyLabelsReachTheAgentAndClientColumns(t *testing.T) {
	cases := map[string]string{
		"claude-code/a3f":         "claude-code/a3f",
		"Claude Code":             "Claude Code",
		"codex_cli.v2":            "codex_cli.v2",
		"클로드/1":                   "클로드/1",
		"":                        "",
		"/Users/me/dev/secret":    "other",
		"a/b/c":                   "other",
		"name/":                   "other",
		"/tag":                    "other",
		"x:y":                     "other",
		"~/dev":                   "other",
		`C:\dev`:                  "other",
		strings.Repeat("a", 65):   "other",
		strings.Repeat("a", 64):   strings.Repeat("a", 64),
		"cafe\u0301":              "cafe\u0301", // a combining mark belongs to its letter
		"\u0301x":                 "other",      // but does not stand alone
		"\u1100\u1161\u11a8/1":    "\u1100\u1161\u11a8/1",
		"agent\u200dx":            "agent\u200dx",
		strings.Repeat("가", 64):   strings.Repeat("가", 64),
		strings.Repeat("가", 65):   "other",
		"tab\there":               "other",
		"emoji\U0001F600":         "other",
		"\u0661\u0662 arabic-num": "\u0661\u0662 arabic-num",
	}
	for value, want := range cases {
		if got := label(value); got != want {
			t.Errorf("label(%q) = %q, want %q", value, got, want)
		}
	}

	_, path := logIn(t)
	log := New(path, true, 0)
	closeAll(t, log)
	log.Record(NewEvent("s", "", "/Users/me/dev/secret", `C:\dev`, "mcp", "x"))
	rows := allRows(t, path)
	if len(rows) != 1 || rows[0].Event.Agent != "other" || rows[0].Event.Client != "other" {
		t.Errorf("rows = %+v", rows)
	}
}

func TestSessionsRunningBeforeThePeriod(t *testing.T) {
	_, path := logIn(t)
	log := New(path, true, 0)
	closeAll(t, log)
	now := time.Now().UnixMilli()
	log.RecordAt(usageEventWith("initialize", "early", "mcp", "{}"), now-9*86_400_000)
	log.RecordAt(usageEventWith("troy_save", "early", "mcp", "{}"), now-1000)
	log.RecordAt(usageEventWith("initialize", "gone", "mcp", "{}"), now-9*86_400_000)
	log.RecordAt(usageEventWith("initialize", "new", "mcp", "{}"), now-1000)
	got, err := SessionsRunningBefore(time.Now().Add(-7*24*time.Hour), path)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, map[string]bool{"early": true}) {
		t.Errorf("sessions = %v", got)
	}
}

func TestDroppedIsAddedToAnEmptyDetail(t *testing.T) {
	cases := map[string]string{
		"{}":           `{"dropped":2}`,
		`{"a":1}`:      `{"dropped":2,"a":1}`,
		"junk":         `{"dropped":2}`,
		" { } ":        `{"dropped":2}`,
		"\t{ \"a\":1}": `{"dropped":2,"a":1}`,
	}
	for detail, want := range cases {
		if got := addingDropped(2, detail); got != want {
			t.Errorf("addingDropped(2, %q) = %q, want %q", detail, got, want)
		}
	}
}

func TestCloseWritesWhatIsQueued(t *testing.T) {
	_, path := logIn(t)
	log := New(path, true, 0)
	closeAll(t, log)
	log.Record(usageEvent("first"))
	holder := holdLock(t, path)
	log.Record(usageEvent("queued"))
	if n := log.queued(); n != 1 {
		t.Errorf("queued = %d", n)
	}
	// Nothing else is recorded after the lock goes: only close can write the queued row.
	holder.release(t)
	if n := log.queued(); n != 1 {
		t.Errorf("queued after release = %d", n)
	}
	log.Close()
	if n := log.queued(); n != 0 {
		t.Errorf("queued after close = %d", n)
	}
	if got := eventNames(allRows(t, path)); !reflect.DeepEqual(got, []string{"first", "queued"}) {
		t.Errorf("rows = %v", got)
	}
}

func TestCloseOnAStillLockedLogGivesUpWithinASecond(t *testing.T) {
	_, path := logIn(t)
	log := New(path, true, 0)
	log.Record(usageEvent("first"))
	holder := holdLock(t, path)
	log.Record(usageEvent("lost"))
	start := time.Now()
	log.Close()
	waited := time.Since(start)
	if waited >= 1600*time.Millisecond {
		t.Errorf("close took %v", waited)
	}
	if waited < 900*time.Millisecond {
		t.Errorf("close gave up after %v, before its second", waited)
	}
	holder.release(t)
	if got := eventNames(allRows(t, path)); !reflect.DeepEqual(got, []string{"first"}) {
		t.Errorf("rows = %v", got)
	}
}

func TestAHookRunWritesWhenFreeAndGivesUpQuietlyWhenLocked(t *testing.T) {
	folder := tempFolder(t)
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	database := filepath.Join(folder, "troy.db")
	project := int64(7)
	hook := HookEvent(&project, "project", "Project #7 \"x\"\n", 900)
	// What the hook does: one row, then close, which is where a one-shot process may wait.
	runHook := func() {
		if log := ForDatabase(database, noEnv, false); log != nil {
			log.Record(hook)
			log.Close()
		}
	}
	runHook()
	path := PathForDatabase(database)
	rows := allRows(t, path)
	if len(rows) != 1 {
		t.Fatalf("%d rows", len(rows))
	}
	row := rows[0].Event
	if row.Source != "hook" || row.Event != "context" || row.Agent != "troy-cli" || row.Detail != `{"state":"project"}` ||
		row.ProjectID == nil || *row.ProjectID != 7 || row.ResponseChars != 15 || row.ResponseBytes != 15 || row.Micros != 900 ||
		len(row.Session) != 16 {
		t.Errorf("row = %+v", row)
	}

	holder := holdLock(t, path)
	start := time.Now()
	runHook()
	if waited := time.Since(start); waited >= 1600*time.Millisecond {
		t.Errorf("a hook on a locked log took %v", waited)
	}
	holder.release(t)
	if n := len(allRows(t, path)); n != 1 {
		t.Errorf("%d rows", n)
	}
}

func TestReadingNeverCreatesTheLog(t *testing.T) {
	folder, path := logIn(t)
	_, err := Read(path, time.Now())
	if usageErrorKind(err) != KindNotFound || err.Error() != "There is no usage log at "+path+" yet." {
		t.Errorf("Read = %v", err)
	}
	_, err = SessionsRunningBefore(time.Now(), path)
	if usageErrorKind(err) != KindNotFound {
		t.Errorf("SessionsRunningBefore = %v", err)
	}
	if Exists(path) {
		t.Error("Exists")
	}
	if _, err := os.Stat(folder); !os.IsNotExist(err) {
		t.Error("a folder was created")
	}
}

func TestAnEmptyFileReadsAsNoRows(t *testing.T) {
	folder, path := logIn(t)
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	rows, err := Read(path, time.Unix(0, 0))
	if err != nil || rows == nil || len(rows) != 0 {
		t.Errorf("Read = %v, %v", rows, err)
	}
}

func TestNewSessionIDIsSixteenHexDigits(t *testing.T) {
	seen := map[string]bool{}
	for range 100 {
		id := NewSessionID()
		if len(id) != 16 || strings.Trim(id, "0123456789abcdef") != "" {
			t.Fatalf("session id %q", id)
		}
		seen[id] = true
	}
	if len(seen) < 99 {
		t.Errorf("only %d different ids", len(seen))
	}
}

// "~" stands for the same home folder internal/core uses for the database: $HOME, and the
// account's home folder when $HOME is not set. Without $HOME the log must not end up in a
// folder named "~" in the working directory.
func TestTildeDoesNotDependOnHOMEAlone(t *testing.T) {
	account, err := user.Current()
	if err != nil || account.HomeDir == "" || runtime.GOOS == "windows" {
		t.Skip("no account home here, or the home folder is not $HOME on this system")
	}
	t.Setenv("HOME", "")
	os.Unsetenv("HOME")
	t.Chdir(t.TempDir())
	if got, want := PathForDatabase("~/data/troy.db"), filepath.Join(account.HomeDir, "data", "troy-usage.db"); got != want {
		t.Errorf("PathForDatabase(~/data/troy.db) = %q, want %q", got, want)
	}
}

// When no home folder is known at all, a path that still starts with "~" is not opened.
func TestNoHomeFolderMeansNoLogUnderATildeFolder(t *testing.T) {
	saved := homeOverride
	homeOverride = func() string { return "" }
	t.Cleanup(func() { homeOverride = saved })
	t.Chdir(t.TempDir())
	if got := PathForDatabase("~/data/troy.db"); got != "~/data/troy-usage.db" {
		t.Errorf("PathForDatabase(~/data/troy.db) = %q", got)
	}
	log := ForDatabase("~/data/troy.db", noEnv, true)
	log.Record(NewEvent("s", "", "a", "c", "mcp", "initialize"))
	log.Close()
	if log.IsOn() {
		t.Error("the log is on")
	}
	if _, err := os.Stat("~"); err == nil {
		t.Error(`the log made a folder named "~" in the working directory`)
	}
}

// Swift takes the folder of a bare file name to be "" (deletingLastPathComponent), which
// neither exists nor can be made, so such a log is off whether it may create its folder or not.
func TestANameWithoutAFolderGetsNoLog(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, createFolder := range []bool{false, true} {
		log := New("troy-usage.db", createFolder, 0)
		log.Record(NewEvent("s", "", "troy-cli", "", "hook", "context"))
		log.Close()
		if log.IsOn() || Exists("troy-usage.db") {
			t.Errorf("createFolder %v: the log is on (%v) and its file exists (%v)", createFolder, log.IsOn(), Exists("troy-usage.db"))
		}
	}
	// A relative path with a folder part still works, as in Swift ("./x" has the folder ".").
	log := New(filepath.Join(".", "sub", "troy-usage.db"), true, 0)
	log.Record(NewEvent("s", "", "troy-cli", "", "hook", "context"))
	log.Close()
	if !Exists(filepath.Join("sub", "troy-usage.db")) {
		t.Error("a relative path with a folder got no log")
	}
}

// The log of a database is found from the database's place, so a database named without a
// folder has its log next to it in the working directory.
func TestTheLogOfADatabaseNamedWithoutAFolderIsNextToIt(t *testing.T) {
	folder := t.TempDir()
	t.Chdir(folder)
	log := ForDatabase("troy.db", noEnv, true)
	if log == nil {
		t.Fatal("no log for a database named without a folder")
	}
	log.Record(NewEvent("s", "", "troy-mcp", "", "tool", "troy_context"))
	log.Close()
	if !log.IsOn() || !Exists(filepath.Join(folder, "troy-usage.db")) {
		t.Errorf("the log is on: %v; its file exists: %v", log.IsOn(), Exists(filepath.Join(folder, "troy-usage.db")))
	}
	if !filepath.IsAbs(log.Path()) {
		t.Errorf("the log's path is %q, want an absolute one", log.Path())
	}
}

// A row waiting in the queue is a copy of the call: a later change through the caller's
// ProjectID pointer does not reach it (Swift queues a value).
func TestAQueuedRowIsASnapshotOfTheCall(t *testing.T) {
	_, path := logIn(t)
	log := New(path, true, 0)
	closeAll(t, log)
	log.Record(usageEvent("first"))
	holder := holdLock(t, path)

	current := int64(7)
	event := usageEvent("troy_save")
	event.ProjectID = &current
	log.Record(event) // the file is locked: the row waits in memory
	if log.queued() != 1 {
		t.Fatalf("queued = %d", log.queued())
	}
	current = 8 // changed before the log is free again

	holder.release(t)
	log.Record(usageEvent("after"))
	rows := allRows(t, path)
	if len(rows) != 3 {
		t.Fatalf("%d rows", len(rows))
	}
	if got := rows[1].Event.ProjectID; got == nil {
		t.Error("the queued troy_save row was written without a project, recorded with 7")
	} else if *got != 7 {
		t.Errorf("the queued troy_save row was written with project %d, recorded with 7", *got)
	}
}
