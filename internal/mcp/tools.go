package mcp

import (
	"fmt"
	"sort"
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
	return object{"type": "boolean", "description": description}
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

var contextTool = ToolSpec{
	Name: "troy_context", Title: "Project state",
	Description: "Project state: in progress and by whom, ready, blocked, collisions, decisions in effect, recent work and its files. Call once when starting work in a project. Returns titles with #ids; bodies via troy_read.",
	Schema: schema(object{
		"project":   object{"type": []string{"integer", "string"}, "description": "Default: the project of the working folder."},
		"max_chars": whole("Default 6000.", 1_000),
	}),
	ReadOnly: true, Idempotent: true, AlwaysLoad: true,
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
		return runtime.Context(project, maxChars, false)
	},
}

var saveTool = ToolSpec{
	Name: "troy_save", Title: "Save a record",
	Description: "Save a task, decision, note, result or prompt to project memory, linked to related records. Use it as each decision (with its reason), finding or finished piece of work happens: one record per item. Returns the #id, similar records and collisions.",
	Schema: schema(object{
		"project": object{"type": []string{"integer", "string"}, "description": "Id or exact name, or the folder troy_context printed: the first save there creates the project."},
		"kind":    choiceSchema(kindNames, ""),
		"title":   object{"type": "string", "maxLength": core.LimitTitle},
		"body":    object{"type": "string", "description": "Markdown. For a decision, give the reason."},
		"tags":    stringsSchema("", core.LimitTagCount),
		"paths":   stringsSchema("Relative to the project root.", core.LimitRecordPaths),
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
	}, "project", "kind", "title"),
	ReadOnly: false, Idempotent: false, AlwaysLoad: true,
	Run: func(runtime *ToolRuntime, arguments Arguments) (string, error) { return runtime.save(arguments) },
}

var updateTool = ToolSpec{
	Name: "troy_update", Title: "Update a record",
	Description: "Change a record: status (doing claims it, done finishes it), append to or rewrite the body, rename, retag, or move it to another project. Claim work before starting; append the outcome when finishing. Refuses a claim another session holds.",
	Schema: schema(object{
		"id":       recordNumber,
		"title":    object{"type": "string", "maxLength": core.LimitTitle},
		"body":     object{"type": "string", "description": "Replaces the whole body."},
		"append":   object{"type": "string", "description": "Added to the end of the body."},
		"status":   choiceSchema(statusNames, ""),
		"kind":     choiceSchema(kindNames, ""),
		"tags":     stringsSchema("Replaces the tags.", core.LimitTagCount),
		"paths":    stringsSchema("Replaces the paths.", core.LimitRecordPaths),
		"project":  object{"type": []string{"integer", "string"}, "description": "Moves the record to this project: id or exact name."},
		"takeover": flagSchema("Claim from a session that is gone."),
	}, "id"),
	ReadOnly: false, Idempotent: false, AlwaysLoad: true,
	Run: func(runtime *ToolRuntime, arguments Arguments) (string, error) { return runtime.update(arguments) },
}

var linkTool = ToolSpec{
	Name: "troy_link", Title: "Link records",
	Description: "Link two records, or remove a link. Reads \"from <relation> to\". Use when work depends on, replaces or contradicts other records.",
	Schema: schema(object{
		"from":     recordNumber,
		"to":       object{"type": []string{"integer", "array"}, "items": object{"type": "integer"}, "description": "One record number or a list."},
		"relation": choiceSchema(relationList, ""),
		"note":     object{"type": "string", "maxLength": core.LimitLinkNote},
		"remove":   flagSchema("Remove the link instead."),
	}, "from", "to", "relation"),
	ReadOnly: false, Idempotent: true, AlwaysLoad: false,
	Run: func(runtime *ToolRuntime, arguments Arguments) (string, error) { return runtime.link(arguments) },
}

var searchTool = ToolSpec{
	Name: "troy_search", Title: "Search records",
	Description: "Search records by words in titles, tags and bodies (every word must match). Use before saving and to find earlier decisions. Current project unless all_projects. Returns #ids with snippets.",
	Schema: schema(object{
		"query":        object{"type": "string", "maxLength": core.LimitSearchQuery},
		"project":      projectRef,
		"all_projects": flagSchema("Search every project."),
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
	Description: "Read records in full: body, links, warnings. Use when troy_context, troy_search or troy_save names a record you need. 1 to 20 ids.",
	Schema: schema(object{
		"ids":       object{"type": "array", "items": object{"type": "integer"}, "minItems": 1, "maxItems": 20},
		"max_chars": whole("Per body. Default 8000.", 200),
	}, "ids"),
	ReadOnly: true, Idempotent: true, AlwaysLoad: false,
	Run: func(runtime *ToolRuntime, arguments Arguments) (string, error) { return runtime.read(arguments) },
}

var projectsTool = ToolSpec{
	Name: "troy_projects", Title: "List projects",
	Description: "List projects with record counts and folders. Use when troy_context cannot tell which project this folder belongs to.",
	Schema:      schema(object{"include_archived": flagSchema("Include archived projects.")}),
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
	Description: "Create a project linked to a folder, so troy_context finds it there. Needed only for a custom name, or where troy_context says Troy creates no project on its own: elsewhere the first troy_save creates it. path defaults to the git root, else the working folder.",
	Schema: schema(object{
		"name":    object{"type": "string", "maxLength": core.LimitProjectName},
		"summary": object{"type": "string", "maxLength": core.LimitProjectSummary},
		"path":    object{"type": "string", "description": "Absolute folder to link."},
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

func (r *ToolRuntime) save(arguments Arguments) (string, error) {
	if err := arguments.allow("project", "kind", "title", "body", "tags", "paths", "status", "parent", "links"); err != nil {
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
	kindText, err := arguments.str("kind", textExample)
	if err != nil {
		return "", err
	}
	if kindText == nil {
		return "", toolError(`"kind" is required: task, decision, note, result or prompt.`)
	}
	kind, err := choiceFrom(*kindText, "kind", core.RecordKinds(), "")
	if err != nil {
		return "", err
	}
	title, err := arguments.requiredString("title", `"Add the export command"`)
	if err != nil {
		return "", err
	}
	body, err := arguments.str("body", textExample)
	if err != nil {
		return "", err
	}
	tags, err := arguments.tags()
	if err != nil {
		return "", err
	}
	paths, err := arguments.paths()
	if err != nil {
		return "", err
	}
	status, err := r.status(arguments)
	if err != nil {
		return "", err
	}
	parent, err := arguments.recordID("parent")
	if err != nil {
		return "", err
	}
	links, err := r.linkDrafts(arguments)
	if err != nil {
		return "", err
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
	var result core.SaveResult
	var project core.Project
	createdProject := false
	if pending := target.pending; pending == nil {
		draft.ProjectID = target.project.ID
		result, err = r.Store.Create(draft)
		if err != nil {
			return "", err
		}
		project = target.project
	} else {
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
				return "", &ToolError{Message: err.Error()}
			}
			return "", err
		}
		result, project, createdProject = saved.Result, saved.Project, saved.CreatedProject
	}
	r.Usage.setProject(project.ID)
	r.Usage.Set("id", JSONInt(result.Record.ID))
	r.Usage.Set("kind", JSONString(string(result.Record.Kind)))
	r.Usage.Set("links", JSONInt(int64(len(result.Links))))
	r.Usage.Set("similar", JSONInt(int64(len(result.Similar))))
	r.Usage.Set("advisories", advisoryKinds(result.Advisories))
	r.Usage.Set("deduplicated", JSONBool(result.Deduplicated))
	r.Usage.Set("created_project", JSONBool(createdProject))
	// A save with status "doing" claims the task just as troy_update does.
	if result.Record.Status == core.StatusDoing && !result.Deduplicated {
		r.Usage.Set("claim", JSONString("claimed"))
	}
	text := SavedText(result, project, r.now())
	if !createdProject {
		return text, nil
	}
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
	return strings.Join(append(lines, text), "\n"), nil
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
	folder, ok := folderReference(named)
	if named == "" || !ok {
		project, err := r.project(reference, false)
		return saveTarget{project: project}, err
	}
	state, err := r.folderState(folder)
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
	return saveTarget{}, &ToolError{Message: saveRefusal(folder, state.refusal)}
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
	head := fmt.Sprintf("#%d %s %s", record.ID, Tagline(record.RecordSummary, r.now()), quoted(record.Title))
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
		lines[0] = strings.TrimSuffix(lines[0], ".") + " (took over from " + *old.Assignee + ")."
	}
	// A record that arrives in a project can collide with what is in progress there.
	if (claimed || result.MovedFrom != nil) && len(result.Advisories) > 0 {
		lines = append(lines, AdvisoriesText(result.Advisories, r.now()))
	}
	addsText := patch.Append != nil || patch.Body != nil
	if record.Kind == core.KindTask && record.Status == core.StatusDone && old.Status != core.StatusDone && !addsText {
		lines = append(lines, fmt.Sprintf("Add a one-line outcome so the next session knows what happened: troy_update {\"id\":%d,\"append\":\"Outcome: …\"}.", record.ID))
	}
	return strings.Join(lines, "\n"), nil
}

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
	added, removed := 0, 0
	defer func() {
		r.Usage.Set("added", JSONInt(int64(added)))
		r.Usage.Set("removed", JSONInt(int64(removed)))
	}()

	var lines, failures []string
	for _, target := range targets {
		label := fmt.Sprintf("#%d", target)
		if other, err := r.Store.Record(target); err == nil {
			label = fmt.Sprintf("#%d %s %s", target, Tagline(other.RecordSummary, r.now()), other.Title)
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
