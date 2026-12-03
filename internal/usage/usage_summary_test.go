package usage

import (
	"math"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestTokenEstimate(t *testing.T) {
	near := func(name string, got, want float64) {
		t.Helper()
		if math.Abs(got-want) > 1e-9 {
			t.Errorf("%s = %v, want %v", name, got, want)
		}
	}
	// ASCII at 2.8 characters per token.
	near("Tokens(280, 280)", Tokens(280, 280), 100)
	near("Tokens(400, 400)", Tokens(400, 400), 400/2.8)
	// 30 Korean characters (90 bytes): 0.8 token each.
	near("Tokens(30, 90)", Tokens(30, 90), 24)
	// 10 Korean characters and 14 ASCII ones (44 bytes).
	near("Tokens(24, 44)", Tokens(24, 44), 8+5)
	near("Tokens(0, 0)", Tokens(0, 0), 0)
	// Sizes that cannot come from UTF-8 never give less than nothing.
	near("Tokens(5, 1)", Tokens(5, 1), 5/2.8)

	near(`EstimateTokens("")`, EstimateTokens(""), 0)
	near("EstimateTokens(ascii)", EstimateTokens(strings.Repeat("a", 2800)), 1000)
	near("EstimateTokens(korean)", EstimateTokens(strings.Repeat("가", 3000)), 2400)
	near("EstimateTokens(mixed)", EstimateTokens("결제 웹훅 중복"), 6*0.8+2/2.8)
	// Every code point counts, also a two-byte one and the parts of an emoji sequence.
	near(`EstimateTokens("é")`, EstimateTokens("é"), 0.8)
	near("EstimateTokens(emoji)", EstimateTokens("\U0001F469\u200d\U0001F4BB"), 3*0.8)
	// The two agree where the byte surplus tells the characters exactly (three-byte characters).
	for _, text := range []string{"plain text", "결제 webhook 중복 처리", "가나다"} {
		near("agree "+text, Tokens(utf8.RuneCountInString(text), len(text)), EstimateTokens(text))
	}
	if !strings.Contains(TokensNote, "2.8 characters per token") || strings.ContainsAny(TokensNote, "\u2014\u00b7") {
		t.Errorf("TokensNote = %q", TokensNote)
	}
}

func TestPercentiles(t *testing.T) {
	hundred := make([]int, 100)
	for index := range hundred {
		hundred[index] = index + 1
	}
	cases := []struct {
		values   []int
		fraction float64
		want     int
	}{
		{nil, 0.5, 0}, {[]int{5}, 0.95, 5}, {hundred, 0.5, 50}, {hundred, 0.95, 95}, {[]int{1, 2, 3, 4}, 0.5, 2},
	}
	for _, c := range cases {
		if got := percentile(c.values, c.fraction); got != c.want {
			t.Errorf("percentile(%v, %v) = %d, want %d", c.values, c.fraction, got, c.want)
		}
	}
}

func TestNumbersFromASeededLog(t *testing.T) {
	path := filepath.Join(t.TempDir(), "troy-usage.db")
	log := New(path, true, 0)
	closeAll(t, log)
	now := time.Now().UnixMilli()
	type opts struct {
		host, client, source string
		project              int64 // 0: none
		failed               bool
		request, response    int
		micros               int
		detail               string
		ago                  float64 // days
	}
	row := func(event, session string, o opts) {
		e := NewEvent(session, o.host, "a", o.client, "mcp", event)
		if o.source != "" {
			e.Source = o.source
		}
		if o.project != 0 {
			id := o.project
			e.ProjectID = &id
		}
		e.OK = !o.failed
		e.RequestChars, e.RequestBytes = o.request, o.request
		e.ResponseChars, e.ResponseBytes = o.response, o.response
		e.Micros = o.micros
		if o.detail != "" {
			e.Detail = o.detail
		}
		log.RecordAt(e, now-int64(o.ago*86_400_000))
	}
	// Server A (claude-code, host 10@1) runs the hook and calls tools.
	row("context", "h1", opts{host: "10@1", source: "hook", project: 1, response: 400, detail: `{"state":"project"}`})
	row("initialize", "A", opts{host: "10@1", client: "claude-code", response: 2000})
	row("tools/list", "A", opts{host: "10@1", client: "claude-code", response: 6000})
	row("troy_context", "A", opts{host: "10@1", client: "claude-code", project: 1, request: 8, response: 800, micros: 1000,
		detail: `{"state":"project","records":5,"doing":1,"advisories":0}`})
	row("troy_save", "A", opts{host: "10@1", client: "claude-code", project: 1, request: 120, response: 200, micros: 3000,
		detail: `{"id":6,"kind":"task","advisories":["pathOverlap","conflict"],"similar":2,"deduplicated":false,"created_project":true}`})
	row("troy_save", "A", opts{host: "10@1", client: "claude-code", project: 1, request: 80, response: 100, micros: 2000,
		detail: `{"id":6,"advisories":[],"similar":0,"deduplicated":true}`})
	row("troy_update", "A", opts{host: "10@1", client: "claude-code", project: 1, request: 40, response: 80, micros: 500,
		detail: `{"id":6,"status":"doing","claim":"claimed","advisories":["pathOverlap"]}`})
	// Server B (codex, host 20@1): no hook, a refused claim, a takeover, searches and a read.
	row("server/discover", "B", opts{host: "20@1", client: "codex", response: 2000})
	row("troy_update", "B", opts{host: "20@1", client: "codex", project: 1, failed: true, request: 30, response: 120,
		detail: `{"id":6,"claim":"refused","error":"tool"}`})
	row("troy_update", "B", opts{host: "20@1", client: "codex", project: 1, request: 50, response: 90,
		detail: `{"id":6,"claim":"takeover","advisories":[]}`})
	row("troy_search", "B", opts{host: "20@1", client: "codex", project: 2, request: 20, response: 300, detail: `{"hits":3}`})
	row("troy_search", "B", opts{host: "20@1", client: "codex", project: 2, request: 20, response: 60, detail: `{"hits":0}`})
	row("troy_read", "B", opts{host: "20@1", client: "codex", project: 1, request: 12, response: 900,
		detail: `{"ids":[6,7],"found":2,"foreign":1}`})
	// Server C started and never called a tool; a hook in a folder without a project.
	row("initialize", "C", opts{host: "30@1", client: "claude-code", response: 2000})
	row("context", "h2", opts{host: "40@1", source: "hook", response: 100, detail: `{"state":"pending"}`})
	// A failed search, a save that claims, a call that reached no tool.
	row("troy_search", "B", opts{host: "20@1", client: "codex", project: 2, failed: true, request: 10, response: 50,
		detail: `{"error":"tool"}`})
	row("troy_save", "A", opts{host: "10@1", client: "claude-code", project: 1, request: 30, response: 40,
		detail: `{"id":8,"kind":"task","claim":"claimed","advisories":[]}`})
	row("tools/call", "B", opts{host: "20@1", client: "codex", failed: true, detail: `{"error":"protocol"}`})
	// A server that started before the period and called a tool inside it.
	row("initialize", "EARLY", opts{host: "50@1", client: "codex", response: 2000, ago: 9})
	row("troy_context", "EARLY", opts{host: "50@1", client: "codex", project: 1, request: 2, response: 100,
		detail: `{"state":"pending"}`})
	// Outside the period.
	row("troy_save", "OLD", opts{client: "codex", project: 1, request: 999, response: 999, ago: 10})

	since := time.Now().Add(-7 * 24 * time.Hour)
	rows, err := Read(path, since)
	if err != nil {
		t.Fatal(err)
	}
	running, err := SessionsRunningBefore(since, path)
	if err != nil {
		t.Fatal(err)
	}
	s := NewSummary(rows, 7, since, time.Now(), path, map[int64]string{1: "troy", 2: "other"},
		&Growth{RecordsByKind: map[string]int{"task": 2}, Links: 1, Projects: 1}, running, nil)

	check := func(name string, got, want any) {
		t.Helper()
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s = %v, want %v", name, got, want)
		}
	}
	counts := func(values []Count) []string {
		out := []string{}
		for _, value := range values {
			out = append(out, value.Name+" "+strconv.Itoa(value.Count))
		}
		return out
	}
	tool := func(name string) Tool {
		for _, tool := range s.Tools {
			if tool.Name == name {
				return tool
			}
		}
		t.Fatalf("no tool %s", name)
		return Tool{}
	}

	check("rows", s.Rows, 19)
	check("serverStarts", s.ServerStarts, 3)
	check("startsByClient", counts(s.StartsByClient), []string{"claude-code 2", "codex 1"})
	check("startsWithToolCall", s.StartsWithToolCall, 2)
	check("runningFromBefore", s.RunningFromBefore, 1)
	check("protocolErrors", s.ProtocolErrors, 1)
	check("hookRuns", s.HookRuns, 2)
	states := []string{}
	for _, state := range s.HookByState {
		states = append(states, state.Name)
	}
	slices.Sort(states)
	check("hookByState", states, []string{"pending", "project"})
	check("clientProcesses", s.ClientProcesses, 5)
	check("hookProcesses", s.HookProcesses, 2)
	check("hookProcessesWithToolCall", s.HookProcessesWithToolCall, 1)

	save := tool("troy_save")
	check("save.calls", save.Calls, 3)
	check("save.resultChars", save.ResultChars, 340)
	near := func(name string, got, want float64) {
		t.Helper()
		if math.Abs(got-want) > 1e-6 {
			t.Errorf("%s = %v, want %v", name, got, want)
		}
	}
	near("save.resultTokens", save.ResultTokens, 340/2.8)
	check("save.medianMicros", save.MedianMicros, 2000)
	check("save.p95Micros", save.P95Micros, 3000)
	update := tool("troy_update")
	check("update.calls", update.Calls, 3)
	check("update.errors", update.Errors, 1)
	check("toolCalls", s.ToolCalls(), 12)
	check("search.errors", tool("troy_search").Errors, 1)
	names := []string{}
	for _, tool := range s.Tools[:3] {
		names = append(names, tool.Name)
	}
	check("first tools", names, []string{"troy_save", "troy_search", "troy_update"})

	near("handshakeTokens", s.HandshakeTokens, 12000/2.8)
	near("fixedTokensPerStart", s.FixedTokensPerStart(), 4000/2.8)
	near("hookTokens", s.HookTokens, 500/2.8)
	near("resultTokens", s.ResultTokens, float64(800+200+100+80+120+90+300+60+900+50+40+100)/2.8)
	near("argumentTokens", s.ArgumentTokens, float64(8+120+80+40+30+50+20+20+12+10+30+2)/2.8)
	check("totalTokens", s.TotalTokens(), s.HandshakeTokens+s.HookTokens+s.ResultTokens+s.ArgumentTokens)

	check("claims", s.Claims, 3)
	check("takeovers", s.Takeovers, 1)
	check("refusedClaims", s.RefusedClaims, 1)
	check("saves", s.Saves, 3)
	check("updates", s.Updates, 3)
	check("savesWithAdvisories", s.SavesWithAdvisories, 1)
	check("updatesWithAdvisories", s.UpdatesWithAdvisories, 1)
	check("advisoryKinds", counts(s.AdvisoryKinds), []string{"pathOverlap 2", "conflict 1"})
	check("savesWithSimilar", s.SavesWithSimilar, 1)
	check("duplicateSaves", s.DuplicateSaves, 1)

	check("contextReads", s.ContextReads, 2)
	check("contextWithRecords", s.ContextWithRecords, 1)
	check("contextPending", s.ContextPending, 1)
	// The failed search is among the tool's errors, not among searches without hits.
	check("searches", s.Searches, 2)
	check("searchesWithHits", s.SearchesWithHits, 1)
	check("recordsRead", s.RecordsRead, 2)
	check("foreignRecordsRead", s.ForeignRecordsRead, 1)

	// Rows of this log note ids only on saves, updates and the read: saved #6 and #8; #6 was
	// then updated and read by session B (reused), #8 by nobody. Nothing was listed.
	check("shown", s.Shown, 0)
	check("followedUp", s.FollowedUp, 0)
	check("saved", s.Saved, 2)
	check("reused", s.Reused, 1)
	check("hookBySource", counts(s.HookBySource), []string{"unknown 2"})
	check("hookSilent", s.HookSilent, 0)

	check("projectsCreatedOnSave", s.ProjectsCreatedOnSave, 1)
	busiest := []string{}
	for _, busy := range s.Busiest {
		busiest = append(busiest, busy.Name)
	}
	check("busiest", busiest, []string{"troy", "other"})
	check("busiest.calls", s.Busiest[0].Calls, 9)
	check("busiest.saves", s.Busiest[0].Saves, 3)

	check("growth.records", s.Growth.Records(), 2)
	if len(s.Series) < 7 {
		t.Errorf("series has %d days", len(s.Series))
	}
	starts, calls := 0, 0
	for index, day := range s.Series {
		starts += day.ServerStarts
		calls += day.ToolCalls
		if index > 0 && s.Series[index-1].Date >= day.Date {
			t.Errorf("series out of order at %s", day.Date)
		}
	}
	check("series serverStarts", starts, 3)
	check("series toolCalls", calls, 12)
}

func TestSeriesCoversEveryLocalDayOfThePeriod(t *testing.T) {
	zone := time.FixedZone("UTC+9", 9*3600)
	since := time.Date(2026, 3, 1, 23, 30, 0, 0, zone)
	until := time.Date(2026, 3, 4, 0, 10, 0, 0, zone)
	rows := []Logged{
		// 2026-03-02 00:30 in UTC+9, which is still March 1 in UTC.
		{At: time.Date(2026, 3, 1, 15, 30, 0, 0, time.UTC).UnixMilli(), Event: NewEvent("A", "", "", "x", "mcp", "initialize")},
		{At: time.Date(2026, 3, 1, 15, 31, 0, 0, time.UTC).UnixMilli(), Event: NewEvent("A", "", "", "x", "mcp", "troy_list")},
	}
	s := NewSummary(rows, 3, since, until, "log", nil, nil, nil, zone)
	dates := []string{}
	for _, day := range s.Series {
		dates = append(dates, day.Date)
	}
	if want := []string{"2026-03-01", "2026-03-02", "2026-03-03", "2026-03-04"}; !reflect.DeepEqual(dates, want) {
		t.Fatalf("dates = %v", dates)
	}
	if s.Series[1].ServerStarts != 1 || s.Series[1].ToolCalls != 1 {
		t.Errorf("day = %+v", s.Series[1])
	}
	if s.Growth != nil || len(s.Busiest) != 0 || len(s.Tools) != 1 {
		t.Errorf("summary = %+v", s)
	}
	if s.StartsByClient[0].Name != "x" {
		t.Errorf("startsByClient = %v", s.StartsByClient)
	}
}

func TestDetailValues(t *testing.T) {
	row := func(detail string) Logged { return Logged{Event: Event{Detail: detail}} }
	d := detail(row(`{"a":[1,2,3],"b":true,"c":false,"d":2.9,"e":"x","f":null,"g":""}`))
	cases := []struct {
		key    string
		count  int
		truthy bool
	}{
		{"a", 3, false}, {"b", 1, true}, {"c", 0, false}, {"d", 2, true}, {"e", 0, true}, {"f", 0, false}, {"g", 0, false}, {"missing", 0, false},
	}
	for _, c := range cases {
		if got := detailInt(d[c.key]); got != c.count {
			t.Errorf("int(%s) = %d", c.key, got)
		}
		if got := truthy(d[c.key]); got != c.truthy {
			t.Errorf("truthy(%s) = %v", c.key, got)
		}
	}
	for _, junk := range []string{"", "junk", "[1]", "null", "3"} {
		if len(detail(row(junk))) != 0 {
			t.Errorf("detail(%q) is not empty", junk)
		}
	}
	if count, kinds := advisories([]any{"a", 2.0, "b"}); count != 3 || !reflect.DeepEqual(kinds, []string{"a", "b"}) {
		t.Errorf("advisories = %d %v", count, kinds)
	}
	if count, kinds := advisories(2.0); count != 2 || kinds != nil {
		t.Errorf("advisories = %d %v", count, kinds)
	}
}

func TestANewProjectToolCountsFromItsOutcomeUntilItNotesIt(t *testing.T) {
	event := func(ok bool, detail string) Logged {
		e := NewEvent("A", "", "", "c", "mcp", "troy_new_project")
		e.OK = ok
		e.Detail = detail
		return Logged{At: time.Now().UnixMilli(), Event: e}
	}
	rows := []Logged{
		event(true, "{}"), event(false, "{}"),
		event(true, `{"created_project":false}`), event(true, `{"created_project":true}`), event(true, `{"created_project":null}`),
	}
	s := NewSummary(rows, 1, time.Now().Add(-time.Hour), time.Now(), "log", nil, nil, nil, time.UTC)
	if s.ProjectsCreatedByTool != 2 {
		t.Errorf("projectsCreatedByTool = %d", s.ProjectsCreatedByTool)
	}
}

// Where summer time starts at midnight, west of UTC, 00:00 of that day does not exist. The
// Swift calendar still gives a first moment inside that day (01:00); the series keeps the day.
func TestSeriesKeepsADayWhoseMidnightDoesNotExist(t *testing.T) {
	zone, err := time.LoadLocation("America/Santiago")
	if err != nil {
		t.Skip(err)
	}
	// 2026-09-06 00:00 does not exist there: the clock goes from 24:00 to 01:00.
	series := func(since, until time.Time) []string {
		dates := []string{}
		for _, day := range NewSummary(nil, 4, since, until, "log", nil, nil, nil, zone).Series {
			dates = append(dates, day.Date)
		}
		return dates
	}
	got := series(time.Date(2026, 9, 4, 12, 0, 0, 0, zone), time.Date(2026, 9, 8, 12, 0, 0, 0, zone))
	if want := []string{"2026-09-04", "2026-09-05", "2026-09-06", "2026-09-07", "2026-09-08"}; !reflect.DeepEqual(got, want) {
		t.Errorf("series = %v, want %v", got, want)
	}
	got = series(time.Date(2026, 9, 6, 12, 0, 0, 0, zone), time.Date(2026, 9, 7, 12, 0, 0, 0, zone))
	if want := []string{"2026-09-06", "2026-09-07"}; !reflect.DeepEqual(got, want) {
		t.Errorf("series = %v, want %v", got, want)
	}
}
