package core

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
)

// Tests/TroyCoreTests/ProjectTests.swift (ProjectTests, RepositoryProjectTests,
// ProjectNameLengthTests and CanonicalPathTests)

func TestProject_NameIsUniqueIgnoringCase(t *testing.T) {
	store := memoryStore(t, "")
	troy := must(store.CreateProject("Troy", "", nil))(t)
	_, err := store.CreateProject("troy", "", nil)
	expect(t, wantKind(t, err, ErrorConflict) == fmt.Sprintf("A project named \"troy\" already exists (#%d).", troy.ID), "%v", err)
	_, err = store.CreateProject("   ", "", nil)
	expect(t, wantKind(t, err, ErrorInvalid) == "Project name must not be empty.", "%v", err)
	_, err = store.CreateProject("a\x00b", "", nil)
	expect(t, wantKind(t, err, ErrorInvalid) == "Project name must not contain the character U+0000.", "%v", err)
	_, err = store.CreateProject(strings.Repeat("x", 121), "", nil)
	expect(t, wantKind(t, err, ErrorInvalid) == "Project name is 121 characters long; the limit is 120.", "%v", err)
	_, err = store.CreateProject("ok", strings.Repeat("s", 5001), nil)
	expect(t, wantKind(t, err, ErrorInvalid) == "Project summary is 5001 characters long; the limit is 5000.", "%v", err)
	other := must(store.CreateProject("Other", "", nil))(t)
	_, err = store.UpdateProject(other.ID, ProjectPatch{Name: Ptr("TROY")})
	expect(t, wantKind(t, err, ErrorConflict) == fmt.Sprintf("A project named \"TROY\" already exists (#%d).", troy.ID), "%v", err)
	expect(t, must(store.UpdateProject(other.ID, ProjectPatch{Name: Ptr("OTHER")}))(t).Name == "OTHER", "a rename that only changes the case")
	// Names are trimmed, and a name that is taken stays taken with spaces round it.
	_, err = store.CreateProject("  Troy \n", "", nil)
	wantKind(t, err, ErrorConflict)
	expect(t, must(store.CreateProject("  Spaced  ", "  a summary \n", nil))(t).Name == "Spaced", "the name is trimmed")
}

func TestProject_LinkedPathsAreNormalizedAndExclusive(t *testing.T) {
	store := memoryStore(t, "")
	a := must(store.CreateProject("a", "", []string{osPath("/work/a/"), osPath("/work/a/../a2")}))(t)
	expect(t, sameStrings(a.Paths, []string{osPath("/work/a"), osPath("/work/a2")}), "paths %v", a.Paths)
	_, err := store.CreateProject("b", "", []string{osPath("/work/a")})
	message := wantKind(t, err, ErrorConflict)
	expect(t, strings.Contains(message, fmt.Sprintf("#%d a", a.ID)), "%s", message)
	expect(t, message == fmt.Sprintf("The folder %s is already linked to project #%d a.", osPath("/work/a"), a.ID), "%s", message)
	// Nothing was created by the failed call.
	expect(t, len(must(store.Projects(false))(t)) == 1, "the failed call left a project")
	b := must(store.CreateProject("b", "", []string{osPath("/work/b")}))(t)
	_, err = store.UpdateProject(b.ID, ProjectPatch{Paths: Ptr([]string{osPath("/work/b"), osPath("/work/a2")})})
	wantKind(t, err, ErrorConflict)
	expect(t, sameStrings(must(store.UpdateProject(b.ID, ProjectPatch{Paths: Ptr([]string{osPath("/work/c")})}))(t).Paths, []string{osPath("/work/c")}), "b moved to /work/c")
	expect(t, sameStrings(must(store.UpdateProject(a.ID, ProjectPatch{Paths: Ptr([]string{osPath("/work/b")})}))(t).Paths, []string{osPath("/work/b")}), "a took the folder b left")
	_, err = store.CreateProject("rel", "", []string{"relative"})
	expect(t, wantKind(t, err, ErrorInvalid) == "\"relative\" is not an absolute path. Use a full path such as "+hostPaths.example()+".", "%v", err)
	// The same folder twice is linked once, and a project without folders has an empty list.
	twice := must(store.CreateProject("twice", "", []string{osPath("/work/t"), osPath("/work/t/"), osPath("/work/./t")}))(t)
	expect(t, sameStrings(twice.Paths, []string{osPath("/work/t")}), "paths %v", twice.Paths)
	none := must(store.CreateProject("none", "", nil))(t)
	expect(t, none.Paths != nil && len(none.Paths) == 0, "%#v", none.Paths)
	cleared := must(store.UpdateProject(twice.ID, ProjectPatch{Paths: Ptr([]string{})}))(t)
	expect(t, cleared.Paths != nil && len(cleared.Paths) == 0, "%#v", cleared.Paths)
}

func TestProject_UpdateAndStatus(t *testing.T) {
	store := memoryStore(t, "")
	project := must(store.CreateProject("p", "first", nil))(t)
	updated := must(store.UpdateProject(project.ID, ProjectPatch{Summary: Ptr("second"), Status: Ptr(ProjectArchived)}))(t)
	expect(t, updated.Summary == "second", "summary %q", updated.Summary)
	expect(t, updated.Status == ProjectArchived, "status %s", updated.Status)
	expect(t, updated.UpdatedAt.After(project.UpdatedAt), "updatedAt did not move")
	expect(t, updated.CreatedAt.Equal(project.CreatedAt), "createdAt moved")
	expect(t, len(must(store.Projects(false))(t)) == 0, "an archived project is listed")
	expect(t, len(must(store.Projects(true))(t)) == 1, "the archived project is missing")
	_, err := store.Project(999)
	expect(t, wantKind(t, err, ErrorNotFound) == "No project #999.", "%v", err)
	_, err = store.UpdateProject(999, ProjectPatch{Name: Ptr("x")})
	wantKind(t, err, ErrorNotFound)
	_, err = store.UpdateProject(project.ID, ProjectPatch{Status: Ptr(ProjectStatus("paused"))})
	wantKind(t, err, ErrorInvalid)
	// A patch that changes nothing writes nothing.
	signals := store.SignalsPosted()
	same := must(store.UpdateProject(project.ID, ProjectPatch{Summary: Ptr("second"), Status: Ptr(ProjectArchived), Name: Ptr("p"), Paths: Ptr([]string{})}))(t)
	expect(t, same.UpdatedAt.Equal(updated.UpdatedAt) && store.SignalsPosted() == signals, "an unchanged project was written")
	expect(t, !must(store.UpdateProject(project.ID, ProjectPatch{}))(t).UpdatedAt.After(updated.UpdatedAt), "an empty patch was written")
}

func TestProject_ProjectsSortByRecentActivityAndCarryStats(t *testing.T) {
	store := memoryStore(t, "a")
	quiet := makeProject(t, store, "quiet")
	busy := makeProject(t, store, "busy")
	add(t, store, busy, "one")
	add(t, store, busy, "two", RecordDraft{Status: StatusDoing})
	add(t, store, busy, "note", RecordDraft{Kind: KindNote})
	list := must(store.Projects(false))(t)
	if len(list) != 2 || list[0].Project.Name != "busy" || list[1].Project.Name != "quiet" {
		t.Fatalf("order: %+v", list)
	}
	stats := list[0].Stats
	expect(t, stats.Records == 3, "%d records", stats.Records)
	expect(t, stats.OpenTasks == 1, "%d open tasks", stats.OpenTasks)
	expect(t, stats.Doing == 1, "%d in progress", stats.Doing)
	expect(t, stats.LastActivity != nil, "no last activity")
	expect(t, must(store.Stats(quiet.ID))(t) == ProjectStats{}, "the stats of a project without records")
	expect(t, reflect.DeepEqual(must(store.Stats(busy.ID))(t), stats), "Stats and the list disagree")
	_, err := store.Stats(999)
	wantKind(t, err, ErrorNotFound)
}

func TestProject_ResolveByIdNameSubstringAndAmbiguity(t *testing.T) {
	store := memoryStore(t, "")
	troy := must(store.CreateProject("Troy", "", nil))(t)
	web := must(store.CreateProject("troy-web-client", "", nil))(t)
	api := must(store.CreateProject("billing-api", "", nil))(t)
	old := must(store.CreateProject("legacy", "", nil))(t)
	must(store.UpdateProject(old.ID, ProjectPatch{Status: Ptr(ProjectArchived)}))(t)
	resolve := func(reference string) int64 { return must(store.ResolveProject(reference, "", false))(t).ID }

	expect(t, resolve(fmt.Sprint(api.ID)) == api.ID, "by id")
	expect(t, resolve("TROY") == troy.ID, "by name, without case")
	expect(t, resolve("billing") == api.ID, "by the start of a name")
	expect(t, resolve("web") == web.ID, "by a part of a name")
	expect(t, resolve("  web \n") == web.ID, "trimmed")
	// An archived project can be named explicitly.
	expect(t, resolve("legacy") == old.ID, "an archived project by its name")
	expect(t, resolve(fmt.Sprint(old.ID)) == old.ID, "an archived project by its id")
	// …but a fragment does not match archived projects.
	_, err := store.ResolveProject("legac", "", false)
	wantKind(t, err, ErrorNotFound)

	_, err = store.ResolveProject("i", "", false)
	message := wantKind(t, err, ErrorInvalid)
	expect(t, strings.Contains(message, fmt.Sprintf("#%d billing-api", api.ID)), "%s", message)
	// The list is in the order of the projects: most recently active first.
	expect(t, message == fmt.Sprintf("\"i\" matches more than one project: #%d billing-api, #%d troy-web-client. Use the id or the exact name.", api.ID, web.ID), "%s", message)

	_, err = store.ResolveProject("nothing", "", false)
	message = wantKind(t, err, ErrorNotFound)
	expect(t, strings.Contains(message, fmt.Sprintf("#%d Troy", troy.ID)), "%s", message)
	expect(t, strings.Contains(message, fmt.Sprintf("#%d troy-web-client", web.ID)), "%s", message)
	expect(t, !strings.Contains(message, "legacy"), "an archived project is offered: %s", message)
	expect(t, message == fmt.Sprintf("No project matches \"nothing\". Active projects: #%d billing-api, #%d troy-web-client, #%d Troy.", api.ID, web.ID, troy.ID), "%s", message)

	// A number is an id and nothing else.
	_, err = store.ResolveProject("42", "", false)
	expect(t, strings.HasPrefix(wantKind(t, err, ErrorNotFound), "No project #42. Active projects: "), "%v", err)
	numbered := must(store.CreateProject("release-42", "", nil))(t)
	_, err = store.ResolveProject("42", "", false)
	wantKind(t, err, ErrorNotFound)
	expect(t, resolve("release-4") == numbered.ID, "a name that holds digits")
	named := must(store.CreateProject("2026", "", nil))(t)
	expect(t, resolve("2026") == named.ID, "a project that is named like a number, when no project has that id")

	// With exactName a fragment is not enough, and the error offers what was close.
	_, err = store.ResolveProject("web", "", true)
	expect(t, wantKind(t, err, ErrorNotFound) == fmt.Sprintf("No project is named \"web\". Closest: #%d troy-web-client. Use the id or the exact name.", web.ID), "%v", err)
	_, err = store.ResolveProject("zzz", "", true)
	expect(t, strings.HasPrefix(wantKind(t, err, ErrorNotFound), "No project is named \"zzz\". Active projects: "), "%v", err)
	expect(t, must(store.ResolveProject("troy-WEB-client", "", true))(t).ID == web.ID, "the exact name, without case")
	expect(t, must(store.ResolveProject(fmt.Sprint(web.ID), "", true))(t).ID == web.ID, "the id")

	// Accents do not stand in the way of a fragment.
	cafe := must(store.CreateProject("Café Señor", "", nil))(t)
	expect(t, resolve("cafe") == cafe.ID && resolve("SENOR") == cafe.ID, "a fragment without the accents")

	empty := memoryStore(t, "")
	_, err = empty.ResolveProject("anything", "", false)
	expect(t, wantKind(t, err, ErrorNotFound) == "No project matches \"anything\". There are no active projects yet.", "%v", err)
	_, err = empty.ResolveProject("", "", false)
	expect(t, wantKind(t, err, ErrorNotFound) == "No project given and no folder to match. There are no active projects yet.", "%v", err)
}

func TestProject_ResolveByDirectoryPicksLongestLinkedPath(t *testing.T) {
	store := memoryStore(t, "")
	mono := must(store.CreateProject("mono", "", []string{osPath("/work/mono")}))(t)
	web := must(store.CreateProject("web", "", []string{osPath("/work/mono/packages/web")}))(t)
	other := must(store.CreateProject("other", "", []string{osPath("/work/mon")}))(t)
	resolve := func(directory string) int64 { return must(store.ResolveProject("", osPath(directory), false))(t).ID }
	expect(t, resolve("/work/mono") == mono.ID, "the linked folder itself")
	expect(t, resolve("/work/mono/tools/x") == mono.ID, "a folder below it")
	expect(t, resolve("/work/mono/packages/web/src/") == web.ID, "the closest link wins")
	expect(t, resolve("/work/mon/x") == other.ID, "a folder whose name starts the same")
	// /work/mono-two is not below /work/mono or /work/mon.
	_, err := store.ResolveProject("", osPath("/work/mono-two"), false)
	message := wantKind(t, err, ErrorNotFound)
	expect(t, strings.Contains(message, fmt.Sprintf("#%d mono", mono.ID)), "%s", message)
	expect(t, strings.HasPrefix(message, "No project is linked to "+osPath("/work/mono-two")+". Active projects: "), "%s", message)
	_, err = store.ResolveProject("", "", false)
	expect(t, strings.HasPrefix(wantKind(t, err, ErrorNotFound), "No project given and no folder to match. Active projects: "), "%v", err)
	// A folder that is not an absolute path matches nothing.
	_, err = store.ResolveProject("", "relative/folder", false)
	expect(t, strings.HasPrefix(wantKind(t, err, ErrorNotFound), "No project given and no folder to match."), "%v", err)
	// An archived project is not picked by directory.
	must(store.UpdateProject(web.ID, ProjectPatch{Status: Ptr(ProjectArchived)}))(t)
	expect(t, resolve("/work/mono/packages/web/src") == mono.ID, "an archived project was picked")
}

func TestProject_DeleteRemovesEverythingAndKeepsTheIndexConsistent(t *testing.T) {
	store := memoryStore(t, "a")
	doomed := makeProject(t, store, "doomed", osPath("/work/doomed"))
	keeper := makeProject(t, store, "keeper")
	a := add(t, store, doomed, "alpha record", RecordDraft{Body: "searchable words here"})
	b := add(t, store, doomed, "beta record", RecordDraft{Parent: &a.ID})
	k := add(t, store, keeper, "keeper record", RecordDraft{Body: "searchable words here too"})
	link(t, store, k.ID, a.ID, RelatesTo)
	update(t, store, a.ID, RecordPatch{Title: Ptr("alpha renamed")})
	expect(t, countSQL(t, store, "SELECT count(*) FROM record_versions") > 0, "no version to delete")

	check(t, store.DeleteProject(doomed.ID))
	_, err := store.Project(doomed.ID)
	wantKind(t, err, ErrorNotFound)
	_, err = store.Record(b.ID)
	wantKind(t, err, ErrorNotFound)
	expect(t, countSQL(t, store, "SELECT count(*) FROM records") == 1, "records stayed")
	expect(t, countSQL(t, store, "SELECT count(*) FROM links") == 0, "links stayed")
	expect(t, countSQL(t, store, "SELECT count(*) FROM record_versions") == 0, "versions stayed")
	expect(t, countSQL(t, store, "SELECT count(*) FROM project_paths") == 0, "linked folders stayed")
	runSQL(t, store, "INSERT INTO records_fts(records_fts) VALUES('integrity-check')")
	expect(t, sameIDs(hitIDs(must(store.Search(SearchQuery{Text: "searchable"}))(t)), []int64{k.ID}), "the index kept deleted records")
	expect(t, len(must(store.Links(k.ID))(t)) == 0, "the keeper is still linked")
	expect(t, wantKind(t, store.DeleteProject(doomed.ID), ErrorNotFound) == fmt.Sprintf("No project #%d.", doomed.ID), "deleting twice")
}

// MARK: The first save in a repository creates its project (Store.SaveCreatingProject).

func noteDraft(title string) RecordDraft {
	return RecordDraft{ProjectID: 0, Kind: KindNote, Title: title}
}

// paths turns the made-up folders of a test into the spelling of this system.
func paths(list ...string) []string {
	converted := make([]string, len(list))
	for index, path := range list {
		converted[index] = osPath(path)
	}
	return converted
}

func wantMatch(t *testing.T, store *Store, match FolderMatch, kind FolderMatchKind, projectID int64) {
	t.Helper()
	if match.Kind != kind {
		t.Errorf("the folder match is %v, want %v (project #%d %q)", match.Kind, kind, match.Project.ID, match.Project.Name)
		return
	}
	if kind == FolderNone {
		expect(t, match.Project.ID == 0, "a project with no match: %+v", match.Project)
		return
	}
	expect(t, reflect.DeepEqual(match.Project, must(store.Project(projectID))(t)), "matched project #%d %q, want #%d", match.Project.ID, match.Project.Name, projectID)
}

func TestRepositoryProject_FirstSaveCreatesTheProjectAndLaterSavesReuseIt(t *testing.T) {
	store := memoryStore(t, "")
	first := must(store.SaveCreatingProject(noteDraft("One"), paths("/work/dev/app/Sources"), paths("/work/dev/app"), nil, nil, ""))(t)
	expect(t, first.CreatedProject, "the first save did not create the project")
	expect(t, first.Project.Name == "app", "name %q", first.Project.Name)
	expect(t, sameStrings(first.Project.Paths, paths("/work/dev/app")), "paths %v", first.Project.Paths)
	expect(t, first.Result.Record.ProjectID == first.Project.ID, "the record is in project #%d", first.Result.Record.ProjectID)
	second := must(store.SaveCreatingProject(noteDraft("Two"), paths("/work/dev/app"), paths("/work/dev/app"), nil, nil, ""))(t)
	expect(t, !second.CreatedProject, "the second save created a project")
	expect(t, second.Project.ID == first.Project.ID, "the second save went to project #%d", second.Project.ID)
	expect(t, len(must(store.Projects(false))(t)) == 1, "more than one project")
	// The folder's own link wins over the repository root.
	nested := must(store.CreateProject("inner", "", paths("/work/dev/app/inner")))(t)
	third := must(store.SaveCreatingProject(noteDraft("Three"), paths("/work/dev/app/inner/x"), paths("/work/dev/app"), nil, nil, ""))(t)
	expect(t, third.Project.ID == nested.ID && !third.CreatedProject, "%+v", third.Project)
	// One signal for the save that also made the project.
	fresh := memoryStore(t, "")
	must(fresh.SaveCreatingProject(noteDraft("One"), nil, paths("/work/dev/app"), nil, nil, ""))(t)
	expect(t, fresh.SignalsPosted() == 1, "%d signals", fresh.SignalsPosted())
}

func TestRepositoryProject_TakenNamesGetTheParentFolderThenANumber(t *testing.T) {
	store := memoryStore(t, "")
	must(store.CreateProject("APP", "", nil))(t)
	save := func(title, root string) string {
		return must(store.SaveCreatingProject(noteDraft(title), nil, paths(root), nil, nil, ""))(t).Project.Name
	}
	expect(t, save("a", "/one/dev/app") == "app (dev)", "the parent folder is added")
	expect(t, save("b", "/two/dev/app") == "app (dev) 2", "then a number")
	expect(t, save("c", "/three/dev/app") == "app (dev) 3", "and the next number")
	// A root right below / has no parent name to add.
	must(store.CreateProject("top", "", nil))(t)
	expect(t, save("d", "/top") == "top 2", "a folder right below the root")
}

func TestRepositoryProject_AnArchivedProjectIsNeverDuplicated(t *testing.T) {
	for _, c := range [][2]string{{"/work/app", "/work/app"}, {"/work/app/sub", "/work/app"}} {
		linked, root := osPath(c[0]), osPath(c[1])
		store := memoryStore(t, "")
		old := must(store.CreateProject("old", "", []string{linked}))(t)
		must(store.UpdateProject(old.ID, ProjectPatch{Status: Ptr(ProjectArchived)}))(t)
		wantMatch(t, store, must(store.ProjectForFolders([]string{root}, []string{root}, nil, nil))(t), FolderArchived, old.ID)
		_, err := store.SaveCreatingProject(noteDraft("x"), []string{root}, []string{root}, nil, nil, "")
		message := wantKind(t, err, ErrorConflict)
		expect(t, strings.Contains(message, fmt.Sprintf("#%d \"old\" is archived", old.ID)), "%s", message)
		expect(t, strings.Contains(message, "Unarchive it in the Troy app"), "%s", message)
		want := fmt.Sprintf("Project #%d \"old\" is archived and linked to %s, so Troy does not create another project for %s. Unarchive it in the Troy app, or pass another project.", old.ID, linked, root)
		expect(t, message == want, "%s", message)
		expect(t, len(must(store.Projects(true))(t)) == 1, "a second project was made")
		expect(t, len(must(store.List(RecordQuery{}))(t)) == 0, "a record was saved")
	}
	// Without a root there is nothing to collide with.
	store := memoryStore(t, "")
	wantMatch(t, store, must(store.ProjectForFolders(paths("/elsewhere"), nil, nil, nil))(t), FolderNone, 0)
	expect(t, ArchivedMessage(Project{ID: 7, Name: "bare"}, "/r") ==
		"Project #7 \"bare\" is archived, so Troy does not create another project for /r. Unarchive it in the Troy app, or pass another project.", "a project without folders")
}

// A link above a repository says where the repository happens to sit. It counts only when
// it is the root of a repository around this one; a plain folder's project never takes the
// repositories below it, whether it is active or archived.
func TestRepositoryProject_ALinkAboveARepositoryCountsOnlyAsAnEnclosingRepository(t *testing.T) {
	store := memoryStore(t, "")
	above := must(store.CreateProject("above", "", paths("/work")))(t)
	match := func(folder, root string, enclosing ...string) FolderMatch {
		var roots []string
		if root != "" {
			roots = paths(root)
		}
		return must(store.ProjectForFolders(paths(folder), roots, nil, paths(enclosing...)))(t)
	}
	wantMatch(t, store, match("/work/app/src", "/work/app"), FolderNone, 0)
	wantMatch(t, store, match("/work/app/src", "/work/app", "/work"), FolderActive, above.ID)
	// A plain folder below the link has no boundary and belongs to it.
	wantMatch(t, store, match("/work/notes/2026", ""), FolderActive, above.ID)
	// A link inside the repository, or on its root, counts as before, and the closest one wins.
	inner := must(store.CreateProject("inner", "", paths("/work/app/tools")))(t)
	wantMatch(t, store, match("/work/app/tools/x", "/work/app"), FolderActive, inner.ID)
	wantMatch(t, store, match("/work/app/tools/x", "/work/app", "/work"), FolderActive, inner.ID)
	// Between a link that does not count and an enclosing root further up, the root is taken.
	between := must(store.CreateProject("between", "", paths("/work/area")))(t)
	wantMatch(t, store, match("/work/area/lib", "/work/area/lib", "/work"), FolderActive, above.ID)
	wantMatch(t, store, match("/work/area/docs", ""), FolderActive, between.ID)

	must(store.UpdateProject(above.ID, ProjectPatch{Status: Ptr(ProjectArchived)}))(t)
	wantMatch(t, store, match("/work/app", "/work/app"), FolderNone, 0)
	wantMatch(t, store, match("/work/app", "/work/app", "/work"), FolderArchived, above.ID)
	saved := must(store.SaveCreatingProject(noteDraft("x"), paths("/work/app"), paths("/work/app"), nil, nil, ""))(t)
	expect(t, saved.CreatedProject && sameStrings(saved.Project.Paths, paths("/work/app")), "%+v", saved.Project)
	_, err := store.SaveCreatingProject(noteDraft("y"), paths("/work/web"), paths("/work/web"), nil, paths("/work"), "")
	wantKind(t, err, ErrorConflict)
}

// In a linked worktree only a link inside it claims the folder.
func TestRepositoryProject_InAWorktreeOnlyALinkInsideItCounts(t *testing.T) {
	store := memoryStore(t, "")
	sits := must(store.CreateProject("where the worktree sits", "", paths("/work/trees")))(t)
	main := must(store.CreateProject("main", "", paths("/work/app")))(t)
	worktree := paths("/work/trees/feature")
	// The link above the worktree is passed over, and the main repository's root is found.
	wantMatch(t, store, must(store.ProjectForFolders(paths("/work/trees/feature/src"), paths("/work/app"), worktree, nil))(t), FolderActive, main.ID)
	// Without the worktree the folder would belong to the project it sits in.
	wantMatch(t, store, must(store.ProjectForFolders(paths("/work/trees/feature/src"), nil, nil, nil))(t), FolderActive, sits.ID)
	// A link inside the worktree itself still wins.
	own := must(store.CreateProject("own", "", paths("/work/trees/feature")))(t)
	wantMatch(t, store, must(store.ProjectForFolders(paths("/work/trees/feature/src"), paths("/work/app"), worktree, nil))(t), FolderActive, own.ID)
}

// A working folder in no repository gets its project the same way, linked to the folder the
// caller names.
func TestRepositoryProject_APlainFolderGetsItsProjectOnTheFirstSave(t *testing.T) {
	store := memoryStore(t, "")
	_, err := store.SaveCreatingProject(noteDraft("x"), paths("/place/dev/cs"), nil, nil, nil, "")
	expect(t, wantKind(t, err, ErrorInvalid) == "No folder to link the project to.", "%v", err)
	first := must(store.SaveCreatingProject(noteDraft("One"), paths("/place/dev/cs"), nil, nil, nil, osPath("/place/dev/cs")))(t)
	expect(t, first.CreatedProject && first.Project.Name == "cs" && sameStrings(first.Project.Paths, paths("/place/dev/cs")), "%+v", first.Project)
	// A folder below it finds that project instead of making its own.
	second := must(store.SaveCreatingProject(noteDraft("Two"), paths("/place/dev/cs/notes"), nil, nil, nil, osPath("/place/dev/cs/notes")))(t)
	expect(t, !second.CreatedProject && second.Project.ID == first.Project.ID, "%+v", second.Project)
	// An archived project on a folder below does not block the folder above: no repository is split.
	below := must(store.CreateProject("old", "", paths("/place/dev/ws/old")))(t)
	must(store.UpdateProject(below.ID, ProjectPatch{Status: Ptr(ProjectArchived)}))(t)
	third := must(store.SaveCreatingProject(noteDraft("Three"), paths("/place/dev/ws"), nil, nil, nil, osPath("/place/dev/ws")))(t)
	expect(t, third.CreatedProject && third.Project.Name == "ws", "%+v", third.Project)
	// One on the folder itself or above it claims the folder, and nothing is created beside it.
	must(store.UpdateProject(third.Project.ID, ProjectPatch{Status: Ptr(ProjectArchived)}))(t)
	_, err = store.SaveCreatingProject(noteDraft("Four"), paths("/place/dev/ws/new"), nil, nil, nil, osPath("/place/dev/ws/new"))
	message := wantKind(t, err, ErrorConflict)
	expect(t, strings.Contains(message, "\"ws\" is archived"), "%s", message)
	expect(t, len(must(store.Projects(true))(t)) == 3, "a project was made beside the archived one")
}

func TestRepositoryProject_AFailedRecordLeavesNoProjectBehind(t *testing.T) {
	store := memoryStore(t, "")
	bad := noteDraft("Linked to nothing")
	bad.Links = []LinkDraft{{To: 999, Relation: RelatesTo}}
	_, err := store.SaveCreatingProject(bad, nil, paths("/work/app"), nil, nil, "")
	wantKind(t, err, ErrorNotFound)
	expect(t, len(must(store.Projects(false))(t)) == 0, "the project stayed")
	expect(t, store.SignalsPosted() == 0, "a failed save signalled a change")
	// A draft that is refused is refused before any folder is looked at.
	_, err = store.SaveCreatingProject(noteDraft("   "), nil, nil, nil, nil, "")
	expect(t, wantKind(t, err, ErrorInvalid) == "Title must not be empty.", "%v", err)
}

func TestRepositoryProject_ConcurrentFirstSavesEndUpInOneProject(t *testing.T) {
	temp := newTempDir(t)
	temp.store("setup/0")
	count := 8
	stores := make([]*Store, count)
	for index := range stores {
		stores[index] = temp.store(fmt.Sprintf("agent/%d", index))
	}
	var lock sync.Mutex
	var saves []RepositorySave
	var failures []string
	var saving sync.WaitGroup
	start := make(chan struct{})
	for index := range stores {
		saving.Add(1)
		go func(index int) {
			defer saving.Done()
			<-start
			saved, err := stores[index].SaveCreatingProject(
				RecordDraft{Kind: KindNote, Title: fmt.Sprintf("Note %d", index)}, paths("/race/app"), paths("/race/app"), nil, nil, "")
			lock.Lock()
			defer lock.Unlock()
			if err != nil {
				failures = append(failures, err.Error())
				return
			}
			saves = append(saves, saved)
		}(index)
	}
	close(start)
	saving.Wait()
	expect(t, len(failures) == 0, "failures: %v", failures)
	projects := map[int64]bool{}
	created := 0
	for _, saved := range saves {
		projects[saved.Project.ID] = true
		if saved.CreatedProject {
			created++
		}
	}
	expect(t, len(projects) == 1, "%d projects", len(projects))
	expect(t, created == 1, "%d saves say they created the project", created)
	verify := temp.store("check/0")
	expect(t, len(must(verify.Projects(false))(t)) == 1, "projects in the file")
	expect(t, len(must(verify.List(RecordQuery{}))(t)) == count, "records in the file")
}

func TestProjectNameLength_LongFolderNamesNeverTrapAndStayWithinTheLimit(t *testing.T) {
	store := memoryStore(t, "")
	longParent := strings.Repeat("p", 200)
	longFolder := strings.Repeat("f", 200)
	roots := []string{
		"/x/" + longParent + "/app", // the parent alone is longer than the limit
		"/x/" + longParent + "/app", // same name again: needs the parent and a number
		"/y/" + strings.Repeat("q", 118) + "/app",
		"/z/" + longParent + "/" + longFolder,
		"/w/" + longParent + "/" + longFolder,
		"/v/" + longParent + "/" + longFolder,
	}
	names := map[string]bool{}
	for index, root := range roots {
		// The same root twice is the same project; make each root distinct by its first folder.
		if index == 1 {
			root += "-two"
		}
		saved := must(store.SaveCreatingProject(noteDraft(fmt.Sprintf("n%d", index)), nil, paths(root), nil, nil, ""))(t)
		expect(t, characterCount(saved.Project.Name) <= LimitProjectName, "a name of %d characters", characterCount(saved.Project.Name))
		expect(t, saved.Project.Name != "", "an empty name")
		names[strings.ToLower(saved.Project.Name)] = true
	}
	expect(t, len(names) == len(roots), "%d names for %d roots", len(names), len(roots))
	// A taken name with a parent longer than the limit still gets a free name.
	must(store.CreateProject("lib", "", nil))(t)
	saved := must(store.SaveCreatingProject(noteDraft("m"), nil, paths("/u/"+longParent+"/lib"), nil, nil, ""))(t)
	expect(t, characterCount(saved.Project.Name) <= LimitProjectName, "a name of %d characters", characterCount(saved.Project.Name))
	// A name is never cut in the middle of a character.
	korean := strings.Repeat("가", 130)
	saved = must(store.SaveCreatingProject(noteDraft("k"), nil, paths("/k/"+korean), nil, nil, ""))(t)
	expect(t, saved.Project.Name == strings.Repeat("가", LimitProjectName), "a long Korean folder name: %d characters", characterCount(saved.Project.Name))
}

// MARK: Canonical paths

func TestCanonicalPath_ASymlinkSpellingIsTheSameFolder(t *testing.T) {
	base := newTempDir(t).folder
	realFolder := filepath.Join(base, "real")
	check(t, os.MkdirAll(realFolder, 0o755))
	linked := filepath.Join(base, "link")
	if err := os.Symlink(realFolder, linked); err != nil {
		t.Skipf("this system does not let the test make a symlink: %v", err)
	}
	expect(t, canonicalFolder(filepath.Join(linked, "sub")) == filepath.Join(realFolder, "sub"), "%q", canonicalFolder(filepath.Join(linked, "sub")))
	store := memoryStore(t, "")
	project := must(store.CreateProject("Real", "", []string{linked}))(t)
	// The link is stored as it was given; it is made canonical when it is compared.
	expect(t, sameStrings(project.Paths, []string{linked}), "stored as %v", project.Paths)
	expect(t, must(store.ResolveProject("", filepath.Join(realFolder, "x"), false))(t).ID == project.ID, "the real spelling does not find the project")
	// The other spelling cannot be linked to a second project.
	_, err := store.CreateProject("Other", "", []string{realFolder})
	expect(t, wantKind(t, err, ErrorConflict) == fmt.Sprintf("The folder %s is already linked to project #%d Real.", realFolder, project.ID), "%v", err)
	saved := must(store.SaveCreatingProject(noteDraft("x"), []string{realFolder}, []string{realFolder}, nil, nil, ""))(t)
	expect(t, saved.Project.ID == project.ID && !saved.CreatedProject, "%+v", saved.Project)
	// A project made by a first save is created under the canonical spelling.
	fresh := memoryStore(t, "")
	created := must(fresh.SaveCreatingProject(noteDraft("y"), []string{linked}, []string{linked}, nil, nil, ""))(t)
	expect(t, created.CreatedProject && sameStrings(created.Project.Paths, []string{realFolder}) && created.Project.Name == "real", "%+v", created.Project)
}

func TestCanonicalPath_ACaseVariantIsTheSameFolderOnACaseInsensitiveVolume(t *testing.T) {
	base := newTempDir(t).folder
	upper := filepath.Join(base, "TROY")
	check(t, os.MkdirAll(upper, 0o755))
	lower := filepath.Join(base, "troy")
	if _, err := os.Stat(lower); err != nil {
		t.Skip("this volume tells names apart by case, so the two spellings are two folders")
	}
	expect(t, canonicalFolder(lower) == upper, "%q", canonicalFolder(lower))
	store := memoryStore(t, "")
	project := must(store.CreateProject("Upper", "", []string{upper}))(t)
	saved := must(store.SaveCreatingProject(noteDraft("x"), []string{lower}, []string{lower}, nil, nil, ""))(t)
	expect(t, saved.Project.ID == project.ID && !saved.CreatedProject, "%+v", saved.Project)
	_, err := store.CreateProject("Lower", "", []string{lower})
	wantKind(t, err, ErrorConflict)
}

func TestCanonicalPath_AMissingFolderKeepsItsTypedRest(t *testing.T) {
	expect(t, canonicalFolder(osPath("/no/such/place/")) == osPath("/no/such/place"), "%q", canonicalFolder(osPath("/no/such/place/")))
	temporary := canonicalFolder(os.TempDir())
	expect(t, canonicalFolder(filepath.Join(os.TempDir(), "troy-none-1", "a")) == filepath.Join(temporary, "troy-none-1", "a"),
		"%q", canonicalFolder(filepath.Join(os.TempDir(), "troy-none-1", "a")))
}
