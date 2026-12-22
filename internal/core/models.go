package core

import (
	"errors"
	"time"
)

// MARK: - Vocabulary

// RecordKind is what a record is.
type RecordKind string

const (
	KindTask     RecordKind = "task"
	KindDecision RecordKind = "decision"
	KindNote     RecordKind = "note"
	KindResult   RecordKind = "result"
	KindPrompt   RecordKind = "prompt"
)

// RecordKinds lists every kind, in the order the schema names them.
func RecordKinds() []RecordKind {
	return []RecordKind{KindTask, KindDecision, KindNote, KindResult, KindPrompt}
}

// ParseRecordKind returns the kind with this stored name ("task", "decision", ...).
func ParseRecordKind(name string) (RecordKind, bool) {
	kind := RecordKind(name)
	return kind, kind.valid()
}

func (k RecordKind) valid() bool {
	switch k {
	case KindTask, KindDecision, KindNote, KindResult, KindPrompt:
		return true
	}
	return false
}

// RecordStatus is where a record stands. "Superseded" is not a status: a record is superseded
// while at least one `supersedes` link points at it (see RecordSummary.IsSuperseded).
type RecordStatus string

const (
	// Current and not being worked on.
	StatusOpen RecordStatus = "open"
	// Someone is working on it now. Setting this claims the record.
	StatusDoing RecordStatus = "doing"
	StatusDone  RecordStatus = "done"
	// Abandoned or no longer valid.
	StatusDropped RecordStatus = "dropped"
)

// RecordStatuses lists every status, in the order the schema names them.
func RecordStatuses() []RecordStatus {
	return []RecordStatus{StatusOpen, StatusDoing, StatusDone, StatusDropped}
}

// ParseRecordStatus returns the status with this stored name ("open", "doing", ...).
func ParseRecordStatus(name string) (RecordStatus, bool) {
	status := RecordStatus(name)
	return status, status.valid()
}

func (s RecordStatus) valid() bool {
	switch s {
	case StatusOpen, StatusDoing, StatusDone, StatusDropped:
		return true
	}
	return false
}

// IsFinished is true for done and dropped.
func (s RecordStatus) IsFinished() bool { return s == StatusDone || s == StatusDropped }

// Relation is one of the fixed set of link meanings. A link reads "source <relation> target".
type Relation string

const (
	// The source is a sub-task or component of the target.
	PartOf Relation = "part_of"
	// The source cannot be finished before the target is done.
	DependsOn Relation = "depends_on"
	// The source was produced from, or justified by, the target.
	DerivedFrom Relation = "derived_from"
	// The source replaces the target.
	Supersedes Relation = "supersedes"
	// Same topic. Symmetric.
	RelatesTo Relation = "relates_to"
	// Contradicting decisions or overlapping work. Symmetric.
	ConflictsWith Relation = "conflicts_with"
)

// Relations lists every relation, in the order links of a record are shown.
func Relations() []Relation {
	return []Relation{PartOf, DependsOn, DerivedFrom, Supersedes, RelatesTo, ConflictsWith}
}

// ParseRelation returns the relation with this stored name ("part_of", "depends_on", ...).
func ParseRelation(name string) (Relation, bool) {
	relation := Relation(name)
	return relation, relation.valid()
}

func (r Relation) valid() bool {
	switch r {
	case PartOf, DependsOn, DerivedFrom, Supersedes, RelatesTo, ConflictsWith:
		return true
	}
	return false
}

// IsSymmetric relations are stored once, with the smaller record id as the source.
func (r Relation) IsSymmetric() bool { return r == RelatesTo || r == ConflictsWith }

// RejectsCycles is true for directed relations: they may not form a cycle.
func (r Relation) RejectsCycles() bool { return !r.IsSymmetric() }

// ForwardPhrase is how the link reads from its source: "#1 part of #2".
func (r Relation) ForwardPhrase() string {
	switch r {
	case PartOf:
		return "part of"
	case DependsOn:
		return "depends on"
	case DerivedFrom:
		return "derived from"
	case Supersedes:
		return "supersedes"
	case RelatesTo:
		return "relates to"
	case ConflictsWith:
		return "conflicts with"
	}
	return string(r)
}

// InversePhrase is how the link reads from its target: "#2 contains #1".
func (r Relation) InversePhrase() string {
	switch r {
	case PartOf:
		return "contains"
	case DependsOn:
		return "blocks"
	case DerivedFrom:
		return "led to"
	case Supersedes:
		return "superseded by"
	case RelatesTo:
		return "relates to"
	case ConflictsWith:
		return "conflicts with"
	}
	return string(r)
}

// ProjectStatus is whether a project is in use.
type ProjectStatus string

const (
	ProjectActive   ProjectStatus = "active"
	ProjectArchived ProjectStatus = "archived"
)

// ProjectStatuses lists every project status.
func ProjectStatuses() []ProjectStatus { return []ProjectStatus{ProjectActive, ProjectArchived} }

// ParseProjectStatus returns the project status with this stored name ("active", "archived").
func ParseProjectStatus(name string) (ProjectStatus, bool) {
	status := ProjectStatus(name)
	return status, status.valid()
}

func (s ProjectStatus) valid() bool { return s == ProjectActive || s == ProjectArchived }

// MARK: - Projects

type Project struct {
	ID int64
	// Unique, compared without case.
	Name    string
	Summary string
	// Absolute folders linked to this project (usually one git root). Used to pick
	// the project for a working directory. Never nil.
	Paths     []string
	Status    ProjectStatus
	CreatedAt time.Time
	UpdatedAt time.Time
}

type ProjectStats struct {
	// All records in the project.
	Records int
	// Tasks with status `open`.
	OpenTasks int
	// Records with status `doing`.
	Doing int
	// Latest UpdatedAt among the project's records; nil without records.
	LastActivity *time.Time
}

type ProjectSummary struct {
	Project Project
	Stats   ProjectStats
}

// ProjectPatch names the fields UpdateProject changes. Fields left nil keep their value.
type ProjectPatch struct {
	Name    *string
	Summary *string
	Status  *ProjectStatus
	// Replaces the whole list of linked folders.
	Paths *[]string
}

// MARK: - Records

// RecordSummary is a record without its full body. Lists, search results, the graph and link
// targets use this.
type RecordSummary struct {
	ID        int64
	ProjectID int64
	Kind      RecordKind
	Status    RecordStatus
	Title     string
	// The start of the body on one line, at most LimitPreviewChars characters.
	Preview string
	// Never nil.
	Tags []string
	// Files or folders this work touches, relative to the project root. Never nil.
	Paths []string
	// Who created it, for example "claude-code/a3f" or "app".
	Source string
	// Who is working on it. Set only while Status is doing.
	Assignee  *string
	ClaimedAt *time.Time
	// True while another record supersedes this one.
	IsSuperseded bool
	// Number of links touching this record.
	LinkCount int
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Record is a record with its full body. The summary's fields are promoted: record.ID,
// record.Title, record.Tags and so on.
type Record struct {
	RecordSummary
	// Markdown.
	Body string
	// Increases by one on every change. Used for optimistic edits.
	Rev int
}

// RecordVersion is what a record looked like before one change. Only the fields that changed
// are set.
type RecordVersion struct {
	ID       int64
	RecordID int64
	// The revision that was replaced.
	Rev int
	// Who made the change.
	Actor     string
	ChangedAt time.Time
	Title     *string
	Body      *string
	Kind      *RecordKind
	Status    *RecordStatus
	Tags      *[]string
	Paths     *[]string
	ProjectID *int64
	// Who held the record before this change, when the holder changed (a release or a takeover).
	Assignee *string
}

// MARK: - Links

type RecordLink struct {
	ID int64
	// For symmetric relations this is the smaller of the two record ids.
	SourceID int64
	TargetID int64
	Relation Relation
	// Optional reason, free text.
	Note      string
	CreatedBy string
	CreatedAt time.Time
}

// LinkedRecord is a link seen from one of its two records.
type LinkedRecord struct {
	Link RecordLink
	// The record on the other end.
	Other RecordSummary
	// True when the record being viewed is the link's source.
	IsOutgoing bool
}

// Phrase is "part of", "contains", "depends on", "blocks", …
func (l LinkedRecord) Phrase() string {
	if l.IsOutgoing || l.Link.Relation.IsSymmetric() {
		return l.Link.Relation.ForwardPhrase()
	}
	return l.Link.Relation.InversePhrase()
}

// MARK: - Writing

type LinkDraft struct {
	To       int64
	Relation Relation
	Note     string
}

type RecordDraft struct {
	ProjectID int64
	Kind      RecordKind
	Title     string
	Body      string
	Tags      []string
	Paths     []string
	// Doing claims the new record for the store's agent. Empty means open.
	Status RecordStatus
	// Shorthand for a `part_of` link to this record.
	Parent *int64
	// Links from the new record. Created in the same transaction.
	Links []LinkDraft
}

// RecordPatch names the fields Update changes. Fields left nil keep their value.
type RecordPatch struct {
	Title *string
	// Replaces the whole body. Cannot be combined with Append.
	Body *string
	// Added to the end of the body after a blank line.
	Append *string
	Kind   *RecordKind
	Status *RecordStatus
	Tags   *[]string
	Paths  *[]string
	// Moves the record to another project.
	ProjectID *int64
	// Allows claiming a record that another agent is `doing`.
	Takeover bool
	// When set, the update fails with a conflict if the record's Rev differs.
	ExpectedRev *int
}

// Ptr returns a pointer to value, for the optional fields of patches and drafts:
// RecordPatch{Status: core.Ptr(core.StatusDoing)}.
func Ptr[T any](value T) *T { return &value }

// MARK: - Advisories

type AdvisoryKind string

const (
	// Another agent is `doing` a record that touches the same files.
	AdvisoryPathOverlap AdvisoryKind = "pathOverlap"
	// The record depends on something that is not finished.
	AdvisoryUnfinishedDependency AdvisoryKind = "unfinishedDependency"
	// A `conflicts_with` link to a record that is not finished.
	AdvisoryConflict AdvisoryKind = "conflict"
)

// Advisory is something the caller should know before continuing. Advisories never block a write.
type Advisory struct {
	Kind AdvisoryKind
	// The record this one collides with or waits on.
	Other RecordSummary
	// The shared paths (comma separated) or the link note. May be empty.
	Detail string
}

type SimilarRecord struct {
	Record RecordSummary
	// 0…1. At or above LimitDuplicateThreshold it is probably the same item.
	Score float64
}

type SaveResult struct {
	Record Record
	// Links created together with the record.
	Links []RecordLink
	// True when an identical record had just been saved and that one was returned instead.
	Deduplicated bool
	// Existing records in the same project with a similar title or tags, best first.
	Similar    []SimilarRecord
	Advisories []Advisory
}

type UpdateResult struct {
	Record Record
	// False when the patch changed nothing; nothing was written.
	Changed    bool
	Advisories []Advisory
	// The project the record was in before, when this update moved it. Read in the same write
	// that moved it, so two sessions moving one record each learn where it really came from.
	MovedFrom *int64
}

// MARK: - Reading

type RecordSort string

const (
	// The default: most recently updated first.
	SortUpdatedDescending RecordSort = "updatedDescending"
	SortCreatedDescending RecordSort = "createdDescending"
)

// RecordQuery says which records List returns. The zero value lists the 200 most recently
// updated records of every project.
type RecordQuery struct {
	// nil means every project.
	ProjectID *int64
	// Empty means every kind.
	Kinds []RecordKind
	// Empty means every status.
	Statuses []RecordStatus
	// Empty means any tag. Compared without case.
	Tag string
	// Leaves out records that another record supersedes.
	ExcludeSuperseded bool
	// Empty means SortUpdatedDescending.
	Sort RecordSort
	// 0 means DefaultListLimit (200); at most LimitListLimit. A negative limit lists nothing.
	Limit  int
	Offset int
}

// SearchQuery says what Search looks for.
type SearchQuery struct {
	Text string
	// nil searches every project.
	ProjectID *int64
	Kinds     []RecordKind
	Statuses  []RecordStatus
	// Empty means any tag. Compared without case.
	Tag string
	// 0 means DefaultSearchLimit (20); at most LimitSearchLimit. A negative limit returns one hit.
	Limit int
}

type SearchHit struct {
	Record RecordSummary
	// Text around the first match in the body, or the start of the body.
	Snippet string
}

// RecordDetail is a record with everything needed to show or explain it.
type RecordDetail struct {
	Record     Record
	Links      []LinkedRecord
	Advisories []Advisory
}

type BlockedRecord struct {
	Record RecordSummary
	// Unfinished records it depends on.
	WaitingOn []RecordSummary
}

// Collision is two unfinished records that may get in each other's way.
type Collision struct {
	First  RecordSummary
	Second RecordSummary
	// AdvisoryConflict (an explicit link) or AdvisoryPathOverlap (both `doing`, same files, different agents).
	Kind   AdvisoryKind
	Detail string
}

// ProjectOverview is the state of a project at a glance: what the context tool and the app show.
type ProjectOverview struct {
	Project    Project
	Stats      ProjectStats
	KindCounts map[RecordKind]int
	// Records being worked on, oldest claim first.
	Doing []RecordSummary
	// Open tasks that wait on nothing.
	Ready []RecordSummary
	// Open or doing tasks that depend on unfinished records.
	Blocked    []BlockedRecord
	Collisions []Collision
	// Decisions in effect: not dropped and not superseded, newest first.
	Decisions []RecordSummary
	// Most recently updated records that are not listed above.
	Recent []RecordSummary
	// For every record listed above: the ids it is `part_of`.
	Parents map[int64][]int64
	// For records in Doing: the trail line their holder left (see trail.go), when there is one.
	Trails map[int64]Trail
}

// GraphSnapshot is the records and links to draw.
type GraphSnapshot struct {
	Records []RecordSummary
	// Links whose two ends are both in Records.
	Links []RecordLink
	// True when the project has more records than LimitGraphRecords.
	Truncated bool
}

type TagCount struct {
	Tag   string
	Count int
}

// MARK: - Errors

// ErrorKind says what went wrong, for callers that react to it.
type ErrorKind int

const (
	// The project, record or link does not exist.
	ErrorNotFound ErrorKind = iota + 1
	// The input is not acceptable. The message says what to change.
	ErrorInvalid
	// The write would collide: a claim held by another agent, a stale revision, a cycle, a duplicate name.
	ErrorConflict
	// SQLite failed in a way the caller cannot fix.
	ErrorDatabase
)

// String is the name the Swift cases had: "notFound", "invalid", "conflict", "database".
func (k ErrorKind) String() string {
	switch k {
	case ErrorNotFound:
		return "notFound"
	case ErrorInvalid:
		return "invalid"
	case ErrorConflict:
		return "conflict"
	case ErrorDatabase:
		return "database"
	}
	return "unknown"
}

// Error is the one error type of this package (the Swift TroyError). Every error a Store method
// returns is an *Error. Test the kind with errors.As, or with IsNotFound and its siblings.
type Error struct {
	Kind    ErrorKind
	Message string
}

func (e *Error) Error() string { return e.Message }

// NewError makes a Troy error of the given kind.
func NewError(kind ErrorKind, message string) *Error { return &Error{Kind: kind, Message: message} }

func notFound(message string) *Error      { return &Error{Kind: ErrorNotFound, Message: message} }
func invalid(message string) *Error       { return &Error{Kind: ErrorInvalid, Message: message} }
func conflict(message string) *Error      { return &Error{Kind: ErrorConflict, Message: message} }
func databaseError(message string) *Error { return &Error{Kind: ErrorDatabase, Message: message} }

// KindOf returns the kind of a Troy error, also when it is wrapped, and 0 for any other error.
func KindOf(err error) ErrorKind {
	var failure *Error
	if errors.As(err, &failure) {
		return failure.Kind
	}
	return 0
}

// IsNotFound reports whether err is a Troy error of kind ErrorNotFound.
func IsNotFound(err error) bool { return KindOf(err) == ErrorNotFound }

// IsInvalid reports whether err is a Troy error of kind ErrorInvalid.
func IsInvalid(err error) bool { return KindOf(err) == ErrorInvalid }

// IsConflict reports whether err is a Troy error of kind ErrorConflict.
func IsConflict(err error) bool { return KindOf(err) == ErrorConflict }

// IsDatabase reports whether err is a Troy error of kind ErrorDatabase.
func IsDatabase(err error) bool { return KindOf(err) == ErrorDatabase }
