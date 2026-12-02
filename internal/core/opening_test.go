package core

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/sjk0503/troy/internal/sqlitedb"
)

// Tests/TroyCoreTests/OpeningTests.swift

func TestOpening_CreatesFolderAndFileAndReopensIdempotently(t *testing.T) {
	dir := newTempDir(t)
	nested := filepath.Join(dir.folder, "a", "b", "troy.db")
	first := openStore(t, nested, Options{Agent: "x"})
	project := must(first.CreateProject("keep", "", nil))(t)
	if _, err := os.Stat(nested); err != nil {
		t.Fatalf("the file was not created: %v", err)
	}
	expect(t, countSQL(t, first, "PRAGMA user_version") == SchemaCurrentVersion(), "user_version")
	expect(t, countSQL(t, first, "PRAGMA application_id") == int(SchemaApplicationID), "application_id")
	check(t, first.Close())
	second := openStore(t, nested, Options{Agent: "x"})
	projects := must(second.Projects(false))(t)
	expect(t, len(projects) == 1 && projects[0].Project.ID == project.ID, "projects after reopening: %v", projects)
	expect(t, countSQL(t, second, "PRAGMA user_version") == SchemaCurrentVersion(), "user_version after reopening")
	expect(t, second.FTSAvailable(), "the search index is missing")
	expect(t, second.Path() == nested, "path %q", second.Path())
	// The settings every connection gets (docs/ARCHITECTURE.md, Opening).
	for pragma, want := range map[string]int{"foreign_keys": 1, "busy_timeout": 5000, "synchronous": 1, "temp_store": 2} {
		expect(t, countSQL(t, second, "PRAGMA "+pragma) == want, "PRAGMA %s is %d", pragma, countSQL(t, second, "PRAGMA "+pragma))
	}
	mode := must(readValue(second, func(db *sqlitedb.DB) (string, error) {
		mode, _, err := sqlitedb.First(db, "PRAGMA journal_mode", nil, func(row *sqlitedb.Row) string { return row.Text() })
		return mode, err
	}))(t)
	expect(t, mode == "wal", "journal_mode is %q", mode)
}

func TestOpening_MemoryStoreWorks(t *testing.T) {
	store := memoryStore(t, "")
	must(store.CreateProject("m", "", nil))(t)
	expect(t, len(must(store.Projects(false))(t)) == 1, "one project")
	expect(t, store.Path() == ":memory:", "path %q", store.Path())
}

func TestOpening_ATildeIsTheHomeFolder(t *testing.T) {
	dir := newTempDir(t)
	homeOverride = func() string { return dir.folder }
	t.Cleanup(func() { homeOverride = nil })
	store := openStore(t, "~/data/troy.db", Options{})
	expect(t, store.Path() == ExpandTilde("~/data/troy.db") && strings.HasPrefix(store.Path(), dir.folder), "path %q", store.Path())
	if _, err := os.Stat(filepath.Join(dir.folder, "data", "troy.db")); err != nil {
		t.Fatalf("not created below the home folder: %v", err)
	}
}

func TestOpening_RefusesNewerSchema(t *testing.T) {
	dir := newTempDir(t)
	store := dir.store("tester/1")
	runSQL(t, store, "PRAGMA user_version = 99")
	check(t, store.Close())
	_, err := Open(dir.file(), Options{Agent: "tester/1"})
	message := wantKind(t, err, ErrorDatabase)
	expect(t, strings.Contains(message, "newer version"), "message: %s", message)
	want := dir.file() + " was written by a newer version of Troy (schema 99; this build understands up to 1). Update Troy to open it."
	expect(t, message == want, "message: %s", message)
}

func TestOpening_RefusesForeignSQLiteFile(t *testing.T) {
	dir := newTempDir(t)
	foreign := must(sqlitedb.Open(dir.file(), true))(t)
	check(t, foreign.Execute("CREATE TABLE notes (id INTEGER PRIMARY KEY, text TEXT); INSERT INTO notes (text) VALUES ('mine')"))
	check(t, foreign.Close())
	_, err := Open(dir.file(), Options{})
	message := wantKind(t, err, ErrorDatabase)
	expect(t, strings.Contains(message, "not a Troy database"), "message: %s", message)
	expect(t, message == dir.file()+" is not a Troy database. Choose another file or remove this one.", "message: %s", message)
	// The foreign file is left untouched.
	again := must(sqlitedb.Open(dir.file(), true))(t)
	defer again.Close()
	expect(t, must(again.Int("SELECT count(*) FROM notes"))(t) == 1, "the notes are gone")
	expect(t, must(again.Int("PRAGMA user_version"))(t) == 0, "user_version was written")
	expect(t, must(again.Int("PRAGMA application_id"))(t) == 0, "application_id was written")
}

func TestOpening_RefusesFileWithAnotherApplicationID(t *testing.T) {
	dir := newTempDir(t)
	foreign := must(sqlitedb.Open(dir.file(), true))(t)
	check(t, foreign.Execute("PRAGMA application_id = 12345; CREATE TABLE t (a)"))
	check(t, foreign.Close())
	_, err := Open(dir.file(), Options{})
	wantKind(t, err, ErrorDatabase)
}

func TestOpening_RefusesFileThatIsNotSQLite(t *testing.T) {
	dir := newTempDir(t)
	check(t, os.WriteFile(dir.file(), []byte(strings.Repeat("A", 4096)), 0o644))
	_, err := Open(dir.file(), Options{})
	message := wantKind(t, err, ErrorDatabase)
	expect(t, message == dir.file()+" is not a readable SQLite database (file is not a database).", "message: %s", message)
	content := must(os.ReadFile(dir.file()))(t)
	expect(t, string(content) == strings.Repeat("A", 4096), "the file was changed")
}

func TestOpening_AFolderThatCannotBeMadeSaysSo(t *testing.T) {
	dir := newTempDir(t)
	blocker := dir.path("file")
	check(t, os.WriteFile(blocker, []byte("x"), 0o644))
	_, err := Open(filepath.Join(blocker, "sub", "troy.db"), Options{})
	message := wantKind(t, err, ErrorDatabase)
	expect(t, strings.HasPrefix(message, "Cannot create the folder "+filepath.Join(blocker, "sub")+": "), "message: %s", message)
}

func TestOpening_ClosedStoreThrows(t *testing.T) {
	store := memoryStore(t, "")
	check(t, store.Close())
	check(t, store.Close())
	_, err := store.Projects(false)
	message := wantKind(t, err, ErrorDatabase)
	expect(t, message == "The store is closed.", "message: %s", message)
	_, err = store.CreateProject("x", "", nil)
	wantKind(t, err, ErrorDatabase)
}

// A store that is dropped without Close is closed when the garbage collector finds it (the
// Swift class closed its connection in deinit), and never while one of its calls is running:
// a call that is the last use of a store still gives its answer. The collector runs all the
// time here. The stores are in memory: a file would stay open until the collector closes the
// dropped connection, and on Windows an open file keeps the test's folder from being removed.
func TestOpening_AStoreDroppedWithoutCloseFinishesItsLastCall(t *testing.T) {
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			default:
				runtime.GC()
			}
		}
	}()
	defer func() {
		close(stop)
		<-done
	}()
	const perRound = 20
	for round := 1; round <= 3; round++ {
		listed, err := lastListOfAStore(perRound)
		check(t, err)
		expect(t, len(listed) == perRound, "round %d: the last call of a dropped store listed %d records", round, len(listed))
		hits, err := lastSearchOfAStore(perRound)
		check(t, err)
		expect(t, len(hits) == perRound, "round %d: the last call of a dropped store found %d records", round, len(hits))
		updated, err := lastWriteOfAStore()
		check(t, err)
		expect(t, updated.Record.Status == StatusDone, "round %d: the last call of a dropped store left the record %s", round, updated.Record.Status)
	}
}

// The functions below open a store and end with one call on it: nothing uses the store after
// that call has begun, and nobody closes it.

//go:noinline
func lastListOfAStore(count int) ([]RecordSummary, error) {
	store, project, err := droppedStore(count)
	if err != nil {
		return nil, err
	}
	return store.List(RecordQuery{ProjectID: &project.ID, Limit: LimitListLimit})
}

//go:noinline
func lastSearchOfAStore(count int) ([]SearchHit, error) {
	store, project, err := droppedStore(count)
	if err != nil {
		return nil, err
	}
	return store.Search(SearchQuery{Text: "dropped note", ProjectID: &project.ID, Limit: LimitSearchLimit})
}

//go:noinline
func lastWriteOfAStore() (UpdateResult, error) {
	store, _, err := droppedStore(1)
	if err != nil {
		return UpdateResult{}, err
	}
	records, err := store.List(RecordQuery{})
	if err != nil || len(records) != 1 {
		return UpdateResult{}, fmt.Errorf("%d records, error %v", len(records), err)
	}
	return store.Update(records[0].ID, RecordPatch{Status: Ptr(StatusDone)})
}

// droppedStore is a store in memory with count notes in one project.
func droppedStore(count int) (*Store, Project, error) {
	store, err := Open(":memory:", Options{Agent: "dropped"})
	if err != nil {
		return nil, Project{}, err
	}
	project, err := store.CreateProject("dropped", "", nil)
	if err != nil {
		return nil, Project{}, err
	}
	for index := 0; index < count; index++ {
		if _, err := store.Create(RecordDraft{ProjectID: project.ID, Kind: KindNote, Title: fmt.Sprintf("dropped note %d", index)}); err != nil {
			return nil, Project{}, err
		}
	}
	return store, project, nil
}

func TestOpening_BuildsSearchIndexForExistingRecordsWhenEnabledLater(t *testing.T) {
	dir := newTempDir(t)
	plain := dir.plainStore("tester/1")
	expect(t, !plain.FTSAvailable(), "an index without being asked")
	project := makeProject(t, plain, "")
	add(t, plain, project, "Scheduler retry policy", RecordDraft{Body: "exponential backoff"})
	check(t, plain.Close())
	indexed := dir.store("tester/1")
	expect(t, indexed.FTSAvailable(), "no index")
	expect(t, len(must(indexed.Search(SearchQuery{Text: "backoff"}))(t)) == 1, "search after the rebuild")
	expect(t, countSQL(t, indexed, "SELECT count(*) FROM records_fts WHERE records_fts MATCH '\"backoff\"'") == 1, "the index was not rebuilt")
}

// A migration that has been released is never edited. Files made by the release would keep
// the old definition, new files would get the new one, and both would carry the same
// version number. Change the schema by appending to the migrations; a change to the
// search index needs a step that rebuilds it in existing files.
//
// The numbers are the ones the Swift test pins: the Go text must be byte for byte what
// Sources/TroyCore/Schema.swift produces. If this fails, the text is wrong, never the numbers.
func TestOpening_ReleasedSchemaTextIsNotEdited(t *testing.T) {
	fingerprint := func(text string) uint64 {
		hash := uint64(0xcbf2_9ce4_8422_2325)
		for index := 0; index < len(text); index++ {
			hash = (hash ^ uint64(text[index])) * 0x0000_0100_0000_01b3
		}
		return hash
	}
	migrations := SchemaMigrations()
	if len(migrations) != 1 || fingerprint(migrations[0]) != 9_133_070_589_203_232_553 {
		t.Errorf("a released migration was edited: %d migrations, the first hashes to %d", len(migrations), fingerprint(migrations[0]))
	}
	if got := fingerprint(SchemaSearchIndex); got != 15_404_093_688_809_494_747 {
		t.Errorf("the search index definition was edited: it hashes to %d", got)
	}
	expect(t, SchemaApplicationID == 0x54524F59, "application id %#x", SchemaApplicationID)
	expect(t, SchemaCurrentVersion() == 1, "current version %d", SchemaCurrentVersion())
	// The version trigger keeps the number of versions the limit names.
	expect(t, strings.Contains(migrations[0], fmt.Sprintf("ORDER BY id DESC LIMIT %d);", LimitVersionKeep)), "the trigger and LimitVersionKeep differ")
	// A caller cannot change the migrations through the copy it gets.
	migrations[0] = "changed"
	expect(t, SchemaMigrations()[0] != "changed", "SchemaMigrations hands out its own slice")
}

// Two clients starting on a fresh machine both find no file. Whoever comes second sees it
// empty, finished, or anything in between, and must never take it for a foreign database.
func TestOpening_OpeningANewFileFromManyThreadsAtOnceNeverRefusesIt(t *testing.T) {
	rounds := 40
	if testing.Short() {
		rounds = 8
	}
	var lock sync.Mutex
	var failures []string
	fail := func(text string) {
		lock.Lock()
		defer lock.Unlock()
		failures = append(failures, text)
	}
	for round := 0; round < rounds; round++ {
		file := filepath.Join(t.TempDir(), "troy.db")
		var openers sync.WaitGroup
		start := make(chan struct{})
		for opener := 0; opener < 8; opener++ {
			openers.Add(1)
			go func(opener int) {
				defer openers.Done()
				<-start
				store, err := Open(file, Options{Agent: fmt.Sprintf("opener/%d", opener)})
				if err != nil {
					fail(err.Error())
					return
				}
				defer store.Close()
				if !store.FTSAvailable() {
					fail(fmt.Sprintf("opener %d got no search index", opener))
				}
				if _, err := store.Projects(false); err != nil {
					fail(err.Error())
				}
			}(opener)
		}
		close(start)
		openers.Wait()
		verify := openStore(t, file, Options{})
		expect(t, countSQL(t, verify, "PRAGMA user_version") == SchemaCurrentVersion(), "user_version in round %d", round)
		expect(t, countSQL(t, verify, "SELECT count(*) FROM sqlite_master WHERE name = 'records_fts'") == 1, "search index in round %d", round)
		check(t, verify.Close())
	}
	if len(failures) > 0 {
		t.Errorf("%d failures, the first: %v", len(failures), failures[:min(3, len(failures))])
	}
}

// The same from several processes, which is what two clients starting at once are. The test
// binary runs itself: each child opens the file named in TROY_TEST_OPEN and reports.
func TestOpening_OpeningANewFileFromManyProcessesAtOnceNeverRefusesIt(t *testing.T) {
	if file := os.Getenv("TROY_TEST_OPEN"); file != "" {
		store, err := Open(file, Options{Agent: "process/" + os.Getenv("TROY_TEST_OPENER")})
		if err != nil {
			fmt.Printf("FAILED: %v\n", err)
			os.Exit(3)
		}
		if !store.FTSAvailable() {
			fmt.Println("FAILED: no search index")
			os.Exit(3)
		}
		if _, err := store.CreateProject("project of "+os.Getenv("TROY_TEST_OPENER"), "", nil); err != nil {
			fmt.Printf("FAILED: %v\n", err)
			os.Exit(3)
		}
		store.Close()
		fmt.Println("OPENED")
		os.Exit(0)
	}
	binary, err := os.Executable()
	if err != nil {
		t.Skipf("the test binary cannot find itself to start the other processes: %v", err)
	}
	rounds, processes := 6, 6
	if testing.Short() {
		rounds = 2
	}
	for round := 0; round < rounds; round++ {
		file := filepath.Join(t.TempDir(), "troy.db")
		outputs := make([]string, processes)
		failed := make([]error, processes)
		var running sync.WaitGroup
		for opener := 0; opener < processes; opener++ {
			running.Add(1)
			go func(opener int) {
				defer running.Done()
				child := exec.Command(binary, "-test.run=^TestOpening_OpeningANewFileFromManyProcessesAtOnceNeverRefusesIt$")
				child.Env = append(os.Environ(), "TROY_TEST_OPEN="+file, fmt.Sprintf("TROY_TEST_OPENER=%d", opener))
				output, err := child.CombinedOutput()
				outputs[opener], failed[opener] = string(output), err
			}(opener)
		}
		running.Wait()
		for opener := range outputs {
			if failed[opener] != nil || !strings.Contains(outputs[opener], "OPENED") {
				t.Errorf("round %d, process %d: %v\n%s", round, opener, failed[opener], outputs[opener])
			}
		}
		verify := openStore(t, file, Options{})
		expect(t, countSQL(t, verify, "PRAGMA user_version") == SchemaCurrentVersion(), "user_version in round %d", round)
		expect(t, countSQL(t, verify, "SELECT count(*) FROM sqlite_master WHERE name = 'records_fts'") == 1, "search index in round %d", round)
		expect(t, len(must(verify.Projects(false))(t)) == processes, "every process's project is there in round %d", round)
		check(t, verify.Close())
	}
}
