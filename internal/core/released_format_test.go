package core

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/sjk0503/troy/internal/sqlitedb"
)

// The database file format is frozen: people have a troy.db that the Swift version wrote through
// the C SQLite library, and this build has to read and write it as it is.
//
// testdata/released-format.sqlite is such a file. testdata/make-fixture.py made it with the C library
// by running the Swift version's own statements (settings, migration, search index, inserts,
// updates). Nothing in it was written by this package. (It is not called .db because the
// repository ignores files of that name, so that nobody's own database is ever committed.)

// schemaObjects reads what SQLite keeps about every table, index and trigger: its stored text.
func schemaObjects(t *testing.T, path string) map[string]string {
	t.Helper()
	db := must(sqlitedb.Open(path, false))(t)
	defer db.Close()
	objects := map[string]string{}
	// Without the statistics tables: ANALYZE makes them as it sees fit, and which ones there are
	// depends on how the library was built.
	check(t, db.Query("SELECT type || ' ' || name, coalesce(sql, '') FROM sqlite_master WHERE name NOT LIKE 'sqlite_stat%'", nil, func(row *sqlitedb.Row) error {
		name := row.Text()
		objects[name] = row.Text()
		return nil
	}))
	return objects
}

func TestOpening_ADatabaseMadeByTheCLibraryOpensAndWorks(t *testing.T) {
	fixture := must(os.ReadFile(filepath.Join("testdata", "released-format.sqlite")))(t)
	dir := newTempDir(t)
	check(t, os.WriteFile(dir.file(), fixture, 0o644))

	store := dir.store("go/1")
	expect(t, store.FTSAvailable(), "the search index of the file is not used")
	expect(t, countSQL(t, store, "PRAGMA application_id") == int(SchemaApplicationID), "application_id")
	expect(t, countSQL(t, store, "PRAGMA user_version") == SchemaCurrentVersion(), "user_version")

	// Reading what was there.
	projects := must(store.Projects(true))(t)
	if len(projects) != 2 {
		t.Fatalf("%d projects", len(projects))
	}
	shop := must(store.ResolveProject("shop", "", true))(t)
	expect(t, sameStrings(shop.Paths, []string{"/Users/me/dev/shop"}) && shop.Status == ProjectActive, "%+v", shop)
	expect(t, must(store.ResolveProject("노트", "", true))(t).Status == ProjectArchived, "the archived project")
	checkout := must(store.Record(1))(t)
	expect(t, checkout.Title == "Rebuild the checkout page in three steps" && checkout.Rev == 3, "%+v", checkout.RecordSummary)
	expect(t, checkout.Body == "Three steps instead of five.\n\nDone when an order goes through on a phone.\n\nChecked on two phones.", "body %q", checkout.Body)
	expect(t, sameStrings(checkout.Tags, []string{"checkout", "ui/ux", "mobile"}) && sameStrings(checkout.Paths, []string{"src/checkout"}), "%v %v", checkout.Tags, checkout.Paths)
	adapter := must(store.Record(2))(t)
	expect(t, adapter.Status == StatusDoing && adapter.Assignee != nil && *adapter.Assignee == "codex/7c1" && adapter.ClaimedAt != nil &&
		adapter.ClaimedAt.UnixMilli() == 1795000020000, "%+v", adapter.RecordSummary)
	expect(t, sameStrings(adapter.Tags, []string{"payments", "R&D"}), "tags %v", adapter.Tags)
	expect(t, must(store.Record(3))(t).IsSuperseded, "the replaced decision is not superseded")
	korean := must(store.Record(5))(t)
	expect(t, korean.Title == "토큰별 호출 제한 정책" && sameStrings(korean.Tags, []string{"결제", "고객 인터뷰"}) && sameStrings(korean.Paths, []string{"docs/한글 문서.md"}), "%+v", korean.RecordSummary)

	versions := must(store.Versions(1, LimitVersionKeep))(t)
	if len(versions) != 2 {
		t.Fatalf("%d versions", len(versions))
	}
	expect(t, versions[1].Rev == 1 && versions[1].Title != nil && *versions[1].Title == "Rebuild the checkout page" && versions[1].Actor == "claude-code/a3f", "%+v", versions[1])
	expect(t, versions[0].Rev == 2 && versions[0].Tags != nil && sameStrings(*versions[0].Tags, []string{"checkout", "ui/ux"}) && versions[0].Body != nil &&
		versions[0].Title == nil, "%+v", versions[0])

	links := must(store.Links(2))(t)
	var seen []string
	for _, linked := range links {
		seen = append(seen, linked.Phrase())
	}
	expect(t, sameStrings(seen, []string{"derived from", "relates to", "blocks"}), "links of the adapter: %v", seen)
	overview := must(store.Overview(shop.ID, false))(t)
	expect(t, overview.Stats.Records == 6 && len(overview.Doing) == 1 && len(overview.Blocked) == 1 && len(overview.Decisions) == 1, "%+v", overview.Stats)

	// The index the C library built answers this build's queries, long terms and short ones.
	search := func(text string) []int64 { return hitIDs(must(store.Search(SearchQuery{Text: text}))(t)) }
	expect(t, sameIDs(search("호출 제한"), []int64{5}), "Korean, two characters: %v", search("호출 제한"))
	expect(t, sameIDs(search("토큰별"), []int64{5}), "Korean, three characters: %v", search("토큰별"))
	expect(t, sameIDs(search("R&D"), []int64{2}), "a tag: %v", search("R&D"))
	expect(t, sameIDs(search("three steps"), []int64{1}), "the changed title: %v", search("three steps"))
	expect(t, len(search("rebuild the checkout page")) == 1, "the index kept the old title out")

	// Writing into it: a record, a claim, a link, a move, with the triggers the file came with.
	saved := must(store.Create(RecordDraft{
		ProjectID: shop.ID, Kind: KindTask, Title: "Go 빌드로 쓴 기록", Body: "written by the Go build", Tags: []string{"migration"},
		Links: []LinkDraft{{To: 1, Relation: DependsOn}},
	}))(t)
	expect(t, saved.Record.ID == 8, "the next id is %d", saved.Record.ID)
	update(t, store, 5, RecordPatch{Status: Ptr(StatusDoing), Append: Ptr("이어서 씀")})
	_, err := store.Update(2, RecordPatch{Status: Ptr(StatusDone)})
	wantKind(t, err, ErrorConflict) // held by codex/7c1 since the Swift version claimed it
	update(t, store, 2, RecordPatch{Status: Ptr(StatusDone), Takeover: true})
	expect(t, sameIDs(search("go 빌드로"), []int64{8}) && sameIDs(search("이어서"), []int64{5}), "what was written is not found")
	history := must(store.Versions(2, LimitVersionKeep))(t)
	expect(t, len(history) == 1 && history[0].Assignee != nil && *history[0].Assignee == "codex/7c1" && history[0].Status != nil, "%+v", history)
	runSQL(t, store, "INSERT INTO records_fts(records_fts) VALUES('integrity-check')")
	result := must(readValue(store, func(db *sqlitedb.DB) (string, error) {
		text, _, err := sqlitedb.First(db, "PRAGMA integrity_check", nil, func(row *sqlitedb.Row) string { return row.Text() })
		return text, err
	}))(t)
	expect(t, result == "ok", "integrity_check: %s", result)
	expect(t, countSQL(t, store, "SELECT count(*) FROM pragma_foreign_key_check") == 0, "foreign keys")
	check(t, store.Close())

	// What this build creates is, object for object, what the C library stored from the same text.
	fresh := newTempDir(t)
	check(t, fresh.store("go/1").Close())
	released := filepath.Join(t.TempDir(), "released.db")
	check(t, os.WriteFile(released, fixture, 0o644))
	made, came := schemaObjects(t, fresh.file()), schemaObjects(t, released)
	expect(t, len(came) >= 20, "only %d objects in the fixture", len(came))
	if !reflect.DeepEqual(made, came) {
		for name, text := range came {
			if made[name] != text {
				t.Errorf("%s differs:\n  released: %q\n  this build: %q", name, text, made[name])
			}
		}
		for name := range made {
			if _, ok := came[name]; !ok {
				t.Errorf("%s is new in this build", name)
			}
		}
	}
}
