package usage

import (
	"reflect"
	"strconv"
	"testing"
	"time"
)

// useRow is a row for the use numbers: a server row ("mcp") or a hook row ("hook").
func useRow(at int64, source, session, host, event, detail string, ok bool) Logged {
	e := NewEvent(session, host, "a", "", source, event)
	e.Detail, e.OK = detail, ok
	return Logged{At: at, Event: e}
}

func TestUseNumbers(t *testing.T) {
	hook := func(at int64, host, detail string) Logged {
		return useRow(at, "hook", "hook-"+strconv.FormatInt(at, 10), host, "context", detail, true)
	}
	call := func(at int64, session, host, tool, detail string) Logged {
		return useRow(at, "mcp", session, host, tool, detail, true)
	}
	failed := func(at int64, session, host, tool, detail string) Logged {
		return useRow(at, "mcp", session, host, tool, detail, false)
	}
	rows := []Logged{
		// Session A (host 1@1) gets the hook's three records, then reads #2, updates #3 and links
		// to #4, which it was never shown. An older troy_context row notes no ids.
		call(20, "A", "1@1", "initialize", `{}`),
		call(30, "A", "1@1", "troy_read", `{"ids":[2],"found":1}`),
		call(40, "A", "1@1", "troy_update", `{"id":3,"status":"doing"}`),
		call(50, "A", "1@1", "troy_link", `{"from":9,"to":[4]}`),
		call(60, "A", "1@1", "troy_context", `{"state":"project","records":5}`),
		// A hook whose client process no server shares is a session of its own: B reading #5
		// is not a follow-up of it. Its detail has no source.
		hook(70, "9@1", `{"state":"project","ids":[5]}`),
		call(80, "B", "2@1", "troy_read", `{"ids":[5]}`),
		// Reading before being shown is no follow-up; a failed update counts as nothing.
		call(90, "B", "2@1", "troy_read", `{"ids":[7]}`),
		call(100, "B", "2@1", "troy_search", `{"hits":2,"ids":[7,8]}`),
		failed(110, "B", "2@1", "troy_update", `{"id":7,"claim":"refused"}`),
		call(120, "B", "2@1", "troy_link", `{"from":8,"to":[]}`),
		// Two servers of one client process (host 3@1): a hook goes to the latest one that started
		// at or before it, else to the first one after it.
		hook(50, "3@1", `{"state":"project","source":"resume","printed":false,"ids":[21]}`),
		call(100, "S1", "3@1", "initialize", `{}`),
		call(500, "S2", "3@1", "initialize", `{}`),
		hook(600, "3@1", `{"state":"project","source":"clear","printed":true,"ids":[20]}`),
		call(610, "S2", "3@1", "troy_read", `{"ids":[20]}`),
		call(700, "S1", "3@1", "troy_read", `{"ids":[20]}`),
		call(710, "S1", "3@1", "troy_update", `{"id":21}`),
		// Saves: #10 is shown to B after A saved it (reused); A reading it again is not reuse.
		call(200, "A", "1@1", "troy_save", `{"id":10}`),
		call(210, "A", "1@1", "troy_read", `{"ids":[10]}`),
		call(220, "B", "2@1", "troy_context", `{"state":"project","ids":[10]}`),
		// A batch save; nobody looks at the records.
		call(230, "B", "2@1", "troy_save", `{"ids":[11,12]}`),
		// Read before it was saved (the same record id, saved again later): not reuse.
		call(240, "B", "2@1", "troy_read", `{"ids":[13]}`),
		call(250, "A", "1@1", "troy_save", `{"id":13}`),
		// A failed save counts as nothing; saving #10 again does not count it twice.
		failed(260, "A", "1@1", "troy_save", `{"id":14}`),
		call(270, "A", "1@1", "troy_save", `{"id":10,"deduplicated":true}`),
		// A hook of the client process that saved #15 belongs to the same session: not reuse.
		call(800, "S2", "3@1", "troy_save", `{"id":15}`),
		hook(900, "3@1", `{"state":"project","source":"compact","printed":false,"ids":[15]}`),
		// Rows of an older Troy, and details that are not what the fields should be.
		call(950, "C", "4@1", "troy_search", `{"hits":3}`),
		call(960, "C", "4@1", "troy_context", `not json`),
		call(970, "C", "4@1", "troy_search", `{"ids":[-1,0,1.5,"3",null]}`),
		// Out of the slice's order on purpose: rows are taken in the order they were written.
		hook(10, "1@1", `{"state":"project","source":"startup","printed":true,"ids":[1,2,3]}`),
	}
	s := NewSummary(rows, 7, time.UnixMilli(0), time.UnixMilli(1000), "log", nil, nil, nil, time.UTC)

	// Shown per session: A {1,2,3}, the lone hook {5}, B {7,8,10}, S1 {21}, S2 {20,15}.
	// Followed up: A {2,3}, B {8}, S1 {21}, S2 {20}.
	for name, pair := range map[string][2]int{
		"shown": {s.Shown, 10}, "followedUp": {s.FollowedUp, 5},
		// Saved #10, #11, #12, #13, #15; only #10 was reused.
		"saved": {s.Saved, 5}, "reused": {s.Reused, 1},
		"hookSilent": {s.HookSilent, 2}, "hookRuns": {s.HookRuns, 5},
	} {
		if pair[0] != pair[1] {
			t.Errorf("%s = %d, want %d", name, pair[0], pair[1])
		}
	}
	want := []Count{{"clear", 1}, {"compact", 1}, {"resume", 1}, {"startup", 1}, {"unknown", 1}}
	if !reflect.DeepEqual(s.HookBySource, want) {
		t.Errorf("hookBySource = %v", s.HookBySource)
	}
}

func TestUseNumbersOfAnOlderLog(t *testing.T) {
	rows := []Logged{
		useRow(1, "hook", "h", "1@1", "context", `{"state":"project"}`, true),
		useRow(2, "mcp", "A", "1@1", "troy_context", `{"state":"project","records":4}`, true),
		useRow(3, "mcp", "A", "1@1", "troy_save", `{"kind":"task"}`, true),
		useRow(4, "mcp", "A", "1@1", "troy_read", `{"found":1}`, true),
	}
	s := NewSummary(rows, 1, time.UnixMilli(0), time.UnixMilli(10), "log", nil, nil, nil, time.UTC)
	if s.Shown != 0 || s.FollowedUp != 0 || s.Saved != 0 || s.Reused != 0 || s.HookSilent != 0 {
		t.Errorf("use = %d %d %d %d, silent %d", s.Shown, s.FollowedUp, s.Saved, s.Reused, s.HookSilent)
	}
	if !reflect.DeepEqual(s.HookBySource, []Count{{"unknown", 1}}) {
		t.Errorf("hookBySource = %v", s.HookBySource)
	}
}

func TestHookSharesTheSessionOfItsServer(t *testing.T) {
	// The hook runs before the server's first row, as at a client's start; the server then reads
	// one of the records the hook listed.
	rows := []Logged{
		useRow(1, "hook", "h", "7@1", "context", `{"state":"project","source":"startup","printed":true,"ids":[4,5]}`, true),
		useRow(2, "mcp", "A", "7@1", "initialize", `{}`, true),
		useRow(3, "mcp", "A", "7@1", "troy_read", `{"ids":[5]}`, true),
		useRow(4, "mcp", "A", "7@1", "troy_update", `{"id":4,"status":"done"}`, true),
		// The same tool rows from a server of another client process follow nothing up.
		useRow(5, "mcp", "B", "8@1", "troy_read", `{"ids":[4]}`, true),
	}
	s := NewSummary(rows, 1, time.UnixMilli(0), time.UnixMilli(10), "log", nil, nil, nil, time.UTC)
	if s.Shown != 2 || s.FollowedUp != 2 {
		t.Errorf("shown %d, followed up %d; want 2 and 2", s.Shown, s.FollowedUp)
	}
	// Without a host the hook is a session of its own.
	rows[0].Event.Host = ""
	s = NewSummary(rows, 1, time.UnixMilli(0), time.UnixMilli(10), "log", nil, nil, nil, time.UTC)
	if s.Shown != 2 || s.FollowedUp != 0 {
		t.Errorf("without a host: shown %d, followed up %d; want 2 and 0", s.Shown, s.FollowedUp)
	}
}

func TestDetailIDs(t *testing.T) {
	cases := map[string][]int64{
		`7`:              {7},
		`[1,2,3]`:        {1, 2, 3},
		`[]`:             {},
		`[0,-1,2.5,"4"]`: {},
		`[5,"x",6]`:      {5, 6},
		`"7"`:            nil,
		`null`:           nil,
		`1.5`:            nil,
		`true`:           nil,
	}
	for text, want := range cases {
		row := Logged{Event: Event{Detail: `{"v":` + text + `}`}}
		if got := detailIDs(detail(row)["v"]); !reflect.DeepEqual(got, want) {
			t.Errorf("detailIDs(%s) = %#v, want %#v", text, got, want)
		}
	}
}

func TestHookRunEventNotesSourcePrintedAndIDs(t *testing.T) {
	project := int64(3)
	ids := make([]int64, 50)
	for index := range ids {
		ids[index] = int64(index + 1)
	}
	e := HookRunEvent(&project, "project", "resume", "", ids, 12)
	var noted struct {
		State   string
		Source  string
		Printed *bool
		IDs     []int64
	}
	row := Logged{Event: e}
	d := detail(row)
	noted.State, _ = d["state"].(string)
	noted.Source, _ = d["source"].(string)
	if printed, ok := d["printed"].(bool); ok {
		noted.Printed = &printed
	}
	noted.IDs = detailIDs(d["ids"])
	if noted.State != "project" || noted.Source != "resume" || noted.Printed == nil || *noted.Printed || len(noted.IDs) != MaxLoggedIDs || noted.IDs[0] != 1 {
		t.Errorf("detail = %s", e.Detail)
	}
	if e.Source != "hook" || e.Event != "context" || e.ResponseChars != 0 || *e.ProjectID != 3 {
		t.Errorf("event = %+v", e)
	}
	plain := HookRunEvent(nil, "none", "", "", nil, 1)
	if plain.Detail != `{"state":"none","printed":false}` {
		t.Errorf("detail without source and ids = %s", plain.Detail)
	}
	printed := HookRunEvent(nil, "pending", "startup", "hint\n", nil, 1)
	if printed.Detail != `{"state":"pending","source":"startup","printed":true}` || printed.ResponseChars != 5 {
		t.Errorf("printed hook = %+v", printed)
	}
}
