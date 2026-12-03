package core

import (
	"strings"
	"testing"
	"time"

	"github.com/sjk0503/troy/internal/sqlitedb"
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

// A task can wait on a record of another project. When that record is finished the task moves
// from BLOCKED to READY, though nothing in the task's own project was written.
func TestProjectChangedSince_DependencyInAnotherProject(t *testing.T) {
	c := newChangeClock(t)
	shop := makeProject(t, c.store, "shop")
	api := makeProject(t, c.store, "api")
	third := makeProject(t, c.store, "third")
	cart := add(t, c.store, shop, "Show prices in the cart")
	prices := add(t, c.store, api, "Serve prices")
	format := add(t, c.store, api, "Prices are sent in cents", RecordDraft{Kind: KindNote})
	link(t, c.store, cart.ID, prices.ID, DependsOn)
	link(t, c.store, cart.ID, format.ID, RelatesTo)

	finished := c.advance()
	update(t, c.store, prices.ID, RecordPatch{Status: Ptr(StatusDone)})
	changedAt(t, c.store, shop, finished)
	changedAt(t, c.store, api, finished)
	expect(t, !must(c.store.ProjectChangedSince(third.ID, finished))(t), "a project with no link to it saw nothing")

	// Only what a record depends on counts. A record elsewhere that is merely related shows
	// nowhere in this project's state, and neither does the project that is depended on hear
	// of the record that waits.
	edited := c.advance()
	update(t, c.store, format.ID, RecordPatch{Title: Ptr("Prices are sent in whole cents")})
	expect(t, !must(c.store.ProjectChangedSince(shop.ID, edited))(t), "a related record elsewhere is not news")
	started := c.advance()
	update(t, c.store, cart.ID, RecordPatch{Status: Ptr(StatusDoing)})
	expect(t, !must(c.store.ProjectChangedSince(api.ID, started))(t), "the record that waits is not news where it waits on")

	// The dependency the other way round, inside one project, is the plain case.
	stock := add(t, c.store, shop, "Show what is in stock")
	link(t, c.store, stock.ID, cart.ID, DependsOn)
	done := c.advance()
	update(t, c.store, cart.ID, RecordPatch{Status: Ptr(StatusDone)})
	changedAt(t, c.store, shop, done)

	// The cart task is finished and keeps its link. What it once waited on is read for no
	// section of the shop's state any more, so an edit to it is not news there.
	later := c.advance()
	update(t, c.store, prices.ID, RecordPatch{Title: Ptr("Serve prices in cents")})
	expect(t, !must(c.store.ProjectChangedSince(shop.ID, later))(t), "an edit to what a finished task waited on is not news")
	changedAt(t, c.store, api, later)

	// A note that depends on a record elsewhere shows in no section either.
	rounding := add(t, c.store, shop, "Totals are rounded once", RecordDraft{Kind: KindNote})
	link(t, c.store, rounding.ID, prices.ID, DependsOn)
	again := c.advance()
	update(t, c.store, prices.ID, RecordPatch{Title: Ptr("Serve prices")})
	expect(t, !must(c.store.ProjectChangedSince(shop.ID, again))(t), "what a note depends on is not news")

	// A task that is in progress and waits is listed under BLOCKED: it counts like an open one.
	basket := add(t, c.store, shop, "Show the basket")
	link(t, c.store, basket.ID, format.ID, DependsOn)
	update(t, c.store, basket.ID, RecordPatch{Status: Ptr(StatusDoing)})
	changed := c.advance()
	update(t, c.store, format.ID, RecordPatch{Title: Ptr("Prices are sent in cents")})
	changedAt(t, c.store, shop, changed)
}

// What the read costs, read from SQLite's own plan: the test for records is one step into an
// index, whatever the size of the project. (The review of 0.3 measured the earlier form, which
// had created_at beside updated_at, at one read for every record of the project.)
func TestProjectChangedSince_Plan(t *testing.T) {
	c := newChangeClock(t)
	project := makeProject(t, c.store, "shop")
	add(t, c.store, project, "Store prices in cents")
	var plan []string
	check(t, c.store.read(func(db *sqlitedb.DB) error {
		return db.Query("EXPLAIN QUERY PLAN "+changedSinceQuery, []any{project.ID, int64(0)}, func(row *sqlitedb.Row) error {
			row.Int()
			row.Int()
			row.Int()
			plan = append(plan, row.Text())
			return nil
		})
	}))
	steps := strings.Join(plan, "\n")
	expect(t, strings.Contains(steps, "SEARCH records USING COVERING INDEX records_project_updated (project_id=? AND updated_at>?)"),
		"the test for records does not go through the index:\n%s", steps)
	// The history is the one table read from end to end: no index has the time of a version
	// row, and adding one is a migration.
	for _, step := range plan {
		if strings.HasPrefix(step, "SCAN ") && step != "SCAN CONSTANT ROW" && step != "SCAN v" {
			t.Errorf("%q reads a whole table:\n%s", step, steps)
		}
	}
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
