package clients

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"strconv"
	"strings"
)

// opKind sorts the errors of the file operations replace builds on.
type opKind int

const (
	opOther opKind = iota
	// The file to exchange with is not there (ENOENT).
	opNotExist
	// A file is there already where none was expected (EEXIST).
	opExist
	// The volume cannot do this in one step (ENOTSUP, EINVAL from renameat2, ...).
	opUnsupported
)

type opError struct {
	kind opKind
	err  error
}

func (e *opError) Error() string { return e.err.Error() }
func (e *opError) Unwrap() error { return e.err }

func kindOf(err error) opKind {
	var op *opError
	if errors.As(err, &op) {
		return op.kind
	}
	return opOther
}

// reason is an error as a sentence part, capitalised as strerror writes it on macOS and
// without a period of its own: Windows ends its messages with one ("Access is denied."), and
// every sentence a reason goes into ends with its own.
func reason(err error) string {
	var op *opError
	if errors.As(err, &op) {
		err = op.err
	}
	text := strings.TrimSuffix(strings.TrimSpace(err.Error()), ".")
	if text == "" {
		return text
	}
	return strings.ToUpper(text[:1]) + text[1:]
}

// replaceFS is what replace needs from the file system. Each operating system has its own
// (replace_darwin.go, replace_linux.go, replace_windows.go); tests use one in memory to play
// every order of events on every system.
type replaceFS interface {
	// newSpare creates spare holding data. When like is not empty, spare is to take like's
	// place: it gets like's mode and, where the system has them, its access rules, and
	// accessOK says whether those rules are now exactly like's, neither less nor more.
	newSpare(spare string, data []byte, like string) (accessOK bool, err error)
	// exchange trades file and spare in one step, so that file holds what spare held and spare
	// what file held. strict asks that the file keep exactly its access rules.
	exchange(file, spare string, strict bool) error
	// moveNew renames spare to file in one step, only when nothing is at file.
	moveNew(spare, file string) error
	// read is the content of a file, and whether it could be read.
	read(path string) ([]byte, bool)
	// exists reports whether something is at path.
	exists(path string) bool
	// rename renames a file, replacing what is at to.
	rename(from, to string) error
	// writeNew writes a new file readable by its owner only; it fails when path is taken.
	writeNew(path string, data []byte) error
	// writeAtomic writes path through a temporary file and a rename, with mode.
	writeAtomic(path string, data []byte, mode os.FileMode) error
	// mode is the permission bits of the file at path, and whether it could be read.
	mode(path string) (os.FileMode, bool)
	// remove removes a file Troy made and reports whether it is gone. A file that was given
	// the old file's access list has that list taken off first: a list that denies delete
	// would otherwise keep it there (macOS).
	remove(path string) bool
}

// newTag is eight characters to tell this edit's files apart, like the start of a UUID.
func newTag() string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return strings.ToUpper(hex.EncodeToString(b[:]))
}

// spareHolds is what the spare file holds when Troy steps back.
type spareHolds int

const (
	spareTroysVersion spareHolds = iota
	spareSavedElsewhere
	spareOnlyCopy
)

// replaceFile puts data in place of file, which held expected when Troy read it (existed false:
// no file).
//
// Comparing the file and then writing it would leave a moment in which a save by the client
// is overwritten. Instead the new file and the old one trade places in a single step of the
// file system, and what came out is compared afterwards. When it is not what was read, the
// client saved in between, and its version goes back the same way.
//
// A client cannot be locked out of its own file, so one gap is left: for the instant
// between the exchange and the exchange back, Troy's version is what a reader finds, and a
// client that reads it then may save on top of it, during the exchanges or after them.
// The rule that covers it: once the client has saved in between, a copy of every save of
// its that came out of an exchange is kept next to the file, and the error names them.
//
// strict is for a file the person's permissions and other tools' entries live in (a hooks
// file): where the two files cannot trade places in one step nothing is written, instead of
// falling back to compare-then-rename, and the file's access rules go to the new file or
// nothing is written either.
//
// exchanged is called after every exchange (tests use it to play the client).
//
// replaceFile is replaceFileNoted without the note.
func replaceFile(fs replaceFS, file string, data, expected []byte, existed bool, shown string, strict bool, exchanged func()) error {
	_, err := replaceFileNoted(fs, file, data, expected, existed, shown, strict, exchanged)
	return err
}

// backupNote is the sentence a successful replacement adds to its reply when the previous
// content could not be given the backup name: kept is the file that holds it.
func backupNote(shown, kept, backup string, err error) string {
	var link *os.LinkError
	if errors.As(err, &link) {
		err = link.Err
	}
	return "What " + shown + " held before is kept as " + kept + "; it could not take the name " + backup + " (" + reason(err) + ")."
}

// replaceFileNoted is replaceFile that also returns a note for the reply when the edit
// succeeded but what the file held before is not at `<name>.troy-backup`: the old file
// stays under the name it came out with, and the note names it (empty: nothing to say).
func replaceFileNoted(fs replaceFS, file string, data, expected []byte, existed bool, shown string, strict bool, exchanged func()) (note string, result error) {
	if exchanged == nil {
		exchanged = func() {}
	}
	changed := failure(shown + " changed while Troy was editing it. Nothing was written; try again.")
	noExchange := failure(shown + " is on a volume where two files cannot trade places in one step, so Troy will not edit it: a save by the client at that moment would be lost.")

	// The spare file is number 0 and the kept saves are 1, 2, ...: names of one length, so a
	// folder that took the name of the spare file takes theirs too.
	tag := newTag()
	side := func(number int) string { return file + ".troy-" + tag + "-" + strconv.Itoa(number) }
	spare := side(0)
	like := ""
	if existed {
		like = file
	}
	accessOK, err := fs.newSpare(spare, data, like)
	if err != nil {
		return "", failure(shown + " could not be written: its folder does not take a new file next to it.")
	}
	spareIsDisposable := true
	defer func() {
		// A spare that cannot be removed is named in the reply, so that it is not a copy of the
		// settings left next to them without a word.
		if spareIsDisposable && !fs.remove(spare) && result != nil {
			result = failure(result.Error() + " Troy's spare file " + spare + " could not be removed.")
		}
	}()

	if !existed {
		// There was no file. Refuse to replace one that has appeared since.
		err := fs.moveNew(spare, file)
		if err == nil {
			return "", nil
		}
		switch kindOf(err) {
		case opExist:
			return "", changed
		case opUnsupported:
			if strict {
				return "", noExchange
			}
			return "", replaceByRename(fs, file, data, nil, false, shown)
		}
		return "", failure(shown + " could not be written: " + reason(err) + ".")
	}
	// The new file gets the access list of the one it replaces and nothing else: what was
	// set on the file itself would stay behind with the old file, and what the folder hands
	// to new files (the old one may be older than that rule) would let others read it.
	if !accessOK && strict {
		return "", failure(shown + " has access rules that could not be carried over, so Troy will not replace it.")
	}

	inPlace, inPlaceKnown := expected, true // what the file is believed to hold
	arriving := data                        // what the spare file holds; the next exchange puts it in place
	var unseen [][]byte                     // saves by the client that came out of an exchange, oldest first

	// steppedBackAt is a failure that says where the client's saves in versions are kept. They
	// are written only now, so that Troy's version is not in place for longer than the
	// exchanges take. cameOut is where what the last exchange displaced is: the spare file, or
	// where a half exchange left it (Windows); holds says what that is. A file other than the
	// spare is removed here, and only once nothing it may be the last copy of is missing.
	steppedBackAt := func(text string, versions [][]byte, cameOut string, holds spareHolds) error {
		var names []string
		missing := false
		for index, version := range versions {
			name := side(index + 1)
			if fs.writeNew(name, version) == nil {
				names = append(names, name)
			} else {
				missing = true
			}
		}
		if holds == spareOnlyCopy || (holds == spareSavedElsewhere && missing) {
			if cameOut == spare {
				spareIsDisposable = false
			}
			names = append(names, cameOut)
		} else if cameOut != spare {
			fs.remove(cameOut)
		}
		message := text
		if len(names) > 0 {
			message = text + " What the client saved meanwhile is kept as " + strings.Join(names, ", ") + "."
		}
		if missing {
			message += " Not every copy could be written."
		}
		return failure(message)
	}
	steppedBack := func(text string, versions [][]byte, holds spareHolds) error {
		return steppedBackAt(text, versions, spare, holds)
	}
	allButLast := func(list [][]byte) [][]byte {
		if len(list) == 0 {
			return list
		}
		return list[:len(list)-1]
	}

	// afterHalfExchange answers for an exchange that stopped between its two steps (Windows):
	// it reads what came out where the exchange left it, compares it as a whole exchange's
	// result is compared, and says what is on disk in this round.
	afterHalfExchange := func(half *halfExchange, round int) error {
		cause := " (" + reason(half.cause) + ")"
		switch {
		case half.exchanged:
			// The file holds what the spare held; what came out is at half.at, not at the spare's name.
			displaced, readable := fs.read(half.at)
			same := readable && bytes.Equal(displaced, inPlace)
			if round == 0 && same {
				// The edit is complete; only the old file did not get the spare's name. If it
				// cannot take the backup name either, it stays where it is and the note says so.
				if err := fs.rename(half.at, file+".troy-backup"); err != nil {
					note = backupNote(shown, half.at, file+".troy-backup", err)
				}
				return nil
			}
			if round == 0 {
				// The client saved after Troy read the file. Troy's version, which lacks that
				// save, is in place, and the save could not be exchanged back.
				return failure(shown + " changed while Troy was editing it, and Troy's version could not be taken out again: it is in place, and what the client saved is kept as " + half.at + cause + ".")
			}
			if same {
				// An exchange back that put the client's save in place; what came out is what
				// Troy had put there: its own version in round 1, which goes, and an earlier
				// save of the client after that, which goes only once its copy is written.
				if round == 1 {
					return steppedBackAt(changed.Error(), unseen, half.at, spareTroysVersion)
				}
				return steppedBackAt(shown+" changed more than once while Troy was editing it, so Troy stepped back. The file may miss something from the client's earlier saves.",
					unseen, half.at, spareSavedElsewhere)
			}
			return steppedBack(shown+" kept changing while Troy was editing it: an earlier save of the client is in place, and its latest is kept as "+half.at+cause+".",
				unseen, spareTroysVersion)
		case half.taken:
			// A file took the name in the instant between the two steps: a save by the client.
			// It stays; what was in its place before is at half.at.
			if round == 0 {
				return failure(shown + " changed while Troy was editing it. Nothing was written; what it held before is kept as " + half.at + ".")
			}
			return steppedBack(shown+" changed while Troy was editing it: the client's latest save is in place, and what was there before it is kept as "+half.at+".",
				allButLast(unseen), spareOnlyCopy)
		default:
			text := shown + " could not be written, and nothing is at its name now: what it held is kept as " + half.at + cause + "."
			if round == 0 {
				return failure(text)
			}
			return steppedBack(text, allButLast(unseen), spareOnlyCopy)
		}
	}

	for round := 0; round < 6; round++ {
		if err := fs.exchange(file, spare, strict); err != nil {
			var half *halfExchange
			if errors.As(err, &half) {
				err := afterHalfExchange(half, round)
				return note, err
			}
			if round > 0 {
				// The client's newest save is in the spare file and could not go back in place.
				return "", steppedBack(shown+" changed while Troy was editing it and could not be restored ("+reason(err)+").",
					allButLast(unseen), spareOnlyCopy)
			}
			switch kindOf(err) {
			case opNotExist:
				return "", changed
			case opUnsupported:
				if strict {
					return "", noExchange
				}
				return "", replaceByRename(fs, file, data, expected, true, shown)
			}
			return "", failure(shown + " could not be written: " + reason(err) + ".")
		}
		exchanged()
		// The spare file now holds whatever the exchange displaced.
		displaced, readable := fs.read(spare)
		if readable == inPlaceKnown && bytes.Equal(displaced, inPlace) {
			if round == 0 {
				// The file Troy read made way for the new one. It becomes the backup; if it
				// cannot take that name it stays under its spare name rather than being lost,
				// and the note names it, so that a person looking for it finds it.
				if err := fs.rename(spare, file+".troy-backup"); err != nil {
					spareIsDisposable = false
					return backupNote(shown, spare, file+".troy-backup", err), nil
				}
				return "", nil
			}
			// What came out is what Troy had put there: its own version in round 1, an earlier
			// save of the client after that. The client's latest save is in place again. The
			// copies stay even so: the client may have read Troy's version in the meantime.
			if round == 1 {
				return "", steppedBack(changed.Error(), unseen, spareTroysVersion)
			}
			return "", steppedBack(shown+" changed more than once while Troy was editing it, so Troy stepped back. The file may miss something from the client's earlier saves.",
				unseen, spareSavedElsewhere)
		}
		// A save Troy had not seen. It goes back in place with the next exchange.
		if !readable {
			displaced = []byte{}
		}
		unseen = append(unseen, displaced)
		inPlace, inPlaceKnown = arriving, true
		arriving = displaced
	}
	return "", steppedBack(shown+" kept changing while Troy was editing it, so Troy stepped back.", allButLast(unseen), spareOnlyCopy)
}

// replaceByRename is for volumes without an atomic exchange: compare, then rename over the
// file. A save by the client in the instant between the two is still lost there.
func replaceByRename(fs replaceFS, file string, data, expected []byte, existed bool, shown string) error {
	current, readable := fs.read(file)
	same := (readable && existed && bytes.Equal(current, expected)) || (!readable && !existed && !fs.exists(file))
	if !same {
		return failure(shown + " changed while Troy was editing it. Nothing was written; try again.")
	}
	// The backup is a copy of the file and gets its mode, so a file only its owner could read
	// does not leave a copy everyone can read (the exchange keeps the old file itself as the
	// backup, mode and all). A new file is readable by its owner only, as a new file is on the
	// exchange path (the spare file is made with 0600).
	mode := os.FileMode(0o600)
	if existed {
		if old, ok := fs.mode(file); ok {
			mode = old
		}
		if err := fs.writeAtomic(file+".troy-backup", expected, mode); err != nil {
			return failure(shown + " could not be written: " + reason(err) + ".")
		}
	}
	if err := fs.writeAtomic(file, data, mode); err != nil {
		return failure(shown + " could not be written: " + reason(err) + ".")
	}
	return nil
}

// twoStepExchange is the exchange where the system has none (Windows): replace (ReplaceFileW)
// puts spare's content in place of file and leaves file's old content under backup, and move
// then gives the backup the spare's name. Afterwards file and spare have traded contents, as
// after renamex_np with RENAME_SWAP, but in two steps, and ReplaceFileW itself is two renames
// ("combines several steps within a single function"), with an instant in which nothing has
// the file's name.
//
//   - A step that fails for a moment (ERROR_SHARING_VIOLATION while the client still has its
//     file open, ERROR_ACCESS_DENIED, ERROR_LOCK_VIOLATION) is tried again. ReplaceFileW
//     changes no name when it fails that way, so trying it again is safe, and it matters
//     most in the exchange back, where the replacement is the file the client just saved.
//   - When the rename after ReplaceFileW cannot be done the exchange has still happened: the
//     error is a halfExchange that says where what came out is, so that it is compared like
//     the result of a whole exchange.
//   - ERROR_UNABLE_TO_MOVE_REPLACEMENT_2 (1177) leaves the old file under the backup name.
//     Microsoft does not say the file's name is free then, and the usual cause is a program
//     that created a file there in that instant: the client saving. So the old file is put
//     back only into a free name (MoveFileEx without MOVEFILE_REPLACE_EXISTING); a file that
//     took the name is the client's and stays, and the reply names where the old content is.
type twoStepExchange struct {
	replace   func(file, spare, backup string) error // ReplaceFileW, its error as it came
	halfWay   func(error) bool                       // the error is 1177
	classify  func(error) error                      // an error of replace as an opError
	move      func(from, to string) error            // MoveFileEx with MOVEFILE_REPLACE_EXISTING
	fill      func(from, to string) error            // MoveFileEx without it: only into a free name
	taken     func(error) bool                       // fill found the name taken
	retryable func(error) bool
	pause     func()
}

// halfExchange is an exchange that stopped between its two steps.
type halfExchange struct {
	// at holds what was at the file's name before this exchange.
	at string
	// exchanged: the file holds what the spare held (only the rename of at to the spare's
	// name failed). taken: the file was not replaced, and a file another program created
	// holds its name. Neither: nothing is at the file's name.
	exchanged, taken bool
	cause            error
}

func (h *halfExchange) Error() string { return "the exchange stopped half way: " + h.cause.Error() }

// stepsTried is how often a step is tried before it is given up.
const stepsTried = 20

func (t twoStepExchange) again(step func() error) error {
	var err error
	for attempt := 0; attempt < stepsTried; attempt++ {
		if err = step(); err == nil || !t.retryable(err) {
			return err
		}
		t.pause()
	}
	return err
}

func (t twoStepExchange) exchange(file, spare string) error {
	// A name of the spare's length: the spare's name ends in "-0".
	backup := spare[:len(spare)-1] + "x"
	if err := t.again(func() error { return t.replace(file, spare, backup) }); err != nil {
		if !t.halfWay(err) {
			return t.classify(err)
		}
		back := t.again(func() error { return t.fill(backup, file) })
		switch {
		case back == nil:
			// The old file has its name again and the spare is where it was: nothing changed.
			return &opError{kind: opOther, err: err}
		case t.taken(back):
			return &halfExchange{at: backup, taken: true, cause: err}
		}
		return &halfExchange{at: backup, cause: back}
	}
	if err := t.again(func() error { return t.move(backup, spare) }); err != nil {
		return &halfExchange{at: backup, exchanged: true, cause: err}
	}
	return nil
}
