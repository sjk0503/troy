package clients

import (
	"errors"
	"os"
	"sort"
	"strings"
	"testing"
)

// Windows' exchange is two steps (twoStepExchange), and ReplaceFileW itself is two renames with
// an instant in which nothing has the file's name. winModel plays them on memoryFS as
// Microsoft documents them, so every order of events is tried on every OS (findings of the
// first review and of the review of file replacement).

var (
	errMoveReplacement2 = errors.New("unable to move the replacement file to the file to be replaced (1177)")
	errSharing          = errors.New("the process cannot access the file because it is being used by another process")
	errNameTaken        = errors.New("cannot create a file when that file already exists")
)

type winModel struct {
	*memoryFS
	inGap      func()                      // runs between ReplaceFileW's two renames
	moveFails  func(from, to string) error // an error for a MoveFileEx, or nil
	heldOnCall int                         // the ReplaceFileW with this number (1 = first) fails held times
	held       int
	replaces   int
	moves      []string
}

func (w *winModel) replaceFileW(replaced, replacement, backup string) error {
	w.replaces++
	if w.replaces >= w.heldOnCall && w.heldOnCall > 0 && w.held > 0 {
		w.held--
		return errSharing // nothing changes
	}
	old, ok := w.files[replaced]
	if !ok {
		return &opError{kind: opNotExist, err: os.ErrNotExist}
	}
	w.files[backup] = old
	delete(w.files, replaced)
	if w.inGap != nil {
		w.inGap()
	}
	if _, taken := w.files[replaced]; taken {
		return errMoveReplacement2
	}
	w.files[replaced] = w.files[replacement]
	delete(w.files, replacement)
	return nil
}

func (w *winModel) moveFile(from, to string, replace bool) error {
	if w.moveFails != nil {
		if err := w.moveFails(from, to); err != nil {
			return err
		}
	}
	if _, taken := w.files[to]; taken && !replace {
		return errNameTaken
	}
	w.moves = append(w.moves, from+" -> "+to)
	w.files[to] = w.files[from]
	delete(w.files, from)
	return nil
}

func (w *winModel) exchange(file, spare string, strict bool) error {
	steps := twoStepExchange{
		replace:   w.replaceFileW,
		halfWay:   func(err error) bool { return errors.Is(err, errMoveReplacement2) },
		classify:  func(err error) error { return &opError{kind: kindOf(err), err: err} },
		move:      func(from, to string) error { return w.moveFile(from, to, true) },
		fill:      func(from, to string) error { return w.moveFile(from, to, false) },
		taken:     func(err error) bool { return errors.Is(err, errNameTaken) },
		retryable: func(err error) bool { return errors.Is(err, errSharing) },
		pause:     func() {},
	}
	return steps.exchange(file, spare)
}

const settingsPath = "/s/settings.json"

func newWinModel(content string) (*winModel, *memoryFS) {
	m := newMemoryFS()
	m.files[settingsPath] = []byte(content)
	return &winModel{memoryFS: m}, m
}

func nameEnding(m *memoryFS, suffix string) string {
	names := m.names()
	sort.Strings(names)
	for _, name := range names {
		if strings.HasSuffix(name, suffix) {
			return name
		}
	}
	return ""
}

// The usual case on the model: one ReplaceFileW and one rename, nothing left over.
func TestTwoStepTheUsualCase(t *testing.T) {
	w, m := newWinModel("old")
	if err := replaceFile(w, settingsPath, []byte("troys"), []byte("old"), true, "settings.json", true, nil); err != nil {
		t.Fatal(err)
	}
	if string(m.files[settingsPath]) != "troys" || string(m.files[settingsPath+".troy-backup"]) != "old" || len(m.files) != 2 {
		t.Errorf("%v", m.names())
	}
}

// Review of file replacement, 1 (high): a save by the client in ReplaceFileW's gap is not
// overwritten by the old file going back; the reply names where the old content is.
func TestTwoStepPutBackDoesNotReplaceAFileThatAppeared(t *testing.T) {
	w, m := newWinModel("old")
	w.inGap = func() { m.files[settingsPath] = []byte("the client's save") }
	err := replaceFile(w, settingsPath, []byte("troys"), []byte("old"), true, "settings.json", true, nil)
	if got := string(m.files[settingsPath]); got != "the client's save" {
		t.Errorf("the client's save is gone: the file holds %q", got)
	}
	kept := nameEnding(m, "-x")
	if kept == "" || string(m.files[kept]) != "old" {
		t.Fatalf("the old content is not kept: %v", m.names())
	}
	if err == nil || err.Error() != "settings.json changed while Troy was editing it. Nothing was written; what it held before is kept as "+kept+"." {
		t.Errorf("reply %v", err)
	}
	if nameEnding(m, "-0") != "" {
		t.Error("Troy's spare is left")
	}
}

// The same in the exchange back: the client saved after Troy read the file, and again in the
// gap of the ReplaceFileW that puts its first save back. Both saves are kept and named.
func TestTwoStepPutBackDoesNotReplaceAFileThatAppearedInTheExchangeBack(t *testing.T) {
	w, m := newWinModel("save 1")
	calls := 0
	w.inGap = func() {
		calls++
		if calls == 2 {
			m.files[settingsPath] = []byte("save 2")
		}
	}
	err := replaceFile(w, settingsPath, []byte("troys"), []byte("old"), true, "settings.json", false, nil)
	if got := string(m.files[settingsPath]); got != "save 2" {
		t.Errorf("the file holds %q", got)
	}
	spare, kept := nameEnding(m, "-0"), nameEnding(m, "-x")
	if string(m.files[spare]) != "save 1" || string(m.files[kept]) != "troys" {
		t.Errorf("files %v", m.names())
	}
	if err == nil || !strings.Contains(err.Error(), "the client's latest save is in place, and what was there before it is kept as "+kept+".") || !strings.Contains(err.Error(), spare) {
		t.Errorf("reply %v", err)
	}
}

// When the old file cannot get its name back for another reason, the reply says that nothing
// is at the name and where the content is.
func TestTwoStepNothingAtTheName(t *testing.T) {
	w, m := newWinModel("old")
	w.inGap = func() { m.files[settingsPath] = []byte("x") }
	w.moveFails = func(from, to string) error {
		if to == settingsPath {
			delete(m.files, settingsPath) // the name is free again, but the move fails
			return os.ErrPermission
		}
		return nil
	}
	err := replaceFile(w, settingsPath, []byte("troys"), []byte("old"), true, "settings.json", true, nil)
	kept := nameEnding(m, "-x")
	if m.exists(settingsPath) || string(m.files[kept]) != "old" {
		t.Errorf("files %v", m.names())
	}
	if err == nil || err.Error() != "settings.json could not be written, and nothing is at its name now: what it held is kept as "+kept+" (Permission denied)." {
		t.Errorf("reply %v", err)
	}
}

// Review of file replacement, 2: ReplaceFileW that fails for a moment (the client still has
// the file it just saved open) is tried again, also in the exchange back.
func TestTwoStepReplaceFileIsTriedAgain(t *testing.T) {
	w, m := newWinModel("the client's save")
	w.heldOnCall, w.held = 2, 3
	err := replaceFile(w, settingsPath, []byte("troys"), []byte("old"), true, "settings.json", false, nil)
	if got := string(m.files[settingsPath]); got != "the client's save" {
		t.Errorf("the file holds %q: %v", got, err)
	}
	if err == nil || !strings.HasPrefix(err.Error(), "settings.json changed while Troy was editing it. Nothing was written; try again.") {
		t.Errorf("reply %v", err)
	}
	// In the first exchange too.
	w, m = newWinModel("old")
	w.heldOnCall, w.held = 1, 2
	if err := replaceFile(w, settingsPath, []byte("troys"), []byte("old"), true, "settings.json", true, nil); err != nil || string(m.files[settingsPath]) != "troys" {
		t.Errorf("first exchange: %v %v", err, m.names())
	}
}

// Review of file replacement, 3: the rename after ReplaceFileW fails. What came out is read
// where it is and compared, and the reply says what is on disk in that round.
func TestTwoStepSecondStepFails(t *testing.T) {
	failRename := func(w *winModel, exchange int) {
		count := 0
		w.moveFails = func(from, to string) error {
			if strings.HasSuffix(from, "-x") && strings.HasSuffix(to, "-0") {
				count++
				if count == exchange {
					return os.ErrPermission
				}
			}
			return nil
		}
	}
	// First exchange, the file held what Troy read: the edit is complete.
	w, m := newWinModel("old")
	failRename(w, 1)
	if err := replaceFile(w, settingsPath, []byte("troys"), []byte("old"), true, "settings.json", true, nil); err != nil {
		t.Errorf("complete edit: %v", err)
	}
	if string(m.files[settingsPath]) != "troys" || string(m.files[settingsPath+".troy-backup"]) != "old" || len(m.files) != 2 {
		t.Errorf("complete edit: %v", m.names())
	}
	// First exchange, the client had saved: its save is named as such.
	w, m = newWinModel("the client's save")
	failRename(w, 1)
	err := replaceFile(w, settingsPath, []byte("troys"), []byte("old"), true, "settings.json", true, nil)
	kept := nameEnding(m, "-x")
	if string(m.files[settingsPath]) != "troys" || string(m.files[kept]) != "the client's save" {
		t.Errorf("files %v", m.names())
	}
	if err == nil || err.Error() != "settings.json changed while Troy was editing it, and Troy's version could not be taken out again: it is in place, and what the client saved is kept as "+kept+" (Permission denied)." {
		t.Errorf("reply %v", err)
	}
	// The exchange back: the client's save is in place again and Troy's version is not kept.
	w, m = newWinModel("the client's save")
	failRename(w, 2)
	err = replaceFile(w, settingsPath, []byte("troys"), []byte("old"), true, "settings.json", true, nil)
	if string(m.files[settingsPath]) != "the client's save" || nameEnding(m, "-x") != "" {
		t.Errorf("files %v", m.names())
	}
	copyName := nameEnding(m, "-1")
	if err == nil || !strings.HasPrefix(err.Error(), "settings.json changed while Troy was editing it. Nothing was written; try again. What the client saved meanwhile is kept as "+copyName+".") {
		t.Errorf("reply %v", err)
	}
	for _, name := range m.names() {
		if strings.Contains(string(m.files[name]), "troys") {
			t.Errorf("Troy's version is left as %s", name)
		}
	}
}

// failingCopies is winModel on a volume that takes no new file (a full disk): renames still
// work, but a copy of a save cannot be written.
type failingCopies struct{ *winModel }

func (failingCopies) writeNew(path string, data []byte) error { return os.ErrPermission }

// Review 3, 1: the rename after ReplaceFileW fails in the third exchange, which put the
// client's latest save in place. What came out is the client's earlier save, not Troy's
// version: it is removed only once its copy is written, and kept and named otherwise.
func TestTwoStepHalfExchangeKeepsAnEarlierSaveUntilItsCopyIsWritten(t *testing.T) {
	run := func(copiesFail bool) (*memoryFS, error) {
		w, m := newWinModel("save 1")
		exchanges := 0
		w.moveFails = func(from, to string) error {
			if strings.HasSuffix(from, "-x") && strings.HasSuffix(to, "-0") {
				exchanges++
				if exchanges == 3 {
					return os.ErrPermission
				}
			}
			return nil
		}
		calls := 0
		exchanged := func() {
			calls++
			if calls == 1 {
				m.files[settingsPath] = []byte("save 2")
			}
		}
		var fs replaceFS = w
		if copiesFail {
			fs = failingCopies{w}
		}
		err := replaceFile(fs, settingsPath, []byte("troys"), []byte("old"), true, "settings.json", true, exchanged)
		return m, err
	}

	m, err := run(true)
	if got := string(m.files[settingsPath]); got != "save 2" {
		t.Errorf("the file holds %q", got)
	}
	kept := nameEnding(m, "-x")
	if kept == "" || string(m.files[kept]) != "save 1" {
		t.Fatalf("save 1 is gone: files %v, reply %v", m.names(), err)
	}
	if err == nil || err.Error() != "settings.json changed more than once while Troy was editing it, so Troy stepped back. The file may miss something from the client's earlier saves. What the client saved meanwhile is kept as "+kept+". Not every copy could be written." {
		t.Errorf("reply %v", err)
	}

	// With the copies written, the earlier save is not left twice.
	m, err = run(false)
	copy1, copy2 := nameEnding(m, "-1"), nameEnding(m, "-2")
	if string(m.files[settingsPath]) != "save 2" || string(m.files[copy1]) != "save 1" || string(m.files[copy2]) != "save 2" || len(m.files) != 3 {
		t.Errorf("files %v", m.names())
	}
	if err == nil || err.Error() != "settings.json changed more than once while Troy was editing it, so Troy stepped back. The file may miss something from the client's earlier saves. What the client saved meanwhile is kept as "+copy1+", "+copy2+"." {
		t.Errorf("reply %v", err)
	}
}
