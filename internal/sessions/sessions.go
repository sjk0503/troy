// Package sessions is the registry of running `troy mcp` processes: who is still there. Each
// running server registers its agent label (for example "claude-code/a3f") as one file in the
// folder "sessions" next to the database and keeps an exclusive, non-blocking OS lock on that
// file for as long as it lives. The operating system drops the lock when the process ends,
// however it ends, so a file whose lock is free belongs to a session that is gone.
//
// A label is in one of three states: Live (file there, lock held), Ended (file there, lock free)
// and Unknown (no file: the app, the command line, an older Troy, another machine's label).
//
// The registry never makes a caller fail: for an in-memory database, an empty path, a folder
// that cannot be created or a file system without locks, it knows nothing (every state is
// Unknown) and registering succeeds without doing anything. The only error Register returns is
// ErrLive.
package sessions

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// State is what the registry knows about a label.
type State int

const (
	// Unknown: no file for the label (or the registry knows nothing).
	Unknown State = iota
	// Live: the file is there and a running process holds its lock.
	Live
	// Ended: the file is there and nobody holds its lock: the session is gone.
	Ended
)

// String is the name the web API and the text use: "unknown", "live" or "ended".
func (s State) String() string {
	switch s {
	case Live:
		return "live"
	case Ended:
		return "ended"
	default:
		return "unknown"
	}
}

// ErrLive is returned by Register when a live session already holds the label. The caller
// chooses another tag and registers again.
var ErrLive = errors.New("a running session holds this label")

// FolderName is the name of the registry's folder, next to the database file.
const FolderName = "sessions"

// DefaultMaxAge is how old a file without a lock gets before Sweep removes it (30 days).
const DefaultMaxAge = 30 * 24 * time.Hour

// How long Register keeps trying when the lock is taken. Probing a state takes a shared lock
// for a moment, so a starting session can find the lock busy without anyone holding the label.
var registerRetry = 250 * time.Millisecond

// errBusy is what the platform lock functions return when another holder has the lock.
var errBusy = errors.New("lock is held")

// Registry is the folder of session files. The zero value and a nil *Registry know nothing.
type Registry struct {
	// dir is the folder; empty when the registry knows nothing.
	dir string
	// host is written into the files this process registers (SetHost).
	host string
}

// Open is the registry that belongs to the database at databasePath: the folder "sessions"
// next to it. Nothing is created until Register. For ":memory:" or an empty path the registry
// knows nothing. A leading "~" is the home folder, as for the database itself.
func Open(databasePath string) *Registry {
	if databasePath == "" || databasePath == ":memory:" || !lockSupported {
		return &Registry{}
	}
	expanded := expandTilde(databasePath)
	if startsWithTilde(expanded) {
		// No home folder is known: a path relative to the working folder would be a guess.
		return &Registry{}
	}
	return &Registry{dir: filepath.Join(filepath.Dir(expanded), FolderName)}
}

// OpenFolder is a registry kept in dir itself. An empty dir knows nothing.
func OpenFolder(dir string) *Registry {
	if !lockSupported {
		return &Registry{}
	}
	return &Registry{dir: dir}
}

// Dir is the registry's folder; empty when it knows nothing.
func (r *Registry) Dir() string {
	if r == nil {
		return ""
	}
	return r.dir
}

// Enabled reports whether the registry has a folder to work in.
func (r *Registry) Enabled() bool { return r.Dir() != "" }

// Info is what a session file holds.
type Info struct {
	Label string `json:"label"`
	PID   int    `json:"pid"`
	// StartedAt: milliseconds since 1970.
	StartedAt int64 `json:"startedAt"`
	// Host is the client process that started the server, as the usage log writes it
	// ("pid@start", see usage.HostProcess); empty when it is not known. A hook the same client
	// runs finds its own session's labels by it (LabelsOfHost). Files written before the
	// session trail have none.
	Host string `json:"host,omitempty"`
}

// SetHost sets the client process written into the files this registry registers from now on.
func (r *Registry) SetHost(host string) {
	if r != nil {
		r.host = host
	}
}

// LabelsOfHost is every label whose file, live or ended, names host as the client process
// that started it, in the order of the file names. The session trail (`troy trail`) runs as a
// hook of the client, which knows nothing of Troy's labels: the client process is what the
// hook and the client's server have in common. Empty for an empty host.
func (r *Registry) LabelsOfHost(host string) []string {
	if !r.Enabled() || host == "" {
		return nil
	}
	entries, err := os.ReadDir(r.dir)
	if err != nil {
		return nil
	}
	var labels []string
	seen := map[string]bool{}
	for _, entry := range entries {
		if !entry.Type().IsRegular() || !isSessionFile(entry.Name()) {
			continue
		}
		data, err := os.ReadFile(filepath.Join(r.dir, entry.Name()))
		if err != nil {
			continue
		}
		var info Info
		if json.Unmarshal(data, &info) != nil || info.Host != host || info.Label == "" || seen[info.Label] {
			continue
		}
		seen[info.Label] = true
		labels = append(labels, info.Label)
	}
	return labels
}

// Session is one registration. Close it when the process ends cleanly; when the process ends
// any other way the operating system releases the lock all the same.
type Session struct {
	label string
	path  string
	file  *os.File
	// companion: the session holds a companion file of the label (Join), which Close removes.
	companion bool
}

// Label is the label the session was registered for.
func (s *Session) Label() string {
	if s == nil {
		return ""
	}
	return s.label
}

// Registered reports whether the session holds a file in the registry. False when the registry
// knows nothing or the file could not be written; such a session is harmless and Close does
// nothing.
func (s *Session) Registered() bool { return s != nil && s.file != nil }

// Close releases the lock and keeps the file, as proof that the session ended. Its modification
// time is set to now, so the proof lasts the sweep age from the end of the session. Calling
// Close again does nothing.
func (s *Session) Close() error {
	if s == nil || s.file == nil {
		return nil
	}
	now := time.Now()
	if s.companion {
		// The label's own file is the proof that the label ended; renew its age so the proof
		// lasts the sweep age from the end of the last holder.
		_ = os.Chtimes(mainPath(s.path), now, now)
		// Removed while still locked where the system allows it (Unix), else right after.
		removed := os.Remove(s.path) == nil
		unlockErr := unlock(s.file)
		closeErr := s.file.Close()
		s.file = nil
		if !removed {
			_ = os.Remove(s.path)
		}
		return errors.Join(unlockErr, closeErr)
	}
	_ = os.Chtimes(s.path, now, now)
	unlockErr := unlock(s.file)
	closeErr := s.file.Close()
	s.file = nil
	return errors.Join(unlockErr, closeErr)
}

// Register records that this process runs as label and holds the label's lock until Close or
// until the process ends. A label whose session ended is taken over. When a live session holds
// the label it returns ErrLive. Every other failure (no folder, a folder that cannot be created,
// a file that cannot be written) gives a session that is not registered and no error.
func (r *Registry) Register(label string) (*Session, error) {
	if !r.Enabled() {
		return &Session{label: label}, nil
	}
	if err := os.MkdirAll(r.dir, 0o700); err != nil {
		return &Session{label: label}, nil
	}
	return r.hold(label, filepath.Join(r.dir, FileName(label)), registerRetry)
}

// Join records that this process runs as label, like Register, but shares the label with
// other processes that run under it: a label set from outside (TROY_AGENT) may be given to
// several processes at once. The label is live while any of them runs and ends with the last.
// When nobody holds the label, Join holds the label's own file as Register does; when a live
// session holds it, Join holds a companion file of its own next to it, without waiting. Join
// never returns ErrLive.
func (r *Registry) Join(label string) (*Session, error) {
	if !r.Enabled() {
		return &Session{label: label}, nil
	}
	if err := os.MkdirAll(r.dir, 0o700); err != nil {
		return &Session{label: label}, nil
	}
	session, err := r.hold(label, filepath.Join(r.dir, FileName(label)), 0)
	if !errors.Is(err, ErrLive) {
		return session, err
	}
	// The label is held: take the first companion of this process that is free.
	for index := 0; index < 64; index++ {
		path := filepath.Join(r.dir, companionName(label, os.Getpid(), index))
		session, err := r.hold(label, path, registerRetry)
		if errors.Is(err, ErrLive) {
			continue
		}
		if session.Registered() {
			session.companion = true
		}
		return session, nil
	}
	return &Session{label: label}, nil
}

// hold opens the file at path, takes its exclusive lock and writes this process's Info into
// it. While the lock is busy it tries again until retry has passed, then returns ErrLive.
// Every other failure gives a session that is not registered and no error.
func (r *Registry) hold(label, path string, retry time.Duration) (*Session, error) {
	unregistered := &Session{label: label}
	data, err := json.Marshal(Info{Label: label, PID: os.Getpid(), StartedAt: time.Now().UnixMilli(), Host: r.host})
	if err != nil {
		return unregistered, nil
	}
	deadline := time.Now().Add(retry)
	for {
		file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
		if err != nil {
			return unregistered, nil
		}
		err = lockExclusive(file)
		if err == nil {
			// A sweep may have removed the file between the open and the lock: the lock is then
			// on a file nobody can see. Start over with the file at the path.
			if !samePath(file, path) {
				_ = unlock(file)
				_ = file.Close()
				if time.Now().After(deadline) {
					return unregistered, nil
				}
				continue
			}
			if file.Truncate(0) != nil {
				_ = unlock(file)
				_ = file.Close()
				return unregistered, nil
			}
			if _, err := file.WriteAt(data, 0); err != nil {
				_ = unlock(file)
				_ = file.Close()
				return unregistered, nil
			}
			return &Session{label: label, path: path, file: file}, nil
		}
		_ = file.Close()
		if !errors.Is(err, errBusy) {
			return unregistered, nil
		}
		if time.Now().After(deadline) {
			return nil, ErrLive
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// State tells whether label belongs to a live session, an ended one, or none the registry knows.
// It opens the label's file and asks for a shared lock without waiting; it never blocks and
// never disturbs the holder. It works from the process that holds the lock as well.
func (r *Registry) State(label string) State {
	if !r.Enabled() {
		return Unknown
	}
	file, err := os.Open(filepath.Join(r.dir, FileName(label)))
	if err != nil {
		return Unknown
	}
	lockErr := lockShared(file)
	if lockErr == nil {
		// Released explicitly: on Windows a lock left to the closing handle lingers for a while
		// and would make a registration at that moment find the label busy.
		_ = unlock(file)
	}
	_ = file.Close()
	state := decide(true, lockErr)
	if state == Ended && r.companionLive(label) {
		return Live
	}
	return state
}

// companionLive reports whether a process that joined the label holds a companion file of it.
func (r *Registry) companionLive(label string) bool {
	return r.companionLiveByPrefix(companionPrefix(label))
}

// decide is the state for a file that exists or not, given the outcome of a lock attempt.
func decide(exists bool, lockErr error) State {
	switch {
	case !exists:
		return Unknown
	case lockErr == nil:
		return Ended
	case errors.Is(lockErr, errBusy):
		return Live
	default:
		return Unknown
	}
}

// Read is what the label's file holds, and whether it could be read. The content is written
// when a session registers; a reader racing a registration may find it incomplete.
func (r *Registry) Read(label string) (Info, bool) {
	if !r.Enabled() {
		return Info{}, false
	}
	data, err := os.ReadFile(filepath.Join(r.dir, FileName(label)))
	if err != nil {
		return Info{}, false
	}
	var info Info
	if json.Unmarshal(data, &info) != nil {
		return Info{}, false
	}
	return info, true
}

// Sweep removes session files that nobody holds and that were last changed more than olderThan
// ago (DefaultMaxAge when a server starts). Files of live sessions and files that are not
// session files are left alone. It returns the number of files removed.
func (r *Registry) Sweep(olderThan time.Duration) int {
	if !r.Enabled() {
		return 0
	}
	entries, err := os.ReadDir(r.dir)
	if err != nil {
		return 0
	}
	cutoff := time.Now().Add(-olderThan)
	removed := 0
	for _, entry := range entries {
		if !entry.Type().IsRegular() || !isSessionFile(entry.Name()) {
			continue
		}
		info, err := entry.Info()
		if err != nil || !info.ModTime().Before(cutoff) {
			continue
		}
		// A label's own file stays while a process that joined the label runs.
		if label, ok := labelOfMainFile(entry.Name()); ok && r.companionLiveByPrefix(label) {
			continue
		}
		if sweepOne(filepath.Join(r.dir, entry.Name())) {
			removed++
		}
	}
	return removed
}

// sweepOne removes the file at path when nobody holds its lock. On Unix the file is removed
// while the lock is held, so a session starting at the same moment either finds the lock busy
// or notices that its file was replaced (Register checks). On Windows an open file cannot be
// removed, so the lock is released first; a session that opened the file in the meantime keeps
// the removal from happening.
func sweepOne(path string) bool {
	file, err := os.Open(path)
	if err != nil {
		return false
	}
	if lockExclusive(file) != nil {
		_ = file.Close()
		return false
	}
	if !samePath(file, path) {
		_ = unlock(file)
		_ = file.Close()
		return false
	}
	if os.Remove(path) == nil {
		_ = unlock(file)
		_ = file.Close()
		return true
	}
	_ = unlock(file)
	_ = file.Close()
	return os.Remove(path) == nil
}

// samePath reports whether the open file is still the file at path.
func samePath(file *os.File, path string) bool {
	opened, err := file.Stat()
	if err != nil {
		return false
	}
	current, err := os.Stat(path)
	if err != nil {
		return false
	}
	return os.SameFile(opened, current)
}

// MARK: File names

const (
	filePrefix = "s-"
	fileSuffix = ".json"
	// Longest encoded label kept as it is; longer ones are cut and get a hash.
	maxEncoded = 160
)

// FileName is the name of the file for label. It is safe on every file system and two labels
// never get the same name, also where names are compared without regard to case:
//
//   - lowercase ASCII letters, digits and "-" stay as they are;
//   - every other byte of the label's UTF-8 (uppercase letters, "/", ".", "_", spaces, non-ASCII)
//     becomes "_" and two lowercase hex digits, so "/" is "_2f" and "A" is "_41";
//   - the name starts with "s-" (never a Windows reserved name such as CON or NUL) and ends with
//     ".json" (never a trailing dot or space);
//   - an encoded label longer than 160 characters is cut to 160 and gets "~" and 32 hex digits of
//     its SHA-256 ("~" never appears in an encoded label, so these names meet no other).
func FileName(label string) string {
	const hexDigits = "0123456789abcdef"
	var b strings.Builder
	for i := 0; i < len(label); i++ {
		c := label[i]
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' {
			b.WriteByte(c)
			continue
		}
		b.WriteByte('_')
		b.WriteByte(hexDigits[c>>4])
		b.WriteByte(hexDigits[c&0x0f])
	}
	encoded := b.String()
	if len(encoded) > maxEncoded {
		sum := sha256.Sum256([]byte(label))
		encoded = encoded[:maxEncoded] + "~" + hex.EncodeToString(sum[:16])
	}
	return filePrefix + encoded + fileSuffix
}

// companionMark separates a label's encoded name from the number of a companion file. "~p"
// never appears in a name FileName makes ("~" is followed by hex digits there).
const companionMark = "~p"

// companionName is the name of the companion file a process that joined label holds: the
// label's file name with "~p", the process id, "-" and a number before ".json".
func companionName(label string, pid, index int) string {
	return companionPrefix(label) + strconv.Itoa(pid) + "-" + strconv.Itoa(index) + fileSuffix
}

// companionPrefix is how every companion file name of label starts.
func companionPrefix(label string) string {
	return strings.TrimSuffix(FileName(label), fileSuffix) + companionMark
}

// labelOfMainFile is the companion prefix for a label's own file name, and false for a
// companion file.
func labelOfMainFile(name string) (string, bool) {
	stem := strings.TrimSuffix(name, fileSuffix)
	if strings.Contains(stem, companionMark) {
		return "", false
	}
	return stem + companionMark, true
}

// companionLiveByPrefix is companionLive for a prefix companionPrefix made.
func (r *Registry) companionLiveByPrefix(prefix string) bool {
	entries, err := os.ReadDir(r.dir)
	if err != nil {
		return false
	}
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasPrefix(name, prefix) || !strings.HasSuffix(name, fileSuffix) {
			continue
		}
		file, err := os.Open(filepath.Join(r.dir, name))
		if err != nil {
			continue
		}
		lockErr := lockShared(file)
		if lockErr == nil {
			_ = unlock(file)
		}
		_ = file.Close()
		if errors.Is(lockErr, errBusy) {
			return true
		}
	}
	return false
}

// mainPath is the path of the label's own file for the path of one of its companion files.
func mainPath(companion string) string {
	dir, name := filepath.Split(companion)
	if index := strings.LastIndex(name, companionMark); index >= 0 {
		name = name[:index] + fileSuffix
	}
	return filepath.Join(dir, name)
}

// isSessionFile reports whether name looks like a name FileName makes.
func isSessionFile(name string) bool {
	if !strings.HasPrefix(name, filePrefix) || !strings.HasSuffix(name, fileSuffix) {
		return false
	}
	body := name[len(filePrefix) : len(name)-len(fileSuffix)]
	for i := 0; i < len(body); i++ {
		c := body[i]
		if !((c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' || c == '_' || c == '~') {
			return false
		}
	}
	return true
}

// MARK: Home folder

// homeDir is the folder "~" stands for, by the rule internal/core and internal/usage use: $HOME
// (on Windows %USERPROFILE%), and the account's home folder only when that is not set.
func homeDir() string {
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return home
	}
	if account, err := user.Current(); err == nil {
		return account.HomeDir
	}
	return ""
}

// startsWithTilde reports whether path is "~" or starts with "~/" (on Windows also "~\").
func startsWithTilde(path string) bool {
	return path == "~" || strings.HasPrefix(path, "~/") || (filepath.Separator == '\\' && strings.HasPrefix(path, `~\`))
}

// expandTilde expands a leading "~" to the home folder; the path is returned as it is when no
// home folder is known.
func expandTilde(path string) string {
	if !startsWithTilde(path) {
		return path
	}
	home := homeDir()
	if home == "" {
		return path
	}
	if path == "~" {
		return home
	}
	return filepath.Join(home, path[2:])
}
