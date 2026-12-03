package core

import (
	"fmt"
	"sort"
	"strings"

	"github.com/sjk0503/troy/internal/sqlitedb"
)

// orient: symmetric relations are stored with the smaller id first.
func orient(from, to int64, relation Relation) (source, target int64) {
	if relation.IsSymmetric() && from > to {
		return to, from
	}
	return from, to
}

// insertLink inserts a link inside the open transaction. wrote is false when the link already
// existed unchanged.
func (s *Store) insertLink(db *sqlitedb.DB, from, to int64, relation Relation, note, agent string) (link RecordLink, wrote bool, err error) {
	if from == to {
		return RecordLink{}, false, invalid(fmt.Sprintf("A record cannot be linked to itself (#%d).", from))
	}
	if err := s.requireRecord(db, from); err != nil {
		return RecordLink{}, false, err
	}
	if err := s.requireRecord(db, to); err != nil {
		return RecordLink{}, false, err
	}
	source, target := orient(from, to, relation)
	existing, found, err := sqlitedb.First(db,
		"SELECT "+linkColumns+" FROM links l WHERE l.source_id = ? AND l.target_id = ? AND l.relation = ?",
		[]any{source, target, string(relation)}, readLink)
	if err != nil {
		return RecordLink{}, false, err
	}
	if found {
		if note != "" && note != existing.Note {
			if _, err := db.Run("UPDATE links SET note = ? WHERE id = ?", note, existing.ID); err != nil {
				return RecordLink{}, false, err
			}
			existing.Note = note
			return existing, true, nil
		}
		return existing, false, nil
	}
	if relation.RejectsCycles() {
		if err := s.rejectCycle(db, source, target, relation); err != nil {
			return RecordLink{}, false, err
		}
	}
	now := s.nowMillis()
	_, err = db.Run(
		"INSERT INTO links (source_id, target_id, relation, note, created_by, created_at) VALUES (?, ?, ?, ?, ?, ?)",
		source, target, string(relation), note, agent, now)
	if err != nil {
		return RecordLink{}, false, err
	}
	return RecordLink{
		ID: db.LastInsertRowID(), SourceID: source, TargetID: target, Relation: relation,
		Note: note, CreatedBy: agent, CreatedAt: clockDate(now),
	}, true, nil
}

// rejectCycle: adding `source → target` closes a cycle when `source` is already reachable from `target`.
func (s *Store) rejectCycle(db *sqlitedb.DB, source, target int64, relation Relation) error {
	reachable, err := db.Exists(
		"WITH RECURSIVE reach(id) AS (\n"+
			"  SELECT ?1\n"+
			"  UNION\n"+
			"  SELECT l.target_id FROM links l JOIN reach ON l.source_id = reach.id WHERE l.relation = ?2\n"+
			")\n"+
			"SELECT 1 FROM reach WHERE id = ?3 LIMIT 1",
		target, string(relation), source)
	if err != nil || !reachable {
		return err
	}
	// Rare path: rebuild one chain from `target` to `source` to name it in the message.
	parent := map[int64]int64{}
	queue := []int64{target}
	visited := map[int64]bool{target: true}
search:
	for index := 0; index < len(queue); index++ {
		node := queue[index]
		next, err := sqlitedb.Collect(db,
			"SELECT target_id FROM links WHERE source_id = ? AND relation = ?", []any{node, string(relation)},
			func(row *sqlitedb.Row) int64 { return row.Int() })
		if err != nil {
			return err
		}
		for _, neighbour := range next {
			if visited[neighbour] {
				continue
			}
			visited[neighbour] = true
			parent[neighbour] = node
			if neighbour == source {
				break search
			}
			queue = append(queue, neighbour)
		}
	}
	chain := []int64{source}
	current := source
	for {
		before, ok := parent[current]
		if !ok {
			break
		}
		chain = append(chain, before)
		current = before
	}
	for left, right := 0, len(chain)-1; left < right; left, right = left+1, right-1 {
		chain[left], chain[right] = chain[right], chain[left]
	}
	phrase := relation.ForwardPhrase()
	names := make([]string, 0, len(chain)+1)
	for _, id := range append(chain, target) {
		names = append(names, fmt.Sprintf("#%d", id))
	}
	path := strings.Join(names, " "+phrase+" ")
	return conflict(fmt.Sprintf(
		"Linking #%d %s #%d would close a cycle: %s. Remove one of those links first, or link the other way round.",
		source, phrase, target, path))
}

func (s *Store) fetchLinks(db *sqlitedb.DB, id int64) ([]LinkedRecord, error) {
	if err := s.requireRecord(db, id); err != nil {
		return nil, err
	}
	rows, err := sqlitedb.Collect(db,
		"SELECT "+linkColumns+", l.source_id = ?1, "+summaryColumns("o")+"\n"+
			"FROM links l JOIN records o ON o.id = CASE WHEN l.source_id = ?1 THEN l.target_id ELSE l.source_id END\n"+
			"WHERE l.source_id = ?1 OR l.target_id = ?1",
		[]any{id},
		func(row *sqlitedb.Row) LinkedRecord {
			link := readLink(row)
			outgoing := row.Int() != 0
			return LinkedRecord{Link: link, Other: readSummary(row), IsOutgoing: outgoing}
		})
	if err != nil {
		return nil, err
	}
	order := map[Relation]int{}
	for index, relation := range Relations() {
		order[relation] = index
	}
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if a.IsOutgoing != b.IsOutgoing {
			return a.IsOutgoing
		}
		if ra, rb := order[a.Link.Relation], order[b.Link.Relation]; ra != rb {
			return ra < rb
		}
		if !a.Link.CreatedAt.Equal(b.Link.CreatedAt) {
			return a.Link.CreatedAt.After(b.Link.CreatedAt)
		}
		return a.Link.ID > b.Link.ID
	})
	return rows, nil
}
