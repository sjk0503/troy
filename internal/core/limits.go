package core

// The single source of every size limit. The store enforces them; the MCP tool
// schemas and the web app's editors declare the same numbers.
const (
	// Stored data
	LimitProjectName       = 120
	LimitProjectSummary    = 5_000
	LimitProjectPaths      = 20
	LimitProjectPathLength = 1_024
	LimitTitle             = 240
	LimitBody              = 100_000
	LimitTagCount          = 20
	LimitTagLength         = 60
	LimitRecordPaths       = 50
	LimitRecordPathLength  = 300
	LimitLinkNote          = 240
	LimitAgentLabel        = 80
	// Links accepted in one RecordDraft.
	LimitDraftLinks = 20

	// Reading
	LimitSearchQuery  = 300
	LimitSearchTerms  = 8
	LimitSearchLimit  = 100
	LimitListLimit    = 1_000
	LimitPreviewChars = 200
	LimitSnippetChars = 220
	// Records the graph view loads for one project.
	LimitGraphRecords = 2_000

	// History
	// Versions kept per record. Older ones are deleted by the version trigger.
	LimitVersionKeep = 50

	// Similar records and duplicates
	// How many of a project's most recently updated records are compared with a new title.
	LimitSimilarScan        = 3_000
	LimitSimilarThreshold   = 0.30
	LimitDuplicateThreshold = 0.85
	// An identical record saved again by the same agent within this window is not stored twice.
	LimitDedupeWindowSeconds = 600

	// Claims
	// A `doing` claim older than this is shown as stale.
	LimitStaleClaimHours = 24

	// Overview sections
	LimitOverviewDoing      = 20
	LimitOverviewReady      = 15
	LimitOverviewBlocked    = 10
	LimitOverviewCollisions = 10
	LimitOverviewDecisions  = 12
	LimitOverviewRecent     = 8
)

// Defaults of the Swift API's arguments, for callers that want the same numbers.
const (
	// Records one List call returns when RecordQuery.Limit is 0.
	DefaultListLimit = 200
	// Hits one Search call returns when SearchQuery.Limit is 0.
	DefaultSearchLimit = 20
	// Similar records a save reports, and the usual limit for Similar.
	DefaultSimilarLimit = 5
)
