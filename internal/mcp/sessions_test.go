package mcp

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sjk0503/troy/internal/core"
	"github.com/sjk0503/troy/internal/sessions"
)

// The server registers its session next to the database, and a claim held by a session that
// ended needs no takeover (IMPROVEMENTS-SPEC I4).

// fileServer is a harness around a server of its own on the database file at path, as a
// separate `troy mcp` process has.
func fileServer(t *testing.T, path, tag string, environment map[string]string) *harness {
	t.Helper()
	if environment == nil {
		environment = map[string]string{}
	}
	server := NewServer(ServerOptions{
		DBPath: path, Environment: environment, WorkingDirectory: nowhere(), Home: elsewhere(t), Tag: tag,
	})
	t.Cleanup(server.Close)
	setup, err := core.Open(path, core.Options{Agent: "test"})
	check(t, err)
	t.Cleanup(func() { setup.Close() })
	return &harness{t: t, server: server, store: setup, nextID: 1}
}

func (h *harness) initialize(client string) {
	h.t.Helper()
	h.rpc("initialize", map[string]any{"protocolVersion": "2025-11-25", "clientInfo": map[string]any{"name": client, "version": "1"}})
}

func TestSessionsAClaimOfAnEndedSessionNeedsNoTakeover(t *testing.T) {
	path := filepath.Join(t.TempDir(), "troy.db")
	first := fileServer(t, path, "a1f", nil)
	first.initialize("codex-mcp-client")
	equal(t, first.server.AgentLabel(), "codex/a1f")
	project := first.newProject("Live")
	task := first.save(project, "task", "Rewrite the store", nil)
	hasPrefix(t, first.ok("troy_update", args{"id": task, "status": "doing"}), fmt.Sprintf("Updated #%d [task/doing by codex/a1f, 0m]", task))

	second := fileServer(t, path, "9f2", nil)
	second.initialize("claude-code")
	registry := sessions.Open(path)
	expect(t, registry.State("codex/a1f") == sessions.Live, "the first server is registered as live")
	expect(t, registry.State("claude-code/9f2") == sessions.Live, "the second one too")

	// While the holder runs, the claim is refused as before, and nothing says it ended.
	refused := second.fails("troy_update", args{"id": task, "status": "doing"})
	contains(t, refused, `Pick other work, or pass "takeover": true if that session is gone.`)
	context := second.ok("troy_context", args{"project": project})
	contains(t, context, fmt.Sprintf("#%d Rewrite the store (codex/a1f, 0m)", task))
	lacks(t, context, "session ended")

	// The holder's process ends.
	first.server.Close()
	expect(t, registry.State("codex/a1f") == sessions.Ended, "the first session ended")
	context = second.ok("troy_context", args{"project": project})
	contains(t, context, fmt.Sprintf("#%d Rewrite the store (codex/a1f, 0m, session ended)", task))
	read := second.ok("troy_read", args{"ids": list{task}})
	hasPrefix(t, read, fmt.Sprintf("#%d [task/doing by codex/a1f, 0m, session ended] Rewrite the store", task))
	// The footer does not mention it.
	footer := context[strings.LastIndex(context, "\n")+1:]
	lacks(t, footer, "ended")

	claimed := second.ok("troy_update", args{"id": task, "status": "doing"})
	equal(t, claimed, fmt.Sprintf("Updated #%d [task/doing by claude-code/9f2, 0m] \"Rewrite the store\": took over from codex/a1f.", task))
	equal(t, *must(second.store.Record(task))(t).Assignee, "claude-code/9f2")
}

func TestSessionsTwoServersNeverShareALabel(t *testing.T) {
	path := filepath.Join(t.TempDir(), "troy.db")
	first := fileServer(t, path, "abc", nil)
	first.initialize("codex")
	second := fileServer(t, path, "abc", nil)
	second.initialize("codex")
	equal(t, first.server.AgentLabel(), "codex/abc")
	expect(t, second.server.AgentLabel() != "codex/abc" && strings.HasPrefix(second.server.AgentLabel(), "codex/"),
		"the second server took another tag: %s", second.server.AgentLabel())
	registry := sessions.Open(path)
	expect(t, registry.State(second.server.AgentLabel()) == sessions.Live, "and registered under it")
	// What it saves carries that label.
	project := second.newProject("Labels")
	id := second.save(project, "note", "Written by the second server", nil)
	equal(t, must(second.store.Record(id))(t).Source, second.server.AgentLabel())
}

func TestSessionsTheStatelessProtocolRegistersToo(t *testing.T) {
	path := filepath.Join(t.TempDir(), "troy.db")
	h := fileServer(t, path, "d00", nil)
	project := h.newProject("Stateless")
	// No handshake: the client names itself in every request.
	h.rpc("tools/call", map[string]any{
		"name": "troy_save", "arguments": map[string]any{"project": project, "kind": "note", "title": "First"},
		"_meta": map[string]any{versionKey: ModernVersion, infoKey: map[string]any{"name": "Gemini CLI", "version": "1"}},
	})
	equal(t, h.server.AgentLabel(), "gemini-cli/d00")
	expect(t, sessions.Open(path).State("gemini-cli/d00") == sessions.Live, "registered when it named itself")
	// A client that never names itself is registered at its first tool call.
	nameless := fileServer(t, path, "e00", nil)
	nameless.ok("troy_projects", nil)
	expect(t, sessions.Open(path).State("agent/e00") == sessions.Live, "registered at the first call")
}

func TestSessionsTheAgentVariableRegistersAtOnceAndARegistryProblemFailsNothing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "troy.db")
	h := fileServer(t, path, "", map[string]string{"TROY_AGENT": "ci/build-7"})
	expect(t, sessions.Open(path).State("ci/build-7") == sessions.Live, "registered when the server was made")
	// An in-memory database has no registry; everything works as before.
	memory := newHarness(t, harnessOptions{})
	project := memory.newProject("Memory")
	id := memory.save(project, "task", "Nothing to register", nil)
	hasPrefix(t, memory.ok("troy_update", args{"id": id, "status": "doing"}), "Updated ")
	_ = h
}
