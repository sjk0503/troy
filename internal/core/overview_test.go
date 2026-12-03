package core

import (
	"fmt"
	"testing"
)

// Tests/TroyCoreTests/OverviewTests.swift (OverviewTests and ReadyListTests)

func TestOverview_EverySection(t *testing.T) {
	dir := newTempDir(t)
	mine := dir.store("me/1")
	theirs := dir.store("them/2")
	p := makeProject(t, mine, "demo", osPath("/work/demo"))

	epic := add(t, mine, p, "Epic", RecordDraft{Status: StatusDone})
	ready := add(t, mine, p, "Ready task", RecordDraft{Parent: &epic.ID})
	base := add(t, mine, p, "Base task")
	blocked := add(t, mine, p, "Blocked task", RecordDraft{Links: []LinkDraft{{To: base.ID, Relation: DependsOn}}})
	finishedDependency := add(t, mine, p, "Finished dependency", RecordDraft{Status: StatusDone})
	notBlocked := add(t, mine, p, "Not blocked", RecordDraft{Links: []LinkDraft{{To: finishedDependency.ID, Relation: DependsOn}}})
	mineDoing := add(t, mine, p, "My work", RecordDraft{Status: StatusDoing, Paths: []string{"src"}})
	theirDoing := add(t, theirs, p, "Their work", RecordDraft{Status: StatusDoing, Paths: []string{"src/core"}})
	blockedAndDoing := add(t, mine, p, "Doing but waiting", RecordDraft{Status: StatusDoing, Links: []LinkDraft{{To: base.ID, Relation: DependsOn}}})

	keeper := add(t, mine, p, "Keep SQLite", RecordDraft{Kind: KindDecision})
	oldDecision := add(t, mine, p, "Use JSON files", RecordDraft{Kind: KindDecision, Status: StatusDone})
	dropped := add(t, mine, p, "Use CoreData", RecordDraft{Kind: KindDecision, Status: StatusDropped})
	newer := add(t, mine, p, "Use SQLite", RecordDraft{Kind: KindDecision, Status: StatusDone})
	link(t, mine, newer.ID, oldDecision.ID, Supersedes)

	clashOne := add(t, mine, p, "Rewrite UI", RecordDraft{Kind: KindDecision})
	clashTwo := add(t, mine, p, "Keep UI", RecordDraft{Kind: KindDecision})
	link(t, mine, clashOne.ID, clashTwo.ID, ConflictsWith, "contradict")

	note := add(t, mine, p, "Plain note", RecordDraft{Kind: KindNote})
	result := add(t, mine, p, "A result", RecordDraft{Kind: KindResult, Status: StatusDone})
	other := makeProject(t, mine, "other")
	add(t, mine, other, "Not in demo")
	// Deterministic recency: the later the id, the newer the record, except the note which is newest.
	runSQL(t, mine, "UPDATE records SET created_at = id * 1000, updated_at = id * 1000")
	runSQL(t, mine, fmt.Sprintf("UPDATE records SET updated_at = 900000 WHERE id = %d", note.ID))

	overview := must(mine.Overview(p.ID, false))(t)
	expect(t, overview.Project.ID == p.ID, "project #%d", overview.Project.ID)
	expect(t, sameStrings(overview.Project.Paths, []string{osPath("/work/demo")}), "paths %v", overview.Project.Paths)
	expect(t, overview.Stats.Records == 17, "%d records", overview.Stats.Records)
	expect(t, overview.Stats.Doing == 3 && overview.Stats.OpenTasks == 4, "stats %+v", overview.Stats)
	expect(t, overview.KindCounts[KindTask] == 9, "%d tasks", overview.KindCounts[KindTask])
	expect(t, overview.KindCounts[KindDecision] == 6, "%d decisions", overview.KindCounts[KindDecision])
	expect(t, overview.KindCounts[KindNote] == 1, "%d notes", overview.KindCounts[KindNote])
	expect(t, overview.KindCounts[KindResult] == 1, "%d results", overview.KindCounts[KindResult])
	_, hasPrompts := overview.KindCounts[KindPrompt]
	expect(t, !hasPrompts, "a count for a kind without records")

	// Doing: oldest claim first.
	expect(t, sameIDSet(summaryIDs(overview.Doing), []int64{mineDoing.ID, theirDoing.ID, blockedAndDoing.ID}), "doing %v", summaryIDs(overview.Doing))
	for index := 1; index < len(overview.Doing); index++ {
		before, after := overview.Doing[index-1].ClaimedAt, overview.Doing[index].ClaimedAt
		expect(t, before != nil && after != nil && !after.Before(*before), "doing is not ordered by claim time")
	}

	// Ready: open tasks waiting on nothing (or only on finished work).
	expect(t, sameIDs(summaryIDs(overview.Ready), []int64{ready.ID, base.ID, notBlocked.ID}), "ready %v", summaryIDs(overview.Ready))

	// Blocked.
	blockedIDs := ids(overview.Blocked, func(record BlockedRecord) int64 { return record.Record.ID })
	expect(t, sameIDs(blockedIDs, []int64{blocked.ID, blockedAndDoing.ID}), "blocked %v", blockedIDs)
	expect(t, len(overview.Blocked) > 0 && sameIDs(summaryIDs(overview.Blocked[0].WaitingOn), []int64{base.ID}), "waiting on")

	// Collisions: the explicit conflict and the overlapping paths of two agents.
	var conflicts, overlaps []Collision
	for _, collision := range overview.Collisions {
		switch collision.Kind {
		case AdvisoryConflict:
			conflicts = append(conflicts, collision)
		case AdvisoryPathOverlap:
			overlaps = append(overlaps, collision)
		}
	}
	if len(conflicts) != 1 || len(overlaps) != 1 {
		t.Fatalf("%d conflicts and %d overlaps", len(conflicts), len(overlaps))
	}
	expect(t, sameIDSet([]int64{conflicts[0].First.ID, conflicts[0].Second.ID}, []int64{clashOne.ID, clashTwo.ID}), "the conflict")
	expect(t, conflicts[0].Detail == "contradict", "detail %q", conflicts[0].Detail)
	expect(t, sameIDSet([]int64{overlaps[0].First.ID, overlaps[0].Second.ID}, []int64{mineDoing.ID, theirDoing.ID}), "the overlap")
	expect(t, overlaps[0].Detail == "src/core", "detail %q", overlaps[0].Detail)

	// Decisions in effect: not dropped, not superseded, newest first.
	decisionIDs := summaryIDs(overview.Decisions)
	expect(t, sameIDs(decisionIDs, []int64{clashTwo.ID, clashOne.ID, newer.ID, keeper.ID}), "decisions %v", decisionIDs)
	expect(t, !idSet(decisionIDs)[dropped.ID] && !idSet(decisionIDs)[oldDecision.ID], "a dropped or superseded decision is in effect")

	// Recent: never repeats what is listed above.
	listed := map[int64]bool{}
	for _, list := range [][]int64{summaryIDs(overview.Doing), summaryIDs(overview.Ready), blockedIDs, decisionIDs} {
		for _, id := range list {
			listed[id] = true
		}
	}
	for _, collision := range overview.Collisions {
		listed[collision.First.ID] = true
		listed[collision.Second.ID] = true
	}
	for _, record := range overview.Recent {
		expect(t, !listed[record.ID], "#%d is listed twice", record.ID)
	}
	expect(t, len(overview.Recent) > 0 && overview.Recent[0].ID == note.ID, "the newest record is not first")
	recentIDs := idSet(summaryIDs(overview.Recent))
	for _, id := range []int64{note.ID, result.ID, epic.ID, dropped.ID, oldDecision.ID, finishedDependency.ID} {
		expect(t, recentIDs[id], "#%d is missing from recent", id)
	}
	expect(t, len(overview.Recent) <= LimitOverviewRecent, "%d recent records", len(overview.Recent))
	// No record from another project appears anywhere.
	var everything []RecordSummary
	everything = append(everything, overview.Doing...)
	everything = append(everything, overview.Ready...)
	for _, record := range overview.Blocked {
		everything = append(everything, record.Record)
	}
	everything = append(everything, overview.Decisions...)
	everything = append(everything, overview.Recent...)
	for _, record := range everything {
		expect(t, record.ProjectID == p.ID, "#%d is from another project", record.ID)
	}

	// Parents of listed records.
	expect(t, sameIDs(overview.Parents[ready.ID], []int64{epic.ID}), "parents of the ready task: %v", overview.Parents[ready.ID])
	_, hasParents := overview.Parents[base.ID]
	expect(t, !hasParents, "a record without a parent has an entry")
	shown := idSet(summaryIDs(everything))
	for id := range overview.Parents {
		expect(t, shown[id], "parents of #%d, which is not listed", id)
	}
}

// What an agent is shown: replaced records give their places to records that still stand.
func TestOverview_RecentCanLeaveOutReplacedRecords(t *testing.T) {
	store := memoryStore(t, "a")
	p := makeProject(t, store, "")
	kept := add(t, store, p, "handoff note", RecordDraft{Kind: KindNote})
	var drafts []Record
	var replaces []LinkDraft
	for index := 0; index < LimitOverviewRecent; index++ {
		draft := add(t, store, p, fmt.Sprintf("draft %d", index), RecordDraft{Kind: KindNote})
		drafts = append(drafts, draft)
		replaces = append(replaces, LinkDraft{To: draft.ID, Relation: Supersedes})
	}
	add(t, store, p, "final wording", RecordDraft{Kind: KindDecision, Links: replaces})
	// As the app shows it: what changed last, which leaves no place for the note.
	all := must(store.Overview(p.ID, false))(t).Recent
	expect(t, sameIDSet(summaryIDs(all), ids(drafts, func(record Record) int64 { return record.ID })), "recent %v", summaryIDs(all))
	for _, record := range all {
		expect(t, record.IsSuperseded, "#%d is not superseded", record.ID)
	}
	// As an agent is shown it.
	standing := must(store.Overview(p.ID, true))(t).Recent
	expect(t, sameIDs(summaryIDs(standing), []int64{kept.ID}), "recent without replaced records: %v", summaryIDs(standing))
}

func TestOverview_SectionsAreCappedAtTheirLimits(t *testing.T) {
	store := memoryStore(t, "a")
	p := makeProject(t, store, "")
	for index := 0; index < 40; index++ {
		add(t, store, p, fmt.Sprintf("task %d", index))
	}
	for index := 0; index < 30; index++ {
		add(t, store, p, fmt.Sprintf("decision %d", index), RecordDraft{Kind: KindDecision})
	}
	for index := 0; index < 30; index++ {
		add(t, store, p, fmt.Sprintf("note %d", index), RecordDraft{Kind: KindNote})
	}
	overview := must(store.Overview(p.ID, false))(t)
	expect(t, len(overview.Ready) == LimitOverviewReady, "%d ready", len(overview.Ready))
	expect(t, len(overview.Decisions) == LimitOverviewDecisions, "%d decisions", len(overview.Decisions))
	expect(t, len(overview.Recent) == LimitOverviewRecent, "%d recent", len(overview.Recent))
	expect(t, overview.Stats.OpenTasks == 40, "%d open tasks", overview.Stats.OpenTasks)
	_, err := store.Overview(999, false)
	expect(t, wantKind(t, err, ErrorNotFound) == "No project #999.", "%v", err)
	emptyProject := makeProject(t, store, "empty")
	empty := must(store.Overview(emptyProject.ID, false))(t)
	expect(t, len(empty.Doing) == 0 && len(empty.Ready) == 0 && len(empty.Recent) == 0 && len(empty.Parents) == 0, "an empty project: %+v", empty)
	expect(t, empty.KindCounts != nil && empty.Parents != nil, "the maps of an empty project are nil")
}

// Many agents at work: the doing section and the collisions have their limits too.
func TestOverview_DoingAndCollisionsAreCapped(t *testing.T) {
	dir := newTempDir(t)
	stores := make([]*Store, 6)
	for index := range stores {
		stores[index] = dir.store(fmt.Sprintf("agent/%d", index))
	}
	p := makeProject(t, stores[0], "")
	for index := 0; index < LimitOverviewDoing+5; index++ {
		add(t, stores[index%len(stores)], p, fmt.Sprintf("work %d", index), RecordDraft{Status: StatusDoing, Paths: []string{"src"}})
	}
	overview := must(stores[0].Overview(p.ID, false))(t)
	expect(t, len(overview.Doing) == LimitOverviewDoing, "%d in progress", len(overview.Doing))
	expect(t, overview.Stats.Doing == LimitOverviewDoing+5, "stats say %d", overview.Stats.Doing)
	expect(t, len(overview.Collisions) == LimitOverviewCollisions, "%d collisions", len(overview.Collisions))
	for _, collision := range overview.Collisions {
		expect(t, collision.Kind == AdvisoryPathOverlap && collision.Detail == "src" && assigneeOf(collision.First) != assigneeOf(collision.Second),
			"%+v", collision)
	}
}

func TestReadyList_AReplacedTaskIsNotReady(t *testing.T) {
	store := memoryStore(t, "tester/1")
	project := must(store.CreateProject("Ready", "", nil))(t)
	old := must(store.Create(RecordDraft{ProjectID: project.ID, Kind: KindTask, Title: "Write the importer by hand"}))(t).Record
	kept := must(store.Create(RecordDraft{ProjectID: project.ID, Kind: KindTask, Title: "Polish the settings screen"}))(t).Record
	ready := func() []int64 { return summaryIDs(must(store.Overview(project.ID, false))(t).Ready) }
	expect(t, sameIDs(ready(), []int64{old.ID, kept.ID}), "ready %v", ready())

	newer := must(store.Create(RecordDraft{
		ProjectID: project.ID, Kind: KindTask, Title: "Generate the importer from the schema",
		Links: []LinkDraft{{To: old.ID, Relation: Supersedes}}}))(t).Record
	expect(t, sameIDs(ready(), []int64{kept.ID, newer.ID}), "ready after the replacement: %v", ready())

	// Removing the link brings the old task back exactly as it was.
	must(store.Unlink(newer.ID, old.ID, Supersedes))(t)
	expect(t, sameIDs(ready(), []int64{old.ID, kept.ID, newer.ID}), "ready after unlinking: %v", ready())
}
