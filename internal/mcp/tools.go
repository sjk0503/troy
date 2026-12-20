package mcp

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/sjk0503/troy/internal/core"
)

// ToolSpec is one MCP tool: its listing and the function that runs it.
type ToolSpec struct {
	Name        string
	Title       string
	Description string
	Schema      JSON
	ReadOnly    bool
	Idempotent  bool
	AlwaysLoad  bool
	Run         func(runtime *ToolRuntime, arguments Arguments) (string, error)
}

// Listing is the tool as `tools/list` shows it.
func (t ToolSpec) Listing() JSON {
	tool := map[string]JSON{
		"name":        JSONString(t.Name),
		"title":       JSONString(t.Title),
		"description": JSONString(t.Description),
		"inputSchema": t.Schema,
		"annotations": JSONFrom(map[string]any{
			"readOnlyHint":    t.ReadOnly,
			"destructiveHint": false,
			"idempotentHint":  t.Idempotent,
			"openWorldHint":   false,
		}),
	}
	if t.AlwaysLoad {
		tool["_meta"] = JSONFrom(map[string]any{"anthropic/alwaysLoad": true})
	}
	return JSONObject(tool)
}

// Tools returns the eight tools, in a fixed order.
func Tools() []ToolSpec {
	return []ToolSpec{contextTool, saveTool, updateTool, linkTool, searchTool, readTool, projectsTool, newProjectTool}
}

// FindTool returns the tool with this name.
func FindTool(name string) (tool ToolSpec, ok bool) {
	for _, tool := range Tools() {
		if tool.Name == name {
			return tool, true
		}
	}
	return ToolSpec{}, false
}

// ToolListing is every tool as `tools/list` shows it.
func ToolListing() JSON {
	tools := Tools()
	listing := make([]JSON, len(tools))
	for index, tool := range tools {
		listing[index] = tool.Listing()
	}
	return JSONArray(listing)
}

// MARK: Schema helpers

type object = map[string]any

func schema(properties object, required ...string) JSON {
	result := object{"type": "object", "properties": properties, "additionalProperties": false}
	if len(required) > 0 {
		result["required"] = required
	}
	return JSONFrom(result)
}

func whole(description string, bounds ...int) object {
	result := object{"type": "integer", "description": description}
	if len(bounds) > 0 {
		result["minimum"] = bounds[0]
	}
	if len(bounds) > 1 {
		result["maximum"] = bounds[1]
	}
	return result
}

func flagSchema(description string) object {
	result := object{"type": "boolean"}
	if description != "" {
		result["description"] = description
	}
	return result
}

func choiceSchema(values []string, description string) object {
	result := object{"type": "string", "enum": values}
	if description != "" {
		result["description"] = description
	}
	return result
}

func stringsSchema(description string, maxItems int) object {
	result := object{"type": "array", "items": object{"type": "string"}, "maxItems": maxItems}
	if description != "" {
		result["description"] = description
	}
	return result
}

func names[T ~string](values []T) []string {
	list := make([]string, len(values))
	for index, value := range values {
		list[index] = string(value)
	}
	return list
}

var (
	projectRef   = object{"type": []string{"integer", "string"}, "description": "Project id, name or folder."}
	recordNumber = object{"type": "integer"}
	kindNames    = names(core.RecordKinds())
	statusNames  = names(core.RecordStatuses())
	relationList = names(core.Relations())
)

// MARK: Definitions
//
// Every word here is sent to the agent in every session, so each description says what the
// tool is for and when to call it, and nothing the schema already says. The size test in
// surface_test.go holds the whole surface under its ceilings.

var contextTool = ToolSpec{
	Name: "troy_context", Title: "Project state",
	Description: "The project's state: in progress and by whom, ready, blocked, collisions, decisions in effect, recent work. Call it when the conversation has no Troy state yet; bodies come from troy_read.",
	Schema: schema(object{
		"project":   object{"type": []string{"integer", "string"}, "description": "Default: the working folder's project."},
		"max_chars": whole("Default 6000.", 1_000),
	}),
	ReadOnly: true, Idempotent: true, AlwaysLoad: false,
	Run: func(runtime *ToolRuntime, arguments Arguments) (string, error) {
		if err := arguments.allow("project", "max_chars"); err != nil {
			return "", err
		}
		project, err := arguments.project()
		if err != nil {
			return "", err
		}
		maxChars, err := arguments.integerIn("max_chars", 1_000, 100_000, true)
		if err != nil {
			return "", err
		}
		options := ContextOptions{}
		if maxChars != nil {
			options.MaxChars = *maxChars
		}
		return runtime.Context(project, options)
	},
}

// The fields of one record, in troy_save and in each item of its records.
var recordFields = []string{"kind", "title", "body", "tags", "paths", "status", "parent", "links"}

var saveTool = ToolSpec{
	Name: "troy_save", Title: "Save records",
	Description: "Save a decision, finding, finished work or task to project memory when it happens. Several fit in one call as records.",
	Schema: schema(object{
		"project": object{"type": []string{"integer", "string"}, "description": "Id or exact name, or the folder troy_context printed: the first save there creates the project."},
		"kind":    choiceSchema(kindNames, ""),
		"title":   object{"type": "string", "maxLength": core.LimitTitle, "description": "Short and specific (under 70 characters)."},
		"body":    object{"type": "string", "description": "The point in a few sentences; for a decision, the reason."},
		"tags":    stringsSchema("", core.LimitTagCount),
		"paths":   stringsSchema("Files it is about, relative to the project root.", core.LimitRecordPaths),
		"status":  choiceSchema(statusNames, "Default open."),
		"parent":  recordNumber,
		"links": object{
			"type": "array", "maxItems": core.LimitDraftLinks,
			"items": object{
				"type": "object", "required": []string{"to", "relation"},
				"properties": object{
					"to": recordNumber, "relation": choiceSchema(relationList, ""),
					"note": object{"type": "string", "maxLength": core.LimitLinkNote},
				},
			},
		},
		"records": object{
			"type": "array", "minItems": 1, "maxItems": maxBatch, "items": object{"type": "object"},
			"description": "Instead of one record: several, each with the fields above but project. parent and links[].to may name an earlier one as \"@1\".",
		},
	}, "project"),
	ReadOnly: false, Idempotent: false, AlwaysLoad: true,
	Run: func(runtime *ToolRuntime, arguments Arguments) (string, error) { return runtime.save(arguments) },
}

var updateTool = ToolSpec{
	Name: "troy_update", Title: "Update a record",
	Description: "Claim a task before working on it (status doing), finish it (status done, append \"Outcome: ...\"), or change a record's text, tags, paths or project.",
	Schema: schema(object{
		"id":       recordNumber,
		"title":    object{"type": "string", "maxLength": core.LimitTitle},
		"body":     object{"type": "string", "description": "Replaces the body."},
		"append":   object{"type": "string", "description": "Added to the end of the body."},
		"status":   choiceSchema(statusNames, ""),
		"kind":     choiceSchema(kindNames, ""),
		"tags":     stringsSchema("Replaces the tags.", core.LimitTagCount),
		"paths":    stringsSchema("Replaces the paths.", core.LimitRecordPaths),
		"project":  object{"type": []string{"integer", "string"}, "description": "Moves it to this project: id or exact name."},
		"takeover": flagSchema("Claim from a session that is gone."),
	}, "id"),
	ReadOnly: false, Idempotent: false, AlwaysLoad: true,
	Run: func(runtime *ToolRuntime, arguments Arguments) (string, error) { return runtime.update(arguments) },
}

var linkTool = ToolSpec{
	Name: "troy_link", Title: "Link records",
	Description: "Link records, read as \"from <relation> to\", or remove a link.",
	Schema: schema(object{
		"from":     recordNumber,
		"to":       object{"type": []string{"integer", "array"}, "items": object{"type": "integer"}},
		"relation": choiceSchema(relationList, ""),
		"note":     object{"type": "string", "maxLength": core.LimitLinkNote},
		"remove":   flagSchema(""),
	}, "from", "to", "relation"),
	ReadOnly: false, Idempotent: true, AlwaysLoad: false,
	Run: func(runtime *ToolRuntime, arguments Arguments) (string, error) { return runtime.link(arguments) },
}

var searchTool = ToolSpec{
	Name: "troy_search", Title: "Search records",
	Description: "Find records by words in titles, tags and bodies (every word must match), before saving or to find an earlier decision.",
	Schema: schema(object{
		"query":        object{"type": "string", "maxLength": core.LimitSearchQuery},
		"project":      projectRef,
		"all_projects": flagSchema(""),
		"kind":         choiceSchema(kindNames, ""),
		"status":       choiceSchema(statusNames, ""),
		"tag":          object{"type": "string"},
		"limit":        whole("Default 10.", 1, 50),
	}, "query"),
	ReadOnly: true, Idempotent: true, AlwaysLoad: false,
	Run: func(runtime *ToolRuntime, arguments Arguments) (string, error) { return runtime.search(arguments) },
}

var readTool = ToolSpec{
	Name: "troy_read", Title: "Read records",
	Description: "Read records in full: body, links and warnings.",
	Schema: schema(object{
		"ids":       object{"type": "array", "items": object{"type": "integer"}, "minItems": 1, "maxItems": 20},
		"max_chars": whole("Per body. Default 8000.", 200),
	}, "ids"),
	ReadOnly: true, Idempotent: true, AlwaysLoad: false,
	Run: func(runtime *ToolRuntime, arguments Arguments) (string, error) { return runtime.read(arguments) },
}

var projectsTool = ToolSpec{
	Name: "troy_projects", Title: "List projects",
	Description: "List projects with their folders and counts, when the working folder's project is unclear.",
	Schema:      schema(object{"include_archived": flagSchema("")}),
	ReadOnly:    true, Idempotent: true, AlwaysLoad: false,
	Run: func(runtime *ToolRuntime, arguments Arguments) (string, error) {
		if err := arguments.allow("include_archived"); err != nil {
			return "", err
		}
		includeArchived, err := arguments.flag("include_archived")
		if err != nil {
			return "", err
		}
		return runtime.Projects(includeArchived)
	},
}

var newProjectTool = ToolSpec{
	Name: "troy_new_project", Title: "Create a project",
	Description: "Create a project linked to a folder. Needed only for a custom name, or where troy_context says no project is created on its own; elsewhere the first troy_save creates it.",
	Schema: schema(object{
		"name":    object{"type": "string", "maxLength": core.LimitProjectName},
		"summary": object{"type": "string", "maxLength": core.LimitProjectSummary},
		"path":    object{"type": "string", "description": "Folder to link. Default: the git root, else the working folder."},
	}, "name"),
	ReadOnly: false, Idempotent: false, AlwaysLoad: false,
	Run: func(runtime *ToolRuntime, arguments Arguments) (string, error) {
		if err := arguments.allow("name", "summary", "path"); err != nil {
			return "", err
		}
		name, err := arguments.requiredString("name", `"troy"`)
		if err != nil {
			return "", err
		}
		summary, err := arguments.str("summary", textExample)
		if err != nil {
			return "", err
		}
		path, err := arguments.str("path", textExample)
		if err != nil {
			return "", err
		}
		return runtime.NewProject(name, orEmpty(summary), orEmpty(path))
	},
}

func orEmpty(text *string) string {
	if text == nil {
		return ""
	}
	return *text
}

// MARK: - Tool bodies

func (r *ToolRuntime) status(arguments Arguments) (*core.RecordStatus, error) {
	text, err := arguments.str("status", textExample)
	if err != nil || text == nil {
		return nil, err
	}
	if strings.Contains(strings.ToLower(*text), "supersed") {
		return nil, toolError(`"superseded" is not a status. Save or link the newer record with relation "supersedes" instead; the older one then counts as superseded.`)
	}
	status, err := choiceFrom(*text, "status", core.RecordStatuses(), "")
	if err != nil {
		return nil, err
	}
	return &status, nil
}

// maxBatch is the most records one troy_save takes.
const maxBatch = 10

func (r *ToolRuntime) save(arguments Arguments) (string, error) {
	if arguments.has("records") {
		return r.saveBatch(arguments)
	}
	if err := arguments.allow(append(append([]string{"project"}, recordFields...), "records")...); err != nil {
		return "", err
	}
	reference, err := arguments.project()
	if err != nil {
		return "", err
	}
	target, err := r.saveTarget(reference)
	if err != nil {
		return "", err
	}
	if target.pending == nil {
		r.Usage.setProject(target.project.ID)
	}
	draft, err := r.recordDraft(arguments, nil)
	if err != nil {
		return "", err
	}
	saved, err := r.store(draft, target)
	if err != nil {
		return "", err
	}
	saved.Result = r.withoutKnownSimilar(saved.Result, nil)
	result, project := saved.Result, saved.Project
	r.Usage.setProject(project.ID)
	r.Usage.Set("id", JSONInt(result.Record.ID))
	r.Usage.Set("kind", JSONString(string(result.Record.Kind)))
	r.Usage.Set("links", JSONInt(int64(len(result.Links))))
	r.Usage.Set("similar", JSONInt(int64(len(result.Similar))))
	r.Usage.Set("advisories", advisoryKinds(result.Advisories))
	r.Usage.Set("deduplicated", JSONBool(result.Deduplicated))
	r.Usage.Set("created_project", JSONBool(saved.CreatedProject))
	// A save with status "doing" claims the task just as troy_update does.
	if result.Record.Status == core.StatusDoing && !result.Deduplicated {
		r.Usage.Set("claim", JSONString("claimed"))
	}
	text := SavedText(result, project, r.seen())
	if !saved.CreatedProject {
		return text, nil
	}
	return strings.Join(append(r.createdProjectLines(project, target), text), "\n"), nil
}

// recordDraft reads the fields of one record. reference, when not nil, resolves `"@1"` in
// parent and links (a batch); otherwise such a value is refused as any other non-number.
func (r *ToolRuntime) recordDraft(arguments Arguments, reference func(position int) (int64, error)) (core.RecordDraft, error) {
	if reference != nil {
		resolved, err := resolveReferences(arguments.Values, reference)
		if err != nil {
			return core.RecordDraft{}, err
		}
		arguments = NewArguments(arguments.Tool, resolved)
	}
	kindText, err := arguments.str("kind", textExample)
	if err != nil {
		return core.RecordDraft{}, err
	}
	if kindText == nil {
		return core.RecordDraft{}, toolError(`"kind" is required: task, decision, note, result or prompt.`)
	}
	kind, err := choiceFrom(*kindText, "kind", core.RecordKinds(), "")
	if err != nil {
		return core.RecordDraft{}, err
	}
	title, err := arguments.requiredString("title", `"Add the export command"`)
	if err != nil {
		return core.RecordDraft{}, err
	}
	body, err := arguments.str("body", textExample)
	if err != nil {
		return core.RecordDraft{}, err
	}
	tags, err := arguments.tags()
	if err != nil {
		return core.RecordDraft{}, err
	}
	paths, err := arguments.paths()
	if err != nil {
		return core.RecordDraft{}, err
	}
	status, err := r.status(arguments)
	if err != nil {
		return core.RecordDraft{}, err
	}
	parent, err := arguments.recordID("parent")
	if err != nil {
		return core.RecordDraft{}, err
	}
	links, err := r.linkDrafts(arguments)
	if err != nil {
		return core.RecordDraft{}, err
	}
	draft := core.RecordDraft{Kind: kind, Title: title, Body: orEmpty(body), Status: core.StatusOpen, Parent: parent, Links: links}
	if tags != nil {
		draft.Tags = *tags
	}
	if paths != nil {
		draft.Paths = *paths
	}
	if status != nil {
		draft.Status = *status
	}
	return draft, nil
}

// savedRecord is one record a save stored, with its project.
type savedRecord struct {
	Result         core.SaveResult
	Project        core.Project
	CreatedProject bool
}

// store saves one draft to the target: into the project, or, for a folder without one yet,
// creating it with the same lookup folderState made.
func (r *ToolRuntime) store(draft core.RecordDraft, target saveTarget) (savedRecord, error) {
	pending := target.pending
	if pending == nil {
		draft.ProjectID = target.project.ID
		result, err := r.Store.Create(draft)
		if err != nil {
			return savedRecord{}, err
		}
		return savedRecord{Result: result, Project: target.project}, nil
	}
	plainFolder := ""
	if !pending.IsRepository {
		plainFolder = pending.Root
	}
	// The lookup is repeated inside the write with the same inputs as folderState.
	saved, err := r.Store.SaveCreatingProject(
		draft, pending.Folders, pending.RepositoryRoots, pending.Worktree, pending.Enclosing, plainFolder)
	if err != nil {
		// Another session archived the project between the lookup and the write.
		if core.IsConflict(err) && strings.Contains(err.Error(), "is archived") {
			return savedRecord{}, &ToolError{Message: err.Error()}
		}
		return savedRecord{}, err
	}
	return savedRecord{Result: saved.Result, Project: saved.Project, CreatedProject: saved.CreatedProject}, nil
}

// withoutKnownSimilar takes out of a save's similar records the ones the agent cannot have
// missed: the records saved earlier in the same call and the ones the new record is linked
// to. "Similar records already exist. Link them..." is wrong about both. The others are
// asked for again without them, so that a record the agent may really have missed is not
// pushed off the short list by one it just wrote.
func (r *ToolRuntime) withoutKnownSimilar(result core.SaveResult, sameCall []int64) core.SaveResult {
	if result.Deduplicated || len(result.Similar) == 0 {
		return result
	}
	known := map[int64]bool{}
	excluding := []int64{result.Record.ID}
	note := func(id int64) {
		if id != result.Record.ID && !known[id] {
			known[id] = true
			excluding = append(excluding, id)
		}
	}
	for _, id := range sameCall {
		note(id)
	}
	for _, link := range result.Links {
		note(link.SourceID)
		note(link.TargetID)
	}
	listed := false
	for _, item := range result.Similar {
		listed = listed || known[item.Record.ID]
	}
	if !listed {
		return result
	}
	similar, err := r.Store.Similar(result.Record.Title, result.Record.Tags, result.Record.ProjectID, excluding, core.DefaultSimilarLimit)
	if err != nil {
		// The record is saved; a list that cannot be read again is cut down to what is left of it.
		similar = nil
		for _, item := range result.Similar {
			if !known[item.Record.ID] {
				similar = append(similar, item)
			}
		}
	}
	result.Similar = similar
	return result
}

// createdProjectLines open the reply of the save that created its project.
func (r *ToolRuntime) createdProjectLines(project core.Project, target saveTarget) []string {
	linked := ""
	if len(project.Paths) > 0 {
		linked = project.Paths[0]
	} else if target.pending != nil {
		linked = target.pending.Root
	}
	lines := []string{fmt.Sprintf("Created project #%d \"%s\", linked to %s.", project.ID, project.Name, linked)}
	// The session runs in another project's folder, as when work moves to a repository of
	// its own: what was saved about it so far is in that project, where a session opened in
	// the new folder never sees it. Only the agent can tell which records those are, so it
	// is told how to move them and nothing moves on its own.
	if session, ok := r.sessionProject(); ok && session.ID != project.ID {
		lines = append(lines, fmt.Sprintf("This session runs in project #%d \"%s\". If records there belong to this project instead, move them with troy_update {\"id\": …, \"project\": %d}; link the ones both projects need.",
			session.ID, session.Name, project.ID))
	}
	return lines
}

// saveBatch saves the records of `records` in order, in one project. Every item is checked
// before anything is saved; a failure while saving keeps what was saved before it, and the
// reply says which records were saved and which were not.
func (r *ToolRuntime) saveBatch(arguments Arguments) (string, error) {
	if err := arguments.allow("project", "records"); err != nil {
		var mixed []string
		for _, field := range recordFields {
			if arguments.has(field) {
				mixed = append(mixed, `"`+field+`"`)
			}
		}
		if len(mixed) > 0 {
			return "", toolError(`Pass either one record or "records", not both: %s belong inside an item of "records".`, strings.Join(mixed, ", "))
		}
		return "", err
	}
	value, _ := arguments.given("records")
	items, ok := value.ArrayValue()
	if !ok {
		return "", toolError(`"records" must be a list of records such as [{"kind": "note", "title": "…"}].`)
	}
	if len(items) == 0 || len(items) > maxBatch {
		return "", toolError(`"records" takes 1 to %d records; got %d.`, maxBatch, len(items))
	}
	// Each item on its own, checked before anything is saved. A reference to an earlier
	// record stands for any record while checking.
	batch := make([]Arguments, len(items))
	for index, item := range items {
		position := index + 1
		members, ok := item.ObjectValue()
		if !ok {
			return "", toolError(`Record %d of "records" must be an object such as {"kind": "note", "title": "…"}.`, position)
		}
		batch[index] = NewArguments("troy_save", members)
		check := func(earlier int) (int64, error) {
			switch {
			case earlier >= 1 && earlier < position:
			case position == 1:
				return 0, toolError(`"@%d" names no earlier record: the first record cannot refer to another record of this call.`, earlier)
			case position == 2:
				return 0, toolError(`"@%d" names no earlier record of this call: use "@1".`, earlier)
			default:
				return 0, toolError(`"@%d" names no earlier record of this call: use "@1" to "@%d".`, earlier, position-1)
			}
			return 1, nil
		}
		if err := batch[index].allow(recordFields...); err != nil {
			return "", numbered(position, err)
		}
		if _, err := r.recordDraft(batch[index], check); err != nil {
			return "", numbered(position, err)
		}
	}
	reference, err := arguments.project()
	if err != nil {
		return "", err
	}
	target, err := r.saveTarget(reference)
	if err != nil {
		return "", err
	}
	if target.pending == nil {
		r.Usage.setProject(target.project.ID)
	}

	var saved []savedRecord
	var ids []int64
	var failure error
	failedAt := 0
	for index := range batch {
		position := index + 1
		draft, err := r.recordDraft(batch[index], func(earlier int) (int64, error) {
			if earlier < 1 || earlier > len(ids) {
				return 0, toolError(`"@%d" names no earlier record of this call.`, earlier)
			}
			return ids[earlier-1], nil
		})
		var record savedRecord
		if err == nil {
			record, err = r.store(draft, target)
		}
		if err != nil {
			if core.KindOf(err) == 0 && !isToolError(err) {
				// Not a refusal: the database failed. What was saved stays saved.
				if len(saved) == 0 {
					return "", err
				}
			}
			failure, failedAt = err, position
			break
		}
		if record.CreatedProject || target.pending != nil {
			// The project exists now: the records after the first go into it.
			target = saveTarget{project: record.Project}
		}
		record.Result = r.withoutKnownSimilar(record.Result, ids)
		saved = append(saved, record)
		ids = append(ids, record.Result.Record.ID)
	}
	if len(saved) == 0 {
		return "", numbered(failedAt, failure)
	}
	project := saved[len(saved)-1].Project
	createdProject := saved[0].CreatedProject
	r.Usage.setProject(project.ID)
	r.Usage.Set("ids", JSONFrom(ids))
	r.Usage.Set("records", JSONInt(int64(len(items))))
	r.Usage.Set("saved", JSONInt(int64(len(saved))))
	links, similar, deduplicated := 0, 0, 0
	var advisories []core.Advisory
	claimed := false
	for _, record := range saved {
		result := record.Result
		links += len(result.Links)
		similar += len(result.Similar)
		advisories = append(advisories, result.Advisories...)
		if result.Deduplicated {
			deduplicated++
		} else if result.Record.Status == core.StatusDoing {
			claimed = true
		}
	}
	r.Usage.Set("links", JSONInt(int64(links)))
	r.Usage.Set("similar", JSONInt(int64(similar)))
	r.Usage.Set("advisories", advisoryKinds(advisories))
	r.Usage.Set("deduplicated", JSONBool(deduplicated > 0))
	r.Usage.Set("created_project", JSONBool(createdProject))
	if claimed {
		r.Usage.Set("claim", JSONString("claimed"))
	}
	if failure != nil {
		r.Usage.Set("failed", JSONInt(int64(failedAt)))
	}

	var lines []string
	if createdProject {
		lines = r.createdProjectLines(saved[0].Project, saveTarget{pending: &PendingFolder{}})
	}
	lines = append(lines, SavedBatchText(saved, project, len(items), failedAt, failure, r.seen()))
	return strings.Join(lines, "\n"), nil
}

// numbered is err with the position of the record it is about in front.
func numbered(position int, err error) error {
	var refused *ToolError
	var failed *core.Error
	switch {
	case errors.As(err, &refused):
		return &ToolError{Message: fmt.Sprintf("Record %d: %s", position, refused.Message)}
	case errors.As(err, &failed):
		return &ToolError{Message: fmt.Sprintf("Record %d: %s", position, failed.Message)}
	}
	return err
}

func isToolError(err error) bool {
	var refused *ToolError
	return errors.As(err, &refused)
}

// SavedBatchText is the reply to a troy_save with records: one line per saved record, then
// what is to be said about each, then what was not saved.
func SavedBatchText(saved []savedRecord, project core.Project, total, failedAt int, failure error, seen Seen) string {
	lines := []string{fmt.Sprintf("Saved %s in project #%d %s:", plural(len(saved), "record"), project.ID, project.Name)}
	var notes []string
	for _, record := range saved {
		result := record.Result
		line := fmt.Sprintf("#%d %s", result.Record.ID, Tagline(result.Record.RecordSummary, seen))
		if result.Deduplicated {
			line += ", identical to one just saved, so no second record was stored"
		}
		if links := linkedPhrase(result); links != "" {
			line += "; linked: " + links
		}
		lines = append(lines, line)
		if more := savedNotes(result, seen); len(more) > 0 {
			notes = append(notes, fmt.Sprintf("About #%d:", result.Record.ID))
			notes = append(notes, more...)
		}
	}
	lines = append(lines, notes...)
	if failure != nil {
		message := failure.Error()
		lines = append(lines, fmt.Sprintf("Record %d was not saved: %s", failedAt, message))
		if rest := total - failedAt; rest == 1 {
			lines = append(lines, fmt.Sprintf("Record %d was not tried. Fix record %d and save the rest again.", failedAt+1, failedAt))
		} else if rest > 1 {
			lines = append(lines, fmt.Sprintf("Records %d to %d were not tried. Fix record %d and save the rest again.", failedAt+1, total, failedAt))
		}
	}
	return strings.Join(lines, "\n")
}

// resolveReferences replaces `"@n"` in parent, in links[].to and in the relation-as-key form
// of links by what reference gives for n.
func resolveReferences(values map[string]JSON, reference func(position int) (int64, error)) (map[string]JSON, error) {
	resolved := make(map[string]JSON, len(values))
	for key, value := range values {
		resolved[key] = value
	}
	one := func(value JSON) (JSON, error) {
		text, ok := value.StringValue()
		if !ok {
			return value, nil
		}
		text = trimmed(text)
		if !strings.HasPrefix(text, "@") {
			return value, nil
		}
		position, err := strconv.Atoi(text[1:])
		if err != nil {
			return value, nil
		}
		id, err := reference(position)
		if err != nil {
			return JSON{}, err
		}
		return JSONInt(id), nil
	}
	many := func(value JSON) (JSON, error) {
		items, ok := value.ArrayValue()
		if !ok {
			return one(value)
		}
		replaced := make([]JSON, len(items))
		for index, item := range items {
			next, err := one(item)
			if err != nil {
				return JSON{}, err
			}
			replaced[index] = next
		}
		return JSONArray(replaced), nil
	}
	if parent, ok := values["parent"]; ok {
		next, err := one(parent)
		if err != nil {
			return nil, err
		}
		resolved["parent"] = next
	}
	links, ok := values["links"]
	if !ok {
		return resolved, nil
	}
	entries, isList := links.ArrayValue()
	if !isList {
		entries = []JSON{links}
	}
	replaced := make([]JSON, len(entries))
	for index, entry := range entries {
		members, ok := entry.ObjectValue()
		if !ok {
			replaced[index] = entry
			continue
		}
		copied := make(map[string]JSON, len(members))
		for key, value := range members {
			copied[key] = value
		}
		if to, hasTarget := members["to"]; hasTarget {
			next, err := many(to)
			if err != nil {
				return nil, err
			}
			copied["to"] = next
		} else {
			for key, value := range members {
				if _, isRelation := core.ParseRelation(key); !isRelation {
					continue
				}
				next, err := many(value)
				if err != nil {
					return nil, err
				}
				copied[key] = next
			}
		}
		replaced[index] = JSONObject(copied)
	}
	if isList {
		resolved["links"] = JSONArray(replaced)
	} else {
		resolved["links"] = replaced[0]
	}
	return resolved, nil
}

func advisoryKinds(advisories []core.Advisory) JSON {
	kinds := make([]JSON, len(advisories))
	for index, advisory := range advisories {
		kinds[index] = JSONString(string(advisory.Kind))
	}
	return JSONArray(kinds)
}

// saveTarget is where a save goes: an existing project, or (pending set) no project yet, in
// which case the save creates one linked to the folder's root, unless another session just did.
type saveTarget struct {
	project core.Project
	pending *PendingFolder
}

// saveTarget: writes name their project: an id, an exact name, or a folder. Only a folder
// may lead to a new project: a repository, or a working folder in no repository that Troy
// takes for a project, and only when nothing else claims it.
func (r *ToolRuntime) saveTarget(reference string) (saveTarget, error) {
	named := r.named(reference)
	facts, isFolder, err := r.folderArgument(named)
	if err != nil {
		return saveTarget{}, err
	}
	if named == "" || !isFolder {
		project, err := r.project(reference, false)
		return saveTarget{project: project}, err
	}
	state, err := r.folderState(facts)
	if err != nil {
		return saveTarget{}, err
	}
	switch state.kind {
	case folderProject:
		return saveTarget{project: state.project}, nil
	case folderPending:
		return saveTarget{pending: &state.pending}, nil
	case folderArchived:
		return saveTarget{}, &ToolError{Message: core.ArchivedMessage(state.project, state.root)}
	case folderUndetermined:
		return saveTarget{}, &ToolError{Message: undeterminedMessage(state.worktree)}
	}
	return saveTarget{}, &ToolError{Message: r.saveRefusal(facts.folder, state.refusal)}
}

func (r *ToolRuntime) linkDrafts(arguments Arguments) ([]core.LinkDraft, error) {
	value, ok := arguments.given("links")
	if !ok {
		return nil, nil
	}
	const example = `links: [{"to": 12, "relation": "depends_on"}]`
	var entries []JSON
	switch value.kind {
	case jsonArray:
		entries = value.items
	case jsonObject:
		entries = []JSON{value}
	default:
		return nil, toolError(`"links" must be a list such as %s.`, example)
	}
	var drafts []core.LinkDraft
	for _, entry := range entries {
		members, ok := entry.ObjectValue()
		if !ok {
			return nil, toolError(`Each item of "links" must be an object such as {"to": 12, "relation": "depends_on"}.`)
		}
		to, hasTarget := members["to"]
		if !hasTarget {
			// {"depends_on": [3, 4]}: relation names as keys.
			keys := make([]string, 0, len(members))
			for key := range members {
				keys = append(keys, key)
			}
			sort.Strings(keys)
			for _, key := range keys {
				relation, err := choiceFrom(key, "links", core.Relations(), "Write links as "+example+".")
				if err != nil {
					return nil, err
				}
				ids, err := recordIDsFrom(members[key], "links", core.LimitDraftLinks)
				if err != nil {
					return nil, err
				}
				for _, id := range ids {
					drafts = append(drafts, core.LinkDraft{To: id, Relation: relation})
				}
			}
			continue
		}
		relationText, ok := members["relation"].StringValue()
		if !ok {
			return nil, toolError(`Each item of "links" needs a "relation": %s.`, strings.Join(relationList, ", "))
		}
		relation, err := choiceFrom(relationText, "relation", core.Relations(), "")
		if err != nil {
			return nil, err
		}
		note, _ := members["note"].StringValue()
		ids, err := recordIDsFrom(to, "to", core.LimitDraftLinks)
		if err != nil {
			return nil, err
		}
		for _, id := range ids {
			drafts = append(drafts, core.LinkDraft{To: id, Relation: relation, Note: note})
		}
	}
	if len(drafts) > core.LimitDraftLinks {
		return nil, toolError(`"links" can create at most %d links in one call; got %d.`, core.LimitDraftLinks, len(drafts))
	}
	return drafts, nil
}

func (r *ToolRuntime) update(arguments Arguments) (string, error) {
	fields := []string{"title", "body", "append", "status", "kind", "tags", "paths", "project", "takeover"}
	if err := arguments.allow(append([]string{"id"}, fields...)...); err != nil {
		return "", err
	}
	id, err := arguments.requiredRecordID("id")
	if err != nil {
		return "", err
	}
	var patch core.RecordPatch
	if patch.Title, err = arguments.str("title", textExample); err != nil {
		return "", err
	}
	if patch.Body, err = arguments.str("body", textExample); err != nil {
		return "", err
	}
	if patch.Append, err = arguments.str("append", textExample); err != nil {
		return "", err
	}
	if patch.Kind, err = choice(arguments, "kind", core.RecordKinds()); err != nil {
		return "", err
	}
	if patch.Status, err = r.status(arguments); err != nil {
		return "", err
	}
	if patch.Tags, err = arguments.tags(); err != nil {
		return "", err
	}
	if patch.Paths, err = arguments.paths(); err != nil {
		return "", err
	}
	if patch.Takeover, err = arguments.flag("takeover"); err != nil {
		return "", err
	}
	if patch.Append != nil && *patch.Append == "" {
		patch.Append = nil
	}
	changing := fields[:len(fields)-1]
	named := false
	for _, field := range changing {
		if arguments.has(field) {
			named = true
			break
		}
	}
	if !named {
		return "", toolError(`Nothing to change on #%d. Pass at least one of: %s. Example: {"id": %d, "status": "doing"}.`, id, strings.Join(changing, ", "), id)
	}
	r.Usage.Set("id", JSONInt(id))
	old, err := r.Store.Record(id)
	if err != nil {
		return "", err
	}
	r.Usage.setProject(old.ProjectID)
	var destination *core.Project
	if arguments.has("project") {
		// Named and empty is a mistake, not "leave it where it is": the other changes in the
		// call were meant for the record in its new project.
		reference, err := arguments.project()
		if err != nil {
			return "", err
		}
		if reference == "" {
			return "", toolError(`"project" is empty, so nothing was changed. To move #%d pass a project's id or exact name; leave "project" out to keep it where it is.`, id)
		}
		target, err := r.moveTarget(reference)
		if err != nil {
			return "", err
		}
		destination = &target
		patch.ProjectID = &target.ID
	}
	result, err := r.Store.Update(id, patch)
	if err != nil {
		const refusal = "take it over if that session is gone."
		if core.IsConflict(err) && strings.Contains(err.Error(), "take it over if that session is gone") {
			r.Usage.Set("claim", JSONString("refused"))
			return "", &ToolError{Message: strings.ReplaceAll(err.Error(), refusal, `pass "takeover": true if that session is gone.`)}
		}
		return "", err
	}
	record := result.Record
	if result.MovedFrom != nil {
		r.Usage.setProject(record.ProjectID)
		r.Usage.Set("moved_from", JSONInt(*result.MovedFrom))
	}
	holderChanged := !sameHolder(old.Assignee, record.Assignee)
	tookOver := old.Status == core.StatusDoing && record.Status == core.StatusDoing && old.Assignee != nil && holderChanged
	if record.Status != old.Status {
		r.Usage.Set("status", JSONString(string(record.Status)))
	}
	claimed := record.Status == core.StatusDoing && (old.Status != core.StatusDoing || holderChanged)
	if tookOver {
		r.Usage.Set("claim", JSONString("takeover"))
	} else if claimed {
		r.Usage.Set("claim", JSONString("claimed"))
	}
	r.Usage.Set("advisories", advisoryKinds(result.Advisories))
	head := fmt.Sprintf("#%d %s %s", record.ID, Tagline(record.RecordSummary, r.seen()), quoted(clip(record.Title, updatedTitleChars)))
	if !result.Changed {
		return "No change to " + head + ": it already looked like that.", nil
	}
	changes := ChangesText(old, record, patch)
	if result.MovedFrom != nil && destination != nil {
		origin := *result.MovedFrom
		name := ""
		if project, err := r.Store.Project(origin); err == nil {
			name = " " + project.Name
		}
		move := fmt.Sprintf("moved from project #%d%s to #%d %s", origin, name, destination.ID, destination.Name)
		if changes == "" {
			changes = move
		} else {
			changes = move + "; " + changes
		}
	}
	lines := []string{"Updated " + head + ": " + changes + "."}
	if tookOver {
		if changes == "" {
			lines[0] = "Updated " + head + ": took over from " + *old.Assignee + "."
		} else {
			lines[0] = strings.TrimSuffix(lines[0], ".") + " (took over from " + *old.Assignee + ")."
		}
	}
	// A record that arrives in a project can collide with what is in progress there.
	if (claimed || result.MovedFrom != nil) && len(result.Advisories) > 0 {
		lines = append(lines, AdvisoriesText(result.Advisories, r.seen()))
	}
	addsText := patch.Append != nil || patch.Body != nil
	if record.Kind == core.KindTask && record.Status == core.StatusDone && old.Status != core.StatusDone && !addsText {
		lines = append(lines, fmt.Sprintf("Add a one-line outcome so the next session knows what happened: troy_update {\"id\":%d,\"append\":\"Outcome: …\"}.", record.ID))
	}
	return strings.Join(lines, "\n"), nil
}

// updatedTitleChars is how much of the title the reply to troy_update repeats.
const updatedTitleChars = 50

// sameHolder reports whether two records are held by the same agent, or both by nobody.
func sameHolder(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func (r *ToolRuntime) link(arguments Arguments) (string, error) {
	if err := arguments.allow("from", "to", "relation", "note", "remove"); err != nil {
		return "", err
	}
	from, err := arguments.requiredRecordID("from")
	if err != nil {
		return "", err
	}
	toValue, ok := arguments.given("to")
	if !ok {
		return "", toolError(`"to" is required: a record number or a list, for example to: [12, 13].`)
	}
	targets, err := recordIDsFrom(toValue, "to", core.LimitDraftLinks)
	if err != nil {
		return "", err
	}
	relationText, err := arguments.str("relation", textExample)
	if err != nil {
		return "", err
	}
	if relationText == nil {
		return "", toolError(`"relation" is required: %s.`, strings.Join(relationList, ", "))
	}
	relation, err := choiceFrom(*relationText, "relation", core.Relations(), "")
	if err != nil {
		return "", err
	}
	noteText, err := arguments.str("note", textExample)
	if err != nil {
		return "", err
	}
	note := orEmpty(noteText)
	remove, err := arguments.flag("remove")
	if err != nil {
		return "", err
	}
	if source, err := r.Store.Record(from); err == nil {
		r.Usage.setProject(source.ProjectID)
	} else {
		r.Usage.ProjectID = nil
	}
	r.Usage.Set("from", JSONInt(from))
	r.Usage.Set("to", JSONFrom(targets))
	added, removed := 0, 0
	defer func() {
		r.Usage.Set("added", JSONInt(int64(added)))
		r.Usage.Set("removed", JSONInt(int64(removed)))
	}()

	var lines, failures []string
	for _, target := range targets {
		label := fmt.Sprintf("#%d", target)
		if other, err := r.Store.Record(target); err == nil {
			label = fmt.Sprintf("#%d %s %s", target, Tagline(other.RecordSummary, r.seen()), other.Title)
		}
		var failure error
		if remove {
			found, err := r.Store.Unlink(from, target, relation)
			switch {
			case err != nil:
				failure = err
			case found:
				removed++
				lines = append(lines, fmt.Sprintf("Removed: #%d %s %s.", from, relation.ForwardPhrase(), label))
			default:
				lines = append(lines, fmt.Sprintf("There is no %s link between #%d and #%d; nothing to remove.", relation, from, target))
			}
		} else {
			if _, err := r.Store.Link(from, target, relation, note); err != nil {
				failure = err
			} else {
				added++
				line := fmt.Sprintf("Linked #%d %s %s.", from, relation.ForwardPhrase(), label)
				if relation == core.Supersedes {
					line += fmt.Sprintf(" #%d now counts as superseded.", target)
				}
				lines = append(lines, line)
			}
		}
		if failure != nil {
			if core.KindOf(failure) == 0 {
				return "", failure
			}
			failures = append(failures, fmt.Sprintf("#%d %s #%d: %s", from, relation.ForwardPhrase(), target, failure.Error()))
		}
	}
	if len(lines) == 0 {
		return "", &ToolError{Message: strings.Join(failures, "\n")}
	}
	return strings.Join(append(lines, failures...), "\n"), nil
}

func (r *ToolRuntime) search(arguments Arguments) (string, error) {
	if err := arguments.allow("query", "project", "all_projects", "kind", "status", "tag", "limit"); err != nil {
		return "", err
	}
	query, err := arguments.requiredString("query", `"export markdown"`)
	if err != nil {
		return "", err
	}
	project, err := arguments.project()
	if err != nil {
		return "", err
	}
	allProjects, err := arguments.flag("all_projects")
	if err != nil {
		return "", err
	}
	kinds, err := choices(arguments, "kind", core.RecordKinds())
	if err != nil {
		return "", err
	}
	statuses, err := choices(arguments, "status", core.RecordStatuses())
	if err != nil {
		return "", err
	}
	tagText, err := arguments.str("tag", textExample)
	if err != nil {
		return "", err
	}
	limit := 10
	if given, err := arguments.integerIn("limit", 1, 50, true); err != nil {
		return "", err
	} else if given != nil {
		limit = *given
	}
	return r.Search(query, project, allProjects, kinds, statuses, trimmedBlanks(orEmpty(tagText)), limit)
}

// choices reads a filter that names one or several of all: a list, or one string with commas.
func choices[T ~string](arguments Arguments, key string, all []T) ([]T, error) {
	items, err := arguments.list(key, ",", `["task"]`)
	if err != nil || items == nil {
		return nil, err
	}
	var found []T
	for _, item := range *items {
		if item == "" {
			continue
		}
		value, err := choiceFrom(item, key, all, "")
		if err != nil {
			return nil, err
		}
		found = append(found, value)
	}
	return found, nil
}

func (r *ToolRuntime) read(arguments Arguments) (string, error) {
	if err := arguments.allow("ids", "id", "max_chars"); err != nil {
		return "", err
	}
	key := "id"
	if arguments.has("ids") {
		key = "ids"
	}
	ids, ok, err := arguments.recordIDs(key, 20)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", toolError(`"ids" is required: record numbers such as [42, 43].`)
	}
	maxChars, err := arguments.integerIn("max_chars", 200, 100_000, true)
	if err != nil {
		return "", err
	}
	return r.Read(ids, maxChars)
}
