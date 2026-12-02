package core

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"github.com/sjk0503/troy/internal/sqlitedb"
)

func (s *Store) fetchProject(db *sqlitedb.DB, id int64) (Project, error) {
	project, found, err := sqlitedb.First(db, "SELECT "+projectColumns+" FROM projects WHERE id = ?", []any{id}, readProjectRow)
	if err != nil {
		return Project{}, err
	}
	if !found {
		return Project{}, notFound(fmt.Sprintf("No project #%d.", id))
	}
	if project.Paths, err = s.projectPaths(db, id); err != nil {
		return Project{}, err
	}
	return project, nil
}

func readProjectRow(row *sqlitedb.Row) Project {
	var project Project
	project.ID = row.Int()
	project.Name = row.Text()
	project.Summary = row.Text()
	project.Paths = []string{}
	project.Status = ProjectActive
	if status, ok := ParseProjectStatus(row.Text()); ok {
		project.Status = status
	}
	project.CreatedAt = clockDate(row.Int())
	project.UpdatedAt = clockDate(row.Int())
	return project
}

func (s *Store) projectPaths(db *sqlitedb.DB, projectID int64) ([]string, error) {
	paths, err := sqlitedb.Collect(db, "SELECT path FROM project_paths WHERE project_id = ? ORDER BY path", []any{projectID},
		func(row *sqlitedb.Row) string { return row.Text() })
	if err != nil {
		return nil, err
	}
	if paths == nil {
		paths = []string{}
	}
	return paths, nil
}

func (s *Store) projectStats(db *sqlitedb.DB, projectID int64) (ProjectStats, error) {
	stats, _, err := sqlitedb.First(db,
		"SELECT count(*), coalesce(sum(kind = 'task' AND status = 'open'), 0), coalesce(sum(status = 'doing'), 0), max(updated_at)\n"+
			"FROM records WHERE project_id = ?",
		[]any{projectID}, readStats)
	return stats, err
}

func readStats(row *sqlitedb.Row) ProjectStats {
	return ProjectStats{
		Records: int(row.Int()), OpenTasks: int(row.Int()), Doing: int(row.Int()), LastActivity: optionalDate(row.OptInt()),
	}
}

func (s *Store) projectList(db *sqlitedb.DB, includeArchived bool) ([]ProjectSummary, error) {
	pathsByProject := map[int64][]string{}
	err := db.Query("SELECT project_id, path FROM project_paths ORDER BY path", nil, func(row *sqlitedb.Row) error {
		id := row.Int()
		pathsByProject[id] = append(pathsByProject[id], row.Text())
		return nil
	})
	if err != nil {
		return nil, err
	}
	archived := 0
	if includeArchived {
		archived = 1
	}
	rows, err := sqlitedb.Collect(db,
		"SELECT p.id, p.name, p.summary, p.status, p.created_at, p.updated_at,\n"+
			"  (SELECT count(*) FROM records WHERE project_id = p.id),\n"+
			"  (SELECT count(*) FROM records WHERE project_id = p.id AND kind = 'task' AND status = 'open'),\n"+
			"  (SELECT count(*) FROM records WHERE project_id = p.id AND status = 'doing'),\n"+
			"  (SELECT max(updated_at) FROM records WHERE project_id = p.id)\n"+
			"FROM projects p\n"+
			"WHERE (? OR p.status = 'active')\n"+
			"ORDER BY coalesce((SELECT max(updated_at) FROM records WHERE project_id = p.id), p.updated_at) DESC, p.id DESC",
		[]any{archived},
		func(row *sqlitedb.Row) ProjectSummary {
			project := readProjectRow(row)
			return ProjectSummary{Project: project, Stats: readStats(row)}
		})
	if err != nil {
		return nil, err
	}
	for index := range rows {
		if paths := pathsByProject[rows[index].Project.ID]; paths != nil {
			rows[index].Project.Paths = paths
		}
	}
	return rows, nil
}

func (s *Store) projectsOnly(db *sqlitedb.DB, includeArchived bool) ([]Project, error) {
	list, err := s.projectList(db, includeArchived)
	if err != nil {
		return nil, err
	}
	projects := make([]Project, len(list))
	for index, summary := range list {
		projects[index] = summary.Project
	}
	return projects, nil
}

func (s *Store) resolve(db *sqlitedb.DB, reference, directory string, exactName bool) (Project, error) {
	active, err := s.projectsOnly(db, false)
	if err != nil {
		return Project{}, err
	}
	if raw := strings.TrimSpace(reference); raw != "" {
		isNumber := strings.IndexFunc(raw, func(r rune) bool { return r < '0' || r > '9' }) < 0
		if isNumber {
			if id, err := strconv.ParseInt(raw, 10, 64); err == nil {
				if found, err := s.fetchProject(db, id); err == nil {
					return found, nil
				}
			}
		}
		id, err := db.OptInt("SELECT id FROM projects WHERE name = ? COLLATE NOCASE", raw)
		if err != nil {
			return Project{}, err
		}
		if id != nil {
			return s.fetchProject(db, *id)
		}
		// A number is an id. When no project has it, a project whose name merely contains
		// those digits ("release-42" for 42) is not what was asked for.
		if isNumber {
			return Project{}, notFound(fmt.Sprintf("No project #%s. %s", raw, listing(active)))
		}
		wanted := foldForMatching(raw)
		var matches []Project
		for _, project := range active {
			if strings.Contains(foldForMatching(project.Name), wanted) {
				matches = append(matches, project)
			}
		}
		if exactName {
			closest := listing(active)
			if len(matches) > 0 {
				closest = "Closest: " + describe(matches) + "."
			}
			return Project{}, notFound(fmt.Sprintf("No project is named \"%s\". %s Use the id or the exact name.", raw, closest))
		}
		if len(matches) == 1 {
			return matches[0], nil
		}
		if len(matches) > 1 {
			return Project{}, invalid(fmt.Sprintf(
				"\"%s\" matches more than one project: %s. Use the id or the exact name.", raw, describe(matches)))
		}
		return Project{}, notFound(fmt.Sprintf("No project matches \"%s\". %s", raw, listing(active)))
	}
	if raw := strings.TrimSpace(directory); raw != "" {
		if normalized, err := normalizeDirectory(raw); err == nil {
			if best, _, found := closestLink(active, normalized, nil); found {
				return best, nil
			}
			return Project{}, notFound(fmt.Sprintf("No project is linked to %s. %s", normalized, listing(active)))
		}
	}
	return Project{}, notFound("No project given and no folder to match. " + listing(active))
}

// foldForMatching is a name without case and without accents, for finding a typed fragment in
// it (Swift: range(of:options:) with caseInsensitive and diacriticInsensitive).
func foldForMatching(text string) string {
	var folded strings.Builder
	folded.Grow(len(text))
	for _, r := range strings.ToLower(text) {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		if base, ok := unaccented[r]; ok {
			r = base
		}
		folded.WriteRune(r)
	}
	return folded.String()
}

// The lower-case Latin letters that are a base letter with an accent, by their base letter.
// Letters of their own (ø, đ, ł, ß, æ) are not among them.
var unaccented = func() map[rune]rune {
	groups := map[rune]string{
		'a': "àáâãäåāăą", 'c': "çćĉċč", 'd': "ď", 'e': "èéêëēĕėęě", 'g': "ĝğġģ", 'h': "ĥ",
		'i': "ìíîïĩīĭį", 'j': "ĵ", 'k': "ķ", 'l': "ĺļľ", 'n': "ñńņň", 'o': "òóôõöōŏő",
		'r': "ŕŗř", 's': "śŝşš", 't': "ţť", 'u': "ùúûüũūŭůűų", 'w': "ŵ", 'y': "ýÿŷ", 'z': "źżž",
	}
	table := map[rune]rune{}
	for base, accented := range groups {
		for _, r := range accented {
			table[r] = base
		}
	}
	return table
}()

// closestLink finds the project whose linked folder is folder or its closest ancestor,
// comparing canonical paths, with that link in canonical form. Only links accepts lets through
// take part; nil lets every link through.
func closestLink(projects []Project, folder string, accepts func(link string) bool) (project Project, link string, found bool) {
	asked := canonicalFolder(folder)
	for _, candidate := range projects {
		for _, linked := range candidate.Paths {
			canonical := canonicalFolder(linked)
			if !hostPaths.contains(canonical, asked) || (accepts != nil && !accepts(canonical)) {
				continue
			}
			if !found || characterCount(canonical) > characterCount(link) {
				project, link, found = candidate, canonical, true
			}
		}
	}
	return project, link, found
}

func describe(projects []Project) string {
	names := make([]string, len(projects))
	for index, project := range projects {
		names[index] = fmt.Sprintf("#%d %s", project.ID, project.Name)
	}
	return strings.Join(names, ", ")
}

func listing(projects []Project) string {
	if len(projects) == 0 {
		return "There are no active projects yet."
	}
	return "Active projects: " + describe(projects) + "."
}

func (s *Store) insertProject(db *sqlitedb.DB, name, summary string, paths []string) (Project, error) {
	existing, err := db.OptInt("SELECT id FROM projects WHERE name = ? COLLATE NOCASE", name)
	if err != nil {
		return Project{}, err
	}
	if existing != nil {
		return Project{}, conflict(fmt.Sprintf("A project named \"%s\" already exists (#%d).", name, *existing))
	}
	if err := s.checkPathsFree(db, paths, nil); err != nil {
		return Project{}, err
	}
	now := s.nowMillis()
	_, err = db.Run("INSERT INTO projects (name, summary, status, created_at, updated_at) VALUES (?, ?, 'active', ?, ?)",
		name, summary, now, now)
	if err != nil {
		return Project{}, err
	}
	id := db.LastInsertRowID()
	for _, path := range paths {
		if _, err := db.Run("INSERT INTO project_paths (path, project_id) VALUES (?, ?)", path, id); err != nil {
			return Project{}, err
		}
	}
	return s.fetchProject(db, id)
}

// checkPathsFree: a folder belongs to at most one project, whatever its spelling (case, symlinks, firmlinks).
func (s *Store) checkPathsFree(db *sqlitedb.DB, paths []string, except *int64) error {
	type owner struct {
		id   int64
		name string
		path string
	}
	taken, err := sqlitedb.Collect(db,
		"SELECT p.id, p.name, x.path FROM project_paths x JOIN projects p ON p.id = x.project_id", nil,
		func(row *sqlitedb.Row) owner { return owner{id: row.Int(), name: row.Text(), path: row.Text()} })
	if err != nil {
		return err
	}
	for index := range taken {
		taken[index].path = canonicalFolder(taken[index].path)
	}
	for _, path := range paths {
		wanted := canonicalFolder(path)
		for _, candidate := range taken {
			if !hostPaths.same(candidate.path, wanted) {
				continue
			}
			if except == nil || candidate.id != *except {
				return conflict(fmt.Sprintf("The folder %s is already linked to project #%d %s.", path, candidate.id, candidate.name))
			}
			break
		}
	}
	return nil
}

func (s *Store) changeProject(
	db *sqlitedb.DB, id int64, name, summary *string, status *ProjectStatus, paths *[]string,
) (Project, bool, error) {
	old, err := s.fetchProject(db, id)
	if err != nil {
		return Project{}, false, err
	}
	var sets []string
	var args []any
	if name != nil && *name != old.Name {
		other, err := db.OptInt("SELECT id FROM projects WHERE name = ? COLLATE NOCASE AND id <> ?", *name, id)
		if err != nil {
			return Project{}, false, err
		}
		if other != nil {
			return Project{}, false, conflict(fmt.Sprintf("A project named \"%s\" already exists (#%d).", *name, *other))
		}
		sets = append(sets, "name = ?")
		args = append(args, *name)
	}
	if summary != nil && *summary != old.Summary {
		sets = append(sets, "summary = ?")
		args = append(args, *summary)
	}
	if status != nil && *status != old.Status {
		sets = append(sets, "status = ?")
		args = append(args, string(*status))
	}
	pathsChanged := paths != nil && !sameSet(*paths, old.Paths)
	if pathsChanged {
		if err := s.checkPathsFree(db, *paths, &id); err != nil {
			return Project{}, false, err
		}
	}
	if len(sets) == 0 && !pathsChanged {
		return old, false, nil
	}
	if pathsChanged {
		if _, err := db.Run("DELETE FROM project_paths WHERE project_id = ?", id); err != nil {
			return Project{}, false, err
		}
		for _, path := range *paths {
			if _, err := db.Run("INSERT INTO project_paths (path, project_id) VALUES (?, ?)", path, id); err != nil {
				return Project{}, false, err
			}
		}
	}
	now := max(s.nowMillis(), clockMillis(old.UpdatedAt)+1)
	sets = append(sets, "updated_at = ?")
	args = append(args, now)
	args = append(args, id)
	if _, err := db.Run("UPDATE projects SET "+strings.Join(sets, ", ")+" WHERE id = ?", args...); err != nil {
		return Project{}, false, err
	}
	project, err := s.fetchProject(db, id)
	return project, true, err
}

func sameSet(a, b []string) bool {
	in := func(list []string) map[string]bool {
		set := make(map[string]bool, len(list))
		for _, item := range list {
			set[item] = true
		}
		return set
	}
	left, right := in(a), in(b)
	if len(left) != len(right) {
		return false
	}
	for item := range left {
		if !right[item] {
			return false
		}
	}
	return true
}
