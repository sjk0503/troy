package core

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/sjk0503/troy/internal/sqlitedb"
)

// MARK: Search

func (s *Store) searchRecords(db *sqlitedb.DB, query SearchQuery, useIndex bool) ([]SearchHit, error) {
	if err := checkNoNUL(query.Text, "Search text"); err != nil {
		return nil, err
	}
	text := validText(query.Text)
	if count := characterCount(text); count > LimitSearchQuery {
		return nil, invalid(fmt.Sprintf("Search text is %d characters long; the limit is %d.", count, LimitSearchQuery))
	}
	terms := splitSearchTerms(text)
	if len(terms) == 0 {
		return nil, invalid("Search text is empty.")
	}
	limit := query.Limit
	if limit == 0 {
		limit = DefaultSearchLimit
	}
	limit = min(max(limit, 1), LimitSearchLimit)

	var clauses []string
	var args []any
	appendFilters(&clauses, &args, query.ProjectID, query.Kinds, query.Statuses, query.Tag)
	// The LIKE test is the definition of a match. The index only narrows the candidates, so both
	// paths return the same records.
	for _, term := range terms {
		pattern := likePattern(term)
		clauses = append(clauses,
			"(r.title LIKE ? ESCAPE '\\' OR r.body LIKE ? ESCAPE '\\' OR EXISTS (SELECT 1 FROM json_each(r.tags) WHERE value LIKE ? ESCAPE '\\'))")
		args = append(args, pattern, pattern, pattern)
	}

	first := terms[0]
	snippetColumns := "instr(lower(r.body), lower(?)), " +
		"substr(r.body, max(1, instr(lower(r.body), lower(?)) - 60), " + strconv.Itoa(LimitSnippetChars) + "), length(r.body)"
	snippetArgs := []any{first, first}

	var longTerms []string
	for _, term := range terms {
		if usesIndex(term) {
			longTerms = append(longTerms, term)
		}
	}
	if useIndex && len(longTerms) > 0 {
		phrases := make([]string, len(longTerms))
		for index, term := range longTerms {
			phrases[index] = ftsPhrase(term)
		}
		match := strings.Join(phrases, " AND ")
		sql := "SELECT " + summaryColumns("r") + ", " + snippetColumns + "\n" +
			"FROM records_fts JOIN records r ON r.id = records_fts.rowid\n" +
			"WHERE records_fts MATCH ? AND " + strings.Join(clauses, " AND ") + "\n" +
			"ORDER BY bm25(records_fts, 10.0, 5.0, 1.0), r.updated_at DESC, r.id DESC\n" +
			"LIMIT ?"
		values := append(append(append([]any{}, snippetArgs...), match), args...)
		values = append(values, limit)
		hits, err := sqlitedb.Collect(db, sql, values, readHit)
		if err == nil {
			return hits, nil
		}
		if !isDatabaseFailure(err) {
			return nil, err
		}
		// The index could not answer (for example a damaged index); the LIKE path still can.
	}

	titleScore := make([]string, 0, len(terms))
	titleArgs := make([]any, 0, len(terms))
	for _, term := range terms {
		titleScore = append(titleScore, "(CASE WHEN r.title LIKE ? ESCAPE '\\' THEN 1 ELSE 0 END)")
		titleArgs = append(titleArgs, likePattern(term))
	}
	sql := "SELECT " + summaryColumns("r") + ", " + snippetColumns + "\n" +
		"FROM records r\n" +
		"WHERE " + strings.Join(clauses, " AND ") + "\n" +
		"ORDER BY " + strings.Join(titleScore, " + ") + " DESC, r.updated_at DESC, r.id DESC\n" +
		"LIMIT ?"
	values := append(append(append([]any{}, snippetArgs...), args...), titleArgs...)
	values = append(values, limit)
	return sqlitedb.Collect(db, sql, values, readHit)
}

func readHit(row *sqlitedb.Row) SearchHit {
	summary := readSummary(row)
	position := int(row.Int())
	text := row.Text()
	bodyLength := int(row.Int())
	start := 1
	if position > 0 {
		start = max(1, position-60)
	}
	snippet := collapseWhitespace(text)
	if start > 1 {
		snippet = "…" + snippet
	}
	if start-1+LimitSnippetChars < bodyLength {
		snippet += "…"
	}
	return SearchHit{Record: summary, Snippet: snippet}
}

// MARK: Similar

func (s *Store) similarRecords(
	db *sqlitedb.DB, title string, tags []string, projectID int64, excluding []int64, limit int,
) ([]SimilarRecord, error) {
	wanted := bigrams(title + " " + strings.Join(tags, " "))
	if len(wanted) == 0 || limit <= 0 {
		return nil, nil
	}
	type candidate struct {
		id      int64
		bigrams map[uint64]struct{}
	}
	candidates, err := sqlitedb.Collect(db,
		"SELECT id, title, tags FROM records WHERE project_id = ? ORDER BY updated_at DESC, id DESC LIMIT ?",
		[]any{projectID, LimitSimilarScan},
		func(row *sqlitedb.Row) candidate {
			id := row.Int()
			title := row.Text()
			return candidate{id: id, bigrams: bigrams(title + " " + row.Text())}
		})
	if err != nil {
		return nil, err
	}
	excluded := make(map[int64]bool, len(excluding))
	for _, id := range excluding {
		excluded[id] = true
	}
	type scoredRecord struct {
		id    int64
		score float64
		order int
	}
	var scored []scoredRecord
	for order, candidate := range candidates {
		if excluded[candidate.id] {
			continue
		}
		if score := dice(wanted, candidate.bigrams); score >= LimitSimilarThreshold {
			scored = append(scored, scoredRecord{candidate.id, score, order})
		}
	}
	sort.Slice(scored, func(i, j int) bool {
		if scored[i].score != scored[j].score {
			return scored[i].score > scored[j].score
		}
		return scored[i].order < scored[j].order
	})
	if len(scored) > limit {
		scored = scored[:limit]
	}
	if len(scored) == 0 {
		return nil, nil
	}
	ids := make([]int64, len(scored))
	for index, item := range scored {
		ids[index] = item.id
	}
	summaries := map[int64]RecordSummary{}
	err = db.Query(
		"SELECT "+summaryColumns("r")+" FROM records r WHERE r.id IN ("+placeholders(len(ids))+")",
		int64Values(ids),
		func(row *sqlitedb.Row) error {
			summary := readSummary(row)
			summaries[summary.ID] = summary
			return nil
		})
	if err != nil {
		return nil, err
	}
	result := make([]SimilarRecord, 0, len(scored))
	for _, item := range scored {
		if summary, ok := summaries[item.id]; ok {
			result = append(result, SimilarRecord{Record: summary, Score: item.score})
		}
	}
	return result, nil
}

// MARK: Advisories

func (s *Store) computeAdvisories(db *sqlitedb.DB, id int64, agent string) ([]Advisory, error) {
	record, found, err := sqlitedb.First(db,
		"SELECT "+summaryColumns("r")+" FROM records r WHERE r.id = ?", []any{id}, readSummary)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, notFound(fmt.Sprintf("No record #%d.", id))
	}
	if record.Status.IsFinished() {
		return nil, nil
	}
	var result []Advisory

	// Someone else is doing something on the same files. Only work can collide, so this is for
	// tasks; a decision or a note that names the same folder is not in anyone's way.
	if record.Kind == KindTask && len(record.Paths) > 0 {
		holder := agent
		if record.Status == StatusDoing && record.Assignee != nil {
			holder = *record.Assignee
		}
		// A task that has not started and already waits on the other one is told so below;
		// repeating it as an overlap would be noise.
		awaited := map[int64]bool{}
		if record.Status != StatusDoing {
			err := db.Query("SELECT target_id FROM links WHERE source_id = ? AND relation = 'depends_on'", []any{id},
				func(row *sqlitedb.Row) error {
					awaited[row.Int()] = true
					return nil
				})
			if err != nil {
				return nil, err
			}
		}
		others, err := sqlitedb.Collect(db,
			"SELECT "+summaryColumns("r")+" FROM records r WHERE r.project_id = ? AND r.status = 'doing' AND r.id <> ? ORDER BY r.claimed_at, r.id",
			[]any{record.ProjectID, id}, readSummary)
		if err != nil {
			return nil, err
		}
		for _, other := range others {
			assignee := ""
			if other.Assignee != nil {
				assignee = *other.Assignee
			}
			if assignee == holder || awaited[other.ID] {
				continue
			}
			if shared := sharedPaths(record.Paths, other.Paths); len(shared) > 0 {
				result = append(result, Advisory{Kind: AdvisoryPathOverlap, Other: other, Detail: strings.Join(shared, ", ")})
			}
		}
	}

	unfinished, err := sqlitedb.Collect(db,
		"SELECT l.note, "+summaryColumns("t")+" FROM links l JOIN records t ON t.id = l.target_id\n"+
			"WHERE l.source_id = ? AND l.relation = 'depends_on' AND t.status NOT IN ('done', 'dropped')\n"+
			"ORDER BY l.id",
		[]any{id},
		func(row *sqlitedb.Row) Advisory {
			note := row.Text()
			return Advisory{Kind: AdvisoryUnfinishedDependency, Other: readSummary(row), Detail: note}
		})
	if err != nil {
		return nil, err
	}
	result = append(result, unfinished...)

	conflicts, err := sqlitedb.Collect(db,
		"SELECT l.note, "+summaryColumns("o")+" FROM links l\n"+
			"JOIN records o ON o.id = CASE WHEN l.source_id = ?1 THEN l.target_id ELSE l.source_id END\n"+
			"WHERE (l.source_id = ?1 OR l.target_id = ?1) AND l.relation = 'conflicts_with' AND o.status NOT IN ('done', 'dropped')\n"+
			"ORDER BY l.id",
		[]any{id},
		func(row *sqlitedb.Row) Advisory {
			note := row.Text()
			return Advisory{Kind: AdvisoryConflict, Other: readSummary(row), Detail: note}
		})
	if err != nil {
		return nil, err
	}
	result = append(result, conflicts...)
	return result, nil
}
