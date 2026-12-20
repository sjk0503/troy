package web

import (
	"strconv"
	"time"

	"github.com/sjk0503/troy/internal/core"
)

// The JSON shapes of docs/HTTP-API.md, and the one place where core values become them.
// Field names are camelCase, times are milliseconds since 1970, and a list is never null.

type recordSummaryJSON struct {
	ID           int64    `json:"id"`
	ProjectID    int64    `json:"projectId"`
	Kind         string   `json:"kind"`
	Status       string   `json:"status"`
	Title        string   `json:"title"`
	Headline     string   `json:"headline"`
	Preview      string   `json:"preview"`
	Tags         []string `json:"tags"`
	Paths        []string `json:"paths"`
	Source       string   `json:"source"`
	Assignee     *string  `json:"assignee"`
	ClaimedAt    *int64   `json:"claimedAt"`
	Stale        bool     `json:"stale"`
	Holder       *string  `json:"holder"`
	IsSuperseded bool     `json:"isSuperseded"`
	LinkCount    int      `json:"linkCount"`
	CreatedAt    int64    `json:"createdAt"`
	UpdatedAt    int64    `json:"updatedAt"`
}

// Record = RecordSummary & { body, rev }: the embedded summary's fields are written inline.
type recordJSON struct {
	recordSummaryJSON
	Body string `json:"body"`
	Rev  int    `json:"rev"`
}

type projectJSON struct {
	ID        int64    `json:"id"`
	Name      string   `json:"name"`
	Summary   string   `json:"summary"`
	Paths     []string `json:"paths"`
	Status    string   `json:"status"`
	CreatedAt int64    `json:"createdAt"`
	UpdatedAt int64    `json:"updatedAt"`
}

type projectStatsJSON struct {
	Records      int    `json:"records"`
	OpenTasks    int    `json:"openTasks"`
	Doing        int    `json:"doing"`
	LastActivity *int64 `json:"lastActivity"`
}

type projectSummaryJSON struct {
	Project projectJSON      `json:"project"`
	Stats   projectStatsJSON `json:"stats"`
}

type projectRefJSON struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type recordLinkJSON struct {
	ID        int64  `json:"id"`
	SourceID  int64  `json:"sourceId"`
	TargetID  int64  `json:"targetId"`
	Relation  string `json:"relation"`
	Note      string `json:"note"`
	CreatedBy string `json:"createdBy"`
	CreatedAt int64  `json:"createdAt"`
}

type linkedRecordJSON struct {
	Link       recordLinkJSON    `json:"link"`
	Other      recordSummaryJSON `json:"other"`
	IsOutgoing bool              `json:"isOutgoing"`
	Phrase     string            `json:"phrase"`
}

type advisoryJSON struct {
	Kind   string            `json:"kind"`
	Other  recordSummaryJSON `json:"other"`
	Detail string            `json:"detail"`
}

type blockedRecordJSON struct {
	Record    recordSummaryJSON   `json:"record"`
	WaitingOn []recordSummaryJSON `json:"waitingOn"`
}

type collisionJSON struct {
	First  recordSummaryJSON `json:"first"`
	Second recordSummaryJSON `json:"second"`
	Kind   string            `json:"kind"`
	Detail string            `json:"detail"`
}

// Every kind is there, with 0 for a kind the project has no record of.
type kindCountsJSON struct {
	Task     int `json:"task"`
	Decision int `json:"decision"`
	Note     int `json:"note"`
	Result   int `json:"result"`
	Prompt   int `json:"prompt"`
}

type projectOverviewJSON struct {
	Project    projectJSON         `json:"project"`
	Stats      projectStatsJSON    `json:"stats"`
	KindCounts kindCountsJSON      `json:"kindCounts"`
	Doing      []recordSummaryJSON `json:"doing"`
	Ready      []recordSummaryJSON `json:"ready"`
	Blocked    []blockedRecordJSON `json:"blocked"`
	Collisions []collisionJSON     `json:"collisions"`
	Decisions  []recordSummaryJSON `json:"decisions"`
	Recent     []recordSummaryJSON `json:"recent"`
	// Keyed by record id, written as text because JSON object keys are text.
	Parents map[string][]int64 `json:"parents"`
	// Not in docs/HTTP-API.md: the records Parents names, so the app can show a parent by its
	// title. The app's development server sends it and the app reads it when it is there.
	ParentRecords []recordSummaryJSON `json:"parentRecords"`
}

type graphSnapshotJSON struct {
	Records   []recordSummaryJSON `json:"records"`
	Links     []recordLinkJSON    `json:"links"`
	Truncated bool                `json:"truncated"`
}

type recordDetailJSON struct {
	Record     recordJSON         `json:"record"`
	Project    projectRefJSON     `json:"project"`
	Links      []linkedRecordJSON `json:"links"`
	Advisories []advisoryJSON     `json:"advisories"`
}

// Only the fields that changed are there.
type recordVersionJSON struct {
	ID        int64     `json:"id"`
	RecordID  int64     `json:"recordId"`
	Rev       int       `json:"rev"`
	Actor     string    `json:"actor"`
	ChangedAt int64     `json:"changedAt"`
	Title     *string   `json:"title,omitempty"`
	Body      *string   `json:"body,omitempty"`
	Kind      *string   `json:"kind,omitempty"`
	Status    *string   `json:"status,omitempty"`
	Tags      *[]string `json:"tags,omitempty"`
	Paths     *[]string `json:"paths,omitempty"`
	ProjectID *int64    `json:"projectId,omitempty"`
	Assignee  *string   `json:"assignee,omitempty"`
}

type searchHitJSON struct {
	Record  recordSummaryJSON `json:"record"`
	Snippet string            `json:"snippet"`
}

type similarRecordJSON struct {
	Record recordSummaryJSON `json:"record"`
	Score  float64           `json:"score"`
}

type tagCountJSON struct {
	Tag   string `json:"tag"`
	Count int    `json:"count"`
}

type saveResultJSON struct {
	Record       recordJSON          `json:"record"`
	Links        []recordLinkJSON    `json:"links"`
	Deduplicated bool                `json:"deduplicated"`
	Similar      []similarRecordJSON `json:"similar"`
	Advisories   []advisoryJSON      `json:"advisories"`
}

type updateResultJSON struct {
	Record     recordJSON     `json:"record"`
	Changed    bool           `json:"changed"`
	Advisories []advisoryJSON `json:"advisories"`
	MovedFrom  *int64         `json:"movedFrom"`
}

type metaJSON struct {
	Version      string `json:"version"`
	OS           string `json:"os"`
	DBPath       string `json:"dbPath"`
	UsageLogPath string `json:"usageLogPath"`
	FTSAvailable bool   `json:"ftsAvailable"`
	DataVersion  int64  `json:"dataVersion"`
}

// runJSON is GET /api/run: what a second `troy ui` compares with the state file.
type runJSON struct {
	// The database whose folder holds the state file, as an absolute path.
	Database string `json:"database"`
	// The address of the Troy server the app shows, or "" for the database itself.
	Remote string `json:"remote"`
}

type doingJSON struct {
	Record      recordSummaryJSON `json:"record"`
	ProjectName string            `json:"projectName"`
}

type nowJSON struct {
	DataVersion int64                `json:"dataVersion"`
	Doing       []doingJSON          `json:"doing"`
	Projects    []projectSummaryJSON `json:"projects"`
}

type briefJSON struct {
	Text   string `json:"text"`
	Chars  int    `json:"chars"`
	Tokens int    `json:"tokens"`
}

type guideJSON struct {
	Instructions string `json:"instructions"`
	Hook         string `json:"hook"`
	AllowRule    string `json:"allowRule"`
}

type messageJSON struct {
	Message string `json:"message"`
}

type demoJSON struct {
	Project projectJSON `json:"project"`
}

type changeJSON struct {
	DataVersion int64 `json:"dataVersion"`
}

type errorJSON struct {
	Error errorBodyJSON `json:"error"`
}

type errorBodyJSON struct {
	Kind    string `json:"kind"`
	Message string `json:"message"`
}

// MARK: From core

// shapes turns core values into the JSON shapes at one moment: `stale` depends on the time.
type shapes struct {
	now time.Time
	// holder answers RecordSummary.holder for the label of a record in progress; nil is
	// "unknown" for every one.
	holder func(label string) string
}

// holderOf is "live", "ended" or "unknown" for a record in progress, and nil for any other.
func (s shapes) holderOf(record core.RecordSummary) *string {
	if record.Status != core.StatusDoing {
		return nil
	}
	state := "unknown"
	if record.Assignee != nil && s.holder != nil {
		switch answer := s.holder(*record.Assignee); answer {
		case "live", "ended":
			state = answer
		}
	}
	return &state
}

func millis(moment time.Time) int64 { return moment.UnixMilli() }

func optionalMillis(moment *time.Time) *int64 {
	if moment == nil {
		return nil
	}
	value := moment.UnixMilli()
	return &value
}

// list maps a slice, and gives an empty list (never null) for an empty or nil one.
func list[From, To any](values []From, convert func(From) To) []To {
	out := make([]To, 0, len(values))
	for _, value := range values {
		out = append(out, convert(value))
	}
	return out
}

func texts(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

// isStale reports whether a claim is older than core.LimitStaleClaimHours.
func isStale(record core.RecordSummary, now time.Time) bool {
	if record.Status != core.StatusDoing || record.ClaimedAt == nil {
		return false
	}
	return now.Sub(*record.ClaimedAt) > core.LimitStaleClaimHours*time.Hour
}

func (s shapes) summary(record core.RecordSummary) recordSummaryJSON {
	return recordSummaryJSON{
		ID:           record.ID,
		ProjectID:    record.ProjectID,
		Kind:         string(record.Kind),
		Status:       string(record.Status),
		Title:        record.Title,
		Headline:     Headline(record.Title),
		Preview:      record.Preview,
		Tags:         texts(record.Tags),
		Paths:        texts(record.Paths),
		Source:       record.Source,
		Assignee:     record.Assignee,
		ClaimedAt:    optionalMillis(record.ClaimedAt),
		Stale:        isStale(record, s.now),
		Holder:       s.holderOf(record),
		IsSuperseded: record.IsSuperseded,
		LinkCount:    record.LinkCount,
		CreatedAt:    millis(record.CreatedAt),
		UpdatedAt:    millis(record.UpdatedAt),
	}
}

func (s shapes) summaries(records []core.RecordSummary) []recordSummaryJSON {
	return list(records, s.summary)
}

func (s shapes) record(record core.Record) recordJSON {
	return recordJSON{recordSummaryJSON: s.summary(record.RecordSummary), Body: record.Body, Rev: record.Rev}
}

func projectShape(project core.Project) projectJSON {
	return projectJSON{
		ID:        project.ID,
		Name:      project.Name,
		Summary:   project.Summary,
		Paths:     texts(project.Paths),
		Status:    string(project.Status),
		CreatedAt: millis(project.CreatedAt),
		UpdatedAt: millis(project.UpdatedAt),
	}
}

func statsShape(stats core.ProjectStats) projectStatsJSON {
	return projectStatsJSON{
		Records:      stats.Records,
		OpenTasks:    stats.OpenTasks,
		Doing:        stats.Doing,
		LastActivity: optionalMillis(stats.LastActivity),
	}
}

func projectSummaryShape(summary core.ProjectSummary) projectSummaryJSON {
	return projectSummaryJSON{Project: projectShape(summary.Project), Stats: statsShape(summary.Stats)}
}

func linkShape(link core.RecordLink) recordLinkJSON {
	return recordLinkJSON{
		ID:        link.ID,
		SourceID:  link.SourceID,
		TargetID:  link.TargetID,
		Relation:  string(link.Relation),
		Note:      link.Note,
		CreatedBy: link.CreatedBy,
		CreatedAt: millis(link.CreatedAt),
	}
}

func (s shapes) linked(linked core.LinkedRecord) linkedRecordJSON {
	return linkedRecordJSON{
		Link:       linkShape(linked.Link),
		Other:      s.summary(linked.Other),
		IsOutgoing: linked.IsOutgoing,
		Phrase:     linked.Phrase(),
	}
}

func (s shapes) advisory(advisory core.Advisory) advisoryJSON {
	return advisoryJSON{Kind: string(advisory.Kind), Other: s.summary(advisory.Other), Detail: advisory.Detail}
}

func (s shapes) advisories(advisories []core.Advisory) []advisoryJSON {
	return list(advisories, s.advisory)
}

func (s shapes) blocked(blocked core.BlockedRecord) blockedRecordJSON {
	return blockedRecordJSON{Record: s.summary(blocked.Record), WaitingOn: s.summaries(blocked.WaitingOn)}
}

func (s shapes) collision(collision core.Collision) collisionJSON {
	return collisionJSON{
		First:  s.summary(collision.First),
		Second: s.summary(collision.Second),
		Kind:   string(collision.Kind),
		Detail: collision.Detail,
	}
}

func (s shapes) overview(overview core.ProjectOverview, parentRecords []core.RecordSummary) projectOverviewJSON {
	parents := make(map[string][]int64, len(overview.Parents))
	for id, ids := range overview.Parents {
		parents[strconv.FormatInt(id, 10)] = ids
	}
	return projectOverviewJSON{
		Project: projectShape(overview.Project),
		Stats:   statsShape(overview.Stats),
		KindCounts: kindCountsJSON{
			Task:     overview.KindCounts[core.KindTask],
			Decision: overview.KindCounts[core.KindDecision],
			Note:     overview.KindCounts[core.KindNote],
			Result:   overview.KindCounts[core.KindResult],
			Prompt:   overview.KindCounts[core.KindPrompt],
		},
		Doing:         s.summaries(overview.Doing),
		Ready:         s.summaries(overview.Ready),
		Blocked:       list(overview.Blocked, s.blocked),
		Collisions:    list(overview.Collisions, s.collision),
		Decisions:     s.summaries(overview.Decisions),
		Recent:        s.summaries(overview.Recent),
		Parents:       parents,
		ParentRecords: s.summaries(parentRecords),
	}
}

func (s shapes) graph(graph core.GraphSnapshot) graphSnapshotJSON {
	return graphSnapshotJSON{
		Records:   s.summaries(graph.Records),
		Links:     list(graph.Links, linkShape),
		Truncated: graph.Truncated,
	}
}

func (s shapes) detail(detail core.RecordDetail, project core.Project) recordDetailJSON {
	return recordDetailJSON{
		Record:     s.record(detail.Record),
		Project:    projectRefJSON{ID: project.ID, Name: project.Name},
		Links:      list(detail.Links, s.linked),
		Advisories: s.advisories(detail.Advisories),
	}
}

func versionShape(version core.RecordVersion) recordVersionJSON {
	out := recordVersionJSON{
		ID:        version.ID,
		RecordID:  version.RecordID,
		Rev:       version.Rev,
		Actor:     version.Actor,
		ChangedAt: millis(version.ChangedAt),
		Title:     version.Title,
		Body:      version.Body,
		ProjectID: version.ProjectID,
		Assignee:  version.Assignee,
	}
	if version.Kind != nil {
		kind := string(*version.Kind)
		out.Kind = &kind
	}
	if version.Status != nil {
		status := string(*version.Status)
		out.Status = &status
	}
	// A list that was empty before the change is written as [], not left out.
	if version.Tags != nil {
		tags := texts(*version.Tags)
		out.Tags = &tags
	}
	if version.Paths != nil {
		paths := texts(*version.Paths)
		out.Paths = &paths
	}
	return out
}

func (s shapes) hit(hit core.SearchHit) searchHitJSON {
	return searchHitJSON{Record: s.summary(hit.Record), Snippet: hit.Snippet}
}

func (s shapes) similar(similar core.SimilarRecord) similarRecordJSON {
	return similarRecordJSON{Record: s.summary(similar.Record), Score: similar.Score}
}

func tagShape(tag core.TagCount) tagCountJSON {
	return tagCountJSON{Tag: tag.Tag, Count: tag.Count}
}

func (s shapes) saved(result core.SaveResult) saveResultJSON {
	return saveResultJSON{
		Record:       s.record(result.Record),
		Links:        list(result.Links, linkShape),
		Deduplicated: result.Deduplicated,
		Similar:      list(result.Similar, s.similar),
		Advisories:   s.advisories(result.Advisories),
	}
}

func (s shapes) updated(result core.UpdateResult) updateResultJSON {
	return updateResultJSON{
		Record:     s.record(result.Record),
		Changed:    result.Changed,
		Advisories: s.advisories(result.Advisories),
		MovedFrom:  result.MovedFrom,
	}
}
