// Package sqlitedb is a thin wrapper over one SQLite connection.
//
// It is the Go counterpart of Sources/TroyCore/Database.swift: one connection, opened once and
// kept for the wrapper's lifetime, with explicit transaction statements (BEGIN, BEGIN IMMEDIATE,
// COMMIT, ROLLBACK) on that connection. There is no pool, so the locks a caller takes are the
// locks SQLite holds.
//
// A DB is not safe for concurrent use. The owner serializes access with a mutex, as core.Store
// does. The SQLite library underneath is modernc.org/sqlite (pure Go), driven through its
// database/sql/driver connection directly.
package sqlitedb

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"reflect"
	"runtime"
	"strconv"
	"strings"

	"modernc.org/sqlite"
)

// Primary SQLite result codes a caller may want to tell apart (Error.Code).
const (
	CodeError      = 1  // SQLITE_ERROR
	CodeBusy       = 5  // SQLITE_BUSY
	CodeLocked     = 6  // SQLITE_LOCKED
	CodeReadOnly   = 8  // SQLITE_READONLY
	CodeCantOpen   = 14 // SQLITE_CANTOPEN
	CodeConstraint = 19 // SQLITE_CONSTRAINT
	CodeNotADB     = 26 // SQLITE_NOTADB
)

// Error is a failure reported by SQLite or by this wrapper.
type Error struct {
	// Code is the primary SQLite result code (SQLITE_BUSY is 5), or 0 when the failure did not
	// come from SQLite (a closed database, a value that cannot be bound).
	Code int
	// Extended is the extended result code SQLite reported, or 0.
	Extended int
	// Message is the text sqlite3_errmsg gives for the failure, or the wrapper's own text.
	Message string
}

func (e *Error) Error() string { return e.Message }

// IsBusy reports whether err is SQLite giving up on a lock another connection holds
// (SQLITE_BUSY or SQLITE_LOCKED).
func IsBusy(err error) bool {
	var failure *Error
	return errors.As(err, &failure) && (failure.Code == CodeBusy || failure.Code == CodeLocked)
}

// DB is one SQLite connection. Not safe for concurrent use: the owner serializes access.
//
// A DB that is dropped without Close is closed when the garbage collector finds it, as the
// Swift class closed in deinit. That never happens while a call on the DB is running, also
// when that call is the last use of the DB.
type DB struct {
	state *connection
	// Stops the clean-up that closes a connection whose DB was dropped without Close.
	cleanup runtime.Cleanup
}

// Why every method that reads db.state starts with `defer runtime.KeepAlive(db)`: the clean-up
// runs on a goroutine of its own as soon as the collector finds the DB unreachable, and a
// method that has read db.state does not need its DB any more. When such a call is the last
// use of a DB, the DB would be unreachable while the call is still inside SQLite, and the
// connection would be closed under it. A Swift object is not deinitialized while one of its
// methods runs; KeepAlive gives a DB the same.

// connection is what a DB holds. It is a value of its own so that a DB that is garbage
// collected without Close can still release the connection (the Swift class closes in deinit).
type connection struct {
	conn  driver.Conn
	exec  driver.ExecerContext
	cache map[string]prepared
	depth int
	// The primary result code of the most recent SQLite failure on this connection.
	failure      int
	changes      int
	lastInsertID int64
}

// prepared is a statement in the cache.
type prepared struct {
	statement driver.Stmt
	// How many values the statement takes, or -1 when that is not known (see placeholders).
	placeholders int
}

// Statements kept prepared, as in the Swift wrapper. When the cache is full it is emptied.
const cacheLimit = 400

// Open opens the database file at path. Pass ":memory:" for a private in-memory database.
//
// With create false only a file that exists already is opened, so a reader that merely looks
// never leaves an empty database behind.
func Open(path string, create bool) (*DB, error) {
	connector, err := sqlite.NewConnector(dataSourceName(path, create))
	if err != nil {
		return nil, &Error{Message: "Cannot open " + path + ": " + err.Error()}
	}
	conn, err := connector.Connect(context.Background())
	if err != nil {
		failure := translate(err)
		failure.Message = "Cannot open " + path + ": " + failure.Message
		return nil, failure
	}
	exec, ok := conn.(driver.ExecerContext)
	if !ok {
		conn.Close()
		return nil, &Error{Message: "Cannot open " + path + ": the SQLite driver cannot execute statements."}
	}
	state := &connection{conn: conn, exec: exec, cache: map[string]prepared{}}
	db := &DB{state: state}
	db.cleanup = runtime.AddCleanup(db, func(state *connection) { state.close() }, state)
	return db, nil
}

// dataSourceName is the name the driver is given for path.
//
// A file is named by a URI, because that is the only form in which the driver takes every
// path as it is (it cuts a plain name at the first '?') and the only way to ask SQLite not to
// create the file. In the path part of a URI only '%', '?' and '#' have a meaning of their own.
func dataSourceName(path string, create bool) string {
	if path == ":memory:" {
		return path
	}
	var name strings.Builder
	name.Grow(len(path) + 16)
	name.WriteString("file:")
	if strings.HasPrefix(path, "//") {
		// An empty authority first, or SQLite would read the path's first component as one.
		name.WriteString("//")
	}
	for index := 0; index < len(path); index++ {
		switch character := path[index]; character {
		case '%':
			name.WriteString("%25")
		case '?':
			name.WriteString("%3f")
		case '#':
			name.WriteString("%23")
		default:
			name.WriteByte(character)
		}
	}
	if !create {
		name.WriteString("?mode=rw")
	}
	return name.String()
}

// IsOpen reports whether Close has not been called yet.
func (db *DB) IsOpen() bool {
	defer runtime.KeepAlive(db)
	return db.state.conn != nil
}

// Close finalizes the prepared statements and closes the connection. Closing twice is fine.
func (db *DB) Close() error {
	defer runtime.KeepAlive(db)
	db.cleanup.Stop()
	return db.state.close()
}

func (c *connection) close() error {
	for _, cached := range c.cache {
		cached.statement.Close()
	}
	c.cache = map[string]prepared{}
	if c.conn == nil {
		return nil
	}
	err := c.conn.Close()
	c.conn = nil
	c.exec = nil
	if err != nil {
		return translate(err)
	}
	return nil
}

// MARK: Errors

// LastFailureWasBusy reports whether the most recent SQLite failure on this connection was
// SQLite giving up on a lock another connection holds (SQLITE_BUSY or SQLITE_LOCKED).
// A statement that succeeds does not reset it.
func (db *DB) LastFailureWasBusy() bool {
	defer runtime.KeepAlive(db)
	return db.state.failure == CodeBusy || db.state.failure == CodeLocked
}

// LastFailureCode is the primary result code of the most recent SQLite failure on this
// connection, or 0 when nothing has failed yet.
func (db *DB) LastFailureCode() int {
	defer runtime.KeepAlive(db)
	return db.state.failure
}

const errClosed = "The database is closed."

// Ends a query after the row that was wanted.
var errStop = errors.New("stop")

// fail turns a driver error into an *Error and remembers its code when SQLite reported it.
func (c *connection) fail(err error) *Error {
	failure := translate(err)
	if failure.Code != 0 {
		c.failure = failure.Code
	}
	return failure
}

// translate turns a driver error into an *Error whose message is what sqlite3_errmsg says.
func translate(err error) *Error {
	var own *Error
	if errors.As(err, &own) {
		return own
	}
	var reported *sqlite.Error
	if errors.As(err, &reported) {
		code := reported.Code()
		return &Error{Code: code & 0xFF, Extended: code, Message: plainMessage(reported.Error(), code)}
	}
	if errors.Is(err, driver.ErrBadConn) {
		return &Error{Message: errClosed}
	}
	return &Error{Message: err.Error()}
}

// The texts of sqlite3_errstr by primary result code. The driver puts them in front of the
// message SQLite gives; plainMessage takes them off again.
var resultTexts = map[int]string{
	0: "not an error", 1: "SQL logic error", 3: "access permission denied", 4: "query aborted",
	5: "database is locked", 6: "database table is locked", 7: "out of memory",
	8: "attempt to write a readonly database", 9: "interrupted", 10: "disk I/O error",
	11: "database disk image is malformed", 12: "unknown operation", 13: "database or disk is full",
	14: "unable to open database file", 15: "locking protocol", 17: "database schema has changed",
	18: "string or blob too big", 19: "constraint failed", 20: "datatype mismatch",
	21: "bad parameter or other API misuse", 23: "authorization denied", 25: "column index out of range",
	26: "file is not a database", 27: "notification message", 28: "warning message",
}

func resultText(code int) string {
	switch code {
	case 516: // SQLITE_ABORT_ROLLBACK
		return "abort due to ROLLBACK"
	case 100:
		return "another row available"
	case 101:
		return "no more rows available"
	}
	if text, ok := resultTexts[code&0xFF]; ok {
		return text
	}
	return "unknown error"
}

// plainMessage recovers the text of sqlite3_errmsg from the driver's error text, which reads
// "<errstr> (<code>)" or "<errstr>: <errmsg> (<code>)", with " (SQLITE_BUSY)" after it for code 5.
func plainMessage(text string, code int) string {
	if code == CodeBusy {
		text = strings.TrimSuffix(text, " (SQLITE_BUSY)")
	}
	text = strings.TrimSuffix(text, " ("+strconv.Itoa(code)+")")
	general := resultText(code)
	if text == general {
		return text
	}
	if detail, ok := strings.CutPrefix(text, general+": "); ok {
		return detail
	}
	return text
}

// MARK: Statements

// statement returns the prepared statement for sql, after checking that it is given as many
// values as it has placeholders.
func (c *connection) statement(sql string, values int) (driver.Stmt, error) {
	cached, ok := c.cache[sql]
	if !ok {
		if c.conn == nil {
			return nil, &Error{Message: errClosed}
		}
		statement, err := c.conn.Prepare(sql)
		if err != nil {
			return nil, c.fail(err)
		}
		if len(c.cache) >= cacheLimit {
			for _, old := range c.cache {
				old.statement.Close()
			}
			c.cache = map[string]prepared{}
		}
		cached = prepared{statement: statement, placeholders: placeholders(sql)}
		c.cache[sql] = cached
	}
	if cached.placeholders >= 0 && cached.placeholders != values {
		return nil, &Error{Message: fmt.Sprintf("Internal error: %d placeholders but %d values.", cached.placeholders, values)}
	}
	return cached.statement, nil
}

// placeholders counts the `?` of a statement, each of which takes one value. It returns -1
// when the count is not for this function to say: the statement has numbered or named
// parameters (`?1`, `:name`, `@name`, `$name`), whose number only SQLite knows and the driver
// does not pass on; the text holds more than one statement; or a string or a quoted name in it
// is never closed, which is for SQLite to refuse.
//
// A `?` inside a string, a quoted name or a comment is not a placeholder.
func placeholders(sql string) int {
	count, ended := 0, false
	for index := 0; index < len(sql); index++ {
		character := sql[index]
		switch {
		case character == ' ' || character == '\t' || character == '\n' || character == '\r' || character == '\f':
			continue
		case character == '-' && strings.HasPrefix(sql[index:], "--"):
			end := strings.IndexByte(sql[index:], '\n')
			if end < 0 {
				return count
			}
			index += end
			continue
		case character == '/' && strings.HasPrefix(sql[index:], "/*"):
			end := strings.Index(sql[index+2:], "*/")
			if end < 0 {
				return count
			}
			index += 2 + end + 1
			continue
		}
		if ended {
			return -1
		}
		switch character {
		case ';':
			ended = true
		case '\'', '"', '`':
			// Up to the closing quote. A doubled quote inside stands for the quote itself, and
			// is passed over as the end of one piece and the start of the next.
			closing := strings.IndexByte(sql[index+1:], character)
			if closing < 0 {
				return -1
			}
			index += 1 + closing
		case '[':
			closing := strings.IndexByte(sql[index+1:], ']')
			if closing < 0 {
				return -1
			}
			index += 1 + closing
		case '?':
			if index+1 < len(sql) && sql[index+1] >= '0' && sql[index+1] <= '9' {
				return -1
			}
			count++
		case ':', '@', '$':
			if index+1 < len(sql) && isNameCharacter(sql[index+1]) {
				return -1
			}
		}
	}
	return count
}

func isNameCharacter(character byte) bool {
	return character == '_' || character >= 0x80 ||
		(character >= '0' && character <= '9') || (character >= 'a' && character <= 'z') || (character >= 'A' && character <= 'Z')
}

// bind turns the values of a call into what the driver takes.
//
// Accepted: nil (NULL), every integer type, bool (0 or 1), float32 and float64, string, []byte,
// and a pointer to one of these, where a nil pointer is NULL. Named types of these kinds work too.
func bind(values []any) ([]driver.NamedValue, error) {
	if len(values) == 0 {
		return nil, nil
	}
	bound := make([]driver.NamedValue, len(values))
	for index, value := range values {
		converted, err := bindValue(value)
		if err != nil {
			return nil, err
		}
		bound[index] = driver.NamedValue{Ordinal: index + 1, Value: converted}
	}
	return bound, nil
}

func bindValue(value any) (driver.Value, error) {
	switch typed := value.(type) {
	case nil:
		return nil, nil
	case int64:
		return typed, nil
	case int:
		return int64(typed), nil
	case string:
		return typed, nil
	case float64:
		return typed, nil
	case bool:
		if typed {
			return int64(1), nil
		}
		return int64(0), nil
	case []byte:
		return typed, nil
	case *int64:
		if typed == nil {
			return nil, nil
		}
		return *typed, nil
	case *string:
		if typed == nil {
			return nil, nil
		}
		return *typed, nil
	}
	reflected := reflect.ValueOf(value)
	switch reflected.Kind() {
	case reflect.Pointer:
		if reflected.IsNil() {
			return nil, nil
		}
		return bindValue(reflected.Elem().Interface())
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return reflected.Int(), nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		unsigned := reflected.Uint()
		if unsigned > 1<<63-1 {
			return nil, &Error{Message: fmt.Sprintf("Internal error: %d does not fit a SQLite integer.", unsigned)}
		}
		return int64(unsigned), nil
	case reflect.Float32, reflect.Float64:
		return reflected.Float(), nil
	case reflect.String:
		return reflected.String(), nil
	case reflect.Bool:
		if reflected.Bool() {
			return int64(1), nil
		}
		return int64(0), nil
	}
	return nil, &Error{Message: fmt.Sprintf("Internal error: a value of type %T cannot be bound to a placeholder.", value)}
}

// MARK: Running SQL

// Execute runs one or more statements without parameters, in order. It stops at the first
// statement that fails; the ones before it have run.
func (db *DB) Execute(sql string) error {
	defer runtime.KeepAlive(db)
	c := db.state
	if c.conn == nil {
		return &Error{Message: errClosed}
	}
	result, err := c.exec.ExecContext(context.Background(), sql, nil)
	if err != nil {
		return c.fail(err)
	}
	c.remember(result)
	return nil
}

func (c *connection) remember(result driver.Result) {
	if result == nil {
		return
	}
	if changed, err := result.RowsAffected(); err == nil {
		c.changes = int(changed)
	}
	if id, err := result.LastInsertId(); err == nil {
		c.lastInsertID = id
	}
}

// Run runs one statement with its values bound to the `?` placeholders and returns the number
// of rows it changed. The statement stays prepared for the next call with the same text.
//
// A call with another number of values than the statement has `?` is refused before anything
// runs ("Internal error: 2 placeholders but 1 values."). The same holds for Query and what is
// built on it.
func (db *DB) Run(sql string, values ...any) (int, error) {
	defer runtime.KeepAlive(db)
	c := db.state
	statement, err := c.statement(sql, len(values))
	if err != nil {
		return 0, err
	}
	bound, err := bind(values)
	if err != nil {
		return 0, err
	}
	runner, ok := statement.(driver.StmtExecContext)
	if !ok {
		return 0, &Error{Message: "Internal error: the SQLite driver cannot run a prepared statement."}
	}
	result, err := runner.ExecContext(context.Background(), bound)
	if err != nil {
		return 0, c.fail(err)
	}
	c.remember(result)
	return c.changes, nil
}

// Changes is the number of rows changed by the most recent INSERT, UPDATE or DELETE
// (triggers excluded).
func (db *DB) Changes() int {
	defer runtime.KeepAlive(db)
	return db.state.changes
}

// LastInsertRowID is the rowid of the most recent successful INSERT on this connection.
func (db *DB) LastInsertRowID() int64 {
	defer runtime.KeepAlive(db)
	return db.state.lastInsertID
}

// Query runs a query and calls each for every row, in order. values may be nil. each must not
// run other statements on this DB and must not keep the Row: it is valid during the call only.
// An error returned by each ends the query and is returned as it is.
func (db *DB) Query(sql string, values []any, each func(row *Row) error) error {
	defer runtime.KeepAlive(db)
	c := db.state
	statement, err := c.statement(sql, len(values))
	if err != nil {
		return err
	}
	bound, err := bind(values)
	if err != nil {
		return err
	}
	querier, ok := statement.(driver.StmtQueryContext)
	if !ok {
		return &Error{Message: "Internal error: the SQLite driver cannot query a prepared statement."}
	}
	rows, err := querier.QueryContext(context.Background(), bound)
	if err != nil {
		return c.fail(err)
	}
	// Closing the rows resets the statement, which stays prepared. Also when each panics:
	// a statement left in the middle of its rows could not be run again.
	closed := false
	defer func() {
		if !closed {
			rows.Close()
		}
	}()
	row := &Row{values: make([]driver.Value, len(rows.Columns()))}
	for {
		err := rows.Next(row.values)
		if err == io.EOF {
			break
		}
		if err != nil {
			return c.fail(err)
		}
		row.column = 0
		if err := each(row); err != nil {
			if err == errStop {
				break
			}
			return err
		}
	}
	closed = true
	if err := rows.Close(); err != nil {
		return c.fail(err)
	}
	return nil
}

// Collect runs a query and returns what read makes of every row. values may be nil.
func Collect[T any](db *DB, sql string, values []any, read func(row *Row) T) ([]T, error) {
	var result []T
	err := db.Query(sql, values, func(row *Row) error {
		result = append(result, read(row))
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// First runs a query and returns what read makes of its first row. found is false when the
// query has no row.
func First[T any](db *DB, sql string, values []any, read func(row *Row) T) (value T, found bool, err error) {
	err = db.Query(sql, values, func(row *Row) error {
		value = read(row)
		found = true
		return errStop
	})
	if err != nil {
		var zero T
		return zero, false, err
	}
	return value, found, nil
}

// OptInt returns the first column of the first row as an integer, or nil when there is no row
// or the value is NULL.
func (db *DB) OptInt(sql string, values ...any) (*int64, error) {
	value, _, err := First(db, sql, values, func(row *Row) *int64 { return row.OptInt() })
	return value, err
}

// Int returns the first column of the first row as an integer, and 0 when there is no row or
// the value is NULL.
func (db *DB) Int(sql string, values ...any) (int64, error) {
	value, err := db.OptInt(sql, values...)
	if err != nil || value == nil {
		return 0, err
	}
	return *value, nil
}

// Exists reports whether the query returns at least one row.
func (db *DB) Exists(sql string, values ...any) (bool, error) {
	_, found, err := First(db, sql, values, func(*Row) struct{} { return struct{}{} })
	return found, err
}

// MARK: Transactions

// InTransaction reports whether a Snapshot or Transaction of this DB is running.
func (db *DB) InTransaction() bool {
	defer runtime.KeepAlive(db)
	return db.state.depth > 0
}

// Snapshot runs body in one read transaction (BEGIN ... COMMIT), so every query in it sees the
// same committed state even while another process writes. Readers never block writers in WAL
// mode. A call made while a snapshot or a transaction is open joins it.
func (db *DB) Snapshot(body func() error) error { return db.within("BEGIN", body) }

// Transaction runs body in one BEGIN IMMEDIATE transaction and commits when body returns nil.
// It rolls back when body returns an error or panics, or when the commit fails. A call made
// while a snapshot or a transaction is open joins it.
func (db *DB) Transaction(body func() error) error { return db.within("BEGIN IMMEDIATE", body) }

func (db *DB) within(begin string, body func() error) error {
	defer runtime.KeepAlive(db)
	c := db.state
	if c.depth > 0 {
		return body()
	}
	if err := db.Execute(begin); err != nil {
		return err
	}
	c.depth = 1
	finished := false
	defer func() {
		c.depth = 0
		if !finished {
			// The body failed or panicked, or the commit failed.
			_ = db.Execute("ROLLBACK")
		}
	}()
	if err := body(); err != nil {
		return err
	}
	if err := db.Execute("COMMIT"); err != nil {
		return err
	}
	finished = true
	return nil
}
