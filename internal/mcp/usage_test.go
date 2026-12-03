package mcp

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sjk0503/troy/internal/sqlitedb"
	"github.com/sjk0503/troy/internal/usage"
)

// Port of Tests/TroyMCPTests/UsageTests.swift.

// usageFolder is a temporary folder that disappears with the test. Created on first use:
// the folder is named, not made.
type usageFolder struct {
	path string
}

func newUsageFolder(t *testing.T, name string) usageFolder {
	t.Helper()
	return usageFolder{path: filepath.Join(realPath(t.TempDir()), name)}
}

func (f usageFolder) file(name string) string { return filepath.Join(f.path, name) }
func (f usageFolder) database() string        { return f.file("troy.db") }
func (f usageFolder) log() string             { return usage.PathForDatabase(f.database()) }

// rows is everything in the log at path, oldest first.
func rows(t *testing.T, path string) []usage.Logged {
	t.Helper()
	return must(usage.Read(path, time.Unix(0, 0)))(t)
}

func events(logged []usage.Logged) string {
	names := make([]string, len(logged))
	for index, row := range logged {
		names[index] = row.Event.Event
	}
	return strings.Join(names, " ")
}

// drive sends requests to server and returns the reply lines; a request that gets no reply
// gives "<none>".
func drive(server *Server, requests []string) []string {
	replies := make([]string, len(requests))
	for index, request := range requests {
		reply, ok := server.Handle(request)
		if !ok {
			reply = "<none>"
		}
		replies[index] = reply
	}
	return replies
}

func request(id int, method string, params any) string {
	message := map[string]any{"jsonrpc": "2.0", "id": id, "method": method}
	if params != nil {
		message["params"] = params
	}
	return JSONFrom(message).Text()
}

func toolCall(id int, tool string, arguments args) string {
	return request(id, "tools/call", args{"name": tool, "arguments": arguments})
}

// script is requests whose answers do not depend on anything but the store's content.
var script = []string{
	request(1, "initialize", args{"protocolVersion": "2025-11-25", "clientInfo": args{"name": "claude-code", "version": "1"}}),
	request(2, "tools/list", nil),
	toolCall(3, "troy_projects", args{}),
	toolCall(4, "troy_search", args{"query": "nothing", "all_projects": true}),
	toolCall(5, "troy_read", args{"ids": list{1}}),
	toolCall(6, "troy_projects", args{"include_archived": true}),
}

// plainServer is a server over a private store, with the log given (nil: none), that runs nowhere.
func plainServer(t *testing.T, log *usage.Log) *Server {
	t.Helper()
	server := NewServer(ServerOptions{
		Store: memoryStore(t, ""), Environment: map[string]string{}, WorkingDirectory: nowhere(), Home: elsewhere(t),
		Tag: "abc", UsageLog: log,
	})
	t.Cleanup(server.Close)
	return server
}

// timed runs the script and returns the replies and how long they took.
func timed(server *Server) ([]string, time.Duration) {
	started := time.Now()
	replies := drive(server, script)
	return replies, time.Since(started)
}

func TestUsageOneRowPerToolCallWithItsSizes(t *testing.T) {
	folder := newUsageFolder(t, "usage")
	h := newHarness(t, harnessOptions{store: openStore(t, folder.database(), "")})
	initialize := h.rpc("initialize", args{"protocolVersion": "2025-11-25", "clientInfo": args{"name": "claude-code", "version": "1"}})
	listing := h.rpc("tools/list", nil)
	arguments := args{"include_archived": true}
	projects, _ := h.call("troy_projects", arguments)
	missing := h.fails("troy_read", args{"ids": list{999}})
	unknown := h.rpc("tools/call", args{"name": "troy_nope", "arguments": args{}})
	expect(t, has(unknown, "error"), "an unknown tool is a protocol error")

	// Closing writes what a busy file made wait, so a slow machine sees every row too.
	h.server.Close()
	logged := rows(t, folder.log())
	// The unknown tool is a protocol error row, without its name.
	equal(t, events(logged), "initialize tools/list troy_projects troy_read tools/call")
	if len(logged) != 5 {
		t.FailNow()
	}
	sessions := map[string]bool{}
	for _, row := range logged {
		sessions[row.Event.Session] = true
		e := row.Event
		expect(t, e.Source == "mcp" && e.Client == "claude-code" && e.Agent == "claude-code/abc", "who called: %+v", e)
	}
	expect(t, len(sessions) == 1, "one server is one session")

	initText := must(get2(initialize, "result"))(t).Text()
	expect(t, logged[0].Event.ResponseChars == characterCount(initText), "the size of the instructions in characters")
	expect(t, logged[0].Event.ResponseBytes == len(initText), "and in bytes")
	expect(t, logged[0].Event.RequestChars == 0, "a handshake message has no arguments")
	expect(t, logged[1].Event.ResponseChars == characterCount(must(get2(listing, "result"))(t).Text()), "the size of the tool listing")

	call := logged[2].Event
	expect(t, call.OK, "the call succeeded")
	expect(t, call.RequestChars == characterCount(JSONFrom(arguments).Text()), "the size of the arguments")
	expect(t, call.ResponseChars == characterCount(projects) && call.ResponseBytes == len(projects), "the size of the reply")
	expect(t, call.Micros > 0, "the call took time: %d", call.Micros)

	failed := logged[3].Event
	expect(t, !failed.OK, "the failed call is marked")
	detail, _ := ParseJSON(failed.Detail)
	equal(t, str(detail, "error"), "tool")
	expect(t, failed.ResponseChars == characterCount(missing), "the size of the refusal")
}

// get2 is get as a value and an error, for must.
func get2(value JSON, path ...any) (JSON, error) {
	found, ok := get(value, path...)
	if !ok {
		return JSON{}, &ToolError{Message: "nothing at that path in " + value.Text()}
	}
	return found, nil
}

func TestUsageACallThatReachesNoToolIsOneProtocolErrorRow(t *testing.T) {
	folder := newUsageFolder(t, "usage")
	h := newHarness(t, harnessOptions{store: openStore(t, folder.database(), "")})
	expect(t, has(h.rpc("tools/call", args{"name": "troy_nope_zq7", "arguments": args{}}), "error"), "an unknown tool")
	expect(t, has(h.rpc("tools/call", args{"name": "troy_projects", "arguments": list{1}}), "error"), "arguments that are a list")
	expect(t, has(h.rpc("tools/call", args{"arguments": args{}}), "error"), "no tool name")
	h.server.Close()
	logged := rows(t, folder.log())
	equal(t, events(logged), "tools/call tools/call tools/call")
	for _, row := range logged {
		e := row.Event
		expect(t, !e.OK && e.Detail == `{"error":"protocol"}`, "a protocol error row: %+v", e)
		expect(t, e.RequestChars == 0 && e.ResponseChars == 0, "without sizes: %+v", e)
	}
	for _, file := range []string{folder.log(), folder.log() + "-wal"} {
		if data, err := os.ReadFile(file); err == nil {
			expect(t, !bytes.Contains(data, []byte("zq7")), "%s holds the name that was sent", file)
		}
	}
}

func TestUsageStatelessDiscoveryIsLoggedToo(t *testing.T) {
	folder := newUsageFolder(t, "usage")
	h := newHarness(t, harnessOptions{store: openStore(t, folder.database(), "")})
	meta := args{
		"io.modelcontextprotocol/protocolVersion": "2026-07-28",
		"io.modelcontextprotocol/clientInfo":      args{"name": "codex", "version": "1"},
	}
	discover := h.rpc("server/discover", args{"_meta": meta})
	h.rpc("tools/list", args{"_meta": meta})
	h.rpc("ping", nil)
	h.server.Close()
	logged := rows(t, folder.log())
	equal(t, events(logged), "server/discover tools/list")
	if len(logged) != 2 {
		t.FailNow()
	}
	equal(t, logged[0].Event.Client, "codex")
	expect(t, logged[0].Event.ResponseChars == characterCount(must(get2(discover, "result"))(t).Text()), "the size of the discovery")
}

func TestUsageTheHandshakeDoesNotCreateTheDatabase(t *testing.T) {
	folder := newUsageFolder(t, "usage")
	server := NewServer(ServerOptions{
		DBPath: folder.database(), Environment: map[string]string{}, WorkingDirectory: nowhere(), Home: elsewhere(t), Tag: "abc",
	})
	defer server.Close()
	drive(server, script[:2])
	expect(t, !pathExists(folder.database()), "the handshake creates no database")
	expect(t, pathExists(folder.path), "but the log's folder is there")
	drive(server, script[2:3])
	expect(t, pathExists(folder.database()), "the first tool call does")
	// Read after closing, which writes what a busy file made wait.
	server.Close()
	equal(t, events(rows(t, folder.log())), "initialize tools/list troy_projects")
}

func TestUsageOffInTheEnvironmentWritesNothing(t *testing.T) {
	folder := newUsageFolder(t, "usage")
	server := NewServer(ServerOptions{
		DBPath: folder.database(), Environment: map[string]string{"TROY_USAGE": "off"}, WorkingDirectory: nowhere(),
		Home: elsewhere(t), Tag: "abc",
	})
	drive(server, script)
	server.Close()
	expect(t, !pathExists(folder.log()), "no log was written")
}

// How much longer than the same calls without a log a server may take when its log is broken
// or held by another process. The log gives up on a file within a tenth of a second and on a
// lock within milliseconds, so a few calls stay far below this; a log that waited out a busy
// timeout on every call would not.
const logAllowance = 300 * time.Millisecond

func TestUsageABrokenLogChangesNoReplyAndCostsNoTime(t *testing.T) {
	folder := newUsageFolder(t, "usage")
	check(t, os.MkdirAll(folder.path, 0o755))
	check(t, os.WriteFile(folder.log(), []byte("this is not a database, just some text that is long enough to be read"), 0o644))
	broken := usage.New(folder.log(), true, 0)
	unlogged, baseline := timed(plainServer(t, nil))
	replies, took := timed(plainServer(t, broken))
	equal(t, strings.Join(replies, "\n"), strings.Join(unlogged, "\n"))
	expect(t, took < baseline+logAllowance, "the calls took %v with the broken log and %v without", took, baseline)
	expect(t, !broken.IsOn(), "the log is off")
	hasPrefix(t, string(must(os.ReadFile(folder.log()))(t)), "this is not a database")
}

func TestUsageALockedLogChangesNoReplyAndLosesNoRow(t *testing.T) {
	folder := newUsageFolder(t, "usage")
	log := usage.New(folder.log(), true, 0)
	log.Record(usage.NewEvent("x", "", "", "", "mcp", "setup"))
	holder := must(sqlitedb.Open(folder.log(), false))(t)
	defer holder.Close()
	check(t, holder.Execute("BEGIN IMMEDIATE"))
	unlogged, baseline := timed(plainServer(t, nil))
	server := plainServer(t, log)
	replies, took := timed(server)
	equal(t, strings.Join(replies, "\n"), strings.Join(unlogged, "\n"))
	expect(t, took < baseline+logAllowance, "the calls took %v with the locked log and %v without", took, baseline)
	expect(t, log.IsOn(), "the log stays on")
	check(t, holder.Execute("COMMIT"))
	holder.Close()
	server.Close()
	equal(t, events(rows(t, folder.log())), "setup initialize tools/list troy_projects troy_search troy_read troy_projects")
}

func TestUsageNothingTypedReachesTheLog(t *testing.T) {
	const marker = "zq7Marker"
	folder := newUsageFolder(t, "troy-usage-"+marker)
	project := folder.file("repo-" + marker)
	check(t, os.MkdirAll(project, 0o755))
	// A project-specific label that holds a folder path, and a client name that holds one too.
	h := newHarness(t, harnessOptions{
		store: openStore(t, folder.database(), ""), environment: map[string]string{"TROY_AGENT": project}, workingDirectory: project,
	})
	h.rpc("initialize", args{"protocolVersion": "2025-11-25", "clientInfo": args{"name": "client " + project, "version": "1"}})
	// Records and claims keep the label as given; only the log is cleaned.
	equal(t, h.server.AgentLabel(), project)
	h.ok("troy_new_project", args{"name": "name-" + marker, "summary": "summary " + marker, "path": project})
	id := h.save(1, "task", "title "+marker, args{
		"body": "body " + marker, "tags": list{"tag" + marker}, "paths": list{"src/" + marker + ".swift"},
	})
	expect(t, id > 0, "the record was saved")
	h.ok("troy_update", args{"id": id, "append": "more " + marker, "status": "doing"})
	h.ok("troy_search", args{"query": marker})
	h.ok("troy_read", args{"ids": list{id}})
	h.ok("troy_context", args{})
	h.call("troy_link", args{"from": id, "to": id, "relation": "relates_to", "note": "note " + marker})
	h.server.Close()

	logged := rows(t, folder.log())
	expect(t, len(logged) >= 8, "every call was logged: %d rows", len(logged))
	for _, row := range logged {
		e := row.Event
		expect(t, e.Agent == "other" && e.Client == "other", "%s logged the agent %q and the client %q", e.Event, e.Agent, e.Client)
		for _, field := range []string{e.Session, e.Host, e.Agent, e.Client, e.Source, e.Event, e.Detail} {
			expect(t, !strings.Contains(field, marker), "%s logged %s", e.Event, field)
			expect(t, !strings.Contains(field, folder.path), "%s logged %s", e.Event, field)
		}
	}
	for _, file := range []string{folder.log(), folder.log() + "-wal"} {
		if data, err := os.ReadFile(file); err == nil {
			expect(t, !bytes.Contains(data, []byte(marker)), "%s holds the marker", file)
		}
	}
}

func TestUsageSeveralServerProcessesStartingOnANewLogAllWrite(t *testing.T) {
	// The test binary stands in for `troy mcp` (see TestMain), so nothing has to be built first.
	self := must(os.Executable())(t)
	folder := newUsageFolder(t, "usage")
	check(t, os.MkdirAll(folder.path, 0o755))
	var environment []string
	for _, pair := range os.Environ() {
		if !strings.HasPrefix(strings.ToUpper(pair), "TROY_") {
			environment = append(environment, pair)
		}
	}
	environment = append(environment, "TROY_AGENT=proc", "TROY_TEST_PROGRAM=server", "TROY_TEST_DB="+folder.database())
	input := strings.Join(script[:2], "\n") + "\n"
	const servers = 6
	commands := make([]*exec.Cmd, servers)
	for index := range commands {
		command := exec.Command(self)
		command.Env = environment
		command.Stdin = strings.NewReader(input)
		check(t, command.Start())
		commands[index] = command
	}
	for index, command := range commands {
		if err := command.Wait(); err != nil {
			t.Errorf("server %d: %v", index, err)
		}
	}
	logged := rows(t, folder.log())
	expect(t, len(logged) == 2*servers, "%d rows, want %d", len(logged), 2*servers)
	sessions, hosts := map[string]bool{}, map[string]bool{}
	for _, row := range logged {
		sessions[row.Event.Session] = true
		hosts[row.Event.Host] = true
	}
	expect(t, len(sessions) == servers, "%d sessions, want %d", len(sessions), servers)
	expect(t, len(hosts) == 1 && !hosts[""], "every server was started by this one process: %v", hosts)
	expect(t, !pathExists(folder.database()), "no handshake created the database")
}
