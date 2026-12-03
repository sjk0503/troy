package core

import (
	"fmt"
	"sort"
	"strings"
	"sync"
	"testing"
)

// Tests/TroyCoreTests/RecordTests.swift

func TestRecord_LimitsAndNULAreRejectedBeforeAnythingIsWritten(t *testing.T) {
	store := memoryStore(t, "a")
	p := makeProject(t, store, "")
	draft := func(change func(*RecordDraft)) RecordDraft {
		d := RecordDraft{ProjectID: p.ID, Kind: KindNote, Title: "ok"}
		change(&d)
		return d
	}
	numbered := func(prefix string, count int) []string {
		list := make([]string, count)
		for index := range list {
			list[index] = fmt.Sprintf("%s%d", prefix, index)
		}
		return list
	}
	manyLinks := make([]LinkDraft, 21)
	for index := range manyLinks {
		manyLinks[index] = LinkDraft{To: int64(index + 1), Relation: RelatesTo}
	}
	cases := []struct {
		name  string
		draft RecordDraft
		kind  ErrorKind
		text  string
	}{
		{"blank title", draft(func(d *RecordDraft) { d.Title = "  " }), ErrorInvalid, "Title must not be empty."},
		{"long title", draft(func(d *RecordDraft) { d.Title = strings.Repeat("t", LimitTitle+1) }), ErrorInvalid, "Title is 241 characters long; the limit is 240."},
		{"long body", draft(func(d *RecordDraft) { d.Body = strings.Repeat("b", LimitBody+1) }), ErrorInvalid, "Body is 100001 characters long; the limit is 100000."},
		{"NUL in title", draft(func(d *RecordDraft) { d.Title = "a\x00b" }), ErrorInvalid, "Title must not contain the character U+0000."},
		{"NUL in body", draft(func(d *RecordDraft) { d.Body = "a\x00b" }), ErrorInvalid, "Body must not contain the character U+0000."},
		{"NUL in tag", draft(func(d *RecordDraft) { d.Tags = []string{"a\x00"} }), ErrorInvalid, "A tag must not contain the character U+0000."},
		{"NUL in path", draft(func(d *RecordDraft) { d.Paths = []string{"a\x00"} }), ErrorInvalid, "A path must not contain the character U+0000."},
		{"too many tags", draft(func(d *RecordDraft) { d.Tags = numbered("t", 21) }), ErrorInvalid, "A record can have at most 20 tags; got 21."},
		{"too many paths", draft(func(d *RecordDraft) { d.Paths = numbered("p", 51) }), ErrorInvalid, "A record can touch at most 50 paths; got 51."},
		{"missing project", RecordDraft{ProjectID: 999, Kind: KindNote, Title: "x"}, ErrorNotFound, "No project #999."},
		{"too many links", draft(func(d *RecordDraft) { d.Title = "x"; d.Links = manyLinks }), ErrorInvalid, "A record can be saved with at most 20 links; got 21."},
		// What Swift's enums could not express is refused as well, before the database sees it.
		{"no kind", draft(func(d *RecordDraft) { d.Kind = "" }), ErrorInvalid, "\"\" is not a record kind. Use task, decision, note, result or prompt."},
		{"unknown kind", draft(func(d *RecordDraft) { d.Kind = "story" }), ErrorInvalid, "\"story\" is not a record kind. Use task, decision, note, result or prompt."},
		{"unknown status", draft(func(d *RecordDraft) { d.Status = "superseded" }), ErrorInvalid, "\"superseded\" is not a status. Use open, doing, done or dropped."},
		{"unknown relation", draft(func(d *RecordDraft) { d.Links = []LinkDraft{{To: 1, Relation: "blocks"}} }), ErrorInvalid,
			"\"blocks\" is not a relation. Use part_of, depends_on, derived_from, supersedes, relates_to or conflicts_with."},
	}
	for _, c := range cases {
		_, err := store.Create(c.draft)
		if message := wantKind(t, err, c.kind); message != c.text {
			t.Errorf("%s: %q", c.name, message)
		}
	}
	expect(t, countSQL(t, store, "SELECT count(*) FROM records") == 0, "something was written")
	// Exactly at the limits is fine.
	must(store.Create(draft(func(d *RecordDraft) {
		d.Title = strings.Repeat("t", LimitTitle)
		d.Body = strings.Repeat("b", LimitBody)
	})))(t)
	_, err := store.Update(1, RecordPatch{Title: Ptr("a\x00b")})
	wantKind(t, err, ErrorInvalid)
	_, err = store.Update(1, RecordPatch{Append: Ptr("a\x00b")})
	expect(t, wantKind(t, err, ErrorInvalid) == "Appended text must not contain the character U+0000.", "%v", err)
	_, err = store.Update(1, RecordPatch{Append: Ptr("more")})
	expect(t, wantKind(t, err, ErrorInvalid) == "Appending 4 characters would make #1 100006 characters long; the limit is 100000.", "%v", err)
	_, err = store.Update(1, RecordPatch{Kind: Ptr(RecordKind("story"))})
	wantKind(t, err, ErrorInvalid)
	_, err = store.Update(1, RecordPatch{Status: Ptr(RecordStatus("closed"))})
	wantKind(t, err, ErrorInvalid)
	expect(t, must(store.Record(1))(t).Rev == 1, "a refused update wrote something")
}

func TestRecord_TagsAndPathsAreNormalizedOnStore(t *testing.T) {
	store := memoryStore(t, "a")
	p := makeProject(t, store, "")
	r := add(t, store, p, "t", RecordDraft{
		Tags: []string{" Swift ", "swift", "", "Core"}, Paths: []string{"./src/", "src/**/*.ts", "docs//a.md", ""},
	})
	expect(t, sameStrings(r.Tags, []string{"Swift", "Core"}), "tags %v", r.Tags)
	expect(t, sameStrings(r.Paths, []string{"src", "docs/a.md"}), "paths %v", r.Paths)
	updated := update(t, store, r.ID, RecordPatch{Tags: Ptr([]string{"core", "Swift"}), Paths: Ptr([]string{"src/x/*"})})
	expect(t, sameStrings(updated.Record.Tags, []string{"core", "Swift"}), "tags %v", updated.Record.Tags)
	expect(t, sameStrings(updated.Record.Paths, []string{"src/x"}), "paths %v", updated.Record.Paths)
	// Slashes are stored as they are, not escaped.
	expect(t, countSQL(t, store, "SELECT count(*) FROM records WHERE paths = '[\"src/x\"]'") == 1, "the stored paths")
	expect(t, countSQL(t, store, "SELECT count(*) FROM records WHERE tags = '[\"core\",\"Swift\"]'") == 1, "the stored tags")
	// A record without tags or paths has empty lists, never nil.
	bare := add(t, store, p, "bare")
	expect(t, bare.Tags != nil && len(bare.Tags) == 0 && bare.Paths != nil && len(bare.Paths) == 0, "%#v %#v", bare.Tags, bare.Paths)
	expect(t, countSQL(t, store, "SELECT count(*) FROM records WHERE tags = '[]' AND paths = '[]'") == 1, "empty lists are stored as []")
	// An empty list in a patch clears; nil leaves alone.
	cleared := update(t, store, r.ID, RecordPatch{Tags: Ptr([]string{})})
	expect(t, len(cleared.Record.Tags) == 0 && sameStrings(cleared.Record.Paths, []string{"src/x"}), "%v %v", cleared.Record.Tags, cleared.Record.Paths)
}

func TestRecord_CreateStoresFieldsAndPreview(t *testing.T) {
	store := memoryStore(t, "codex/1")
	p := makeProject(t, store, "")
	body := "First line\n\n   second    line\t\ttabbed " + strings.Repeat("z", 400)
	r := add(t, store, p, "  Title  ", RecordDraft{Kind: KindDecision, Body: body})
	expect(t, r.Title == "Title", "title %q", r.Title)
	expect(t, r.Body == body, "the body was changed")
	expect(t, r.Rev == 1, "rev %d", r.Rev)
	expect(t, r.Source == "codex/1", "source %q", r.Source)
	expect(t, r.Assignee == nil && r.ClaimedAt == nil, "an open record has no holder")
	expect(t, r.Kind == KindDecision && r.Status == StatusOpen && r.ProjectID == p.ID, "%v %v %v", r.Kind, r.Status, r.ProjectID)
	expect(t, strings.HasPrefix(r.Preview, "First line second line tabbed zzz"), "preview %q", r.Preview)
	expect(t, characterCount(r.Preview) <= LimitPreviewChars, "preview length %d", characterCount(r.Preview))
	expect(t, !strings.Contains(r.Preview, "\n"), "a line break in the preview")
	expect(t, r.CreatedAt.Equal(r.UpdatedAt) && !r.CreatedAt.IsZero(), "created %v updated %v", r.CreatedAt, r.UpdatedAt)
	listed := must(store.List(RecordQuery{ProjectID: &p.ID}))(t)
	expect(t, len(listed) == 1 && listed[0].Preview == r.Preview, "the listed preview")
}

func TestRecord_CreateWithParentAndLinksIsAtomic(t *testing.T) {
	store := memoryStore(t, "a")
	p := makeProject(t, store, "")
	epic := add(t, store, p, "Epic")
	dep := add(t, store, p, "Dependency")
	saved := must(store.Create(RecordDraft{
		ProjectID: p.ID, Kind: KindTask, Title: "Child", Parent: &epic.ID,
		Links: []LinkDraft{{To: dep.ID, Relation: DependsOn, Note: "needs it"}, {To: epic.ID, Relation: PartOf}},
	}))(t)
	expect(t, len(saved.Links) == 2, "links %v", saved.Links)
	relations := map[Relation]bool{}
	for _, made := range saved.Links {
		relations[made.Relation] = true
	}
	expect(t, len(relations) == 2 && relations[PartOf] && relations[DependsOn], "relations %v", relations)
	expect(t, len(saved.Advisories) == 1 && saved.Advisories[0].Kind == AdvisoryUnfinishedDependency, "advisories %v", saved.Advisories)

	before := countSQL(t, store, "SELECT count(*) FROM records")
	linksBefore := countSQL(t, store, "SELECT count(*) FROM links")
	signals := store.SignalsPosted()
	_, err := store.Create(RecordDraft{
		ProjectID: p.ID, Kind: KindTask, Title: "Broken", Parent: &epic.ID, Links: []LinkDraft{{To: 9999, Relation: RelatesTo}},
	})
	expect(t, wantKind(t, err, ErrorNotFound) == "No record #9999.", "%v", err)
	expect(t, countSQL(t, store, "SELECT count(*) FROM records") == before, "the record stayed")
	expect(t, countSQL(t, store, "SELECT count(*) FROM links") == linksBefore, "a link stayed")
	expect(t, store.SignalsPosted() == signals, "a failed save signalled a change")
	expect(t, len(must(store.Search(SearchQuery{Text: "Broken"}))(t)) == 0, "the index kept the record")
}

func TestRecord_IdenticalRecordFromTheSameAgentWithinTheWindowIsReturned(t *testing.T) {
	dir := newTempDir(t)
	a := dir.store("agent-a")
	b := dir.store("agent-b")
	p := makeProject(t, a, "")
	same := RecordDraft{ProjectID: p.ID, Kind: KindNote, Title: "Same", Body: "text"}
	first := must(a.Create(same))(t)
	expect(t, !first.Deduplicated, "the first save")
	signals := a.SignalsPosted()
	second := must(a.Create(same))(t)
	expect(t, second.Deduplicated, "the repeat was stored again")
	expect(t, second.Record.ID == first.Record.ID, "the repeat is another record")
	expect(t, a.SignalsPosted() == signals, "a repeat that writes nothing signalled a change")
	// Another agent, another body or another kind is a different record.
	expect(t, !must(b.Create(same))(t).Deduplicated, "another agent")
	other := same
	other.Body = "other"
	expect(t, !must(a.Create(other))(t).Deduplicated, "another body")
	other = same
	other.Kind = KindTask
	expect(t, !must(a.Create(other))(t).Deduplicated, "another kind")
	expect(t, countSQL(t, a, "SELECT count(*) FROM records") == 4, "four records")
	// Outside the window it is stored again.
	runSQL(t, a, fmt.Sprintf("UPDATE records SET created_at = created_at - %d WHERE id = %d", (LimitDedupeWindowSeconds+5)*1000, first.Record.ID))
	expect(t, !must(a.Create(same))(t).Deduplicated, "outside the window")
}

func TestRecord_UpdateThatChangesNothingWritesNothing(t *testing.T) {
	store := memoryStore(t, "a")
	p := makeProject(t, store, "")
	r := add(t, store, p, "Title", RecordDraft{Body: "body", Tags: []string{"x"}, Paths: []string{"src"}})
	signals := store.SignalsPosted()
	result := update(t, store, r.ID, RecordPatch{
		Title: Ptr("Title"), Body: Ptr("body"), Kind: Ptr(KindTask), Status: Ptr(StatusOpen),
		Tags: Ptr([]string{"x"}), Paths: Ptr([]string{"./src/"}), ProjectID: &p.ID,
	})
	expect(t, !result.Changed, "nothing changed, yet it says so")
	expect(t, result.Record.Rev == 1, "rev %d", result.Record.Rev)
	expect(t, result.Record.UpdatedAt.Equal(r.UpdatedAt), "updatedAt moved")
	expect(t, result.MovedFrom == nil, "moved")
	expect(t, len(must(store.Versions(r.ID, LimitVersionKeep))(t)) == 0, "a version was written")
	expect(t, !update(t, store, r.ID, RecordPatch{}).Changed, "an empty patch")
	expect(t, !update(t, store, r.ID, RecordPatch{Append: Ptr("")}).Changed, "appending nothing")
	expect(t, store.SignalsPosted() == signals, "a signal without a change")
}

func TestRecord_VersionsHoldOnlyThePreviousValuesOfChangedFields(t *testing.T) {
	store := memoryStore(t, "writer")
	p := makeProject(t, store, "")
	other := makeProject(t, store, "other")
	r := add(t, store, p, "First", RecordDraft{Body: "body one", Tags: []string{"t"}, Paths: []string{"src"}})

	renamed := update(t, store, r.ID, RecordPatch{Title: Ptr("Second")})
	expect(t, renamed.Changed, "the rename")
	expect(t, renamed.Record.Rev == 2, "rev %d", renamed.Record.Rev)
	update(t, store, r.ID, RecordPatch{Status: Ptr(StatusDone), Tags: Ptr([]string{"t", "u"})})
	update(t, store, r.ID, RecordPatch{Append: Ptr("more"), ProjectID: &other.ID})

	versions := must(store.Versions(r.ID, LimitVersionKeep))(t)
	if len(versions) != 3 {
		t.Fatalf("%d versions", len(versions))
	}
	// Newest first.
	third, second, first := versions[0], versions[1], versions[2]
	expect(t, first.Rev == 1 && second.Rev == 2 && third.Rev == 3, "revs %d %d %d", first.Rev, second.Rev, third.Rev)
	expect(t, first.Title != nil && *first.Title == "First" && first.Body == nil && first.Status == nil && first.Tags == nil, "first: %+v", first)
	expect(t, second.Status != nil && *second.Status == StatusOpen && second.Tags != nil && sameStrings(*second.Tags, []string{"t"}) &&
		second.Title == nil && second.Body == nil, "second: %+v", second)
	expect(t, third.Body != nil && *third.Body == "body one" && third.ProjectID != nil && *third.ProjectID == p.ID && third.Status == nil, "third: %+v", third)
	expect(t, first.Actor == "writer" && first.RecordID == r.ID, "actor %q", first.Actor)
	expect(t, first.Kind == nil && first.Paths == nil && first.Assignee == nil && first.ProjectID == nil, "unchanged fields are not set: %+v", first)
	current := must(store.Record(r.ID))(t)
	expect(t, current.Body == "body one\n\nmore", "body %q", current.Body)
	expect(t, current.ProjectID == other.ID, "project %d", current.ProjectID)
	expect(t, current.Rev == 4, "rev %d", current.Rev)
	_, err := store.Versions(12345, LimitVersionKeep)
	expect(t, wantKind(t, err, ErrorNotFound) == "No record #12345.", "%v", err)

	// Kind and paths are kept the same way, and an emptied list is an empty list, not nothing.
	update(t, store, r.ID, RecordPatch{Kind: Ptr(KindNote), Paths: Ptr([]string{})})
	update(t, store, r.ID, RecordPatch{Paths: Ptr([]string{"lib"})})
	versions = must(store.Versions(r.ID, 2))(t)
	expect(t, versions[1].Kind != nil && *versions[1].Kind == KindTask && versions[1].Paths != nil && sameStrings(*versions[1].Paths, []string{"src"}), "%+v", versions[1])
	expect(t, versions[0].Paths != nil && len(*versions[0].Paths) == 0 && versions[0].Kind == nil, "%+v", versions[0])
}

func TestRecord_AtMostVersionKeepVersionsAreKept(t *testing.T) {
	store := memoryStore(t, "a")
	p := makeProject(t, store, "")
	r := add(t, store, p, "v0")
	for index := 1; index <= LimitVersionKeep+12; index++ {
		update(t, store, r.ID, RecordPatch{Title: Ptr(fmt.Sprintf("v%d", index))})
	}
	expect(t, countSQL(t, store, fmt.Sprintf("SELECT count(*) FROM record_versions WHERE record_id = %d", r.ID)) == LimitVersionKeep, "kept versions")
	versions := must(store.Versions(r.ID, LimitVersionKeep))(t)
	expect(t, len(versions) == LimitVersionKeep, "%d versions", len(versions))
	expect(t, versions[0].Title != nil && *versions[0].Title == fmt.Sprintf("v%d", LimitVersionKeep+11), "the newest version")
	expect(t, len(must(store.Versions(r.ID, 3))(t)) == 3, "a limit of three")
	expect(t, len(must(store.Versions(r.ID, 1000))(t)) == LimitVersionKeep, "a limit above what is kept")
	expect(t, len(must(store.Versions(r.ID, 0))(t)) == 0 && len(must(store.Versions(r.ID, -5))(t)) == 0, "no limit, no versions")
}

func TestRecord_UpdatedAtIncreasesStrictlyAndUpdatedByIsRecorded(t *testing.T) {
	store := memoryStore(t, "a")
	p := makeProject(t, store, "")
	last := add(t, store, p, "x").UpdatedAt
	for index := 0; index < 5; index++ {
		next := update(t, store, 1, RecordPatch{Title: Ptr(fmt.Sprintf("x%d", index))}).Record.UpdatedAt
		expect(t, next.After(last), "update %d did not move the time on", index)
		last = next
	}
	// Even when the stored time is in the future.
	runSQL(t, store, "UPDATE records SET updated_at = updated_at + 600000")
	future := must(store.Record(1))(t).UpdatedAt
	bumped := update(t, store, 1, RecordPatch{Title: Ptr("later")}).Record.UpdatedAt
	expect(t, bumped.After(future), "the time went back")
	runSQL(t, store, "SELECT 1")
	expect(t, countSQL(t, store, "SELECT count(*) FROM records WHERE updated_by = 'a'") == 1, "updated_by")
}

func TestRecord_ExpectedRevisionMustMatch(t *testing.T) {
	store := memoryStore(t, "a")
	p := makeProject(t, store, "")
	r := add(t, store, p, "x")
	expect(t, update(t, store, r.ID, RecordPatch{Title: Ptr("y"), ExpectedRev: Ptr(1)}).Record.Rev == 2, "the matching revision")
	_, err := store.Update(r.ID, RecordPatch{Title: Ptr("z"), ExpectedRev: Ptr(1)})
	expect(t, wantKind(t, err, ErrorConflict) ==
		fmt.Sprintf("#%d changed since you read it (it is at revision 2, you expected 1). Read it again and redo the change.", r.ID), "%v", err)
	expect(t, must(store.Record(r.ID))(t).Title == "y", "the stale change was written")
	_, err = store.Update(777, RecordPatch{Title: Ptr("z")})
	expect(t, wantKind(t, err, ErrorNotFound) == "No record #777.", "%v", err)
}

func TestRecord_BodyAndAppendTogetherAreInvalid(t *testing.T) {
	store := memoryStore(t, "a")
	p := makeProject(t, store, "")
	r := add(t, store, p, "x", RecordDraft{Body: "keep"})
	_, err := store.Update(r.ID, RecordPatch{Body: Ptr("a"), Append: Ptr("b")})
	expect(t, wantKind(t, err, ErrorInvalid) == "Pass either body (replace the text) or append (add to it), not both.", "%v", err)
	expect(t, must(store.Record(r.ID))(t).Body == "keep", "the body changed")
	empty := add(t, store, p, "empty")
	expect(t, update(t, store, empty.ID, RecordPatch{Append: Ptr("first")}).Record.Body == "first", "appending to nothing")
	expect(t, update(t, store, empty.ID, RecordPatch{Append: Ptr("second")}).Record.Body == "first\n\nsecond", "appending to something")
	// Replacing the body with what it is changes nothing; with something else it does.
	expect(t, !update(t, store, r.ID, RecordPatch{Body: Ptr("keep")}).Changed, "the same body")
	expect(t, update(t, store, r.ID, RecordPatch{Body: Ptr("")}).Record.Body == "", "an emptied body")
}

func TestRecord_AppendOverTheLimitIsRejected(t *testing.T) {
	store := memoryStore(t, "a")
	p := makeProject(t, store, "")
	r := add(t, store, p, "x", RecordDraft{Body: strings.Repeat("b", LimitBody-5)})
	_, err := store.Update(r.ID, RecordPatch{Append: Ptr("123456")})
	expect(t, wantKind(t, err, ErrorInvalid) ==
		fmt.Sprintf("Appending 6 characters would make #%d 100003 characters long; the limit is 100000.", r.ID), "%v", err)
	expect(t, must(store.Record(r.ID))(t).Rev == 1, "something was written")
	body := update(t, store, r.ID, RecordPatch{Append: Ptr("123")}).Record.Body
	expect(t, characterCount(body) == LimitBody-5+2+3, "length %d", characterCount(body))
}

func TestRecord_MovingARecordToAnotherProject(t *testing.T) {
	store := memoryStore(t, "a")
	a := makeProject(t, store, "a")
	b := makeProject(t, store, "b")
	r := add(t, store, a, "moving")
	moved := update(t, store, r.ID, RecordPatch{ProjectID: &b.ID})
	expect(t, moved.Record.ProjectID == b.ID && moved.MovedFrom != nil && *moved.MovedFrom == a.ID, "%+v", moved)
	expect(t, len(must(store.List(RecordQuery{ProjectID: &a.ID}))(t)) == 0, "still listed in the old project")
	expect(t, sameIDs(summaryIDs(must(store.List(RecordQuery{ProjectID: &b.ID}))(t)), []int64{r.ID}), "not listed in the new project")
	_, err := store.Update(r.ID, RecordPatch{ProjectID: Ptr(int64(999))})
	expect(t, wantKind(t, err, ErrorNotFound) == "No project #999.", "%v", err)
}

func TestRecord_TwoStoresAppendingToTheSameRecordKeepBothTexts(t *testing.T) {
	dir := newTempDir(t)
	one := dir.store("one")
	two := dir.store("two")
	p := makeProject(t, one, "")
	r := add(t, one, p, "shared", RecordDraft{Body: "start"})
	update(t, one, r.ID, RecordPatch{Append: Ptr("from one")})
	update(t, two, r.ID, RecordPatch{Append: Ptr("from two")})
	update(t, one, r.ID, RecordPatch{Append: Ptr("again one")})
	body := must(two.Record(r.ID))(t).Body
	expect(t, body == "start\n\nfrom one\n\nfrom two\n\nagain one", "body %q", body)
	// Many concurrent appends from two stores on two goroutines.
	var writers sync.WaitGroup
	for _, store := range []*Store{one, two} {
		writers.Add(1)
		go func(store *Store) {
			defer writers.Done()
			for index := 0; index < 20; index++ {
				store.Update(r.ID, RecordPatch{Append: Ptr(fmt.Sprintf("%s-%d", store.Agent(), index))})
			}
		}(store)
	}
	writers.Wait()
	final := must(one.Record(r.ID))(t).Body
	for _, name := range []string{"one", "two"} {
		for index := 0; index < 20; index++ {
			// Each is its own paragraph: no append was lost or cut into another.
			if piece := fmt.Sprintf("\n\n%s-%d", name, index); strings.Count(final, piece+"\n\n") != 1 && !strings.HasSuffix(final, piece) {
				t.Errorf("%s-%d is missing from the body", name, index)
			}
		}
	}
	expect(t, must(one.Record(r.ID))(t).Rev == 4+40, "rev %d", must(one.Record(r.ID))(t).Rev)
}

func TestRecord_ListFiltersSortsAndPages(t *testing.T) {
	store := memoryStore(t, "a")
	p := makeProject(t, store, "")
	q := makeProject(t, store, "q")
	t1 := add(t, store, p, "task one", RecordDraft{Tags: []string{"Alpha"}})
	n1 := add(t, store, p, "note one", RecordDraft{Kind: KindNote, Status: StatusDone})
	t2 := add(t, store, p, "task two", RecordDraft{Status: StatusDoing, Tags: []string{"beta"}})
	add(t, store, q, "elsewhere")
	runSQL(t, store, "UPDATE records SET created_at = id * 1000, updated_at = id * 1000")
	update(t, store, t1.ID, RecordPatch{Title: Ptr("task one edited")})
	list := func(query RecordQuery) []int64 { return summaryIDs(must(store.List(query))(t)) }
	expect(t, sameIDs(list(RecordQuery{ProjectID: &p.ID}), []int64{t1.ID, t2.ID, n1.ID}), "by update: %v", list(RecordQuery{ProjectID: &p.ID}))
	expect(t, sameIDs(list(RecordQuery{ProjectID: &p.ID, Sort: SortCreatedDescending}), []int64{t2.ID, n1.ID, t1.ID}), "by creation")
	expect(t, sameIDs(list(RecordQuery{ProjectID: &p.ID, Sort: SortUpdatedDescending}), []int64{t1.ID, t2.ID, n1.ID}), "by update, said aloud")
	expect(t, len(list(RecordQuery{})) == 4, "every project")
	expect(t, sameIDs(list(RecordQuery{ProjectID: &p.ID, Kinds: []RecordKind{KindNote}}), []int64{n1.ID}), "notes")
	expect(t, sameIDs(list(RecordQuery{ProjectID: &p.ID, Kinds: []RecordKind{KindNote, KindTask, KindNote}, Statuses: []RecordStatus{StatusOpen, StatusDoing}}),
		[]int64{t1.ID, t2.ID}), "kinds and statuses")
	expect(t, sameIDs(list(RecordQuery{ProjectID: &p.ID, Tag: "ALPHA"}), []int64{t1.ID}), "a tag, without case")
	expect(t, sameIDs(list(RecordQuery{ProjectID: &p.ID, Tag: "  alpha "}), []int64{t1.ID}), "a tag, trimmed")
	expect(t, sameIDs(list(RecordQuery{ProjectID: &p.ID, Limit: 1, Offset: 1}), []int64{t2.ID}), "paging")
	// The Swift test asks for a limit of 0 and gets nothing. Here 0 stands for the default of
	// 200 (Swift's default argument), and a negative limit is what lists nothing.
	expect(t, len(list(RecordQuery{Limit: -1})) == 0, "a negative limit")
	expect(t, len(list(RecordQuery{Limit: 0})) == 4, "the default limit")
	expect(t, len(list(RecordQuery{Offset: -3})) == 4, "a negative offset is none")
	expect(t, len(list(RecordQuery{ProjectID: Ptr(int64(0))})) == 0, "project 0 is a project that does not exist, not every project")
	tags := must(store.Tags(&p.ID))(t)
	var tagNames []string
	for _, tag := range tags {
		tagNames = append(tagNames, tag.Tag)
	}
	sort.Strings(tagNames)
	expect(t, sameStrings(tagNames, []string{"Alpha", "beta"}), "tags %v", tagNames)
	expect(t, len(must(store.Tags(nil))(t)) == 2, "tags of every project")
}

func TestRecord_TheDefaultListLimitIsTwoHundred(t *testing.T) {
	store := openStore(t, ":memory:", Options{Agent: "a", NoSearchIndex: true})
	p := makeProject(t, store, "")
	check(t, store.seed(p, 1100))
	expect(t, len(must(store.List(RecordQuery{}))(t)) == DefaultListLimit, "the default")
	expect(t, len(must(store.List(RecordQuery{Limit: 5000}))(t)) == LimitListLimit, "the ceiling")
	expect(t, len(must(store.List(RecordQuery{Limit: 7}))(t)) == 7, "a given limit")
	expect(t, len(must(store.List(RecordQuery{Limit: 300, Offset: 1000}))(t)) == 100, "the last page")
}

func TestRecord_TagsAreCountedWithoutCase(t *testing.T) {
	store := memoryStore(t, "a")
	p := makeProject(t, store, "")
	q := makeProject(t, store, "q")
	add(t, store, p, "one", RecordDraft{Tags: []string{"Sync", "ui"}})
	add(t, store, p, "two", RecordDraft{Tags: []string{"sync"}})
	add(t, store, p, "three", RecordDraft{Tags: []string{"SYNC", "api"}})
	add(t, store, q, "four", RecordDraft{Tags: []string{"ui"}})
	tags := must(store.Tags(&p.ID))(t)
	if len(tags) != 3 || tags[0].Count != 3 || !strings.EqualFold(tags[0].Tag, "sync") {
		t.Fatalf("%+v", tags)
	}
	// Most used first, then by name.
	expect(t, tags[1] == TagCount{Tag: "api", Count: 1} && tags[2] == TagCount{Tag: "ui", Count: 1}, "%+v", tags)
	all := must(store.Tags(nil))(t)
	expect(t, len(all) == 3 && all[1] == TagCount{Tag: "ui", Count: 2}, "%+v", all)
}

func TestRecord_DeleteRemovesTheRecordWithItsLinksAndVersions(t *testing.T) {
	store := memoryStore(t, "a")
	p := makeProject(t, store, "")
	a := add(t, store, p, "a")
	b := add(t, store, p, "b")
	link(t, store, a.ID, b.ID, DependsOn)
	update(t, store, a.ID, RecordPatch{Title: Ptr("a2")})
	check(t, store.Delete(a.ID))
	_, err := store.Record(a.ID)
	expect(t, wantKind(t, err, ErrorNotFound) == fmt.Sprintf("No record #%d.", a.ID), "%v", err)
	expect(t, len(must(store.Links(b.ID))(t)) == 0, "a link stayed")
	expect(t, countSQL(t, store, "SELECT count(*) FROM record_versions") == 0, "a version stayed")
	wantKind(t, store.Delete(a.ID), ErrorNotFound)
	runSQL(t, store, "INSERT INTO records_fts(records_fts) VALUES('integrity-check')")
}
