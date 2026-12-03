package web

import (
	"github.com/sjk0503/troy/internal/core"
)

// Records, search, links and the graph.

// projectParam reads `project`, nil when it is left out, which means every project. A project
// that is named and does not exist is an error on every endpoint, as it is for the graph and
// the overview: an empty list would look like a project that has nothing in it.
func (c *call) projectParam() (*int64, error) {
	id, err := idParam(c.request.URL.Query(), "project")
	if err != nil || id == nil {
		return nil, err
	}
	if _, err := c.server.store.Project(*id); err != nil {
		return nil, err
	}
	return id, nil
}

// GET /api/records?project=&kind=&status=&tag=&superseded=1&sort=updated|created&limit=&offset=
// Records another record has replaced are listed only with superseded=1.
func (c *call) records() (answer, error) {
	query := c.request.URL.Query()
	project, err := c.projectParam()
	if err != nil {
		return answer{}, err
	}
	kinds, err := kindsParam(query, "kind")
	if err != nil {
		return answer{}, err
	}
	statuses, err := statusesParam(query, "status")
	if err != nil {
		return answer{}, err
	}
	var order core.RecordSort
	switch name := query.Get("sort"); name {
	case "", "updated":
		order = core.SortUpdatedDescending
	case "created":
		order = core.SortCreatedDescending
	default:
		return answer{}, invalid("%q is not a sort order. Use updated or created.", name)
	}
	limit, err := limitParam(query)
	if err != nil {
		return answer{}, err
	}
	offset, _, err := numberParam(query, "offset")
	if err != nil {
		return answer{}, err
	}
	records, err := c.server.store.List(core.RecordQuery{
		ProjectID:         project,
		Kinds:             kinds,
		Statuses:          statuses,
		Tag:               query.Get("tag"),
		ExcludeSuperseded: !flagParam(query, "superseded"),
		Sort:              order,
		Limit:             limit,
		Offset:            int(min(offset, 1_000_000_000)),
	})
	if err != nil {
		return answer{}, err
	}
	return jsonAnswer(c.shapes.summaries(records))
}

// GET /api/records/{id}
func (c *call) record() (answer, error) {
	id, err := c.id(0, "record")
	if err != nil {
		return answer{}, err
	}
	store := c.server.store
	detail, err := store.Detail(id)
	if err != nil {
		return answer{}, err
	}
	project, err := store.Project(detail.Record.ProjectID)
	if err != nil {
		return answer{}, err
	}
	return jsonAnswer(c.shapes.detail(detail, project))
}

// GET /api/records/{id}/versions, newest first.
func (c *call) versions() (answer, error) {
	id, err := c.id(0, "record")
	if err != nil {
		return answer{}, err
	}
	versions, err := c.server.store.Versions(id, core.LimitVersionKeep)
	if err != nil {
		return answer{}, err
	}
	return jsonAnswer(list(versions, versionShape))
}

// POST /api/records
func (c *call) createRecord() (answer, error) {
	var body struct {
		ProjectID *int64   `json:"projectId"`
		Kind      string   `json:"kind"`
		Title     string   `json:"title"`
		Body      string   `json:"body"`
		Tags      []string `json:"tags"`
		Paths     []string `json:"paths"`
		Status    string   `json:"status"`
		Parent    *int64   `json:"parent"`
		Links     []struct {
			To       *int64 `json:"to"`
			Relation string `json:"relation"`
			Note     string `json:"note"`
		} `json:"links"`
	}
	if err := readBody(c.writer, c.request, &body); err != nil {
		return answer{}, err
	}
	if body.ProjectID == nil {
		return answer{}, invalid(`A record belongs to a project: "projectId" is missing.`)
	}
	// Kind, status and relation go to the store as they came: it refuses what is none of its
	// own, in its own words.
	draft := core.RecordDraft{
		ProjectID: *body.ProjectID,
		Kind:      core.RecordKind(body.Kind),
		Title:     body.Title,
		Body:      body.Body,
		Tags:      body.Tags,
		Paths:     body.Paths,
		Status:    core.RecordStatus(body.Status),
		Parent:    body.Parent,
	}
	for _, link := range body.Links {
		if link.To == nil {
			return answer{}, invalid(`A link names the record it points to: "to" is missing.`)
		}
		draft.Links = append(draft.Links, core.LinkDraft{To: *link.To, Relation: core.Relation(link.Relation), Note: link.Note})
	}
	result, err := c.server.store.Create(draft)
	if err != nil {
		return answer{}, err
	}
	return jsonAnswer(c.shapes.saved(result))
}

// PATCH /api/records/{id}. A change made in the app is the person's decision, so it always
// takes over a claim.
func (c *call) updateRecord() (answer, error) {
	id, err := c.id(0, "record")
	if err != nil {
		return answer{}, err
	}
	var body struct {
		Title       *string   `json:"title"`
		Body        *string   `json:"body"`
		Append      *string   `json:"append"`
		Kind        *string   `json:"kind"`
		Status      *string   `json:"status"`
		Tags        *[]string `json:"tags"`
		Paths       *[]string `json:"paths"`
		ProjectID   *int64    `json:"projectId"`
		ExpectedRev *int      `json:"expectedRev"`
	}
	if err := readBody(c.writer, c.request, &body); err != nil {
		return answer{}, err
	}
	patch := core.RecordPatch{
		Title:       body.Title,
		Body:        body.Body,
		Append:      body.Append,
		Tags:        body.Tags,
		Paths:       body.Paths,
		ProjectID:   body.ProjectID,
		Takeover:    true,
		ExpectedRev: body.ExpectedRev,
	}
	if body.Kind != nil {
		kind := core.RecordKind(*body.Kind)
		patch.Kind = &kind
	}
	if body.Status != nil {
		status := core.RecordStatus(*body.Status)
		patch.Status = &status
	}
	result, err := c.server.store.Update(id, patch)
	if err != nil {
		return answer{}, err
	}
	return jsonAnswer(c.shapes.updated(result))
}

// DELETE /api/records/{id}
func (c *call) deleteRecord() (answer, error) {
	id, err := c.id(0, "record")
	if err != nil {
		return answer{}, err
	}
	if err := c.server.store.Delete(id); err != nil {
		return answer{}, err
	}
	return noContent()
}

// GET /api/search?q=&project=&kind=&status=&tag=&limit=
func (c *call) search() (answer, error) {
	query := c.request.URL.Query()
	project, err := c.projectParam()
	if err != nil {
		return answer{}, err
	}
	kinds, err := kindsParam(query, "kind")
	if err != nil {
		return answer{}, err
	}
	statuses, err := statusesParam(query, "status")
	if err != nil {
		return answer{}, err
	}
	limit, err := limitParam(query)
	if err != nil {
		return answer{}, err
	}
	hits, err := c.server.store.Search(core.SearchQuery{
		Text:      query.Get("q"),
		ProjectID: project,
		Kinds:     kinds,
		Statuses:  statuses,
		Tag:       query.Get("tag"),
		Limit:     limit,
	})
	if err != nil {
		return answer{}, err
	}
	return jsonAnswer(list(hits, c.shapes.hit))
}

// GET /api/similar?title=&tags=a,b&project=&exclude=1,2: the records of one project that
// resemble a title and tags, best first.
func (c *call) similar() (answer, error) {
	query := c.request.URL.Query()
	project, err := c.projectParam()
	if err != nil {
		return answer{}, err
	}
	if project == nil {
		return answer{}, invalid("Similar records are looked up in one project: pass project.")
	}
	var excluding []int64
	for _, item := range listParam(query, "exclude") {
		id, isNumber := parseNumber(item)
		if !isNumber {
			return answer{}, invalid("%q is not a number for exclude.", item)
		}
		excluding = append(excluding, id)
	}
	similar, err := c.server.store.Similar(query.Get("title"), listParam(query, "tags"), *project, excluding, core.DefaultSimilarLimit)
	if err != nil {
		return answer{}, err
	}
	return jsonAnswer(list(similar, c.shapes.similar))
}

// GET /api/tags?project=
func (c *call) tags() (answer, error) {
	project, err := c.projectParam()
	if err != nil {
		return answer{}, err
	}
	tags, err := c.server.store.Tags(project)
	if err != nil {
		return answer{}, err
	}
	return jsonAnswer(list(tags, tagShape))
}

// POST /api/links
func (c *call) createLink() (answer, error) {
	var body struct {
		From     *int64 `json:"from"`
		To       *int64 `json:"to"`
		Relation string `json:"relation"`
		Note     string `json:"note"`
	}
	if err := readBody(c.writer, c.request, &body); err != nil {
		return answer{}, err
	}
	if body.From == nil || body.To == nil {
		return answer{}, invalid(`A link joins two records: "from" and "to" are their numbers.`)
	}
	link, err := c.server.store.Link(*body.From, *body.To, core.Relation(body.Relation), body.Note)
	if err != nil {
		return answer{}, err
	}
	return jsonAnswer(linkShape(link))
}

// DELETE /api/links/{id}
func (c *call) deleteLink() (answer, error) {
	id, err := c.id(0, "link")
	if err != nil {
		return answer{}, err
	}
	if err := c.server.store.DeleteLink(id); err != nil {
		return answer{}, err
	}
	return noContent()
}

// GET /api/graph?project=
func (c *call) graph() (answer, error) {
	project, err := idParam(c.request.URL.Query(), "project")
	if err != nil {
		return answer{}, err
	}
	graph, err := c.server.store.Graph(project)
	if err != nil {
		return answer{}, err
	}
	return jsonAnswer(c.shapes.graph(graph))
}
