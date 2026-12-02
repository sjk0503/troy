package cli

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sjk0503/troy/internal/mcp"
	"github.com/sjk0503/troy/internal/usage"
)

// A summary with made-up numbers that show every line `troy stats` can print.
func sampleSummary() usage.Summary {
	return usage.Summary{
		Days:    7,
		Since:   time.Date(2026, 11, 25, 9, 5, 0, 0, time.Local),
		Until:   time.Date(2026, 12, 2, 9, 5, 0, 0, time.Local),
		LogPath: "/Users/me/Library/Application Support/Troy/troy-usage.db", Rows: 1234,
		ServerStarts: 12, StartsByClient: []usage.Count{{Name: "claude-code", Count: 9}, {Name: "codex", Count: 3}},
		StartsWithToolCall: 7, RunningFromBefore: 1,
		HookRuns: 20, HookByState: []usage.Count{{Name: "project", Count: 15}, {Name: "none", Count: 4}, {Name: "pending", Count: 1}},
		ClientProcesses: 10, HookProcesses: 8, HookProcessesWithToolCall: 5,
		Tools: []usage.Tool{
			{Name: "troy_context", Calls: 1200, Errors: 3, ResultChars: 2345678, ResultTokens: 586419.5, ArgumentTokens: 10.2, MedianMicros: 2345, P95Micros: 12345},
			{Name: "troy_new_project", Calls: 1, Errors: 0, ResultChars: 80, ResultTokens: 20.4, ArgumentTokens: 3, MedianMicros: 999, P95Micros: 999},
		},
		ProtocolErrors:  2,
		HandshakeTokens: 24000, HookTokens: 5000.4, ResultTokens: 586439.9, ArgumentTokens: 1500,
		Claims: 5, RefusedClaims: 1, Takeovers: 1, Saves: 40, Updates: 30, SavesWithAdvisories: 2, UpdatesWithAdvisories: 3,
		AdvisoryKinds:    []usage.Count{{Name: "pathOverlap", Count: 4}, {Name: "conflict", Count: 1}},
		SavesWithSimilar: 6, DuplicateSaves: 1,
		ContextReads: 1200, ContextWithRecords: 1100, ContextPending: 50, Searches: 10, SearchesWithHits: 7,
		RecordsRead: 33, ForeignRecordsRead: 12,
		ProjectsCreatedOnSave: 2, ProjectsCreatedByTool: 1,
		Busiest: []usage.Busy{
			{ProjectID: 3, Name: "shop", Calls: 900, Saves: 30, Tokens: 400000},
			{ProjectID: 9, Name: "", Calls: 1, Saves: 1, Tokens: 12.5},
		},
		Growth: &usage.Growth{RecordsByKind: map[string]int{"task": 20, "decision": 5, "note": 1500}, Links: 44, Projects: 3},
		Series: []usage.Day{{Date: "2026-12-01", ServerStarts: 5, ToolCalls: 600, Tokens: 300000.6}, {Date: "2026-12-02", ServerStarts: 7, ToolCalls: 601, Tokens: 316939.7}},
	}
}

// A surface with made-up numbers.
func sampleSurface() surfaceReport {
	return surfaceReport{
		Surface: mcp.Surface{
			Instructions:      mcp.TextSize{Chars: 1030, Bytes: 1030, Tokens: 367.9},
			AlwaysLoaded:      mcp.TextSize{Chars: 2868, Bytes: 2868, Tokens: 1024.3},
			AlwaysLoadedTools: []string{"troy_save", "troy_update"},
			AllTools:          mcp.TextSize{Chars: 6360, Bytes: 6360, Tokens: 2271.4},
			ToolCount:         8,
		},
	}
}

var sampleSurfaceLines = []string{
	"SURFACE (what this build adds to a session, measured from the build; estimated tokens)",
	"Instructions: 1,030 characters, ~368 tokens",
	"Tool definitions loaded up front (troy_save, troy_update): 2,868 characters, ~1,024 tokens",
	"All 8 tool definitions, for clients that load every tool: 6,360 characters, ~2,271 tokens",
}

func TestStatsTextInFull(t *testing.T) {
	summary := sampleSummary()
	summary.HookBySource = []usage.Count{{Name: "startup", Count: 12}, {Name: "resume", Count: 8}}
	summary.HookSilent = 3
	summary.Shown, summary.FollowedUp, summary.Saved, summary.Reused = 120, 18, 40, 10
	withStart := sampleSurface()
	withStart.SessionStart = &mcp.TextSize{Chars: 1500, Bytes: 1500, Tokens: 540.2}
	withStart.Project = "#3 shop"
	equal(t, statsText(&summary, withStart), strings.Join(append(append([]string{
		"Troy usage, last 7 days (2026-11-25 09:05 to 2026-12-02 09:05)",
		"Log: /Users/me/Library/Application Support/Troy/troy-usage.db (1,234 rows in the period)",
		""}, sampleSurfaceLines...), []string{
		"Session start in this folder (project #3 shop): 1,500 characters, ~540 tokens",
		"",
		"SESSIONS",
		"Server starts: 12 (claude-code 9, codex 3), 7 made at least one tool call",
		"Servers started before the period that made calls in it: 1",
		"Session-start hook runs: 20 (project 15, none 4, pending 1); by source: startup 12, resume 8; printed nothing: 3",
		"Client processes seen: 10; of the 8 that ran the hook, 5 also made a tool call",
		"  (matched by process: only when the client starts the hook and the server directly, as `troy guide --hook` sets it up; a wrapped hook is not matched)",
		"",
		"TOOLS (text returned in estimated tokens)",
		"  tool              calls  errors     chars   ~tokens   median      p95",
		"  troy_context      1,200       3 2,345,678   586,420   2.3 ms    12 ms",
		"  troy_new_project      1       0        80        20   1.0 ms   1.0 ms",
		"Protocol errors (tools/call that reached no tool: unknown name or bad arguments): 2",
		"",
		"CONTEXT COST (estimated tokens)",
		usage.TokensNote,
		"Instructions and tool listing, as sent: ~24,000 (~2,000 per server start; what a model is given of it is under SURFACE)",
		"Session-start hook output: ~5,000",
		"Tool results: ~586,440",
		"Tool arguments: ~1,500",
		"Total: ~616,940",
		"",
		"COORDINATION",
		"Claims: 5 (1 takeover), refused claims: 1",
		"Advisories: 2 of 40 saves, 3 of 30 updates (pathOverlap 4, conflict 1)",
		"Saves that showed similar records: 6; saves returned as duplicates: 1",
		"",
		"MEMORY",
		"Context reads: 1,200, 1,100 found a project with records, 50 found a folder without a project",
		"Searches that ran: 10, 7 with hits, 3 without",
		"Records read: 33, 12 last written by another agent",
		"",
		"USE (whether what Troy shows and stores is used again)",
		"Records shown to agents (session start, troy_context, troy_search): 120; read, updated or linked afterwards by the same session: 18 (15%)",
		"Records saved: 40; shown to, read, updated or linked by a later session: 10 (25%)",
		"",
		"PROJECTS",
		"Created on first save: 2; with troy_new_project: 1",
		"Busiest:",
		"  #3 shop: 900 calls, 30 saves, ~400,000 tokens",
		"  #9: 1 call, 1 save, ~13 tokens",
		"",
		"GRAPH GROWTH (from the database)",
		"Records created: 1,525 (task 20, decision 5, note 1,500)",
		"Links created: 44; projects created: 3",
	}...), "\n"))

	// The lines that are only there when there is something to say, and the other wordings.
	quiet := usage.Summary{
		Days: 1, Since: summary.Since, Until: summary.Until, LogPath: "log", Rows: 1,
		ServerStarts: 1, Takeovers: 2,
	}
	equal(t, statsText(&quiet, sampleSurface()), strings.Join(append(append([]string{
		"Troy usage, last 1 day (2026-11-25 09:05 to 2026-12-02 09:05)",
		"Log: log (1 row in the period)",
		""}, sampleSurfaceLines...), []string{
		"",
		"SESSIONS",
		"Server starts: 1, 0 made at least one tool call",
		"",
		"TOOLS (text returned in estimated tokens)",
		"No tool calls.",
		"",
		"CONTEXT COST (estimated tokens)",
		usage.TokensNote,
		"Instructions and tool listing, as sent: ~0 (~0 per server start; what a model is given of it is under SURFACE)",
		"Tool results: ~0",
		"Tool arguments: ~0",
		"Total: ~0",
		"",
		"COORDINATION",
		"No claims, advisories, similar records or duplicates.",
		"",
		"MEMORY",
		"Context reads: 0, 0 found a project with records, 0 found a folder without a project",
		"Searches that ran: 0, 0 with hits, 0 without",
		"Records read: 0, 0 last written by another agent",
		"",
		"USE (whether what Troy shows and stores is used again)",
		"Records shown to agents (session start, troy_context, troy_search): 0; read, updated or linked afterwards by the same session: 0",
		"Records saved: 0; shown to, read, updated or linked by a later session: 0",
		"",
		"PROJECTS",
		"Created on first save: 0; with troy_new_project: 0",
		"",
		"GRAPH GROWTH (from the database)",
		"The database is not there or cannot be read.",
	}...), "\n"))
	quiet.Claims, quiet.ClientProcesses = 2, 3
	text := statsText(&quiet, sampleSurface())
	contains(t, text, "\nClaims: 2 (2 takeovers), refused claims: 0\nAdvisories: 0 of 0 saves, 0 of 0 updates\n")
	contains(t, text, "\nClient processes seen: 3\n\nTOOLS")
	quiet.Growth = &usage.Growth{RecordsByKind: map[string]int{}}
	contains(t, statsText(&quiet, sampleSurface()), "\nRecords created: 0\nLinks created: 0; projects created: 0")

	empty := usage.Summary{Days: 30, Since: summary.Since, Until: summary.Until, LogPath: "log"}
	equal(t, statsText(&empty, sampleSurface()),
		"Troy usage, last 30 days (2026-11-25 09:05 to 2026-12-02 09:05)\nLog: log (0 rows in the period)\n\n"+
			strings.Join(sampleSurfaceLines, "\n")+"\n\nNothing was logged in this period.")
}

func TestStatsJSONInFull(t *testing.T) {
	summary := sampleSummary()
	// The two moments in UTC, as they are written.
	const second = "2006-01-02T15:04:05Z"
	since, until := summary.Since.UTC().Format(second), summary.Until.UTC().Format(second)
	summary.HookBySource = []usage.Count{{Name: "startup", Count: 12}, {Name: "resume", Count: 8}}
	summary.HookSilent = 3
	summary.Shown, summary.FollowedUp, summary.Saved, summary.Reused = 120, 18, 40, 10
	equal(t, statsJSON(&summary, sampleSurface()).Text(), `{`+
		`"coordination":{"advisories_by_kind":{"conflict":1,"pathOverlap":4},"claims":5,"duplicate_saves":1,"refused_claims":1,"saves":40,"saves_with_advisories":2,"saves_with_similar":6,"takeovers":1,"updates":30,"updates_with_advisories":3},`+
		`"daily":[{"date":"2026-12-01","server_starts":5,"tokens":300001,"tool_calls":600},{"date":"2026-12-02","server_starts":7,"tokens":316940,"tool_calls":601}],`+
		`"days":7,"exists":true,`+
		`"growth":{"links":44,"projects":3,"records":1525,"records_by_kind":{"decision":5,"note":1500,"task":20}},`+
		`"log":"/Users/me/Library/Application Support/Troy/troy-usage.db",`+
		`"memory":{"context_pending":50,"context_reads":1200,"context_with_records":1100,"records_read":33,"records_read_foreign":12,"searches":10,"searches_with_hits":7,"searches_without_hits":3},`+
		`"projects":{"busiest":[{"calls":900,"id":3,"name":"shop","saves":30,"tokens":400000},{"calls":1,"id":9,"name":"","saves":1,"tokens":13}],"created_on_save":2,"created_with_tool":1},`+
		`"protocol_errors":2,"rows":1234,`+
		`"sessions":{"by_client":{"claude-code":9,"codex":3},"client_processes":10,"hook_by_source":{"resume":8,"startup":12},"hook_by_state":{"none":4,"pending":1,"project":15},"hook_processes":8,"hook_processes_with_tool_call":5,"hook_runs":20,"hook_silent":3,"running_from_before":1,"server_starts":12,"with_tool_call":7},`+
		`"since":"`+since+`",`+
		`"surface":{"all_tools":{"chars":6360,"tokens":2271,"tools":8},"always_loaded":{"chars":2868,"tokens":1024,"tools":["troy_save","troy_update"]},"instructions":{"chars":1030,"tokens":368}},`+
		`"tokens":{"fixed_per_server_start":2000,"hook":5000,"instructions_and_tools":24000,"tool_arguments":1500,"tool_results":586440,"total":616940},`+
		`"tokens_note":`+mcp.JSONString(usage.TokensNote).Text()+`,`+
		`"tools":[{"argument_tokens":10,"calls":1200,"errors":3,"median_micros":2345,"name":"troy_context","p95_micros":12345,"result_chars":2345678,"result_tokens":586420},`+
		`{"argument_tokens":3,"calls":1,"errors":0,"median_micros":999,"name":"troy_new_project","p95_micros":999,"result_chars":80,"result_tokens":20}],`+
		`"until":"`+until+`",`+
		`"use":{"followed_up":18,"reused":10,"saved":40,"shown":120}}`)
	summary.Growth = nil
	contains(t, statsJSON(&summary, sampleSurface()).Text(), `"growth":null,`)
}

func TestStatsNumbersAreWrittenForReading(t *testing.T) {
	for value, want := range map[int]string{0: "0", 7: "7", 999: "999", 1000: "1,000", 12345: "12,345", 1234567: "1,234,567", -1234: "-1,234", -12: "-12"} {
		equal(t, n(value), want)
	}
	equal(t, t0(0.4), "0")
	equal(t, t0(0.5), "1")
	equal(t, t0(1499.5), "1,500")
	for micros, want := range map[int]string{0: "0.0 ms", 149: "0.1 ms", 999: "1.0 ms", 9999: "10.0 ms", 10_000: "10 ms", 1_234_567: "1,234 ms"} {
		equal(t, ms(micros), want)
	}
	equal(t, pad("12", 5), "   12")
	equal(t, pad("12345", 5), " 12345")
	equal(t, pad("123456", 5), " 123456")
	equal(t, padded("ab", 4)+"|", "ab  |")
	equal(t, padded("abcdef", 4), "abcd")
}

// t0 is t, named so that it does not hide the test's own t.
func t0(tokens float64) string { return t(tokens) }

// `troy stats` reads what `troy mcp` and the hook logged, and creates neither file.
func TestStatsReadsWhatTheServerLogged(t *testing.T) {
	folder := workFolder(t)
	repo := repository(t, filepath.Join(folder, "shop"))
	t.Chdir(repo)
	database := filepath.Join(folder, "data", "troy.db")
	log := usage.PathForDatabase(database)
	equal(t, log, filepath.Join(folder, "data", "troy-usage.db"))

	// Looking leaves nothing behind.
	// What this build costs a session is known without a log.
	surface := measureSurface("", "", "")
	equal(t, succeeded(t, troy(t, "--db", database, "stats")),
		"No usage log yet at "+log+".\nTroy starts one the first time an AI client starts its MCP server (TROY_USAGE=off turns it off).\n\n"+surfaceText(surface)+"\n")
	equal(t, succeeded(t, troy(t, "--db", database, "stats", "--json", "--days", "30")),
		`{"days":30,"exists":false,"log":`+mcp.JSONString(log).Text()+`,"surface":`+mcp.JSONFrom(surfaceJSON(surface)).Text()+`}`+"\n")
	expect(t, !fileExists(filepath.Dir(database)), "stats created the folder of the database")

	// One session of a client: handshake, a first save that creates the project, a claim, a
	// search, a call that reaches no tool.
	request := func(id int, method string, params map[string]any) string {
		message := map[string]any{"jsonrpc": "2.0", "id": id, "method": method}
		if params != nil {
			message["params"] = params
		}
		return mcp.JSONFrom(message).Text() + "\n"
	}
	call := func(id int, tool string, arguments map[string]any) string {
		return request(id, "tools/call", map[string]any{"name": tool, "arguments": arguments})
	}
	session := request(1, "initialize", map[string]any{"protocolVersion": "2025-11-25", "clientInfo": map[string]any{"name": "claude-code", "version": "1"}}) +
		`{"jsonrpc":"2.0","method":"notifications/initialized"}` + "\n" +
		request(2, "tools/list", nil) +
		call(3, "troy_context", map[string]any{}) +
		call(4, "troy_save", map[string]any{"project": repo, "kind": "task", "title": "Write the exporter", "status": "doing"}) +
		call(5, "troy_search", map[string]any{"query": "exporter"}) +
		call(6, "troy_read", map[string]any{"ids": []any{1, 99}}) +
		call(7, "troy_nothing", map[string]any{})
	server := troyWith(t, session, "--db", database, "mcp")
	expect(t, server.status == 0 && server.stderr == "", "the server ran: %d %q", server.status, server.stderr)
	replies := strings.Split(strings.TrimSuffix(server.stdout, "\n"), "\n")
	expect(t, len(replies) == 7, "seven requests, seven replies: %d", len(replies))
	// And one run of the hook, which now finds the project.
	hook := succeeded(t, troy(t, "--db", database, "context", "--quiet"))
	expect(t, strings.HasPrefix(hook, mcp.SessionStartLine+"\nProject #1 \"shop\": 1 record, 0 open tasks, 1 in progress, last activity "), "the hook prints the state: %s", hook)
	// The server has exited, so its claim is shown as held by a session that ended.
	contains(t, hook, "\n#1 Write the exporter (claude-code/")
	contains(t, hook, ", 0m, session ended)\n")

	text := succeeded(t, troy(t, "--db", database, "stats"))
	lines := strings.Split(text, "\n")
	expect(t, strings.HasPrefix(lines[0], "Troy usage, last 7 days ("), "the first line: %s", lines[0])
	equal(t, lines[1], "Log: "+log+" (8 rows in the period)")
	for _, line := range []string{
		"SESSIONS",
		"Server starts: 1 (claude-code 1), 1 made at least one tool call",
		"Session-start hook runs: 1 (project 1); by source: unknown 1; printed nothing: 0",
		"Records shown to agents (session start, troy_context, troy_search): 1; read, updated or linked afterwards by the same session: 1 (100%)",
		"Records saved: 1; shown to, read, updated or linked by a later session: 0 (0%)",
		"TOOLS (text returned in estimated tokens)",
		"Protocol errors (tools/call that reached no tool: unknown name or bad arguments): 1",
		"Claims: 1 (0 takeovers), refused claims: 0",
		"Advisories: 0 of 1 saves, 0 of 0 updates",
		"Context reads: 1, 0 found a project with records, 1 found a folder without a project",
		"Searches that ran: 1, 1 with hits, 0 without",
		"Records read: 1, 0 last written by another agent",
		"Created on first save: 1; with troy_new_project: 0",
		"Busiest:",
		"GRAPH GROWTH (from the database)",
		"Records created: 1 (task 1)",
		"Links created: 0; projects created: 1",
	} {
		contains(t, "\n"+text, "\n"+line+"\n")
	}
	contains(t, text, "\n  troy_context ")
	// The save, the search and the read worked in the project; the first context found none yet.
	contains(t, text, "\n  #1 shop: 3 calls, 1 save, ~")

	parsed, ok := mcp.ParseJSON(succeeded(t, troy(t, "--db", database, "stats", "--json", "--days=1")))
	expect(t, ok, "stats --json prints JSON")
	number := func(path ...string) int64 {
		value := parsed
		for _, name := range path {
			value, _ = value.Member(name)
		}
		found, isNumber := value.IntValue()
		if !isNumber {
			t.Errorf("%v is no number in the JSON", path)
		}
		return found
	}
	expect(t, number("days") == 1 && number("rows") == 8, "one day, eight rows")
	expect(t, number("sessions", "server_starts") == 1 && number("sessions", "hook_runs") == 1, "one server start, one hook run")
	expect(t, number("protocol_errors") == 1 && number("coordination", "claims") == 1, "one protocol error, one claim")
	expect(t, number("projects", "created_on_save") == 1 && number("growth", "records") == 1, "one project created on save, one record")
	expect(t, number("tokens", "total") > number("tokens", "instructions_and_tools") && number("tokens", "instructions_and_tools") > 1000, "the handshake costs tokens")
	tools, _ := parsed.Member("tools")
	list, _ := tools.ArrayValue()
	expect(t, len(list) == 4, "four tools were called: %s", tools.Text())
	exists, _ := parsed.Member("exists")
	expect(t, exists.Equal(mcp.JSONBool(true)), "the log exists")
}

// /api/stats writes what statsValue returns with encoding/json: the value must encode as the
// object `troy stats --json` prints, with the log and the surface also when there is no log.
func TestStatsValueEncodesForTheWebAPI(t *testing.T) {
	folder := workFolder(t)
	database := filepath.Join(folder, "data", "troy.db")
	log := usage.PathForDatabase(database)

	value, exists, err := statsValue(database, 7)
	expect(t, err == nil && !exists, "no log yet: %v %v", exists, err)
	encoded, err := json.Marshal(value)
	expect(t, err == nil, "the value encodes: %v", err)
	parsed, ok := mcp.ParseJSON(string(encoded))
	expect(t, ok, "the value is JSON: %s", encoded)
	for _, key := range []string{"exists", "log", "days", "surface"} {
		_, has := parsed.Member(key)
		expect(t, has, "without a log, /api/stats has %q: %s", key, encoded)
	}
	logged, _ := parsed.Member("log")
	equal(t, logged.Text(), mcp.JSONString(log).Text())
	expect(t, !fileExists(filepath.Dir(database)), "looking created the folder of the database")

	server := troyWith(t, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","clientInfo":{"name":"claude-code","version":"1"}}}`+"\n", "--db", database, "mcp")
	expect(t, server.status == 0, "the server ran: %d %q", server.status, server.stderr)

	value, exists, err = statsValue(database, 7)
	expect(t, err == nil && exists, "the log exists: %v %v", exists, err)
	encoded, err = json.Marshal(value)
	expect(t, err == nil, "the value encodes: %v", err)
	parsed, ok = mcp.ParseJSON(string(encoded))
	expect(t, ok, "the value is JSON: %s", encoded)
	for _, key := range []string{"exists", "log", "days", "surface", "sessions", "tools", "tokens", "use", "tokens_note"} {
		_, has := parsed.Member(key)
		expect(t, has, "/api/stats has %q: %s", key, encoded)
	}
	starts, _ := parsed.Member("sessions")
	starts, _ = starts.Member("server_starts")
	equal(t, starts.Text(), "1")
}
