package core

import (
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/sjk0503/troy/internal/sqlitedb"
)

// checkedDraft is a draft whose fields passed validation and normalization.
type checkedDraft struct {
	projectID int64
	kind      RecordKind
	title     string
	body      string
	tags      []string
	paths     []string
	status    RecordStatus
	parent    *int64
	links     []LinkDraft
}

func checkDraft(draft RecordDraft) (checkedDraft, error) {
	var checked checkedDraft
	var err error
	checked.projectID = draft.ProjectID
	if err = checkKind(draft.Kind); err != nil {
		return checkedDraft{}, err
	}
	checked.kind = draft.Kind
	if checked.title, err = requiredText(draft.Title, "Title", LimitTitle); err != nil {
		return checkedDraft{}, err
	}
	if checked.body, err = verbatimText(draft.Body, "Body", LimitBody); err != nil {
		return checkedDraft{}, err
	}
	if checked.tags, err = normalizeTags(draft.Tags); err != nil {
		return checkedDraft{}, err
	}
	if checked.paths, err = recordPaths(draft.Paths); err != nil {
		return checkedDraft{}, err
	}
	checked.status = draft.Status
	if checked.status == "" {
		checked.status = StatusOpen
	}
	if err = checkStatus(checked.status); err != nil {
		return checkedDraft{}, err
	}
	checked.parent = draft.Parent
	if len(draft.Links) > LimitDraftLinks {
		return checkedDraft{}, invalid(fmt.Sprintf("A record can be saved with at most %d links; got %d.", LimitDraftLinks, len(draft.Links)))
	}
	checked.links = make([]LinkDraft, 0, len(draft.Links))
	for _, link := range draft.Links {
		note, err := optionalText(link.Note, "Link note", LimitLinkNote)
		if err != nil {
			return checkedDraft{}, err
		}
		if err := checkRelation(link.Relation); err != nil {
			return checkedDraft{}, err
		}
		checked.links = append(checked.links, LinkDraft{To: link.To, Relation: link.Relation, Note: note})
	}
	return checked, nil
}

// checkedPatch is a patch whose fields passed validation and normalization.
type checkedPatch struct {
	title       *string
	body        *string
	append      *string
	kind        *RecordKind
	status      *RecordStatus
	tags        *[]string
	paths       *[]string
	projectID   *int64
	takeover    bool
	expectedRev *int
}

func checkPatch(patch RecordPatch) (checkedPatch, error) {
	if patch.Body != nil && patch.Append != nil {
		return checkedPatch{}, invalid("Pass either body (replace the text) or append (add to it), not both.")
	}
	var checked checkedPatch
	if patch.Title != nil {
		title, err := requiredText(*patch.Title, "Title", LimitTitle)
		if err != nil {
			return checkedPatch{}, err
		}
		checked.title = &title
	}
	if patch.Body != nil {
		body, err := verbatimText(*patch.Body, "Body", LimitBody)
		if err != nil {
			return checkedPatch{}, err
		}
		checked.body = &body
	}
	if patch.Append != nil {
		added, err := verbatimText(*patch.Append, "Appended text", LimitBody)
		if err != nil {
			return checkedPatch{}, err
		}
		checked.append = &added
	}
	if patch.Kind != nil {
		if err := checkKind(*patch.Kind); err != nil {
			return checkedPatch{}, err
		}
		kind := *patch.Kind
		checked.kind = &kind
	}
	if patch.Status != nil {
		if err := checkStatus(*patch.Status); err != nil {
			return checkedPatch{}, err
		}
		status := *patch.Status
		checked.status = &status
	}
	if patch.Tags != nil {
		tags, err := normalizeTags(*patch.Tags)
		if err != nil {
			return checkedPatch{}, err
		}
		checked.tags = &tags
	}
	if patch.Paths != nil {
		paths, err := recordPaths(*patch.Paths)
		if err != nil {
			return checkedPatch{}, err
		}
		checked.paths = &paths
	}
	checked.projectID = patch.ProjectID
	checked.takeover = patch.Takeover
	checked.expectedRev = patch.ExpectedRev
	return checked, nil
}

// In Swift a kind, a status or a relation is an enum and cannot hold anything else. Here they
// are strings, so a value that is none of them is refused before the database's own CHECK
// would refuse it with a message nobody can act on.

func checkKind(kind RecordKind) error {
	if !kind.valid() {
		return invalid(fmt.Sprintf("\"%s\" is not a record kind. Use task, decision, note, result or prompt.", string(kind)))
	}
	return nil
}

func checkStatus(status RecordStatus) error {
	if !status.valid() {
		return invalid(fmt.Sprintf("\"%s\" is not a status. Use open, doing, done or dropped.", string(status)))
	}
	return nil
}

func checkRelation(relation Relation) error {
	if !relation.valid() {
		return invalid(fmt.Sprintf(
			"\"%s\" is not a relation. Use part_of, depends_on, derived_from, supersedes, relates_to or conflicts_with.", string(relation)))
	}
	return nil
}

type insertOutcome struct {
	id           int64
	links        []RecordLink
	deduplicated bool
}

func (s *Store) fetchRecord(db *sqlitedb.DB, id int64) (Record, error) {
	record, found, err := sqlitedb.First(db,
		"SELECT "+summaryColumns("r")+", r.body, r.rev FROM records r WHERE r.id = ?", []any{id}, readRecord)
	if err != nil {
		return Record{}, err
	}
	if !found {
		return Record{}, notFound(fmt.Sprintf("No record #%d.", id))
	}
	return record, nil
}

func (s *Store) requireRecord(db *sqlitedb.DB, id int64) error {
	exists, err := db.Exists("SELECT 1 FROM records WHERE id = ?", id)
	if err != nil {
		return err
	}
	if !exists {
		return notFound(fmt.Sprintf("No record #%d.", id))
	}
	return nil
}

func (s *Store) listRecords(db *sqlitedb.DB, query RecordQuery) ([]RecordSummary, error) {
	var clauses []string
	var args []any
	appendFilters(&clauses, &args, query.ProjectID, query.Kinds, query.Statuses, query.Tag)
	if query.ExcludeSuperseded {
		clauses = append(clauses, "NOT EXISTS (SELECT 1 FROM links WHERE target_id = r.id AND relation = 'supersedes')")
	}
	order := "r.updated_at DESC, r.id DESC"
	if query.Sort == SortCreatedDescending {
		order = "r.created_at DESC, r.id DESC"
	}
	limit := query.Limit
	if limit == 0 {
		limit = DefaultListLimit
	}
	limit = min(max(limit, 0), LimitListLimit)
	offset := max(query.Offset, 0)
	args = append(args, limit, offset)
	whereSQL := ""
	if len(clauses) > 0 {
		whereSQL = "WHERE " + strings.Join(clauses, " AND ")
	}
	return sqlitedb.Collect(db,
		"SELECT "+summaryColumns("r")+" FROM records r "+whereSQL+" ORDER BY "+order+" LIMIT ? OFFSET ?", args, readSummary)
}

// appendFilters adds the filters shared by List and Search. The records table is aliased `r`.
func appendFilters(clauses *[]string, args *[]any, projectID *int64, kinds []RecordKind, statuses []RecordStatus, tag string) {
	if projectID != nil {
		*clauses = append(*clauses, "r.project_id = ?")
		*args = append(*args, *projectID)
	}
	if names := sortedNames(kinds); len(names) > 0 {
		*clauses = append(*clauses, "r.kind IN ("+placeholders(len(names))+")")
		for _, name := range names {
			*args = append(*args, name)
		}
	}
	if names := sortedNames(statuses); len(names) > 0 {
		*clauses = append(*clauses, "r.status IN ("+placeholders(len(names))+")")
		for _, name := range names {
			*args = append(*args, name)
		}
	}
	if tag = trimWhitespace(tag); tag != "" {
		*clauses = append(*clauses, "EXISTS (SELECT 1 FROM json_each(r.tags) WHERE value = ? COLLATE NOCASE)")
		*args = append(*args, tag)
	}
}

// sortedNames is a set of kinds or statuses as their stored names, each once, in order.
func sortedNames[T ~string](values []T) []string {
	names := make([]string, 0, len(values))
	for _, value := range values {
		if name := string(value); !containsString(names, name) {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names
}

// MARK: Create

func (s *Store) insertRecord(db *sqlitedb.DB, draft checkedDraft, agent string) (outcome insertOutcome, wrote bool, err error) {
	exists, err := db.Exists("SELECT 1 FROM projects WHERE id = ?", draft.projectID)
	if err != nil {
		return insertOutcome{}, false, err
	}
	if !exists {
		return insertOutcome{}, false, notFound(fmt.Sprintf("No project #%d.", draft.projectID))
	}
	now := s.nowMillis()
	windowStart := now - int64(LimitDedupeWindowSeconds)*1000
	existing, err := db.OptInt(
		"SELECT id FROM records\n"+
			"WHERE project_id = ? AND kind = ? AND title = ? AND body = ? AND tags = ? AND paths = ? AND status = ?\n"+
			"  AND source = ? AND created_at >= ?\n"+
			"ORDER BY id DESC LIMIT 1",
		draft.projectID, string(draft.kind), draft.title, draft.body,
		encodeStrings(draft.tags), encodeStrings(draft.paths), string(draft.status),
		agent, windowStart)
	if err != nil {
		return insertOutcome{}, false, err
	}
	if existing != nil {
		// The record is already there, but this call may carry links the first one did not.
		var links []RecordLink
		wrote := false
		wanted := draft.links
		if draft.parent != nil {
			wanted = append([]LinkDraft{{To: *draft.parent, Relation: PartOf}}, wanted...)
		}
		for _, draftLink := range wanted {
			added, addedWrote, err := s.insertLink(db, *existing, draftLink.To, draftLink.Relation, draftLink.Note, agent)
			if err != nil {
				return insertOutcome{}, false, err
			}
			if addedWrote {
				wrote = true
			}
			links = appendLinkOnce(links, added)
		}
		return insertOutcome{id: *existing, links: links, deduplicated: true}, wrote, nil
	}
	claim := draft.status == StatusDoing
	var assignee, claimedAt any
	if claim {
		assignee, claimedAt = agent, now
	}
	_, err = db.Run(
		"INSERT INTO records (project_id, kind, status, title, body, tags, paths, source, assignee, claimed_at, rev, created_at, updated_at, updated_by)\n"+
			"VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1, ?, ?, ?)",
		draft.projectID, string(draft.kind), string(draft.status), draft.title, draft.body,
		encodeStrings(draft.tags), encodeStrings(draft.paths), agent,
		assignee, claimedAt, now, now, agent)
	if err != nil {
		return insertOutcome{}, false, err
	}
	id := db.LastInsertRowID()
	var created []RecordLink
	if draft.parent != nil {
		link, _, err := s.insertLink(db, id, *draft.parent, PartOf, "", agent)
		if err != nil {
			return insertOutcome{}, false, err
		}
		created = appendLinkOnce(created, link)
	}
	for _, draftLink := range draft.links {
		link, _, err := s.insertLink(db, id, draftLink.To, draftLink.Relation, draftLink.Note, agent)
		if err != nil {
			return insertOutcome{}, false, err
		}
		created = appendLinkOnce(created, link)
	}
	return insertOutcome{id: id, links: created, deduplicated: false}, true, nil
}

func appendLinkOnce(links []RecordLink, link RecordLink) []RecordLink {
	for _, existing := range links {
		if existing.ID == link.ID {
			return links
		}
	}
	return append(links, link)
}

// MARK: Update

type oldRow struct {
	projectID  int64
	kind       RecordKind
	status     RecordStatus
	title      string
	tags       []string
	paths      []string
	assignee   *string
	claimedAt  *int64
	rev        int
	updatedAt  int64
	updatedBy  string
	bodyLength int
}

type patchOutcome struct {
	// False when the patch changed nothing; nothing was written.
	changed bool
	// The project the record was in, when this patch moved it.
	movedFrom *int64
}

func (s *Store) applyPatch(db *sqlitedb.DB, id int64, patch checkedPatch, agent string) (patchOutcome, error) {
	old, found, err := sqlitedb.First(db,
		"SELECT project_id, kind, status, title, tags, paths, assignee, claimed_at, rev, updated_at, updated_by, length(body) FROM records WHERE id = ?",
		[]any{id},
		func(row *sqlitedb.Row) oldRow {
			var old oldRow
			old.projectID = row.Int()
			old.kind = KindNote
			if kind, ok := ParseRecordKind(row.Text()); ok {
				old.kind = kind
			}
			old.status = StatusOpen
			if status, ok := ParseRecordStatus(row.Text()); ok {
				old.status = status
			}
			old.title = row.Text()
			old.tags = decodeStrings(row.Text())
			old.paths = decodeStrings(row.Text())
			old.assignee = row.OptText()
			old.claimedAt = row.OptInt()
			old.rev = int(row.Int())
			old.updatedAt = row.Int()
			old.updatedBy = row.Text()
			old.bodyLength = int(row.Int())
			return old
		})
	if err != nil {
		return patchOutcome{}, err
	}
	if !found {
		return patchOutcome{}, notFound(fmt.Sprintf("No record #%d.", id))
	}

	if patch.expectedRev != nil && *patch.expectedRev != old.rev {
		return patchOutcome{}, conflict(fmt.Sprintf(
			"#%d changed since you read it (it is at revision %d, you expected %d). Read it again and redo the change.",
			id, old.rev, *patch.expectedRev))
	}
	now := s.nowMillis()
	var sets []string
	var args []any

	if patch.title != nil && *patch.title != old.title {
		sets = append(sets, "title = ?")
		args = append(args, *patch.title)
	}
	if patch.body != nil {
		current, _, err := sqlitedb.First(db, "SELECT body FROM records WHERE id = ?", []any{id},
			func(row *sqlitedb.Row) string { return row.Text() })
		if err != nil {
			return patchOutcome{}, err
		}
		if *patch.body != current {
			sets = append(sets, "body = ?")
			args = append(args, *patch.body)
		}
	}
	if patch.append != nil && *patch.append != "" {
		appended := characterCount(*patch.append)
		added := appended
		if old.bodyLength != 0 {
			added = old.bodyLength + 2 + appended
		}
		if added > LimitBody {
			return patchOutcome{}, invalid(fmt.Sprintf(
				"Appending %d characters would make #%d %d characters long; the limit is %d.", appended, id, added, LimitBody))
		}
		sets = append(sets, "body = CASE WHEN body = '' THEN ? ELSE body || char(10) || char(10) || ? END")
		args = append(args, *patch.append, *patch.append)
	}
	if patch.kind != nil && *patch.kind != old.kind {
		sets = append(sets, "kind = ?")
		args = append(args, string(*patch.kind))
	}
	if patch.tags != nil && !slices.Equal(*patch.tags, old.tags) {
		sets = append(sets, "tags = ?")
		args = append(args, encodeStrings(*patch.tags))
	}
	if patch.paths != nil && !slices.Equal(*patch.paths, old.paths) {
		sets = append(sets, "paths = ?")
		args = append(args, encodeStrings(*patch.paths))
	}
	// While another agent holds the record, a status change or a move needs an explicit takeover.
	// Checking only "doing" would leave a way round the claim: set it to open, then claim it.
	heldByOther := old.status == StatusDoing && old.assignee != nil && *old.assignee != agent
	holder := ""
	if old.assignee != nil {
		holder = *old.assignee
	}
	// A holder whose session has ended (SetHolderEnded) needs no takeover. Asked once, and
	// only when the answer decides something: a status change or a move of a record another
	// agent holds, without Takeover.
	takeover := patch.takeover
	moves := patch.projectID != nil && *patch.projectID != old.projectID
	if heldByOther && !takeover && (patch.status != nil || moves) && s.holderEnded != nil {
		takeover = s.holderEnded(holder)
	}
	claimed := ""
	if old.claimedAt != nil {
		claimed = ", claimed " + AgeAgo(clockDate(*old.claimedAt), clockDate(now))
	}
	var movedFrom *int64
	if moves {
		state, found, err := sqlitedb.First(db, "SELECT status FROM projects WHERE id = ?", []any{*patch.projectID},
			func(row *sqlitedb.Row) string { return row.Text() })
		if err != nil {
			return patchOutcome{}, err
		}
		if !found {
			return patchOutcome{}, notFound(fmt.Sprintf("No project #%d.", *patch.projectID))
		}
		// Checked here, in the write, because the project can be archived while a caller decides.
		if state == string(ProjectArchived) {
			return patchOutcome{}, conflict(fmt.Sprintf(
				"Project #%d is archived, so nothing is moved into it. Unarchive it first.", *patch.projectID))
		}
		// Moved, the record would leave the project its holder works in and reads.
		if heldByOther && !takeover {
			return patchOutcome{}, conflict(fmt.Sprintf(
				"#%d is in progress by %s%s, so it stays in its project. Leave it there, or take it over if that session is gone.",
				id, holder, claimed))
		}
		sets = append(sets, "project_id = ?")
		args = append(args, *patch.projectID)
		from := old.projectID
		movedFrom = &from
	}

	if patch.status != nil {
		status := *patch.status
		claims := false
		clears := false
		if heldByOther && !takeover {
			return patchOutcome{}, conflict(fmt.Sprintf(
				"#%d is in progress by %s%s. Pick other work, or take it over if that session is gone.", id, holder, claimed))
		}
		if status == StatusDoing {
			claims = old.status != StatusDoing || heldByOther || old.assignee == nil
		} else if old.status == StatusDoing {
			clears = true
		}
		if status != old.status {
			sets = append(sets, "status = ?")
			args = append(args, string(status))
		}
		if claims {
			sets = append(sets, "assignee = ?")
			args = append(args, agent)
			sets = append(sets, "claimed_at = ?")
			args = append(args, now)
		} else if clears {
			sets = append(sets, "assignee = NULL")
			sets = append(sets, "claimed_at = NULL")
		}
	}

	if len(sets) == 0 {
		return patchOutcome{changed: false}, nil
	}
	// Moved and nothing else: the record says the same as before, only somewhere else.
	onlyMoved := movedFrom != nil && len(sets) == 1
	sets = append(sets, "rev = rev + 1")
	sets = append(sets, "updated_at = ?")
	args = append(args, max(now, old.updatedAt+1))
	sets = append(sets, "updated_by = ?")
	args = append(args, agent)
	args = append(args, id)
	if _, err := db.Run("UPDATE records SET "+strings.Join(sets, ", ")+" WHERE id = ?", args...); err != nil {
		return patchOutcome{}, err
	}
	if onlyMoved {
		// The history has the move with its own time and author: the version trigger took
		// them from the row as it was just written. The record itself keeps the time its
		// content last changed, because that is what "recent" is read from. Left at now, a
		// batch of old records moved into a project would stand above its latest work, each
		// of them as fresh as the move. (This second write is not one the trigger records.)
		_, err := db.Run("UPDATE records SET updated_at = ?, updated_by = ? WHERE id = ?", old.updatedAt, old.updatedBy, id)
		if err != nil {
			return patchOutcome{}, err
		}
	}
	return patchOutcome{changed: true, movedFrom: movedFrom}, nil
}

// MARK: History and tags

func (s *Store) fetchVersions(db *sqlitedb.DB, id int64, limit int) ([]RecordVersion, error) {
	if err := s.requireRecord(db, id); err != nil {
		return nil, err
	}
	count := min(max(limit, 0), LimitVersionKeep)
	return sqlitedb.Collect(db,
		"SELECT id, record_id, rev, changed, actor, created_at FROM record_versions WHERE record_id = ? ORDER BY id DESC LIMIT ?",
		[]any{id, count},
		func(row *sqlitedb.Row) RecordVersion {
			var version RecordVersion
			version.ID = row.Int()
			version.RecordID = row.Int()
			version.Rev = int(row.Int())
			changed := row.Text()
			version.Actor = row.Text()
			version.ChangedAt = clockDate(row.Int())
			// The trigger stores the previous values of the changed fields as one JSON object.
			var object map[string]json.RawMessage
			if json.Unmarshal([]byte(changed), &object) != nil {
				return version
			}
			version.Title = changedField[string](object, "title")
			version.Body = changedField[string](object, "body")
			if kind := changedField[string](object, "kind"); kind != nil {
				if parsed, ok := ParseRecordKind(*kind); ok {
					version.Kind = &parsed
				}
			}
			if status := changedField[string](object, "status"); status != nil {
				if parsed, ok := ParseRecordStatus(*status); ok {
					version.Status = &parsed
				}
			}
			version.Tags = changedField[[]string](object, "tags")
			version.Paths = changedField[[]string](object, "paths")
			if project := changedField[json.Number](object, "projectID"); project != nil {
				if number, err := project.Int64(); err == nil {
					version.ProjectID = &number
				} else if real, err := project.Float64(); err == nil {
					number := int64(real)
					version.ProjectID = &number
				}
			}
			version.Assignee = changedField[string](object, "assignee")
			return version
		})
}

// changedField reads one member of a version's `changed` object; nil when it is not there or
// is not of the wanted type.
func changedField[T any](object map[string]json.RawMessage, key string) *T {
	raw, ok := object[key]
	if !ok || string(raw) == "null" {
		return nil
	}
	var value T
	if json.Unmarshal(raw, &value) != nil {
		return nil
	}
	return &value
}

func (s *Store) tagCounts(db *sqlitedb.DB, projectID *int64) ([]TagCount, error) {
	sql := "SELECT min(j.value), count(*) FROM records r, json_each(r.tags) j"
	var args []any
	if projectID != nil {
		sql += " WHERE r.project_id = ?"
		args = append(args, *projectID)
	}
	sql += " GROUP BY lower(j.value) ORDER BY count(*) DESC, lower(j.value)"
	return sqlitedb.Collect(db, sql, args, func(row *sqlitedb.Row) TagCount {
		return TagCount{Tag: row.Text(), Count: int(row.Int())}
	})
}
