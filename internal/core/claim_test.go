package core

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// Tests/TroyCoreTests/ClaimTests.swift

func TestClaim_ClaimingAndLeaving(t *testing.T) {
	dir := newTempDir(t)
	first := dir.store("codex/a1f")
	second := dir.store("claude-code/9f2")
	p := makeProject(t, first, "")
	r := add(t, first, p, "work")

	claimed := update(t, first, r.ID, RecordPatch{Status: Ptr(StatusDoing)})
	expect(t, claimed.Record.Status == StatusDoing, "status %s", claimed.Record.Status)
	expect(t, claimed.Record.Assignee != nil && *claimed.Record.Assignee == "codex/a1f", "assignee %v", claimed.Record.Assignee)
	if claimed.Record.ClaimedAt == nil {
		t.Fatal("no claim time")
	}

	// Same agent again: nothing to write.
	again := update(t, first, r.ID, RecordPatch{Status: Ptr(StatusDoing)})
	expect(t, !again.Changed, "claiming twice wrote something")
	expect(t, again.Record.ClaimedAt != nil && again.Record.ClaimedAt.Equal(*claimed.Record.ClaimedAt), "the claim time moved")

	_, err := second.Update(r.ID, RecordPatch{Status: Ptr(StatusDoing)})
	message := wantKind(t, err, ErrorConflict)
	expect(t, strings.Contains(message, "codex/a1f"), "the holder is not named: %s", message)
	expect(t, strings.Contains(message, fmt.Sprintf("#%d", r.ID)), "the record is not named: %s", message)
	// The message says when the claim was made: "claimed just now", "claimed 2h ago".
	expect(t, strings.Contains(message, "claimed just now"), "%s", message)
	expect(t, message == fmt.Sprintf("#%d is in progress by codex/a1f, claimed just now. Pick other work, or take it over if that session is gone.", r.ID), "%s", message)
	expect(t, *must(second.Record(r.ID))(t).Assignee == "codex/a1f", "the claim changed hands")

	// Other changes by another agent are not claims.
	renamed := update(t, second, r.ID, RecordPatch{Title: Ptr("renamed")})
	expect(t, *renamed.Record.Assignee == "codex/a1f", "a rename took the claim")

	taken := update(t, second, r.ID, RecordPatch{Status: Ptr(StatusDoing), Takeover: true})
	expect(t, taken.Changed, "the takeover wrote nothing")
	expect(t, *taken.Record.Assignee == "claude-code/9f2", "assignee after the takeover: %s", *taken.Record.Assignee)

	done := update(t, second, r.ID, RecordPatch{Status: Ptr(StatusDone)})
	expect(t, done.Record.Status == StatusDone, "status %s", done.Record.Status)
	expect(t, done.Record.Assignee == nil && done.Record.ClaimedAt == nil, "a finished record is still held")

	// Free again: anyone can claim.
	expect(t, *update(t, first, r.ID, RecordPatch{Status: Ptr(StatusDoing)}).Record.Assignee == "codex/a1f", "claiming a free record")
	released := update(t, first, r.ID, RecordPatch{Status: Ptr(StatusOpen)})
	expect(t, released.Record.Assignee == nil && released.Record.ClaimedAt == nil, "a released record is still held")
}

// A record another agent is working on stays in the project that agent reads.
func TestClaim_AHeldRecordIsNotMovedWithoutATakeover(t *testing.T) {
	dir := newTempDir(t)
	first := dir.store("codex/a1f")
	second := dir.store("claude-code/9f2")
	from := makeProject(t, first, "from")
	to := makeProject(t, first, "to")
	held := add(t, first, from, "work", RecordDraft{Status: StatusDoing})
	free := add(t, first, from, "note", RecordDraft{Kind: KindNote})

	_, err := second.Update(held.ID, RecordPatch{Title: Ptr("renamed"), ProjectID: &to.ID})
	message := wantKind(t, err, ErrorConflict)
	expect(t, strings.Contains(message, fmt.Sprintf("#%d is in progress by codex/a1f", held.ID)), "%s", message)
	expect(t, strings.Contains(message, "so it stays in its project"), "%s", message)
	expect(t, message == fmt.Sprintf("#%d is in progress by codex/a1f, claimed just now, so it stays in its project. Leave it there, or take it over if that session is gone.", held.ID), "%s", message)
	// Nothing of the patch was written.
	untouched := must(second.Record(held.ID))(t)
	expect(t, untouched.ProjectID == from.ID && untouched.Title == "work", "the refused patch was written in part")

	// Its holder moves it, and so does anyone who says takeover; the claim stays as it was.
	own := update(t, first, held.ID, RecordPatch{ProjectID: &to.ID})
	expect(t, own.Changed && own.MovedFrom != nil && *own.MovedFrom == from.ID && own.Record.ProjectID == to.ID, "%+v", own)
	back := update(t, second, held.ID, RecordPatch{ProjectID: &from.ID, Takeover: true})
	expect(t, back.MovedFrom != nil && *back.MovedFrom == to.ID && *back.Record.Assignee == "codex/a1f", "%+v", back)
	// A record nobody holds moves freely, and a move to where it is writes nothing.
	moved := update(t, second, free.ID, RecordPatch{ProjectID: &to.ID})
	expect(t, moved.MovedFrom != nil && *moved.MovedFrom == from.ID, "%+v", moved)
	same := update(t, second, free.ID, RecordPatch{ProjectID: &to.ID})
	expect(t, !same.Changed && same.MovedFrom == nil, "%+v", same)
	expect(t, update(t, second, free.ID, RecordPatch{Title: Ptr("renamed")}).MovedFrom == nil, "a rename is no move")
	_, err = second.Update(free.ID, RecordPatch{ProjectID: Ptr(int64(999))})
	wantKind(t, err, ErrorNotFound)
	// The history says where it came from, who moved it and when. The record keeps the time
	// its content last changed: moved records do not stand above a project's latest work.
	before := must(second.Record(free.ID))(t).UpdatedAt
	time.Sleep(20 * time.Millisecond)
	again := update(t, second, free.ID, RecordPatch{ProjectID: &from.ID})
	expect(t, again.MovedFrom != nil && *again.MovedFrom == to.ID && again.Record.UpdatedAt.Equal(before), "the move changed the record's time")
	var moves []RecordVersion
	for _, version := range must(second.Versions(free.ID, LimitVersionKeep))(t) {
		if version.ProjectID != nil {
			moves = append(moves, version)
		}
	}
	if len(moves) == 0 {
		t.Fatal("the move left no version")
	}
	expect(t, *moves[0].ProjectID == to.ID && moves[0].Actor == "claude-code/9f2", "%+v", moves[0])
	expect(t, moves[0].ChangedAt.After(before), "the version has the record's old time")
	next := update(t, second, free.ID, RecordPatch{ProjectID: &to.ID})
	expect(t, next.Record.Rev == again.Record.Rev+1, "a move is a revision")
	// Moved and changed in one go is a change like any other.
	both := update(t, second, free.ID, RecordPatch{Tags: Ptr([]string{"moved"}), ProjectID: &from.ID})
	expect(t, both.Record.UpdatedAt.After(before), "a change together with a move kept the old time")
	update(t, second, free.ID, RecordPatch{ProjectID: &to.ID})
	found := false
	for _, version := range must(second.Versions(free.ID, LimitVersionKeep))(t) {
		if version.ProjectID != nil && *version.ProjectID == from.ID {
			found = true
		}
	}
	expect(t, found, "no version says the record was in the first project")

	// An archived project takes nothing, and the rest of the patch is not written either.
	must(first.UpdateProject(from.ID, ProjectPatch{Status: Ptr(ProjectArchived)}))(t)
	_, err = second.Update(free.ID, RecordPatch{Title: Ptr("again"), ProjectID: &from.ID})
	message = wantKind(t, err, ErrorConflict)
	expect(t, strings.Contains(message, "is archived"), "%s", message)
	expect(t, message == fmt.Sprintf("Project #%d is archived, so nothing is moved into it. Unarchive it first.", from.ID), "%s", message)
	kept := must(second.Record(free.ID))(t)
	expect(t, kept.ProjectID == to.ID && kept.Title == "renamed", "the refused patch was written in part")
}

func TestClaim_CreatingAsDoingClaimsForTheCreator(t *testing.T) {
	store := memoryStore(t, "codex/1")
	p := makeProject(t, store, "")
	r := add(t, store, p, "straight to work", RecordDraft{Status: StatusDoing})
	expect(t, r.Assignee != nil && *r.Assignee == "codex/1", "assignee %v", r.Assignee)
	expect(t, r.ClaimedAt != nil && r.ClaimedAt.Equal(r.CreatedAt), "claimed at %v", r.ClaimedAt)
	done := add(t, store, p, "done already", RecordDraft{Status: StatusDone})
	expect(t, done.Assignee == nil && done.ClaimedAt == nil, "a record created as done is held")
}

func TestClaim_StaleClaimsStillConflictAndShowTheirAge(t *testing.T) {
	dir := newTempDir(t)
	first := dir.store("a")
	second := dir.store("b")
	p := makeProject(t, first, "")
	r := add(t, first, p, "old", RecordDraft{Status: StatusDoing})
	runSQL(t, first, "UPDATE records SET claimed_at = claimed_at - 7200000")
	_, err := second.Update(r.ID, RecordPatch{Status: Ptr(StatusDoing)})
	message := wantKind(t, err, ErrorConflict)
	expect(t, strings.Contains(message, "2h"), "%s", message)
	expect(t, message == fmt.Sprintf("#%d is in progress by a, claimed 2h ago. Pick other work, or take it over if that session is gone.", r.ID), "%s", message)
}

// The clock is the store's own, so the age in a refusal can be pinned to the day.
func TestClaim_TheAgeOfAClaimIsReadFromTheStoresClock(t *testing.T) {
	dir := newTempDir(t)
	now := time.Date(2026, time.November, 24, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	first := openStore(t, dir.file(), Options{Agent: "codex/a1f", Now: clock})
	second := openStore(t, dir.file(), Options{Agent: "claude-code/9f2", Now: clock})
	p := makeProject(t, first, "")
	r := add(t, first, p, "long running", RecordDraft{Status: StatusDoing})
	expect(t, r.CreatedAt.Equal(now) && r.ClaimedAt.Equal(now), "the store did not use its clock: %v", r.CreatedAt)
	local := time.Local
	t.Cleanup(func() { time.Local = local })
	time.Local = time.UTC
	for _, c := range []struct {
		later time.Duration
		want  string
	}{
		{0, "claimed just now"}, {5 * time.Minute, "claimed 5m ago"}, {26 * time.Hour, "claimed 1d ago"},
		{15 * 24 * time.Hour, "claimed 2w ago"}, {70 * 24 * time.Hour, "claimed on 2026-11-24"},
	} {
		now = time.Date(2026, time.November, 24, 12, 0, 0, 0, time.UTC).Add(c.later)
		_, err := second.Update(r.ID, RecordPatch{Status: Ptr(StatusDone)})
		message := wantKind(t, err, ErrorConflict)
		expect(t, strings.Contains(message, "codex/a1f, "+c.want+"."), "after %v: %s", c.later, message)
	}
	// An unlabelled store holds a claim like any other, and is not taken for "nobody".
	nameless := openStore(t, dir.file(), Options{Now: clock})
	held := add(t, nameless, p, "held by a store without a label", RecordDraft{Status: StatusDoing})
	expect(t, held.Assignee != nil && *held.Assignee == "", "assignee %v", held.Assignee)
	_, err := second.Update(held.ID, RecordPatch{Status: Ptr(StatusDoing)})
	wantKind(t, err, ErrorConflict)
	expect(t, !update(t, nameless, held.ID, RecordPatch{Status: Ptr(StatusDoing)}).Changed, "the holder claimed its own record again")
}
