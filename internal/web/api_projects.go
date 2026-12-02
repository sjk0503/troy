package web

import (
	"sort"
	"unicode/utf8"

	"github.com/sjk0503/troy/internal/core"
)

// Projects.

// GET /api/projects?archived=1
func (c *call) projects() (answer, error) {
	projects, err := c.server.store.Projects(flagParam(c.request.URL.Query(), "archived"))
	if err != nil {
		return answer{}, err
	}
	return jsonAnswer(list(projects, projectSummaryShape))
}

// POST /api/projects
func (c *call) createProject() (answer, error) {
	var body struct {
		Name    string   `json:"name"`
		Summary string   `json:"summary"`
		Paths   []string `json:"paths"`
	}
	if err := readBody(c.writer, c.request, &body); err != nil {
		return answer{}, err
	}
	project, err := c.server.store.CreateProject(body.Name, body.Summary, body.Paths)
	if err != nil {
		return answer{}, err
	}
	return jsonAnswer(projectShape(project))
}

// PATCH /api/projects/{id}. `paths` replaces the list.
func (c *call) updateProject() (answer, error) {
	id, err := c.id(0, "project")
	if err != nil {
		return answer{}, err
	}
	var body struct {
		Name    *string   `json:"name"`
		Summary *string   `json:"summary"`
		Status  *string   `json:"status"`
		Paths   *[]string `json:"paths"`
	}
	if err := readBody(c.writer, c.request, &body); err != nil {
		return answer{}, err
	}
	patch := core.ProjectPatch{Name: body.Name, Summary: body.Summary, Paths: body.Paths}
	if body.Status != nil {
		// The store refuses a status that is none of its own, in its own words.
		status := core.ProjectStatus(*body.Status)
		patch.Status = &status
	}
	project, err := c.server.store.UpdateProject(id, patch)
	if err != nil {
		return answer{}, err
	}
	return jsonAnswer(projectShape(project))
}

// DELETE /api/projects/{id}
func (c *call) deleteProject() (answer, error) {
	id, err := c.id(0, "project")
	if err != nil {
		return answer{}, err
	}
	if err := c.server.store.DeleteProject(id); err != nil {
		return answer{}, err
	}
	return noContent()
}

// GET /api/projects/{id}/overview. The app is shown what changed, replaced records included.
func (c *call) overview() (answer, error) {
	id, err := c.id(0, "project")
	if err != nil {
		return answer{}, err
	}
	store := c.server.store
	overview, err := store.Overview(id, false)
	if err != nil {
		return answer{}, err
	}
	return jsonAnswer(c.shapes.overview(overview, parentRecords(store, overview)))
}

// parentRecords is the records the overview's Parents names, by id. Not in docs/HTTP-API.md
// (see projectOverviewJSON). A parent that is gone by the time it is read is left out.
func parentRecords(store *core.Store, overview core.ProjectOverview) []core.RecordSummary {
	known := map[int64]core.RecordSummary{}
	keep := func(records ...core.RecordSummary) {
		for _, record := range records {
			known[record.ID] = record
		}
	}
	keep(overview.Doing...)
	keep(overview.Ready...)
	keep(overview.Decisions...)
	keep(overview.Recent...)
	for _, blocked := range overview.Blocked {
		keep(blocked.Record)
		keep(blocked.WaitingOn...)
	}
	for _, collision := range overview.Collisions {
		keep(collision.First, collision.Second)
	}
	wanted := map[int64]bool{}
	for _, parents := range overview.Parents {
		for _, parent := range parents {
			wanted[parent] = true
		}
	}
	ids := make([]int64, 0, len(wanted))
	for id := range wanted {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	records := make([]core.RecordSummary, 0, len(ids))
	for _, id := range ids {
		if record, listed := known[id]; listed {
			records = append(records, record)
		} else if record, err := store.Record(id); err == nil {
			records = append(records, record.RecordSummary)
		}
	}
	return records
}

// GET /api/projects/{id}/brief?sessionStart=0|1: what troy_context returns for the project, or
// what the session-start hook prints, with its size.
func (c *call) brief() (answer, error) {
	id, err := c.id(0, "project")
	if err != nil {
		return answer{}, err
	}
	deps := c.server.deps
	if deps.Brief == nil {
		return answer{}, notConnected("the session brief")
	}
	// A project that does not exist is 404 here, whatever the function makes of it.
	if _, err := c.server.store.Project(id); err != nil {
		return answer{}, err
	}
	text, err := deps.Brief(id, flagParam(c.request.URL.Query(), "sessionStart"))
	if err != nil {
		return answer{}, err
	}
	estimate := deps.TokenEstimate
	if estimate == nil {
		estimate = estimateTokens
	}
	return jsonAnswer(briefJSON{Text: text, Chars: utf8.RuneCountInString(text), Tokens: estimate(text)})
}

// GET /api/projects/{id}/export: the project as one Markdown file, as a download.
func (c *call) exportProject() (answer, error) {
	id, err := c.id(0, "project")
	if err != nil {
		return answer{}, err
	}
	store := c.server.store
	project, err := store.Project(id)
	if err != nil {
		return answer{}, err
	}
	text, err := store.ExportMarkdown(&id)
	if err != nil {
		return answer{}, err
	}
	return download(project.Name, ".md", "text/markdown; charset=utf-8", []byte(text))
}

// GET /api/export: every project in one Markdown file. Not in docs/HTTP-API.md: the Swift app
// offered "All projects" when exporting, and the web app asks for it here.
func (c *call) exportAll() (answer, error) {
	text, err := c.server.store.ExportMarkdown(nil)
	if err != nil {
		return answer{}, err
	}
	return download("Troy", ".md", "text/markdown; charset=utf-8", []byte(text))
}

// estimateTokens is the rough token count of a text, by the rule `troy stats` uses (Swift:
// UsageSummary.tokens): about four ASCII characters per token and about one and a half of any
// other. Troy cannot tokenize; exact numbers are in each client's own session logs.
func estimateTokens(text string) int {
	chars := utf8.RuneCountInString(text)
	other := float64(len(text)-chars) / 2
	if other < 0 {
		other = 0
	}
	ascii := float64(chars) - other
	if ascii < 0 {
		ascii = 0
	}
	return int(ascii/4 + other/1.5 + 0.5)
}
