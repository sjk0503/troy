package core

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

// Tests/TroyCoreTests/BackupTests.swift

func readFile(t *testing.T, path string) string {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func projectNames(t *testing.T, store *Store) []string {
	t.Helper()
	var list []string
	for _, summary := range must(store.Projects(false))(t) {
		list = append(list, summary.Project.Name)
	}
	return list
}

// projectNamesIn opens the database at path, reads the names of its projects and closes it again.
func projectNamesIn(t *testing.T, path string) []string {
	t.Helper()
	store, err := Open(path, Options{})
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	defer store.Close()
	return projectNames(t, store)
}

// While a client or the app keeps the database open, the newest writes are in the `-wal`
// file, and the database file alone can be as good as empty. The backup must not be.
func TestBackup_ABackupIsOneCompleteFileWhileTheLatestWritesAreStillInTheLog(t *testing.T) {
	dir := newTempDir(t)
	store := dir.store("tester/1")
	project := makeProject(t, store, "kept", osPath("/tmp/kept"))
	first := add(t, store, project, "First", RecordDraft{Body: "alpha body", Tags: []string{"sync"}})
	second := add(t, store, project, "Second", RecordDraft{Links: []LinkDraft{{To: first.ID, Relation: DependsOn}}})
	update(t, store, first.ID, RecordPatch{Title: Ptr("First, renamed")})

	copies := dir.path("copies")
	check(t, os.MkdirAll(copies, 0o755))
	backup := filepath.Join(copies, "backup.db")
	check(t, store.Backup(backup, false))
	// One file: nothing beside it is needed to read it, and nothing half-written is left.
	expect(t, sameStrings(names(t, copies), []string{"backup.db"}), "in the folder: %v", names(t, copies))

	restored := openStore(t, backup, Options{Agent: "restored"})
	expect(t, countSQL(t, restored, "PRAGMA application_id") == int(SchemaApplicationID), "application_id")
	expect(t, countSQL(t, restored, "PRAGMA user_version") == SchemaCurrentVersion(), "user_version")
	expect(t, sameStrings(projectNames(t, restored), []string{"kept"}), "projects %v", projectNames(t, restored))
	expect(t, sameStrings(must(restored.Project(project.ID))(t).Paths, []string{osPath("/tmp/kept")}), "the linked folder")
	expect(t, must(restored.Record(first.ID))(t).Title == "First, renamed", "the latest write is missing")
	links := must(restored.Links(second.ID))(t)
	expect(t, len(links) == 1 && links[0].Other.ID == first.ID, "links %+v", links)
	expect(t, len(must(restored.Versions(first.ID, LimitVersionKeep))(t)) == 1, "the history")
	expect(t, restored.FTSAvailable(), "no search index")
	expect(t, sameIDs(hitIDs(must(restored.Search(SearchQuery{Text: "alpha"}))(t)), []int64{first.ID}), "the search index of the copy")
	// The copy is its own database from here on.
	add(t, restored, project, "Only in the copy")
	expect(t, countSQL(t, store, "SELECT count(*) FROM records") == 2, "the copy wrote into the original")
}

func TestBackup_ABackupDoesNotReplaceAFileUnlessAsked(t *testing.T) {
	dir := newTempDir(t)
	store := dir.store("tester/1")
	makeProject(t, store, "kept")
	target := dir.path("existing.db")
	writeFile(t, target, "not a backup")

	err := store.Backup(target, false)
	expect(t, wantKind(t, err, ErrorInvalid) == target+" already exists. Choose another name, or remove it first.", "%v", err)
	expect(t, readFile(t, target) == "not a backup", "the file was replaced")

	check(t, store.Backup(target, true))
	expect(t, sameStrings(projectNamesIn(t, target), []string{"kept"}), "the backup is not there")
}

// Replacing the open database with a copy of itself would cut the other processes off from
// the file they write to. A save dialog lets a person pick exactly that file.
func TestBackup_TheDatabaseItselfIsNeverTheTarget(t *testing.T) {
	dir := newTempDir(t)
	store := dir.store("tester/1")
	project := makeProject(t, store, "kept")
	add(t, store, project, "Still here")
	targets := []string{dir.file(), dir.file() + "-wal", dir.file() + "-shm", dir.path("TROY.DB"), dir.file() + "-journal"}
	want := []string{"troy.db", "troy.db-shm", "troy.db-wal"}
	linked := dir.path("link.db")
	if err := os.Symlink(dir.file(), linked); err == nil {
		targets = append(targets, linked)
		want = []string{"link.db", "troy.db", "troy.db-shm", "troy.db-wal"}
	} else {
		t.Logf("without the symlink case: this system does not let the test make one (%v)", err)
	}
	for _, target := range targets {
		for _, replacing := range []bool{true, false} {
			err := store.Backup(target, replacing)
			message := wantKind(t, err, ErrorInvalid)
			expect(t, strings.Contains(message, "the database itself"), "%s: %s", target, message)
			expect(t, message == target+" is the database itself. Choose another file for the backup.", "%s: %s", target, message)
		}
	}
	add(t, store, project, "After")
	other := dir.store("check/1")
	expect(t, countSQL(t, other, "SELECT count(*) FROM records") == 2, "the database was damaged")
	expect(t, sameStrings(names(t, dir.folder), want), "in the folder: %v", names(t, dir.folder))
}

// Several backups started for the same new file: the name is claimed in one step, so
// exactly one of them writes it and the others are told it exists.
func TestBackup_OnlyOneOfSeveralBackupsToTheSameNewFileSucceeds(t *testing.T) {
	rounds := 10
	if testing.Short() {
		rounds = 3
	}
	for round := 0; round < rounds; round++ {
		dir := newTempDir(t)
		stores := make([]*Store, 6)
		for index := range stores {
			stores[index] = openStore(t, dir.path(fmt.Sprintf("source-%d.db", index)), Options{Agent: "a"})
			makeProject(t, stores[index], fmt.Sprintf("project %d", index))
		}
		target := dir.path("backup.db")
		var lock sync.Mutex
		done, refused := 0, 0
		var other []string
		var running sync.WaitGroup
		start := make(chan struct{})
		for index := range stores {
			running.Add(1)
			go func(index int) {
				defer running.Done()
				<-start
				err := stores[index].Backup(target, false)
				lock.Lock()
				defer lock.Unlock()
				switch {
				case err == nil:
					done++
				case IsInvalid(err) && err.Error() == target+" already exists. Choose another name, or remove it first.":
					refused++
				default:
					other = append(other, err.Error())
				}
			}(index)
		}
		close(start)
		running.Wait()
		expect(t, done == 1, "round %d: %d backups succeeded", round, done)
		expect(t, refused == len(stores)-1, "round %d: %d backups were refused", round, refused)
		expect(t, len(other) == 0, "round %d: other failures: %v", round, other)
		// The one that won is a whole database, not the empty file that claimed the name.
		expect(t, len(projectNamesIn(t, target)) == 1, "round %d: the backup is not one whole database", round)
		for _, name := range names(t, dir.folder) {
			expect(t, !strings.Contains(name, "partial"), "round %d: %s was left behind", round, name)
		}
		for _, store := range stores {
			store.Close()
		}
	}
}

// The way a finished copy gets its name on volumes that cannot rename without replacing.
func TestBackup_WithoutAnExclusiveRenameTheNameIsClaimedFirst(t *testing.T) {
	for name, exclusiveRename := range map[string]bool{"claiming the name": false, "renaming exclusively": true} {
		t.Run(name, func(t *testing.T) {
			dir := newTempDir(t)
			target := dir.path("backup.db")
			partials := make([]string, 6)
			for index := range partials {
				partials[index] = dir.path(fmt.Sprintf("partial-%d", index))
				writeFile(t, partials[index], fmt.Sprintf("copy %d", index))
			}
			var lock sync.Mutex
			done, refused := 0, 0
			var running sync.WaitGroup
			start := make(chan struct{})
			attempt := func(index int) {
				defer running.Done()
				<-start
				err := place(partials[index], target, false, exclusiveRename)
				lock.Lock()
				defer lock.Unlock()
				if err == nil {
					done++
				} else if IsInvalid(err) {
					refused++
				} else {
					t.Errorf("an unexpected failure: %v", err)
				}
			}
			// Claiming the name first is for volumes without an exclusive rename, which Windows
			// always has. There the attempts are made one after another: while one of them puts
			// its copy over the claimed name, Windows may answer another with "access denied"
			// instead of "the file exists".
			inTurn := runtime.GOOS == "windows" && !exclusiveRename
			if inTurn {
				close(start)
			}
			for index := range partials {
				running.Add(1)
				if inTurn {
					attempt(index)
				} else {
					go attempt(index)
				}
			}
			if !inTurn {
				close(start)
			}
			running.Wait()
			expect(t, done == 1, "%d copies got the name", done)
			expect(t, refused == len(partials)-1, "%d copies were refused", refused)
			// The winner's copy is what has the name, and the losers still have theirs.
			expect(t, strings.HasPrefix(readFile(t, target), "copy "), "the name holds %q", readFile(t, target))
			expect(t, len(names(t, dir.folder)) == len(partials), "in the folder: %v", names(t, dir.folder))
			// Replacing is the plain rename.
			var left string
			for _, partial := range partials {
				if pathExists(partial) {
					left = partial
					break
				}
			}
			content := readFile(t, left)
			check(t, place(left, target, true, exclusiveRename))
			expect(t, len(names(t, dir.folder)) == len(partials)-1, "in the folder after replacing: %v", names(t, dir.folder))
			expect(t, readFile(t, target) == content, "replacing did not put the copy in place")
			// A copy that is not there cannot be placed, and the error names the target.
			err := place(dir.path("no-such-copy"), dir.path("elsewhere.db"), false, exclusiveRename)
			message := wantKind(t, err, ErrorDatabase)
			expect(t, strings.HasPrefix(message, "Cannot write "+dir.path("elsewhere.db")+": "), "%s", message)
			expect(t, !pathExists(dir.path("elsewhere.db")), "the claimed name was left behind")
		})
	}
}

func TestBackup_ABackupThatCannotBeWrittenSaysWhere(t *testing.T) {
	dir := newTempDir(t)
	store := dir.store("tester/1")
	target := filepath.Join(dir.folder, "no", "such", "folder", "backup.db")
	err := store.Backup(target, false)
	message := wantKind(t, err, ErrorDatabase)
	expect(t, strings.Contains(message, target), "%s", message)
	expect(t, strings.HasPrefix(message, "Cannot write "+target+": "), "%s", message)
	if os.PathSeparator == '/' {
		// The words of the system, as strerror gives them.
		expect(t, message == "Cannot write "+target+": No such file or directory", "%s", message)
	}
}

// SQLite pairs a database with its log by name alone. A backup put where the log of another
// database lies would be read together with that log, and show the other database's records.
func TestBackup_ABackupIsNotPutNextToAnotherDatabasesLog(t *testing.T) {
	dir := newTempDir(t)
	a := openStore(t, dir.path("a.db"), Options{Agent: "a"})
	makeProject(t, a, "A only")
	other := dir.path("b.db")
	b := openStore(t, other, Options{Agent: "b"})
	makeProject(t, b, "B only") // still in b.db-wal, and b stays open

	err := a.Backup(other, true)
	message := wantKind(t, err, ErrorInvalid)
	expect(t, strings.Contains(message, "b.db-wal"), "%s", message)
	// That file can hold the other database's latest records, so nobody is told to remove it.
	expect(t, !strings.Contains(strings.ToLower(message), "remove"), "%s", message)
	expect(t, message == other+" cannot take the backup: "+other+"-wal lies next to it and belongs to a database of that name, which may be open now and may keep its latest records in that file. Choose another name for the backup.", "%s", message)
	// Nothing was replaced: b is what it was, for its own connection and for a new one.
	expect(t, sameStrings(projectNames(t, b), []string{"B only"}), "b's own view: %v", projectNames(t, b))
	expect(t, sameStrings(projectNamesIn(t, other), []string{"B only"}), "a new connection's view")

	// What a database that is gone has left behind counts as well.
	gone := dir.path("gone.db")
	writeFile(t, gone+"-wal", "\x01\x02\x03")
	wantKind(t, a.Backup(gone, false), ErrorInvalid)
	expect(t, !pathExists(gone), "the backup was written next to a stray log")
	writeFile(t, dir.path("stray.db-journal"), "x")
	wantKind(t, a.Backup(dir.path("stray.db"), false), ErrorInvalid)

	// With the other database closed and its files removed, the name is free to take.
	check(t, b.Close())
	for _, suffix := range []string{"-wal", "-shm"} {
		os.Remove(other + suffix)
	}
	check(t, a.Backup(other, true))
	expect(t, sameStrings(projectNamesIn(t, other), []string{"A only"}), "the backup did not replace the file")
}

// The other way round: a backup that is itself named like a log. The database named before
// the suffix would take it for its own log the next time it is written to.
func TestBackup_ABackupIsNotNamedLikeTheLogOfADatabase(t *testing.T) {
	dir := newTempDir(t)
	a := openStore(t, dir.path("a.db"), Options{Agent: "a"})
	makeProject(t, a, "A only")
	other := dir.path("b.db")
	b := openStore(t, other, Options{Agent: "b"})
	makeProject(t, b, "B only")
	check(t, b.Close())
	for _, suffix := range []string{"-wal", "-shm"} {
		os.Remove(other + suffix)
	}

	for name, suffix := range map[string]string{"b.db-wal": "-wal", "b.db-shm": "-shm", "b.db-journal": "-journal", "anything-WAL": "-wal"} {
		target := dir.path(name)
		message := wantKind(t, a.Backup(target, true), ErrorInvalid)
		expect(t, message == target+" cannot take the backup: SQLite reads a file whose name ends in "+suffix+" as part of the database named before it. Choose another name.", "%s: %s", name, message)
		expect(t, !pathExists(target), "%s was written", name)
	}
	// The other database is untouched and can be written to again.
	again := openStore(t, other, Options{Agent: "b"})
	makeProject(t, again, "B second")
	list := projectNames(t, again)
	expect(t, len(list) == 2 && strings.Join(list, ",") != "" && containsString(list, "B only") && containsString(list, "B second"), "projects %v", list)
}

// The unfinished copy is a file the backup made for itself. When the copy fails, that file
// goes and everything else in the folder stays as it was.
func TestBackup_AFailedBackupRemovesOnlyItsOwnUnfinishedFile(t *testing.T) {
	dir := newTempDir(t)
	store := dir.store("tester/1")
	makeProject(t, store, "kept")
	copies := dir.path("copies")
	check(t, os.MkdirAll(copies, 0o755))
	// Files that look like another backup's unfinished copy, and an ordinary neighbour.
	others := []string{"backup.db.partial-00000000", "backup.db.partial-AAAAAAAA", "notes.txt"}
	for _, name := range others {
		writeFile(t, filepath.Join(copies, name), "someone else's")
	}
	check(t, store.Close())
	err := store.Backup(filepath.Join(copies, "backup.db"), false)
	expect(t, wantKind(t, err, ErrorDatabase) == "The store is closed.", "%v", err)
	expect(t, sameStrings(names(t, copies), others), "in the folder: %v", names(t, copies))
	for _, name := range others {
		expect(t, readFile(t, filepath.Join(copies, name)) == "someone else's", "%s was changed", name)
	}
}

func TestBackup_AnInMemoryStoreAndATildeInTheTarget(t *testing.T) {
	dir := newTempDir(t)
	homeOverride = func() string { return dir.folder }
	t.Cleanup(func() { homeOverride = nil })
	store := memoryStore(t, "tester/1")
	makeProject(t, store, "from memory")
	check(t, store.Backup("~/memory.db", false))
	expect(t, sameStrings(projectNamesIn(t, dir.path("memory.db")), []string{"from memory"}), "the backup of an in-memory store")
	// The second backup to the same name is refused, with the name as it was expanded.
	err := store.Backup("~/memory.db", false)
	expect(t, strings.HasSuffix(wantKind(t, err, ErrorInvalid), "memory.db already exists. Choose another name, or remove it first."), "%v", err)
	// Replacing a file that is not there is just writing it.
	check(t, store.Backup(dir.path("fresh.db"), true))
	expect(t, pathExists(dir.path("fresh.db")), "nothing was written")
}
