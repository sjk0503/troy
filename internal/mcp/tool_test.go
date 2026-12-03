package mcp

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/sjk0503/troy/internal/core"
)

// Port of Tests/TroyMCPTests/ToolTests.swift.

type args = map[string]any

func archive(t *testing.T, store *core.Store, id int64) {
	t.Helper()
	must(store.UpdateProject(id, core.ProjectPatch{Status: core.Ptr(core.ProjectArchived)}))(t)
}

// MARK: Happy paths

func TestToolProjectsAndNewProject(t *testing.T) {
	repo := fixedPath("tmp", "troy-tests", "repo")
	h := newHarness(t, harnessOptions{workingDirectory: repo})
	created := h.ok("troy_new_project", args{"name": "Atlas", "summary": "Maps", "path": repo})
	hasPrefix(t, created, `Created project #1 "Atlas", linked to `+repo+`.`)
	listing := h.ok("troy_projects", nil)
	contains(t, listing, "1 project:")
	contains(t, listing, "#1 Atlas: 0 records")
	contains(t, listing, "← this folder")
	contains(t, listing, "folders: "+repo)
	duplicate := h.fails("troy_new_project", args{"name": "atlas"})
	contains(t, duplicate, "already exists")
	contains(t, h.ok("troy_projects", args{"include_archived": true}), "Atlas")
}

func TestToolNewProjectDefaultsToTheGitRoot(t *testing.T) {
	// The folders as they were typed: a project made on request is linked under that spelling.
	root := filepath.Join(t.TempDir(), "troy-git")
	nested := filepath.Join(root, "Sources", "Deep")
	check(t, os.MkdirAll(nested, 0o755))
	check(t, os.MkdirAll(filepath.Join(root, ".git"), 0o755))
	check(t, os.WriteFile(filepath.Join(root, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0o644))
	h := newHarness(t, harnessOptions{workingDirectory: nested})
	contains(t, h.ok("troy_new_project", args{"name": "Rooted"}), "linked to "+normalized(root)+".")
	// Without a .git above, the folder itself is linked.
	plain := filepath.Join(t.TempDir(), "troy-plain")
	check(t, os.MkdirAll(plain, 0o755))
	other := newHarness(t, harnessOptions{store: h.store, workingDirectory: plain})
	contains(t, other.ok("troy_new_project", args{"name": "Plain"}), "linked to "+normalized(plain)+".")
}

func TestToolSaveReadAndContext(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	project := h.newProject("Core")
	parent := h.save(project, "task", "Rewrite the store", nil)
	saved := h.ok("troy_save", args{
		"project": project, "kind": "task", "title": "Add the export command", "body": "Write Markdown.",
		"tags": list{"cli", "export"}, "paths": list{"Sources/TroyCLI"}, "parent": parent,
	})
	// The reply does not repeat the title, and its links are on the same line.
	equal(t, saved, `Saved #2 [task/open] in project #1 Core. Linked: part of #1.`)

	read := h.ok("troy_read", args{"ids": list{2}})
	hasPrefix(t, read, "#2 [task/open] Add the export command\n")
	contains(t, read, "project #1 Core; tags: cli, export; paths: Sources/TroyCLI; created ")
	contains(t, read, "Write Markdown.")
	contains(t, read, "Links:\n- part of #1 [task/open] Rewrite the store")

	context := h.ok("troy_context", args{"project": project})
	hasPrefix(t, context, "Project #1 \"Core\": 2 records, 2 open tasks, 0 in progress, last activity ")
	contains(t, context, "READY\n#1 Rewrite the store\n#2 Add the export command (part of #1)")
	lacks(t, context, "IN PROGRESS")
	lacks(t, context, "BLOCKED")
	hasSuffix(t, context, `Keep this current without being asked: troy_save {"project":1,…} each decision, finding and finished piece of work as it happens, and claim a task with troy_update before working on it. Read bodies with troy_read {"ids":[…]}.`)
}

func TestToolDecisionsAndRecentAppearInContext(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	project := h.newProject("Core")
	h.save(project, "decision", "All Swift, no dependencies", nil)
	h.save(project, "note", "Trigram misses two-character Korean words", nil)
	context := h.ok("troy_context", args{"project": project})
	contains(t, context, "DECISIONS IN EFFECT\n#1 All Swift, no dependencies (")
	contains(t, context, "RECENT\n#2 [note/open] Trigram misses two-character Korean words, 0m")
}

// Most sessions read nothing but this reply, so a recent record also says where its work
// is, and a record another one replaced is not offered as something to go by.
func TestToolRecentLinesNameTheirFilesAndLeaveOutReplacedRecords(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	project := h.newProject("Core")
	old := h.save(project, "decision", "Serve the guide under /docs", nil)
	h.save(project, "decision", "Give the guide a site of its own", args{"links": list{args{"to": old, "relation": "supersedes"}}})
	h.save(project, "result", "Wrote the handoff note", args{"paths": list{"docs/HANDOFF.md"}})
	h.save(project, "result", "Reworked the store", args{"paths": list{
		"Sources/TroyCore/Store+Overview.swift", "Sources/TroyCore/Store.swift", "Tests/TroyCoreTests/OverviewTests.swift",
	}})
	h.save(project, "note", "Nothing to point at", nil)
	context := h.ok("troy_context", args{"project": project})
	contains(t, context, "#3 [result/open] Wrote the handoff note, 0m, paths: docs/HANDOFF.md\n")
	// As many paths as fit in 60 characters, always the first, and how many are left.
	contains(t, context, "#4 [result/open] Reworked the store, 0m, paths: Sources/TroyCore/Store+Overview.swift +2\n")
	contains(t, context, "#5 [note/open] Nothing to point at, 0m\n")
	// The replaced decision is in neither list; reading it names what replaced it.
	lacks(t, context, fmt.Sprintf("\n#%d ", old))
	lacks(t, context, "superseded")
	contains(t, h.ok("troy_read", args{"ids": list{old}}), "superseded by #2")
}

// Work that moves to a project of its own takes its records along.
func TestToolARecordMovesToAnotherProject(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	from := h.newProject("Shop")
	to := h.newProject("Shop Docs")
	task := h.save(from, "task", "Write the upgrade guide", nil)
	note := h.save(from, "note", "The guide needs screenshots", nil)

	moved := h.ok("troy_update", args{"id": task, "project": to})
	equal(t, moved, fmt.Sprintf(`Updated #%d [task/open] "Write the upgrade guide": moved from project #%d Shop to #%d Shop Docs.`, task, from, to))
	expect(t, must(h.store.Record(task))(t).ProjectID == to, "the record is in the new project")
	contains(t, h.ok("troy_context", args{"project": to}), fmt.Sprintf("READY\n#%d Write the upgrade guide", task))
	lacks(t, h.ok("troy_context", args{"project": from}), fmt.Sprintf("\n#%d ", task))

	// By exact name, together with another change.
	renamed := h.ok("troy_update", args{"id": note, "project": "shop docs", "title": "The guide needs screenshots of every step"})
	contains(t, renamed, fmt.Sprintf("moved from project #%d Shop to #%d Shop Docs; title changed.", from, to))
	// Already there.
	hasPrefix(t, h.ok("troy_update", args{"id": note, "project": to}), fmt.Sprintf("No change to #%d", note))
	// A project that does not exist, or a name that is not exact, changes nothing.
	contains(t, h.fails("troy_update", args{"id": task, "project": 99, "title": "Lost"}), "No project #99")
	equal(t, must(h.store.Record(task))(t).Title, "Write the upgrade guide")
	contains(t, h.fails("troy_update", args{"id": task, "project": "Sho"}), "Use the id or the exact name")
}

// A move goes exactly where it was told to, or nowhere, and then nothing else in the call
// is applied either.
func TestToolAMoveNamesItsTargetExactly(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	from := h.newProject("Shop")
	digits := h.newProject("99")
	archived := h.newProject("Old shop")
	archive(t, h.store, archived)
	task := h.save(from, "task", "Write the upgrade guide", nil)

	// A number is an id and nothing else: there is no project #99, although one is named "99".
	contains(t, h.fails("troy_update", args{"id": task, "project": 99, "status": "done"}), "No project #99, so nothing was changed.")
	// Named and empty is a mistake, not "leave it where it is".
	contains(t, h.fails("troy_update", args{"id": task, "project": "  ", "status": "done"}), `"project" is empty, so nothing was changed.`)
	// A folder is not a name, and an archived project takes nothing.
	contains(t, h.fails("troy_update", args{"id": task, "project": "/tmp/shop", "status": "done"}), `No project is named "/tmp/shop"`)
	contains(t, h.fails("troy_update", args{"id": task, "project": archived, "status": "done"}), "is archived, so nothing is moved into it")
	record := must(h.store.Record(task))(t)
	expect(t, record.ProjectID == from && record.Status == core.StatusOpen, "nothing was changed: %+v", record.RecordSummary)
	// The project named "99" is reached by its id.
	contains(t, h.ok("troy_update", args{"id": task, "project": digits}), fmt.Sprintf("to #%d 99.", digits))
}

// Names are compared the way the store keeps them apart, and a negative number is still a number.
func TestToolAMoveTellsNamesApartAsTheStoreDoes(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	from := h.newProject("Shop")
	upper := h.newProject("Äpfel")
	lower := h.newProject("äpfel")
	minus := h.newProject("-1")
	expect(t, upper > 0 && lower > 0 && upper != lower, "two projects whose names differ in a letter outside ASCII")
	note := h.save(from, "note", "Which orchard", nil)
	contains(t, h.ok("troy_update", args{"id": note, "project": "Äpfel"}), fmt.Sprintf("to #%d Äpfel.", upper))
	contains(t, h.ok("troy_update", args{"id": note, "project": "äpfel"}), fmt.Sprintf("to #%d äpfel.", lower))
	contains(t, h.fails("troy_update", args{"id": note, "project": -1, "title": "Lost"}), "No project #-1, so nothing was changed.")
	record := must(h.store.Record(note))(t)
	expect(t, record.ProjectID == lower && record.Title == "Which orchard", "nothing was changed: %+v", record.RecordSummary)
	contains(t, h.ok("troy_update", args{"id": note, "project": minus}), fmt.Sprintf("to #%d -1.", minus))
}

// A task another session is working on is not moved out from under it, and a task that
// arrives where its files are being worked on says so.
func TestToolMovingRespectsClaimsAndReportsCollisions(t *testing.T) {
	store := memoryStore(t, "")
	a := newHarness(t, harnessOptions{store: store, environment: map[string]string{"TROY_AGENT": "codex/a1f"}})
	b := newHarness(t, harnessOptions{store: store, environment: map[string]string{"TROY_AGENT": "claude-code/9f2"}})
	from := a.newProject("Shop")
	to := a.newProject("Shop Docs")
	held := a.save(from, "task", "Write the upgrade guide", args{"status": "doing", "paths": list{"docs/guide.md"}})
	theirs := b.save(to, "task", "Restructure the docs", args{"status": "doing", "paths": list{"docs"}})

	refused := b.fails("troy_update", args{"id": held, "project": to, "title": "Mine now"})
	contains(t, refused, fmt.Sprintf("#%d is in progress by codex/a1f, claimed just now, so it stays in its project.", held))
	contains(t, refused, `pass "takeover": true if that session is gone.`)
	untouched := must(store.Record(held))(t)
	expect(t, untouched.ProjectID == from && untouched.Title == "Write the upgrade guide", "nothing was changed")

	moved := a.ok("troy_update", args{"id": held, "project": to})
	contains(t, moved, fmt.Sprintf("moved from project #%d Shop to #%d Shop Docs.", from, to))
	contains(t, moved, fmt.Sprintf("Watch out:\n- #%d [task/doing by claude-code/9f2, 0m] touches the same paths", theirs))
	holder := must(store.Record(held))(t).Assignee
	expect(t, holder != nil && *holder == "codex/a1f", "the claim stays with its holder")
}

// The eight places of RECENT go to records that still stand, however many were replaced.
func TestToolReplacedRecordsDoNotCrowdOutRecentOnes(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	project := h.newProject("Core")
	note := h.save(project, "note", "The handoff note", nil)
	links := list{}
	for index := 1; index <= 8; index++ {
		draft := h.save(project, "note", fmt.Sprintf("Draft %d", index), nil)
		links = append(links, args{"to": draft, "relation": "supersedes"})
	}
	h.save(project, "decision", "The final wording", args{"links": links})
	context := h.ok("troy_context", args{"project": project})
	contains(t, context, fmt.Sprintf("RECENT\n#%d [note/open] The handoff note", note))
	lacks(t, context, "Draft")
}

// Long paths do not push a cut reply over its budget.
func TestToolACutContextStaysWithinItsBudgetWithLongPaths(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	project := h.newProject("Long")
	long := strings.Repeat("deep/", 58) + "file.swift"
	for index := 1; index <= 8; index++ {
		h.save(project, "note", fmt.Sprintf("Note number %d with a reasonably long descriptive title to use up the space", index),
			args{"paths": list{long, "b.swift"}})
	}
	small := h.ok("troy_context", args{"project": project, "max_chars": 1_000})
	expect(t, characterCount(small) <= 1_000, "the reply is %d characters", characterCount(small))
	contains(t, small, "more not shown")
	// A first path longer than the limit is shown by its end.
	contains(t, small, ", paths: …")
	contains(t, small, "deep/file.swift +1")
}

// MARK: Project resolution

func TestToolSaveRequiresAProject(t *testing.T) {
	linked := fixedPath("tmp", "troy-tests", "linked")
	h := newHarness(t, harnessOptions{workingDirectory: linked})
	h.newProject("Alpha", linked)
	h.newProject("Beta")
	result := h.fails("troy_save", args{"kind": "note", "title": "No project"})
	contains(t, result, `"project" is required`)
	contains(t, result, "#1 Alpha")
	contains(t, result, "#2 Beta")
	contains(t, result, "troy_context")
	// The linked working folder does not count for writes.
	expect(t, len(must(h.store.List(core.RecordQuery{}))(t)) == 0, "nothing was saved")

	empty := newHarness(t, harnessOptions{})
	none := empty.fails("troy_save", args{"kind": "note", "title": "x"})
	contains(t, none, "no projects yet")
	contains(t, none, "troy_new_project")
}

func TestToolProjectFallbackOrder(t *testing.T) {
	store := memoryStore(t, "")
	sub := fixedPath("tmp", "troy-tests", "a", "sub")
	base := newHarness(t, harnessOptions{store: store, workingDirectory: sub})
	base.newProject("Alpha", fixedPath("tmp", "troy-tests", "a"))
	base.newProject("Beta", fixedPath("tmp", "troy-tests", "b"))

	// Working directory: the project whose folder contains it.
	hasPrefix(t, base.ok("troy_context", nil), `Project #1 "Alpha"`)
	// Environment beats the working directory.
	env := newHarness(t, harnessOptions{store: store, environment: map[string]string{"TROY_PROJECT": "Beta"}, workingDirectory: sub})
	hasPrefix(t, env.ok("troy_context", nil), `Project #2 "Beta"`)
	// The argument beats the environment.
	hasPrefix(t, env.ok("troy_context", args{"project": "Alpha"}), `Project #1 "Alpha"`)
	hasPrefix(t, env.ok("troy_context", args{"project": 1}), `Project #1 "Alpha"`)
	hasPrefix(t, env.ok("troy_context", args{"project": "#1"}), `Project #1 "Alpha"`)
	// Writes use the environment too.
	contains(t, env.ok("troy_save", args{"kind": "note", "title": "From env"}), "in project #2 Beta")
	// Nothing matches: the error lists the projects.
	lost := newHarness(t, harnessOptions{store: store, workingDirectory: fixedPath("tmp", "elsewhere")})
	miss := lost.fails("troy_context", nil)
	contains(t, miss, "Alpha")
	contains(t, miss, `Pass "project"`)
	contains(t, lost.fails("troy_context", args{"project": "Nope"}), "No project matches")
}

func TestToolSearchFallsBackToEveryProjectWhenNoneMatchesTheFolder(t *testing.T) {
	h := newHarness(t, harnessOptions{workingDirectory: fixedPath("tmp", "elsewhere")})
	one := h.newProject("One")
	h.save(one, "note", "Export notes", nil)
	contains(t, h.ok("troy_search", args{"query": "export"}), `1 result for "export" in all projects:`)
}

// MARK: Leniency

func TestToolIdsAndListsAreForgiving(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	project := h.newProject("Lenient")
	a := h.save(project, "task", "First", nil)
	b := h.save(project, "task", "Second", nil)
	c := h.save(project, "task", "Third", nil)
	hasPrefix(t, h.ok("troy_read", args{"ids": list{fmt.Sprintf("#%d", a)}}), fmt.Sprintf("#%d ", a))
	hasPrefix(t, h.ok("troy_read", args{"ids": float64(a)}), fmt.Sprintf("#%d ", a))
	contains(t, h.ok("troy_read", args{"ids": fmt.Sprintf("%d, #%d", a, b)}), "\n---\n")
	hasPrefix(t, h.ok("troy_read", args{"id": fmt.Sprintf(" %d ", c)}), fmt.Sprintf("#%d ", c))
	// Update with a string id, a float id and comma-separated tags.
	contains(t, h.ok("troy_update", args{"id": fmt.Sprintf("#%d", a), "tags": "x, y ,x"}), "tags: x, y")
	contains(t, h.ok("troy_update", args{"id": float64(b), "title": "Second!"}), "title changed")
	// Link with a list of targets, with a string target in it.
	link := h.ok("troy_link", args{"from": a, "to": list{b, fmt.Sprintf("#%d", c)}, "relation": "depends_on"})
	contains(t, link, fmt.Sprintf("Linked #%d depends on #%d", a, b))
	contains(t, link, fmt.Sprintf("Linked #%d depends on #%d", a, c))
	expect(t, len(must(h.store.Links(a))(t)) == 2, "two links were made")
	// A single target given as an id string, and a relation written with a space.
	contains(t, h.ok("troy_link", args{"from": b, "to": fmt.Sprintf("#%d", c), "relation": "relates to"}), fmt.Sprintf("Linked #%d relates to #%d", b, c))
	// The links shorthand: relation names as keys.
	linked := h.ok("troy_save", args{"project": "Lenient", "kind": "note", "title": "Shorthand", "links": list{args{"depends_on": list{a, b}}}})
	contains(t, linked, fmt.Sprintf("Linked: depends on #%d, depends on #%d.", a, b))
}

func TestToolBadArgumentsNameTheArgumentAndShowAnExample(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	project := h.newProject("Strict")
	id := h.fails("troy_update", args{"id": "abc", "status": "done"})
	contains(t, id, `"id"`)
	contains(t, id, "#42")
	contains(t, h.fails("troy_read", args{"ids": list{1.5}}), `"ids"`)
	kind := h.fails("troy_save", args{"project": project, "kind": "idea", "title": "x"})
	contains(t, kind, `"kind"`)
	contains(t, kind, "task, decision, note, result, prompt")
	contains(t, h.fails("troy_save", args{"project": project, "kind": "note", "title": "x", "status": "superseded"}), "supersedes")
	contains(t, h.fails("troy_save", args{"project": project, "kind": "note"}), `"title" is required`)
	unknown := h.fails("troy_save", args{"project": project, "kind": "note", "title": "x", "description": "oops"})
	contains(t, unknown, `"description"`)
	contains(t, unknown, "body")
	contains(t, h.fails("troy_update", args{"id": 1}), "Nothing to change")
	contains(t, h.fails("troy_link", args{"from": 1, "to": 2, "relation": "blocks"}), "part_of")
	many := list{}
	for index := 1; index <= 21; index++ {
		many = append(many, index)
	}
	contains(t, h.fails("troy_read", args{"ids": many}), "at most 20")
	contains(t, h.fails("troy_search", args{"query": "  "}), `"query"`)
}

// The exact words of every refusal an argument can get. (New with the port: the Swift tests
// pinned a part of each; an agent reads the whole sentence.)
func TestToolArgumentRefusalsInFull(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	project := h.newProject("Strict")
	h.save(project, "task", "One", nil)
	for _, refusal := range []struct {
		tool      string
		arguments args
		want      string
	}{
		{"troy_update", args{"id": "abc", "status": "done"}, `"id" must be a record number such as 42 or "#42"; got "abc".`},
		{"troy_update", args{"status": "done"}, `"id" is required: a record number such as 42 or "#42".`},
		{"troy_update", args{"id": 1}, `Nothing to change on #1. Pass at least one of: title, body, append, status, kind, tags, paths, project. Example: {"id": 1, "status": "doing"}.`},
		{"troy_update", args{"id": 1, "takeover": "maybe", "status": "done"}, `"takeover" must be true or false.`},
		{"troy_update", args{"id": 1, "tags": 5}, `"tags" must be a list of strings, for example tags: ["core", "swift"].`},
		{"troy_update", args{"id": 1, "paths": list{1}}, `"paths" must be a list of strings, for example paths: ["Sources/TroyCore"].`},
		{"troy_update", args{"id": 1, "title": list{}}, `"title" must be a string, for example title: "text".`},
		{"troy_read", args{"ids": list{1.5}}, `"ids" must be a record number such as 42 or "#42"; got 1.5.`},
		{"troy_read", args{"ids": list{}}, `"ids" needs at least one record number, for example ids: [42, 43].`},
		{"troy_read", args{}, `"ids" is required: record numbers such as [42, 43].`},
		{"troy_read", args{"ids": list{1}, "max_chars": "many"}, `"max_chars" must be a whole number, for example max_chars: 10.`},
		{"troy_save", args{"project": project, "kind": "idea", "title": "x"}, `"kind" must be one of: task, decision, note, result, prompt; got "idea".`},
		{"troy_save", args{"project": project, "title": "x"}, `"kind" is required: task, decision, note, result or prompt.`},
		{"troy_save", args{"project": project, "kind": "note"}, `"title" is required, for example title: "Add the export command".`},
		{"troy_save", args{"project": project, "kind": "note", "title": "x", "status": "Superseded"}, `"superseded" is not a status. Save or link the newer record with relation "supersedes" instead; the older one then counts as superseded.`},
		{"troy_save", args{"project": project, "kind": "note", "title": "x", "description": "oops", "Body": "y"}, `troy_save does not take "Body", "description". Arguments: project, kind, title, body, tags, paths, status, parent, links, records.`},
		{"troy_save", args{"project": true, "kind": "note", "title": "x"}, `"project" must be a project id or name, for example project: 3 or project: "troy".`},
		{"troy_save", args{"project": project, "kind": "note", "title": "x", "links": 5}, `"links" must be a list such as links: [{"to": 12, "relation": "depends_on"}].`},
		{"troy_save", args{"project": project, "kind": "note", "title": "x", "links": list{5}}, `Each item of "links" must be an object such as {"to": 12, "relation": "depends_on"}.`},
		{"troy_save", args{"project": project, "kind": "note", "title": "x", "links": list{args{"to": 1}}}, `Each item of "links" needs a "relation": part_of, depends_on, derived_from, supersedes, relates_to, conflicts_with.`},
		{"troy_save", args{"project": project, "kind": "note", "title": "x", "links": list{args{"blocks": 1}}}, `"links" must be one of: part_of, depends_on, derived_from, supersedes, relates_to, conflicts_with; got "blocks". Write links as links: [{"to": 12, "relation": "depends_on"}].`},
		{"troy_link", args{"from": 1, "to": 2, "relation": "blocks"}, `"relation" must be one of: part_of, depends_on, derived_from, supersedes, relates_to, conflicts_with; got "blocks".`},
		{"troy_link", args{"from": 1, "relation": "relates_to"}, `"to" is required: a record number or a list, for example to: [12, 13].`},
		{"troy_link", args{"from": 1, "to": 2}, `"relation" is required: part_of, depends_on, derived_from, supersedes, relates_to, conflicts_with.`},
		{"troy_search", args{"query": "  "}, `"query" must not be empty, for example query: "export markdown".`},
		{"troy_search", args{}, `"query" is required, for example query: "export markdown".`},
		{"troy_new_project", args{}, `"name" is required, for example name: "troy".`},
		{"troy_projects", args{"archived": true}, `troy_projects does not take "archived". Arguments: include_archived.`},
	} {
		equal(t, h.fails(refusal.tool, refusal.arguments), refusal.want)
	}
	many := list{}
	for index := 1; index <= 21; index++ {
		many = append(many, index)
	}
	equal(t, h.fails("troy_read", args{"ids": many}), `"ids" takes at most 20 records; got 21.`)
	// A number outside the bounds is brought to the nearest one where the tool says so.
	lacks(t, h.ok("troy_search", args{"query": "one", "limit": 500}), "now 500")
	hasPrefix(t, h.ok("troy_read", args{"ids": list{1}, "max_chars": 1}), "#1 ")
}

// MARK: Claims

func TestToolClaimIsRefusedAndTakeoverSucceeds(t *testing.T) {
	store := memoryStore(t, "")
	first := newHarness(t, harnessOptions{store: store, environment: map[string]string{"TROY_AGENT": "codex/a1f"}})
	second := newHarness(t, harnessOptions{store: store, environment: map[string]string{"TROY_AGENT": "claude-code/9f2"}})
	project := first.newProject("Claims")
	task := first.save(project, "task", "Contested", nil)
	contains(t, first.ok("troy_update", args{"id": task, "status": "doing"}), "[task/doing by codex/a1f, 0m]")

	refused := second.fails("troy_update", args{"id": task, "status": "doing"})
	contains(t, refused, fmt.Sprintf("#%d is in progress by codex/a1f, claimed just now.", task))
	contains(t, refused, `Pick other work, or pass "takeover": true if that session is gone.`)
	holder := must(store.Record(task))(t).Assignee
	expect(t, holder != nil && *holder == "codex/a1f", "the claim stays with its holder")

	taken := second.ok("troy_update", args{"id": task, "status": "doing", "takeover": true})
	contains(t, taken, "by claude-code/9f2")
	contains(t, taken, "took over from codex/a1f")
	holder = must(store.Record(task))(t).Assignee
	expect(t, holder != nil && *holder == "claude-code/9f2", "the claim went over")
}

func TestToolSuccessfulClaimListsAdvisories(t *testing.T) {
	store := memoryStore(t, "")
	first := newHarness(t, harnessOptions{store: store, environment: map[string]string{"TROY_AGENT": "codex/a1f"}})
	second := newHarness(t, harnessOptions{store: store, environment: map[string]string{"TROY_AGENT": "claude-code/9f2"}})
	project := first.newProject("Overlap")
	one := first.save(project, "task", "Rewrite export", args{"paths": list{"Sources/App"}})
	first.ok("troy_update", args{"id": one, "status": "doing"})
	two := second.save(project, "task", "Polish the menu", args{"paths": list{"Sources/App/Menu.swift"}})
	dependency := second.save(project, "task", "Needs the export", args{"links": list{args{"to": one, "relation": "depends_on"}}})

	claim := second.ok("troy_update", args{"id": two, "status": "doing"})
	contains(t, claim, "Watch out:")
	contains(t, claim, fmt.Sprintf("- #%d [task/doing by codex/a1f, 0m] touches the same paths: ", one))

	blocked := second.ok("troy_update", args{"id": dependency, "status": "doing"})
	contains(t, blocked, fmt.Sprintf("- depends on #%d [task/doing by codex/a1f, 0m], which is not finished", one))
}

func TestToolDoneAsksForAnOutcomeUnlessTextIsGiven(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	project := h.newProject("Done")
	bare := h.save(project, "task", "Bare", nil)
	documented := h.save(project, "task", "Documented", nil)
	replaced := h.save(project, "task", "Replaced", nil)
	note := h.save(project, "note", "Not a task", nil)

	reminder := h.ok("troy_update", args{"id": bare, "status": "done"})
	contains(t, reminder, fmt.Sprintf(`Updated #%d [task/done] "Bare": status open → done.`, bare))
	contains(t, reminder, "Add a one-line outcome")
	contains(t, reminder, fmt.Sprintf(`troy_update {"id":%d,"append":"Outcome: …"}`, bare))

	appended := h.ok("troy_update", args{"id": documented, "status": "done", "append": "Outcome: shipped."})
	lacks(t, appended, "outcome")
	contains(t, appended, "appended 17 characters")
	contains(t, must(h.store.Record(documented))(t).Body, "Outcome: shipped.")

	lacks(t, h.ok("troy_update", args{"id": replaced, "status": "done", "body": "All of it."}), "outcome")
	lacks(t, h.ok("troy_update", args{"id": note, "status": "done"}), "outcome")
	// Nothing changes the second time.
	hasPrefix(t, h.ok("troy_update", args{"id": bare, "status": "done"}), fmt.Sprintf("No change to #%d", bare))
}

// MARK: Saving

func TestToolIdenticalSaveIsDeduplicated(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	project := h.newProject("Dedupe")
	arguments := args{"project": project, "kind": "note", "title": "Same thing", "body": "Same body."}
	hasPrefix(t, h.ok("troy_save", arguments), "Saved #1")
	second := h.ok("troy_save", arguments)
	hasPrefix(t, second, "No second record was stored")
	equal(t, second, "No second record was stored: an identical one was just saved as #1 [note/open] in project #1 Dedupe.")
	expect(t, len(must(h.store.List(core.RecordQuery{}))(t)) == 1, "one record is stored")
}

func TestToolSaveShowsSimilarRecordsLinksAndAdvisories(t *testing.T) {
	store := memoryStore(t, "")
	a := newHarness(t, harnessOptions{store: store, environment: map[string]string{"TROY_AGENT": "codex/a1f"}})
	b := newHarness(t, harnessOptions{store: store, environment: map[string]string{"TROY_AGENT": "claude-code/9f2"}})
	project := a.newProject("Similar")
	epic := a.save(project, "task", "Native rewrite", nil)
	busy := a.save(project, "task", "Graph view", args{"paths": list{"Sources/TroyApp"}, "status": "doing"})
	existing := a.save(project, "task", "Add the export command", args{"body": "First version."})
	other := a.save(project, "decision", "Export format is Markdown", args{"tags": list{"export"}})

	text := b.ok("troy_save", args{
		"project": project, "kind": "task", "title": "Add the export command", "body": "Second take.",
		"paths": list{"Sources/TroyApp/Export.swift"}, "parent": epic,
		"links": list{args{"to": other, "relation": "relates_to", "note": "format"}},
	})
	contains(t, text, fmt.Sprintf("Linked: part of #%d, relates to #%d.", epic, other))
	contains(t, text, "Similar records already exist. Link them with troy_link, or reuse one instead of duplicating:")
	contains(t, text, fmt.Sprintf("- #%d [task/open] Add the export command (100%%, probably the same item)", existing))
	// Only similar records that score 0.45 or more are listed.
	for _, item := range must(store.Similar("Add the export command", nil, project, nil, 10))(t) {
		if item.Record.ID == other && item.Score >= 0.45 {
			contains(t, text, fmt.Sprintf("- #%d [decision/open] Export format is Markdown (", other))
		}
	}
	lacks(t, text, "(100%)")
	contains(t, text, fmt.Sprintf("Watch out:\n- #%d [task/doing by codex/a1f, 0m] touches the same paths: Sources/TroyApp/Export.swift", busy))
	// The record was written under the second server's label.
	id, err := strconv.ParseInt(strings.TrimPrefix(strings.Fields(text)[1], "#"), 10, 64)
	check(t, err)
	equal(t, must(store.Record(id))(t).Source, "claude-code/9f2")
}

func TestToolSaveCanClaimImmediately(t *testing.T) {
	h := newHarness(t, harnessOptions{environment: map[string]string{"TROY_AGENT": "codex/a1f"}})
	project := h.newProject("Now")
	contains(t, h.ok("troy_save", args{"project": project, "kind": "task", "title": "Start now", "status": "doing"}), "[task/doing by codex/a1f, 0m]")
}

// MARK: Context

func TestToolContextIsCutFromTheBottomAtASmallBudget(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	project := h.newProject("Big")
	h.save(project, "decision", "Decision that matters", nil)
	for index := 1; index <= 40; index++ {
		h.save(project, "task", fmt.Sprintf("Ready task number %d with a reasonably long descriptive title to use space", index), nil)
	}
	full := h.ok("troy_context", args{"project": project, "max_chars": 20_000})
	contains(t, full, "DECISIONS IN EFFECT")
	lacks(t, full, "not shown")

	small := h.ok("troy_context", args{"project": project, "max_chars": 1_000})
	expect(t, characterCount(small) <= 1_000, "the reply is %d characters", characterCount(small))
	contains(t, small, "READY")
	contains(t, small, "more not shown")
	contains(t, small, "Left out to stay within max_chars: DECISIONS IN EFFECT (1)")
	contains(t, small, fmt.Sprintf(`troy_save {"project":%d,…}`, project))
	hasSuffix(t, small, `Read bodies with troy_read {"ids":[…]}.`)
	// Below the minimum the budget is raised to 1,000.
	clamped := h.ok("troy_context", args{"project": project, "max_chars": 10})
	expect(t, characterCount(clamped) <= 1_000, "the reply is %d characters", characterCount(clamped))
	contains(t, clamped, "READY")
}

func TestToolContextShowsInProgressBlockedAndCollisions(t *testing.T) {
	store := memoryStore(t, "")
	a := newHarness(t, harnessOptions{store: store, environment: map[string]string{"TROY_AGENT": "codex/a1f"}})
	b := newHarness(t, harnessOptions{store: store, environment: map[string]string{"TROY_AGENT": "claude-code/9f2"}})
	project := a.newProject("Busy")
	epic := a.save(project, "task", "Epic", nil)
	rewrite := a.save(project, "task", "Rewrite the store", args{"parent": epic, "paths": list{"Sources/TroyCore"}})
	graph := b.save(project, "task", "Graph view", args{"paths": list{"Sources/TroyCore/Store.swift"}})
	smoke := a.save(project, "task", "MCP smoke tests", args{"links": list{args{"to": rewrite, "relation": "depends_on"}}})
	a.ok("troy_update", args{"id": rewrite, "status": "doing"})
	b.ok("troy_update", args{"id": graph, "status": "doing"})
	a.ok("troy_link", args{"from": rewrite, "to": graph, "relation": "conflicts_with", "note": "both restructure Store"})

	context := a.ok("troy_context", args{"project": project})
	contains(t, context, fmt.Sprintf("IN PROGRESS\n#%d Rewrite the store (codex/a1f, 0m; part of #%d; paths: Sources/TroyCore)", rewrite, epic))
	contains(t, context, fmt.Sprintf("#%d Graph view (claude-code/9f2, 0m; ", graph))
	contains(t, context, fmt.Sprintf("BLOCKED\n#%d MCP smoke tests (waits on #%d)", smoke, rewrite))
	contains(t, context, "WATCH OUT")
	contains(t, context, "conflicts with")
	contains(t, context, "both restructure Store")
	contains(t, context, "are both in progress and touch Sources/TroyCore/Store.swift")
}

// MARK: Read

func TestToolReadCutsLongBodiesAndSeparatesRecords(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	project := h.newProject("Read")
	long := h.save(project, "note", "Long", args{"body": strings.Repeat("abcdefghij", 50)})
	short := h.save(project, "note", "Short", args{"body": "tiny"})
	cut := h.ok("troy_read", args{"ids": list{long}, "max_chars": 200})
	contains(t, cut, strings.Repeat("abcdefghij", 20))
	lacks(t, cut, strings.Repeat("abcdefghij", 21))
	contains(t, cut, "[Body cut at 200 of 500 characters.")
	both := h.ok("troy_read", args{"ids": list{long, short}})
	contains(t, both, fmt.Sprintf("\n\n---\n\n#%d [note/open] Short", short))
	lacks(t, both, "Body cut")
	contains(t, h.ok("troy_read", args{"ids": list{short, 999}}), "#999 does not exist.")
	equal(t, h.fails("troy_read", args{"ids": list{999}}), "#999 does not exist.")
}

func TestToolReadShowsLinksFromBothSidesAndSupersession(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	project := h.newProject("Links")
	epic := h.save(project, "task", "Epic", nil)
	child := h.save(project, "task", "Child", args{"parent": epic})
	old := h.save(project, "decision", "Old way", nil)
	replacement := h.save(project, "decision", "New way", nil)
	supersede := args{"from": replacement, "to": old, "relation": "supersedes", "note": "better"}
	linked := h.ok("troy_link", supersede)
	contains(t, linked, fmt.Sprintf("Linked #%d supersedes #%d [decision/open] Old way.", replacement, old))
	contains(t, linked, "now counts as superseded")
	contains(t, h.ok("troy_read", args{"ids": list{epic}}), fmt.Sprintf("- contains #%d [task/open] Child", child))
	oldText := h.ok("troy_read", args{"ids": list{old}})
	contains(t, oldText, fmt.Sprintf("#%d [decision/open, superseded] Old way", old))
	contains(t, oldText, fmt.Sprintf("- superseded by #%d [decision/open] New way: better", replacement))
	// Removing a link restores what was there.
	remove := args{"from": replacement, "to": old, "relation": "supersedes", "remove": true}
	hasPrefix(t, h.ok("troy_link", remove), "Removed:")
	contains(t, h.ok("troy_link", remove), "nothing to remove")
	contains(t, h.ok("troy_read", args{"ids": list{old}}), "[decision/open] Old way")
}

func TestToolLinkErrorsAreReportedPerTarget(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	project := h.newProject("Cycle")
	a := h.save(project, "task", "A", nil)
	b := h.save(project, "task", "B", nil)
	h.ok("troy_link", args{"from": a, "to": b, "relation": "depends_on"})
	cycle := h.fails("troy_link", args{"from": b, "to": a, "relation": "depends_on"})
	contains(t, cycle, fmt.Sprintf("#%d depends on #%d", b, a))
	h.fails("troy_link", args{"from": a, "to": a, "relation": "relates_to"})
	mixed := h.ok("troy_link", args{"from": a, "to": list{b, 999}, "relation": "relates_to"})
	contains(t, mixed, fmt.Sprintf("Linked #%d relates to #%d", a, b))
	contains(t, mixed, fmt.Sprintf("#%d relates to #999:", a))
}

// MARK: Search

func TestToolSearchFindsRecordsAndSaysWhenThereMayBeMore(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	project := h.newProject("Find")
	h.save(project, "task", "Add the export command", args{"body": "Writes every record as Markdown, links included."})
	h.save(project, "note", "Export is slow", args{"tags": list{"export"}})
	h.save(project, "note", "Unrelated", nil)
	other := h.newProject("Other")
	h.save(other, "note", "Export elsewhere", nil)

	text := h.ok("troy_search", args{"query": "export", "project": project})
	hasPrefix(t, text, `2 results for "export" in project #1 Find:`)
	contains(t, text, "#1 [task/open] Add the export command, 0m")
	contains(t, text, "\n   Writes every record as Markdown, links included.")
	lacks(t, text, "There may be more")

	limited := h.ok("troy_search", args{"query": "export", "project": project, "limit": 1})
	hasPrefix(t, limited, "1 result for")
	contains(t, limited, "There may be more results.")
	hasPrefix(t, h.ok("troy_search", args{"query": "export", "all_projects": true}), `3 results for "export" in all projects:`)
	hasPrefix(t, h.ok("troy_search", args{"query": "export", "project": project, "kind": "note"}), "1 result for")
	tagged := h.ok("troy_search", args{"query": "export", "project": project, "tag": "export"})
	contains(t, tagged, "Export is slow")
	lacks(t, tagged, "Add the export command")
}

func TestToolSearchWithNoResults(t *testing.T) {
	h := newHarness(t, harnessOptions{})
	project := h.newProject("Empty")
	text := h.ok("troy_search", args{"query": "nothing here", "project": project})
	hasPrefix(t, text, `No results for "nothing here" in project #1 Empty.`)
	contains(t, text, "all_projects")
}

// MARK: Agent label

func TestToolAgentLabelRules(t *testing.T) {
	equal(t, AgentLabel("Claude Code", "a3f", ""), "claude-code/a3f")
	equal(t, AgentLabel("codex-mcp-client", "a3f", ""), "codex/a3f")
	equal(t, AgentLabel("Visual Studio Code", "0b1", ""), "visual-studio-code/0b1")
	equal(t, AgentLabel("Cursor-MCP-Client", "fff", ""), "cursor/fff")
	equal(t, AgentLabel("", "a3f", ""), "agent/a3f")
	equal(t, AgentLabel("  ", "a3f", ""), "agent/a3f")
	equal(t, AgentLabel("weird/name!", "a3f", ""), "weird-name/a3f")
	equal(t, AgentLabel("codex", "a3f", "me/1"), "me/1")
	equal(t, AgentLabel("codex", "a3f", "  "), "codex/a3f")
	for range 50 {
		tag := RandomTag()
		expect(t, len(tag) == 3 && strings.Trim(tag, "0123456789abcdef") == "", "a tag is three lowercase hex digits: %q", tag)
	}
}

func TestToolLabelFollowsTheClientName(t *testing.T) {
	h := newHarness(t, harnessOptions{tag: "9f2"})
	equal(t, h.server.AgentLabel(), "agent/9f2")
	project := h.newProject("Label")
	before := h.save(project, "note", "Before the handshake", nil)
	equal(t, must(h.store.Record(before))(t).Source, "agent/9f2")
	h.rpc("initialize", args{"protocolVersion": "2025-11-25", "clientInfo": args{"name": "claude-code"}})
	equal(t, h.server.AgentLabel(), "claude-code/9f2")
	equal(t, h.store.Agent(), "claude-code/9f2")
	after := h.save(project, "note", "After the handshake", nil)
	equal(t, must(h.store.Record(after))(t).Source, "claude-code/9f2")

	fixed := newHarness(t, harnessOptions{environment: map[string]string{"TROY_AGENT": "custom/1"}, tag: "9f2"})
	fixed.rpc("initialize", args{"protocolVersion": "2025-11-25", "clientInfo": args{"name": "claude-code"}})
	equal(t, fixed.server.AgentLabel(), "custom/1")
}
