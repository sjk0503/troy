package mcp

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/sjk0503/troy/internal/core"
	"github.com/sjk0503/troy/internal/usage"
)

// ToolRuntime is the server's working context: one store, the environment and the folder it
// runs in. The MCP tools and the `troy` command line both call these methods, so they print
// the same text.
type ToolRuntime struct {
	Store            *core.Store
	Environment      map[string]string
	WorkingDirectory string
	// Home is the person's home folder. Which folders may become a project on their own is
	// measured from it.
	Home string
	// Usage is what the running call reports about itself for the usage log. The server
	// passes a fresh note per tool call; on the command line it is filled and dropped.
	Usage *UsageNote
	// Now is the moment ages are printed from; nil means time.Now.
	Now func() time.Time
	// HolderEnded reports that the session holding records under an agent label has ended
	// (the session registry). nil knows nothing; texts then never say "session ended".
	HolderEnded func(label string) bool
}

// RuntimeOptions are what NewRuntime takes besides the store. The zero value is this
// process: its environment, the folder it runs in and the person's home folder.
type RuntimeOptions struct {
	// Environment by name; nil means the environment of this process.
	Environment map[string]string
	// WorkingDirectory; empty means CurrentDirectory().
	WorkingDirectory string
	// Home; empty means the person's home folder.
	Home string
	// Usage; nil means a note of its own.
	Usage *UsageNote
	// Now; nil means time.Now.
	Now func() time.Time
	// HolderEnded; nil knows nothing.
	HolderEnded func(label string) bool
}

// NewRuntime makes the working context for one store.
func NewRuntime(store *core.Store, options RuntimeOptions) *ToolRuntime {
	runtime := &ToolRuntime{
		Store: store, Environment: options.Environment, WorkingDirectory: options.WorkingDirectory,
		Home: options.Home, Usage: options.Usage, Now: options.Now, HolderEnded: options.HolderEnded,
	}
	if runtime.Environment == nil {
		runtime.Environment = processEnvironment()
	}
	if runtime.WorkingDirectory == "" {
		runtime.WorkingDirectory = CurrentDirectory()
	}
	if runtime.Home == "" {
		runtime.Home = core.HomeDir()
	}
	if runtime.Usage == nil {
		runtime.Usage = NewUsageNote()
	}
	return runtime
}

func (r *ToolRuntime) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

// seen is the point of view the texts of this call are written from.
func (r *ToolRuntime) seen() Seen { return Seen{Now: r.now(), Ended: r.HolderEnded} }

// CurrentDirectory is the folder the process runs in. On macOS and Linux it prefers `$PWD`
// when that names the same folder, so a linked path the person typed keeps matching the
// folder linked to a project. On Windows it is the working directory of the process.
func CurrentDirectory() string {
	// os.Getwd is exactly that rule: `$PWD` when it is absolute and is the same folder as
	// ".", except on Windows.
	directory, err := os.Getwd()
	if err != nil {
		return ""
	}
	return directory
}

// RecordIDs reads record numbers typed on a command line: `42`, `#42`, `42,43`.
func RecordIDs(words []string) ([]int64, error) {
	return recordIDsFrom(JSONString(strings.Join(words, " ")), "id", 20)
}

// MARK: Project resolution

// project resolves an explicit reference, else `$TROY_PROJECT`, else (with useDirectory) the
// project linked to the working folder.
func (r *ToolRuntime) project(reference string, useDirectory bool) (core.Project, error) {
	// Without the folder fallback the caller is about to write: only an id or an exact name will do.
	exact := !useDirectory
	if named := r.named(reference); named != "" {
		return r.projectNamed(named, exact)
	}
	if !useDirectory {
		summaries, err := r.Store.Projects(false)
		if err != nil {
			return core.Project{}, err
		}
		listing := "There are no projects yet; create one with troy_new_project."
		if len(summaries) > 0 {
			listing = "Projects: " + projectListing(summaries) + "."
		}
		return core.Project{}, toolError(`"project" is required: an id or a name. %s Call troy_context first to see which project this folder belongs to.`, listing)
	}
	state, err := r.folderState(r.WorkingDirectory)
	if err != nil {
		return core.Project{}, err
	}
	if state.kind == folderProject {
		return state.project, nil
	}
	missing, err := r.notFound(state, r.WorkingDirectory)
	if err != nil {
		return core.Project{}, err
	}
	return core.Project{}, unlinkedFolder(missing, state)
}

// projectListing is `#1 atlas, #2 notes`.
func projectListing(summaries []core.ProjectSummary) string {
	names := make([]string, len(summaries))
	for index, summary := range summaries {
		names[index] = fmt.Sprintf("#%d %s", summary.Project.ID, summary.Project.Name)
	}
	return strings.Join(names, ", ")
}

// named is the argument when given, else `$TROY_PROJECT`, trimmed. Empty when neither is set.
func (r *ToolRuntime) named(reference string) string {
	if name := trimmed(reference); name != "" {
		return name
	}
	return trimmed(environmentValue(r.Environment, "TROY_PROJECT"))
}

// projectNamed: a value that names a folder is a folder; anything else is an id or a name.
func (r *ToolRuntime) projectNamed(reference string, exactName bool) (core.Project, error) {
	if folder, ok := folderReference(reference); ok {
		return r.linkedProject(folder)
	}
	return r.Store.ResolveProject(reference, "", exactName)
}

// unlinkedFolder is the not-found error for the working folder, with what to do about it. A
// folder that holds projects is not to be linked: a project there would take every plain
// folder below it.
func unlinkedFolder(missing *core.Error, state folderState) error {
	if state.kind == folderOutside && state.refusal == HoldsProjects {
		return toolError("%s Pass \"project\": an id or a name.", missing.Message)
	}
	return toolError("%s Pass \"project\", or link this folder with troy_new_project.", missing.Message)
}

// explicitProject resolves an explicit reference or `$TROY_PROJECT` only. ok is false when
// neither is set.
func (r *ToolRuntime) explicitProject(reference string) (project core.Project, ok bool, err error) {
	named := r.named(reference)
	if named == "" {
		return core.Project{}, false, nil
	}
	project, err = r.projectNamed(named, false)
	return project, err == nil, err
}

// projectForWorkingDirectory returns the project linked to the working folder: the folder or
// its closest linked ancestor, also with links resolved, else the folder's repository root.
func (r *ToolRuntime) projectForWorkingDirectory() (core.Project, error) {
	return r.linkedProject(r.WorkingDirectory)
}

func (r *ToolRuntime) linkedProject(folder string) (core.Project, error) {
	state, err := r.folderState(folder)
	if err != nil {
		return core.Project{}, err
	}
	if state.kind == folderProject {
		return state.project, nil
	}
	missing, err := r.notFound(state, folder)
	if err != nil {
		return core.Project{}, err
	}
	return core.Project{}, missing
}

// notFound is the error for a folder without a project, built from its state. Nothing
// re-resolves the folder by a plain ancestor lookup: that would ignore the worktree rule and
// could name the project of a folder the repository merely sits in.
func (r *ToolRuntime) notFound(state folderState, folder string) (*core.Error, error) {
	summaries, err := r.Store.Projects(false)
	if err != nil {
		return nil, err
	}
	listing := "There are no active projects yet."
	if len(summaries) > 0 {
		listing = "Active projects: " + projectListing(summaries) + "."
	}
	shown := normalized(folder)
	var message string
	switch {
	case state.kind == folderArchived:
		message = fmt.Sprintf("No active project for %s: it belongs to project #%d \"%s\", which is archived. Unarchive it in the Troy app, or pass another project. %s",
			shown, state.project.ID, state.project.Name, listing)
	case state.kind == folderUndetermined:
		message = fmt.Sprintf("No project is linked to %s. %s %s", shown, listing, undeterminedMessage(state.worktree))
	case state.kind == folderOutside && state.refusal == HoldsProjects:
		message = fmt.Sprintf("No project is linked to %s, and Troy does not create one here: %s. %s", shown, holdsProjectsReason, listing)
	default:
		message = fmt.Sprintf("No project is linked to %s. %s", shown, listing)
	}
	return core.NewError(core.ErrorNotFound, message), nil
}

// PendingFolder is a folder whose first save creates its project, with what the lookup was
// made with, so that the write repeats exactly the same lookup.
type PendingFolder struct {
	// Root is the folder the project will be linked to, in its canonical spelling: the
	// repository root, or the folder itself when it is in no repository.
	Root            string
	IsRepository    bool
	Folders         []string
	RepositoryRoots []string
	Worktree        []string
	Enclosing       []string
}

type folderStateKind int

const (
	// A project claims the folder.
	folderProject folderStateKind = iota
	// No project yet, and the first save creates it.
	folderPending
	// The folder belongs to an archived project.
	folderArchived
	// A linked worktree whose main repository git could not name.
	folderUndetermined
	// In no repository, and not a folder Troy makes a project for on its own.
	folderOutside
)

// folderState is what a folder maps to.
type folderState struct {
	kind folderStateKind
	// project: for folderProject and folderArchived.
	project core.Project
	// pending: for folderPending.
	pending PendingFolder
	// root: for folderArchived, the folder the archived project stands in the way of.
	root string
	// worktree: for folderUndetermined.
	worktree string
	// refusal: for folderOutside.
	refusal Refusal
}

// folderState is the one place a folder is resolved. Whether the folder is in a linked
// worktree is read from its `.git` file, never from git, so git's answer can only add the
// main repository, never change which link claims the folder.
func (r *ToolRuntime) folderState(folder string) (folderState, error) {
	found := findRepository(folder, true, r.Home)
	var worktree []string
	if tree, ok := linkedWorktree(folder); ok {
		worktree = []string{tree}
	}
	var roots, enclosing []string
	// A `.git` file git did not answer for that is no linked worktree (a submodule, a
	// separate git dir) is still a repository, so its folder is the boundary for the links
	// above it. Nothing is created for it while git cannot name its root.
	if found.kind == repositoryRoot || (found.kind == repositoryUndetermined && len(worktree) == 0) {
		roots = []string{core.CanonicalFolder(found.folder)}
		for _, outer := range enclosingRepositories(found.folder, r.Home) {
			enclosing = append(enclosing, core.CanonicalFolder(outer))
		}
	}
	match, err := r.Store.ProjectForFolders([]string{folder}, roots, worktree, enclosing)
	if err != nil {
		return folderState{}, err
	}
	switch match.Kind {
	case core.FolderActive:
		return folderState{kind: folderProject, project: match.Project}, nil
	case core.FolderArchived:
		root := folder
		if len(roots) > 0 {
			root = roots[0]
		}
		return folderState{kind: folderArchived, project: match.Project, root: root}, nil
	}
	switch found.kind {
	case repositoryRoot:
		return folderState{kind: folderPending, pending: PendingFolder{
			Root: roots[0], IsRepository: true, Folders: []string{folder}, RepositoryRoots: roots,
			Worktree: worktree, Enclosing: enclosing,
		}}, nil
	case repositoryUndetermined:
		return folderState{kind: folderUndetermined, worktree: found.folder}, nil
	}
	// A linked worktree whose main folder is the home folder or the top of a file system, or
	// whose `.git` file git cannot read: links above it still do not count.
	if len(worktree) > 0 {
		return folderState{kind: folderUndetermined, worktree: worktree[0]}, nil
	}
	// In no repository: the folder itself is the project, where Troy takes it for one.
	if refusal := plainFolderRefusal(folder, r.Home); refusal != NoRefusal {
		return folderState{kind: folderOutside, refusal: refusal}, nil
	}
	return folderState{kind: folderPending, pending: PendingFolder{
		Root: core.CanonicalFolder(folder), IsRepository: false, Folders: []string{folder},
	}}, nil
}

func undeterminedMessage(worktree string) string {
	return worktree + " is a git worktree whose main repository Troy could not determine, so Troy does not create a project for it on its own. Link one with troy_new_project and its \"path\"."
}

// MARK: Reading

// Context is the reply of `troy_context`: the state of the project reference names, of
// `$TROY_PROJECT`, or of the working folder. With options.SessionStart the caller is the
// session-start hook; see ContextText. For a resumed session (options.ResumedAfter) the text
// is empty when nothing changed since the pause began.
func (r *ToolRuntime) Context(reference string, options ContextOptions) (string, error) {
	var project core.Project
	// Nothing named means the working folder. A named folder is treated the same way: an
	// agent told to start with troy_context often passes the folder it is in, and an error
	// there (seen in a real Codex session) reads as "Troy is not set up" when the truth is
	// "nothing saved yet". A name or an id that matches nothing stays an error.
	name := r.named(reference)
	folder, isFolder := r.WorkingDirectory, true
	if name != "" {
		folder, isFolder = folderReference(name)
	}
	if isFolder {
		state, err := r.folderState(folder)
		if err != nil {
			return "", err
		}
		switch state.kind {
		case folderProject:
			project = state.project
		case folderPending:
			r.Usage.Set("state", JSONString("pending"))
			// The hint was printed when the session started, and nothing was saved since.
			if options.ResumedAfter != nil {
				return "", nil
			}
			summaries, err := r.Store.Projects(false)
			if err != nil {
				return "", err
			}
			projects := make([]core.Project, len(summaries))
			for index, summary := range summaries {
				projects[index] = summary.Project
			}
			return PendingText(state.pending.Root, state.pending.IsRepository, projects), nil
		default:
			missing, err := r.notFound(state, folder)
			if err != nil {
				return "", err
			}
			if name == "" {
				return "", unlinkedFolder(missing, state)
			}
			return "", missing
		}
	} else {
		found, err := r.project(reference, true)
		if err != nil {
			return "", err
		}
		project = found
	}
	overview, err := r.Store.Overview(project.ID, true)
	if err != nil {
		return "", err
	}
	r.Usage.setProject(project.ID)
	r.Usage.Set("state", JSONString("project"))
	r.Usage.Set("records", JSONInt(int64(overview.Stats.Records)))
	r.Usage.Set("doing", JSONInt(int64(overview.Stats.Doing)))
	r.Usage.Set("advisories", JSONInt(int64(len(overview.Collisions))))
	if since := options.ResumedAfter; since != nil {
		if !r.changedSince(overview, *since) {
			r.Usage.Set("unchanged", JSONBool(true))
			return "", nil
		}
	}
	text, listed := ContextText(overview, r.seen(), options)
	r.Usage.Set("ids", loggedIDs(listed))
	return text, nil
}

// changedSince says whether anything the project's state shows may have changed after since:
// the project itself (its name), a record of the project written, or a link created that
// touches a record the state lists. When it cannot tell (a read fails), it says yes: printing
// the state again costs less than a session that works from an old one. A record moved into
// or out of the project keeps its updated_at, and deleted records and removed links leave no
// trace: the store cannot be asked about those yet (core.Store has no such question).
func (r *ToolRuntime) changedSince(overview core.ProjectOverview, since time.Time) bool {
	if overview.Project.UpdatedAt.After(since) {
		return true
	}
	if last := overview.Stats.LastActivity; last != nil && last.After(since) {
		return true
	}
	// Links: every record the state lists, and the records the blocked ones wait on.
	seen := map[int64]bool{}
	var listed []int64
	note := func(records ...core.RecordSummary) {
		for _, record := range records {
			if !seen[record.ID] {
				seen[record.ID] = true
				listed = append(listed, record.ID)
			}
		}
	}
	note(overview.Doing...)
	note(overview.Ready...)
	for _, blocked := range overview.Blocked {
		note(blocked.Record)
		note(blocked.WaitingOn...)
	}
	note(overview.Decisions...)
	note(overview.Recent...)
	for _, id := range listed {
		links, err := r.Store.Links(id)
		if err != nil {
			return true
		}
		for _, link := range links {
			if link.Link.CreatedAt.After(since) {
				return true
			}
		}
	}
	return false
}

// loggedIDs is record numbers for the usage log: at most usage.MaxLoggedIDs of them.
func loggedIDs(ids []int64) JSON {
	ids = usage.LoggedIDs(ids)
	if ids == nil {
		ids = []int64{}
	}
	return JSONFrom(ids)
}

// hitIDs is the records of search hits, in their order.
func hitIDs(hits []core.SearchHit) []int64 {
	ids := make([]int64, len(hits))
	for index, hit := range hits {
		ids[index] = hit.Record.ID
	}
	return ids
}

// sessionProject is the project this session works in, as `troy_context` without arguments
// picks it: `$TROY_PROJECT` when set, else the project of the working folder. ok is false
// when there is none.
func (r *ToolRuntime) sessionProject() (project core.Project, ok bool) {
	if r.named("") != "" {
		project, ok, _ = r.explicitProject("")
		return project, ok
	}
	project, err := r.projectForWorkingDirectory()
	return project, err == nil
}

// moveTarget is the project a record is moved to: an id or the exact name, and nothing
// looser. A move by a number that is no project's id, a half-typed name or a folder that
// happens to be linked would put the record somewhere nobody meant, so each of these is
// refused instead.
func (r *ToolRuntime) moveTarget(reference string) (core.Project, error) {
	var found core.Project
	// A number, negative ones included, is only ever an id: a project that happens to be
	// named "99" is reached by its own id.
	digits := strings.TrimPrefix(reference, "-")
	if digits != "" && strings.IndexFunc(digits, func(r rune) bool { return r < '0' || r > '9' }) < 0 {
		var match core.Project
		id, err := strconv.ParseInt(reference, 10, 64)
		if err == nil {
			match, err = r.Store.Project(id)
		}
		if err != nil {
			summaries, err := r.Store.Projects(false)
			if err != nil {
				return core.Project{}, err
			}
			listing := "There are no active projects."
			if len(summaries) > 0 {
				listing = "Projects: " + projectListing(summaries) + "."
			}
			return core.Project{}, toolError("No project #%s, so nothing was changed. %s", reference, listing)
		}
		found = match
	} else {
		// The store's own rule for what one name is (the rule that keeps names unique), so
		// two names it tells apart are never taken for each other here.
		match, err := r.Store.ResolveProject(reference, "", true)
		if err != nil {
			return core.Project{}, err
		}
		found = match
	}
	if found.Status != core.ProjectActive {
		return core.Project{}, toolError("Project #%d \"%s\" is archived, so nothing is moved into it. Unarchive it in the Troy app first.", found.ID, found.Name)
	}
	return found, nil
}

// Search is the reply of `troy_search`. reference, tag, kinds and statuses may be empty;
// limit is brought between 1 and 50.
func (r *ToolRuntime) Search(
	query, reference string, allProjects bool, kinds []core.RecordKind, statuses []core.RecordStatus, tag string, limit int,
) (string, error) {
	text := trimmed(query)
	if text == "" {
		return "", toolError(`"query" must not be empty, for example query: "export markdown".`)
	}
	limit = min(max(limit, 1), 50)
	var projectID *int64
	scope := "all projects"
	if !allProjects {
		// A folder's project does not exist before its first save, so a search that names
		// the folder has nothing to look in. That is an answer, not an error: agents search
		// before they save, and an error there reads as "Troy is not set up".
		if folder, ok := folderReference(r.named(reference)); ok {
			state, err := r.folderState(folder)
			if err != nil {
				return "", err
			}
			if state.kind == folderPending {
				r.Usage.Set("state", JSONString("pending"))
				r.Usage.Set("hits", JSONInt(0))
				r.Usage.Set("all", JSONBool(false))
				r.Usage.Set("more", JSONBool(false))
				return SearchPendingText(text, state.pending.Root, state.pending.IsRepository), nil
			}
		}
		explicit, named, err := r.explicitProject(reference)
		if err != nil {
			return "", err
		}
		if named {
			projectID = &explicit.ID
			scope = fmt.Sprintf("project #%d %s", explicit.ID, explicit.Name)
		} else if linked, err := r.projectForWorkingDirectory(); err == nil {
			projectID = &linked.ID
			scope = fmt.Sprintf("project #%d %s", linked.ID, linked.Name)
		}
	}
	hits, err := r.Store.Search(core.SearchQuery{
		Text: text, ProjectID: projectID, Kinds: kinds, Statuses: statuses, Tag: tag, Limit: limit + 1,
	})
	if err != nil {
		return "", err
	}
	more := len(hits) > limit
	if more {
		hits = hits[:limit]
	}
	r.Usage.ProjectID = projectID
	r.Usage.Set("hits", JSONInt(int64(len(hits))))
	r.Usage.Set("all", JSONBool(projectID == nil))
	r.Usage.Set("more", JSONBool(more))
	r.Usage.Set("ids", loggedIDs(hitIDs(hits)))
	return SearchText(hits, text, scope, more, limit, r.seen()), nil
}

// Read is the reply of `troy_read`: the records in full. maxChars nil is 8,000 characters
// per body; it is brought between 200 and 100,000.
func (r *ToolRuntime) Read(ids []int64, maxChars *int) (string, error) {
	budget := 8_000
	if maxChars != nil {
		budget = *maxChars
	}
	budget = min(max(budget, 200), 100_000)
	names := map[int64]string{}
	var blocks []string
	found, foreign := 0, 0
	projectIDs := map[int64]bool{}
	if ids == nil {
		ids = []int64{}
	}
	r.Usage.Set("ids", JSONFrom(ids))
	defer func() {
		r.Usage.Set("found", JSONInt(int64(found)))
		r.Usage.Set("foreign", JSONInt(int64(foreign)))
		if len(projectIDs) == 1 {
			for id := range projectIDs {
				r.Usage.setProject(id)
			}
		}
	}()
	for _, id := range ids {
		detail, err := r.Store.Detail(id)
		if err != nil {
			if core.IsNotFound(err) {
				blocks = append(blocks, fmt.Sprintf("#%d does not exist.", id))
				continue
			}
			return "", err
		}
		found++
		projectID := detail.Record.ProjectID
		projectIDs[projectID] = true
		if _, known := names[projectID]; !known {
			names[projectID] = ""
			if project, err := r.Store.Project(projectID); err == nil {
				names[projectID] = project.Name
			}
		}
		var updatedBy *string
		if versions, err := r.Store.Versions(id, 1); err == nil && len(versions) > 0 {
			updatedBy = &versions[0].Actor
		}
		lastWriter := detail.Record.Source
		if updatedBy != nil && *updatedBy != "" {
			lastWriter = *updatedBy
		}
		if lastWriter != r.Store.Agent() {
			foreign++
		}
		name := names[projectID]
		blocks = append(blocks, RecordText(detail, &name, updatedBy, budget, r.seen()))
	}
	if found == 0 {
		return "", &ToolError{Message: strings.Join(blocks, "\n")}
	}
	return strings.Join(blocks, "\n\n---\n\n"), nil
}

// Projects is the reply of `troy_projects`.
func (r *ToolRuntime) Projects(includeArchived bool) (string, error) {
	list, err := r.Store.Projects(includeArchived)
	if err != nil {
		return "", err
	}
	var current *int64
	if project, err := r.projectForWorkingDirectory(); err == nil {
		current = &project.ID
	}
	r.Usage.Set("count", JSONInt(int64(len(list))))
	return ProjectsText(list, current, r.now()), nil
}

// MARK: Projects

// DefaultProjectFolder is the folder `troy_new_project` links by default: the repository
// root above the working folder (a linked worktree's main folder when git can name it), else
// the folder itself.
func (r *ToolRuntime) DefaultProjectFolder() string {
	// The home folder is not excluded here: NewProject refuses it with a message of its own.
	if found := findRepository(r.WorkingDirectory, false, r.Home); found.kind != repositoryNone {
		return found.folder
	}
	return r.WorkingDirectory
}

// NewProject is the reply of `troy_new_project`: it creates a project, linked to path or,
// when that is empty, to DefaultProjectFolder().
func (r *ToolRuntime) NewProject(name, summary, path string) (string, error) {
	folder := trimmed(path)
	if folder != "" {
		absolute := joinFolder(r.WorkingDirectory, folder)
		if core.IsFolderReference(folder) {
			absolute = core.ExpandTilde(folder)
		}
		folder = resolved(absolute)
	}
	skippedHome := false
	skippedHolder := ""
	found := findRepository(r.WorkingDirectory, false, r.Home)
	if folder == "" && found.kind == repositoryUndetermined {
		// Linking the worktree itself would split the repository: its main folder may already
		// have a project, and a link inside a worktree wins over the main repository's.
		return "", toolError("%s is a git worktree whose main repository Troy could not determine, so troy_new_project does not link it on its own. Pass \"path\": the main repository's folder, or this worktree's folder if it should have a project of its own.", found.folder)
	}
	if folder == "" {
		candidate := r.DefaultProjectFolder()
		// Compared as the file system spells them: the home folder reached through a link is
		// still the home folder.
		spelled := core.CanonicalFolder(candidate)
		switch {
		case core.IsRootFolder(spelled) || core.SamePath(spelled, core.CanonicalFolder(r.Home)):
			skippedHome = true
		case found.kind == repositoryNone && plainFolderRefusal(candidate, r.Home) == HoldsProjects:
			// Not linked without being asked to: a project here would take every plain folder below it.
			skippedHolder = candidate
		default:
			folder = candidate
		}
	}
	var paths []string
	if folder != "" {
		paths = []string{folder}
	}
	project, err := r.Store.CreateProject(name, summary, paths)
	if err != nil {
		return "", err
	}
	r.Usage.setProject(project.ID)
	r.Usage.Set("created_project", JSONBool(true))
	text := fmt.Sprintf("Created project #%d \"%s\"", project.ID, project.Name)
	switch {
	case len(project.Paths) > 0:
		text += ", linked to " + project.Paths[0] + "."
	case skippedHome:
		text += ". It is not linked to a folder, because the working folder is your home folder; pass path to link one."
	case skippedHolder != "":
		text += ". It is not linked to a folder, because " + skippedHolder + " holds projects rather than being one; pass path to link a folder."
	default:
		text += "."
	}
	return text + fmt.Sprintf(" Use \"project\": %d in troy_save.", project.ID), nil
}
