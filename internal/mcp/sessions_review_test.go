package mcp

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/sjk0503/troy/internal/sessions"
)

// A client that names itself only after its first call keeps the label it claimed under live
// for as long as the process runs: its claims are not "session ended" and need takeover.
func TestSessionsALateNameKeepsTheFirstLabelLive(t *testing.T) {
	path := filepath.Join(t.TempDir(), "troy.db")
	h := fileServer(t, path, "58e", nil)
	project := h.newProject("Late")
	task := h.save(project, "task", "Search across all notes", nil)
	call := func(meta map[string]any, arguments map[string]any) {
		h.rpc("tools/call", map[string]any{"name": "troy_update", "arguments": arguments, "_meta": meta})
	}
	// The first stateless call names no client: the label is agent/58e, and it claims the task.
	call(map[string]any{versionKey: ModernVersion}, map[string]any{"id": task, "status": "doing"})
	equal(t, *must(h.store.Record(task))(t).Assignee, "agent/58e")
	// The next request names the client.
	call(map[string]any{versionKey: ModernVersion, infoKey: map[string]any{"name": "late", "version": "1"}}, map[string]any{"id": task, "append": "Still on it."})
	equal(t, h.server.AgentLabel(), "late/58e")
	registry := sessions.Open(path)
	expect(t, registry.State("late/58e") == sessions.Live, "the new label is registered")
	expect(t, registry.State("agent/58e") == sessions.Live, "the label it claimed under stays live while the process runs")

	observer := fileServer(t, path, "bf1", nil)
	observer.initialize("observer")
	lacks(t, observer.ok("troy_read", args{"ids": list{task}}), "session ended")
	contains(t, observer.fails("troy_update", args{"id": task, "status": "doing"}), `pass "takeover": true`)

	h.server.Close()
	expect(t, registry.State("agent/58e") == sessions.Ended, "both labels end with the process")
	expect(t, registry.State("late/58e") == sessions.Ended, "both labels end with the process")
}

// Two processes may run with the same TROY_AGENT. The label is live while either runs, and
// the second pays no registration wait on its calls.
func TestSessionsTwoProcessesWithOneFixedLabel(t *testing.T) {
	path := filepath.Join(t.TempDir(), "troy.db")
	fixed := map[string]string{"TROY_AGENT": "me/fixed"}
	first := fileServer(t, path, "", fixed)
	second := fileServer(t, path, "", fixed)
	equal(t, second.server.AgentLabel(), "me/fixed")
	project := second.newProject("Fixed")
	task := second.save(project, "task", "Write the exporter", nil)
	started := time.Now()
	for range 5 {
		second.ok("troy_projects", nil)
	}
	expect(t, time.Since(started) < time.Second, "five calls took %v: the server waits on the registry at every call", time.Since(started))
	hasPrefix(t, second.ok("troy_update", args{"id": task, "status": "doing"}), fmt.Sprintf("Updated #%d [task/doing by me/fixed, 0m]", task))

	registry := sessions.Open(path)
	first.server.Close()
	expect(t, registry.State("me/fixed") == sessions.Live, "the second process still runs under the label")
	observer := fileServer(t, path, "8ae", nil)
	observer.initialize("observer")
	lacks(t, observer.ok("troy_read", args{"ids": list{task}}), "session ended")
	contains(t, observer.fails("troy_update", args{"id": task, "status": "doing"}), `pass "takeover": true`)

	second.server.Close()
	expect(t, registry.State("me/fixed") == sessions.Ended, "the label ended with the last process")
	contains(t, observer.ok("troy_read", args{"ids": list{task}}), "session ended")
}

// A new session never draws the tag of a session that ended: that would make the ended
// session's claims look live again and make the new session their holder.
func TestSessionsANewSessionSkipsTheTagOfAnEndedOne(t *testing.T) {
	path := filepath.Join(t.TempDir(), "troy.db")
	first := fileServer(t, path, "abc", nil)
	first.initialize("codex")
	project := first.newProject("Tags")
	task := first.save(project, "task", "Rewrite the store", nil)
	first.ok("troy_update", args{"id": task, "status": "doing"})
	first.server.Close()

	second := fileServer(t, path, "abc", nil)
	second.initialize("codex")
	expect(t, second.server.AgentLabel() != "codex/abc", "the second session took the ended tag: %s", second.server.AgentLabel())
	registry := sessions.Open(path)
	expect(t, registry.State("codex/abc") == sessions.Ended, "the ended session stays ended")

	observer := fileServer(t, path, "999", nil)
	observer.initialize("claude-code")
	contains(t, observer.ok("troy_read", args{"ids": list{task}}), "session ended")
	hasPrefix(t, observer.ok("troy_update", args{"id": task, "status": "doing"}), fmt.Sprintf("Updated #%d [task/doing by claude-code/999, 0m]", task))
}
