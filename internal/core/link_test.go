package core

import (
	"fmt"
	"strings"
	"testing"
)

// Tests/TroyCoreTests/LinkTests.swift

func linkSetup(t *testing.T) (*Store, Project, []Record) {
	t.Helper()
	store := memoryStore(t, "a")
	p := makeProject(t, store, "")
	var records []Record
	for index := 1; index <= 4; index++ {
		records = append(records, add(t, store, p, fmt.Sprintf("record %d", index)))
	}
	return store, p, records
}

func TestLink_SymmetricLinksAreStoredOnceWithTheSmallerIdFirst(t *testing.T) {
	store, _, r := linkSetup(t)
	forward := link(t, store, r[3].ID, r[1].ID, RelatesTo, "same topic")
	expect(t, forward.SourceID == r[1].ID && forward.TargetID == r[3].ID, "stored as %d -> %d", forward.SourceID, forward.TargetID)
	reverse := link(t, store, r[1].ID, r[3].ID, RelatesTo)
	expect(t, reverse.ID == forward.ID, "a second link was made")
	expect(t, reverse.Note == "same topic", "the note was lost: %q", reverse.Note)
	conflicting := link(t, store, r[2].ID, r[0].ID, ConflictsWith)
	expect(t, conflicting.SourceID == r[0].ID, "source %d", conflicting.SourceID)
	expect(t, countSQL(t, store, "SELECT count(*) FROM links") == 2, "two links")
	// Seen from both ends.
	fromLower := must(store.Links(r[1].ID))(t)
	expect(t, len(fromLower) == 1 && fromLower[0].Other.ID == r[3].ID, "from the lower id: %+v", fromLower)
	fromHigher := must(store.Links(r[3].ID))(t)
	if len(fromHigher) != 1 {
		t.Fatalf("%d links", len(fromHigher))
	}
	other := fromHigher[0]
	expect(t, other.Other.ID == r[1].ID && other.Phrase() == "relates to" && !other.IsOutgoing, "%+v", other)
	// Unlinking works from either side.
	expect(t, must(store.Unlink(r[3].ID, r[1].ID, RelatesTo))(t), "unlink from the other side")
	expect(t, !must(store.Unlink(r[1].ID, r[3].ID, RelatesTo))(t), "nothing left to unlink")
}

func TestLink_DirectedLinksAreIdempotentAndKeepTheirDirection(t *testing.T) {
	store, _, r := linkSetup(t)
	signals := store.SignalsPosted()
	a := link(t, store, r[0].ID, r[1].ID, DependsOn)
	expect(t, store.SignalsPosted() == signals+1, "one signal for the link")
	b := link(t, store, r[0].ID, r[1].ID, DependsOn)
	expect(t, a.ID == b.ID, "linked twice")
	expect(t, store.SignalsPosted() == signals+1, "a repeat signalled a change")
	reverse := link(t, store, r[1].ID, r[0].ID, PartOf)
	expect(t, reverse.SourceID == r[1].ID, "a directed link was turned round")
	// A different relation between the same pair is a different link.
	expect(t, link(t, store, r[0].ID, r[1].ID, DerivedFrom).ID != a.ID, "another relation, the same link")
	expect(t, countSQL(t, store, "SELECT count(*) FROM links") == 3, "three links")
	out := must(store.Links(r[0].ID))(t)
	if len(out) != 3 {
		t.Fatalf("%d links", len(out))
	}
	expect(t, out[0].IsOutgoing && out[1].IsOutgoing && !out[2].IsOutgoing, "outgoing first")
	expect(t, out[0].Phrase() == "depends on" && out[1].Phrase() == "derived from", "phrases %q %q", out[0].Phrase(), out[1].Phrase())
	expect(t, out[2].Phrase() == "contains", "the incoming link reads %q", out[2].Phrase())
	expect(t, a.CreatedBy == "a" && !a.CreatedAt.IsZero() && a.Relation == DependsOn, "%+v", a)
}

func TestLink_NoteIsUpdatedOnlyByANonEmptyDifferentNote(t *testing.T) {
	store, _, r := linkSetup(t)
	first := link(t, store, r[0].ID, r[1].ID, DerivedFrom, "because")
	expect(t, first.Note == "because", "note %q", first.Note)
	expect(t, link(t, store, r[0].ID, r[1].ID, DerivedFrom).Note == "because", "an empty note erased the note")
	expect(t, link(t, store, r[0].ID, r[1].ID, DerivedFrom, "since").Note == "since", "the new note")
	links := must(store.Links(r[0].ID))(t)
	expect(t, len(links) == 1 && links[0].Link.Note == "since", "the stored note")
	// Notes are trimmed.
	expect(t, link(t, store, r[0].ID, r[1].ID, DerivedFrom, "  since \n").ID == first.ID && store.SignalsPosted() > 0, "a note with spaces round it")
	_, err := store.Link(r[0].ID, r[2].ID, RelatesTo, strings.Repeat("n", 241))
	expect(t, wantKind(t, err, ErrorInvalid) == "Link note is 241 characters long; the limit is 240.", "%v", err)
}

func TestLink_InvalidLinks(t *testing.T) {
	store, _, r := linkSetup(t)
	_, err := store.Link(r[0].ID, r[0].ID, RelatesTo, "")
	expect(t, wantKind(t, err, ErrorInvalid) == fmt.Sprintf("A record cannot be linked to itself (#%d).", r[0].ID), "%v", err)
	_, err = store.Link(r[0].ID, 999, RelatesTo, "")
	expect(t, wantKind(t, err, ErrorNotFound) == "No record #999.", "%v", err)
	_, err = store.Link(999, r[0].ID, PartOf, "")
	wantKind(t, err, ErrorNotFound)
	expect(t, wantKind(t, store.DeleteLink(999), ErrorNotFound) == "No link #999.", "delete a missing link")
	_, err = store.Link(r[0].ID, r[1].ID, "blocks", "")
	wantKind(t, err, ErrorInvalid)
	_, err = store.Links(999)
	wantKind(t, err, ErrorNotFound)
	expect(t, countSQL(t, store, "SELECT count(*) FROM links") == 0, "a link was made")
}

func TestLink_DirectedCyclesAreRefusedWithTheChain(t *testing.T) {
	for _, relation := range []Relation{PartOf, DependsOn, DerivedFrom, Supersedes} {
		t.Run(string(relation), func(t *testing.T) {
			store, _, r := linkSetup(t)
			link(t, store, r[0].ID, r[1].ID, relation)
			link(t, store, r[1].ID, r[2].ID, relation)
			link(t, store, r[2].ID, r[3].ID, relation)
			_, err := store.Link(r[3].ID, r[0].ID, relation, "")
			message := wantKind(t, err, ErrorConflict)
			for _, record := range r {
				expect(t, strings.Contains(message, fmt.Sprintf("#%d", record.ID)), "#%d is not named: %s", record.ID, message)
			}
			expect(t, strings.Contains(message, "cycle"), "%s", message)
			phrase := relation.ForwardPhrase()
			want := fmt.Sprintf("Linking #4 %s #1 would close a cycle: #1 %s #2 %s #3 %s #4 %s #1. Remove one of those links first, or link the other way round.",
				phrase, phrase, phrase, phrase, phrase)
			expect(t, message == want, "%s", message)
			expect(t, countSQL(t, store, "SELECT count(*) FROM links") == 3, "a link was made")
			// A two-record loop too.
			_, err = store.Link(r[1].ID, r[0].ID, relation, "")
			wantKind(t, err, ErrorConflict)
			// The same loop in another relation is fine, and so is a shortcut that closes no loop.
			expect(t, link(t, store, r[3].ID, r[0].ID, RelatesTo).Relation == RelatesTo, "a symmetric link along the chain")
			expect(t, link(t, store, r[0].ID, r[3].ID, relation).Relation == relation, "a shortcut")
		})
	}
}

func TestLink_SeveralParentsAndCrossProjectLinksAreAllowed(t *testing.T) {
	store := memoryStore(t, "a")
	p := makeProject(t, store, "p")
	q := makeProject(t, store, "q")
	child := add(t, store, p, "child")
	parentOne := add(t, store, p, "parent one")
	parentTwo := add(t, store, q, "parent two in another project")
	link(t, store, child.ID, parentOne.ID, PartOf)
	link(t, store, child.ID, parentTwo.ID, PartOf)
	links := must(store.Links(child.ID))(t)
	expect(t, len(links) == 2, "%d links", len(links))
	var others []int64
	for _, linked := range links {
		expect(t, linked.IsOutgoing, "an incoming link")
		others = append(others, linked.Other.ID)
	}
	expect(t, sameIDSet(others, []int64{parentOne.ID, parentTwo.ID}), "the parents: %v", others)
	// Diamond shapes are not cycles.
	top := add(t, store, q, "top")
	link(t, store, parentOne.ID, top.ID, PartOf)
	link(t, store, parentTwo.ID, top.ID, PartOf)
	expect(t, len(must(store.Links(top.ID))(t)) == 2, "the diamond")
}

func TestLink_LinksDisappearWithTheirRecordAndOnUnlink(t *testing.T) {
	store, _, r := linkSetup(t)
	made := link(t, store, r[0].ID, r[1].ID, DependsOn)
	link(t, store, r[2].ID, r[1].ID, PartOf)
	expect(t, len(must(store.Links(r[1].ID))(t)) == 2, "two links")
	check(t, store.Delete(r[0].ID))
	expect(t, len(must(store.Links(r[1].ID))(t)) == 1, "one link after deleting a record")
	expect(t, countSQL(t, store, fmt.Sprintf("SELECT count(*) FROM links WHERE id = %d", made.ID)) == 0, "the link stayed")
	remaining := must(store.Links(r[1].ID))(t)
	check(t, store.DeleteLink(remaining[0].Link.ID))
	expect(t, len(must(store.Links(r[1].ID))(t)) == 0, "no link after deleting it")
	expect(t, !must(store.Unlink(r[2].ID, r[1].ID, PartOf))(t), "nothing to unlink")
}

func TestLink_LinkCountAndOrdering(t *testing.T) {
	store, _, r := linkSetup(t)
	link(t, store, r[0].ID, r[1].ID, RelatesTo)
	link(t, store, r[0].ID, r[2].ID, DependsOn)
	link(t, store, r[0].ID, r[3].ID, PartOf)
	link(t, store, r[1].ID, r[0].ID, DerivedFrom)
	links := must(store.Links(r[0].ID))(t)
	// Outgoing first, then relation order part_of, depends_on, relates_to; incoming last.
	var relations []string
	for _, linked := range links {
		relations = append(relations, string(linked.Link.Relation))
	}
	expect(t, sameStrings(relations, []string{"part_of", "depends_on", "relates_to", "derived_from"}), "%v", relations)
	expect(t, must(store.Record(r[0].ID))(t).LinkCount == 4, "link count of the hub")
	expect(t, must(store.Record(r[3].ID))(t).LinkCount == 1, "link count of a leaf")
}
