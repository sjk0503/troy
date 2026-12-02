package sqlitedb

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func open(t *testing.T, path string) *DB {
	t.Helper()
	db, err := Open(path, true)
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestMemoryDatabaseRunsStatementsAndReadsRows(t *testing.T) {
	db := open(t, ":memory:")
	must(t, db.Execute("CREATE TABLE notes (id INTEGER PRIMARY KEY AUTOINCREMENT, title TEXT NOT NULL, score REAL, owner TEXT); CREATE INDEX notes_title ON notes(title)"))

	changed, err := db.Run("INSERT INTO notes (title, score, owner) VALUES (?, ?, ?)", "first", 1.5, nil)
	must(t, err)
	if changed != 1 || db.Changes() != 1 || db.LastInsertRowID() != 1 {
		t.Fatalf("changed %d, changes %d, rowid %d", changed, db.Changes(), db.LastInsertRowID())
	}
	owner := "me"
	var missing *string
	var count *int64
	_, err = db.Run("INSERT INTO notes (title, score, owner) VALUES (?, ?, ?)", "second", 2, &owner)
	must(t, err)
	_, err = db.Run("INSERT INTO notes (title, score, owner) VALUES (?, ?, ?)", "third", count, missing)
	must(t, err)
	if db.LastInsertRowID() != 3 {
		t.Fatalf("rowid %d", db.LastInsertRowID())
	}
	changed, err = db.Run("UPDATE notes SET score = score + 1 WHERE score IS NOT NULL")
	must(t, err)
	if changed != 2 {
		t.Fatalf("changed %d", changed)
	}

	type note struct {
		id    int64
		title string
		score float64
		owner *string
	}
	notes, err := Collect(db, "SELECT id, title, score, owner FROM notes ORDER BY id", nil, func(row *Row) note {
		return note{row.Int(), row.Text(), row.Double(), row.OptText()}
	})
	must(t, err)
	if len(notes) != 3 || notes[0].title != "first" || notes[0].score != 2.5 || notes[0].owner != nil {
		t.Fatalf("%+v", notes)
	}
	if notes[1].owner == nil || *notes[1].owner != "me" || notes[1].score != 3 || notes[2].score != 0 {
		t.Fatalf("%+v", notes)
	}

	// The cursor moves with every call, and conversions follow SQLite's column functions.
	err = db.Query("SELECT 7, NULL, '42 apples', 2.9, 'text', NULL, 12, x'6869' FROM notes WHERE id = ?", []any{1}, func(row *Row) error {
		if row.Int() != 7 || row.OptInt() != nil || row.Int() != 42 || row.Int() != 2 {
			t.Error("integer columns")
		}
		if row.Text() != "text" || row.Text() != "" || row.Text() != "12" || row.Text() != "hi" {
			t.Error("text columns")
		}
		row.Rewind()
		row.Skip(2)
		if value := row.OptInt(); value == nil || *value != 42 {
			t.Error("skip and rewind")
		}
		// Past the last column reads as NULL.
		row.Skip(20)
		if row.Int() != 0 || row.OptText() != nil {
			t.Error("past the end")
		}
		return nil
	})
	must(t, err)

	value, err := db.Int("SELECT count(*) FROM notes")
	must(t, err)
	if value != 3 {
		t.Fatalf("count %d", value)
	}
	optional, err := db.OptInt("SELECT id FROM notes WHERE title = ?", "nothing")
	must(t, err)
	if optional != nil {
		t.Fatal("a missing row is nil")
	}
	optional, err = db.OptInt("SELECT score FROM notes WHERE title = ?", "third")
	must(t, err)
	if optional != nil {
		t.Fatal("a NULL value is nil")
	}
	if value, err = db.Int("SELECT score FROM notes WHERE title = ?", "third"); err != nil || value != 0 {
		t.Fatalf("Int of NULL: %d %v", value, err)
	}
	found, err := db.Exists("SELECT 1 FROM notes WHERE title = ?", "second")
	must(t, err)
	if !found {
		t.Fatal("exists")
	}
	found, err = db.Exists("SELECT 1 FROM notes WHERE title = ?", "nothing")
	must(t, err)
	if found {
		t.Fatal("exists not")
	}
	title, ok, err := First(db, "SELECT title FROM notes ORDER BY id DESC", nil, func(row *Row) string { return row.Text() })
	must(t, err)
	if !ok || title != "third" {
		t.Fatalf("first: %q %v", title, ok)
	}
	_, ok, err = First(db, "SELECT title FROM notes WHERE id > 99", nil, func(row *Row) string { return row.Text() })
	must(t, err)
	if ok {
		t.Fatal("first of nothing")
	}

	// The same placeholder used several times takes one value.
	value, err = db.Int("SELECT ?1 + ?1 + ?2", 20, 2)
	must(t, err)
	if value != 42 {
		t.Fatalf("numbered placeholders: %d", value)
	}
	// Named kinds are bound by their underlying type.
	type label string
	type size int32
	value, err = db.Int("SELECT length(?) + ?", label("four"), size(3))
	must(t, err)
	if value != 7 {
		t.Fatalf("named types: %d", value)
	}
	if _, err = db.Run("SELECT ?", struct{}{}); err == nil || !strings.Contains(err.Error(), "cannot be bound") {
		t.Fatalf("an unsupported value: %v", err)
	}
	if _, err = db.Run("SELECT ?, ?", 1); err == nil {
		t.Fatal("a missing value must fail")
	}
}

func TestQueryStopsAtTheErrorOfTheCallbackAndTheStatementCanRunAgain(t *testing.T) {
	db := open(t, ":memory:")
	must(t, db.Execute("CREATE TABLE t (a INTEGER); INSERT INTO t VALUES (1), (2), (3)"))
	stop := errors.New("enough")
	seen := 0
	err := db.Query("SELECT a FROM t ORDER BY a", nil, func(row *Row) error {
		seen++
		if row.Int() == 2 {
			return stop
		}
		return nil
	})
	if err != stop || seen != 2 {
		t.Fatalf("err %v after %d rows", err, seen)
	}
	func() {
		defer func() { recover() }()
		db.Query("SELECT a FROM t ORDER BY a", nil, func(row *Row) error { panic("in the middle of the rows") })
	}()
	all, err := Collect(db, "SELECT a FROM t ORDER BY a", nil, func(row *Row) int64 { return row.Int() })
	must(t, err)
	if len(all) != 3 || all[0] != 1 || all[2] != 3 {
		t.Fatalf("%v", all)
	}
}

func TestMessagesAreWhatSQLiteSays(t *testing.T) {
	db := open(t, ":memory:")
	must(t, db.Execute("CREATE TABLE t (a TEXT UNIQUE NOT NULL)"))
	if _, err := db.Run("INSERT INTO t VALUES (?)", "x"); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		run     func() error
		code    int
		message string
	}{
		{func() error { return db.Execute("SELEC 1") }, CodeError, `near "SELEC": syntax error`},
		{func() error { _, err := db.Run("INSERT INTO t VALUES (?)", "x"); return err }, CodeConstraint, "UNIQUE constraint failed: t.a"},
		{func() error { _, err := db.Run("INSERT INTO t VALUES (?)", nil); return err }, CodeConstraint, "NOT NULL constraint failed: t.a"},
		{func() error { _, err := db.Int("SELECT a FROM missing"); return err }, CodeError, "no such table: missing"},
		{func() error { return db.Execute("ROLLBACK") }, CodeError, "cannot rollback - no transaction is active"},
	}
	for _, c := range cases {
		err := c.run()
		var failure *Error
		if !errors.As(err, &failure) {
			t.Fatalf("want an *Error, got %T %v", err, err)
		}
		if failure.Code != c.code || failure.Message != c.message || failure.Error() != c.message {
			t.Errorf("got code %d %q, want code %d %q", failure.Code, failure.Message, c.code, c.message)
		}
		if db.LastFailureCode() != c.code {
			t.Errorf("last failure code %d, want %d", db.LastFailureCode(), c.code)
		}
		if db.LastFailureWasBusy() || IsBusy(err) {
			t.Errorf("%q is not a lock failure", c.message)
		}
	}
	// A statement that fails in the middle leaves the ones before it done.
	err := db.Execute("INSERT INTO t VALUES ('y'); INSERT INTO t VALUES ('y'); INSERT INTO t VALUES ('z')")
	if err == nil {
		t.Fatal("the second insert must fail")
	}
	if count, _ := db.Int("SELECT count(*) FROM t"); count != 2 {
		t.Fatalf("rows: %d", count)
	}
}

func TestPlainMessage(t *testing.T) {
	cases := []struct {
		text string
		code int
		want string
	}{
		{"SQL logic error: no such table: x (1)", 1, "no such table: x"},
		{"database is locked (5) (SQLITE_BUSY)", 5, "database is locked"},
		{"database is locked (261)", 261, "database is locked"},
		{"database table is locked: database schema is locked: main (6)", 6, "database schema is locked: main"},
		{"constraint failed: UNIQUE constraint failed: t.a (2067)", 2067, "UNIQUE constraint failed: t.a"},
		{"unable to open database file (14)", 14, "unable to open database file"},
		{"file is not a database (26)", 26, "file is not a database"},
		{"abort due to ROLLBACK (516)", 516, "abort due to ROLLBACK"},
		{"something else entirely", 1, "something else entirely"},
		{"unknown error: odd (99)", 99, "odd"},
	}
	for _, c := range cases {
		if got := plainMessage(c.text, c.code); got != c.want {
			t.Errorf("plainMessage(%q, %d) = %q, want %q", c.text, c.code, got, c.want)
		}
	}
}

func TestOpeningWithoutCreatingNeverLeavesAFileBehind(t *testing.T) {
	folder := t.TempDir()
	path := filepath.Join(folder, "absent.db")
	db, err := Open(path, false)
	if err == nil {
		db.Close()
		t.Fatal("a missing file must not open")
	}
	var failure *Error
	if !errors.As(err, &failure) || failure.Code != CodeCantOpen {
		t.Fatalf("%v", err)
	}
	if want := "Cannot open " + path + ": unable to open database file"; failure.Message != want {
		t.Fatalf("message %q, want %q", failure.Message, want)
	}
	if entries, _ := os.ReadDir(folder); len(entries) != 0 {
		t.Fatalf("left behind: %v", entries)
	}
	// A folder that does not exist fails the same way, also when creating.
	if _, err := Open(filepath.Join(folder, "no", "such", "folder", "x.db"), true); err == nil {
		t.Fatal("a missing folder must not open")
	}

	created := open(t, path)
	must(t, created.Execute("CREATE TABLE t (a); INSERT INTO t VALUES (5)"))
	must(t, created.Close())
	existing, err := Open(path, false)
	must(t, err)
	defer existing.Close()
	if value, err := existing.Int("SELECT a FROM t"); err != nil || value != 5 {
		t.Fatalf("%d %v", value, err)
	}
	// It is opened for writing all the same.
	if _, err := existing.Run("INSERT INTO t VALUES (6)"); err != nil {
		t.Fatal(err)
	}
}

func TestPathsAreTakenAsTheyAre(t *testing.T) {
	names := []string{"plain.db", "with space.db", "한글 이름.db", "100%.db", "a%20b.db", "hash#tag.db", "semi;colon&amp=.db"}
	if os.PathSeparator == '/' {
		// Not valid in a file name on Windows.
		names = append(names, "what?.db", "a?mode=memory&cache=shared.db")
	}
	folder := t.TempDir()
	for _, name := range names {
		path := filepath.Join(folder, name)
		db, err := Open(path, true)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		must(t, db.Execute("CREATE TABLE t (a); INSERT INTO t VALUES (1)"))
		must(t, db.Close())
		if _, err := os.Stat(path); err != nil {
			t.Errorf("%s was not created under its own name: %v", name, err)
		}
		again, err := Open(path, false)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if value, _ := again.Int("SELECT a FROM t"); value != 1 {
			t.Errorf("%s: not the same database", name)
		}
		must(t, again.Close())
	}
	entries, err := os.ReadDir(folder)
	must(t, err)
	if len(entries) != len(names) {
		t.Errorf("%d files for %d names", len(entries), len(names))
	}
}

func TestDataSourceName(t *testing.T) {
	cases := []struct {
		path   string
		create bool
		want   string
	}{
		{":memory:", true, ":memory:"},
		{":memory:", false, ":memory:"},
		{"/home/me/troy.db", true, "file:/home/me/troy.db"},
		{"/home/me/troy.db", false, "file:/home/me/troy.db?mode=rw"},
		{"relative/troy.db", true, "file:relative/troy.db"},
		{"/tmp/a b/100%/what?/x#1.db", true, "file:/tmp/a b/100%25/what%3f/x%231.db"},
		{"//host/share/troy.db", true, "file:////host/share/troy.db"},
		{`C:\Users\me\AppData\Local\Troy\troy.db`, true, `file:C:\Users\me\AppData\Local\Troy\troy.db`},
		{`C:\Users\me\AppData\Local\Troy\troy-usage.db`, false, `file:C:\Users\me\AppData\Local\Troy\troy-usage.db?mode=rw`},
		{`C:/Users/me/troy.db`, true, `file:C:/Users/me/troy.db`},
		{`\\server\share\troy.db`, true, `file:\\server\share\troy.db`},
		{`\\?\C:\long\troy.db`, true, `file:\\%3f\C:\long\troy.db`},
	}
	for _, c := range cases {
		if got := dataSourceName(c.path, c.create); got != c.want {
			t.Errorf("dataSourceName(%q, %v) = %q, want %q", c.path, c.create, got, c.want)
		}
	}
}

func TestTransactionCommitsRollsBackAndJoins(t *testing.T) {
	db := open(t, ":memory:")
	must(t, db.Execute("CREATE TABLE t (a INTEGER)"))
	count := func() int64 {
		value, err := db.Int("SELECT count(*) FROM t")
		must(t, err)
		return value
	}

	must(t, db.Transaction(func() error {
		if !db.InTransaction() {
			t.Error("not in a transaction")
		}
		_, err := db.Run("INSERT INTO t VALUES (1)")
		return err
	}))
	if db.InTransaction() || count() != 1 {
		t.Fatalf("after commit: %d", count())
	}

	failed := errors.New("no")
	err := db.Transaction(func() error {
		if _, err := db.Run("INSERT INTO t VALUES (2)"); err != nil {
			return err
		}
		return failed
	})
	if err != failed || count() != 1 {
		t.Fatalf("after rollback: %v, %d rows", err, count())
	}

	// A nested call joins: its failure undoes the whole outer transaction, not a part of it.
	err = db.Transaction(func() error {
		if _, err := db.Run("INSERT INTO t VALUES (3)"); err != nil {
			return err
		}
		return db.Transaction(func() error {
			if _, err := db.Run("INSERT INTO t VALUES (4)"); err != nil {
				return err
			}
			return db.Snapshot(func() error { return failed })
		})
	})
	if err != failed || count() != 1 {
		t.Fatalf("after nested rollback: %v, %d rows", err, count())
	}
	must(t, db.Transaction(func() error {
		return db.Snapshot(func() error {
			_, err := db.Run("INSERT INTO t VALUES (5)")
			return err
		})
	}))
	if count() != 2 {
		t.Fatalf("after nested commit: %d", count())
	}

	// A panic rolls back too, and the connection is usable afterwards.
	func() {
		defer func() {
			if recover() == nil {
				t.Error("the panic was swallowed")
			}
		}()
		db.Transaction(func() error {
			db.Run("INSERT INTO t VALUES (6)")
			panic("mid-transaction")
		})
	}()
	if db.InTransaction() || count() != 2 {
		t.Fatalf("after panic: %d", count())
	}
	must(t, db.Transaction(func() error { _, err := db.Run("INSERT INTO t VALUES (7)"); return err }))
	if count() != 3 {
		t.Fatalf("at the end: %d", count())
	}
}

func TestSnapshotSeesOneStateWhileAnotherConnectionWrites(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shared.db")
	writer := open(t, path)
	must(t, writer.Execute("PRAGMA journal_mode = WAL; CREATE TABLE t (a INTEGER); INSERT INTO t VALUES (1)"))
	reader := open(t, path)

	must(t, reader.Snapshot(func() error {
		before, err := reader.Int("SELECT count(*) FROM t")
		must(t, err)
		// Readers do not block writers in WAL mode, and the snapshot does not move.
		if _, err := writer.Run("INSERT INTO t VALUES (2)"); err != nil {
			t.Fatalf("the writer was blocked: %v", err)
		}
		after, err := reader.Int("SELECT count(*) FROM t")
		must(t, err)
		if before != 1 || after != 1 {
			t.Errorf("the snapshot moved: %d then %d", before, after)
		}
		return nil
	}))
	if value, _ := reader.Int("SELECT count(*) FROM t"); value != 2 {
		t.Fatalf("after the snapshot: %d", value)
	}
}

func TestALockHeldElsewhereIsReportedAsBusy(t *testing.T) {
	path := filepath.Join(t.TempDir(), "locked.db")
	holder := open(t, path)
	must(t, holder.Execute("PRAGMA journal_mode = WAL; CREATE TABLE t (a INTEGER)"))
	other := open(t, path)
	must(t, other.Execute("PRAGMA busy_timeout = 0"))
	if other.LastFailureWasBusy() {
		t.Fatal("nothing has failed yet")
	}

	must(t, holder.Execute("BEGIN IMMEDIATE"))
	err := other.Transaction(func() error {
		t.Error("the body must not run without the lock")
		return nil
	})
	var failure *Error
	if !errors.As(err, &failure) || failure.Code != CodeBusy || failure.Message != "database is locked" {
		t.Fatalf("%#v", err)
	}
	if !other.LastFailureWasBusy() || !IsBusy(err) || other.InTransaction() {
		t.Fatal("not reported as busy")
	}
	// Reading is still possible, and a success does not reset the last failure.
	if _, err := other.Int("SELECT count(*) FROM t"); err != nil {
		t.Fatal(err)
	}
	if !other.LastFailureWasBusy() {
		t.Fatal("a success reset the last failure")
	}
	// With a timeout the statement waits for the lock instead.
	must(t, other.Execute("PRAGMA busy_timeout = 5000"))
	released := make(chan struct{})
	go func() {
		time.Sleep(150 * time.Millisecond)
		holder.Execute("COMMIT")
		close(released)
	}()
	started := time.Now()
	must(t, other.Transaction(func() error { _, err := other.Run("INSERT INTO t VALUES (1)"); return err }))
	<-released
	if waited := time.Since(started); waited < 100*time.Millisecond {
		t.Errorf("did not wait for the lock: %v", waited)
	}
	// Another kind of failure replaces it.
	if err := other.Execute("nonsense"); err == nil || other.LastFailureWasBusy() {
		t.Fatalf("%v", err)
	}
}

func TestAClosedDatabaseSaysSo(t *testing.T) {
	db := open(t, ":memory:")
	must(t, db.Execute("CREATE TABLE t (a)"))
	if _, err := db.Run("INSERT INTO t VALUES (1)"); err != nil {
		t.Fatal(err)
	}
	if !db.IsOpen() {
		t.Fatal("open")
	}
	must(t, db.Close())
	must(t, db.Close())
	if db.IsOpen() {
		t.Fatal("still open")
	}
	checks := []error{
		db.Execute("SELECT 1"),
		func() error { _, err := db.Run("INSERT INTO t VALUES (1)"); return err }(),
		func() error { _, err := db.Int("SELECT 1"); return err }(),
		db.Query("SELECT a FROM t", nil, func(*Row) error { return nil }),
		db.Transaction(func() error { return nil }),
		db.Snapshot(func() error { return nil }),
	}
	for index, err := range checks {
		var failure *Error
		if !errors.As(err, &failure) || failure.Message != "The database is closed." || failure.Code != 0 {
			t.Errorf("check %d: %v", index, err)
		}
	}
}

func TestManyDifferentStatementsDoNotExhaustTheCache(t *testing.T) {
	db := open(t, ":memory:")
	must(t, db.Execute("CREATE TABLE t (a INTEGER)"))
	for index := 0; index < cacheLimit*2+10; index++ {
		value, err := db.Int("SELECT ? + "+strings.Repeat("1 + ", index%7)+itoa(index), 1)
		must(t, err)
		if value != int64(1+index%7+index) {
			t.Fatalf("statement %d gave %d", index, value)
		}
	}
	if len(db.state.cache) > cacheLimit {
		t.Fatalf("the cache holds %d statements", len(db.state.cache))
	}
}

func itoa(value int) string {
	const digits = "0123456789"
	if value == 0 {
		return "0"
	}
	text := ""
	for value > 0 {
		text = string(digits[value%10]) + text
		value /= 10
	}
	return text
}

func TestFullTextSearchWithTheTrigramTokenizerIsAvailable(t *testing.T) {
	db := open(t, ":memory:")
	must(t, db.Execute("CREATE VIRTUAL TABLE notes USING fts5(title, body, tokenize='trigram')"))
	if _, err := db.Run("INSERT INTO notes VALUES (?, ?)", "토큰별 호출 제한", "API 호출 제한 정책"); err != nil {
		t.Fatal(err)
	}
	titles, err := Collect(db, "SELECT title FROM notes WHERE notes MATCH ?", []any{`"정책"` + ` OR "토큰별"`}, func(row *Row) string { return row.Text() })
	must(t, err)
	if len(titles) != 1 || titles[0] != "토큰별 호출 제한" {
		t.Fatalf("%v", titles)
	}
	if value, err := db.Int("SELECT json_array_length(?)", `["a","b"]`); err != nil || value != 2 {
		t.Fatalf("json functions: %d %v", value, err)
	}
}
