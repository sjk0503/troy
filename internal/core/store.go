package core

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/sjk0503/troy/internal/sqlitedb"
)

// Store is the only way to read and write a Troy database. The MCP server, the command line
// tool and the web app each open their own Store on the same file.
//
// Rules every method follows (details in docs/ARCHITECTURE.md):
//   - Safe for concurrent use: public methods are serialized by an internal lock.
//   - Every write runs in one `BEGIN IMMEDIATE` transaction. After it commits, the store counts
//     one change signal and calls the functions registered with OnChange.
//   - Input is validated against the limits before anything is written. Bad input is an error
//     of kind ErrorInvalid.
//   - Missing rows are ErrorNotFound. Unexpected SQLite failures are ErrorDatabase.
//
// Every error a method returns is an *Error.
type Store struct {
	lock                 sync.Mutex
	database             *sqlitedb.DB
	label                string
	searchIndexAvailable bool
	filePath             string
	// How many change signals this store has posted.
	signalsPosted int
	// The clock. Tests replace it.
	now func() time.Time

	// Tells the claim rule that the session of a holder has ended; nil: none ever ended.
	holderEnded func(label string) bool

	listenerLock sync.Mutex
	listeners    map[int]func()
	nextListener int
}

// Options are what Open takes besides the path. The zero value is the usual choice.
type Options struct {
	// Who is acting through this store, for example "claude-code/a3f" or "app".
	// Written to `source`, `assignee`, `created_by` and `updated_by`.
	Agent string
	// NoSearchIndex skips the full-text index, so search uses LIKE only.
	NoSearchIndex bool
	// Now is the clock the store stamps its writes with. nil means time.Now. For tests.
	Now func() time.Time
}

// Open opens the database at path, creating the file and its folder when missing, then
// applies pending migrations and creates the search index when possible.
// Pass ":memory:" for a private in-memory database (tests). A leading `~` is the home folder.
func Open(path string, options Options) (*Store, error) {
	isMemory := path == ":memory:"
	resolved := path
	if !isMemory {
		resolved = ExpandTilde(path)
		folder := filepath.Dir(resolved)
		if err := os.MkdirAll(folder, 0o755); err != nil {
			return nil, databaseError("Cannot create the folder " + folder + ": " + systemErrorText(err))
		}
	}
	opened, err := sqlitedb.Open(resolved, true)
	if err != nil {
		return nil, troyError(err)
	}
	hasIndex, err := prepare(opened, resolved, !options.NoSearchIndex)
	if err != nil {
		opened.Close()
		return nil, troyError(err)
	}
	clock := options.Now
	if clock == nil {
		clock = time.Now
	}
	return &Store{
		database:             opened,
		label:                cleanLabel(options.Agent),
		searchIndexAvailable: hasIndex,
		filePath:             resolved,
		now:                  clock,
		listeners:            map[int]func(){},
	}, nil
}

// Agent is who is acting through this store, for example "claude-code/a3f" or "app".
// Written to `source`, `assignee`, `created_by` and `updated_by`.
func (s *Store) Agent() string {
	s.lock.Lock()
	defer s.lock.Unlock()
	return s.label
}

// SetAgent changes who is acting through this store. The label is trimmed and cut to
// LimitAgentLabel characters.
func (s *Store) SetAgent(label string) {
	s.lock.Lock()
	defer s.lock.Unlock()
	s.label = cleanLabel(label)
}

// FTSAvailable is false when this SQLite build has no FTS5 trigram tokenizer, or the store was
// opened with NoSearchIndex; search then uses LIKE only.
func (s *Store) FTSAvailable() bool { return s.searchIndexAvailable }

// Path is the file this store reads and writes.
func (s *Store) Path() string { return s.filePath }

// DataVersion changes whenever another connection commits to the file (`PRAGMA data_version`).
// This store's own commits do not change it; use OnChange for those.
func (s *Store) DataVersion() (int, error) {
	return readValue(s, func(db *sqlitedb.DB) (int, error) {
		version, err := db.Int("PRAGMA data_version")
		return int(version), err
	})
}

// Close runs `PRAGMA optimize` and closes the connection. The store cannot be used afterwards:
// every call then fails with a database error. Closing twice is fine. It always returns nil.
func (s *Store) Close() error {
	s.lock.Lock()
	defer s.lock.Unlock()
	if s.database == nil {
		return nil
	}
	_ = s.database.Execute("PRAGMA optimize")
	s.database.Close()
	s.database = nil
	return nil
}

// Release closes the connection without `PRAGMA optimize`, for a process that only read: the
// session-start hook, a command that lists or shows. That statement may write, and then waits
// for the write lock behind whichever agent is writing at that moment, up to the busy timeout.
// A process that wrote should call Close, so the planner's statistics stay current. Like Close,
// the store cannot be used afterwards, releasing twice is fine, and it always returns nil.
func (s *Store) Release() error {
	s.lock.Lock()
	defer s.lock.Unlock()
	if s.database == nil {
		return nil
	}
	s.database.Close()
	s.database = nil
	return nil
}

// SetHolderEnded gives the claim rule a way to know that the session holding a record has
// ended (for the MCP server: the session registry next to the database). When another agent
// holds a record and the caller did not pass Takeover, a status change or a move goes through
// as a takeover would if ended(holder) is true; the version history then records the
// previous holder, as for a takeover. A holder that is live or unknown (false) is refused as
// before, with the same messages. nil, the default, means that no session ever ended.
//
// ended is called at most once per write, inside the write transaction and with the store's
// lock held: it must not call the store, and should return quickly.
func (s *Store) SetHolderEnded(ended func(label string) bool) {
	s.lock.Lock()
	defer s.lock.Unlock()
	s.holderEnded = ended
}

// MARK: Change signals

// SignalsPosted is how many committed writes this store has signalled. The Darwin notification
// the Swift version posted is gone; other processes notice a change through DataVersion.
func (s *Store) SignalsPosted() int {
	s.lock.Lock()
	defer s.lock.Unlock()
	return s.signalsPosted
}

// OnChange registers a function that is called after every write this store commits, once per
// write, on the goroutine that wrote and after the store's lock is released (so the function
// may call the store). It must return quickly. Call the returned function to stop.
// Writes by other stores and other processes are not reported here: compare DataVersion.
func (s *Store) OnChange(changed func()) (remove func()) {
	s.listenerLock.Lock()
	defer s.listenerLock.Unlock()
	id := s.nextListener
	s.nextListener++
	s.listeners[id] = changed
	return func() {
		s.listenerLock.Lock()
		defer s.listenerLock.Unlock()
		delete(s.listeners, id)
	}
}

func (s *Store) notifyListeners() {
	s.listenerLock.Lock()
	listeners := make([]func(), 0, len(s.listeners))
	for id := 0; id < s.nextListener; id++ {
		if listener, ok := s.listeners[id]; ok {
			listeners = append(listeners, listener)
		}
	}
	s.listenerLock.Unlock()
	for _, listener := range listeners {
		listener()
	}
}

// MARK: Projects

// Projects returns the projects with their stats, most recently active first (projects without
// records sort by UpdatedAt).
func (s *Store) Projects(includeArchived bool) ([]ProjectSummary, error) {
	return readValue(s, func(db *sqlitedb.DB) ([]ProjectSummary, error) {
		return s.projectList(db, includeArchived)
	})
}

// Project returns one project by id.
func (s *Store) Project(id int64) (Project, error) {
	return readValue(s, func(db *sqlitedb.DB) (Project, error) { return s.fetchProject(db, id) })
}

// Stats returns the counts of one project.
func (s *Store) Stats(projectID int64) (ProjectStats, error) {
	return readValue(s, func(db *sqlitedb.DB) (ProjectStats, error) {
		if _, err := s.fetchProject(db, projectID); err != nil {
			return ProjectStats{}, err
		}
		return s.projectStats(db, projectID)
	})
}

// ProjectChangedSince says whether the project's state may have changed at or after since,
// read in one snapshot. It is true when any of these happened at that moment or later:
//   - a record of the project was created or updated;
//   - a link touching a record of the project was created;
//   - the project itself was updated (renamed, its summary, paths or status changed);
//   - a record of another project that an open or doing task of this project depends on was
//     updated. Its status decides whether the task that waits on it is ready or blocked, and
//     that is the one thing the overview of a project reads from the records of another;
//   - a record was moved into the project or out of it. A move that changes nothing else
//     keeps the record's updated_at, so moves are read from the history the version trigger
//     writes: a version row holds the previous project and the time of the move. Moved out is
//     a version row whose previous project is this one; moved in is a version row with a
//     previous project on a record that is in this project now.
//
// Known limit: a deleted record and a removed link leave no trace in the file, so neither is
// seen. Neither is a move whose version row was pruned (each record keeps LimitVersionKeep
// versions) or that went with a record deleted since. Times are stored in milliseconds; a
// since between two milliseconds counts from the next one. A project that does not exist is
// ErrorNotFound.
//
// Cost: an index answers every test but the one for moves, which reads the history of the
// whole file because no index has the time of a version row (adding one is a migration).
// That is under a millisecond for a file with a few thousand history rows and tens of
// milliseconds for one with several hundred thousand.
func (s *Store) ProjectChangedSince(projectID int64, since time.Time) (bool, error) {
	return readValue(s, func(db *sqlitedb.DB) (bool, error) {
		if _, err := s.fetchProject(db, projectID); err != nil {
			return false, err
		}
		return s.projectChangedSince(db, projectID, millisAtOrAfter(since))
	})
}

// ResolveProject finds the project a caller means.
//   - reference given: digits are an id; otherwise an exact name (case-insensitive); otherwise
//     the only project whose name contains it. Archived projects can be named explicitly.
//   - reference empty: the active project whose linked path is directory or its closest ancestor.
//
// The error is ErrorNotFound with a message that lists the active projects when nothing
// matches, and ErrorInvalid when a name matches more than one project.
//
// exactName accepts an id or an exact name only. Callers that are about to write use this, so a
// partial name never files a record in the wrong project.
func (s *Store) ResolveProject(reference, directory string, exactName bool) (Project, error) {
	return readValue(s, func(db *sqlitedb.DB) (Project, error) {
		return s.resolve(db, reference, directory, exactName)
	})
}

// CreateProject creates a project. A name already in use is ErrorConflict. A path already
// linked to another project is ErrorConflict naming that project.
func (s *Store) CreateProject(name, summary string, paths []string) (Project, error) {
	name, err := requiredText(name, "Project name", LimitProjectName)
	if err != nil {
		return Project{}, err
	}
	summary, err = optionalText(summary, "Project summary", LimitProjectSummary)
	if err != nil {
		return Project{}, err
	}
	paths, err = projectPaths(paths)
	if err != nil {
		return Project{}, err
	}
	return writeValue(s, func(db *sqlitedb.DB) (Project, bool, error) {
		project, err := s.insertProject(db, name, summary, paths)
		return project, true, err
	})
}

// UpdateProject changes the given fields. Paths replaces the whole list.
func (s *Store) UpdateProject(id int64, patch ProjectPatch) (Project, error) {
	var name, summary *string
	var paths *[]string
	if patch.Name != nil {
		checked, err := requiredText(*patch.Name, "Project name", LimitProjectName)
		if err != nil {
			return Project{}, err
		}
		name = &checked
	}
	if patch.Summary != nil {
		checked, err := optionalText(*patch.Summary, "Project summary", LimitProjectSummary)
		if err != nil {
			return Project{}, err
		}
		summary = &checked
	}
	if patch.Paths != nil {
		checked, err := projectPaths(*patch.Paths)
		if err != nil {
			return Project{}, err
		}
		paths = &checked
	}
	if patch.Status != nil && !patch.Status.valid() {
		return Project{}, invalid(fmt.Sprintf("\"%s\" is not a project status. Use active or archived.", string(*patch.Status)))
	}
	return writeValue(s, func(db *sqlitedb.DB) (Project, bool, error) {
		return s.changeProject(db, id, name, summary, patch.Status, paths)
	})
}

// DeleteProject deletes the project with its records, their links and versions.
func (s *Store) DeleteProject(id int64) error {
	return s.write(func(db *sqlitedb.DB) (bool, error) {
		changed, err := db.Run("DELETE FROM projects WHERE id = ?", id)
		if err != nil {
			return false, err
		}
		if changed == 0 {
			return false, notFound(fmt.Sprintf("No project #%d.", id))
		}
		return true, nil
	})
}

// MARK: Records

// Record returns one record by id.
func (s *Store) Record(id int64) (Record, error) {
	return readValue(s, func(db *sqlitedb.DB) (Record, error) { return s.fetchRecord(db, id) })
}

// Detail returns the record, its links seen from it (outgoing first, then by relation), and its advisories.
func (s *Store) Detail(id int64) (RecordDetail, error) {
	return readValue(s, func(db *sqlitedb.DB) (RecordDetail, error) {
		var detail RecordDetail
		var err error
		if detail.Record, err = s.fetchRecord(db, id); err != nil {
			return RecordDetail{}, err
		}
		if detail.Links, err = s.fetchLinks(db, id); err != nil {
			return RecordDetail{}, err
		}
		if detail.Advisories, err = s.computeAdvisories(db, id, s.label); err != nil {
			return RecordDetail{}, err
		}
		return detail, nil
	})
}

// List returns the records a query asks for.
func (s *Store) List(query RecordQuery) ([]RecordSummary, error) {
	return readValue(s, func(db *sqlitedb.DB) ([]RecordSummary, error) { return s.listRecords(db, query) })
}

// Create stores a record and its links in one transaction.
//   - A doing status claims the record for the store's agent.
//   - A record identical in every field saved by the same agent within
//     LimitDedupeWindowSeconds is returned instead, with Deduplicated true. A save that
//     differs in anything (tags, paths, status) is a new record: nothing typed is dropped.
//   - A link to a missing record, or one that would close a cycle, fails and nothing is stored.
//
// The result carries similar existing records and advisories; neither blocks the save.
func (s *Store) Create(draft RecordDraft) (SaveResult, error) {
	return s.createThen(draft, nil)
}

// createThen is Create with then, when not nil, run in the same transaction right after the
// insert, given the new record's id.
func (s *Store) createThen(draft RecordDraft, then func(db *sqlitedb.DB, id int64) error) (SaveResult, error) {
	checked, err := checkDraft(draft)
	if err != nil {
		return SaveResult{}, err
	}
	var result SaveResult
	err = s.locked(func() error {
		var outcome insertOutcome
		err := s.writeLocked(func(db *sqlitedb.DB) (bool, error) {
			var wrote bool
			var err error
			outcome, wrote, err = s.insertRecord(db, checked, s.label)
			if err == nil && then != nil {
				err = then(db, outcome.id)
			}
			return wrote, err
		})
		if err != nil {
			return err
		}
		result, err = s.saveResult(outcome)
		return err
	})
	if err != nil {
		return SaveResult{}, err
	}
	return result, nil
}

// saveResult is the reply to a save that just committed: the record, plus similar records and
// advisories. The lock is held.
func (s *Store) saveResult(outcome insertOutcome) (SaveResult, error) {
	var result SaveResult
	err := s.readLocked(func(db *sqlitedb.DB) error {
		record, err := s.fetchRecord(db, outcome.id)
		if err != nil {
			return err
		}
		result = SaveResult{Record: record, Links: outcome.links, Deduplicated: outcome.deduplicated}
		if !outcome.deduplicated {
			// No similar records for a repeat: the caller already saw them the first time.
			result.Similar, err = s.similarRecords(db, record.Title, record.Tags, record.ProjectID, []int64{record.ID}, DefaultSimilarLimit)
			if err != nil {
				return err
			}
		}
		result.Advisories, err = s.computeAdvisories(db, record.ID, s.label)
		return err
	})
	return result, err
}

// Update applies the patch. Nothing is written when no field would change.
//   - Any status change while another agent holds the claim is ErrorConflict naming that agent
//     and when it claimed, unless Takeover is set. A successful claim sets Assignee and ClaimedAt.
//   - Leaving doing clears Assignee and ClaimedAt.
//   - Append is applied in SQL (`body = body || ?`), so concurrent appends are all kept.
//   - ExpectedRev that differs from the stored Rev is ErrorConflict.
//   - ProjectID moves the record. A project that does not exist is ErrorNotFound; an archived
//     one, or a record another agent holds (without Takeover), is ErrorConflict.
func (s *Store) Update(id int64, patch RecordPatch) (UpdateResult, error) {
	checked, err := checkPatch(patch)
	if err != nil {
		return UpdateResult{}, err
	}
	// The record and its advisories are read in the write that changed it: read afterwards,
	// they could be another session's later change, reported as this one's.
	return writeValue(s, func(db *sqlitedb.DB) (UpdateResult, bool, error) {
		outcome, err := s.applyPatch(db, id, checked, s.label)
		if err != nil {
			return UpdateResult{}, false, err
		}
		result := UpdateResult{Changed: outcome.changed, MovedFrom: outcome.movedFrom}
		if result.Record, err = s.fetchRecord(db, id); err != nil {
			return UpdateResult{}, false, err
		}
		if result.Advisories, err = s.computeAdvisories(db, id, s.label); err != nil {
			return UpdateResult{}, false, err
		}
		return result, outcome.changed, nil
	})
}

// Delete deletes the record with its links and versions.
func (s *Store) Delete(id int64) error {
	return s.write(func(db *sqlitedb.DB) (bool, error) {
		changed, err := db.Run("DELETE FROM records WHERE id = ?", id)
		if err != nil {
			return false, err
		}
		if changed == 0 {
			return false, notFound(fmt.Sprintf("No record #%d.", id))
		}
		return true, nil
	})
}

// Versions returns the previous states of a record, newest first, at most limit of them
// (and never more than LimitVersionKeep, which is all there are).
func (s *Store) Versions(id int64, limit int) ([]RecordVersion, error) {
	return readValue(s, func(db *sqlitedb.DB) ([]RecordVersion, error) { return s.fetchVersions(db, id, limit) })
}

// Tags returns the tags in use, most used first. nil counts across every project.
func (s *Store) Tags(projectID *int64) ([]TagCount, error) {
	return readValue(s, func(db *sqlitedb.DB) ([]TagCount, error) { return s.tagCounts(db, projectID) })
}

// MARK: Links

// Link links two records. For a symmetric relation the order of from and to does not matter.
// Linking twice returns the existing link (and updates its note when a new note is given).
// The error is ErrorInvalid for a self link, ErrorNotFound for a missing record, and
// ErrorConflict naming the path when a directed relation would close a cycle.
func (s *Store) Link(from, to int64, relation Relation, note string) (RecordLink, error) {
	note, err := optionalText(note, "Link note", LimitLinkNote)
	if err != nil {
		return RecordLink{}, err
	}
	if err := checkRelation(relation); err != nil {
		return RecordLink{}, err
	}
	return writeValue(s, func(db *sqlitedb.DB) (RecordLink, bool, error) {
		return s.insertLink(db, from, to, relation, note, s.label)
	})
}

// Unlink removes the link. It returns false when there was none.
func (s *Store) Unlink(from, to int64, relation Relation) (bool, error) {
	return writeValue(s, func(db *sqlitedb.DB) (bool, bool, error) {
		source, target := orient(from, to, relation)
		changed, err := db.Run(
			"DELETE FROM links WHERE source_id = ? AND target_id = ? AND relation = ?",
			source, target, string(relation))
		if err != nil {
			return false, false, err
		}
		return changed > 0, changed > 0, nil
	})
}

// DeleteLink removes a link by its id.
func (s *Store) DeleteLink(id int64) error {
	return s.write(func(db *sqlitedb.DB) (bool, error) {
		changed, err := db.Run("DELETE FROM links WHERE id = ?", id)
		if err != nil {
			return false, err
		}
		if changed == 0 {
			return false, notFound(fmt.Sprintf("No link #%d.", id))
		}
		return true, nil
	})
}

// Links returns the links touching the record: outgoing first, then by relation in the order
// of Relations, then newest first.
func (s *Store) Links(id int64) ([]LinkedRecord, error) {
	return readValue(s, func(db *sqlitedb.DB) ([]LinkedRecord, error) { return s.fetchLinks(db, id) })
}

// MARK: Search and similarity

// Search returns the records containing every term of the query's text in the title, tags or
// body, ignoring case. Best match first when the index is used, otherwise title matches first,
// then newest.
func (s *Store) Search(query SearchQuery) ([]SearchHit, error) {
	return readValue(s, func(db *sqlitedb.DB) ([]SearchHit, error) {
		return s.searchRecords(db, query, s.searchIndexAvailable)
	})
}

// Similar returns the existing records in the project whose title and tags resemble the given
// ones, best first, at most limit of them (DefaultSimilarLimit is the usual number; 0 or less
// returns none). Compares character bigrams, so Korean particles and partial words still match.
func (s *Store) Similar(title string, tags []string, projectID int64, excluding []int64, limit int) ([]SimilarRecord, error) {
	return readValue(s, func(db *sqlitedb.DB) ([]SimilarRecord, error) {
		return s.similarRecords(db, title, tags, projectID, excluding, limit)
	})
}

// Advisories returns what the caller should know before working on this record. Empty for
// finished records.
func (s *Store) Advisories(id int64) ([]Advisory, error) {
	return readValue(s, func(db *sqlitedb.DB) ([]Advisory, error) { return s.computeAdvisories(db, id, s.label) })
}

// MARK: Project state

// Overview returns the state of a project at a glance.
//
// With leavingOutSuperseded, Recent lists only records that no other record has replaced, so
// its places go to records that still stand. That is the list an agent is shown; the app shows
// what changed, replaced records included.
func (s *Store) Overview(projectID int64, leavingOutSuperseded bool) (ProjectOverview, error) {
	return readValue(s, func(db *sqlitedb.DB) (ProjectOverview, error) {
		return s.buildOverview(db, projectID, leavingOutSuperseded)
	})
}

// Graph returns the records (most recently updated first, at most LimitGraphRecords) and the
// links between them. nil loads every project.
func (s *Store) Graph(projectID *int64) (GraphSnapshot, error) {
	return readValue(s, func(db *sqlitedb.DB) (GraphSnapshot, error) { return s.buildGraph(db, projectID) })
}

// MARK: Export

// ExportMarkdown returns everything in the project (or, with nil, in every project) as
// Markdown, links included.
func (s *Store) ExportMarkdown(projectID *int64) (string, error) {
	return readValue(s, func(db *sqlitedb.DB) (string, error) { return s.buildExport(db, projectID) })
}

// MARK: Backup

// Backup writes a complete copy of the database to path as one file. Safe while this or any
// other process is writing: the copy is the state at one moment.
//
// Copying the database file by hand is not the same. In WAL mode the most recent writes
// live in the `-wal` file next to it until SQLite moves them over, which can be a long
// time while a client or the app keeps the database open.
//
// An existing file at path is refused unless replacing is true. Refused always: the
// database itself with the files SQLite keeps next to it, a name that has such files of
// another database next to it, and a name that ends like one of them.
func (s *Store) Backup(path string, replacing bool) error {
	target := ExpandTilde(path)
	// Replacing the open database with a copy of itself would cut every other process off from
	// the file it is writing to, and leave the old log to be replayed onto the new file.
	if s.filePath != ":memory:" {
		resolved := resolvingSymlinks(target)
		own := resolvingSymlinks(s.filePath)
		for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
			if strings.EqualFold(own+suffix, resolved) {
				return invalid(target + " is the database itself. Choose another file for the backup.")
			}
		}
	}
	if !replacing && pathExists(target) {
		return invalid(target + " already exists. Choose another name, or remove it first.")
	}
	// SQLite pairs a database with its log by name alone. A backup named like a log would be
	// taken for the log of the database named before the suffix, and overwritten by it.
	lowered := strings.ToLower(target)
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		if strings.HasSuffix(lowered, suffix) {
			return invalid(target + " cannot take the backup: SQLite reads a file whose name ends in " + suffix + " as part of the database named before it. Choose another name.")
		}
	}
	// And a log left at this name by another database, one that is open now or one that is
	// gone, would be replayed onto the backup.
	refuseBesideAnotherDatabase := func() error {
		for _, suffix := range []string{"-wal", "-shm", "-journal"} {
			if found := target + suffix; pathExists(found) {
				// No advice to remove the file: it can hold the latest records of that other database.
				return invalid(target + " cannot take the backup: " + found + " lies next to it and belongs to a database of that name, which may be open now and may keep its latest records in that file. Choose another name for the backup.")
			}
		}
		return nil
	}
	if err := refuseBesideAnotherDatabase(); err != nil {
		return err
	}
	// Written somewhere else until it is whole, so a copy that stops half-way never passes for
	// a backup: in a folder next to the target that is made for this call alone, under a name
	// nothing else has. What is removed afterwards is only ever that folder.
	workFolder, err := os.MkdirTemp(filepath.Dir(target), filepath.Base(target)+".partial-*")
	if err != nil {
		return databaseError("Cannot write " + target + ": " + systemErrorText(err))
	}
	defer os.RemoveAll(workFolder)
	partial := filepath.Join(workFolder, "copy.db")
	err = s.locked(func() error {
		db := s.database
		if db == nil {
			return databaseError("The store is closed.")
		}
		if _, err := db.Run("VACUUM INTO ?", partial); err != nil {
			return databaseError("Cannot write " + target + ": " + troyError(err).Error())
		}
		return nil
	})
	if err != nil {
		return err
	}
	// Once more, right before the name is taken: the copy took a while to write.
	if err := refuseBesideAnotherDatabase(); err != nil {
		return err
	}
	return place(partial, target, replacing, true)
}

// resolvingSymlinks is the absolute path with the symlinks on the way resolved, as far as the
// path exists; what does not exist is kept as written.
func resolvingSymlinks(path string) string {
	absolute, err := filepath.Abs(path)
	if err != nil {
		absolute = path
	}
	existing := absolute
	var rest []string
	for {
		if real, err := filepath.EvalSymlinks(existing); err == nil {
			return filepath.Join(append([]string{real}, rest...)...)
		}
		parent := filepath.Dir(existing)
		if parent == existing {
			return absolute
		}
		rest = append([]string{filepath.Base(existing)}, rest...)
		existing = parent
	}
}

// MARK: Plumbing

func cleanLabel(text string) string {
	clean := trimWhitespace(strings.ReplaceAll(validText(text), "\x00", ""))
	return Prefix(clean, LimitAgentLabel)
}

func (s *Store) nowMillis() int64 { return s.now().UnixMilli() }

// locked runs body with the store's lock held. When body committed a write, the listeners are
// called after the lock is released. Every error is returned as an *Error.
func (s *Store) locked(body func() error) error {
	s.lock.Lock()
	before := s.signalsPosted
	released := false
	defer func() {
		if !released {
			s.lock.Unlock()
		}
	}()
	err := body()
	wrote := s.signalsPosted != before
	released = true
	s.lock.Unlock()
	if wrote {
		s.notifyListeners()
	}
	return troyError(err)
}

// read runs body under the lock with the open connection, in one snapshot of the database.
func (s *Store) read(body func(db *sqlitedb.DB) error) error {
	return s.locked(func() error { return s.readLocked(body) })
}

func (s *Store) readLocked(body func(db *sqlitedb.DB) error) error {
	db := s.database
	if db == nil {
		return databaseError("The store is closed.")
	}
	return db.Snapshot(func() error { return body(db) })
}

// write runs body in one transaction. When it reports that it wrote something, the change is
// signalled after the commit.
func (s *Store) write(body func(db *sqlitedb.DB) (wrote bool, err error)) error {
	return s.locked(func() error { return s.writeLocked(body) })
}

func (s *Store) writeLocked(body func(db *sqlitedb.DB) (wrote bool, err error)) error {
	db := s.database
	if db == nil {
		return databaseError("The store is closed.")
	}
	wrote := false
	err := db.Transaction(func() error {
		var err error
		wrote, err = body(db)
		return err
	})
	if err != nil {
		return err
	}
	if wrote {
		s.signalsPosted++
	}
	return nil
}

func readValue[T any](s *Store, body func(db *sqlitedb.DB) (T, error)) (T, error) {
	var value T
	err := s.read(func(db *sqlitedb.DB) error {
		var err error
		value, err = body(db)
		return err
	})
	if err != nil {
		var zero T
		return zero, err
	}
	return value, nil
}

func writeValue[T any](s *Store, body func(db *sqlitedb.DB) (value T, wrote bool, err error)) (T, error) {
	var value T
	err := s.write(func(db *sqlitedb.DB) (bool, error) {
		var wrote bool
		var err error
		value, wrote, err = body(db)
		return wrote, err
	})
	if err != nil {
		var zero T
		return zero, err
	}
	return value, nil
}

// troyError returns err as an *Error. A failure of SQLite becomes a database error with the
// message SQLite gave.
func troyError(err error) error {
	if err == nil {
		return nil
	}
	var own *Error
	if errors.As(err, &own) {
		return own
	}
	var failure *sqlitedb.Error
	if errors.As(err, &failure) {
		return databaseError(failure.Message)
	}
	return databaseError(err.Error())
}

// isDatabaseFailure reports whether err is SQLite failing, in either form.
func isDatabaseFailure(err error) bool {
	var failure *sqlitedb.Error
	return errors.As(err, &failure) || IsDatabase(err)
}

// systemErrorText is what the system says about a failed file operation, in the words of
// strerror ("No such file or directory").
func systemErrorText(err error) string {
	var code syscall.Errno
	if !errors.As(err, &code) {
		return err.Error()
	}
	text := code.Error()
	// Go's table holds the system's own texts with the first letter in lower case.
	if text != "" && text[0] >= 'a' && text[0] <= 'z' {
		return strings.ToUpper(text[:1]) + text[1:]
	}
	return text
}

// prepare checks the file, applies the pending migrations and creates the search index.
// It returns whether the index exists.
func prepare(db *sqlitedb.DB, path string, searchIndex bool) (bool, error) {
	if err := db.Execute("PRAGMA busy_timeout = 5000"); err != nil {
		return false, err
	}
	var applicationID, userVersion, tableCount int64
	// One snapshot for all three. A file that another process is setting up at this moment
	// is then seen either as empty or as finished, never as the old identity next to the
	// new version, which would look like somebody else's database.
	err := db.Snapshot(func() error {
		var err error
		if applicationID, err = db.Int("PRAGMA application_id"); err != nil {
			return err
		}
		if userVersion, err = db.Int("PRAGMA user_version"); err != nil {
			return err
		}
		tableCount, err = db.Int("SELECT count(*) FROM sqlite_master")
		return err
	})
	if err != nil {
		if db.LastFailureWasBusy() {
			return false, databaseError(path + " is locked by another process. Try again in a moment.")
		}
		return false, databaseError(path + " is not a readable SQLite database (" + troyError(err).Error() + ").")
	}
	isNew := applicationID == 0 && userVersion == 0 && tableCount == 0
	if !isNew && applicationID != int64(SchemaApplicationID) {
		return false, databaseError(path + " is not a Troy database. Choose another file or remove this one.")
	}
	if err := checkVersion(userVersion, path); err != nil {
		return false, err
	}
	// Switching a new file to WAL turns a read lock into a write lock, the one step SQLite never
	// waits in (two connections doing the same would wait on each other). When several
	// processes create the file at the same moment all but one are turned away at once, so
	// ask again: by then the file is in WAL mode and the statement has nothing left to do.
	if err := whileBusy(db, func() error { return db.Execute("PRAGMA journal_mode = WAL") }); err != nil {
		return false, err
	}
	err = db.Execute("PRAGMA synchronous = NORMAL;\nPRAGMA foreign_keys = ON;\nPRAGMA temp_store = MEMORY;")
	if err != nil {
		return false, err
	}
	if platformSettings != "" {
		if err := db.Execute(platformSettings); err != nil {
			return false, err
		}
	}
	// An up-to-date file needs no write lock to open. Asking for one anyway would make every
	// launch wait on whichever process happens to be writing.
	if int(userVersion) < SchemaCurrentVersion() {
		err := db.Transaction(func() error {
			version, err := db.Int("PRAGMA user_version")
			if err != nil {
				return err
			}
			if err := checkVersion(version, path); err != nil {
				return err
			}
			if int(version) >= SchemaCurrentVersion() {
				return nil
			}
			if version == 0 {
				if err := db.Execute(fmt.Sprintf("PRAGMA application_id = %d", SchemaApplicationID)); err != nil {
					return err
				}
			}
			for number := int(version); number < SchemaCurrentVersion(); number++ {
				if err := db.Execute(schemaMigrations[number]); err != nil {
					return err
				}
			}
			return db.Execute(fmt.Sprintf("PRAGMA user_version = %d", SchemaCurrentVersion()))
		})
		if err != nil {
			return false, err
		}
	}
	if !searchIndex {
		return false, nil
	}
	indexParts, err := db.Int(
		"SELECT count(*) FROM sqlite_master WHERE name IN ('records_fts', 'records_fts_insert', 'records_fts_delete', 'records_fts_update')")
	if err != nil {
		return false, err
	}
	if indexParts == 4 {
		return true, nil
	}
	err = db.Transaction(func() error {
		existed, err := db.Exists("SELECT 1 FROM sqlite_master WHERE name = 'records_fts'")
		if err != nil {
			return err
		}
		if err := db.Execute(SchemaSearchIndex); err != nil {
			return err
		}
		if existed {
			return nil
		}
		hasRecords, err := db.Exists("SELECT 1 FROM records LIMIT 1")
		if err != nil || !hasRecords {
			return err
		}
		return db.Execute("INSERT INTO records_fts(records_fts) VALUES('rebuild')")
	})
	return err == nil, nil
}

// whileBusy runs body again while it fails because another connection holds a lock, for the
// steps SQLite refuses at once instead of waiting. It gives up once `busy_timeout` has passed
// since the first attempt; an attempt may itself wait that long inside SQLite.
func whileBusy(db *sqlitedb.DB, body func() error) error {
	deadline := time.Now().Add(5 * time.Second)
	pause := time.Millisecond
	for {
		err := body()
		if err == nil {
			return nil
		}
		left := time.Until(deadline)
		if !db.LastFailureWasBusy() || left <= 0 {
			return err
		}
		time.Sleep(min(pause+rand.N(pause+1), left))
		// The sleep may have run long; do not start another attempt past the deadline.
		if !time.Now().Before(deadline) {
			return err
		}
		pause = min(pause*2, 40*time.Millisecond)
	}
}

func checkVersion(version int64, path string) error {
	if version > int64(SchemaCurrentVersion()) {
		return databaseError(fmt.Sprintf(
			"%s was written by a newer version of Troy (schema %d; this build understands up to %d). Update Troy to open it.",
			path, version, SchemaCurrentVersion()))
	}
	return nil
}
