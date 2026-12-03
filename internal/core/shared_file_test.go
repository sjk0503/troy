package core

import (
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
)

// Tests/TroyCoreTests/SharedFileTests.swift

func TestSharedFile_AWriteThroughOneStoreIsVisibleThroughTheOther(t *testing.T) {
	dir := newTempDir(t)
	writer := dir.store("writer")
	reader := dir.store("reader")
	before := must(reader.DataVersion())(t)
	p := makeProject(t, writer, "shared")
	r := add(t, writer, p, "seen by both", RecordDraft{Body: "hello"})
	expect(t, must(reader.Project(p.ID))(t).Name == "shared", "the project is not seen")
	expect(t, must(reader.Record(r.ID))(t).Title == "seen by both", "the record is not seen")
	expect(t, sameIDs(hitIDs(must(reader.Search(SearchQuery{Text: "hello"}))(t)), []int64{r.ID}), "the record is not found")
	after := must(reader.DataVersion())(t)
	expect(t, after != before, "the data version did not change")
	// A read does not change it, a further write does.
	expect(t, must(reader.DataVersion())(t) == after, "a read changed the data version")
	update(t, writer, r.ID, RecordPatch{Title: Ptr("again")})
	expect(t, must(reader.DataVersion())(t) != after, "a write did not change the data version")
	// The writer's own commits do not change its own counter.
	own := must(writer.DataVersion())(t)
	update(t, writer, r.ID, RecordPatch{Title: Ptr("third")})
	expect(t, must(writer.DataVersion())(t) == own, "the writer's own commit changed its data version")
}

func TestSharedFile_EachCommittedWritePostsExactlyOneSignal(t *testing.T) {
	store := memoryStore(t, "a")
	expected := 0
	called := 0
	store.OnChange(func() { called++ })
	verify := func(label string, wrote bool) {
		t.Helper()
		if wrote {
			expected++
		}
		if store.SignalsPosted() != expected {
			t.Errorf("%s: %d signals, want %d", label, store.SignalsPosted(), expected)
		}
		if called != expected {
			t.Errorf("%s: the listener was called %d times, want %d", label, called, expected)
		}
	}
	p := must(store.CreateProject("p", "", nil))(t)
	verify("createProject", true)
	must(store.UpdateProject(p.ID, ProjectPatch{Summary: Ptr("s")}))(t)
	verify("updateProject", true)
	must(store.UpdateProject(p.ID, ProjectPatch{Summary: Ptr("s")}))(t)
	verify("noop updateProject", false)
	a := add(t, store, p, "a")
	verify("create", true)
	b := must(store.Create(RecordDraft{ProjectID: p.ID, Kind: KindTask, Title: "b", Parent: &a.ID, Links: []LinkDraft{{To: a.ID, Relation: DependsOn}}}))(t).Record
	verify("create with links", true)
	update(t, store, a.ID, RecordPatch{Title: Ptr("a2")})
	verify("update", true)
	update(t, store, a.ID, RecordPatch{Title: Ptr("a2")})
	verify("noop update", false)
	link(t, store, a.ID, b.ID, RelatesTo)
	verify("link", true)
	link(t, store, a.ID, b.ID, RelatesTo)
	verify("repeat link", false)
	link(t, store, a.ID, b.ID, RelatesTo, "why")
	verify("link note", true)
	must(store.Unlink(a.ID, b.ID, RelatesTo))(t)
	verify("unlink", true)
	must(store.Unlink(a.ID, b.ID, RelatesTo))(t)
	verify("unlink none", false)
	store.Link(a.ID, a.ID, PartOf, "")
	verify("failed link", false)
	check(t, store.Delete(b.ID))
	verify("delete", true)
	check(t, store.DeleteProject(p.ID))
	verify("deleteProject", true)
	// Reads never signal.
	must(store.Projects(false))(t)
	must(store.Search(SearchQuery{Text: "x"}))(t)
	verify("reads", false)
}

// The Swift test listened for the Darwin notification every committed write posted. That
// notification is gone: a process learns of its own store's writes through OnChange, and of
// everybody else's through DataVersion. Both are checked here.
func TestSharedFile_ObserversAreNotified(t *testing.T) {
	dir := newTempDir(t)
	store := dir.store("a")
	other := dir.store("b")

	var first, second atomic.Int32
	removeFirst := store.OnChange(func() { first.Add(1) })
	// A listener is called after the write is committed and the lock released: it can read
	// what was written, through this store or another one, and may write itself.
	var seen []string
	wroteItself := false
	store.OnChange(func() {
		second.Add(1)
		projects, err := store.Projects(false)
		if err != nil {
			t.Errorf("a listener cannot read the store: %v", err)
			return
		}
		seen = append(seen, fmt.Sprint(len(projects)))
		if count := countSQL(t, other, "SELECT count(*) FROM projects"); count != len(projects) {
			t.Errorf("the write was not committed when the listener ran: %d and %d projects", count, len(projects))
		}
		if !wroteItself {
			wroteItself = true
			if _, err := store.CreateProject("made by the listener", "", nil); err != nil {
				t.Errorf("a listener cannot write: %v", err)
			}
		}
	})
	before := must(other.DataVersion())(t)
	must(store.CreateProject("signal", "", nil))(t)
	// Two writes, the test's and the listener's own, and both listeners heard both.
	expect(t, first.Load() == 2 && second.Load() == 2, "listeners were called %d and %d times", first.Load(), second.Load())
	expect(t, len(seen) == 2 && seen[0] == "1" && seen[1] == "2" || len(seen) == 2 && seen[0] == "2" && seen[1] == "1", "what the listener saw: %v", seen)
	expect(t, must(other.DataVersion())(t) != before, "another store does not see the change in the data version")

	// Writes of another store are not reported to this store's listeners.
	must(other.CreateProject("from the other store", "", nil))(t)
	expect(t, first.Load() == 2, "a write of another store called the listener")
	// A removed listener is not called again; the others still are.
	removeFirst()
	removeFirst()
	must(store.CreateProject("after removing", "", nil))(t)
	expect(t, first.Load() == 2 && second.Load() == 3, "after removing: %d and %d", first.Load(), second.Load())
	// A write that fails or changes nothing reports nothing.
	store.CreateProject("signal", "", nil)
	must(store.UpdateProject(1, ProjectPatch{}))(t)
	expect(t, second.Load() == 3, "a write that wrote nothing called the listener")
}

// Listeners are called from whichever goroutine wrote, one call per write.
func TestSharedFile_ListenersHearEveryWriteOfManyGoroutines(t *testing.T) {
	store := memoryStore(t, "a")
	p := makeProject(t, store, "")
	var heard atomic.Int32
	store.OnChange(func() { heard.Add(1) })
	var writers sync.WaitGroup
	for writer := 0; writer < 8; writer++ {
		writers.Add(1)
		go func(writer int) {
			defer writers.Done()
			for index := 0; index < 25; index++ {
				if _, err := store.Create(RecordDraft{ProjectID: p.ID, Kind: KindNote, Title: fmt.Sprintf("note %d of %d", index, writer)}); err != nil {
					t.Errorf("writer %d: %v", writer, err)
				}
			}
		}(writer)
	}
	writers.Wait()
	expect(t, heard.Load() == 200, "the listener heard %d of 200 writes", heard.Load())
	expect(t, store.SignalsPosted() == 201, "%d signals", store.SignalsPosted())
	expect(t, countSQL(t, store, "SELECT count(*) FROM records") == 200, "records")
}

func TestSharedFile_BusyWritersTakeTurns(t *testing.T) {
	dir := newTempDir(t)
	one := dir.store("one")
	two := dir.store("two")
	p := makeProject(t, one, "")
	var failures atomic.Int32
	var writers sync.WaitGroup
	for _, store := range []*Store{one, two} {
		writers.Add(1)
		go func(store *Store) {
			defer writers.Done()
			for index := 0; index < 40; index++ {
				if _, err := store.Create(RecordDraft{ProjectID: p.ID, Kind: KindNote, Title: fmt.Sprintf("%s %d", store.Agent(), index)}); err != nil {
					failures.Add(1)
				}
			}
		}(store)
	}
	writers.Wait()
	expect(t, failures.Load() == 0, "%d writes failed", failures.Load())
	expect(t, countSQL(t, one, "SELECT count(*) FROM records") == 80, "records")
	runSQL(t, one, "INSERT INTO records_fts(records_fts) VALUES('integrity-check')")
}
