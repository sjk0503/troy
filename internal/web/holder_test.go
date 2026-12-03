package web

import (
	"testing"

	"github.com/sjk0503/troy/internal/core"
)

// RecordSummary.holder (docs/HTTP-API.md): whether the session that claimed a record in
// progress still runs, as the session registry answers through Deps.Holder.
func TestHolderSaysWhetherTheClaimingSessionRuns(t *testing.T) {
	answers := map[string]string{"codex/a1f": "live", "claude-code/9f2": "ended", "gemini/000": "something else"}
	h := newHarness(t, withDeps(Deps{Holder: func(label string) string { return answers[label] }}))
	shop := h.project("Shop")
	holders := map[string]int64{}
	for _, agent := range []string{"codex/a1f", "claude-code/9f2", "gemini/000", "nobody/123"} {
		record := h.save(h.outside(agent), core.RecordDraft{ProjectID: shop.ID, Kind: core.KindTask, Title: "Held by " + agent, Status: core.StatusDoing})
		holders[agent] = record.ID
	}
	open := h.save(h.store, core.RecordDraft{ProjectID: shop.ID, Kind: core.KindTask, Title: "Nobody holds this"})

	want := map[int64]any{
		holders["codex/a1f"]: "live", holders["claude-code/9f2"]: "ended",
		holders["gemini/000"]: "unknown", holders["nobody/123"]: "unknown", open.ID: nil,
	}
	for _, item := range h.get(idPath("/api/records?project=", shop.ID)).ok().array() {
		record := item.(map[string]any)
		id := int64(record["id"].(float64))
		if got := record["holder"]; got != want[id] {
			t.Errorf("#%d %s: holder %v, want %v", id, record["title"], got, want[id])
		}
	}
	// Without the function every claim is "unknown": nothing says a session ended.
	bare := newHarness(t)
	other := bare.project("Bare")
	held := bare.save(bare.outside("codex/a1f"), core.RecordDraft{ProjectID: other.ID, Kind: core.KindTask, Title: "Held", Status: core.StatusDoing})
	detail := bare.get(idPath("/api/records/", held.ID)).ok().object()
	if got := member(t, detail, "record")["holder"]; got != "unknown" {
		t.Errorf("holder without a registry: %v", got)
	}
}
