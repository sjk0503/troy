package core

import (
	"testing"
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
