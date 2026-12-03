package core

import (
	"testing"
	"time"
)

// Tests/TroyCoreTests/DemoDataTests.swift

func TestDemoData_SeedsEveryFeatureOnceAndIsRepeatable(t *testing.T) {
	for name, language := range map[string]DemoLanguage{"english": DemoEnglish, "korean": DemoKorean} {
		t.Run(name, func(t *testing.T) {
			store := memoryStore(t, "app")
			project := must(SeedDemoData(store, language))(t)
			again := must(SeedDemoData(store, language))(t)
			expect(t, again.ID == project.ID, "seeding twice made a second project")
			expect(t, store.Agent() == "app", "the agent label was left as %q", store.Agent())
			expect(t, project.Name == DemoProjectName(language), "name %q", project.Name)

			overview := must(store.Overview(project.ID, false))(t)
			expect(t, overview.Stats.Records == 19, "%d records", overview.Stats.Records)
			expect(t, len(overview.Doing) == 2, "%d in progress", len(overview.Doing))
			expect(t, len(overview.Ready) > 0, "nothing is ready")
			expect(t, len(overview.Blocked) > 0, "nothing is blocked")
			kinds := map[AdvisoryKind]bool{}
			for _, collision := range overview.Collisions {
				kinds[collision.Kind] = true
			}
			expect(t, kinds[AdvisoryConflict], "no conflict among the collisions")
			expect(t, kinds[AdvisoryPathOverlap], "no path overlap among the collisions")
			for _, decision := range overview.Decisions {
				expect(t, !decision.IsSuperseded, "a superseded decision is listed as in effect: #%d", decision.ID)
			}

			graph := must(store.Graph(&project.ID))(t)
			expect(t, len(graph.Records) == 19, "%d records in the graph", len(graph.Records))
			relations := map[Relation]bool{}
			for _, link := range graph.Links {
				relations[link.Relation] = true
			}
			expect(t, len(relations) == len(Relations()), "relations in the demo: %v", relations)
		})
	}
	expect(t, DemoProjectName(DemoEnglish) == "Mango Notes (demo)" && DemoProjectName(DemoKorean) == "망고 노트 (예시)", "the names")
}

// Both languages fit in one database, each as its own project.
func TestDemoData_BothLanguagesSideBySide(t *testing.T) {
	store := memoryStore(t, "app")
	english := must(SeedDemoData(store, DemoEnglish))(t)
	korean := must(SeedDemoData(store, DemoKorean))(t)
	expect(t, english.ID != korean.ID, "one project for two languages")
	expect(t, len(must(store.Projects(false))(t)) == 2, "two projects")
	hits := must(store.Search(SearchQuery{Text: "동기화 엔진", ProjectID: &korean.ID}))(t)
	expect(t, len(hits) > 0, "the Korean records are not found")
	first := must(store.List(RecordQuery{ProjectID: &english.ID, Sort: SortCreatedDescending, Limit: 1000}))(t)
	expect(t, len(first) == 19 && first[18].Title == "Ship offline mode" && first[18].Source == "claude-code/a3f", "the first record: %+v", first[len(first)-1])
}

// The demo project looks like ten days of work, not like one moment: two claims a few hours
// old, the parent task first, decisions before the work that follows from them, finished tasks
// days ago. Backdating leaves no versions behind.
func TestDemoData_RecordsHaveBelievableAges(t *testing.T) {
	now := time.Date(2026, 3, 14, 15, 0, 0, 0, time.UTC)
	store := openStore(t, ":memory:", Options{Agent: "app", Now: func() time.Time { return now }})
	project := must(SeedDemoData(store, DemoEnglish))(t)
	day := 24 * time.Hour
	// Dated inside the last record's write: still one write for the project and one per record.
	expect(t, store.SignalsPosted() == 20, "%d writes", store.SignalsPosted())

	records := must(store.List(RecordQuery{ProjectID: &project.ID, Sort: SortCreatedDescending, Limit: 1000}))(t)
	expect(t, len(records) == 19, "%d records", len(records))
	byTitle := map[string]Record{}
	for _, summary := range records {
		record := must(store.Record(summary.ID))(t)
		byTitle[record.Title] = record
		expect(t, !record.UpdatedAt.Before(record.CreatedAt), "#%d was updated before it was made", record.ID)
		expect(t, !record.UpdatedAt.After(now), "#%d was updated in the future", record.ID)
		expect(t, now.Sub(record.CreatedAt) <= 11*day, "#%d is older than ten days", record.ID)
		expect(t, record.Rev == 1, "#%d has rev %d", record.ID, record.Rev)
	}
	first := records[len(records)-1]
	expect(t, first.Title == "Ship offline mode", "the first record: %q", first.Title)
	expect(t, now.Sub(first.CreatedAt) >= 9*day, "the parent task is only %v old", now.Sub(first.CreatedAt))
	expect(t, now.Sub(records[0].CreatedAt) < 2*day, "the newest record is %v old", now.Sub(records[0].CreatedAt))

	overview := must(store.Overview(project.ID, false))(t)
	expect(t, len(overview.Doing) == 2, "%d in progress", len(overview.Doing))
	for _, doing := range overview.Doing {
		record := must(store.Record(doing.ID))(t)
		if record.ClaimedAt == nil {
			t.Fatalf("#%d has no claim time", record.ID)
		}
		age := now.Sub(*record.ClaimedAt)
		expect(t, age >= 2*time.Hour+30*time.Minute && age <= 2*time.Hour+50*time.Minute, "#%d was claimed %v ago", record.ID, age)
		expect(t, !record.UpdatedAt.Before(*record.ClaimedAt), "#%d was updated before its claim", record.ID)
		expect(t, now.Sub(record.CreatedAt) > day, "#%d was made today", record.ID)
	}

	before := func(earlier, later string) {
		t.Helper()
		expect(t, byTitle[earlier].CreatedAt.Before(byTitle[later].CreatedAt), "%q is not older than %q", earlier, later)
	}
	before("Ship offline mode", "Pick the local database")
	before("Ship offline mode", "Local-first sync engine")
	before("Benchmark: SQLite against one file per note", "Use SQLite with WAL for local storage")
	before("Store each note as a JSON file", "Use SQLite with WAL for local storage")
	before("Pick the local database", "Local-first sync engine")
	before("Last writer wins per field, not per note", "Resolve edits made offline on two devices")
	before("Keep both versions and ask the user", "Resolve edits made offline on two devices")
	before("Search across all notes", "Index note bodies with FTS5")
	before("Index note bodies with FTS5", "The trigram index misses two-character Korean words")
	expect(t, byTitle["Pick the local database"].UpdatedAt.After(byTitle["Use SQLite with WAL for local storage"].CreatedAt),
		"the task was finished before its decision")
	for _, title := range []string{"Pick the local database", "Set up CI", "Sync through iCloud Drive"} {
		age := now.Sub(byTitle[title].UpdatedAt)
		expect(t, age >= 2*day, "%q was finished only %v ago", title, age)
	}

	// Links are no older than the records they join; the project is as old as its first record.
	graph := must(store.Graph(&project.ID))(t)
	expect(t, len(graph.Links) > 0, "no links")
	created := map[int64]time.Time{}
	for _, record := range graph.Records {
		created[record.ID] = record.CreatedAt
	}
	for _, link := range graph.Links {
		expect(t, !link.CreatedAt.Before(created[link.SourceID]) && !link.CreatedAt.Before(created[link.TargetID]) && !link.CreatedAt.After(now),
			"link #%d is dated %v", link.ID, link.CreatedAt)
	}
	reread := must(store.Project(project.ID))(t)
	expect(t, !reread.CreatedAt.After(first.CreatedAt), "the project is younger than its first record")
	expect(t, countSQL(t, store, "SELECT count(*) FROM record_versions") == 0, "backdating left versions behind")
	expect(t, len(must(store.Search(SearchQuery{Text: "offline", ProjectID: &project.ID}))(t)) > 0, "the index lost the records")
}
