package core

import (
	"fmt"
	"strings"
	"testing"
)

// Tests/TroyCoreTests/SearchTests.swift

// searchRig is two stores on one file: one with the trigram index, one that only uses LIKE.
type searchRig struct {
	t       *testing.T
	indexed *Store
	plain   *Store
	project Project
	other   Project
}

func newSearchRig(t *testing.T) *searchRig {
	t.Helper()
	dir := newTempDir(t)
	rig := &searchRig{t: t}
	rig.indexed = dir.store("a/1")
	rig.plain = dir.plainStore("a/1")
	rig.project = makeProject(t, rig.indexed, "main")
	rig.other = makeProject(t, rig.indexed, "other")
	return rig
}

func (rig *searchRig) add(title string, more ...RecordDraft) int64 {
	rig.t.Helper()
	draft := RecordDraft{Kind: KindNote}
	if len(more) > 0 {
		draft = more[0]
		if draft.Kind == "" {
			draft.Kind = KindNote
		}
	}
	return add(rig.t, rig.indexed, rig.project, title, draft).ID
}

// ids returns the ids the indexed store finds, after checking that the plain store finds the same set.
func (rig *searchRig) ids(text string, change ...func(*SearchQuery)) []int64 {
	rig.t.Helper()
	query := SearchQuery{Text: text, Limit: 50}
	for _, apply := range change {
		apply(&query)
	}
	withIndex := hitIDs(must(rig.indexed.Search(query))(rig.t))
	withoutIndex := hitIDs(must(rig.plain.Search(query))(rig.t))
	if !sameIDSet(withIndex, withoutIndex) {
		rig.t.Errorf("index and LIKE disagree for %q: %v and %v", text, withIndex, withoutIndex)
	}
	return withIndex
}

func (rig *searchRig) want(text string, ids ...int64) {
	rig.t.Helper()
	if got := rig.ids(text); !sameIDs(got, ids) {
		rig.t.Errorf("search %q found %v, want %v", text, got, ids)
	}
}

func TestSearch_IndexAvailabilityFollowsTheInitializer(t *testing.T) {
	rig := newSearchRig(t)
	expect(t, rig.indexed.FTSAvailable(), "the indexed store has no index")
	expect(t, !rig.plain.FTSAvailable(), "the plain store has an index")
}

func TestSearch_KoreanTermsOfTwoAndThreeOrMoreCharacters(t *testing.T) {
	rig := newSearchRig(t)
	a := rig.add("토큰별 호출 제한", RecordDraft{Body: "API 호출 제한 정책을 정한다"})
	b := rig.add("배포 절차", RecordDraft{Body: "스테이징에서 먼저 확인한다"})
	rig.want("제한", a)  // two characters: LIKE path
	rig.want("정책을", a) // three characters: index path
	rig.want("호출", a)
	rig.want("스테이징", b)
	rig.want("없는말")
	rig.want("제한 정책을", a) // short and long term together
}

func TestSearch_ATermInsideACamelCaseIdentifier(t *testing.T) {
	rig := newSearchRig(t)
	a := rig.add("Auth", RecordDraft{Body: "func fetchUserProfile() async throws"})
	rig.add("Other", RecordDraft{Body: "nothing here"})
	rig.want("UserProf", a)
	rig.want("userprofile", a)
	rig.want("FETCH", a)
	rig.want("Profile", a)
}

func TestSearch_TagsAreSearched(t *testing.T) {
	rig := newSearchRig(t)
	a := rig.add("Plain title", RecordDraft{Body: "plain body", Tags: []string{"backend", "삭제"}})
	rig.add("Other", RecordDraft{Tags: []string{"frontend"}})
	rig.want("backend", a)
	rig.want("삭제", a)
	rig.want("BACK", a)
}

func TestSearch_EveryTermMustOccurInTitleTagsOrBody(t *testing.T) {
	rig := newSearchRig(t)
	a := rig.add("Rate limit per token", RecordDraft{Body: "uses a sliding window", Tags: []string{"api"}})
	rig.add("Rate card", RecordDraft{Body: "pricing"})
	rig.add("Sliding doors", RecordDraft{Body: "film notes"})
	rig.want("rate sliding", a)
	rig.want("rate sliding api", a)
	rig.want("rate sliding missing")
	rig.want("  rate\tLIMIT  ", a)
	expect(t, len(rig.ids("rate")) == 2, "rate: %v", rig.ids("rate"))
}

func TestSearch_WildcardAndQuoteCharactersAreLiteral(t *testing.T) {
	rig := newSearchRig(t)
	percent := rig.add("Discount", RecordDraft{Body: "gives 100% off"})
	rig.add("Discount plain", RecordDraft{Body: "gives 100 off"})
	underscore := rig.add("Naming", RecordDraft{Body: "use snake_case here"})
	rig.add("Naming two", RecordDraft{Body: "use snakeXcase here"})
	quote := rig.add("Quotes", RecordDraft{Body: "she said \"hello there\" loudly"})
	apostrophe := rig.add("Apostrophe", RecordDraft{Body: "it's the user's choice"})
	backslash := rig.add("Paths", RecordDraft{Body: "C:\\temp\\file"})
	rig.add("Tag only", RecordDraft{Tags: []string{"x"}})

	rig.want("100%", percent)
	rig.want("%", percent)
	rig.want("_", underscore)
	rig.want("snake_case", underscore)
	rig.want("snake_", underscore)
	rig.want("\"", quote)
	rig.want("\"hello", quote)
	rig.want("\"hello there\"", quote) // two terms, each carrying its own quote
	rig.want("said \"hello", quote)
	rig.want("it's", apostrophe)
	rig.want("'", apostrophe)
	rig.want("user's choice", apostrophe)
	rig.want("\\", backslash)
	rig.want("temp\\file", backslash)
	rig.want("\"\"\"")
	rig.want("a*")
	rig.want("title:x")
	rig.want("NEAR(a b)")
	rig.want("x OR y")
}

func TestSearch_UserTextNeverReachesTheSQL(t *testing.T) {
	rig := newSearchRig(t)
	a := rig.add("Keep me", RecordDraft{Body: "important"})
	rig.want("'; DROP TABLE records; --")
	rig.want("\") OR 1=1 --")
	rig.want("x' OR '1'='1")
	rig.want("important", a)
	expect(t, countSQL(t, rig.indexed, "SELECT count(*) FROM records") == 1, "the record is gone")
	_, err := rig.indexed.Search(SearchQuery{Text: "   "})
	expect(t, wantKind(t, err, ErrorInvalid) == "Search text is empty.", "%v", err)
	_, err = rig.indexed.Search(SearchQuery{Text: "a\x00b"})
	expect(t, wantKind(t, err, ErrorInvalid) == "Search text must not contain the character U+0000.", "%v", err)
	_, err = rig.indexed.Search(SearchQuery{Text: strings.Repeat("x", 301)})
	expect(t, wantKind(t, err, ErrorInvalid) == "Search text is 301 characters long; the limit is 300.", "%v", err)
	_, err = rig.plain.Search(SearchQuery{Text: ""})
	wantKind(t, err, ErrorInvalid)
	// More than eight terms: only the first eight count.
	expect(t, len(rig.ids("important a b c d e f g h i j")) == 0, "the terms after the eighth were ignored and the rest matched")
	rig.want("important t n a p r m i zzz", a) // the ninth term is not looked for
}

func TestSearch_Filters(t *testing.T) {
	rig := newSearchRig(t)
	task := rig.add("Shared words here", RecordDraft{Kind: KindTask, Status: StatusOpen, Tags: []string{"alpha"}})
	decision := rig.add("Shared words here", RecordDraft{Kind: KindDecision, Status: StatusDone, Tags: []string{"beta", "Alpha"}})
	doing := rig.add("Shared words here", RecordDraft{Kind: KindTask, Status: StatusDoing})
	elsewhere := add(t, rig.indexed, rig.other, "Shared words here").ID
	in := func(project Project) func(*SearchQuery) {
		return func(query *SearchQuery) { query.ProjectID = &project.ID }
	}
	kinds := func(kinds ...RecordKind) func(*SearchQuery) {
		return func(query *SearchQuery) { query.Kinds = kinds }
	}
	statuses := func(statuses ...RecordStatus) func(*SearchQuery) {
		return func(query *SearchQuery) { query.Statuses = statuses }
	}
	tag := func(tag string) func(*SearchQuery) { return func(query *SearchQuery) { query.Tag = tag } }
	main := in(rig.project)

	expect(t, sameIDSet(rig.ids("shared words"), []int64{task, decision, doing, elsewhere}), "every project")
	expect(t, sameIDSet(rig.ids("shared words", main), []int64{task, decision, doing}), "one project")
	expect(t, sameIDs(rig.ids("shared words", in(rig.other)), []int64{elsewhere}), "the other project")
	expect(t, sameIDSet(rig.ids("shared", main, kinds(KindTask)), []int64{task, doing}), "tasks")
	expect(t, sameIDs(rig.ids("shared", main, kinds(KindDecision)), []int64{decision}), "decisions")
	expect(t, sameIDSet(rig.ids("shared", main, statuses(StatusOpen, StatusDoing)), []int64{task, doing}), "open and doing")
	expect(t, sameIDSet(rig.ids("shared", main, tag("alpha")), []int64{task, decision}), "a tag, without case")
	expect(t, len(rig.ids("shared", main, kinds(KindTask), statuses(StatusDoing), tag("alpha"))) == 0, "all three filters")
	expect(t, sameIDs(rig.ids("shared", main, tag("beta")), []int64{decision}), "another tag")
}

func TestSearch_LimitIsHonoredAndClamped(t *testing.T) {
	rig := newSearchRig(t)
	for index := 0; index < 30; index++ {
		rig.add(fmt.Sprintf("Match number %d", index))
	}
	for name, store := range map[string]*Store{"indexed": rig.indexed, "plain": rig.plain} {
		expect(t, len(must(store.Search(SearchQuery{Text: "match", Limit: 5}))(t)) == 5, "%s: a limit of 5", name)
		expect(t, len(must(store.Search(SearchQuery{Text: "match", Limit: 1000}))(t)) == 30, "%s: a limit above the ceiling", name)
		// The Swift test asks for a limit of 0 and gets one hit. Here 0 stands for the default
		// of 20 (Swift's default argument), and a negative limit is what is raised to one.
		expect(t, len(must(store.Search(SearchQuery{Text: "match", Limit: -1}))(t)) == 1, "%s: a negative limit", name)
		expect(t, len(must(store.Search(SearchQuery{Text: "match", Limit: 0}))(t)) == DefaultSearchLimit, "%s: the default limit", name)
	}
	expect(t, len(must(rig.indexed.Search(SearchQuery{Text: "match"}))(t)) == 20, "the default limit")
	for index := 0; index < 90; index++ {
		rig.add(fmt.Sprintf("Match number %d", 100+index))
	}
	expect(t, len(must(rig.indexed.Search(SearchQuery{Text: "match", Limit: 1000}))(t)) == LimitSearchLimit, "the ceiling")
}

func TestSearch_RankingPrefersTitleMatches(t *testing.T) {
	rig := newSearchRig(t)
	bodyOnly := rig.add("Weekly notes", RecordDraft{Body: strings.Repeat("scheduler ", 6)})
	inTitle := rig.add("Scheduler design", RecordDraft{Body: "details follow"})
	for name, store := range map[string]*Store{"indexed": rig.indexed, "plain": rig.plain} {
		hits := must(store.Search(SearchQuery{Text: "scheduler"}))(t)
		expect(t, len(hits) == 2 && hits[0].Record.ID == inTitle, "%s: the title match is not first", name)
	}
	// Without a title match, the newest comes first on the LIKE path.
	runSQL(t, rig.indexed, "UPDATE records SET updated_at = id * 1000")
	expect(t, sameIDs(hitIDs(must(rig.plain.Search(SearchQuery{Text: "scheduler design"}))(t)), []int64{inTitle}), "two terms")
	expect(t, sameIDs(hitIDs(must(rig.plain.Search(SearchQuery{Text: "details"}))(t)), []int64{inTitle}), "a body term")
	expect(t, bodyOnly != inTitle, "two records")
	newest := rig.add("Another weekly", RecordDraft{Body: "the scheduler again"})
	runSQL(t, rig.indexed, "UPDATE records SET updated_at = id * 1000")
	expect(t, sameIDs(hitIDs(must(rig.plain.Search(SearchQuery{Text: "scheduler"}))(t)), []int64{inTitle, newest, bodyOnly}), "title first, then newest")
}

func TestSearch_SnippetsAreAroundTheFirstTerm(t *testing.T) {
	rig := newSearchRig(t)
	filler := strings.Repeat("lorem ipsum dolor sit amet ", 30)
	id := rig.add("Long", RecordDraft{Body: filler + "NEEDLE appears here\n\nand   continues " + filler})
	short := rig.add("Short", RecordDraft{Body: "tiny body"})
	titleOnly := rig.add("Needle title", RecordDraft{Body: filler})
	for name, store := range map[string]*Store{"indexed": rig.indexed, "plain": rig.plain} {
		hits := must(store.Search(SearchQuery{Text: "needle"}))(t)
		found := map[int64]SearchHit{}
		for _, hit := range hits {
			found[hit.Record.ID] = hit
		}
		hit, ok := found[id]
		if !ok {
			t.Fatalf("%s: the long record is not found", name)
		}
		expect(t, strings.Contains(hit.Snippet, "NEEDLE appears here and continues"), "%s: snippet %q", name, hit.Snippet)
		expect(t, strings.HasPrefix(hit.Snippet, "…") && strings.HasSuffix(hit.Snippet, "…"), "%s: snippet %q", name, hit.Snippet)
		expect(t, characterCount(hit.Snippet) <= LimitSnippetChars+4, "%s: a snippet of %d characters", name, characterCount(hit.Snippet))
		title, ok := found[titleOnly]
		if !ok {
			t.Fatalf("%s: the title match is not found", name)
		}
		expect(t, strings.HasPrefix(title.Snippet, "lorem ipsum"), "%s: snippet %q", name, title.Snippet)
		expect(t, !strings.HasPrefix(title.Snippet, "…") && strings.HasSuffix(title.Snippet, "…"), "%s: snippet %q", name, title.Snippet)
		_, ok = found[short]
		expect(t, !ok, "%s: the short record matched", name)
	}
	tiny := must(rig.plain.Search(SearchQuery{Text: "tiny"}))(t)
	expect(t, len(tiny) == 1 && tiny[0].Snippet == "tiny body" && tiny[0].Record.ID == short, "%+v", tiny)
}

func TestSearch_SearchSeesChangesAndDeletes(t *testing.T) {
	rig := newSearchRig(t)
	id := rig.add("Original wording", RecordDraft{Body: "alpha beta"})
	rig.want("wording", id)
	update(t, rig.indexed, id, RecordPatch{Title: Ptr("Changed phrase"), Body: Ptr("gamma")})
	rig.want("wording")
	rig.want("phrase gamma", id)
	update(t, rig.plain, id, RecordPatch{Append: Ptr("delta")})
	rig.want("delta", id)
	check(t, rig.indexed.Delete(id))
	rig.want("phrase")
	runSQL(t, rig.indexed, "INSERT INTO records_fts(records_fts) VALUES('integrity-check')")
}

// When the index cannot answer, the LIKE path still can.
func TestSearch_ADamagedIndexFallsBackToLIKE(t *testing.T) {
	dir := newTempDir(t)
	store := dir.store("a/1")
	p := makeProject(t, store, "")
	id := add(t, store, p, "Scheduler design", RecordDraft{Body: "details follow"}).ID
	// The index is gone behind the store's back, and the store still believes in it.
	runSQL(t, store, "DROP TABLE records_fts")
	expect(t, store.FTSAvailable(), "the store noticed")
	expect(t, sameIDs(hitIDs(must(store.Search(SearchQuery{Text: "scheduler"}))(t)), []int64{id}), "the search failed with the index")
}
