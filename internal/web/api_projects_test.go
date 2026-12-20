package web

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/sjk0503/troy/internal/core"
)

func TestProjectsCanBeListedCreatedChangedAndDeleted(t *testing.T) {
	h := newHarness(t)

	// Create.
	created := h.post("/api/projects", map[string]any{
		"name": "  Shop  ", "summary": "The web shop", "paths": []string{madeUpFolder("shop"), madeUpFolder("shop-admin")},
	}).ok().object()
	wantKeys(t, created, projectKeys...)
	id := number(t, created, "id")
	if created["name"] != "Shop" || created["summary"] != "The web shop" || created["status"] != "active" {
		t.Errorf("created %v", created)
	}
	if paths := items(t, created, "paths"); len(paths) != 2 || paths[0] != madeUpFolder("shop") || paths[1] != madeUpFolder("shop-admin") {
		t.Errorf("paths %v", paths)
	}
	if number(t, created, "createdAt") != testStart.UnixMilli() || number(t, created, "updatedAt") != testStart.UnixMilli() {
		t.Errorf("times %v and %v, want %d in milliseconds", created["createdAt"], created["updatedAt"], testStart.UnixMilli())
	}
	// Only a name is needed.
	plain := h.post("/api/projects", map[string]any{"name": "Blog"}).ok().object()
	if plain["summary"] != "" || len(items(t, plain, "paths")) != 0 {
		t.Errorf("a project made from a name alone: %v", plain)
	}

	// What the store refuses, in its words.
	for _, refused := range []struct {
		body    map[string]any
		status  int
		kind    string
		message string
	}{
		{map[string]any{}, http.StatusBadRequest, kindInvalid, "Project name must not be empty."},
		{map[string]any{"name": ""}, http.StatusBadRequest, kindInvalid, "Project name must not be empty."},
		{map[string]any{"name": "SHOP"}, http.StatusConflict, kindConflict, `A project named "SHOP" already exists (#1).`},
		{map[string]any{"name": "Other", "paths": []string{"relative/folder"}}, http.StatusBadRequest, kindInvalid, ""},
		{map[string]any{"name": "Other", "paths": []string{madeUpFolder("shop")}}, http.StatusConflict, kindConflict, ""},
		{map[string]any{"name": strings.Repeat("n", core.LimitProjectName+1)}, http.StatusBadRequest, kindInvalid, "Project name is 121 characters long; the limit is 120."},
	} {
		message := h.post("/api/projects", refused.body).wantError(refused.status, refused.kind)
		if refused.message != "" && message != refused.message {
			t.Errorf("%v: message %q, want %q", refused.body, message, refused.message)
		}
	}

	// List: most recently active first, archived ones only when asked.
	listed := h.get("/api/projects").ok().array()
	if len(listed) != 2 {
		t.Fatalf("%d projects, want 2", len(listed))
	}
	for _, item := range listed {
		summary := asObject(t, item)
		wantKeys(t, summary, "project", "stats")
		wantKeys(t, member(t, summary, "project"), projectKeys...)
		wantKeys(t, member(t, summary, "stats"), statsKeys...)
	}

	// Change: only what is given.
	h.clock.advance(1000)
	path := idPath("/api/projects/", id)
	renamed := h.patch(path, map[string]any{"name": "Shop v2"}).ok().object()
	wantKeys(t, renamed, projectKeys...)
	if renamed["name"] != "Shop v2" || renamed["summary"] != "The web shop" || len(items(t, renamed, "paths")) != 2 {
		t.Errorf("after a rename: %v", renamed)
	}
	if number(t, renamed, "updatedAt") <= number(t, created, "updatedAt") {
		t.Errorf("updatedAt did not move: %v", renamed["updatedAt"])
	}
	// `paths` replaces the list, and an empty list empties it.
	replaced := h.patch(path, map[string]any{"paths": []string{madeUpFolder("store")}, "summary": ""}).ok().object()
	if paths := items(t, replaced, "paths"); len(paths) != 1 || paths[0] != madeUpFolder("store") || replaced["summary"] != "" {
		t.Errorf("after replacing the folders: %v", replaced)
	}
	if emptied := h.patch(path, map[string]any{"paths": []string{}}).ok().object(); len(items(t, emptied, "paths")) != 0 {
		t.Errorf("after emptying the folders: %v", emptied)
	}
	// null is "not given".
	if same := h.patch(path, map[string]any{"name": nil, "paths": nil, "status": nil}).ok().object(); same["name"] != "Shop v2" {
		t.Errorf("null changed something: %v", same)
	}

	archived := h.patch(path, map[string]any{"status": "archived"}).ok().object()
	if archived["status"] != "archived" {
		t.Errorf("after archiving: %v", archived)
	}
	if active := h.get("/api/projects").ok().array(); len(active) != 1 {
		t.Errorf("%d active projects, want 1", len(active))
	}
	for _, flag := range []string{"?archived=1", "?archived=true"} {
		if all := h.get("/api/projects" + flag).ok().array(); len(all) != 2 {
			t.Errorf("%s: %d projects, want 2", flag, len(all))
		}
	}
	if none := h.get("/api/projects?archived=0").ok().array(); len(none) != 1 {
		t.Errorf("archived=0 lists %d projects, want the active one", len(none))
	}

	if got := h.patch(path, map[string]any{"status": "paused"}).wantError(http.StatusBadRequest, kindInvalid); got != `"paused" is not a project status. Use active or archived.` {
		t.Errorf("message %q, want the store's", got)
	}
	h.patch(path, map[string]any{"name": "Blog"}).wantError(http.StatusConflict, kindConflict)
	h.patch("/api/projects/999", map[string]any{"name": "Nobody"}).wantError(http.StatusNotFound, kindNotFound)
	h.patch("/api/projects/abc", map[string]any{"name": "Nobody"}).wantError(http.StatusNotFound, kindNotFound)

	// Delete: 204 and nothing in the body; then it is gone.
	deleted := h.delete(path)
	if deleted.status != http.StatusNoContent || len(deleted.body) != 0 {
		t.Errorf("DELETE: status %d with body %q, want 204 and none", deleted.status, deleted.body)
	}
	if got := h.delete(path).wantError(http.StatusNotFound, kindNotFound); got != "No project #1." {
		t.Errorf("message %q, want the store's", got)
	}
	if left := h.get("/api/projects?archived=1").ok().array(); len(left) != 1 {
		t.Errorf("%d projects left, want 1", len(left))
	}
}

// The member a decoding error names is the same whether or not the toolchain puts list
// indexes into the path (Go 1.27 does, Go 1.26 did not).
func TestMemberPathLeavesOutListIndexes(t *testing.T) {
	for field, want := range map[string]string{
		"name":        "name",
		"paths.0":     "paths",
		"links.10.to": "links.to",
		"links.to":    "links.to",
		"0":           "",
		"":            "",
	} {
		if got := memberPath(field); got != want {
			t.Errorf("memberPath(%q) = %q, want %q", field, got, want)
		}
	}
}

func TestBodiesThatAreNotWhatAnEndpointTakes(t *testing.T) {
	h := newHarness(t)
	for body, want := range map[string]string{
		`[1, 2]`:                         "The request body is not a JSON object.",
		`"just text"`:                    "The request body is not a JSON object.",
		`null`:                           "The request body is not a JSON object.",
		`{"name": `:                      "The request body is not a JSON object.",
		`{"name": "Shop"} {"name": "x"}`: "The request body is not a JSON object.",
		`{"name": 5}`:                    `"name" must be text.`,
		`{"name": "Shop", "paths": "x"}`: `"paths" must be a list of text.`,
		`{"name": "Shop", "paths": [1]}`: `"paths" must be text.`,
		`{"paths": ["a", "b", true]}`:    `"paths" must be text.`,
		`{"name": {"en": "Shop"}}`:       `"name" must be text.`,
	} {
		if got := h.post("/api/projects", body).wantError(http.StatusBadRequest, kindInvalid); got != want {
			t.Errorf("%s: message %q, want %q", body, got, want)
		}
	}
	if got := h.post("/api/records", `{"projectId": "1", "kind": "task", "title": "x"}`).wantError(http.StatusBadRequest, kindInvalid); got != `"projectId" must be a whole number.` {
		t.Errorf("message %q", got)
	}
	if got := h.post("/api/records", `{"projectId": 1.5, "kind": "task", "title": "x"}`).wantError(http.StatusBadRequest, kindInvalid); got != `"projectId" must be a whole number.` {
		t.Errorf("message %q", got)
	}
	if got := h.post("/api/records", `{"projectId": 1, "kind": "task", "title": "x", "links": [{"to": "2"}]}`).wantError(http.StatusBadRequest, kindInvalid); got != `"links.to" must be a whole number.` {
		t.Errorf("message %q", got)
	}
	if got := h.post("/api/records", `{"projectId": 1, "kind": "task", "title": "x", "links": [{"to": 2}, {"to": 3}, {"to": 4}, {"to": 5}, {"to": 6}, {"to": 7}, {"to": 8}, {"to": 9}, {"to": 10}, {"to": 11}, {"to": 1.5}]}`).wantError(http.StatusBadRequest, kindInvalid); got != `"links.to" must be a whole number.` {
		t.Errorf("message %q", got)
	}
	if projects, _ := h.store.Projects(true); len(projects) != 0 {
		t.Errorf("a refused body created %d projects", len(projects))
	}
	// An empty body is an empty object, and members the endpoint does not know are ignored.
	h.post("/api/projects", "").wantError(http.StatusBadRequest, kindInvalid)
	h.post("/api/projects", `  {"name": "Shop", "colour": "teal", "NAME2": 1}  `).ok()
}

func TestOverviewOfTheExampleProject(t *testing.T) {
	h := newHarness(t)
	project, err := core.SeedDemoData(h.store, core.DemoEnglish)
	if err != nil {
		t.Fatal(err)
	}
	overview := h.get(idPath("/api/projects/", project.ID, "/overview")).ok().object()
	// The members of docs/HTTP-API.md, and parentRecords, which the app's development server
	// added and the app reads when it is there.
	wantKeys(t, overview, "project", "stats", "kindCounts", "doing", "ready", "blocked", "collisions", "decisions", "recent", "parents", "parentRecords")
	wantKeys(t, member(t, overview, "project"), projectKeys...)
	wantKeys(t, member(t, overview, "stats"), statsKeys...)

	counts := member(t, overview, "kindCounts")
	wantKeys(t, counts, "task", "decision", "note", "result", "prompt")
	if number(t, counts, "task") != 10 || number(t, counts, "decision") != 4 || number(t, counts, "note") != 3 || number(t, counts, "result") != 1 || number(t, counts, "prompt") != 1 {
		t.Errorf("kindCounts %v", counts)
	}
	if stats := member(t, overview, "stats"); number(t, stats, "records") != 19 || number(t, stats, "doing") != 2 {
		t.Errorf("stats %v", stats)
	}

	titles := func(name string) []string {
		var out []string
		for _, item := range items(t, overview, name) {
			record := asObject(t, item)
			wantKeys(t, record, summaryKeys...)
			out = append(out, record["title"].(string))
		}
		return out
	}
	if doing := titles("doing"); len(doing) != 2 || doing[0] != "Local-first sync engine" || doing[1] != "Resolve edits made offline on two devices" {
		t.Errorf("doing %v", doing)
	}
	// Open tasks that wait on nothing: the FTS5 task depends on a task that is done.
	if ready := titles("ready"); len(ready) != 4 || ready[0] != "Ship offline mode" || ready[3] != "Index note bodies with FTS5" {
		t.Errorf("ready %v", ready)
	}
	if decisions := titles("decisions"); len(decisions) != 3 {
		t.Errorf("decisions in effect %v, want three (one was superseded)", decisions)
	}
	titles("recent")

	blocked := items(t, overview, "blocked")
	if len(blocked) != 2 {
		t.Fatalf("%d blocked, want 2: %v", len(blocked), blocked)
	}
	for _, item := range blocked {
		entry := asObject(t, item)
		wantKeys(t, entry, "record", "waitingOn")
		wantKeys(t, member(t, entry, "record"), summaryKeys...)
		waiting := items(t, entry, "waitingOn")
		if len(waiting) != 1 {
			t.Errorf("%v waits on %d records, want 1", member(t, entry, "record")["title"], len(waiting))
		}
		wantKeys(t, asObject(t, waiting[0]), summaryKeys...)
	}

	collisions := items(t, overview, "collisions")
	if len(collisions) != 2 {
		t.Fatalf("%d collisions, want 2: %v", len(collisions), collisions)
	}
	kinds := map[string]string{}
	for _, item := range collisions {
		collision := asObject(t, item)
		wantKeys(t, collision, "first", "second", "kind", "detail")
		wantKeys(t, member(t, collision, "first"), summaryKeys...)
		wantKeys(t, member(t, collision, "second"), summaryKeys...)
		kinds[collision["kind"].(string)] = collision["detail"].(string)
	}
	if kinds["conflict"] != "pick one before the resolver is written" || kinds["pathOverlap"] != "App/Sync/ConflictResolver.swift" {
		t.Errorf("collisions %v", kinds)
	}

	// parents: record id (as text, a JSON key) to the ids it is part of.
	parents := member(t, overview, "parents")
	if len(parents) == 0 {
		t.Fatal("no parents: the example has sub-tasks")
	}
	named := map[int64]bool{}
	for key, value := range parents {
		if _, isNumber := parseNumber(key); !isNumber {
			t.Errorf("parents key %q is not a record id", key)
		}
		for _, parent := range value.([]any) {
			named[int64(parent.(float64))] = true
		}
	}
	// parentRecords: exactly the records parents names, by id.
	var last int64
	for _, item := range items(t, overview, "parentRecords") {
		record := asObject(t, item)
		wantKeys(t, record, summaryKeys...)
		id := number(t, record, "id")
		if !named[id] || id <= last {
			t.Errorf("parentRecords holds #%d, which parents does not name or which is out of order", id)
		}
		delete(named, id)
		last = id
	}
	if len(named) != 0 {
		t.Errorf("parentRecords misses %v", named)
	}

	h.get("/api/projects/999/overview").wantError(http.StatusNotFound, kindNotFound)
	h.get("/api/projects/x/overview").wantError(http.StatusNotFound, kindNotFound)
}

func TestOverviewOfAnEmptyProjectHasEmptyLists(t *testing.T) {
	h := newHarness(t)
	project := h.project("Empty")
	got := h.get(idPath("/api/projects/", project.ID, "/overview")).ok()
	overview := got.object()
	for _, name := range []string{"doing", "ready", "blocked", "collisions", "decisions", "recent", "parentRecords"} {
		if list := items(t, overview, name); len(list) != 0 {
			t.Errorf("%s is %v, want an empty list", name, list)
		}
	}
	if parents := member(t, overview, "parents"); len(parents) != 0 {
		t.Errorf("parents %v, want {}", parents)
	}
	if strings.Contains(string(got.body), "null,") || strings.Contains(string(got.body), ":null}") && !strings.Contains(string(got.body), `"lastActivity":null`) {
		t.Errorf("a list is null: %s", got.body)
	}
	counts := member(t, overview, "kindCounts")
	for _, kind := range []string{"task", "decision", "note", "result", "prompt"} {
		if number(t, counts, kind) != 0 {
			t.Errorf("kindCounts.%s is %v, want 0", kind, counts[kind])
		}
	}
}

func TestBriefIsWhatAnAgentIsShown(t *testing.T) {
	type asked struct {
		project      int64
		sessionStart bool
	}
	var calls []asked
	text := "Project #1 \"Shop\"\n결제 웹훅 중복 처리"
	h := newHarness(t, withDeps(Deps{
		Brief: func(projectID int64, sessionStart bool) (string, error) {
			calls = append(calls, asked{projectID, sessionStart})
			if sessionStart {
				return "At session start:\n" + text, nil
			}
			return text, nil
		},
	}))
	project := h.project("Shop")
	path := idPath("/api/projects/", project.ID, "/brief")

	brief := h.get(path).ok().object()
	wantKeys(t, brief, "text", "chars", "tokens")
	if brief["text"] != text {
		t.Errorf("text %q, want %q", brief["text"], text)
	}
	if number(t, brief, "chars") != int64(utf8.RuneCountInString(text)) {
		t.Errorf("chars %v, want %d (characters, not bytes)", brief["chars"], utf8.RuneCountInString(text))
	}
	// The one estimate (usage.EstimateTokens): 21 ASCII characters by 2.8, 8 Korean ones at 0.8.
	if number(t, brief, "tokens") != 14 {
		t.Errorf("tokens %v, want 14", brief["tokens"])
	}

	start := h.get(path + "?sessionStart=1").ok().object()
	if start["text"] != "At session start:\n"+text {
		t.Errorf("with sessionStart=1: %q", start["text"])
	}
	h.get(path + "?sessionStart=0").ok()
	want := []asked{{project.ID, false}, {project.ID, true}, {project.ID, false}}
	if len(calls) != len(want) || calls[0] != want[0] || calls[1] != want[1] || calls[2] != want[2] {
		t.Errorf("the function was asked %v, want %v", calls, want)
	}

	// A project that does not exist never reaches the function.
	h.get("/api/projects/999/brief").wantError(http.StatusNotFound, kindNotFound)
	if len(calls) != 3 {
		t.Errorf("the function was asked about a project that does not exist")
	}
}

func TestBriefWithItsOwnTokenEstimateAndFailures(t *testing.T) {
	failure := error(core.NewError(core.ErrorConflict, "The project is being moved."))
	h := newHarness(t, withDeps(Deps{
		Brief:         func(int64, bool) (string, error) { return "four", failure },
		TokenEstimate: func(text string) int { return len(text) * 100 },
	}))
	project := h.project("Shop")
	path := idPath("/api/projects/", project.ID, "/brief")
	// A Troy error keeps its kind; any other error is the server's failure.
	if got := h.get(path).wantError(http.StatusConflict, kindConflict); got != "The project is being moved." {
		t.Errorf("message %q", got)
	}
	failure = errors.New("the disk is full")
	if got := h.get(path).wantError(http.StatusInternalServerError, kindDatabase); got != "the disk is full" {
		t.Errorf("message %q", got)
	}
	failure = nil
	if brief := h.get(path).ok().object(); number(t, brief, "tokens") != 400 || number(t, brief, "chars") != 4 {
		t.Errorf("with its own estimate: %v", brief)
	}

	// Without the function the endpoint says so.
	bare := newHarness(t)
	shop := bare.project("Shop")
	message := bare.get(idPath("/api/projects/", shop.ID, "/brief")).wantError(http.StatusNotImplemented, kindDatabase)
	if !strings.Contains(message, "session brief") {
		t.Errorf("message %q should say what is missing", message)
	}
}

func TestEstimateTokens(t *testing.T) {
	// The one estimate Troy uses everywhere (usage.EstimateTokens): ASCII characters at 1/2.8
	// token, every other code point at 0.8, rounded.
	for text, want := range map[string]int{
		"":                           0,
		"abcd":                       1, // 1.43
		"abcdefgh":                   3, // 2.86
		"ab":                         1, // 0.71 rounds up
		"a":                          0, // 0.36
		"결제":                         2, // two characters at 0.8
		"결제 웹훅 중복":                   6, // six Korean characters (4.8) and two spaces (0.71)
		strings.Repeat("a", 4000):    1429,
		strings.Repeat("가", 3000):    2400,
		"e\u0301":                    1, // one ASCII letter and a combining mark: 0.36 + 0.8
		"\U0001F469\u200d\U0001F4BB": 2, // three code points at 0.8
	} {
		if got := estimateTokens(text); got != want {
			t.Errorf("estimateTokens(%q) = %d, want %d", text, got, want)
		}
	}
}

func TestExportIsADownload(t *testing.T) {
	h := newHarness(t)
	shop, err := h.store.CreateProject("결제/정산: v2 \"new\"", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	blog := h.project("Blog")
	h.save(h.store, core.RecordDraft{ProjectID: shop.ID, Kind: core.KindDecision, Title: "Keep prices in minor units", Body: "Floats drift."})
	h.save(h.store, core.RecordDraft{ProjectID: blog.ID, Kind: core.KindNote, Title: "Only in the blog"})

	got := h.get(idPath("/api/projects/", shop.ID, "/export")).ok()
	want, err := h.store.ExportMarkdown(&shop.ID)
	if err != nil {
		t.Fatal(err)
	}
	if string(got.body) != want {
		t.Errorf("the export is not what the store exports:\n%s", got.body)
	}
	if !strings.Contains(want, "Keep prices in minor units") || strings.Contains(want, "Only in the blog") {
		t.Errorf("the export of one project holds that project only:\n%s", want)
	}
	if kind := got.header.Get("Content-Type"); kind != "text/markdown; charset=utf-8" {
		t.Errorf("Content-Type %q", kind)
	}
	// A name the file system takes, plain for old clients and whole for the others.
	wantDisposition := `attachment; filename="______ v2 _new_.md"; filename*=UTF-8''%EA%B2%B0%EC%A0%9C_%EC%A0%95%EC%82%B0_%20v2%20_new_.md`
	if disposition := got.header.Get("Content-Disposition"); disposition != wantDisposition {
		t.Errorf("Content-Disposition\n got  %s\n want %s", disposition, wantDisposition)
	}

	// Every project in one file: not in docs/HTTP-API.md, the app's development server has it.
	all := h.get("/api/export").ok()
	wantAll, _ := h.store.ExportMarkdown(nil)
	if string(all.body) != wantAll || !strings.Contains(wantAll, "Only in the blog") {
		t.Errorf("the export of everything is not what the store exports")
	}
	if disposition := all.header.Get("Content-Disposition"); disposition != `attachment; filename="Troy.md"; filename*=UTF-8''Troy.md` {
		t.Errorf("Content-Disposition %s", disposition)
	}

	h.get("/api/projects/999/export").wantError(http.StatusNotFound, kindNotFound)
	if failed := h.get("/api/projects/999/export"); failed.header.Get("Content-Disposition") != "" {
		t.Errorf("an error is not a download")
	}
}

func TestFileStem(t *testing.T) {
	for name, want := range map[string]string{
		"Shop":                   "Shop",
		"Mango Notes (demo)":     "Mango Notes (demo)",
		"망고 노트 (예시)":             "망고 노트 (예시)",
		"a/b\\c:d*e?f\"g<h>i|j":  "a_b_c_d_e_f_g_h_i_j",
		"  .hidden.  ":           "hidden",
		"...":                    "Troy",
		"":                       "Troy",
		"tab\there":              "tab_here",
		"v1.2":                   "v1.2",
		strings.Repeat("가", 300): strings.Repeat("가", 120),
		"bad\xffbyte":            "bad_byte",
	} {
		if got := fileStem(name); got != want {
			t.Errorf("fileStem(%q) = %q, want %q", name, got, want)
		}
	}
}
