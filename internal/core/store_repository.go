package core

import (
	"fmt"

	"github.com/sjk0503/troy/internal/sqlitedb"
)

// FolderMatchKind says what a folder maps to, for the first-save rule.
type FolderMatchKind int

const (
	// No project claims the folder.
	FolderNone FolderMatchKind = iota
	// An active project is linked to one of the folders or to an ancestor of one.
	FolderActive
	// No active project matches, and an archived project is linked to the repository root,
	// an ancestor of it or a folder inside it. A second project must not be made beside it.
	FolderArchived
)

// FolderMatch is what a folder maps to. Project is set for FolderActive and FolderArchived.
type FolderMatch struct {
	Kind    FolderMatchKind
	Project Project
}

// RepositorySave is the outcome of a save that may have created its project.
type RepositorySave struct {
	Result  SaveResult
	Project Project
	// True only when this call created the project.
	CreatedProject bool
}

// ProjectForFolders returns the active project linked to the first of folders, then of
// repositoryRoots, that has one (closest linked ancestor wins within each), else
// FolderArchived when a root collides with an archived project. Every path, asked and stored,
// is compared in canonical form (CanonicalFolder), so a link made under another spelling of
// the folder still matches.
//
// repositoryRoots holds the root of the repository the folders are in, and enclosing the
// roots of the repositories that one is nested in (a submodule's superproject). For a folder
// in a repository a link counts only when it lies at or below the repository's root or is
// itself one of the enclosing roots. Any other link above a repository says where the
// repository happens to sit: a project linked to a plain folder never takes the repositories
// below it, whether they were there when it was linked or came later.
//
// worktree holds the linked git worktree the folders are in, when the repository's main
// folder is elsewhere. A link found for folders then counts only when it lies inside that
// worktree: a link above it says where the worktree happens to sit, and the worktree belongs
// to its main repository.
func (s *Store) ProjectForFolders(folders, repositoryRoots, worktree, enclosing []string) (FolderMatch, error) {
	return readValue(s, func(db *sqlitedb.DB) (FolderMatch, error) {
		return s.matchFolders(db, folders, repositoryRoots, worktree, enclosing)
	})
}

// SaveCreatingProject saves draft into the project of folders, creating a project when there
// is none: linked to the first of repositoryRoots, or to plainFolder (empty for none) for a
// working folder that is in no repository. draft.ProjectID is ignored.
//
// The lookup, the creation and the insert run in one `BEGIN IMMEDIATE` transaction, so two
// sessions saving their first record at the same moment end up in one project: the second
// waits for the first to commit and then finds its project.
// The error is ErrorConflict when the root collides with an archived project; nothing is written.
func (s *Store) SaveCreatingProject(
	draft RecordDraft, folders, repositoryRoots, worktree, enclosing []string, plainFolder string,
) (RepositorySave, error) {
	checked, err := checkDraft(draft)
	if err != nil {
		return RepositorySave{}, err
	}
	first := plainFolder
	if len(repositoryRoots) > 0 {
		first = repositoryRoots[0]
	}
	if first == "" {
		return RepositorySave{}, invalid("No folder to link the project to.")
	}
	root, err := ProjectPath(canonicalFolder(first))
	if err != nil {
		return RepositorySave{}, err
	}
	var saved RepositorySave
	err = s.locked(func() error {
		var inserted insertOutcome
		err := s.writeLocked(func(db *sqlitedb.DB) (bool, error) {
			match, err := s.matchFolders(db, folders, repositoryRoots, worktree, enclosing)
			if err != nil {
				return false, err
			}
			created := false
			var project Project
			switch match.Kind {
			case FolderActive:
				project = match.Project
			case FolderArchived:
				return false, conflict(ArchivedMessage(match.Project, root))
			default:
				name, err := s.freeProjectName(db, root)
				if err != nil {
					return false, err
				}
				if project, err = s.insertProject(db, name, "", []string{root}); err != nil {
					return false, err
				}
				created = true
			}
			checked.projectID = project.ID
			var wrote bool
			if inserted, wrote, err = s.insertRecord(db, checked, s.label); err != nil {
				return false, err
			}
			saved.Project = project
			saved.CreatedProject = created
			return wrote || created, nil
		})
		if err != nil {
			return err
		}
		saved.Result, err = s.saveResult(inserted)
		return err
	})
	if err != nil {
		return RepositorySave{}, err
	}
	return saved, nil
}

// ArchivedMessage is the refusal for a repository whose project is archived.
func ArchivedMessage(project Project, root string) string {
	linked := ""
	if len(project.Paths) > 0 {
		linked = " and linked to " + project.Paths[0]
	}
	return fmt.Sprintf(
		"Project #%d \"%s\" is archived%s, so Troy does not create another project for %s. Unarchive it in the Troy app, or pass another project.",
		project.ID, project.Name, linked, root)
}

func (s *Store) matchFolders(db *sqlitedb.DB, folders, repositoryRoots, worktree, enclosing []string) (FolderMatch, error) {
	// Archived projects take part, so that the closest link decides: an archived project linked
	// to the repository is not skipped in favour of an active one linked to a folder above it.
	all, err := s.projectsOnly(db, true)
	if err != nil {
		return FolderMatch{}, err
	}
	claim := func(found Project) FolderMatch {
		if found.Status == ProjectArchived {
			return FolderMatch{Kind: FolderArchived, Project: found}
		}
		return FolderMatch{Kind: FolderActive, Project: found}
	}
	canonicalAll := func(paths []string) []string {
		canonical := make([]string, len(paths))
		for index, path := range paths {
			canonical[index] = canonicalFolder(path)
		}
		return canonical
	}
	inside := canonicalAll(worktree)
	roots := canonicalAll(repositoryRoots)
	outer := canonicalAll(enclosing)
	// The repository boundary: a link at or below the root, or the root of a repository
	// around it. Without a repository every link above the folder counts.
	reaches := func(link string) bool {
		if len(roots) == 0 {
			return true
		}
		for _, enclosingRoot := range outer {
			if hostPaths.same(enclosingRoot, link) {
				return true
			}
		}
		for _, root := range roots {
			if hostPaths.contains(root, link) {
				return true
			}
		}
		return false
	}
	// In a linked worktree only a link inside it claims the folder: a link above it says
	// where the worktree happens to sit, and the worktree belongs to its main repository.
	insideWorktree := func(link string) bool {
		for _, tree := range inside {
			if hostPaths.contains(tree, link) {
				return true
			}
		}
		return false
	}
	accepts := reaches
	if len(inside) > 0 {
		accepts = insideWorktree
	}
	for _, folder := range folders {
		if found, _, ok := closestLink(all, folder, accepts); ok {
			return claim(found), nil
		}
	}
	for _, root := range roots {
		if found, _, ok := closestLink(all, root, reaches); ok {
			return claim(found), nil
		}
	}
	if len(roots) == 0 {
		return FolderMatch{}, nil
	}
	type archivedLink struct {
		projectID int64
		path      string
	}
	archived, err := sqlitedb.Collect(db,
		"SELECT x.project_id, x.path FROM project_paths x JOIN projects p ON p.id = x.project_id WHERE p.status = 'archived' ORDER BY x.path",
		nil, func(row *sqlitedb.Row) archivedLink { return archivedLink{projectID: row.Int(), path: row.Text()} })
	if err != nil {
		return FolderMatch{}, err
	}
	// A folder inside the root would be split from its repository by a new project linked to
	// the root. (A link above the root that counts was found by the loops already.)
	for _, link := range archived {
		canonical := canonicalFolder(link.path)
		for _, root := range roots {
			if hostPaths.contains(root, canonical) {
				project, err := s.fetchProject(db, link.projectID)
				if err != nil {
					return FolderMatch{}, err
				}
				return FolderMatch{Kind: FolderArchived, Project: project}, nil
			}
		}
	}
	return FolderMatch{}, nil
}

// freeProjectName: the folder's name; when taken, "name (parent)"; then "name (parent) 2", "3", …
// Names are unique ignoring case, as insertProject checks.
//
// Korean folder names are stored as syllables (composeHangul), the form in which they are
// typed: macOS hands out the names of folders made in Finder as conjoining jamo, and the Swift
// version stored those. A name is taken in either form, so that a project an earlier version
// named as jamo does not get a second one that looks the same.
func (s *Store) freeProjectName(db *sqlitedb.DB, root string) (string, error) {
	folder := composeHangul(hostPaths.lastComponent(root))
	parent := composeHangul(hostPaths.lastComponent(hostPaths.parent(root)))
	taken := func(name string) (bool, error) {
		return db.Exists("SELECT 1 FROM projects WHERE name = ? COLLATE NOCASE OR name = ? COLLATE NOCASE",
			name, decomposeHangul(name))
	}
	// Never longer than the limit, whatever the folder names: a long parent name is cut
	// inside the suffix rather than leaving no room.
	fit := func(base, suffix string) string {
		room := LimitProjectName - characterCount(suffix)
		if room >= 1 {
			return Prefix(base, room) + suffix
		}
		return Prefix(base+suffix, LimitProjectName)
	}
	// The top of a file system has no name of its own.
	isTop := func(name string) bool { return name == "" || name == "/" || hostPaths.isRoot(name) }
	trimmed := trimWhitespace(folder)
	base := trimmed
	if isTop(trimmed) {
		base = "project"
	}
	candidates := []string{fit(base, "")}
	qualified := fit(base, "")
	if !isTop(parent) {
		qualified = fit(base, " ("+parent+")")
	}
	if qualified != candidates[0] {
		candidates = append(candidates, qualified)
	}
	for _, name := range candidates {
		used, err := taken(name)
		if err != nil {
			return "", err
		}
		if !used {
			return name, nil
		}
	}
	for number := 2; ; number++ {
		name := fit(qualified, fmt.Sprintf(" %d", number))
		used, err := taken(name)
		if err != nil {
			return "", err
		}
		if !used {
			return name, nil
		}
	}
}
