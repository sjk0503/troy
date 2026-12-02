package core

import (
	"fmt"
	"testing"
	"time"
)

// The Swift test of Store.growth is growthCountsWhatWasCreatedInThePeriod in
// Tests/TroyCoreTests/UsageLogTests.swift. The other tests of that file went to the usage
// package, which does not know the store; this one needs the store, so it is here.
func TestUsageLog_GrowthCountsWhatWasCreatedInThePeriod(t *testing.T) {
	dir := newTempDir(t)
	store := dir.store("")
	project := makeProject(t, store, "p")
	a := add(t, store, project, "a")
	b := add(t, store, project, "b", RecordDraft{Kind: KindDecision})
	link(t, store, a.ID, b.ID, RelatesTo)
	runSQL(t, store, fmt.Sprintf("UPDATE records SET created_at = 1000 WHERE id = %d", a.ID))

	growth := must(store.Growth(time.Now().Add(-time.Hour)))(t)
	expect(t, len(growth.RecordsByKind) == 1 && growth.RecordsByKind[KindDecision] == 1, "records by kind: %v", growth.RecordsByKind)
	expect(t, growth.Links == 1, "links: %d", growth.Links)
	expect(t, growth.Projects == 1, "projects: %d", growth.Projects)
	expect(t, growth.Records() == 1, "records over all kinds: %d", growth.Records())

	later := must(store.Growth(time.Now().Add(time.Hour)))(t)
	expect(t, later.RecordsByKind != nil && len(later.RecordsByKind) == 0 && later.Links == 0 && later.Projects == 0,
		"nothing was created an hour from now: %+v", later)
	expect(t, later.Records() == 0, "records over all kinds: %d", later.Records())

	// From the beginning of time the old task counts too.
	all := must(store.Growth(time.UnixMilli(0)))(t)
	expect(t, len(all.RecordsByKind) == 2 && all.RecordsByKind[KindTask] == 1 && all.RecordsByKind[KindDecision] == 1 && all.Records() == 2,
		"records by kind since the beginning: %v", all.RecordsByKind)
	// The moment itself belongs to the period.
	atTheTask := must(store.Growth(time.UnixMilli(1000)))(t)
	expect(t, atTheTask.RecordsByKind[KindTask] == 1, "a record created at the very moment: %v", atTheTask.RecordsByKind)
	afterTheTask := must(store.Growth(time.UnixMilli(1001)))(t)
	expect(t, afterTheTask.RecordsByKind[KindTask] == 0, "a record created a millisecond earlier: %v", afterTheTask.RecordsByKind)

	// Only what still exists is counted.
	check(t, store.Delete(b.ID))
	left := must(store.Growth(time.Now().Add(-time.Hour)))(t)
	expect(t, len(left.RecordsByKind) == 0 && left.Links == 0 && left.Projects == 1, "after the decision is deleted: %+v", left)
}
