package web

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/sjk0503/troy/internal/core"
)

func TestStatsPassesOnWhatTheCommandLinePrints(t *testing.T) {
	var asked []int
	exists := true
	var failure error
	h := newHarness(t, withDeps(Deps{
		Stats: func(days int) (any, bool, error) {
			asked = append(asked, days)
			if failure != nil {
				return nil, false, failure
			}
			// The shape is the usage package's; the server passes it on untouched.
			return map[string]any{
				"log": madeUpFolder("troy-usage.db"), "exists": true, "days": days, "rows": 12,
				"tokens": map[string]int{"total": 3400, "hook": 900},
				"tools":  []map[string]any{{"name": "troy_context", "calls": 4}},
			}, exists, nil
		},
	}))

	stats := h.get("/api/stats").ok().object()
	wantKeys(t, stats, "log", "exists", "days", "rows", "tokens", "tools")
	if number(t, stats, "days") != 7 || stats["exists"] != true || number(t, member(t, stats, "tokens"), "total") != 3400 {
		t.Errorf("stats %v", stats)
	}
	if got := number(t, h.get("/api/stats?days=30").ok().object(), "days"); got != 30 {
		t.Errorf("days=30 asked for %d days", got)
	}
	if len(asked) != 2 || asked[0] != 7 || asked[1] != 30 {
		t.Errorf("the function was asked for %v days, want 7 and 30", asked)
	}

	// No usage log: the short object the function returns is passed on (the command line
	// gives exists false, the log and the surface).
	exists = false
	short := h.get("/api/stats").ok().object()
	wantKeys(t, short, "log", "exists", "days", "rows", "tokens", "tools")

	for query, want := range map[string]string{
		"?days=0":    "days must be at least 1, got 0.",
		"?days=week": `"week" is not a number for days.`,
		"?days=-7":   `"-7" is not a number for days.`,
	} {
		if got := h.get("/api/stats"+query).wantError(http.StatusBadRequest, kindInvalid); got != want {
			t.Errorf("/api/stats%s: message %q, want %q", query, got, want)
		}
	}
	// More days than the log keeps is refused before the function is asked.
	if got := h.get("/api/stats?days=400").wantError(http.StatusBadRequest, kindInvalid); got != "days must be between 1 and 90 (the log keeps 90 days), got 400." {
		t.Errorf("message %q", got)
	}
	// The function's own refusal keeps its kind.
	failure = core.NewError(core.ErrorInvalid, "the log cannot answer for that.")
	if got := h.get("/api/stats?days=90").wantError(http.StatusBadRequest, kindInvalid); got != failure.Error() {
		t.Errorf("message %q", got)
	}
	failure = errors.New("the usage log cannot be read")
	h.get("/api/stats").wantError(http.StatusInternalServerError, kindDatabase)

	newHarness(t).get("/api/stats").wantError(http.StatusNotImplemented, kindDatabase)
}

func TestClientsAreListedConnectedAndDisconnected(t *testing.T) {
	yes, no := true, false
	manual := "claude mcp add --transport stdio --scope user troy -- " + madeUpFolder("troy") + " mcp"
	clients := []Client{
		{ID: "claude-code", Name: "Claude Code", Installed: true, Connected: &yes, HasHooks: true, Hook: &no, Manual: manual},
		{ID: "cursor", Name: "Cursor", Installed: false, Connected: nil, HasHooks: false, Hook: nil, Manual: "{\n  \"mcpServers\": {}\n}"},
	}
	var calls []string
	act := func(verb string) func(string) (string, error) {
		return func(id string) (string, error) {
			calls = append(calls, verb+" "+id)
			switch id {
			case "claude-code":
				return "Claude Code: " + verb + "ed the server \"troy\".", nil
			case "codex":
				return "", errors.New(`The command "codex" was not found.`)
			}
			return "", core.NewError(core.ErrorNotFound, `No client "`+id+`".`)
		}
	}
	h := newHarness(t, withDeps(Deps{
		Clients:    func() ([]Client, error) { return clients, nil },
		Connect:    act("connect"),
		Disconnect: act("disconnect"),
	}))

	listed := h.get("/api/clients").ok().array()
	if len(listed) != 2 {
		t.Fatalf("%d clients, want 2", len(listed))
	}
	for _, item := range listed {
		wantKeys(t, asObject(t, item), "id", "name", "installed", "connected", "hasHooks", "hook", "manual")
	}
	first, second := asObject(t, listed[0]), asObject(t, listed[1])
	if first["id"] != "claude-code" || first["name"] != "Claude Code" || first["installed"] != true || first["connected"] != true ||
		first["hasHooks"] != true || first["hook"] != false || first["manual"] != manual {
		t.Errorf("the first client: %v", first)
	}
	// "Cannot tell" is null, not false.
	if second["connected"] != nil || second["hook"] != nil || second["installed"] != false || second["hasHooks"] != false {
		t.Errorf("the second client: %v", second)
	}

	connected := h.post("/api/clients/claude-code/connect", nil).ok().object()
	wantKeys(t, connected, "message")
	if connected["message"] != `Claude Code: connected the server "troy".` {
		t.Errorf("connect: %v", connected)
	}
	disconnected := h.post("/api/clients/claude-code/disconnect", map[string]any{}).ok().object()
	wantKeys(t, disconnected, "message")
	if disconnected["message"] != `Claude Code: disconnected the server "troy".` {
		t.Errorf("disconnect: %v", disconnected)
	}
	// A client that does not exist, and a failure that is not a Troy error.
	if got := h.post("/api/clients/emacs/connect", nil).wantError(http.StatusNotFound, kindNotFound); got != `No client "emacs".` {
		t.Errorf("message %q", got)
	}
	if got := h.post("/api/clients/codex/disconnect", nil).wantError(http.StatusInternalServerError, kindDatabase); got != `The command "codex" was not found.` {
		t.Errorf("message %q", got)
	}
	want := []string{"connect claude-code", "disconnect claude-code", "connect emacs", "disconnect codex"}
	if strings.Join(calls, "; ") != strings.Join(want, "; ") {
		t.Errorf("the functions were called with %v, want %v", calls, want)
	}
	// Connecting is a write: reading the address does nothing.
	h.get("/api/clients/claude-code/connect").wantError(http.StatusNotFound, kindNotFound)

	// No clients is an empty list; a failure of the listing is the server's.
	clients = nil
	if none := h.get("/api/clients").ok().array(); len(none) != 0 {
		t.Errorf("no clients: %v", none)
	}

	bare := newHarness(t)
	bare.get("/api/clients").wantError(http.StatusNotImplemented, kindDatabase)
	bare.post("/api/clients/claude-code/connect", nil).wantError(http.StatusNotImplemented, kindDatabase)
	bare.post("/api/clients/claude-code/disconnect", nil).wantError(http.StatusNotImplemented, kindDatabase)
}

func TestGuide(t *testing.T) {
	h := newHarness(t, withDeps(Deps{
		Guide: func() (string, string, string) {
			return "## Troy (project memory)\n\n- Call `troy_context` first.", "{\n  \"hooks\": {}\n}", `{ "permissions": { "allow": ["mcp__troy"] } }`
		},
	}))
	guide := h.get("/api/guide").ok().object()
	wantKeys(t, guide, "instructions", "hook", "allowRule")
	if guide["instructions"] != "## Troy (project memory)\n\n- Call `troy_context` first." || guide["hook"] != "{\n  \"hooks\": {}\n}" ||
		guide["allowRule"] != `{ "permissions": { "allow": ["mcp__troy"] } }` {
		t.Errorf("guide %v", guide)
	}
	message := newHarness(t).get("/api/guide").wantError(http.StatusNotImplemented, kindDatabase)
	if !strings.Contains(message, "agent guide") {
		t.Errorf("message %q should say what is missing", message)
	}
}

func TestDemoAddsTheExampleProjectOnce(t *testing.T) {
	h := newHarness(t)

	english := h.post("/api/demo", map[string]any{"language": "en"}).ok().object()
	wantKeys(t, english, "project")
	project := member(t, english, "project")
	wantKeys(t, project, projectKeys...)
	if project["name"] != core.DemoProjectName(core.DemoEnglish) || project["status"] != "active" {
		t.Errorf("the example project: %v", project)
	}
	records, err := h.store.List(core.RecordQuery{})
	if err != nil || len(records) != 19 {
		t.Fatalf("the example has %d records (%v), want 19", len(records), err)
	}

	// A project of that name is there: it is returned, nothing is added and nothing fails.
	again := h.post("/api/demo", map[string]any{"language": "en"}).ok().object()
	if number(t, member(t, again, "project"), "id") != number(t, project, "id") {
		t.Errorf("the second call returned another project: %v", again)
	}
	if records, _ := h.store.List(core.RecordQuery{}); len(records) != 19 {
		t.Errorf("the second call added records: %d", len(records))
	}

	korean := h.post("/api/demo", map[string]any{"language": "ko"}).ok().object()
	if name := member(t, korean, "project")["name"]; name != core.DemoProjectName(core.DemoKorean) {
		t.Errorf("the Korean example is called %v", name)
	}
	if projects := h.get("/api/projects").ok().array(); len(projects) != 2 {
		t.Errorf("%d projects, want the two examples", len(projects))
	}

	for body, want := range map[string]string{
		`{"language": "fr"}`: `"fr" is not a language of the example project. Use en or ko.`,
		`{}`:                 `"" is not a language of the example project. Use en or ko.`,
		``:                   `"" is not a language of the example project. Use en or ko.`,
		`{"language": "EN"}`: `"EN" is not a language of the example project. Use en or ko.`,
		`{"language": 1}`:    `"language" must be text.`,
	} {
		if got := h.post("/api/demo", body).wantError(http.StatusBadRequest, kindInvalid); got != want {
			t.Errorf("%s: message %q, want %q", body, got, want)
		}
	}

	// The example's records carry the agents of its story; the store writes as the app again.
	sources := map[string]bool{}
	for _, record := range records {
		sources[record.Source] = true
	}
	if !sources["claude-code/a3f"] || !sources["codex/7c1"] {
		t.Errorf("the example's records were written by %v", sources)
	}
	if h.store.Agent() != "app" {
		t.Errorf("after the example the store writes as %q, want app", h.store.Agent())
	}
	saved := h.post("/api/records", map[string]any{"projectId": number(t, project, "id"), "kind": "note", "title": "Mine"}).ok().object()
	if source := member(t, saved, "record")["source"]; source != "app" {
		t.Errorf("a record saved after the example is by %v, want app", source)
	}
}

func TestWritesDuringTheExampleAreStillTheApps(t *testing.T) {
	h := newHarness(t)
	project := h.project("Shop")
	// Seeding switches the store's agent label back and forth; a save through the API at the
	// same moment must wait for it rather than be filed under an agent of the example.
	finished := make(chan error, 1)
	go func() {
		for _, language := range []string{"en", "ko"} {
			if got, err := h.try(http.MethodPost, "/api/demo", map[string]any{"language": language}); err != nil || got.status != http.StatusOK {
				finished <- errors.Join(err, errors.New("the example was not added: "+string(got.body)))
				return
			}
		}
		finished <- nil
	}()
	var mine []int64
	for index := 0; index < 40; index++ {
		saved := h.post("/api/records", map[string]any{"projectId": project.ID, "kind": "note", "title": "Mine " + idPath("", int64(index))}).ok().object()
		mine = append(mine, number(t, member(t, saved, "record"), "id"))
	}
	if err := <-finished; err != nil {
		t.Fatal(err)
	}
	if projects, _ := h.store.Projects(false); len(projects) != 3 {
		t.Errorf("%d projects, want the two examples and the shop", len(projects))
	}
	for _, id := range mine {
		record, err := h.store.Record(id)
		if err != nil || record.Source != "app" {
			t.Errorf("record #%d was saved as %q (%v), want app", id, record.Source, err)
		}
	}
}

// The command line hands the value over as raw JSON (json.RawMessage); it is written as it is.
// Without a log and without a value, the answer is exactly { "exists": false }.
func TestStatsWritesRawJSONAsItIs(t *testing.T) {
	var value any = json.RawMessage(`{"days":7,"exists":false,"log":"troy-usage.db","surface":{"instructions":{"chars":10,"tokens":4}}}`)
	h := newHarness(t, withDeps(Deps{
		Stats: func(days int) (any, bool, error) { return value, false, nil },
	}))
	stats := h.get("/api/stats").ok().object()
	wantKeys(t, stats, "days", "exists", "log", "surface")
	if stats["exists"] != false || stats["log"] != "troy-usage.db" {
		t.Errorf("stats %v", stats)
	}
	value = nil
	none := h.get("/api/stats").ok()
	if strings.TrimSpace(string(none.body)) != `{"exists":false}` {
		t.Errorf("without a usage log and a value: %s", none.body)
	}
}
