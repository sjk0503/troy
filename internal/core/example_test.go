package core_test

import (
	"fmt"

	"github.com/sjk0503/troy/internal/core"
)

// Opening a store and a first save, as a caller outside the package writes it.
func ExampleOpen() {
	store, err := core.Open(":memory:", core.Options{Agent: "claude-code/a3f"})
	if err != nil {
		fmt.Println(err)
		return
	}
	defer store.Close()

	project, err := store.CreateProject("shop", "The web shop", nil)
	if err != nil {
		fmt.Println(err)
		return
	}
	schema, err := store.Create(core.RecordDraft{ProjectID: project.ID, Kind: core.KindDecision, Title: "Orders get their own table"})
	if err != nil {
		fmt.Println(err)
		return
	}
	saved, err := store.Create(core.RecordDraft{
		ProjectID: project.ID,
		Kind:      core.KindTask,
		Title:     "Add the export command",
		Body:      "Writes every record as Markdown.",
		Tags:      []string{"cli"},
		Paths:     []string{"cmd/export.go"},
		Status:    core.StatusDoing,
		Links:     []core.LinkDraft{{To: schema.Record.ID, Relation: core.DerivedFrom, Note: "needs the schema"}},
	})
	if err != nil {
		fmt.Println(err)
		return
	}
	record := saved.Record
	fmt.Printf("#%d [%s/%s by %s] %s, %d link\n", record.ID, record.Kind, record.Status, *record.Assignee, record.Title, len(saved.Links))

	updated, err := store.Update(record.ID, core.RecordPatch{
		Status: core.Ptr(core.StatusDone),
		Append: core.Ptr("Outcome: shipped."),
	})
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Printf("changed: %v, revision %d, held: %v\n", updated.Changed, updated.Record.Rev, updated.Record.Assignee != nil)

	_, err = store.Record(99)
	fmt.Println(core.IsNotFound(err), core.KindOf(err), err)

	_, err = store.CreateProject("SHOP", "", nil)
	fmt.Println(core.IsConflict(err), err)
	// Output:
	// #2 [task/doing by claude-code/a3f] Add the export command, 1 link
	// changed: true, revision 2, held: false
	// true notFound No record #99.
	// true A project named "SHOP" already exists (#1).
}

// The first save in a folder without a project creates the project.
func ExampleStore_SaveCreatingProject() {
	store, err := core.Open(":memory:", core.Options{Agent: "codex/7c1"})
	if err != nil {
		fmt.Println(err)
		return
	}
	defer store.Close()

	root, err := core.ProjectPath("~/dev/troy-example-app")
	if err != nil {
		fmt.Println(err)
		return
	}
	saved, err := store.SaveCreatingProject(
		core.RecordDraft{Kind: core.KindNote, Title: "First note"},
		[]string{root}, // the folders the session works in
		[]string{root}, // the root of their repository
		nil, nil,       // worktree, enclosing repositories
		"") // plainFolder: for a folder that is in no repository
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(saved.CreatedProject, saved.Project.Name, saved.Result.Record.ProjectID == saved.Project.ID)

	match, err := store.ProjectForFolders([]string{root}, []string{root}, nil, nil)
	fmt.Println(match.Kind == core.FolderActive, match.Project.Name, err)
	// Output:
	// true troy-example-app true
	// true troy-example-app <nil>
}
