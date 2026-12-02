package core

import (
	"testing"
	"time"
	"unicode/utf8"
)

// Tests/TroyCoreTests/TimingTests.swift (the part about the store; the usage log's part is in
// internal/usage)

func TestTiming_FiveThousandRecords(t *testing.T) {
	if raceDetector {
		t.Skip("under the race detector this one test takes over a minute and its timings mean nothing; it has a single goroutine, and it runs in full without the detector")
	}
	dir := newTempDir(t)
	store := dir.store("timing/1")
	project := makeProject(t, store, "big")
	measure := func(label string, body func()) {
		started := time.Now()
		body()
		t.Logf("TIMING %s: %.1f ms", label, float64(time.Since(started).Microseconds())/1000)
	}
	measure("seed 5000 records (raw SQL, one transaction)", func() { check(t, store.seed(project, 5000)) })
	runSQL(t, store, "ANALYZE")

	measure("overview", func() {
		overview := must(store.Overview(project.ID, false))(t)
		expect(t, len(overview.Recent) > 0, "nothing recent")
	})
	measure("list (200 newest)", func() {
		expect(t, len(must(store.List(RecordQuery{ProjectID: &project.ID}))(t)) == 200, "the default list")
	})
	measure("list (1000)", func() {
		expect(t, len(must(store.List(RecordQuery{ProjectID: &project.ID, Limit: 1000}))(t)) == 1000, "a list of 1000")
	})
	measure("search two terms, index", func() {
		expect(t, len(must(store.Search(SearchQuery{Text: "scheduler retry", ProjectID: &project.ID}))(t)) > 0, "no hits")
	})
	measure("search two short terms, LIKE", func() {
		must(store.Search(SearchQuery{Text: "id ab", ProjectID: &project.ID}))(t)
	})
	measure("similar (3000 scanned)", func() {
		similar := must(store.Similar("scheduler retry limit token", []string{"store"}, project.ID, nil, DefaultSimilarLimit))(t)
		expect(t, len(similar) > 0, "nothing similar")
	})
	measure("create one record (with similar + advisories)", func() {
		created := must(store.Create(RecordDraft{ProjectID: project.ID, Kind: KindTask, Title: "export graph layout", Paths: []string{"src"}}))(t)
		expect(t, created.Record.ID > 5000, "id %d", created.Record.ID)
	})
	measure("graph", func() {
		graph := must(store.Graph(&project.ID))(t)
		expect(t, len(graph.Records) == LimitGraphRecords && graph.Truncated, "%d records, truncated %v", len(graph.Records), graph.Truncated)
	})
	measure("export markdown", func() {
		markdown := must(store.ExportMarkdown(&project.ID))(t)
		expect(t, utf8.RuneCountInString(markdown) > 100_000, "an export of %d characters", utf8.RuneCountInString(markdown))
	})
	plain := dir.plainStore("timing/2")
	measure("search two terms, LIKE only", func() {
		slow := must(plain.Search(SearchQuery{Text: "scheduler retry", ProjectID: &project.ID}))(t)
		seen := map[int64]bool{}
		for _, hit := range slow {
			expect(t, !seen[hit.Record.ID], "#%d twice", hit.Record.ID)
			seen[hit.Record.ID] = true
		}
		expect(t, len(slow) > 0, "no hits without the index")
	})
	measure("backup", func() { check(t, store.Backup(dir.path("big-backup.db"), false)) })
}
