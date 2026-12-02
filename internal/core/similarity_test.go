package core

import (
	"fmt"
	"testing"
)

// Tests/TroyCoreTests/SimilarityTests.swift (SimilarRecordTests)

func TestSimilarRecord_KoreanTitlesWithDifferentParticlesAreSimilar(t *testing.T) {
	store := memoryStore(t, "a")
	p := makeProject(t, store, "")
	existing := add(t, store, p, "토큰별 호출 제한")
	unrelated := add(t, store, p, "Database migration plan", RecordDraft{Tags: []string{"db"}})
	found := must(store.Similar("토큰을 호출할 때 제한", nil, p.ID, nil, DefaultSimilarLimit))(t)
	if len(found) != 1 || found[0].Record.ID != existing.ID {
		t.Fatalf("found %+v", found)
	}
	score := found[0].Score
	expect(t, score >= LimitSimilarThreshold, "score %v", score)
	expect(t, score < LimitDuplicateThreshold, "score %v", score)
	expect(t, found[0].Record.ID != unrelated.ID, "the unrelated record")
	// 토큰별 and 토큰을 share the bigram 토큰, 호출 and 호출할 share 호출, and 제한 is in both:
	// four bigrams against six, three of them shared, 2 * 3 / 10.
	expect(t, score == 0.6, "score %v", score)
}

func TestSimilarRecord_NearIdenticalTitlesScoreAsDuplicates(t *testing.T) {
	store := memoryStore(t, "a")
	p := makeProject(t, store, "")
	first := add(t, store, p, "Add the export command")
	saved := must(store.Create(RecordDraft{ProjectID: p.ID, Kind: KindTask, Title: "Add the export command.", Body: "different body"}))(t)
	if len(saved.Similar) == 0 {
		t.Fatal("nothing similar")
	}
	hit := saved.Similar[0]
	expect(t, hit.Record.ID == first.ID, "similar to #%d", hit.Record.ID)
	expect(t, hit.Score >= LimitDuplicateThreshold, "score %v", hit.Score)
	expect(t, saved.Record.ID != first.ID, "the same record")
	// The new record is never similar to itself.
	for _, similar := range saved.Similar {
		expect(t, similar.Record.ID != saved.Record.ID, "a record is similar to itself")
	}
	// A repeat of the same save reports no similar records: the caller saw them the first time.
	again := must(store.Create(RecordDraft{ProjectID: p.ID, Kind: KindTask, Title: "Add the export command.", Body: "different body"}))(t)
	expect(t, again.Deduplicated && len(again.Similar) == 0, "%+v", again)
}

func TestSimilarRecord_UnrelatedTitlesAreNotReturnedAndOrderIsBestFirst(t *testing.T) {
	store := memoryStore(t, "a")
	p := makeProject(t, store, "")
	q := makeProject(t, store, "other")
	add(t, store, p, "Quarterly marketing budget")
	closeOne := add(t, store, p, "Retry policy for the scheduler")
	closer := add(t, store, p, "Retry policy for scheduler")
	add(t, store, q, "Retry policy for the scheduler in another project")
	found := must(store.Similar("Retry policy for scheduler", nil, p.ID, nil, DefaultSimilarLimit))(t)
	if len(found) != 2 || found[0].Record.ID != closer.ID || found[1].Record.ID != closeOne.ID {
		t.Fatalf("found %+v", found)
	}
	expect(t, found[0].Score > found[1].Score, "scores %v and %v", found[0].Score, found[1].Score)
	expect(t, found[0].Score == 1, "the same title scores %v", found[0].Score)
	expect(t, len(must(store.Similar("Zebra crossing", nil, p.ID, nil, DefaultSimilarLimit))(t)) == 0, "an unrelated title")
	expect(t, len(must(store.Similar("", nil, p.ID, nil, DefaultSimilarLimit))(t)) == 0, "an empty title")
}

func TestSimilarRecord_ExcludingAndLimit(t *testing.T) {
	store := memoryStore(t, "a")
	p := makeProject(t, store, "")
	var recordIDs []int64
	for index := 0; index < 8; index++ {
		recordIDs = append(recordIDs, add(t, store, p, fmt.Sprintf("Retry policy variant %d", index)).ID)
	}
	all := must(store.Similar("Retry policy variant", nil, p.ID, nil, 20))(t)
	expect(t, len(all) == 8, "%d similar", len(all))
	expect(t, len(must(store.Similar("Retry policy variant", nil, p.ID, nil, DefaultSimilarLimit))(t)) == 5, "the usual limit")
	without := must(store.Similar("Retry policy variant", nil, p.ID, []int64{recordIDs[0], recordIDs[1]}, 20))(t)
	expect(t, len(without) == 6, "%d similar without two", len(without))
	for _, similar := range without {
		expect(t, similar.Record.ID != recordIDs[0] && similar.Record.ID != recordIDs[1], "an excluded record")
	}
	expect(t, len(must(store.Similar("Retry policy variant", nil, p.ID, nil, 0))(t)) == 0, "a limit of none")
	// Equal scores keep the order of the scan: most recently updated first.
	runSQL(t, store, "UPDATE records SET updated_at = id * 1000")
	equal := must(store.Similar("Retry policy variant", nil, p.ID, nil, 3))(t)
	expect(t, len(equal) == 3 && equal[0].Record.ID == recordIDs[7] && equal[1].Record.ID == recordIDs[6] && equal[2].Record.ID == recordIDs[5],
		"%v", ids(equal, func(similar SimilarRecord) int64 { return similar.Record.ID }))
}

func TestSimilarRecord_TagsContributeToTheScore(t *testing.T) {
	store := memoryStore(t, "a")
	p := makeProject(t, store, "")
	tagged := add(t, store, p, "Cache invalidation", RecordDraft{Tags: []string{"performance", "backend"}})
	found := must(store.Similar("Something unrelated", []string{"performance", "backend"}, p.ID, nil, DefaultSimilarLimit))(t)
	expect(t, len(found) > 0 && found[0].Record.ID == tagged.ID, "found %+v", found)
}
