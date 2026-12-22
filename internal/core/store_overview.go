package core

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/sjk0503/troy/internal/sqlitedb"
)

func (s *Store) buildOverview(db *sqlitedb.DB, projectID int64, leavingOutSuperseded bool) (ProjectOverview, error) {
	project, err := s.fetchProject(db, projectID)
	if err != nil {
		return ProjectOverview{}, err
	}
	stats, err := s.projectStats(db, projectID)
	if err != nil {
		return ProjectOverview{}, err
	}
	kindCounts := map[RecordKind]int{}
	err = db.Query("SELECT kind, count(*) FROM records WHERE project_id = ? GROUP BY kind", []any{projectID},
		func(row *sqlitedb.Row) error {
			name, count := row.Text(), int(row.Int())
			if kind, ok := ParseRecordKind(name); ok {
				kindCounts[kind] = count
			}
			return nil
		})
	if err != nil {
		return ProjectOverview{}, err
	}

	allDoing, err := sqlitedb.Collect(db,
		"SELECT "+summaryColumns("r")+" FROM records r WHERE r.project_id = ? AND r.status = 'doing' ORDER BY coalesce(r.claimed_at, r.updated_at), r.id",
		[]any{projectID}, readSummary)
	if err != nil {
		return ProjectOverview{}, err
	}
	doing := allDoing
	if len(doing) > LimitOverviewDoing {
		doing = doing[:LimitOverviewDoing]
	}

	const waits = "EXISTS (SELECT 1 FROM links l JOIN records t ON t.id = l.target_id\n" +
		"        WHERE l.source_id = r.id AND l.relation = 'depends_on' AND t.status NOT IN ('done', 'dropped'))"
	// A task another record has replaced is not something to pick up.
	const replaced = "EXISTS (SELECT 1 FROM links WHERE target_id = r.id AND relation = 'supersedes')"
	ready, err := sqlitedb.Collect(db,
		"SELECT "+summaryColumns("r")+" FROM records r WHERE r.project_id = ? AND r.kind = 'task' AND r.status = 'open' AND NOT "+waits+" AND NOT "+replaced+" ORDER BY r.id LIMIT ?",
		[]any{projectID, LimitOverviewReady}, readSummary)
	if err != nil {
		return ProjectOverview{}, err
	}

	blockedRecords, err := sqlitedb.Collect(db,
		"SELECT "+summaryColumns("r")+" FROM records r WHERE r.project_id = ? AND r.kind = 'task' AND r.status IN ('open', 'doing') AND "+waits+" ORDER BY r.id LIMIT ?",
		[]any{projectID, LimitOverviewBlocked}, readSummary)
	if err != nil {
		return ProjectOverview{}, err
	}
	waitingOn := map[int64][]RecordSummary{}
	if len(blockedRecords) > 0 {
		ids := make([]int64, len(blockedRecords))
		for index, record := range blockedRecords {
			ids[index] = record.ID
		}
		err := db.Query(
			"SELECT l.source_id, "+summaryColumns("t")+" FROM links l JOIN records t ON t.id = l.target_id\n"+
				"WHERE l.relation = 'depends_on' AND t.status NOT IN ('done', 'dropped') AND l.source_id IN ("+placeholders(len(ids))+")\n"+
				"ORDER BY l.id",
			int64Values(ids),
			func(row *sqlitedb.Row) error {
				source := row.Int()
				waitingOn[source] = append(waitingOn[source], readSummary(row))
				return nil
			})
		if err != nil {
			return ProjectOverview{}, err
		}
	}
	blocked := make([]BlockedRecord, len(blockedRecords))
	for index, record := range blockedRecords {
		blocked[index] = BlockedRecord{Record: record, WaitingOn: waitingOn[record.ID]}
	}

	collisions, err := sqlitedb.Collect(db,
		"SELECT l.note, "+summaryColumns("a")+", "+summaryColumns("b")+"\n"+
			"FROM links l JOIN records a ON a.id = l.source_id JOIN records b ON b.id = l.target_id\n"+
			"WHERE l.relation = 'conflicts_with' AND a.project_id = ?1 AND b.project_id = ?1\n"+
			"  AND a.status NOT IN ('done', 'dropped') AND b.status NOT IN ('done', 'dropped')\n"+
			"ORDER BY l.id DESC LIMIT ?2",
		[]any{projectID, LimitOverviewCollisions},
		func(row *sqlitedb.Row) Collision {
			note := row.Text()
			first := readSummary(row)
			return Collision{First: first, Second: readSummary(row), Kind: AdvisoryConflict, Detail: note}
		})
	if err != nil {
		return ProjectOverview{}, err
	}
outer:
	for i := range allDoing {
		for j := i + 1; j < len(allDoing); j++ {
			if len(collisions) >= LimitOverviewCollisions {
				break outer
			}
			a, b := allDoing[i], allDoing[j]
			if assigneeOf(a) == assigneeOf(b) {
				continue
			}
			if shared := sharedPaths(a.Paths, b.Paths); len(shared) > 0 {
				collisions = append(collisions, Collision{First: a, Second: b, Kind: AdvisoryPathOverlap, Detail: strings.Join(shared, ", ")})
			}
		}
	}

	decisions, err := sqlitedb.Collect(db,
		"SELECT "+summaryColumns("r")+" FROM records r\n"+
			"WHERE r.project_id = ? AND r.kind = 'decision' AND r.status <> 'dropped'\n"+
			"  AND NOT EXISTS (SELECT 1 FROM links WHERE target_id = r.id AND relation = 'supersedes')\n"+
			"ORDER BY r.updated_at DESC, r.id DESC LIMIT ?",
		[]any{projectID, LimitOverviewDecisions}, readSummary)
	if err != nil {
		return ProjectOverview{}, err
	}

	listed := map[int64]bool{}
	for _, record := range doing {
		listed[record.ID] = true
	}
	for _, record := range ready {
		listed[record.ID] = true
	}
	for _, record := range blocked {
		listed[record.Record.ID] = true
	}
	for _, record := range decisions {
		listed[record.ID] = true
	}
	for _, collision := range collisions {
		listed[collision.First.ID] = true
		listed[collision.Second.ID] = true
	}
	// Left out before the list is cut, so their places go to records that still stand.
	standing := ""
	if leavingOutSuperseded {
		standing = "AND NOT " + replaced
	}
	candidates, err := sqlitedb.Collect(db,
		"SELECT "+summaryColumns("r")+" FROM records r WHERE r.project_id = ? "+standing+" ORDER BY r.updated_at DESC, r.id DESC LIMIT ?",
		[]any{projectID, LimitOverviewRecent + len(listed)}, readSummary)
	if err != nil {
		return ProjectOverview{}, err
	}
	var recent []RecordSummary
	for _, record := range candidates {
		if len(recent) >= LimitOverviewRecent {
			break
		}
		if !listed[record.ID] {
			recent = append(recent, record)
		}
	}

	shown := make([]int64, 0, len(listed)+len(recent))
	for id := range listed {
		shown = append(shown, id)
	}
	for _, record := range recent {
		shown = append(shown, record.ID)
	}
	parents := map[int64][]int64{}
	if len(shown) > 0 {
		sort.Slice(shown, func(i, j int) bool { return shown[i] < shown[j] })
		err := db.Query(
			"SELECT source_id, target_id FROM links WHERE relation = 'part_of' AND source_id IN ("+placeholders(len(shown))+") ORDER BY id",
			int64Values(shown),
			func(row *sqlitedb.Row) error {
				source := row.Int()
				parents[source] = append(parents[source], row.Int())
				return nil
			})
		if err != nil {
			return ProjectOverview{}, err
		}
	}
	trails, err := heldTrails(db, doing)
	if err != nil {
		return ProjectOverview{}, err
	}
	return ProjectOverview{
		Project: project, Stats: stats, KindCounts: kindCounts, Doing: doing, Ready: ready, Blocked: blocked,
		Collisions: collisions, Decisions: decisions, Recent: recent, Parents: parents, Trails: trails,
	}, nil
}

func assigneeOf(record RecordSummary) string {
	if record.Assignee == nil {
		return ""
	}
	return *record.Assignee
}

// MARK: Graph

func (s *Store) buildGraph(db *sqlitedb.DB, projectID *int64) (GraphSnapshot, error) {
	var args []any
	scope := ""
	if projectID != nil {
		exists, err := db.Exists("SELECT 1 FROM projects WHERE id = ?", *projectID)
		if err != nil {
			return GraphSnapshot{}, err
		}
		if !exists {
			return GraphSnapshot{}, notFound(fmt.Sprintf("No project #%d.", *projectID))
		}
		scope = "WHERE r.project_id = ?"
		args = append(args, *projectID)
	}
	total, err := db.Int("SELECT count(*) FROM records r "+scope, args...)
	if err != nil {
		return GraphSnapshot{}, err
	}
	records, err := sqlitedb.Collect(db,
		"SELECT "+summaryColumns("r")+" FROM records r "+scope+" ORDER BY r.updated_at DESC, r.id DESC LIMIT ?",
		append(append([]any{}, args...), LimitGraphRecords), readSummary)
	if err != nil {
		return GraphSnapshot{}, err
	}
	ids := make(map[int64]bool, len(records))
	for _, record := range records {
		ids[record.ID] = true
	}
	var candidates []RecordLink
	if projectID != nil {
		candidates, err = sqlitedb.Collect(db,
			"SELECT "+linkColumns+" FROM links l\n"+
				"WHERE l.source_id IN (SELECT id FROM records WHERE project_id = ?1)\n"+
				"  AND l.target_id IN (SELECT id FROM records WHERE project_id = ?1)\n"+
				"ORDER BY l.id",
			[]any{*projectID}, readLink)
	} else {
		candidates, err = sqlitedb.Collect(db, "SELECT "+linkColumns+" FROM links l ORDER BY l.id", nil, readLink)
	}
	if err != nil {
		return GraphSnapshot{}, err
	}
	var links []RecordLink
	for _, link := range candidates {
		if ids[link.SourceID] && ids[link.TargetID] {
			links = append(links, link)
		}
	}
	return GraphSnapshot{Records: records, Links: links, Truncated: int(total) > LimitGraphRecords}, nil
}

// MARK: Export

func (s *Store) buildExport(db *sqlitedb.DB, projectID *int64) (string, error) {
	var projects []Project
	if projectID != nil {
		project, err := s.fetchProject(db, *projectID)
		if err != nil {
			return "", err
		}
		projects = []Project{project}
	} else {
		all, err := s.projectsOnly(db, true)
		if err != nil {
			return "", err
		}
		sort.Slice(all, func(i, j int) bool { return all[i].ID < all[j].ID })
		projects = all
	}
	// The form ISO8601DateFormatter gives by default: UTC, whole seconds.
	when := func(moment time.Time) string { return moment.UTC().Format("2006-01-02T15:04:05Z") }
	plural := func(count int) string {
		if count == 1 {
			return ""
		}
		return "s"
	}

	var out strings.Builder
	fmt.Fprintf(&out, "# Troy export\n\nExported %s. %d project%s.\n", when(s.now()), len(projects), plural(len(projects)))
	for _, project := range projects {
		fmt.Fprintf(&out, "\n## Project #%d %s\n\n", project.ID, project.Name)
		if project.Status == ProjectArchived {
			out.WriteString("Archived.\n")
		}
		if project.Summary != "" {
			out.WriteString(project.Summary + "\n\n")
		}
		if len(project.Paths) > 0 {
			out.WriteString("Folders: " + strings.Join(project.Paths, ", ") + "\n")
		}
		rows, err := sqlitedb.Collect(db,
			"SELECT "+summaryColumns("r")+", r.body, r.rev FROM records r WHERE r.project_id = ? ORDER BY r.id",
			[]any{project.ID}, readRecord)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&out, "\n%d record%s.\n", len(rows), plural(len(rows)))
		for _, record := range rows {
			status := string(record.Status)
			if record.Assignee != nil && record.Status == StatusDoing {
				status += " by " + *record.Assignee
			}
			if record.IsSuperseded {
				status += ", superseded"
			}
			fmt.Fprintf(&out, "\n### #%d %s\n\n", record.ID, record.Title)
			fmt.Fprintf(&out, "- kind: %s\n- status: %s\n", string(record.Kind), status)
			tags := "none"
			if len(record.Tags) > 0 {
				tags = strings.Join(record.Tags, ", ")
			}
			out.WriteString("- tags: " + tags + "\n")
			if len(record.Paths) > 0 {
				out.WriteString("- paths: " + strings.Join(record.Paths, ", ") + "\n")
			}
			source := record.Source
			if source == "" {
				source = "unknown"
			}
			fmt.Fprintf(&out, "- created %s by %s; updated %s\n", when(record.CreatedAt), source, when(record.UpdatedAt))
			if record.Body != "" {
				out.WriteString("\n" + record.Body + "\n")
			}
		}
	}

	const selectLinks = "SELECT " + linkColumns + " FROM links l"
	var links []RecordLink
	var err error
	if projectID != nil {
		links, err = sqlitedb.Collect(db,
			selectLinks+" WHERE l.source_id IN (SELECT id FROM records WHERE project_id = ?1)\n"+
				"   OR l.target_id IN (SELECT id FROM records WHERE project_id = ?1) ORDER BY l.id",
			[]any{*projectID}, readLink)
	} else {
		links, err = sqlitedb.Collect(db, selectLinks+" ORDER BY l.id", nil, readLink)
	}
	if err != nil {
		return "", err
	}
	out.WriteString("\n## Links\n\n")
	if len(links) == 0 {
		out.WriteString("None.\n")
	} else {
		for _, link := range links {
			fmt.Fprintf(&out, "- #%d %s #%d", link.SourceID, string(link.Relation), link.TargetID)
			if link.Note != "" {
				out.WriteString(": " + link.Note)
			}
			out.WriteString("\n")
		}
	}
	return out.String(), nil
}
