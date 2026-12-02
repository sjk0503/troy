package mcp

import (
	"testing"
	"time"

	"github.com/sjk0503/troy/internal/core"
)

// A resumed session gets the state again when anything the state shows changed while it was
// away (IMPROVEMENTS-SPEC I2.2): not only a record of the project written, also a link that
// moves a task between sections, and the project renamed.
func TestResumeSeesLinksAndRenames(t *testing.T) {
	clock := time.UnixMilli(1_800_000_000_000)
	store, err := core.Open(":memory:", core.Options{Agent: "codex/a1f", Now: func() time.Time { return clock }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	project := must(store.CreateProject("Shop", "", []string{fixedPath("shop")}))(t)
	first := must(store.Create(core.RecordDraft{ProjectID: project.ID, Kind: core.KindTask, Title: "Store prices in cents"}))(t)
	second := must(store.Create(core.RecordDraft{ProjectID: project.ID, Kind: core.KindTask, Title: "Show prices in the cart"}))(t)
	must(store.Create(core.RecordDraft{ProjectID: project.ID, Kind: core.KindNote, Title: "The cart is cached"}))(t)
	runtime := NewRuntime(store, RuntimeOptions{Environment: map[string]string{}})
	resume := func() string {
		t.Helper()
		since := clock
		clock = clock.Add(time.Minute)
		text, err := runtime.Context("1", ContextOptions{SessionStart: true, ResumedAfter: &since})
		if err != nil {
			t.Fatal(err)
		}
		return text
	}
	advance := func() { clock = clock.Add(time.Minute) }

	// Nothing changed: nothing printed.
	equal(t, resume(), "")

	// A link puts the second task under BLOCKED; no record of the project was written.
	advance()
	since := clock
	clock = clock.Add(time.Second)
	must(store.Link(second.Record.ID, first.Record.ID, core.DependsOn, ""))(t)
	clock = clock.Add(time.Minute)
	text, err := runtime.Context("1", ContextOptions{SessionStart: true, ResumedAfter: &since})
	check(t, err)
	hasPrefix(t, text, AwayLine+"\n")
	contains(t, text, "(waits on #1)")
	equal(t, resume(), "")

	// The project renamed: the header changed.
	since = clock
	clock = clock.Add(time.Second)
	must(store.UpdateProject(project.ID, core.ProjectPatch{Name: core.Ptr("Shop front")}))(t)
	clock = clock.Add(time.Minute)
	text, err = runtime.Context("1", ContextOptions{SessionStart: true, ResumedAfter: &since})
	check(t, err)
	hasPrefix(t, text, AwayLine+"\n")
	contains(t, text, `"Shop front"`)
	equal(t, resume(), "")
}

// A record moved out of the project leaves its state, but a move keeps the record's
// updated_at, so the runtime cannot see it without a question the store does not answer yet.
func TestResumeSeesARecordMovedOut(t *testing.T) {
	t.Skip("needs a core.Store question for changes since a time that sees moves, deletions and removed links (requested from the lead)")
	clock := time.UnixMilli(1_800_000_000_000)
	store, err := core.Open(":memory:", core.Options{Agent: "codex/a1f", Now: func() time.Time { return clock }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	project := must(store.CreateProject("Shop", "", []string{fixedPath("shop")}))(t)
	other := must(store.CreateProject("Other", "", []string{fixedPath("other")}))(t)
	third := must(store.Create(core.RecordDraft{ProjectID: project.ID, Kind: core.KindNote, Title: "The cart is cached"}))(t)
	runtime := NewRuntime(store, RuntimeOptions{Environment: map[string]string{}})
	clock = clock.Add(time.Minute)
	since := clock
	clock = clock.Add(time.Second)
	must(store.Update(third.Record.ID, core.RecordPatch{ProjectID: core.Ptr(other.ID)}))(t)
	clock = clock.Add(time.Minute)
	text, err := runtime.Context("1", ContextOptions{SessionStart: true, ResumedAfter: &since})
	check(t, err)
	hasPrefix(t, text, AwayLine+"\n")
	lacks(t, text, "The cart is cached")
}
