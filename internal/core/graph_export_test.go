package core

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// Tests/TroyCoreTests/GraphExportTests.swift

func TestGraphExport_GraphSnapshotRespectsTheProject(t *testing.T) {
	store := memoryStore(t, "a")
	p := makeProject(t, store, "p")
	q := makeProject(t, store, "q")
	a := add(t, store, p, "a")
	b := add(t, store, p, "b", RecordDraft{Parent: &a.ID})
	c := add(t, store, q, "c")
	link(t, store, c.ID, a.ID, RelatesTo)
	link(t, store, b.ID, a.ID, Supersedes)

	inP := must(store.Graph(&p.ID))(t)
	expect(t, sameIDSet(summaryIDs(inP.Records), []int64{a.ID, b.ID}), "records %v", summaryIDs(inP.Records))
	relations := map[Relation]bool{}
	for _, link := range inP.Links {
		relations[link.Relation] = true
	}
	expect(t, len(inP.Links) == 2 && relations[PartOf] && relations[Supersedes], "links %+v", inP.Links)
	expect(t, !inP.Truncated, "truncated")
	for _, record := range inP.Records {
		if record.ID == a.ID {
			expect(t, record.IsSuperseded, "a is not superseded")
			expect(t, record.LinkCount == 3, "a has %d links", record.LinkCount)
		}
	}

	all := must(store.Graph(nil))(t)
	expect(t, sameIDSet(summaryIDs(all.Records), []int64{a.ID, b.ID, c.ID}), "all records %v", summaryIDs(all.Records))
	expect(t, len(all.Links) == 3, "%d links", len(all.Links))
	_, err := store.Graph(Ptr(int64(999)))
	expect(t, wantKind(t, err, ErrorNotFound) == "No project #999.", "%v", err)
	empty := makeProject(t, store, "empty")
	expect(t, len(must(store.Graph(&empty.ID))(t).Records) == 0, "an empty project has records")
}

func TestGraphExport_GraphIsCappedAndKeepsOnlyLinksBetweenLoadedRecords(t *testing.T) {
	if raceDetector {
		t.Skip("two thousand records take most of a minute under the race detector; the test has a single goroutine, and it runs in full without the detector")
	}
	// Without the search index, which the graph does not use: two thousand records are seeded
	// several times faster that way.
	store := openStore(t, ":memory:", Options{Agent: "a", NoSearchIndex: true})
	p := makeProject(t, store, "")
	check(t, store.seed(p, LimitGraphRecords+5))
	// Record 1 is the oldest and falls outside the cap; link it to a record that is inside.
	runSQL(t, store, "UPDATE records SET updated_at = id")
	link(t, store, 1, int64(LimitGraphRecords+5), RelatesTo)
	link(t, store, int64(LimitGraphRecords), int64(LimitGraphRecords+5), RelatesTo)
	graph := must(store.Graph(&p.ID))(t)
	expect(t, len(graph.Records) == LimitGraphRecords, "%d records", len(graph.Records))
	expect(t, graph.Truncated, "not truncated")
	expect(t, graph.Records[0].ID == int64(LimitGraphRecords+5), "the newest record is #%d", graph.Records[0].ID)
	expect(t, len(graph.Links) == 1, "%d links", len(graph.Links))
	expect(t, !idSet(summaryIDs(graph.Records))[1], "record 1 is inside the cap")
}

func TestGraphExport_MarkdownExportContainsEveryRecordAndLink(t *testing.T) {
	now := time.Date(2026, time.November, 24, 9, 30, 15, 0, time.FixedZone("KST", 9*3600))
	store := openStore(t, ":memory:", Options{Agent: "claude-code/a3f", Now: func() time.Time { return now }})
	p := makeProject(t, store, "Troy", osPath("/work/troy"))
	q := makeProject(t, store, "Side")
	must(store.UpdateProject(p.ID, ProjectPatch{Summary: Ptr("Memory for agents")}))(t)
	epic := add(t, store, p, "Native rewrite", RecordDraft{
		Body: "The plan.\n\nSecond paragraph.", Tags: []string{"core", "swift"}, Paths: []string{"Sources/TroyCore"}})
	child := add(t, store, p, "Write the store", RecordDraft{Status: StatusDoing, Body: "Details 한국어", Parent: &epic.ID})
	old := add(t, store, p, "Old idea", RecordDraft{Kind: KindDecision})
	newer := add(t, store, p, "New idea", RecordDraft{Kind: KindDecision})
	link(t, store, newer.ID, old.ID, Supersedes, "better")
	side := add(t, store, q, "Side note", RecordDraft{Kind: KindNote, Body: "elsewhere"})
	link(t, store, side.ID, child.ID, RelatesTo)

	markdown := must(store.ExportMarkdown(nil))(t)
	for _, record := range must(store.List(RecordQuery{}))(t) {
		expect(t, strings.Contains(markdown, fmt.Sprintf("#%d %s", record.ID, record.Title)), "#%d is missing", record.ID)
		expect(t, strings.Contains(markdown, string(record.Kind)), "the kind of #%d is missing", record.ID)
	}
	for _, piece := range []string{
		"The plan.\n\nSecond paragraph.", "Details 한국어", "tags: core, swift", "paths: Sources/TroyCore",
		"status: doing by claude-code/a3f", "superseded", fmt.Sprintf("## Project #%d Troy", p.ID),
		fmt.Sprintf("## Project #%d Side", q.ID), "Memory for agents", osPath("/work/troy"), "## Links",
		fmt.Sprintf("#%d part_of #%d", child.ID, epic.ID), fmt.Sprintf("#%d supersedes #%d — better", newer.ID, old.ID),
		fmt.Sprintf("#%d relates_to #%d", child.ID, side.ID),
	} {
		expect(t, strings.Contains(markdown, piece), "%q is missing from the export", piece)
	}
	// Grouped by project: the Side record comes after the Troy project heading and its records.
	troyAt := strings.Index(markdown, fmt.Sprintf("## Project #%d", p.ID))
	sideAt := strings.Index(markdown, fmt.Sprintf("## Project #%d", q.ID))
	noteAt := strings.Index(markdown, fmt.Sprintf("#%d Side note", side.ID))
	expect(t, troyAt >= 0 && troyAt < sideAt && sideAt < noteAt, "order: %d %d %d", troyAt, sideAt, noteAt)

	onlySide := must(store.ExportMarkdown(&q.ID))(t)
	expect(t, strings.Contains(onlySide, "Side note"), "the side note is missing")
	expect(t, !strings.Contains(onlySide, "Native rewrite"), "a record of another project")
	expect(t, strings.Contains(onlySide, fmt.Sprintf("#%d relates_to #%d", child.ID, side.ID)), "a link that crosses projects is missing")
	expect(t, !strings.Contains(onlySide, "supersedes"), "a link of another project")
	_, err := store.ExportMarkdown(Ptr(int64(999)))
	wantKind(t, err, ErrorNotFound)
	empty := must(memoryStore(t, "").ExportMarkdown(nil))(t)
	expect(t, strings.Contains(empty, "0 projects"), "the empty export: %q", empty)

	// The whole text of one project, as the Swift version writes it. Times are UTC.
	want := "# Troy export\n\nExported 2026-11-24T00:30:15Z. 1 project.\n" +
		fmt.Sprintf("\n## Project #%d Side\n\n", q.ID) +
		"\n1 record.\n" +
		fmt.Sprintf("\n### #%d Side note\n\n", side.ID) +
		"- kind: note\n- status: open\n- tags: none\n" +
		"- created 2026-11-24T00:30:15Z by claude-code/a3f; updated 2026-11-24T00:30:15Z\n" +
		"\nelsewhere\n" +
		"\n## Links\n\n" +
		fmt.Sprintf("- #%d relates_to #%d\n", child.ID, side.ID)
	expect(t, onlySide == want, "the export of one project:\n%s\nwant:\n%s", onlySide, want)
	expect(t, strings.HasPrefix(empty, "# Troy export\n\nExported ") && strings.HasSuffix(empty, ". 0 projects.\n\n## Links\n\nNone.\n"), "the empty export: %q", empty)
	head := "# Troy export\n\nExported 2026-11-24T00:30:15Z. 2 projects.\n" +
		fmt.Sprintf("\n## Project #%d Troy\n\nMemory for agents\n\nFolders: %s\n\n4 records.\n", p.ID, osPath("/work/troy")) +
		fmt.Sprintf("\n### #%d Native rewrite\n\n- kind: task\n- status: open\n- tags: core, swift\n- paths: Sources/TroyCore\n", epic.ID)
	expect(t, strings.HasPrefix(markdown, head), "the start of the full export:\n%s", markdown[:min(len(markdown), len(head)+40)])
	must(store.UpdateProject(q.ID, ProjectPatch{Status: Ptr(ProjectArchived)}))(t)
	archived := must(store.ExportMarkdown(nil))(t)
	expect(t, strings.Contains(archived, fmt.Sprintf("## Project #%d Side\n\nArchived.\n\n1 record.\n", q.ID)), "an archived project in the export")
	expect(t, strings.Contains(archived, "- status: open, superseded\n"), "a superseded record in the export")
}
