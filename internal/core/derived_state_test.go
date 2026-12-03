package core

import (
	"testing"
)

// Tests/TroyCoreTests/DerivedStateTests.swift (DerivedStateTests and AdvisoryTests)

func TestDerivedState_SupersededIsDerivedFromLinksAndNeverChangesStatus(t *testing.T) {
	store := memoryStore(t, "a")
	p := makeProject(t, store, "")
	a := add(t, store, p, "A: old plan", RecordDraft{Kind: KindDecision, Status: StatusDoing})
	b := add(t, store, p, "B: new plan", RecordDraft{Kind: KindDecision})
	c := add(t, store, p, "C: newer plan", RecordDraft{Kind: KindDecision})
	revision := must(store.Record(a.ID))(t).Rev

	link(t, store, b.ID, a.ID, Supersedes)
	link(t, store, c.ID, a.ID, Supersedes)
	current := must(store.Record(a.ID))(t)
	expect(t, current.IsSuperseded, "A is not superseded")
	expect(t, current.Status == StatusDoing, "the status changed to %s", current.Status)
	expect(t, !must(store.Record(b.ID))(t).IsSuperseded, "B is superseded")
	standing := summaryIDs(must(store.List(RecordQuery{ProjectID: &p.ID, ExcludeSuperseded: true}))(t))
	expect(t, !idSet(standing)[a.ID] && len(standing) == 2, "the list without superseded records: %v", standing)
	everything := summaryIDs(must(store.List(RecordQuery{ProjectID: &p.ID}))(t))
	expect(t, idSet(everything)[a.ID], "the full list: %v", everything)

	expect(t, must(store.Unlink(b.ID, a.ID, Supersedes))(t), "unlink B")
	current = must(store.Record(a.ID))(t)
	expect(t, current.IsSuperseded, "one link is left, yet A is not superseded")
	expect(t, current.Status == StatusDoing, "status %s", current.Status)

	expect(t, must(store.Unlink(c.ID, a.ID, Supersedes))(t), "unlink C")
	current = must(store.Record(a.ID))(t)
	expect(t, !current.IsSuperseded, "no link is left, yet A is superseded")
	expect(t, current.Status == StatusDoing, "status %s", current.Status)
	expect(t, current.Assignee != nil && *current.Assignee == "a", "assignee %v", current.Assignee)
	expect(t, current.Rev == revision, "links changed the revision")
	expect(t, len(must(store.Versions(a.ID, LimitVersionKeep))(t)) == 0, "links wrote a version")
	// A symmetric or other relation does not supersede.
	link(t, store, b.ID, a.ID, DerivedFrom)
	expect(t, !must(store.Record(a.ID))(t).IsSuperseded, "derived_from superseded")
}

func TestAdvisory_EqualPathsOverlap(t *testing.T) {
	dir := newTempDir(t)
	mine := dir.store("me/1")
	theirs := dir.store("them/2")
	p := makeProject(t, mine, "")
	busy := add(t, theirs, p, "their work", RecordDraft{Status: StatusDoing, Paths: []string{"src/Store.swift"}})
	saved := must(mine.Create(RecordDraft{ProjectID: p.ID, Kind: KindTask, Title: "my work", Paths: []string{"./src/Store.swift"}}))(t)
	if len(saved.Advisories) != 1 {
		t.Fatalf("%d advisories", len(saved.Advisories))
	}
	advisory := saved.Advisories[0]
	expect(t, advisory.Kind == AdvisoryPathOverlap, "kind %s", advisory.Kind)
	expect(t, advisory.Other.ID == busy.ID, "other #%d", advisory.Other.ID)
	expect(t, advisory.Detail == "src/Store.swift", "detail %q", advisory.Detail)
	// Claiming it keeps the advisory and reads the same from the other side.
	claimed := update(t, mine, saved.Record.ID, RecordPatch{Status: Ptr(StatusDoing)})
	expect(t, len(claimed.Advisories) == 1 && claimed.Advisories[0].Other.ID == busy.ID, "after the claim: %+v", claimed.Advisories)
	fromTheirs := must(theirs.Advisories(busy.ID))(t)
	expect(t, len(fromTheirs) == 1 && fromTheirs[0].Other.ID == saved.Record.ID, "from the other side: %+v", fromTheirs)
	expect(t, len(must(theirs.Detail(busy.ID))(t).Advisories) == 1, "in the detail")
}

func TestAdvisory_AncestorFolderAndCutBackGlobOverlap(t *testing.T) {
	dir := newTempDir(t)
	mine := dir.store("me/1")
	theirs := dir.store("them/2")
	p := makeProject(t, mine, "")
	add(t, theirs, p, "folder work", RecordDraft{Status: StatusDoing, Paths: []string{"src"}})
	nested := add(t, mine, p, "nested", RecordDraft{Paths: []string{"src/core/a.swift"}})
	advisories := must(mine.Advisories(nested.ID))(t)
	expect(t, len(advisories) == 1 && advisories[0].Detail == "src/core/a.swift", "%+v", advisories)
	glob := add(t, mine, p, "glob", RecordDraft{Paths: []string{"src/**/*.swift"}})
	expect(t, sameStrings(glob.Paths, []string{"src"}), "paths %v", glob.Paths)
	advisories = must(mine.Advisories(glob.ID))(t)
	expect(t, len(advisories) == 1 && advisories[0].Kind == AdvisoryPathOverlap, "%+v", advisories)
	sibling := add(t, mine, p, "sibling", RecordDraft{Paths: []string{"srcs/other.swift", "docs"}})
	expect(t, len(must(mine.Advisories(sibling.ID))(t)) == 0, "a sibling folder overlaps")
	// Another project is never compared.
	q := makeProject(t, mine, "elsewhere")
	far := add(t, mine, q, "far", RecordDraft{Paths: []string{"src"}})
	expect(t, len(must(mine.Advisories(far.ID))(t)) == 0, "another project overlaps")
}

func TestAdvisory_NoAdvisoryForTheSameAgentOrFinishedRecords(t *testing.T) {
	dir := newTempDir(t)
	mine := dir.store("me/1")
	again := dir.store("me/1")
	theirs := dir.store("them/2")
	p := makeProject(t, mine, "")
	own := add(t, mine, p, "own", RecordDraft{Status: StatusDoing, Paths: []string{"src"}})
	sameLabel := add(t, again, p, "same label", RecordDraft{Paths: []string{"src/a"}})
	expect(t, len(must(again.Advisories(sameLabel.ID))(t)) == 0, "the same agent collides with itself")
	expect(t, len(must(mine.Advisories(own.ID))(t)) == 0, "a record collides with itself")

	held := add(t, theirs, p, "theirs", RecordDraft{Status: StatusDoing, Paths: []string{"lib"}})
	finished := add(t, mine, p, "finished", RecordDraft{Status: StatusDone, Paths: []string{"lib"}})
	expect(t, len(must(mine.Advisories(finished.ID))(t)) == 0, "a finished record has advisories")
	dropped := add(t, mine, p, "dropped", RecordDraft{Status: StatusDropped, Paths: []string{"lib"}})
	expect(t, len(must(mine.Advisories(dropped.ID))(t)) == 0, "a dropped record has advisories")
	open := add(t, mine, p, "open", RecordDraft{Paths: []string{"lib/x"}})
	advisories := must(mine.Advisories(open.ID))(t)
	expect(t, len(advisories) == 1 && advisories[0].Other.ID == held.ID, "%+v", advisories)
	// Once the other work is finished it no longer collides.
	update(t, theirs, held.ID, RecordPatch{Status: Ptr(StatusDone)})
	expect(t, len(must(mine.Advisories(open.ID))(t)) == 0, "finished work collides")
	// A finished record gets none even when something else is doing the same paths.
	busy := add(t, theirs, p, "busy", RecordDraft{Status: StatusDoing, Paths: []string{"lib"}})
	advisories = must(mine.Advisories(open.ID))(t)
	expect(t, len(advisories) == 1 && advisories[0].Other.ID == busy.ID, "%+v", advisories)
	update(t, mine, open.ID, RecordPatch{Status: Ptr(StatusDone)})
	expect(t, len(must(mine.Advisories(open.ID))(t)) == 0, "a finished record has advisories")
}

func TestAdvisory_UnfinishedDependency(t *testing.T) {
	store := memoryStore(t, "a")
	p := makeProject(t, store, "")
	base := add(t, store, p, "base")
	top := add(t, store, p, "top")
	link(t, store, top.ID, base.ID, DependsOn, "needs the schema")
	advisories := must(store.Advisories(top.ID))(t)
	if len(advisories) != 1 {
		t.Fatalf("%d advisories", len(advisories))
	}
	expect(t, advisories[0].Kind == AdvisoryUnfinishedDependency, "kind %s", advisories[0].Kind)
	expect(t, advisories[0].Other.ID == base.ID, "other #%d", advisories[0].Other.ID)
	expect(t, advisories[0].Detail == "needs the schema", "detail %q", advisories[0].Detail)
	// The dependency itself has nothing to be told.
	expect(t, len(must(store.Advisories(base.ID))(t)) == 0, "the dependency has advisories")
	update(t, store, base.ID, RecordPatch{Status: Ptr(StatusDone)})
	expect(t, len(must(store.Advisories(top.ID))(t)) == 0, "a finished dependency")
	update(t, store, base.ID, RecordPatch{Status: Ptr(StatusOpen)})
	expect(t, len(must(store.Advisories(top.ID))(t)) == 1, "a reopened dependency")
	update(t, store, base.ID, RecordPatch{Status: Ptr(StatusDropped)})
	expect(t, len(must(store.Advisories(top.ID))(t)) == 0, "a dropped dependency")
}

func TestAdvisory_ConflictLinks(t *testing.T) {
	store := memoryStore(t, "a")
	p := makeProject(t, store, "")
	one := add(t, store, p, "one", RecordDraft{Kind: KindDecision})
	two := add(t, store, p, "two", RecordDraft{Kind: KindDecision})
	link(t, store, two.ID, one.ID, ConflictsWith, "opposite choices")
	for _, pair := range [][2]Record{{one, two}, {two, one}} {
		mine, other := pair[0], pair[1]
		advisories := must(store.Advisories(mine.ID))(t)
		if len(advisories) != 1 {
			t.Fatalf("%d advisories for #%d", len(advisories), mine.ID)
		}
		expect(t, advisories[0].Kind == AdvisoryConflict, "kind %s", advisories[0].Kind)
		expect(t, advisories[0].Other.ID == other.ID, "other #%d", advisories[0].Other.ID)
		expect(t, advisories[0].Detail == "opposite choices", "detail %q", advisories[0].Detail)
	}
	update(t, store, two.ID, RecordPatch{Status: Ptr(StatusDone)})
	expect(t, len(must(store.Advisories(one.ID))(t)) == 0, "a settled conflict, seen from one")
	expect(t, len(must(store.Advisories(two.ID))(t)) == 0, "a settled conflict, seen from two")
	_, err := store.Advisories(999)
	expect(t, wantKind(t, err, ErrorNotFound) == "No record #999.", "%v", err)
}
