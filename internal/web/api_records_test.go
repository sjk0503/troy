package web

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/sjk0503/troy/internal/core"
)

// The ids of a list of record summaries, in order.
func ids(t *testing.T, records []any) []int64 {
	t.Helper()
	out := make([]int64, 0, len(records))
	for _, item := range records {
		out = append(out, number(t, asObject(t, item), "id"))
	}
	return out
}

func sameIDs(got []int64, want ...int64) bool {
	if len(got) != len(want) {
		return false
	}
	for index := range got {
		if got[index] != want[index] {
			return false
		}
	}
	return true
}

func TestRecordsAreListedByWhatIsAsked(t *testing.T) {
	h := newHarness(t)
	agent := h.outside("claude-code/a3f")
	shop := h.project("Shop")
	blog := h.project("Blog")

	save := func(project core.Project, kind core.RecordKind, status core.RecordStatus, title string, tags ...string) int64 {
		h.clock.advance(time.Minute)
		return h.save(agent, core.RecordDraft{ProjectID: project.ID, Kind: kind, Status: status, Title: title, Tags: tags}).ID
	}
	task := save(shop, core.KindTask, core.StatusOpen, "Add the export command", "cli")
	doing := save(shop, core.KindTask, core.StatusDoing, "Rewrite the cart total", "Cart")
	oldDecision := save(shop, core.KindDecision, core.StatusOpen, "Store prices as floats", "cart")
	decision := save(shop, core.KindDecision, core.StatusOpen, "Store prices in minor units", "cart")
	note := save(blog, core.KindNote, core.StatusDone, "The feed is cached for an hour")
	h.clock.advance(time.Minute)
	if _, err := agent.Link(decision, oldDecision, core.Supersedes, ""); err != nil {
		t.Fatal(err)
	}
	// The oldest record becomes the most recently updated one.
	h.clock.advance(time.Minute)
	if _, err := agent.Update(task, core.RecordPatch{Append: core.Ptr("Outcome: writes Markdown.")}); err != nil {
		t.Fatal(err)
	}

	all := h.get("/api/records?superseded=1").ok().array()
	for _, item := range all {
		wantKeys(t, asObject(t, item), summaryKeys...)
	}
	for query, want := range map[string][]int64{
		// Every project, most recently updated first; a replaced record only when asked.
		"":                             {task, note, decision, doing},
		"?superseded=1":                {task, note, decision, oldDecision, doing},
		"?superseded=0":                {task, note, decision, doing},
		"?sort=updated":                {task, note, decision, doing},
		"?sort=created":                {note, decision, doing, task},
		"?sort=created&superseded=1":   {note, decision, oldDecision, doing, task},
		"?project=1":                   {task, decision, doing},
		"?project=2":                   {note},
		"?kind=task":                   {task, doing},
		"?kind=decision,note":          {note, decision},
		"?kind=decision, note ,":       {note, decision},
		"?status=doing":                {doing},
		"?status=open,doing&kind=task": {task, doing},
		"?status=done":                 {note},
		"?status=dropped":              {},
		"?tag=cart":                    {decision, doing}, // compared without case
		"?tag=CART&superseded=1":       {decision, oldDecision, doing},
		"?tag=cli":                     {task},
		"?tag=nothing":                 {},
		"?limit=2":                     {task, note},
		"?limit=2&offset=1":            {note, decision},
		"?offset=3":                    {doing},
		"?offset=10":                   {},
		"?limit=0":                     {},
		"?limit=5000":                  {task, note, decision, doing},
		"?project=&kind=&status=&tag=": {task, note, decision, doing},
		"?project=1&kind=task&status=open&tag=cli&sort=created&limit=1&offset=0": {task},
	} {
		got := ids(t, h.get("/api/records"+strings.ReplaceAll(query, " ", "%20")).ok().array())
		if !sameIDs(got, want...) {
			t.Errorf("/api/records%s: %v, want %v", query, got, want)
		}
	}

	for query, want := range map[string]string{
		"?kind=bug":                           `"bug" is not a record kind. Use task, decision, note, result or prompt.`,
		"?kind=task,bug":                      `"bug" is not a record kind. Use task, decision, note, result or prompt.`,
		"?status=blocked":                     `"blocked" is not a status. Use open, doing, done or dropped.`,
		"?sort=title":                         `"title" is not a sort order. Use updated or created.`,
		"?project=shop":                       `"shop" is not a number for project.`,
		"?limit=-1":                           `"-1" is not a number for limit.`,
		"?limit=ten":                          `"ten" is not a number for limit.`,
		"?offset=1.5":                         `"1.5" is not a number for offset.`,
		"?limit=1e3":                          `"1e3" is not a number for limit.`,
		"?project=" + strings.Repeat("9", 16): `"9999999999999999" is not a number for project.`,
	} {
		if got := h.get("/api/records"+query).wantError(http.StatusBadRequest, kindInvalid); got != want {
			t.Errorf("/api/records%s: message %q, want %q", query, got, want)
		}
	}
	// A project that is named and does not exist is not an empty list.
	if got := h.get("/api/records?project=999").wantError(http.StatusNotFound, kindNotFound); got != "No project #999." {
		t.Errorf("message %q", got)
	}
}

func TestRecordsListsTwoHundredUnlessAskedForMore(t *testing.T) {
	h := newHarness(t)
	project := h.project("Shop")
	for index := 0; index < core.DefaultListLimit+5; index++ {
		h.save(h.store, core.RecordDraft{ProjectID: project.ID, Kind: core.KindNote, Title: "Note " + strings.Repeat("i", index%7) + string(rune('a'+index%26)) + idPath("", int64(index))})
	}
	if got := len(h.get("/api/records").ok().array()); got != core.DefaultListLimit {
		t.Errorf("%d records by default, want %d", got, core.DefaultListLimit)
	}
	if got := len(h.get("/api/records?limit=1000").ok().array()); got != core.DefaultListLimit+5 {
		t.Errorf("%d records with limit=1000, want all %d", got, core.DefaultListLimit+5)
	}
	if got := len(h.get("/api/records?limit=999999").ok().array()); got != core.DefaultListLimit+5 {
		t.Errorf("%d records with a limit above the most, want all %d", got, core.DefaultListLimit+5)
	}
}

func TestRecordDetail(t *testing.T) {
	h := newHarness(t)
	claude := h.outside("claude-code/a3f")
	codex := h.outside("codex/7c1")
	shop := h.project("Shop")

	schema := h.save(codex, core.RecordDraft{ProjectID: shop.ID, Kind: core.KindTask, Title: "Design the order schema", Status: core.StatusDoing, Paths: []string{"db/schema.sql"}})
	other := h.save(codex, core.RecordDraft{ProjectID: shop.ID, Kind: core.KindDecision, Title: "Charge on shipment"})
	epic := h.save(claude, core.RecordDraft{ProjectID: shop.ID, Kind: core.KindTask, Title: "Checkout"})
	h.clock.advance(time.Minute)
	record := h.save(claude, core.RecordDraft{
		ProjectID: shop.ID, Kind: core.KindTask, Title: "Add the export command for orders, with every line item and the totals",
		Body: "Writes every order\nas   CSV.", Tags: []string{"cli", "orders"}, Paths: []string{"db/schema.sql", "cmd/export.go"},
		Parent: &epic.ID,
		Links: []core.LinkDraft{
			{To: schema.ID, Relation: core.DependsOn, Note: "needs the columns"},
			{To: other.ID, Relation: core.ConflictsWith, Note: "exports before shipment"},
		},
	})
	later := h.save(claude, core.RecordDraft{ProjectID: shop.ID, Kind: core.KindResult, Title: "Export of September",
		Links: []core.LinkDraft{{To: record.ID, Relation: core.DerivedFrom}}})

	detail := h.get(idPath("/api/records/", record.ID)).ok().object()
	wantKeys(t, detail, "record", "project", "links", "advisories")

	got := member(t, detail, "record")
	wantKeys(t, got, recordKeys...)
	for name, want := range map[string]any{
		"id": float64(record.ID), "projectId": float64(shop.ID), "kind": "task", "status": "open",
		"title":    "Add the export command for orders, with every line item and the totals",
		"headline": "Add the export command for orders…",
		"preview":  "Writes every order as CSV.",
		"body":     "Writes every order\nas   CSV.",
		"source":   "claude-code/a3f", "assignee": nil, "claimedAt": nil, "stale": false, "isSuperseded": false,
		"linkCount": float64(4), "rev": float64(1),
		"createdAt": float64(testStart.Add(time.Minute).UnixMilli()), "updatedAt": float64(testStart.Add(time.Minute).UnixMilli()),
	} {
		if got[name] != want {
			t.Errorf("record.%s is %v, want %v", name, got[name], want)
		}
	}
	if tags := items(t, got, "tags"); len(tags) != 2 || tags[0] != "cli" || tags[1] != "orders" {
		t.Errorf("tags %v", tags)
	}
	if paths := items(t, got, "paths"); len(paths) != 2 || paths[0] != "db/schema.sql" {
		t.Errorf("paths %v", paths)
	}

	project := member(t, detail, "project")
	wantKeys(t, project, "id", "name")
	if number(t, project, "id") != shop.ID || project["name"] != "Shop" {
		t.Errorf("project %v", project)
	}

	// Links seen from the record: outgoing first, by relation, each with its phrase.
	links := items(t, detail, "links")
	type seen struct {
		other    int64
		relation string
		outgoing bool
		phrase   string
	}
	want := []seen{
		{epic.ID, "part_of", true, "part of"},
		{schema.ID, "depends_on", true, "depends on"},
		{later.ID, "derived_from", false, "led to"},
		{other.ID, "conflicts_with", false, "conflicts with"},
	}
	if len(links) != len(want) {
		t.Fatalf("%d links, want %d: %v", len(links), len(want), links)
	}
	for index, item := range links {
		linked := asObject(t, item)
		wantKeys(t, linked, "link", "other", "isOutgoing", "phrase")
		link := member(t, linked, "link")
		wantKeys(t, link, linkKeys...)
		wantKeys(t, member(t, linked, "other"), summaryKeys...)
		got := seen{number(t, member(t, linked, "other"), "id"), link["relation"].(string), linked["isOutgoing"].(bool), linked["phrase"].(string)}
		if got != want[index] {
			t.Errorf("link %d: %+v, want %+v", index, got, want[index])
		}
		if link["createdBy"] != "claude-code/a3f" {
			t.Errorf("link %d was made by %v", index, link["createdBy"])
		}
	}
	// A symmetric link is stored with the smaller id as its source.
	conflict := member(t, asObject(t, links[3]), "link")
	if number(t, conflict, "sourceId") != other.ID || number(t, conflict, "targetId") != record.ID || conflict["note"] != "exports before shipment" {
		t.Errorf("the conflict link: %v", conflict)
	}

	// What the person should know before working on it, seen as the app.
	advisories := items(t, detail, "advisories")
	kinds := map[string]string{}
	for _, item := range advisories {
		advisory := asObject(t, item)
		wantKeys(t, advisory, "kind", "other", "detail")
		wantKeys(t, member(t, advisory, "other"), summaryKeys...)
		kinds[advisory["kind"].(string)] = advisory["detail"].(string)
	}
	if len(advisories) != 2 || kinds["unfinishedDependency"] != "needs the columns" || kinds["conflict"] != "exports before shipment" {
		t.Errorf("advisories %v", kinds)
	}

	// The other end of a link reads the other way round.
	fromSchema := items(t, h.get(idPath("/api/records/", schema.ID)).ok().object(), "links")
	if len(fromSchema) != 1 || asObject(t, fromSchema[0])["phrase"] != "blocks" || asObject(t, fromSchema[0])["isOutgoing"] != false {
		t.Errorf("seen from the prerequisite: %v", fromSchema)
	}
	fromSchemaRecord := member(t, h.get(idPath("/api/records/", schema.ID)).ok().object(), "record")
	if fromSchemaRecord["assignee"] != "codex/7c1" || number(t, fromSchemaRecord, "claimedAt") != testStart.UnixMilli() {
		t.Errorf("a claimed record: assignee %v since %v", fromSchemaRecord["assignee"], fromSchemaRecord["claimedAt"])
	}
	// A record without links or advisories has empty lists.
	alone := h.get(idPath("/api/records/", epic.ID+100)).wantError(http.StatusNotFound, kindNotFound)
	if alone != "No record #"+idPath("", epic.ID+100)+"." {
		t.Errorf("message %q", alone)
	}
	bare := h.save(claude, core.RecordDraft{ProjectID: shop.ID, Kind: core.KindNote, Title: "Alone"})
	bareDetail := h.get(idPath("/api/records/", bare.ID)).ok().object()
	if len(items(t, bareDetail, "links")) != 0 || len(items(t, bareDetail, "advisories")) != 0 {
		t.Errorf("a record on its own: %v", bareDetail)
	}
	for _, path := range []string{"/api/records/abc", "/api/records/-1", "/api/records/1.0", "/api/records/0x1"} {
		h.get(path).wantError(http.StatusNotFound, kindNotFound)
	}
}

func TestVersionsHoldWhatChanged(t *testing.T) {
	h := newHarness(t)
	shop := h.project("Shop")
	record := h.save(h.store, core.RecordDraft{ProjectID: shop.ID, Kind: core.KindTask, Title: "Add the export command", Body: "First."})
	path := idPath("/api/records/", record.ID)

	if none := h.get(path + "/versions").ok().array(); len(none) != 0 {
		t.Errorf("a new record has %d versions, want none", len(none))
	}
	h.clock.advance(time.Minute)
	h.patch(path, map[string]any{"title": "Add the export command for orders"}).ok()
	h.clock.advance(time.Minute)
	h.patch(path, map[string]any{"tags": []string{"cli"}, "status": "doing"}).ok()
	h.clock.advance(time.Minute)
	h.patch(path, map[string]any{"status": "done", "append": "Outcome: shipped.", "kind": "result", "paths": []string{"cmd/export.go"}}).ok()

	versions := h.get(path + "/versions").ok().array()
	if len(versions) != 3 {
		t.Fatalf("%d versions, want 3: %v", len(versions), versions)
	}
	always := []string{"id", "recordId", "rev", "actor", "changedAt"}
	// Newest first, each with the values from before its change and nothing else.
	newest := asObject(t, versions[0])
	wantKeys(t, newest, append(always, "status", "body", "kind", "paths", "assignee")...)
	if newest["status"] != "doing" || newest["body"] != "First." || newest["kind"] != "task" || newest["assignee"] != "app" || number(t, newest, "rev") != 3 {
		t.Errorf("the newest version: %v", newest)
	}
	if paths := items(t, newest, "paths"); len(paths) != 0 {
		t.Errorf("the paths before the change were none, got %v", paths)
	}
	middle := asObject(t, versions[1])
	wantKeys(t, middle, append(always, "tags", "status")...)
	if middle["status"] != "open" || number(t, middle, "rev") != 2 {
		t.Errorf("the middle version: %v", middle)
	}
	// A list that was empty before is there as an empty list, not left out.
	if tags := items(t, middle, "tags"); len(tags) != 0 {
		t.Errorf("the tags before the change were none, got %v", tags)
	}
	oldest := asObject(t, versions[2])
	wantKeys(t, oldest, append(always, "title")...)
	if oldest["title"] != "Add the export command" || number(t, oldest, "rev") != 1 || oldest["actor"] != "app" ||
		number(t, oldest, "recordId") != record.ID || number(t, oldest, "changedAt") != testStart.Add(time.Minute).UnixMilli() {
		t.Errorf("the oldest version: %v", oldest)
	}

	// A move records the project it came from.
	blog := h.project("Blog")
	h.patch(path, map[string]any{"projectId": blog.ID}).ok()
	moved := asObject(t, h.get(path + "/versions").ok().array()[0])
	wantKeys(t, moved, append(always, "projectId")...)
	if number(t, moved, "projectId") != shop.ID {
		t.Errorf("the version of the move: %v", moved)
	}

	h.get("/api/records/999/versions").wantError(http.StatusNotFound, kindNotFound)
}

func TestCreateRecord(t *testing.T) {
	h := newHarness(t)
	shop := h.project("Shop")
	agent := h.outside("codex/7c1")
	epic := h.save(agent, core.RecordDraft{ProjectID: shop.ID, Kind: core.KindTask, Title: "Checkout"})
	schema := h.save(agent, core.RecordDraft{ProjectID: shop.ID, Kind: core.KindTask, Title: "Design the order schema", Status: core.StatusDoing, Paths: []string{"db"}})
	h.save(agent, core.RecordDraft{ProjectID: shop.ID, Kind: core.KindTask, Title: "Add the export command for invoices"})

	saved := h.post("/api/records", map[string]any{
		"projectId": shop.ID, "kind": "task", "title": "  Add the export command for orders  ",
		"body": "Writes every order as CSV.", "tags": []string{"cli", "CLI", " orders "}, "paths": []string{"./db/schema.sql", "cmd/export.go/"},
		"status": "doing", "parent": epic.ID,
		"links": []map[string]any{{"to": schema.ID, "relation": "depends_on", "note": "needs the columns"}},
	}).ok().object()
	wantKeys(t, saved, "record", "links", "deduplicated", "similar", "advisories")

	record := member(t, saved, "record")
	wantKeys(t, record, recordKeys...)
	// Written as the app, and a record saved as doing is claimed by it.
	for name, want := range map[string]any{
		"title": "Add the export command for orders", "kind": "task", "status": "doing", "source": "app", "assignee": "app",
		"claimedAt": float64(testStart.UnixMilli()), "rev": float64(1), "linkCount": float64(2), "projectId": float64(shop.ID),
	} {
		if record[name] != want {
			t.Errorf("record.%s is %v, want %v", name, record[name], want)
		}
	}
	if tags := items(t, record, "tags"); len(tags) != 2 || tags[0] != "cli" || tags[1] != "orders" {
		t.Errorf("tags %v, want them trimmed and each once", tags)
	}
	if paths := items(t, record, "paths"); len(paths) != 2 || paths[0] != "db/schema.sql" || paths[1] != "cmd/export.go" {
		t.Errorf("paths %v, want them normalized", paths)
	}
	if saved["deduplicated"] != false {
		t.Errorf("deduplicated %v", saved["deduplicated"])
	}

	links := items(t, saved, "links")
	if len(links) != 2 {
		t.Fatalf("%d links, want the parent and the dependency: %v", len(links), links)
	}
	for _, item := range links {
		wantKeys(t, asObject(t, item), linkKeys...)
	}
	if parent := asObject(t, links[0]); parent["relation"] != "part_of" || number(t, parent, "targetId") != epic.ID || parent["createdBy"] != "app" {
		t.Errorf("the parent link: %v", parent)
	}
	if dependency := asObject(t, links[1]); dependency["relation"] != "depends_on" || dependency["note"] != "needs the columns" {
		t.Errorf("the dependency link: %v", dependency)
	}

	// Existing records that resemble it, best first: the invoice export above all.
	similar := items(t, saved, "similar")
	if len(similar) == 0 {
		t.Fatal("no similar records, want the invoice export")
	}
	for _, item := range similar {
		wantKeys(t, asObject(t, item), "record", "score")
		wantKeys(t, member(t, asObject(t, item), "record"), summaryKeys...)
		if score := asObject(t, item)["score"].(float64); score < core.LimitSimilarThreshold || score > 1 {
			t.Errorf("score %v", score)
		}
	}
	if best := member(t, asObject(t, similar[0]), "record"); best["title"] != "Add the export command for invoices" {
		t.Errorf("the most similar record is %v", best["title"])
	}

	// It depends on unfinished work, and another agent is in the same files.
	advisories := items(t, saved, "advisories")
	kinds := map[string]bool{}
	for _, item := range advisories {
		wantKeys(t, asObject(t, item), "kind", "other", "detail")
		kinds[asObject(t, item)["kind"].(string)] = true
	}
	if !kinds["unfinishedDependency"] {
		t.Errorf("advisories %v, want the unfinished dependency", advisories)
	}

	// Saved again unchanged within ten minutes: the same record, not a second one.
	again := h.post("/api/records", map[string]any{
		"projectId": shop.ID, "kind": "task", "title": "Add the export command for orders",
		"body": "Writes every order as CSV.", "tags": []string{"cli", "orders"}, "paths": []string{"db/schema.sql", "cmd/export.go"}, "status": "doing",
	}).ok().object()
	if again["deduplicated"] != true || number(t, member(t, again, "record"), "id") != number(t, record, "id") {
		t.Errorf("the same record saved twice: %v", again)
	}
	if len(items(t, again, "similar")) != 0 || len(items(t, again, "links")) != 0 {
		t.Errorf("a repeat lists no similar records and no new links: %v", again)
	}

	// The least a record needs.
	least := h.post("/api/records", map[string]any{"projectId": shop.ID, "kind": "note", "title": "Just a note"}).ok().object()
	note := member(t, least, "record")
	if note["status"] != "open" || note["body"] != "" || note["assignee"] != nil || len(items(t, note, "tags")) != 0 || len(items(t, note, "paths")) != 0 {
		t.Errorf("a record made from the least: %v", note)
	}
	if len(items(t, least, "links")) != 0 || len(items(t, least, "advisories")) != 0 {
		t.Errorf("lists of a plain save: %v", least)
	}

	count := func() int {
		records, err := h.store.List(core.RecordQuery{})
		if err != nil {
			t.Fatal(err)
		}
		return len(records)
	}
	before := count()
	for _, refused := range []struct {
		body    map[string]any
		status  int
		kind    string
		message string
	}{
		{map[string]any{"kind": "task", "title": "No project"}, 400, kindInvalid, `A record belongs to a project: "projectId" is missing.`},
		{map[string]any{"projectId": 999, "kind": "task", "title": "Nowhere"}, 404, kindNotFound, "No project #999."},
		{map[string]any{"projectId": shop.ID, "title": "No kind"}, 400, kindInvalid, `"" is not a record kind. Use task, decision, note, result or prompt.`},
		{map[string]any{"projectId": shop.ID, "kind": "bug", "title": "Wrong kind"}, 400, kindInvalid, `"bug" is not a record kind. Use task, decision, note, result or prompt.`},
		{map[string]any{"projectId": shop.ID, "kind": "task", "title": "Wrong status", "status": "blocked"}, 400, kindInvalid, `"blocked" is not a status. Use open, doing, done or dropped.`},
		{map[string]any{"projectId": shop.ID, "kind": "task"}, 400, kindInvalid, "Title must not be empty."},
		{map[string]any{"projectId": shop.ID, "kind": "task", "title": strings.Repeat("t", 241)}, 400, kindInvalid, "Title is 241 characters long; the limit is 240."},
		{map[string]any{"projectId": shop.ID, "kind": "task", "title": "Lost parent", "parent": 999}, 404, kindNotFound, "No record #999."},
		{map[string]any{"projectId": shop.ID, "kind": "task", "title": "Lost link", "links": []map[string]any{{"to": 999, "relation": "depends_on"}}}, 404, kindNotFound, "No record #999."},
		{map[string]any{"projectId": shop.ID, "kind": "task", "title": "No target", "links": []map[string]any{{"relation": "depends_on"}}}, 400, kindInvalid, `A link names the record it points to: "to" is missing.`},
		{map[string]any{"projectId": shop.ID, "kind": "task", "title": "Wrong relation", "links": []map[string]any{{"to": epic.ID, "relation": "blocks"}}}, 400, kindInvalid,
			`"blocks" is not a relation. Use part_of, depends_on, derived_from, supersedes, relates_to or conflicts_with.`},
	} {
		if got := h.post("/api/records", refused.body).wantError(refused.status, refused.kind); got != refused.message {
			t.Errorf("%v: message %q, want %q", refused.body, got, refused.message)
		}
	}
	if after := count(); after != before {
		t.Errorf("refused saves stored %d records", after-before)
	}
}

func TestUpdateRecordAlwaysTakesOverAClaim(t *testing.T) {
	h := newHarness(t)
	shop := h.project("Shop")
	blog := h.project("Blog")
	claude := h.outside("claude-code/a3f")
	codex := h.outside("codex/7c1")
	record := h.save(claude, core.RecordDraft{ProjectID: shop.ID, Kind: core.KindTask, Title: "Add the export command", Body: "First.", Status: core.StatusDoing})
	path := idPath("/api/records/", record.ID)

	// Another agent is refused: the record is in progress by the first.
	done := core.StatusDone
	if _, err := codex.Update(record.ID, core.RecordPatch{Status: &done}); !core.IsConflict(err) {
		t.Fatalf("another agent closing a claimed record: %v, want a conflict", err)
	}
	if _, err := codex.Update(record.ID, core.RecordPatch{ProjectID: &blog.ID}); !core.IsConflict(err) {
		t.Fatalf("another agent moving a claimed record: %v, want a conflict", err)
	}

	// The person is not: what is changed in the app is their decision.
	h.clock.advance(time.Hour)
	moved := h.patch(path, map[string]any{"projectId": blog.ID}).ok().object()
	wantKeys(t, moved, "record", "changed", "advisories", "movedFrom")
	if moved["changed"] != true || number(t, moved, "movedFrom") != shop.ID || number(t, member(t, moved, "record"), "projectId") != blog.ID {
		t.Errorf("moving a record another agent holds: %v", moved)
	}
	if holder := member(t, moved, "record")["assignee"]; holder != "claude-code/a3f" {
		t.Errorf("a move leaves the claim with %v", holder)
	}

	claimed := h.patch(path, map[string]any{"status": "doing"}).ok().object()
	taken := member(t, claimed, "record")
	wantKeys(t, taken, recordKeys...)
	if taken["assignee"] != "app" || number(t, taken, "claimedAt") != h.clock.now().UnixMilli() || claimed["movedFrom"] != nil {
		t.Errorf("taking over the claim: %v", claimed)
	}

	closed := h.patch(path, map[string]any{"status": "done", "append": "Outcome: shipped."}).ok().object()
	final := member(t, closed, "record")
	if final["status"] != "done" || final["assignee"] != nil || final["claimedAt"] != nil || final["body"] != "First.\n\nOutcome: shipped." {
		t.Errorf("closing it: %v", final)
	}
	if number(t, final, "rev") != 4 {
		t.Errorf("rev %v after three changes, want 4", final["rev"])
	}

	// A change that changes nothing says so and writes nothing.
	same := h.patch(path, map[string]any{"status": "done", "title": "Add the export command"}).ok().object()
	if same["changed"] != false || number(t, member(t, same, "record"), "rev") != 4 {
		t.Errorf("no change: %v", same)
	}
	empty := h.patch(path, map[string]any{}).ok().object()
	if empty["changed"] != false || len(items(t, empty, "advisories")) != 0 {
		t.Errorf("an empty change: %v", empty)
	}

	// Every field at once, with the revision the app read.
	h.clock.advance(time.Minute)
	edited := h.patch(path, map[string]any{
		"title": "Export orders as CSV", "body": "Rewritten.", "kind": "result", "status": "open",
		"tags": []string{"cli"}, "paths": []string{"cmd/export.go"}, "expectedRev": 4,
	}).ok().object()
	now := member(t, edited, "record")
	if now["title"] != "Export orders as CSV" || now["body"] != "Rewritten." || now["kind"] != "result" || now["status"] != "open" ||
		len(items(t, now, "tags")) != 1 || len(items(t, now, "paths")) != 1 || number(t, now, "rev") != 5 {
		t.Errorf("after the edit: %v", now)
	}
	if number(t, now, "updatedAt") != h.clock.now().UnixMilli() {
		t.Errorf("updatedAt %v", now["updatedAt"])
	}

	archived := core.ProjectArchived
	if _, err := h.store.UpdateProject(shop.ID, core.ProjectPatch{Status: &archived}); err != nil {
		t.Fatal(err)
	}
	for _, refused := range []struct {
		body    map[string]any
		status  int
		kind    string
		message string
	}{
		{map[string]any{"title": "Too late", "expectedRev": 4}, 409, kindConflict, ""},
		{map[string]any{"body": "One", "append": "Two"}, 400, kindInvalid, "Pass either body (replace the text) or append (add to it), not both."},
		{map[string]any{"title": "  "}, 400, kindInvalid, "Title must not be empty."},
		{map[string]any{"kind": "bug"}, 400, kindInvalid, `"bug" is not a record kind. Use task, decision, note, result or prompt.`},
		{map[string]any{"status": "blocked"}, 400, kindInvalid, `"blocked" is not a status. Use open, doing, done or dropped.`},
		{map[string]any{"projectId": 999}, 404, kindNotFound, "No project #999."},
		{map[string]any{"projectId": shop.ID}, 409, kindConflict, ""},
		{map[string]any{"tags": "cli"}, 400, kindInvalid, `"tags" must be a list of text.`},
		{map[string]any{"expectedRev": "5"}, 400, kindInvalid, `"expectedRev" must be a whole number.`},
	} {
		got := h.patch(path, refused.body).wantError(refused.status, refused.kind)
		if refused.message != "" && got != refused.message {
			t.Errorf("%v: message %q, want %q", refused.body, got, refused.message)
		}
	}
	if got := h.patch(path, map[string]any{"title": "Too late", "expectedRev": 4}).wantError(409, kindConflict); !strings.Contains(got, "revision 5") {
		t.Errorf("a stale revision: message %q should name the revision", got)
	}
	h.patch("/api/records/999", map[string]any{"title": "Nobody"}).wantError(http.StatusNotFound, kindNotFound)
	if unchanged, _ := h.store.Record(record.ID); unchanged.Rev != 5 || unchanged.Title != "Export orders as CSV" {
		t.Errorf("refused changes changed the record: %+v", unchanged)
	}
}

func TestDeleteRecord(t *testing.T) {
	h := newHarness(t)
	shop := h.project("Shop")
	agent := h.outside("claude-code/a3f")
	// Even one an agent is working on: deleting is the person's decision too.
	record := h.save(agent, core.RecordDraft{ProjectID: shop.ID, Kind: core.KindTask, Title: "Add the export command", Status: core.StatusDoing})
	path := idPath("/api/records/", record.ID)

	deleted := h.delete(path)
	if deleted.status != http.StatusNoContent || len(deleted.body) != 0 {
		t.Errorf("DELETE: status %d with body %q, want 204 and none", deleted.status, deleted.body)
	}
	h.get(path).wantError(http.StatusNotFound, kindNotFound)
	if got := h.delete(path).wantError(http.StatusNotFound, kindNotFound); got != "No record #1." {
		t.Errorf("message %q", got)
	}
	h.delete("/api/records/abc").wantError(http.StatusNotFound, kindNotFound)
}

func TestSearch(t *testing.T) {
	h := newHarness(t)
	shop := h.project("Shop")
	blog := h.project("Blog")
	agent := h.outside("claude-code/a3f")
	webhook := h.save(agent, core.RecordDraft{ProjectID: shop.ID, Kind: core.KindTask, Title: "결제 웹훅 중복 처리", Body: "같은 이벤트가 두 번 오면 주문이 두 개 생긴다.", Tags: []string{"payments"}})
	h.clock.advance(time.Minute)
	decision := h.save(agent, core.RecordDraft{ProjectID: shop.ID, Kind: core.KindDecision, Title: "Deduplicate webhooks by event id",
		Body: strings.Repeat("Background. ", 30) + "The webhook table gets a unique index on the event id. " + strings.Repeat("More detail. ", 30), Status: core.StatusDone})
	h.clock.advance(time.Minute)
	feed := h.save(agent, core.RecordDraft{ProjectID: blog.ID, Kind: core.KindNote, Title: "The feed has no webhook", Tags: []string{"feed"}})

	hits := h.get("/api/search?q=webhook").ok().array()
	if got := ids(t, func() []any {
		var records []any
		for _, item := range hits {
			hit := asObject(t, item)
			wantKeys(t, hit, "record", "snippet")
			wantKeys(t, member(t, hit, "record"), summaryKeys...)
			records = append(records, hit["record"])
		}
		return records
	}()); len(got) != 2 {
		t.Errorf("webhook is in %v, want two records", got)
	}
	found := func(query string) []int64 {
		t.Helper()
		var records []any
		for _, item := range h.get("/api/search" + query).ok().array() {
			records = append(records, asObject(t, item)["record"])
		}
		got := ids(t, records)
		// Whatever the order, which depends on the index, the set is what counts here.
		for i := range got {
			for j := i + 1; j < len(got); j++ {
				if got[j] < got[i] {
					got[i], got[j] = got[j], got[i]
				}
			}
		}
		return got
	}
	for query, want := range map[string][]int64{
		"?q=webhook":            {decision.ID, feed.ID},
		"?q=WEBHOOK":            {decision.ID, feed.ID},
		"?q=%EA%B2%B0%EC%A0%9C": {webhook.ID}, // 결제: two characters, below what the index takes
		"?q=%EC%9B%B9%ED%9B%85+%EC%A4%91%EB%B3%B5": {webhook.ID},
		"?q=webhook+event":                         {decision.ID},
		"?q=payments":                              {webhook.ID}, // a tag
		"?q=webhook&project=2":                     {feed.ID},
		"?q=webhook&kind=decision":                 {decision.ID},
		"?q=webhook&kind=note,decision":            {decision.ID, feed.ID},
		"?q=webhook&status=done":                   {decision.ID},
		"?q=webhook&tag=feed":                      {feed.ID},
		"?q=webhook&limit=1":                       nil,
		"?q=nothing-like-this":                     {},
	} {
		got := found(query)
		if query == "?q=webhook&limit=1" {
			if len(got) != 1 {
				t.Errorf("/api/search%s: %d hits, want 1", query, len(got))
			}
			continue
		}
		if !sameIDs(got, want...) {
			t.Errorf("/api/search%s: %v, want %v", query, got, want)
		}
	}

	// The snippet is the text around the first match, on one line.
	for _, item := range hits {
		hit := asObject(t, item)
		if number(t, member(t, hit, "record"), "id") != decision.ID {
			continue
		}
		snippet := hit["snippet"].(string)
		if !strings.Contains(snippet, "The webhook table") || !strings.HasPrefix(snippet, "…") || !strings.HasSuffix(snippet, "…") || strings.Contains(snippet, "\n") {
			t.Errorf("snippet %q", snippet)
		}
	}

	for query, want := range map[string]string{
		"":                       "Search text is empty.",
		"?q=":                    "Search text is empty.",
		"?q=+++":                 "Search text is empty.",
		"?q=webhook&kind=bug":    `"bug" is not a record kind. Use task, decision, note, result or prompt.`,
		"?q=webhook&status=late": `"late" is not a status. Use open, doing, done or dropped.`,
		"?q=webhook&limit=many":  `"many" is not a number for limit.`,
		"?q=" + strings.Repeat("a", core.LimitSearchQuery+1): "Search text is 301 characters long; the limit is 300.",
	} {
		if got := h.get("/api/search"+query).wantError(http.StatusBadRequest, kindInvalid); got != want {
			t.Errorf("/api/search%s: message %q, want %q", query, got, want)
		}
	}
	h.get("/api/search?q=webhook&project=999").wantError(http.StatusNotFound, kindNotFound)
}

func TestSearchReturnsTwentyHitsUnlessAskedOtherwise(t *testing.T) {
	h := newHarness(t)
	shop := h.project("Shop")
	for index := 0; index < 120; index++ {
		h.save(h.store, core.RecordDraft{ProjectID: shop.ID, Kind: core.KindNote, Title: "Webhook note " + idPath("", int64(index))})
	}
	for query, want := range map[string]int{
		"?q=webhook":            core.DefaultSearchLimit,
		"?q=webhook&limit=50":   50,
		"?q=webhook&limit=100":  100,
		"?q=webhook&limit=5000": core.LimitSearchLimit,
		"?q=webhook&limit=0":    1, // the least a search returns
	} {
		if got := len(h.get("/api/search" + query).ok().array()); got != want {
			t.Errorf("/api/search%s: %d hits, want %d", query, got, want)
		}
	}
}

func TestSimilar(t *testing.T) {
	h := newHarness(t)
	shop := h.project("Shop")
	blog := h.project("Blog")
	orders := h.save(h.store, core.RecordDraft{ProjectID: shop.ID, Kind: core.KindTask, Title: "Add the export command for orders", Tags: []string{"cli"}})
	invoices := h.save(h.store, core.RecordDraft{ProjectID: shop.ID, Kind: core.KindTask, Title: "Add the export command for invoices"})
	h.save(h.store, core.RecordDraft{ProjectID: shop.ID, Kind: core.KindNote, Title: "결제 웹훅 중복 처리"})
	h.save(h.store, core.RecordDraft{ProjectID: blog.ID, Kind: core.KindTask, Title: "Add the export command for posts"})

	similar := h.get("/api/similar?project=1&title=Add+the+export+command+for+orders&tags=cli,+tools").ok().array()
	if len(similar) != 2 {
		t.Fatalf("%d similar records, want the two of the project: %v", len(similar), similar)
	}
	var previous float64 = 2
	for _, item := range similar {
		entry := asObject(t, item)
		wantKeys(t, entry, "record", "score")
		wantKeys(t, member(t, entry, "record"), summaryKeys...)
		score := entry["score"].(float64)
		if score > previous || score < core.LimitSimilarThreshold || score > 1 {
			t.Errorf("score %v after %v: best first, between the threshold and 1", score, previous)
		}
		previous = score
	}
	if best := asObject(t, similar[0]); number(t, member(t, best, "record"), "id") != orders.ID || best["score"].(float64) < core.LimitDuplicateThreshold {
		t.Errorf("the best match: %v", best)
	}

	// Without the record being edited, and with nothing to compare.
	excluded := h.get(idPath("/api/similar?project=1&title=Add+the+export+command+for+orders&exclude=", orders.ID, ",999")).ok().array()
	if len(excluded) != 1 || number(t, member(t, asObject(t, excluded[0]), "record"), "id") != invoices.ID {
		t.Errorf("with the record itself excluded: %v", excluded)
	}
	for _, query := range []string{"?project=1", "?project=1&title=", "?project=1&title=zzzz+qqqq", "?project=2&title=%EA%B2%B0%EC%A0%9C"} {
		if none := h.get("/api/similar" + query).ok().array(); len(none) != 0 {
			t.Errorf("/api/similar%s: %v, want none", query, none)
		}
	}

	if got := h.get("/api/similar?title=export").wantError(http.StatusBadRequest, kindInvalid); got != "Similar records are looked up in one project: pass project." {
		t.Errorf("message %q", got)
	}
	if got := h.get("/api/similar?project=1&title=export&exclude=1,x").wantError(http.StatusBadRequest, kindInvalid); got != `"x" is not a number for exclude.` {
		t.Errorf("message %q", got)
	}
	h.get("/api/similar?project=999&title=export").wantError(http.StatusNotFound, kindNotFound)
}

func TestTags(t *testing.T) {
	h := newHarness(t)
	shop := h.project("Shop")
	blog := h.project("Blog")
	h.save(h.store, core.RecordDraft{ProjectID: shop.ID, Kind: core.KindTask, Title: "One", Tags: []string{"cart", "cli"}})
	h.save(h.store, core.RecordDraft{ProjectID: shop.ID, Kind: core.KindTask, Title: "Two", Tags: []string{"Cart"}})
	h.save(h.store, core.RecordDraft{ProjectID: blog.ID, Kind: core.KindNote, Title: "Three", Tags: []string{"cart", "feed"}})

	read := func(query string) map[string]int64 {
		t.Helper()
		out := map[string]int64{}
		for _, item := range h.get("/api/tags" + query).ok().array() {
			tag := asObject(t, item)
			wantKeys(t, tag, "tag", "count")
			out[strings.ToLower(tag["tag"].(string))] = number(t, tag, "count")
		}
		return out
	}
	if all := read(""); len(all) != 3 || all["cart"] != 3 || all["cli"] != 1 || all["feed"] != 1 {
		t.Errorf("every project: %v", all)
	}
	if first := asObject(t, h.get("/api/tags").ok().array()[0]); strings.ToLower(first["tag"].(string)) != "cart" {
		t.Errorf("most used first, got %v", first)
	}
	if one := read("?project=1"); len(one) != 2 || one["cart"] != 2 || one["cli"] != 1 {
		t.Errorf("one project: %v", one)
	}
	empty := h.project("Empty")
	if none := h.get(idPath("/api/tags?project=", empty.ID)).ok().array(); len(none) != 0 {
		t.Errorf("a project without tags: %v", none)
	}
	h.get("/api/tags?project=999").wantError(http.StatusNotFound, kindNotFound)
	h.get("/api/tags?project=x").wantError(http.StatusBadRequest, kindInvalid)
}

func TestLinksCanBeMadeAndRemoved(t *testing.T) {
	h := newHarness(t)
	shop := h.project("Shop")
	first := h.save(h.store, core.RecordDraft{ProjectID: shop.ID, Kind: core.KindTask, Title: "Design the order schema"})
	second := h.save(h.store, core.RecordDraft{ProjectID: shop.ID, Kind: core.KindTask, Title: "Add the export command"})
	third := h.save(h.store, core.RecordDraft{ProjectID: shop.ID, Kind: core.KindTask, Title: "Ship the export"})

	link := h.post("/api/links", map[string]any{"from": second.ID, "to": first.ID, "relation": "depends_on", "note": "  needs the columns  "}).ok().object()
	wantKeys(t, link, linkKeys...)
	if number(t, link, "sourceId") != second.ID || number(t, link, "targetId") != first.ID || link["relation"] != "depends_on" ||
		link["note"] != "needs the columns" || link["createdBy"] != "app" || number(t, link, "createdAt") != testStart.UnixMilli() {
		t.Errorf("the link: %v", link)
	}
	// The same link again is the same link; a new note replaces the old one.
	again := h.post("/api/links", map[string]any{"from": second.ID, "to": first.ID, "relation": "depends_on", "note": "needs every column"}).ok().object()
	if number(t, again, "id") != number(t, link, "id") || again["note"] != "needs every column" {
		t.Errorf("linking twice: %v", again)
	}
	// A symmetric relation is stored with the smaller id as its source, whichever way it is asked.
	related := h.post("/api/links", map[string]any{"from": third.ID, "to": first.ID, "relation": "relates_to"}).ok().object()
	if number(t, related, "sourceId") != first.ID || number(t, related, "targetId") != third.ID || related["note"] != "" {
		t.Errorf("a symmetric link: %v", related)
	}
	h.post("/api/links", map[string]any{"from": third.ID, "to": second.ID, "relation": "depends_on"}).ok()

	for _, refused := range []struct {
		body    map[string]any
		status  int
		kind    string
		message string
	}{
		{map[string]any{"from": first.ID, "to": first.ID, "relation": "relates_to"}, 400, kindInvalid, "A record cannot be linked to itself (#1)."},
		{map[string]any{"from": first.ID, "to": 999, "relation": "relates_to"}, 404, kindNotFound, "No record #999."},
		{map[string]any{"from": first.ID, "to": second.ID, "relation": "blocks"}, 400, kindInvalid,
			`"blocks" is not a relation. Use part_of, depends_on, derived_from, supersedes, relates_to or conflicts_with.`},
		{map[string]any{"from": first.ID, "to": second.ID}, 400, kindInvalid,
			`"" is not a relation. Use part_of, depends_on, derived_from, supersedes, relates_to or conflicts_with.`},
		{map[string]any{"to": second.ID, "relation": "relates_to"}, 400, kindInvalid, `A link joins two records: "from" and "to" are their numbers.`},
		{map[string]any{"from": first.ID, "relation": "relates_to"}, 400, kindInvalid, `A link joins two records: "from" and "to" are their numbers.`},
		// first <- second <- third already: first depending on third would close the circle.
		{map[string]any{"from": first.ID, "to": third.ID, "relation": "depends_on"}, 409, kindConflict,
			"Linking #1 depends on #3 would close a cycle: #3 depends on #2 depends on #1 depends on #3. Remove one of those links first, or link the other way round."},
		{map[string]any{"from": first.ID, "to": second.ID, "relation": "relates_to", "note": strings.Repeat("n", 241)}, 400, kindInvalid,
			"Link note is 241 characters long; the limit is 240."},
	} {
		if got := h.post("/api/links", refused.body).wantError(refused.status, refused.kind); got != refused.message {
			t.Errorf("%v: message %q, want %q", refused.body, got, refused.message)
		}
	}

	path := idPath("/api/links/", number(t, link, "id"))
	deleted := h.delete(path)
	if deleted.status != http.StatusNoContent || len(deleted.body) != 0 {
		t.Errorf("DELETE: status %d with body %q, want 204 and none", deleted.status, deleted.body)
	}
	if got := h.delete(path).wantError(http.StatusNotFound, kindNotFound); got != "No link #1." {
		t.Errorf("message %q", got)
	}
	h.delete("/api/links/abc").wantError(http.StatusNotFound, kindNotFound)
	if left := items(t, h.get(idPath("/api/records/", first.ID)).ok().object(), "links"); len(left) != 1 {
		t.Errorf("%d links left on the first record, want the symmetric one", len(left))
	}
}

func TestGraph(t *testing.T) {
	h := newHarness(t)
	shop := h.project("Shop")
	blog := h.project("Blog")
	first := h.save(h.store, core.RecordDraft{ProjectID: shop.ID, Kind: core.KindTask, Title: "Design the order schema"})
	h.clock.advance(time.Minute)
	second := h.save(h.store, core.RecordDraft{ProjectID: shop.ID, Kind: core.KindTask, Title: "Add the export command",
		Links: []core.LinkDraft{{To: first.ID, Relation: core.DependsOn}}})
	h.clock.advance(time.Minute)
	post := h.save(h.store, core.RecordDraft{ProjectID: blog.ID, Kind: core.KindNote, Title: "Write about the export",
		Links: []core.LinkDraft{{To: second.ID, Relation: core.DerivedFrom}}})

	all := h.get("/api/graph").ok().object()
	wantKeys(t, all, "records", "links", "truncated")
	if got := ids(t, items(t, all, "records")); !sameIDs(got, post.ID, second.ID, first.ID) {
		t.Errorf("every project: records %v, most recently updated first", got)
	}
	for _, item := range items(t, all, "records") {
		wantKeys(t, asObject(t, item), summaryKeys...)
	}
	links := items(t, all, "links")
	if len(links) != 2 {
		t.Fatalf("%d links, want 2", len(links))
	}
	for _, item := range links {
		wantKeys(t, asObject(t, item), linkKeys...)
	}
	if all["truncated"] != false {
		t.Errorf("truncated %v", all["truncated"])
	}

	// One project: its records, and only the links whose two ends are both in it.
	one := h.get(idPath("/api/graph?project=", shop.ID)).ok().object()
	if got := ids(t, items(t, one, "records")); !sameIDs(got, second.ID, first.ID) {
		t.Errorf("one project: records %v", got)
	}
	if got := items(t, one, "links"); len(got) != 1 || asObject(t, got[0])["relation"] != "depends_on" {
		t.Errorf("one project: links %v", got)
	}
	empty := h.project("Empty")
	none := h.get(idPath("/api/graph?project=", empty.ID)).ok().object()
	if len(items(t, none, "records")) != 0 || len(items(t, none, "links")) != 0 {
		t.Errorf("an empty project: %v", none)
	}
	if got := h.get("/api/graph?project=999").wantError(http.StatusNotFound, kindNotFound); got != "No project #999." {
		t.Errorf("message %q", got)
	}
	h.get("/api/graph?project=shop").wantError(http.StatusBadRequest, kindInvalid)
}
