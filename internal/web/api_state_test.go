package web

import (
	"net/http"
	"runtime"
	"testing"
	"time"

	"github.com/sjk0503/troy/internal/core"
)

// A made-up folder that is an absolute path on the system the tests run on.
func madeUpFolder(name string) string {
	if runtime.GOOS == "windows" {
		return `C:\Users\me\dev\` + name
	}
	return "/Users/me/dev/" + name
}

func TestMeta(t *testing.T) {
	h := newHarness(t, withDeps(Deps{UsageLogPath: madeUpFolder("troy-usage.db")}))
	meta := h.get("/api/meta").ok().object()
	wantKeys(t, meta, "version", "os", "dbPath", "usageLogPath", "ftsAvailable", "dataVersion")
	if meta["version"] != "0.3.0-test" || meta["os"] != runtime.GOOS {
		t.Errorf("version %v on %v, want 0.3.0-test on %s", meta["version"], meta["os"], runtime.GOOS)
	}
	if meta["dbPath"] != h.dbPath {
		t.Errorf("dbPath %v, want %s", meta["dbPath"], h.dbPath)
	}
	if meta["usageLogPath"] != madeUpFolder("troy-usage.db") {
		t.Errorf("usageLogPath %v", meta["usageLogPath"])
	}
	if meta["ftsAvailable"] != h.store.FTSAvailable() {
		t.Errorf("ftsAvailable %v, the store says %v", meta["ftsAvailable"], h.store.FTSAvailable())
	}
	if got := h.get("/api/meta").header.Get("Content-Type"); got != "application/json; charset=utf-8" {
		t.Errorf("Content-Type %q", got)
	}
}

func TestDataVersionMovesWithEveryChangeWhoeverMadeIt(t *testing.T) {
	h := newHarness(t)
	version := func() int64 {
		t.Helper()
		meta := number(t, h.get("/api/meta").ok().object(), "dataVersion")
		now := number(t, h.get("/api/now").ok().object(), "dataVersion")
		if meta != now {
			t.Errorf("/api/meta says %d and /api/now says %d", meta, now)
		}
		return meta
	}
	start := version()
	if again := version(); again != start {
		t.Errorf("nothing changed, yet the version went from %d to %d", start, again)
	}

	// A write through this server. SQLite's own data_version does not move for it.
	created := h.post("/api/projects", map[string]any{"name": "Shop"}).ok().object()
	afterOwn := version()
	if afterOwn <= start {
		t.Errorf("after the server's own write the version is %d, was %d", afterOwn, start)
	}

	// A write by another process.
	other := h.outside("claude-code/a3f")
	h.save(other, core.RecordDraft{ProjectID: number(t, created, "id"), Kind: core.KindNote, Title: "From an agent"})
	afterOther := version()
	if afterOther <= afterOwn {
		t.Errorf("after another process wrote the version is %d, was %d", afterOther, afterOwn)
	}

	// A write that changes nothing is no change.
	h.patch(idPath("/api/projects/", number(t, created, "id")), map[string]any{"name": "Shop"}).ok()
	if same := version(); same != afterOther {
		t.Errorf("a write that changed nothing moved the version from %d to %d", afterOther, same)
	}
}

func TestNowOnAnEmptyDatabase(t *testing.T) {
	h := newHarness(t)
	now := h.get("/api/now").ok().object()
	wantKeys(t, now, "dataVersion", "doing", "projects")
	if len(items(t, now, "doing")) != 0 || len(items(t, now, "projects")) != 0 {
		t.Errorf("an empty database has nothing in progress and no projects: %v", now)
	}
}

func TestNowListsWhatIsInProgressAcrossActiveProjects(t *testing.T) {
	h := newHarness(t)
	claude := h.outside("claude-code/a3f")
	codex := h.outside("codex/7c1")

	shop := h.project("Shop", madeUpFolder("shop"))
	blog := h.project("Blog")
	old := h.project("Old site")
	quiet := h.project("Quiet")

	// Claims at different times, the oldest in the second project.
	first := h.save(codex, core.RecordDraft{ProjectID: blog.ID, Kind: core.KindTask, Title: "Move the feed", Status: core.StatusDoing})
	h.clock.advance(time.Hour)
	second := h.save(claude, core.RecordDraft{ProjectID: shop.ID, Kind: core.KindTask, Title: "Add the export command", Status: core.StatusDoing, Paths: []string{"cmd/export.go"}})
	h.clock.advance(time.Hour)
	third := h.save(claude, core.RecordDraft{ProjectID: blog.ID, Kind: core.KindTask, Title: "Fix the archive page", Status: core.StatusDoing})
	h.clock.advance(time.Minute)
	h.save(claude, core.RecordDraft{ProjectID: shop.ID, Kind: core.KindTask, Title: "Not started"})
	h.save(claude, core.RecordDraft{ProjectID: shop.ID, Kind: core.KindTask, Title: "Finished", Status: core.StatusDone})
	// In progress, but in a project that was archived since.
	h.save(codex, core.RecordDraft{ProjectID: old.ID, Kind: core.KindTask, Title: "Left behind", Status: core.StatusDoing})
	archived := core.ProjectArchived
	if _, err := h.store.UpdateProject(old.ID, core.ProjectPatch{Status: &archived}); err != nil {
		t.Fatal(err)
	}

	now := h.get("/api/now").ok().object()
	wantKeys(t, now, "dataVersion", "doing", "projects")

	doing := items(t, now, "doing")
	if len(doing) != 3 {
		t.Fatalf("%d records in progress, want 3: %v", len(doing), doing)
	}
	wantOrder := []struct {
		id      int64
		project string
		agent   string
	}{{first.ID, "Blog", "codex/7c1"}, {second.ID, "Shop", "claude-code/a3f"}, {third.ID, "Blog", "claude-code/a3f"}}
	for index, want := range wantOrder {
		entry := asObject(t, doing[index])
		wantKeys(t, entry, "record", "projectName")
		record := member(t, entry, "record")
		wantKeys(t, record, summaryKeys...)
		if number(t, record, "id") != want.id || entry["projectName"] != want.project || record["assignee"] != want.agent {
			t.Errorf("place %d: #%v of %v by %v, want #%d of %s by %s (oldest claim first)",
				index, record["id"], entry["projectName"], record["assignee"], want.id, want.project, want.agent)
		}
		if record["status"] != "doing" || record["claimedAt"] == nil {
			t.Errorf("place %d: status %v, claimed %v", index, record["status"], record["claimedAt"])
		}
	}

	projects := items(t, now, "projects")
	var names []string
	for _, item := range projects {
		summary := asObject(t, item)
		wantKeys(t, summary, "project", "stats")
		wantKeys(t, member(t, summary, "project"), projectKeys...)
		wantKeys(t, member(t, summary, "stats"), statsKeys...)
		names = append(names, member(t, summary, "project")["name"].(string))
	}
	// Most recently active first; a project without records by when it was made; no archived one.
	if len(names) != 3 || names[0] != "Shop" || names[1] != "Blog" || names[2] != "Quiet" {
		t.Errorf("projects %v, want Shop, Blog, Quiet", names)
	}
	shopSummary := asObject(t, projects[0])
	stats := member(t, shopSummary, "stats")
	if number(t, stats, "records") != 3 || number(t, stats, "openTasks") != 1 || number(t, stats, "doing") != 1 {
		t.Errorf("stats of Shop: %v", stats)
	}
	if number(t, stats, "lastActivity") != h.clock.now().UnixMilli() {
		t.Errorf("lastActivity %v, want %d", stats["lastActivity"], h.clock.now().UnixMilli())
	}
	if paths := items(t, member(t, shopSummary, "project"), "paths"); len(paths) != 1 || paths[0] != madeUpFolder("shop") {
		t.Errorf("paths of Shop: %v", paths)
	}
	quietSummary := asObject(t, projects[2])
	if last, present := member(t, quietSummary, "stats")["lastActivity"]; !present || last != nil {
		t.Errorf("a project without records has lastActivity null, got %v (present %v)", last, present)
	}
	if paths := items(t, member(t, quietSummary, "project"), "paths"); len(paths) != 0 {
		t.Errorf("a project without folders has paths [], got %v", paths)
	}
	_ = quiet
}

func TestStaleIsAClaimOlderThanADay(t *testing.T) {
	h := newHarness(t)
	project := h.project("Shop")
	agent := h.outside("claude-code/a3f")
	record := h.save(agent, core.RecordDraft{ProjectID: project.ID, Kind: core.KindTask, Title: "Add the export command", Status: core.StatusDoing})

	stale := func() bool {
		t.Helper()
		detail := member(t, h.get(idPath("/api/records/", record.ID)).ok().object(), "record")
		listed := asObject(t, h.get("/api/records").ok().array()[0])
		now := member(t, asObject(t, items(t, h.get("/api/now").ok().object(), "doing")[0]), "record")
		if detail["stale"] != listed["stale"] || detail["stale"] != now["stale"] {
			t.Errorf("stale differs between endpoints: %v, %v, %v", detail["stale"], listed["stale"], now["stale"])
		}
		return detail["stale"].(bool)
	}
	if stale() {
		t.Error("a claim made just now is not stale")
	}
	h.clock.advance(core.LimitStaleClaimHours * time.Hour)
	if stale() {
		t.Errorf("a claim of exactly %d hours is not stale yet", core.LimitStaleClaimHours)
	}
	h.clock.advance(time.Millisecond)
	if !stale() {
		t.Errorf("a claim older than %d hours is stale", core.LimitStaleClaimHours)
	}

	// Only a record in progress can be stale.
	done := core.StatusDone
	if _, err := agent.Update(record.ID, core.RecordPatch{Status: &done}); err != nil {
		t.Fatal(err)
	}
	detail := member(t, h.get(idPath("/api/records/", record.ID)).ok().object(), "record")
	if detail["stale"] != false || detail["assignee"] != nil || detail["claimedAt"] != nil {
		t.Errorf("a finished record: stale %v, assignee %v, claimedAt %v", detail["stale"], detail["assignee"], detail["claimedAt"])
	}
}

func TestEveryErrorKindHasItsStatus(t *testing.T) {
	h := newHarness(t)
	project := h.project("Shop")
	record := h.save(h.store, core.RecordDraft{ProjectID: project.ID, Kind: core.KindTask, Title: "Add the export command"})

	h.post("/api/projects", map[string]any{"name": "   "}).wantError(http.StatusBadRequest, kindInvalid)
	h.get("/api/now", without("Authorization")).wantError(http.StatusUnauthorized, kindUnauthorized)
	h.post("/api/projects", map[string]any{"name": "Two"}, without("X-Troy")).wantError(http.StatusForbidden, kindForbidden)
	h.get("/api/records/999").wantError(http.StatusNotFound, kindNotFound)
	h.post("/api/projects", map[string]any{"name": "shop"}).wantError(http.StatusConflict, kindConflict)
	h.patch(idPath("/api/records/", record.ID), map[string]any{"title": "Renamed", "expectedRev": 7}).wantError(http.StatusConflict, kindConflict)
	h.get("/api/guide").wantError(http.StatusNotImplemented, kindDatabase)

	// The messages are the store's own, word for word.
	if got := h.get("/api/records/999").wantError(http.StatusNotFound, kindNotFound); got != "No record #999." {
		t.Errorf("message %q, want the store's", got)
	}
	if got := h.post("/api/projects", map[string]any{"name": "shop"}).wantError(http.StatusConflict, kindConflict); got != `A project named "shop" already exists (#1).` {
		t.Errorf("message %q, want the store's", got)
	}

	// A failure of the database itself.
	h.store.Close()
	if got := h.get("/api/now").wantError(http.StatusInternalServerError, kindDatabase); got != "The store is closed." {
		t.Errorf("message %q, want the store's", got)
	}
}
