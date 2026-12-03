package core

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/sjk0503/troy/internal/sqlitedb"
)

// Tests/TroyCoreTests/ReviewFindingsTests.swift (ReviewFindingsTests, AdvisoryNoiseTests and
// AppReviewFindingsCoreTests). One test per defect found in review, each reproducing the
// reported scenario.

func TestReviewFindings_ReleasingAnotherAgentsClaimNeedsTakeoverToo(t *testing.T) {
	dir := newTempDir(t)
	first := dir.store("claude-code/a3f")
	second := dir.store("codex/7c1")
	project := must(first.CreateProject("Claims", "", nil))(t)
	task := must(first.Create(RecordDraft{ProjectID: project.ID, Kind: KindTask, Title: "Held", Status: StatusDoing}))(t).Record

	// open-then-doing must not be a way round the claim.
	for _, status := range []RecordStatus{StatusOpen, StatusDone, StatusDropped, StatusDoing} {
		_, err := second.Update(task.ID, RecordPatch{Status: Ptr(status)})
		message := wantKind(t, err, ErrorConflict)
		expect(t, strings.Contains(message, "claude-code/a3f"), "status %s was not refused with the holder's name: %s", status, message)
	}
	expect(t, *must(first.Record(task.ID))(t).Assignee == "claude-code/a3f", "the claim changed hands")

	// Other fields stay editable: a note on someone's task is not a claim.
	expect(t, update(t, second, task.ID, RecordPatch{Append: Ptr("Seen by codex.")}).Changed, "appending to a held task")
	// The holder itself, and an explicit takeover, go through.
	expect(t, update(t, second, task.ID, RecordPatch{Status: Ptr(StatusDone), Takeover: true}).Record.Status == StatusDone, "the takeover")
	expect(t, must(second.Record(task.ID))(t).Assignee == nil, "a finished task is still held")
}

func TestReviewFindings_ATakeoverLeavesThePreviousHolderInTheHistory(t *testing.T) {
	dir := newTempDir(t)
	first := dir.store("claude-code/a3f")
	second := dir.store("codex/7c1")
	project := must(first.CreateProject("History", "", nil))(t)
	task := must(first.Create(RecordDraft{ProjectID: project.ID, Kind: KindTask, Title: "Passed on"}))(t).Record
	update(t, first, task.ID, RecordPatch{Status: Ptr(StatusDoing)})
	update(t, second, task.ID, RecordPatch{Status: Ptr(StatusDoing), Takeover: true})

	record := must(first.Record(task.ID))(t)
	versions := must(first.Versions(task.ID, LimitVersionKeep))(t)
	expect(t, record.Rev == 3, "rev %d", record.Rev)
	if len(versions) != 2 || versions[0].Rev != 2 || versions[1].Rev != 1 {
		t.Fatalf("versions %+v", versions)
	}
	expect(t, versions[0].Assignee != nil && *versions[0].Assignee == "claude-code/a3f", "the previous holder: %v", versions[0].Assignee)
	expect(t, versions[0].Actor == "codex/7c1", "actor %q", versions[0].Actor)
	expect(t, versions[0].Status == nil, "the takeover changed the status")
	expect(t, versions[1].Status != nil && *versions[1].Status == StatusOpen, "the claim's version: %+v", versions[1])
}

func TestReviewFindings_TagsThatWouldNeedEscapingAreRefused(t *testing.T) {
	store := memoryStore(t, "tester/1")
	project := must(store.CreateProject("Tags", "", nil))(t)
	for _, tag := range []string{"a\"b", "back\\slash", "tab\there", "bell\x07", "del\x7f"} {
		_, err := store.Create(RecordDraft{ProjectID: project.ID, Kind: KindNote, Title: "memo", Tags: []string{tag}})
		message := wantKind(t, err, ErrorInvalid)
		expect(t, strings.HasSuffix(message, "contains a quote, a backslash or a control character. Use plain words."), "tag %q: %s", tag, message)
	}
	// Slashes, dots, spaces inside and Korean are ordinary tag characters, and both search paths find them.
	tags := []string{"ui/ux", "v1.2", "고객 인터뷰", "R&D", "<draft>"}
	saved := must(store.Create(RecordDraft{ProjectID: project.ID, Kind: KindNote, Title: "memo", Tags: tags}))(t).Record
	plain := openStore(t, ":memory:", Options{Agent: "tester/1", NoSearchIndex: true})
	twin := must(plain.CreateProject("Tags", "", nil))(t)
	copied := must(plain.Create(RecordDraft{ProjectID: twin.ID, Kind: KindNote, Title: "memo", Tags: tags}))(t).Record
	for _, term := range []string{"ui/ux", "v1.2", "고객 인터뷰", "인터뷰", "ux", "R&D", "<draft>"} {
		expect(t, sameIDs(hitIDs(must(store.Search(SearchQuery{Text: term}))(t)), []int64{saved.ID}), "the index path missed %s", term)
		expect(t, sameIDs(hitIDs(must(plain.Search(SearchQuery{Text: term}))(t)), []int64{copied.ID}), "the LIKE path missed %s", term)
	}
	// The tags are stored as the text that is indexed: nothing in it is escaped.
	expect(t, countSQL(t, store, `SELECT count(*) FROM records WHERE tags = '["ui/ux","v1.2","고객 인터뷰","R&D","<draft>"]'`) == 1, "the stored tags")
}

func TestReviewFindings_PatternCharactersBeforeACombiningMarkAreStillLiteral(t *testing.T) {
	// A combining acute accent: with the character before it, it is one character to a person.
	const acute = "\u0301"
	for name, noIndex := range map[string]bool{"with the index": false, "with LIKE only": true} {
		t.Run(name, func(t *testing.T) {
			store := openStore(t, ":memory:", Options{Agent: "tester/1", NoSearchIndex: noIndex})
			project := must(store.CreateProject("Escaping", "", nil))(t)
			create := func(title string) Record {
				return must(store.Create(RecordDraft{ProjectID: project.ID, Kind: KindNote, Title: title}))(t).Record
			}
			underscore := create("has _" + acute + " inside")
			create("has x" + acute + " inside")
			quoted := create("say t\"" + acute + "b loudly")

			expect(t, sameIDs(hitIDs(must(store.Search(SearchQuery{Text: "_" + acute}))(t)), []int64{underscore.ID}), "the underscore was a wildcard")
			expect(t, sameIDs(hitIDs(must(store.Search(SearchQuery{Text: "t\"" + acute + "b"}))(t)), []int64{quoted.ID}), "the quote ended the phrase")
			expect(t, likePattern("_"+acute) == "%\\_"+acute+"%", "%q", likePattern("_"+acute))
			expect(t, ftsPhrase("t\""+acute+"b") == "\"t\"\""+acute+"b\"", "%q", ftsPhrase("t\""+acute+"b"))
		})
	}
}

func TestReviewFindings_ARepeatedSaveStillChecksAndAddsItsLinks(t *testing.T) {
	store := memoryStore(t, "tester/1")
	project := must(store.CreateProject("Again", "", nil))(t)
	parent := must(store.Create(RecordDraft{ProjectID: project.ID, Kind: KindTask, Title: "Parent"}))(t).Record
	draft := RecordDraft{ProjectID: project.ID, Kind: KindTask, Title: "Child", Body: "same text"}
	first := must(store.Create(draft))(t)

	broken := draft
	broken.Parent = Ptr(int64(9_999))
	_, err := store.Create(broken)
	wantKind(t, err, ErrorNotFound)

	linked := draft
	linked.Parent = &parent.ID
	signals := store.SignalsPosted()
	second := must(store.Create(linked))(t)
	expect(t, second.Deduplicated, "the repeat was stored again")
	expect(t, second.Record.ID == first.Record.ID, "the repeat is another record")
	expect(t, len(second.Links) == 1 && second.Links[0].TargetID == parent.ID, "links %+v", second.Links)
	links := must(store.Links(first.Record.ID))(t)
	expect(t, len(links) == 1 && links[0].Other.ID == parent.ID, "the stored links: %+v", links)
	// The link is a change, and it is signalled; the same save once more is not.
	expect(t, store.SignalsPosted() == signals+1, "%d signals for the added link", store.SignalsPosted()-signals)
	third := must(store.Create(linked))(t)
	expect(t, third.Deduplicated && len(third.Links) == 1 && store.SignalsPosted() == signals+1, "the third save: %+v", third.Links)
}

func TestAdvisoryNoise_PathOverlapIsOnlyForWorkThatCanActuallyCollide(t *testing.T) {
	dir := newTempDir(t)
	claude := dir.store("claude-code/184")
	reader := dir.store("codex/7c1")
	project := must(claude.CreateProject("shop", "", nil))(t)
	create := func(draft RecordDraft) Record {
		draft.ProjectID = project.ID
		return must(claude.Create(draft))(t).Record
	}
	decision := create(RecordDraft{Kind: KindDecision, Title: "Split payments behind an adapter", Paths: []string{"src/payments"}})
	adapter := create(RecordDraft{Kind: KindTask, Title: "Write the Toss adapter", Paths: []string{"src/payments"}, Status: StatusDoing})
	callers := create(RecordDraft{
		Kind: KindTask, Title: "Move the callers", Paths: []string{"src/payments"},
		Links: []LinkDraft{{To: adapter.ID, Relation: DependsOn}}})
	unrelated := create(RecordDraft{Kind: KindTask, Title: "Refund screen", Paths: []string{"src/payments/refund.swift"}})
	kinds := func(id int64) []string {
		var list []string
		for _, advisory := range must(reader.Advisories(id))(t) {
			list = append(list, string(advisory.Kind))
		}
		return list
	}

	// A decision that names the folder is in nobody's way.
	expect(t, len(kinds(decision.ID)) == 0, "the decision: %v", kinds(decision.ID))
	// A task waiting on the busy one hears about it once, as a dependency.
	expect(t, sameStrings(kinds(callers.ID), []string{"unfinishedDependency"}), "the waiting task: %v", kinds(callers.ID))
	// A task with no such link still gets the overlap.
	expect(t, sameStrings(kinds(unrelated.ID), []string{"pathOverlap"}), "the unrelated task: %v", kinds(unrelated.ID))
	// Once the waiting task is started anyway, both warnings apply.
	update(t, reader, callers.ID, RecordPatch{Status: Ptr(StatusDoing)})
	expect(t, sameStrings(kinds(callers.ID), []string{"pathOverlap", "unfinishedDependency"}), "the started task: %v", kinds(callers.ID))
}

func TestAppReviewFindingsCore_ASaveThatDiffersInAnythingIsANewRecord(t *testing.T) {
	store := memoryStore(t, "app")
	project := must(store.CreateProject("Dedupe", "", nil))(t)
	draft := RecordDraft{ProjectID: project.ID, Kind: KindTask, Title: "Same", Body: "text"}
	first := must(store.Create(draft))(t)
	expect(t, must(store.Create(draft))(t).Deduplicated, "the repeat was stored again")

	tagged := draft
	tagged.Tags = []string{"urgent"}
	second := must(store.Create(tagged))(t)
	expect(t, !second.Deduplicated, "a save with a tag was taken for a repeat")
	expect(t, second.Record.ID != first.Record.ID, "the same record")
	expect(t, sameStrings(second.Record.Tags, []string{"urgent"}), "tags %v", second.Record.Tags)

	started := draft
	started.Status = StatusDoing
	third := must(store.Create(started))(t)
	expect(t, !third.Deduplicated, "a save with another status was taken for a repeat")
	expect(t, third.Record.Status == StatusDoing, "status %s", third.Record.Status)

	located := draft
	located.Paths = []string{"src"}
	expect(t, !must(store.Create(located))(t).Deduplicated, "a save with a path was taken for a repeat")
	// A status that is spelled out and one that is left to its default are the same save.
	spelled := draft
	spelled.Status = StatusOpen
	expect(t, must(store.Create(spelled))(t).Deduplicated, "open and the default differ")
}

func TestAppReviewFindingsCore_OpeningAnUpToDateFileDoesNotWaitForAWriter(t *testing.T) {
	dir := newTempDir(t)
	first := dir.store("writer/1")
	must(first.CreateProject("Busy", "", nil))(t)
	// Another connection holds the write lock, as a process in the middle of a save would.
	holder := must(sqlitedb.Open(dir.file(), true))(t)
	defer holder.Close()
	check(t, holder.Execute("BEGIN IMMEDIATE"))
	defer holder.Execute("ROLLBACK")

	started := time.Now()
	second, err := Open(dir.file(), Options{Agent: "reader/2"})
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	expect(t, time.Since(started) < 1500*time.Millisecond, "opening waited for the busy timeout: %v", time.Since(started))
	expect(t, second.FTSAvailable(), "no search index")
	expect(t, len(must(second.Projects(false))(t)) == 1, "the project is not seen")
	// Writing does wait for the lock, and gets it once the other connection lets go.
	released := make(chan struct{})
	go func() {
		time.Sleep(200 * time.Millisecond)
		holder.Execute("ROLLBACK")
		close(released)
	}()
	_, err = second.CreateProject(fmt.Sprintf("after %s", "the wait"), "", nil)
	<-released
	check(t, err)
}
