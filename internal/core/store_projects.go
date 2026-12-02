package core

import (
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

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

// changedSinceQuery is the one read behind ProjectChangedSince. ?1 is the project and ?2 the
// first millisecond that counts.
//
// Records: a record's updated_at starts equal to its created_at and never goes below it
// (insertRecord, applyPatch), so the one test covers a new record and a changed one, and the
// index records_project_updated answers it without reading the project's records.
//
// Records of other projects: the overview reads one thing from them, whether the record an
// open or doing task waits on is finished (buildOverview, `waits`). So a record elsewhere
// counts when such a task of this project depends on it, and not once the task is finished:
// a finished task keeps its links, and what it once waited on may be edited for years.
//
// Moves: a version row's changed text is the previous values of the fields that changed, so
// projectID is there only for a move. json_valid keeps one damaged row from failing the read.
// No index has the time of a version row, so this test reads the history of the whole file;
// it comes last, after the tests that cost less.
const changedSinceQuery = "" +
	"SELECT EXISTS (SELECT 1 FROM projects WHERE id = ?1 AND updated_at >= ?2)\n" +
	"  OR EXISTS (SELECT 1 FROM records WHERE project_id = ?1 AND updated_at >= ?2)\n" +
	"  OR EXISTS (SELECT 1 FROM links WHERE created_at >= ?2\n" +
	"    AND (source_id IN (SELECT id FROM records WHERE project_id = ?1)\n" +
	"      OR target_id IN (SELECT id FROM records WHERE project_id = ?1)))\n" +
	"  OR EXISTS (SELECT 1 FROM links l JOIN records t ON t.id = l.target_id\n" +
	"    WHERE l.relation = 'depends_on' AND t.project_id <> ?1 AND t.updated_at >= ?2\n" +
	"      AND l.source_id IN (SELECT id FROM records\n" +
	"        WHERE project_id = ?1 AND kind = 'task' AND status IN ('open', 'doing')))\n" +
	"  OR EXISTS (SELECT 1 FROM record_versions v\n" +
	"    WHERE v.created_at >= ?2 AND json_valid(v.changed)\n" +
	"      AND json_extract(v.changed, '$.projectID') IS NOT NULL\n" +
	"      AND (json_extract(v.changed, '$.projectID') = ?1\n" +
	"        OR v.record_id IN (SELECT id FROM records WHERE project_id = ?1)))"

// projectChangedSince answers ProjectChangedSince inside a read; from is in milliseconds.
func (s *Store) projectChangedSince(db *sqlitedb.DB, projectID, from int64) (bool, error) {
	changed, err := db.Int(changedSinceQuery, projectID, from)
	return changed != 0, err
}

// millisAtOrAfter is the first stored millisecond at or after moment: times are kept in whole
// milliseconds, and a moment between two of them counts from the later one.
func millisAtOrAfter(moment time.Time) int64 {
	millis := moment.UnixMilli()
	if time.UnixMilli(millis).Before(moment) {
		millis++
	}
	return millis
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
	if raw := trimWhitespace(reference); raw != "" {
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
	if raw := trimWhitespace(directory); raw != "" {
		if normalized, err := normalizeDirectory(raw); err == nil {
			if best, _, found := closestLink(active, normalized, nil); found {
				return best, nil
			}
			return Project{}, notFound(fmt.Sprintf("No project is linked to %s. %s", normalized, listing(active)))
		}
	}
	return Project{}, notFound("No project given and no folder to match. " + listing(active))
}

// foldForMatching is a name as the search for a typed fragment compares it: without case, and
// without the accents of Roman, Greek and Cyrillic letters. It follows what the Swift version
// got from Foundation (range(of:options:) with caseInsensitive and diacriticInsensitive): a
// letter below U+0510 with marks on it counts as the letter alone, whether the marks are part
// of the code point or follow it as code points of their own. Other scripts keep their marks,
// so a Japanese syllable with a voicing mark stays apart from the one without.
//
// Hangul written as conjoining jamo (how macOS hands out the names of folders made in Finder)
// is composed into syllables first, so a Korean name is found whichever of the two forms it
// was stored or typed in. This is narrower than Foundation, which also found a fragment of a
// syllable's jamo and ignored the marks of every script; see composeHangul.
func foldForMatching(text string) string {
	text = composeHangul(text)
	var folded strings.Builder
	folded.Grow(len(text))
	first := true
	strip := false // the marks that follow sit on a Roman, Greek or Cyrillic letter
	for _, r := range text {
		if !first && isExtendingMark(r) {
			if !strip {
				folded.WriteRune(r)
			}
			continue
		}
		first = false
		if base, ok := accentBase[r]; ok {
			r = base
		}
		if several, ok := caseExpansion[r]; ok {
			folded.WriteString(several)
			last, _ := utf8.DecodeLastRuneInString(several)
			strip = last < accentLimit
			continue
		}
		r = foldCase(r)
		strip = r < accentLimit
		folded.WriteRune(r)
	}
	return folded.String()
}

// The Hangul blocks the composition works with (Unicode, chapter 3.12): 19 leading consonants,
// 21 vowels and 27 trailing consonants, and the 11,172 syllables made of them.
const (
	hangulSyllableBase = 0xAC00
	hangulLeadingBase  = 0x1100
	hangulVowelBase    = 0x1161
	hangulTrailingBase = 0x11A7 // one before the first trailing consonant: "no trailing consonant"
	hangulLeadingCount = 19
	hangulVowelCount   = 21
	hangulTrailCount   = 28 // with the empty one
	hangulSyllables    = hangulLeadingCount * hangulVowelCount * hangulTrailCount
)

// composeHangul composes conjoining Hangul jamo into syllables, by the arithmetic of the
// Unicode standard: a leading consonant and a vowel make a syllable, and a syllable without a
// trailing consonant takes the trailing consonant that follows it. Everything else is left as
// it is; text without jamo comes back unchanged. It is the Hangul part of Unicode NFC, with no
// table needed.
func composeHangul(text string) string {
	if !strings.ContainsFunc(text, func(r rune) bool { return r >= hangulLeadingBase && r <= 0x11FF }) {
		return text
	}
	runes := make([]rune, 0, len(text))
	for _, r := range text {
		if count := len(runes); count > 0 {
			last := runes[count-1]
			if last >= hangulLeadingBase && last < hangulLeadingBase+hangulLeadingCount &&
				r >= hangulVowelBase && r < hangulVowelBase+hangulVowelCount {
				runes[count-1] = hangulSyllableBase +
					((last-hangulLeadingBase)*hangulVowelCount+(r-hangulVowelBase))*hangulTrailCount
				continue
			}
			if last >= hangulSyllableBase && last < hangulSyllableBase+hangulSyllables &&
				(last-hangulSyllableBase)%hangulTrailCount == 0 &&
				r > hangulTrailingBase && r < hangulTrailingBase+hangulTrailCount {
				runes[count-1] = last + (r - hangulTrailingBase)
				continue
			}
		}
		runes = append(runes, r)
	}
	return string(runes)
}

// decomposeHangul takes Hangul syllables apart into conjoining jamo, the reverse of
// composeHangul (the Hangul part of Unicode NFD).
func decomposeHangul(text string) string {
	if !strings.ContainsFunc(text, func(r rune) bool {
		return r >= hangulSyllableBase && r < hangulSyllableBase+hangulSyllables
	}) {
		return text
	}
	var out strings.Builder
	out.Grow(len(text) * 2)
	for _, r := range text {
		if r < hangulSyllableBase || r >= hangulSyllableBase+hangulSyllables {
			out.WriteRune(r)
			continue
		}
		index := r - hangulSyllableBase
		out.WriteRune(hangulLeadingBase + index/(hangulVowelCount*hangulTrailCount))
		out.WriteRune(hangulVowelBase + index%(hangulVowelCount*hangulTrailCount)/hangulTrailCount)
		if trailing := index % hangulTrailCount; trailing != 0 {
			out.WriteRune(hangulTrailingBase + trailing)
		}
	}
	return out.String()
}

// accentLimit: below it lie the Roman, Greek and Cyrillic letters.
const accentLimit = 0x0510

// isExtendingMark reports whether a code point is drawn on the letter before it (Unicode:
// Grapheme_Extend).
func isExtendingMark(r rune) bool {
	return r >= 0x0300 && unicode.In(r, unicode.Mn, unicode.Me, unicode.Other_Grapheme_Extend)
}

// foldCase is one code point for all the code points that differ only in case: the lowest of
// them (K for k, K and the Kelvin sign; the capital sigma for both small ones).
func foldCase(r rune) rune {
	least := r
	for other := unicode.SimpleFold(r); other != r; other = unicode.SimpleFold(other) {
		if other < least {
			least = other
		}
	}
	if least == 0x0345 {
		// The one mark that has case, the iota written below a Greek vowel: the lowest of its
		// group. The capital iota stands for the group instead, so that no letter folds to a mark.
		return 0x0399
	}
	return least
}

// accentBase maps a letter with marks to the letter alone, caseExpansion a code point that
// becomes several without case (sharp s) to those, already folded. The data is in accents.go.
var accentBase, caseExpansion = func() (map[rune]rune, map[rune]string) {
	bases := map[rune]rune{}
	for _, group := range accentedForms {
		for _, form := range group.forms {
			bases[form] = group.base
		}
	}
	expansions := map[rune]string{}
	for _, entry := range caseFoldExpansions {
		expansions[entry.from] = strings.Map(foldCase, entry.to)
	}
	return bases, expansions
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
