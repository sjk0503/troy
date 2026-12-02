package mcp

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// Port of Tests/TroyMCPTests/ProtocolTests.swift.

var modernMeta = map[string]any{
	"io.modelcontextprotocol/protocolVersion":    "2026-07-28",
	"io.modelcontextprotocol/clientCapabilities": map[string]any{},
	"io.modelcontextprotocol/clientInfo":         map[string]any{"name": "Example Client", "version": "1"},
}

// keys is the names of the members of the object at the path, sorted.
func keys(value JSON, path ...any) []string {
	found, _ := get(value, path...)
	members, _ := found.ObjectValue()
	names := []string{}
	for name := range members {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func TestProtocolHandshakeEraEndToEnd(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	initialize := h.rpc("initialize", map[string]any{
		"protocolVersion": "2025-06-18", "capabilities": map[string]any{},
		"clientInfo": map[string]any{"name": "claude-code", "version": "2.1"},
	})
	equal(t, str(initialize, "jsonrpc"), "2.0")
	expect(t, is(initialize, 1, "id"), "the id comes back: %s", initialize.Text())
	result, ok := get(initialize, "result")
	if !ok {
		t.Fatalf("initialize has no result: %s", initialize.Text())
	}
	equal(t, str(result, "protocolVersion"), "2025-06-18")
	equal(t, str(result, "serverInfo", "name"), "troy")
	equal(t, str(result, "serverInfo", "version"), Version)
	equal(t, str(result, "instructions"), Instructions)
	equal(t, strings.Join(keys(result, "capabilities"), ","), "tools")
	expect(t, !has(result, "resultType"), "a handshake result carries no resultType")

	_, answered := h.raw(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	expect(t, !answered, "a notification gets no reply")

	listing := h.rpc("tools/list", nil)
	tools, ok := get(listing, "result", "tools")
	if !ok {
		t.Fatalf("tools/list has no tools: %s", listing.Text())
	}
	items, _ := tools.ArrayValue()
	var names []string
	for _, tool := range items {
		names = append(names, str(tool, "name"))
	}
	equal(t, strings.Join(names, " "),
		"troy_context troy_save troy_update troy_link troy_search troy_read troy_projects troy_new_project")
	expect(t, !has(listing, "result", "ttlMs"), "a handshake listing carries no ttlMs")

	text, isError := h.call("troy_projects", nil)
	expect(t, !isError, "troy_projects failed: %s", text)
	contains(t, text, "No projects yet")
}

func TestProtocolInitializeAnswersLatestForUnknownVersions(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	reply := h.rpc("initialize", map[string]any{"protocolVersion": "1999-01-01", "clientInfo": map[string]any{"name": "x"}})
	equal(t, str(reply, "result", "protocolVersion"), "2025-11-25")
	for _, version := range []string{"2025-11-25", "2025-03-26", "2024-11-05"} {
		equal(t, str(h.rpc("initialize", map[string]any{"protocolVersion": version}), "result", "protocolVersion"), version)
	}
	// The stateless revision has no handshake; initialize answers a handshake-era version.
	equal(t, str(h.rpc("initialize", map[string]any{"protocolVersion": "2026-07-28"}), "result", "protocolVersion"), "2025-11-25")
	expect(t, num(h.rpc("initialize", map[string]any{}), "error", "code") == -32602, "initialize without a version is refused")
}

func TestProtocolStatelessEraEndToEnd(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	discover := h.rpc("server/discover", map[string]any{"_meta": modernMeta})
	result, ok := get(discover, "result")
	if !ok {
		t.Fatalf("server/discover has no result: %s", discover.Text())
	}
	equal(t, str(result, "resultType"), "complete")
	equal(t, str(result, "supportedVersions", 0), "2026-07-28")
	versions, _ := get(result, "supportedVersions")
	contains(t, versions.Text(), `"2025-11-25"`)
	equal(t, strings.Join(keys(result, "capabilities"), ","), "tools")
	equal(t, str(result, "_meta", "io.modelcontextprotocol/serverInfo", "name"), "troy")
	equal(t, str(result, "instructions"), Instructions)
	expect(t, has(result, "ttlMs"), "discover carries ttlMs")
	equal(t, str(result, "cacheScope"), "public")

	listing := h.rpc("tools/list", map[string]any{"_meta": modernMeta})
	equal(t, str(listing, "result", "resultType"), "complete")
	tools, _ := get(listing, "result", "tools")
	items, _ := tools.ArrayValue()
	expect(t, len(items) == 8, "tools/list has %d tools", len(items))
	expect(t, has(listing, "result", "ttlMs"), "a modern listing carries ttlMs")
	equal(t, str(listing, "result", "cacheScope"), "public")

	reply := h.rpc("tools/call", map[string]any{"name": "troy_projects", "arguments": map[string]any{}, "_meta": modernMeta})
	equal(t, str(reply, "result", "resultType"), "complete")
	expect(t, is(reply, false, "result", "isError"), "the call succeeded: %s", reply.Text())
	contains(t, str(reply, "result", "content", 0, "text"), "No projects yet")
	// The client named itself in _meta, so writes carry its label.
	equal(t, h.server.AgentLabel(), "example-client/abc")
}

func TestProtocolUnsupportedVersionListsWhatIsSupported(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	reply := h.rpc("tools/list", map[string]any{"_meta": map[string]any{"io.modelcontextprotocol/protocolVersion": "2030-01-01"}})
	problem, ok := get(reply, "error")
	if !ok {
		t.Fatalf("no error: %s", reply.Text())
	}
	expect(t, num(problem, "code") == -32022, "code %d", num(problem, "code"))
	equal(t, str(problem, "data", "requested"), "2030-01-01")
	equal(t, str(problem, "data", "supported", 0), "2026-07-28")
	supported, _ := get(problem, "data", "supported")
	contains(t, supported.Text(), `"2025-11-25"`)
	discover := h.rpc("server/discover", map[string]any{"_meta": map[string]any{"io.modelcontextprotocol/protocolVersion": "1900-01-01"}})
	expect(t, num(discover, "error", "code") == -32022, "discover with an unknown version: %s", discover.Text())
}

func TestProtocolErrors(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	code := func(line string) int64 {
		t.Helper()
		reply, ok := h.raw(line)
		if !ok {
			t.Errorf("no reply to %s", line)
		}
		return num(reply, "error", "code")
	}
	parse, ok := h.raw("{not json")
	expect(t, ok && num(parse, "error", "code") == -32700, "a parse error: %s", parse.Text())
	expect(t, is(parse, nil, "id"), "the id of a parse error is null: %s", parse.Text())
	for _, line := range []string{"42", `"text"`, "true", "null"} {
		expect(t, code(line) == -32600, "%s is no request", line)
	}
	expect(t, code("[]") == -32600, "an empty batch")
	expect(t, code(`{"jsonrpc":"2.0","id":7}`) == -32600, "no method")
	expect(t, code(`{"jsonrpc":"2.0","id":7,"method":5}`) == -32600, "a method that is no string")
	expect(t, code(`{"jsonrpc":"2.0","id":null,"method":"ping"}`) == -32600, "an id that is null")
	unknown := h.rpc("no/such/method", nil)
	expect(t, num(unknown, "error", "code") == -32601, "an unknown method: %s", unknown.Text())
	expect(t, is(unknown, 1, "id"), "the id comes back: %s", unknown.Text())
	expect(t, num(h.rpc("tools/call", map[string]any{"name": "troy_nothing"}), "error", "code") == -32602, "an unknown tool")
	expect(t, num(h.rpc("tools/call", map[string]any{}), "error", "code") == -32602, "no tool name")
	expect(t, num(h.rpc("tools/call", map[string]any{"name": "troy_projects", "arguments": list{1, 2}}), "error", "code") == -32602, "arguments that are a list")
	expect(t, code(`{"jsonrpc":"2.0","id":3,"method":"tools/list","params":[1]}`) == -32602, "params that are a list")
}

func TestProtocolSilentInputProducesNoOutput(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	for _, line := range []string{
		"",
		"   \r",
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":1}}`,
		`{"jsonrpc":"2.0","method":"tools/list"}`,
		`{"jsonrpc":"2.0","method":"unknown/notification"}`,
		`{"jsonrpc":"2.0","id":9,"result":{}}`,
	} {
		if reply, ok := h.server.Handle(line); ok {
			t.Errorf("%q was answered with %s", line, reply)
		}
	}
}

func TestProtocolBatchesAreAnsweredPerElement(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	line := `[{"jsonrpc":"2.0","id":1,"method":"ping"},{"jsonrpc":"2.0","method":"notifications/initialized"},{"jsonrpc":"2.0","id":"b","method":"nope"}]`
	reply, ok := h.raw(line)
	replies, isList := reply.ArrayValue()
	if !ok || !isList || len(replies) != 2 {
		t.Fatalf("want two replies, got %s", reply.Text())
	}
	expect(t, is(replies[0], 1, "id"), "the first id: %s", reply.Text())
	expect(t, is(replies[0], map[string]any{}, "result"), "ping answers {}: %s", reply.Text())
	expect(t, is(replies[1], "b", "id"), "the second id: %s", reply.Text())
	expect(t, num(replies[1], "error", "code") == -32601, "the unknown method: %s", reply.Text())
	_, answered := h.raw(`[{"jsonrpc":"2.0","method":"notifications/initialized"}]`)
	expect(t, !answered, "a batch of notifications gets no reply")
}

func TestProtocolToleratedMethodsAnswerSensibly(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	empty := map[string]any{}
	expect(t, is(h.rpc("ping", nil), empty, "result"), "ping")
	expect(t, is(h.rpc("logging/setLevel", map[string]any{"level": "info"}), empty, "result"), "logging/setLevel")
	expect(t, is(h.rpc("resources/list", nil), list{}, "result", "resources"), "resources/list")
	expect(t, is(h.rpc("resources/templates/list", nil), list{}, "result", "resourceTemplates"), "resources/templates/list")
	expect(t, is(h.rpc("prompts/list", nil), list{}, "result", "prompts"), "prompts/list")
	modern := h.rpc("prompts/list", map[string]any{"_meta": modernMeta})
	equal(t, str(modern, "result", "resultType"), "complete")
	expect(t, has(modern, "result", "ttlMs"), "a modern list carries ttlMs")
}

func TestProtocolIdsKeepTheirTypeAndRepliesAreOneLine(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	lineSeparatorText := string(lineSeparator)
	project := h.newProject("Multi\nline")
	h.save(project, "note", "Line one\nline two"+lineSeparatorText+"x", map[string]any{"body": "a\nb\r\nc\td \"quoted\""})
	for _, id := range []string{`"abc"`, "7"} {
		reply, ok := h.server.Handle(`{"jsonrpc":"2.0","id":` + id + `,"method":"ping"}`)
		expect(t, ok && !strings.Contains(reply, "\n"), "one line: %q", reply)
		parsed, _ := ParseJSON(reply)
		echoed, _ := get(parsed, "id")
		equal(t, echoed.Text(), id)
	}
	context, ok := h.server.Handle(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"troy_context","arguments":{"project":1}}}`)
	expect(t, ok && !strings.Contains(context, "\n"), "one line: %q", context)
	lacks(t, context, lineSeparatorText)
	parsed, _ := ParseJSON(context)
	contains(t, str(parsed, "result", "content", 0, "text"), "Project #1")
}

func TestProtocolListingIsCompactAndHonest(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	result, ok := get(h.rpc("tools/list", nil), "result")
	if !ok {
		t.Fatal("tools/list has no result")
	}
	size := characterCount(result.Text())
	expect(t, size < 7_000, "tools/list is %d characters", size)
	tools, _ := get(result, "tools")
	items, _ := tools.ArrayValue()
	for _, tool := range items {
		name := str(tool, "name")
		expect(t, str(tool, "title") != "" && str(tool, "title") != "<missing>", "%s has a title", name)
		expect(t, str(tool, "description") != "" && str(tool, "description") != "<missing>", "%s has a description", name)
		expect(t, !has(tool, "outputSchema"), "%s has no outputSchema", name)
		equal(t, str(tool, "inputSchema", "type"), "object")
		expect(t, is(tool, false, "inputSchema", "additionalProperties"), "%s takes no other arguments", name)
		expect(t, is(tool, false, "annotations", "destructiveHint"), "%s is not destructive", name)
		expect(t, is(tool, false, "annotations", "openWorldHint"), "%s is not open world", name)
		readOnly := containsString([]string{"troy_context", "troy_search", "troy_read", "troy_projects"}, name)
		expect(t, is(tool, readOnly, "annotations", "readOnlyHint"), "%s read only: %v", name, readOnly)
		idempotent := readOnly || name == "troy_link"
		expect(t, is(tool, idempotent, "annotations", "idempotentHint"), "%s idempotent: %v", name, idempotent)
		// The session-start hook delivers the state, so only the two writing tools load up front.
		alwaysLoad := containsString([]string{"troy_save", "troy_update"}, name)
		if alwaysLoad {
			expect(t, is(tool, true, "_meta", "anthropic/alwaysLoad"), "%s is always loaded", name)
		} else {
			expect(t, !has(tool, "_meta"), "%s carries no _meta", name)
		}
	}
	expect(t, characterCount(Instructions) < 2_000, "the instructions are %d characters", characterCount(Instructions))
	// Codex shows only this much of the instructions until the agent loads the tools, so the
	// rule itself (use it unasked, read at the start, save as you go) has to be in it.
	lead := string([]rune(Instructions)[:LeadLength-3])
	contains(t, lead, "without being asked")
	contains(t, lead, "troy_context when you start work")
	contains(t, lead, "troy_save each decision, finding and finished piece of work")
	first, _, _ := strings.Cut(Instructions, "\n")
	expect(t, characterCount(first) <= LeadLength-3, "the first paragraph is %d characters", characterCount(first))
}

func TestProtocolNoResultCarriesStructuredContent(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	project := h.newProject("Structured")
	task := h.save(project, "task", "A task", nil)
	calls := []struct {
		tool      string
		arguments map[string]any
	}{
		{"troy_context", map[string]any{"project": project}},
		{"troy_projects", map[string]any{}},
		{"troy_read", map[string]any{"ids": list{task}}},
		{"troy_search", map[string]any{"query": "task"}},
		{"troy_update", map[string]any{"id": task, "status": "doing"}},
		{"troy_link", map[string]any{"from": task, "to": task, "relation": "relates_to"}},
		{"troy_read", map[string]any{"ids": list{999}}},
	}
	for _, call := range calls {
		reply := h.rpc("tools/call", map[string]any{"name": call.tool, "arguments": call.arguments})
		expect(t, !has(reply, "result", "structuredContent"), "%s carries structuredContent", call.tool)
		lacks(t, reply.Text(), "structuredContent")
	}
	result, _ := get(h.rpc("tools/list", nil), "result")
	lacks(t, result.Text(), "structuredContent")
}

func TestProtocolDatabaseFailureIsAToolErrorNotAProtocolFailure(t *testing.T) {
	// A folder cannot be made below a file, on any system.
	file := filepath.Join(t.TempDir(), "file")
	check(t, os.WriteFile(file, []byte("x"), 0o644))
	server := NewServer(ServerOptions{
		DBPath: filepath.Join(file, "impossible", "troy.db"), Environment: map[string]string{},
		WorkingDirectory: nowhere(), Home: elsewhere(t), Tag: "abc",
	})
	defer server.Close()
	rpc := func(method, params string) JSON {
		line, _ := server.Handle(`{"jsonrpc":"2.0","id":1,"method":"` + method + `","params":` + params + `}`)
		reply, _ := ParseJSON(line)
		return reply
	}
	expect(t, has(rpc("server/discover", "{}"), "result", "supportedVersions"), "discover answers without a database")
	expect(t, has(rpc("initialize", `{"protocolVersion":"2025-11-25"}`), "result"), "initialize answers without a database")
	tools, _ := get(rpc("tools/list", "{}"), "result", "tools")
	items, _ := tools.ArrayValue()
	expect(t, len(items) == 8, "tools/list answers without a database")
	call := rpc("tools/call", `{"name":"troy_projects","arguments":{}}`)
	expect(t, is(call, true, "result", "isError"), "the call is a tool error: %s", call.Text())
	contains(t, str(call, "result", "content", 0, "text"), "cannot open its database")
	expect(t, !has(call, "error"), "and no protocol error: %s", call.Text())
}

// A message of any length is read whole, a line may end in CR LF, and every reply ends in a
// line feed alone. (New with the port: the Swift version read lines with the standard library.)
func TestProtocolServeReadsLongLinesAndWritesLineFeeds(t *testing.T) {
	store := memoryStore(t, "")
	project := must(store.CreateProject("Long", "", nil))(t)
	server := NewServer(ServerOptions{
		Store: store, Environment: map[string]string{}, WorkingDirectory: nowhere(), Home: elsewhere(t), Tag: "abc",
	})
	body := strings.Repeat("0123456789", 30_000) // far beyond the 64 KiB a line scanner takes
	save := JSONFrom(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{
		"name": "troy_save", "arguments": map[string]any{"project": project.ID, "kind": "note", "title": "Long", "body": body[:90_000]},
	}}).Text()
	input := save + "\r\n" + "\r\n" + `{"jsonrpc":"2.0","method":"notifications/initialized"}` + "\n" +
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"troy_read","arguments":{"ids":[1],"max_chars":100000}}}` + "\n" +
		`{"jsonrpc":"2.0","id":3,"method":"ping"}` // no line end before the input closes
	var output strings.Builder
	server.Serve(strings.NewReader(input), &output)
	text := output.String()
	lacks(t, text, "\r")
	hasSuffix(t, text, "\n")
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	if len(lines) != 3 {
		t.Fatalf("want three replies, got %d", len(lines))
	}
	saved, _ := ParseJSON(lines[0])
	hasPrefix(t, str(saved, "result", "content", 0, "text"), "Saved #1 ")
	read, _ := ParseJSON(lines[1])
	contains(t, str(read, "result", "content", 0, "text"), body[:90_000])
	pong, _ := ParseJSON(lines[2])
	expect(t, is(pong, 3, "id") && has(pong, "result"), "the last line is answered without a line end: %s", lines[2])
}
