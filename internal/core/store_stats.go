package core

import (
	"time"

	"github.com/sjk0503/troy/internal/sqlitedb"
)

// GraphGrowth is how much the graph grew in a period, for `troy stats`. Counts only, read in
// one snapshot.
type GraphGrowth struct {
	// Records created in the period by kind; kinds with none are left out. Never nil.
	RecordsByKind map[RecordKind]int
	Links         int
	Projects      int
}

// Records is the number of records created in the period, over all kinds.
func (g GraphGrowth) Records() int {
	total := 0
	for _, count := range g.RecordsByKind {
		total += count
	}
	return total
}

// Growth counts the records, links and projects created at or after since that still exist.
func (s *Store) Growth(since time.Time) (GraphGrowth, error) {
	cutoff := since.UnixMilli()
	return readValue(s, func(db *sqlitedb.DB) (GraphGrowth, error) {
		growth := GraphGrowth{RecordsByKind: map[RecordKind]int{}}
		err := db.Query("SELECT kind, count(*) FROM records WHERE created_at >= ? GROUP BY kind", []any{cutoff},
			func(row *sqlitedb.Row) error {
				name, count := row.Text(), int(row.Int())
				if kind, ok := ParseRecordKind(name); ok {
					growth.RecordsByKind[kind] = count
				}
				return nil
			})
		if err != nil {
			return GraphGrowth{}, err
		}
		links, err := db.Int("SELECT count(*) FROM links WHERE created_at >= ?", cutoff)
		if err != nil {
			return GraphGrowth{}, err
		}
		projects, err := db.Int("SELECT count(*) FROM projects WHERE created_at >= ?", cutoff)
		if err != nil {
			return GraphGrowth{}, err
		}
		growth.Links, growth.Projects = int(links), int(projects)
		return growth, nil
	})
}
