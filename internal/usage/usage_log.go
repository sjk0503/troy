// Package usage is the usage log: one row per MCP call, handshake message and hook run, kept in
// a SQLite file of its own next to the database (troy-usage.db), and the summary `troy stats`
// prints from it. Go port of Sources/TroyCore/UsageLog.swift and UsageSummary.swift.
//
// The package does not import internal/core: where the Swift code takes a core type it takes
// plain data, and its errors are its own Error type.
package usage

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/sjk0503/troy/internal/sqlitedb"
)

// Event is one row of the usage log: what was called, how large it was and how long it took
// (Swift: UsageEvent). Holds names, sizes, counts and record numbers. Never titles, bodies,
// search words or folder paths.
//
// Make one with NewEvent: the zero value has OK false and an empty Detail, where the Swift
// initializer defaults to true and "{}".
type Event struct {
	// Session: one per server process, or per run of the session-start hook.
	Session string
	// Host: the client process that started this one, as "pid@startSeconds" (on Linux
	// "pid@<boot>+<seconds since boot>"); empty when unknown. Only compared for equality.
	// The hook and the MCP server of one client session share it.
	Host   string
	Agent  string
	Client string
	// Source: "mcp" or "hook".
	Source string
	// Event: the tool or protocol method ("troy_save", "tools/list", "initialize"); "context" for the hook.
	Event         string
	ProjectID     *int64
	OK            bool
	RequestChars  int
	RequestBytes  int
	ResponseChars int
	ResponseBytes int
	// Micros: how long the call took, in microseconds.
	Micros int
	// Detail: a JSON object with counts and ids for this event; "{}" when there is nothing to add.
	Detail string
}

// NewEvent returns an event with the defaults of the Swift initializer: no project, OK true,
// sizes and time 0, Detail "{}".
func NewEvent(session, host, agent, client, source, event string) Event {
	return Event{Session: session, Host: host, Agent: agent, Client: client, Source: source, Event: event, OK: true, Detail: "{}"}
}

// Equal reports whether both events hold the same values (ProjectID compared by value).
func (e Event) Equal(other Event) bool {
	a, b := e, other
	a.ProjectID, b.ProjectID = nil, nil
	if a != b {
		return false
	}
	if e.ProjectID == nil || other.ProjectID == nil {
		return e.ProjectID == nil && other.ProjectID == nil
	}
	return *e.ProjectID == *other.ProjectID
}

// HookEvent is one run of the session-start hook (`troy context --quiet`) (Swift: UsageEvent.hook).
// state is "project" (the project's state was printed), "pending" (a repository without a
// project: the hint was printed) or "none" (nothing was printed).
func HookEvent(projectID *int64, state, printed string, micros int) Event {
	return Event{
		Session: NewSessionID(), Host: HostProcess(), Agent: "troy-cli", Client: "",
		Source: "hook", Event: "context", ProjectID: projectID, OK: true,
		ResponseChars: utf8.RuneCountInString(printed), ResponseBytes: len(printed), Micros: micros,
		Detail: "{\"state\":\"" + state + "\"}",
	}
}

// MaxLoggedIDs is the most record ids a row notes in its detail (the records a reply listed).
const MaxLoggedIDs = 40

// LoggedIDs is ids cut to MaxLoggedIDs, for the "ids" field of a row's detail.
func LoggedIDs(ids []int64) []int64 {
	if len(ids) > MaxLoggedIDs {
		return ids[:MaxLoggedIDs]
	}
	return ids
}

// HookRunEvent is one run of the session-start hook with what the summary reads about it:
// detail {"state", "source", "printed", "ids"}. source is what the client said started the
// session ("startup", "resume", "clear", "compact", "fork"); empty leaves it out. printed is the
// text the hook printed ("printed" notes whether it was empty). ids are the records it listed,
// cut to MaxLoggedIDs; none leaves the field out. state is as for HookEvent.
func HookRunEvent(projectID *int64, state, source, printed string, ids []int64, micros int) Event {
	event := HookEvent(projectID, state, printed, micros)
	fields := struct {
		State   string  `json:"state"`
		Source  string  `json:"source,omitempty"`
		Printed bool    `json:"printed"`
		IDs     []int64 `json:"ids,omitempty"`
	}{state, source, printed != "", LoggedIDs(ids)}
	if data, err := json.Marshal(fields); err == nil {
		event.Detail = string(data)
	}
	return event
}

// Logged is a row read back from the log, with the moment it was written (Swift: LoggedUsage).
type Logged struct {
	// At: milliseconds since 1970.
	At    int64
	Event Event
}

// Time is At as a time.
func (l Logged) Time() time.Time { return time.UnixMilli(l.At) }

// ErrorKind tells the failures of Read and SessionsRunningBefore apart.
type ErrorKind int

const (
	// KindNotFound: there is no log file (Swift: TroyError.notFound).
	KindNotFound ErrorKind = iota + 1
	// KindDatabase: the file is not a usage log this build can read (Swift: TroyError.database).
	KindDatabase
)

// Error is a failure of reading the log that this package reports itself. Failures that come
// from SQLite are returned as *sqlitedb.Error, whose Message is what the Swift
// TroyError.database carried.
type Error struct {
	Kind    ErrorKind
	Message string
}

func (e *Error) Error() string { return e.Message }

// Log is the usage log: a SQLite file next to the database (Swift: UsageLog). It stays on this
// machine.
//
// A file of its own rather than a table in troy.db: every write there changes
// `PRAGMA data_version` and makes the app reload, a read-only tool must not take the
// database's write lock to log itself, and the format of this log is expected to change,
// which must never touch the append-only schema.
//
// The log must never break or slow down the call it describes. Record never fails and
// hardly waits: a write gets a few milliseconds and the first open about a tenth of a second.
// When the file is locked the rows wait in memory for a later call, and Close waits up to a
// second for whatever is left. Only a failure that cannot heal (not a usage log, a newer
// format, a file that cannot be made) turns the log off for the rest of the process.
//
// A Log is safe for use by several goroutines.
type Log struct {
	path          string
	createFolder  bool
	retentionDays int

	mu       sync.Mutex
	database *sqlitedb.DB
	state    logState
	// Rows not written yet, oldest first, with their time in milliseconds since 1970.
	queue []queuedRow
	// Rows dropped from a full queue since the last write that went through.
	dropped int
	// The most rows kept in memory while the file is locked. Tests lower it.
	queueLimit int
}

type queuedRow struct {
	at    int64
	event Event
}

type logState int

const (
	stateClosed logState = iota
	stateOpen
	stateOff
)

const (
	// applicationID is 'TRYU' in ASCII, so the log is never taken for a Troy database or the other way round.
	applicationID int32 = 0x5452_5955
	version       int64 = 1
	// KeepDays: rows older than this are removed when a server process opens the log.
	KeepDays = 90
	// callTimeoutMillis: how long a write on the path of a tool call waits for a lock. The reply
	// waits for it, and the wait is not in Micros, so it must stay close to nothing: a locked file
	// only queues the row.
	callTimeoutMillis = 5
	// callOpenBudget: how long opening the file may take on the path of a call; a file being set
	// up elsewhere queues the row.
	callOpenBudget = 100 * time.Millisecond
	// closeTimeoutMillis: what Close may wait in all: the last chance for the queued rows, and the
	// only one a hook run gets.
	closeTimeoutMillis = 1_000
	// defaultQueueLimit: rows kept while the file is locked; beyond this the oldest go and are counted.
	defaultQueueLimit = 500
)

// schema is byte for byte the text the Swift version runs, so both versions share one log.
const schema = `CREATE TABLE usage (
  id             INTEGER PRIMARY KEY AUTOINCREMENT,
  at             INTEGER NOT NULL,
  session        TEXT NOT NULL,
  host           TEXT NOT NULL DEFAULT '',
  agent          TEXT NOT NULL DEFAULT '',
  client         TEXT NOT NULL DEFAULT '',
  source         TEXT NOT NULL,
  event          TEXT NOT NULL,
  project_id     INTEGER,
  ok             INTEGER NOT NULL DEFAULT 1,
  request_chars  INTEGER NOT NULL DEFAULT 0,
  request_bytes  INTEGER NOT NULL DEFAULT 0,
  response_chars INTEGER NOT NULL DEFAULT 0,
  response_bytes INTEGER NOT NULL DEFAULT 0,
  micros         INTEGER NOT NULL DEFAULT 0,
  detail         TEXT NOT NULL DEFAULT '{}'
) STRICT;
CREATE INDEX usage_at ON usage(at);`

// homeDir is the home folder "~" stands for, by the rule internal/core uses for the database
// (core.HomeDir), so the log always sits next to it: $HOME (on Windows %USERPROFILE%), and the
// home folder of the account only when that is not set. Empty when it cannot be told.
func homeDir() string {
	if homeOverride != nil {
		return homeOverride()
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return home
	}
	if account, err := user.Current(); err == nil {
		return account.HomeDir
	}
	return ""
}

// Replaces the home folder in tests.
var homeOverride func() string

// startsWithTilde reports whether path is "~" or starts with "~/" (on Windows also "~\").
func startsWithTilde(path string) bool {
	return path == "~" || strings.HasPrefix(path, "~/") || (filepath.Separator == '\\' && strings.HasPrefix(path, `~\`))
}

// expandTilde expands a leading "~" to the home folder, as NSString.expandingTildeInPath does
// for "~" and "~/...". On Windows "~\..." is expanded too. When no home folder is known the
// path is returned as it is, and the log does not open it (see open).
func expandTilde(path string) string {
	if startsWithTilde(path) {
		home := homeDir()
		if home == "" {
			return path
		}
		if path == "~" {
			return home
		}
		return filepath.Join(home, path[2:])
	}
	return path
}

// PathForDatabase is where the log of the database at databasePath lives: troy.db becomes
// troy-usage.db (Swift: UsageLog.path(forDatabase:)).
func PathForDatabase(databasePath string) string {
	expanded := expandTilde(databasePath)
	if len(expanded) >= 3 && strings.ToLower(expanded[len(expanded)-3:]) == ".db" {
		return expanded[:len(expanded)-3] + "-usage.db"
	}
	return expanded + "-usage.db"
}

// ForDatabase is the log that belongs to the database at databasePath. Nil for an in-memory
// database and when TROY_USAGE is "off". getenv reads the environment; nil means os.Getenv.
// With createFolder false the log never creates the folder it lives in (the session-start hook
// must not leave anything behind where Troy was never used). With createFolder true (the MCP
// server) it also removes rows older than KeepDays when it opens.
func ForDatabase(databasePath string, getenv func(string) string, createFolder bool) *Log {
	if databasePath == ":memory:" || databasePath == "" {
		return nil
	}
	if getenv == nil {
		getenv = os.Getenv
	}
	if strings.ToLower(getenv("TROY_USAGE")) == "off" {
		return nil
	}
	retention := 0
	if createFolder {
		retention = KeepDays
	}
	// A database named without a folder (`--db troy.db`) is a file in the working directory,
	// and its log belongs next to it, where `troy stats` looks for it. New alone refuses a
	// name without a folder.
	if expanded := expandTilde(databasePath); !startsWithTilde(expanded) {
		if absolute, err := filepath.Abs(expanded); err == nil {
			databasePath = absolute
		}
	}
	return New(PathForDatabase(databasePath), createFolder, retention)
}

// New makes a log for the file at path. Nothing is opened until the first Record.
// retentionDays 0 (or less) never prunes (Swift: retentionDays nil).
func New(path string, createFolder bool, retentionDays int) *Log {
	return &Log{
		path:          expandTilde(path),
		createFolder:  createFolder,
		retentionDays: retentionDays,
		queueLimit:    defaultQueueLimit,
	}
}

// Path is the log file's path.
func (l *Log) Path() string { return l.path }

// IsOn is false once a failure that cannot heal (not a usage log, a newer format, a file that
// cannot be created or opened) has turned the log off for this process.
func (l *Log) IsOn() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.state != stateOff
}

// queued is the number of rows waiting for the file to be free. For tests.
func (l *Log) queued() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.queue)
}

// nowMillis is the wall clock in milliseconds since 1970, rounded to the nearest one.
func nowMillis() int64 { return (time.Now().UnixMicro() + 500) / 1000 }

// Record appends one row. Never fails and never waits long. While another connection holds
// the file's lock the row waits in memory and goes out with the next call that finds the file free.
func (l *Log) Record(event Event) { l.RecordAt(event, nowMillis()) }

// RecordAt is Record with the time given (milliseconds since 1970), so tests can write rows
// that look old.
func (l *Log) RecordAt(event Event, millis int64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.state == stateOff {
		return
	}
	// The queue holds a copy of the call, as the Swift value does: a later write through the
	// caller's pointer must not change a row that waits for the file.
	if event.ProjectID != nil {
		id := *event.ProjectID
		event.ProjectID = &id
	}
	l.queue = append(l.queue, queuedRow{at: millis, event: event})
	if len(l.queue) > l.queueLimit {
		excess := len(l.queue) - l.queueLimit
		n := copy(l.queue, l.queue[excess:])
		clear(l.queue[n:])
		l.queue = l.queue[:n]
		l.dropped += excess
	}
	l.flush(callTimeoutMillis*time.Millisecond, callOpenBudget)
}

// Close writes what is still queued, waiting up to a second for the lock, and closes the file.
// A later Record opens it again unless the log is off.
func (l *Log) Close() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.state != stateOff && len(l.queue) > 0 {
		// One shared second for opening and writing together.
		l.flush(closeTimeoutMillis*time.Millisecond, closeTimeoutMillis*time.Millisecond)
	}
	if l.database != nil {
		_ = l.database.Close()
	}
	l.database = nil
	if l.state == stateOpen {
		l.state = stateClosed
	}
}

// flush writes the whole queue in one transaction. Called with the lock held.
// Opening may take until openBudget from now, and the write waits at most timeout after the
// open, never past the deadline that opening started. SQLite itself never waits (busy_timeout
// is 0 on this connection): the retrying loop owns all waiting. Deadlines are time.Time values
// from time.Now, which carry Go's monotonic clock, so no wall-clock change moves them.
func (l *Log) flush(timeout, openBudget time.Duration) {
	if len(l.queue) == 0 {
		return
	}
	overall := time.Now().Add(openBudget)
	db, opening := l.openIfNeeded(overall)
	switch opening {
	case openingBusy:
		return
	case openingFailed:
		l.turnOff()
		return
	}
	writeDeadline := time.Now().Add(timeout)
	if overall.Before(writeDeadline) {
		writeDeadline = overall
	}
	// The first attempt is made at once; only a lock held elsewhere sends it round again,
	// and the whole transaction is retried, never part of it.
	err := retrying(writeDeadline, func() error {
		return db.Transaction(func() error {
			for index, row := range l.queue {
				detail := row.event.Detail
				if index == 0 && l.dropped > 0 {
					detail = addingDropped(l.dropped, detail)
				}
				if err := insert(db, row.event, row.at, detail); err != nil {
					return err
				}
			}
			return nil
		})
	})
	if err != nil {
		// Busy: the rows (and the dropped count) stay queued for the next call. Anything else will not heal.
		if !isBusy(err) {
			l.turnOff()
		}
		return
	}
	clear(l.queue)
	l.queue = l.queue[:0]
	l.dropped = 0
}

func insert(db *sqlitedb.DB, event Event, millis int64, detail string) error {
	ok := 0
	if event.OK {
		ok = 1
	}
	_, err := db.Run(`INSERT INTO usage (at, session, host, agent, client, source, event, project_id, ok,
  request_chars, request_bytes, response_chars, response_bytes, micros, detail)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		millis, event.Session, event.Host, label(event.Agent), label(event.Client),
		event.Source, event.Event, event.ProjectID, ok,
		int64(event.RequestChars), int64(event.RequestBytes),
		int64(event.ResponseChars), int64(event.ResponseBytes),
		int64(event.Micros), detail)
	return err
}

// label is the agent or client name as the log keeps it. Both come from outside (TROY_AGENT,
// the client's own name) and could hold a folder path or other typed text, which the log never
// stores: a value is kept only when it looks like a label, otherwise it becomes "other".
// A label is letters, digits, spaces, ".", "_" and "-", with at most one "/" between a name and a tag.
//
// Lengths are counted in code points (Swift: grapheme clusters). A combining mark, a zero-width
// joiner or a variation selector is accepted after a letter or digit, since in Swift it belongs
// to that letter's character.
func label(value string) string {
	if value == "" {
		return ""
	}
	if utf8.RuneCountInString(value) > 64 {
		return "other"
	}
	parts := strings.Split(value, "/")
	if len(parts) > 2 {
		return "other"
	}
	for _, part := range parts {
		if part == "" {
			return "other"
		}
	}
	afterLetter := false
	for _, r := range value {
		switch {
		case r == '/' || r == ' ' || r == '.' || r == '_' || r == '-':
			afterLetter = false
		case unicode.IsLetter(r) || unicode.IsNumber(r):
			afterLetter = true
		case afterLetter && extendsCharacter(r):
			// Part of the letter before it.
		default:
			return "other"
		}
	}
	return value
}

// extendsCharacter reports whether r joins the character before it: a combining mark, a
// zero-width joiner or a variation selector.
func extendsCharacter(r rune) bool {
	return unicode.Is(unicode.M, r) || r == 0x200D || (r >= 0xFE00 && r <= 0xFE0F) || (r >= 0xE0100 && r <= 0xE01EF)
}

// addingDropped is detail with `"dropped": count` added as its first member.
func addingDropped(count int, detail string) string {
	trimmed := strings.TrimFunc(detail, isSwiftWhitespace)
	if !strings.HasPrefix(trimmed, "{") {
		return fmt.Sprintf("{\"dropped\":%d}", count)
	}
	rest := strings.TrimFunc(trimmed[1:], isSwiftWhitespace)
	if strings.HasPrefix(rest, "}") {
		return fmt.Sprintf("{\"dropped\":%d}", count)
	}
	return fmt.Sprintf("{\"dropped\":%d,%s", count, rest)
}

// isSwiftWhitespace is CharacterSet.whitespaces: general category Zs and the tab.
func isSwiftWhitespace(r rune) bool { return r == '\t' || unicode.Is(unicode.Zs, r) }

func (l *Log) turnOff() {
	if l.database != nil {
		_ = l.database.Close()
	}
	l.database = nil
	l.state = stateOff
	clear(l.queue)
	l.queue = nil
}

// MARK: Opening

type opening int

const (
	openingOpened opening = iota
	// openingBusy: another process held a lock while the file was being set up: try again with the next row.
	openingBusy
	// openingFailed: not this log, a newer format, or a file that cannot be made: off for good.
	openingFailed
)

var (
	errBusy    = errors.New("usage log busy")
	errNotOurs = errors.New("not a usage log")
)

func (l *Log) openIfNeeded(deadline time.Time) (*sqlitedb.DB, opening) {
	switch l.state {
	case stateOff:
		return nil, openingFailed
	case stateOpen:
		if l.database != nil {
			return l.database, openingOpened
		}
		l.state = stateClosed
		return l.openIfNeeded(deadline)
	default:
		db, err := l.open(deadline)
		if err != nil {
			if errors.Is(err, errBusy) {
				return nil, openingBusy
			}
			return nil, openingFailed
		}
		l.database = db
		l.state = stateOpen
		return db, openingOpened
	}
}

func (l *Log) open(deadline time.Time) (*sqlitedb.DB, error) {
	// A "~" left unexpanded means no home folder is known: a folder named "~" in the working
	// directory is not where the log belongs.
	if startsWithTilde(l.path) {
		return nil, errNotOurs
	}
	// A bare file name: the Swift version takes its folder to be "" (deletingLastPathComponent),
	// which neither exists nor can be created, so its log is off. Go would say ".".
	if filepath.Base(l.path) == l.path {
		return nil, errNotOurs
	}
	folder := filepath.Dir(l.path)
	if l.createFolder {
		if err := os.MkdirAll(folder, 0o755); err != nil {
			return nil, err
		}
	} else {
		info, err := os.Stat(folder)
		if err != nil || !info.IsDir() {
			return nil, errNotOurs
		}
	}
	db, err := sqlitedb.Open(l.path, true)
	if err != nil {
		return nil, err
	}
	if err := prepare(db, deadline); err != nil {
		_ = db.Close()
		// errNotOurs is a verdict on the file, whatever lock failure came before it.
		if isBusy(err) {
			return nil, errBusy
		}
		return nil, err
	}
	if l.retentionDays > 0 {
		// Pruning is housekeeping: a lock held elsewhere only postpones it to the next start.
		cutoff := time.Now().UnixMilli() - int64(l.retentionDays)*86_400_000
		_, _ = db.Run("DELETE FROM usage WHERE at < ?", cutoff)
	}
	return db, nil
}

// prepare checks that the file is this log, or empty, and sets it up. Several processes may do
// this to one new file at the same moment.
// The connection never waits inside SQLite (busy_timeout 0, which it keeps for the writes that
// follow): a locked statement fails at once and retrying waits, against deadline.
func prepare(db *sqlitedb.DB, deadline time.Time) error {
	if err := db.Execute("PRAGMA busy_timeout = 0"); err != nil {
		return err
	}
	// One snapshot for all three: a file another process is setting up is then seen as empty
	// or as finished, never as half of each, which would look like somebody else's file.
	var id identity
	err := retrying(deadline, func() error {
		var err error
		id, err = readIdentity(db)
		return err
	})
	if err != nil {
		return err
	}
	if !id.isNew() && !id.isOurs() {
		return errNotOurs
	}
	// A fresh file's switch to WAL is refused at once, without the busy timeout, while another
	// connection holds a lock on it; ask again until it goes through or the budget is spent.
	if err := retrying(deadline, func() error { return db.Execute("PRAGMA journal_mode = WAL") }); err != nil {
		return err
	}
	if err := db.Execute("PRAGMA synchronous = NORMAL"); err != nil {
		return err
	}
	if !id.isNew() {
		return nil
	}
	return retrying(deadline, func() error {
		return db.Transaction(func() error {
			// Another process may have finished the setup while this one waited for the lock.
			current, err := readIdentity(db)
			if err != nil {
				return err
			}
			if current.isOurs() {
				return nil
			}
			if !current.isNew() {
				return errNotOurs
			}
			if err := db.Execute(fmt.Sprintf("PRAGMA application_id = %d", applicationID)); err != nil {
				return err
			}
			if err := db.Execute(schema); err != nil {
				return err
			}
			return db.Execute(fmt.Sprintf("PRAGMA user_version = %d", version))
		})
	})
}

type identity struct {
	applicationID int64
	userVersion   int64
	tables        int64
}

func (i identity) isNew() bool { return i.applicationID == 0 && i.userVersion == 0 && i.tables == 0 }

// isOurs: a newer log format is left alone too: this build would write rows it no longer reads that way.
func (i identity) isOurs() bool {
	return i.applicationID == int64(applicationID) && i.userVersion == version
}

func readIdentity(db *sqlitedb.DB) (identity, error) {
	var id identity
	err := db.Snapshot(func() error {
		var err error
		if id.applicationID, err = db.Int("PRAGMA application_id"); err != nil {
			return err
		}
		if id.userVersion, err = db.Int("PRAGMA user_version"); err != nil {
			return err
		}
		id.tables, err = db.Int("SELECT count(*) FROM sqlite_master")
		return err
	})
	return id, err
}

// isBusy reports whether err is SQLite giving up on a lock another connection holds. Errors that
// did not come from SQLite (errNotOurs) never are: a verdict on the file stays one even after an
// earlier BUSY.
func isBusy(err error) bool { return sqlitedb.IsBusy(err) }

// retrying runs body again while it fails on a lock another connection holds, until deadline
// (a monotonic time). The first attempt is always made. Each pause is short, capped by what is
// left, and the time is read again after it, so a sleep that overshoots ends the loop instead
// of adding up.
func retrying(deadline time.Time, body func() error) error {
	pause := 1000 // microseconds
	for {
		err := body()
		if err == nil {
			return nil
		}
		remaining := time.Until(deadline)
		if !isBusy(err) || remaining <= 0 {
			return err
		}
		sleep := time.Duration(pause+rand.IntN(pause+1)) * time.Microsecond
		sleep = max(time.Microsecond, min(sleep, remaining))
		time.Sleep(sleep)
		if !time.Now().Before(deadline) {
			return err
		}
		pause = min(pause*2, 20_000)
	}
}

// MARK: Reading

// Exists reports whether a log file exists at path. Looking never creates one.
func Exists(path string) bool {
	_, err := os.Stat(expandTilde(path))
	return err == nil
}

// Read returns the rows written at or after since, oldest first. Never creates the file.
// Fails with an *Error of KindNotFound when there is no log and of KindDatabase when the file is
// not a usage log this build can read.
func Read(path string, since time.Time) ([]Logged, error) {
	cutoff := since.UnixMilli()
	var rows []Logged
	err := reading(path, func(db *sqlitedb.DB) error {
		var err error
		rows, err = sqlitedb.Collect(db, `SELECT at, session, host, agent, client, source, event, project_id, ok, request_chars, request_bytes,
  response_chars, response_bytes, micros, detail
FROM usage WHERE at >= ? ORDER BY at, id`, []any{cutoff}, func(row *sqlitedb.Row) Logged {
			at := row.Int()
			event := Event{
				Session: row.Text(), Host: row.Text(), Agent: row.Text(), Client: row.Text(), Source: row.Text(),
				Event: row.Text(), ProjectID: row.OptInt(), OK: row.Int() != 0,
				RequestChars: int(row.Int()), RequestBytes: int(row.Int()),
				ResponseChars: int(row.Int()), ResponseBytes: int(row.Int()),
				Micros: int(row.Int()), Detail: row.Text(),
			}
			return Logged{At: at, Event: event}
		})
		return err
	})
	if err != nil {
		return nil, err
	}
	if rows == nil {
		rows = []Logged{}
	}
	return rows, nil
}

// SessionsRunningBefore returns the sessions with rows at or after since that also have a row
// before it: servers that were already running when the period began, and so did not start in it.
func SessionsRunningBefore(since time.Time, path string) (map[string]bool, error) {
	cutoff := since.UnixMilli()
	sessions := map[string]bool{}
	err := reading(path, func(db *sqlitedb.DB) error {
		return db.Query("SELECT DISTINCT session FROM usage WHERE at < ? AND session IN (SELECT session FROM usage WHERE at >= ?)",
			[]any{cutoff, cutoff}, func(row *sqlitedb.Row) error {
				sessions[row.Text()] = true
				return nil
			})
	})
	if err != nil {
		return nil, err
	}
	return sessions, nil
}

// reading runs body in one read transaction on the log, after checking it is one. body is not
// called for a file that is still empty.
func reading(path string, body func(db *sqlitedb.DB) error) error {
	path = expandTilde(path)
	if !Exists(path) {
		return &Error{Kind: KindNotFound, Message: fmt.Sprintf("There is no usage log at %s yet.", path)}
	}
	db, err := sqlitedb.Open(path, false)
	if err != nil {
		return err
	}
	defer db.Close()
	if err := db.Execute("PRAGMA busy_timeout = 2000"); err != nil {
		return err
	}
	return db.Snapshot(func() error {
		id, err := readIdentity(db)
		if err != nil {
			return err
		}
		if id.isNew() {
			return nil
		}
		if id.applicationID != int64(applicationID) {
			return &Error{Kind: KindDatabase, Message: fmt.Sprintf("%s is not a Troy usage log. Move it away and Troy starts a new one.", path)}
		}
		if id.userVersion != version {
			return &Error{Kind: KindDatabase, Message: fmt.Sprintf(
				"%s was written by a newer version of Troy (log format %d; this build reads %d). Update Troy to read it.",
				path, id.userVersion, version)}
		}
		return body(db)
	})
}

// NewSessionID returns a new random session id: 16 lowercase hex digits.
func NewSessionID() string {
	return fmt.Sprintf("%08x%08x", rand.Uint32(), rand.Uint32())
}
