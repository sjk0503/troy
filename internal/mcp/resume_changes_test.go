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

// A task that waits on a record of another project becomes ready when that record is finished.
// Nothing of the task's own project was written, and the session is told all the same.
func TestResumeSeesADependencyFinishedInAnotherProject(t *testing.T) {
	clock := time.UnixMilli(1_800_000_000_000)
	store, err := core.Open(":memory:", core.Options{Agent: "codex/a1f", Now: func() time.Time { return clock }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	shop := must(store.CreateProject("Shop", "", []string{fixedPath("shop")}))(t)
	api := must(store.CreateProject("Api", "", []string{fixedPath("api")}))(t)
	cart := must(store.Create(core.RecordDraft{ProjectID: shop.ID, Kind: core.KindTask, Title: "Show prices in the cart"}))(t)
	prices := must(store.Create(core.RecordDraft{ProjectID: api.ID, Kind: core.KindTask, Title: "Serve prices"}))(t)
	must(store.Link(cart.Record.ID, prices.Record.ID, core.DependsOn, ""))(t)
	runtime := NewRuntime(store, RuntimeOptions{Environment: map[string]string{}})
	clock = clock.Add(time.Minute)
	since := clock
	text, err := runtime.Context("1", ContextOptions{SessionStart: true})
	check(t, err)
	contains(t, text, "BLOCKED\n#1 Show prices in the cart (waits on #2)")
	text, err = runtime.Context("1", ContextOptions{SessionStart: true, ResumedAfter: &since})
	check(t, err)
	equal(t, text, "")

	clock = clock.Add(time.Second)
	must(store.Update(prices.Record.ID, core.RecordPatch{Status: core.Ptr(core.StatusDone)}))(t)
	clock = clock.Add(time.Minute)
	text, err = runtime.Context("1", ContextOptions{SessionStart: true, ResumedAfter: &since})
	check(t, err)
	hasPrefix(t, text, AwayLine+"\n")
	contains(t, text, "READY\n#1 Show prices in the cart")
	lacks(t, text, "BLOCKED")
	// Once seen, it is not news again.
	since = clock
	clock = clock.Add(time.Minute)
	text, err = runtime.Context("1", ContextOptions{SessionStart: true, ResumedAfter: &since})
	check(t, err)
	equal(t, text, "")
}

// A record moved out of the project leaves its state. A move keeps the record's updated_at,
// so the runtime sees it in the record's history (core.Store ProjectChangedSince).
func TestResumeSeesARecordMovedOut(t *testing.T) {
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

// The mirror: a record moved into the project joins its state, with its old updated_at.
func TestResumeSeesARecordMovedIn(t *testing.T) {
	clock := time.UnixMilli(1_800_000_000_000)
	store, err := core.Open(":memory:", core.Options{Agent: "codex/a1f", Now: func() time.Time { return clock }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	project := must(store.CreateProject("Shop", "", []string{fixedPath("shop")}))(t)
	other := must(store.CreateProject("Other", "", []string{fixedPath("other")}))(t)
	must(store.Create(core.RecordDraft{ProjectID: project.ID, Kind: core.KindNote, Title: "Prices are in cents"}))(t)
	moved := must(store.Create(core.RecordDraft{ProjectID: other.ID, Kind: core.KindNote, Title: "The cart is cached"}))(t)
	runtime := NewRuntime(store, RuntimeOptions{Environment: map[string]string{}})
	clock = clock.Add(time.Minute)
	since := clock
	text, err := runtime.Context("1", ContextOptions{SessionStart: true, ResumedAfter: &since})
	check(t, err)
	equal(t, text, "")
	clock = clock.Add(time.Second)
	must(store.Update(moved.Record.ID, core.RecordPatch{ProjectID: core.Ptr(project.ID)}))(t)
	clock = clock.Add(time.Minute)
	text, err = runtime.Context("1", ContextOptions{SessionStart: true, ResumedAfter: &since})
	check(t, err)
	hasPrefix(t, text, AwayLine+"\n")
	contains(t, text, "The cart is cached")
	// Once seen, the move is not news again.
	since = clock
	clock = clock.Add(time.Minute)
	text, err = runtime.Context("1", ContextOptions{SessionStart: true, ResumedAfter: &since})
	check(t, err)
	equal(t, text, "")
}
