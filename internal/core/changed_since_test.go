package core

import (
	"testing"
	"time"
)

// ProjectChangedSince: what a resumed session needs to know about the time it was away.

// changeClock is a store whose clock the test moves by hand.
type changeClock struct {
	store *Store
	now   time.Time
}

func newChangeClock(t *testing.T) *changeClock {
	t.Helper()
	clock := &changeClock{now: time.UnixMilli(1_800_000_000_000)}
	clock.store = openStore(t, ":memory:", Options{Agent: "codex/a1f", Now: func() time.Time { return clock.now }})
	return clock
}

func (c *changeClock) advance() time.Time {
	c.now = c.now.Add(time.Minute)
	return c.now
}

// changedAt checks the answer at the moment of a change (true), one millisecond later (false)
// and one millisecond earlier (true).
func changedAt(t *testing.T, store *Store, project Project, moment time.Time) {
	t.Helper()
	at := must(store.ProjectChangedSince(project.ID, moment))(t)
	expect(t, at, "%q: a change at since itself counts", project.Name)
	before := must(store.ProjectChangedSince(project.ID, moment.Add(-time.Millisecond)))(t)
	expect(t, before, "%q: a change after since counts", project.Name)
	after := must(store.ProjectChangedSince(project.ID, moment.Add(time.Millisecond)))(t)
	expect(t, !after, "%q: a change before since does not count", project.Name)
}

func TestProjectChangedSince_EmptyProject(t *testing.T) {
	c := newChangeClock(t)
	created := c.now
	project := makeProject(t, c.store, "shop")
	// Its creation is an update of the project: seen at that moment, not after.
	changedAt(t, c.store, project, created)
	c.advance()
	expect(t, !must(c.store.ProjectChangedSince(project.ID, c.now))(t), "nothing happened")
}

func TestProjectChangedSince_RecordCreatedAndUpdated(t *testing.T) {
	c := newChangeClock(t)
	project := makeProject(t, c.store, "shop")
	created := c.advance()
	record := add(t, c.store, project, "Store prices in cents")
	changedAt(t, c.store, project, created)

	updated := c.advance()
	update(t, c.store, record.ID, RecordPatch{Status: Ptr(StatusDone)})
	changedAt(t, c.store, project, updated)
}

func TestProjectChangedSince_LinkCreated(t *testing.T) {
	c := newChangeClock(t)
	project := makeProject(t, c.store, "shop")
	other := makeProject(t, c.store, "other")
	first := add(t, c.store, project, "Store prices in cents")
	second := add(t, c.store, project, "Show prices in the cart")
	elsewhere := add(t, c.store, other, "Prices come from the catalog")

	linked := c.advance()
	link(t, c.store, second.ID, first.ID, DependsOn)
	changedAt(t, c.store, project, linked)

	// A link that touches a record of the project from another project counts for both,
	// whichever end is where.
	linked = c.advance()
	link(t, c.store, elsewhere.ID, first.ID, RelatesTo)
	changedAt(t, c.store, project, linked)
	changedAt(t, c.store, other, linked)
}

func TestProjectChangedSince_ProjectUpdated(t *testing.T) {
	c := newChangeClock(t)
	project := makeProject(t, c.store, "shop")
	renamed := c.advance()
	must(c.store.UpdateProject(project.ID, ProjectPatch{Name: Ptr("shop front")}))(t)
	changedAt(t, c.store, project, renamed)
}

func TestProjectChangedSince_RecordMovedOutAndIn(t *testing.T) {
	c := newChangeClock(t)
	from := makeProject(t, c.store, "shop")
	to := makeProject(t, c.store, "other")
	third := makeProject(t, c.store, "third")
	record := add(t, c.store, from, "The cart is cached", RecordDraft{Kind: KindNote})

	moved := c.advance()
	result := update(t, c.store, record.ID, RecordPatch{ProjectID: Ptr(to.ID)})
	// The move alone keeps the record's time: only its history shows when it moved.
	expect(t, result.Record.UpdatedAt.Equal(record.UpdatedAt), "a move alone keeps updated_at: %v, was %v",
		result.Record.UpdatedAt, record.UpdatedAt)
	changedAt(t, c.store, from, moved) // moved out
	changedAt(t, c.store, to, moved)   // moved in
	// A project the record never was in saw nothing.
	expect(t, !must(c.store.ProjectChangedSince(third.ID, moved))(t), "a move elsewhere is not news")

	// Moved on to a third project: the second one saw it leave, the first one nothing.
	movedOn := c.advance()
	update(t, c.store, record.ID, RecordPatch{ProjectID: Ptr(third.ID)})
	changedAt(t, c.store, to, movedOn)
	changedAt(t, c.store, third, movedOn)
	expect(t, !must(c.store.ProjectChangedSince(from.ID, movedOn))(t), "the first project saw nothing new")
}

func TestProjectChangedSince_BetweenMilliseconds(t *testing.T) {
	c := newChangeClock(t)
	project := makeProject(t, c.store, "shop")
	created := c.advance()
	add(t, c.store, project, "Store prices in cents")
	// Stored times are whole milliseconds: half a millisecond before the change still sees it,
	// half a millisecond after does not.
	expect(t, must(c.store.ProjectChangedSince(project.ID, created.Add(-500*time.Microsecond)))(t), "half a millisecond before")
	expect(t, !must(c.store.ProjectChangedSince(project.ID, created.Add(500*time.Microsecond)))(t), "half a millisecond after")
	expect(t, millisAtOrAfter(time.UnixMilli(-1000).Add(-500*time.Microsecond)) == -1000, "before 1970 rounds up too")
}

// Known limit: a deleted record leaves no trace in the file, so its project looks unchanged.
func TestProjectChangedSince_DeletionIsNotSeen(t *testing.T) {
	c := newChangeClock(t)
	project := makeProject(t, c.store, "shop")
	record := add(t, c.store, project, "Store prices in cents")
	deleted := c.advance()
	check(t, c.store.Delete(record.ID))
	expect(t, !must(c.store.ProjectChangedSince(project.ID, deleted))(t), "a deletion is not visible (known limit)")
}

func TestProjectChangedSince_UnknownProject(t *testing.T) {
	c := newChangeClock(t)
	_, err := c.store.ProjectChangedSince(99, c.now)
	expect(t, wantKind(t, err, ErrorNotFound) == "No project #99.", "%v", err)
}
