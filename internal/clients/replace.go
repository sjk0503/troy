package clients

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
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
	// The exchange happened only in part (Windows, where it takes two steps): the error says
	// where the content that came out of the file is. Nothing is to be removed or compared.
	opStranded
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

// reason is an error as a sentence part, capitalised as strerror writes it on macOS.
func reason(err error) string {
	var op *opError
	if errors.As(err, &op) {
		err = op.err
	}
	text := err.Error()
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
	// writeAtomic writes path through a temporary file and a rename.
	writeAtomic(path string, data []byte) error
	// remove removes a file, ignoring errors.
	remove(path string)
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
func replaceFile(fs replaceFS, file string, data, expected []byte, existed bool, shown string, strict bool, exchanged func()) error {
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
		return failure(shown + " could not be written: its folder does not take a new file next to it.")
	}
	spareIsDisposable := true
	defer func() {
		if spareIsDisposable {
			fs.remove(spare)
		}
	}()

	if !existed {
		// There was no file. Refuse to replace one that has appeared since.
		err := fs.moveNew(spare, file)
		if err == nil {
			return nil
		}
		switch kindOf(err) {
		case opExist:
			return changed
		case opUnsupported:
			if strict {
				return noExchange
			}
			return replaceByRename(fs, file, data, nil, false, shown)
		}
		return failure(shown + " could not be written: " + reason(err) + ".")
	}
	// The new file gets the access list of the one it replaces and nothing else: what was
	// set on the file itself would stay behind with the old file, and what the folder hands
	// to new files (the old one may be older than that rule) would let others read it.
	if !accessOK && strict {
		return failure(shown + " has access rules that could not be carried over, so Troy will not replace it.")
	}

	inPlace, inPlaceKnown := expected, true // what the file is believed to hold
	arriving := data                        // what the spare file holds; the next exchange puts it in place
	var unseen [][]byte                     // saves by the client that came out of an exchange, oldest first

	// steppedBack is a failure that says where the client's saves in versions are kept. They
	// are written only now, so that Troy's version is not in place for longer than the
	// exchanges take.
	steppedBack := func(text string, versions [][]byte, holds spareHolds) error {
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
			spareIsDisposable = false
			names = append(names, spare)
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
	allButLast := func(list [][]byte) [][]byte {
		if len(list) == 0 {
			return list
		}
		return list[:len(list)-1]
	}

	for round := 0; round < 6; round++ {
		if err := fs.exchange(file, spare, strict); err != nil {
			if kindOf(err) == opStranded {
				return steppedBack(shown+" was not edited to the end: "+err.Error()+".", unseen, spareTroysVersion)
			}
			if round > 0 {
				// The client's newest save is in the spare file and could not go back in place.
				return steppedBack(shown+" changed while Troy was editing it and could not be restored ("+reason(err)+").",
					allButLast(unseen), spareOnlyCopy)
			}
			switch kindOf(err) {
			case opNotExist:
				return changed
			case opUnsupported:
				if strict {
					return noExchange
				}
				return replaceByRename(fs, file, data, expected, true, shown)
			}
			return failure(shown + " could not be written: " + reason(err) + ".")
		}
		exchanged()
		// The spare file now holds whatever the exchange displaced.
		displaced, readable := fs.read(spare)
		if readable == inPlaceKnown && bytes.Equal(displaced, inPlace) {
			if round == 0 {
				// The file Troy read made way for the new one. It becomes the backup; if it
				// cannot take that name it stays under its spare name rather than being lost.
				if fs.rename(spare, file+".troy-backup") != nil {
					spareIsDisposable = false
				}
				return nil
			}
			// What came out is what Troy had put there: its own version in round 1, an earlier
			// save of the client after that. The client's latest save is in place again. The
			// copies stay even so: the client may have read Troy's version in the meantime.
			if round == 1 {
				return steppedBack(changed.Error(), unseen, spareTroysVersion)
			}
			return steppedBack(shown+" changed more than once while Troy was editing it, so Troy stepped back. The file may miss something from the client's earlier saves.",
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
	return steppedBack(shown+" kept changing while Troy was editing it, so Troy stepped back.", allButLast(unseen), spareOnlyCopy)
}

// replaceByRename is for volumes without an atomic exchange: compare, then rename over the
// file. A save by the client in the instant between the two is still lost there.
func replaceByRename(fs replaceFS, file string, data, expected []byte, existed bool, shown string) error {
	current, readable := fs.read(file)
	same := (readable && existed && bytes.Equal(current, expected)) || (!readable && !existed && !fs.exists(file))
	if !same {
		return failure(shown + " changed while Troy was editing it. Nothing was written; try again.")
	}
	if existed {
		if err := fs.writeAtomic(file+".troy-backup", expected); err != nil {
			return failure(shown + " could not be written: " + reason(err) + ".")
		}
	}
	if err := fs.writeAtomic(file, data); err != nil {
		return failure(shown + " could not be written: " + reason(err) + ".")
	}
	return nil
}

// twoStepExchange is the exchange where the system has none (Windows): replace puts spare's
// content in place of file and leaves file's old content under backup, and move then gives the
// backup the spare's name. Afterwards file and spare have traded contents, as after renamex_np
// with RENAME_SWAP, but in two steps, with an instant between them in which the old content
// has neither name. A rename that fails for a moment (another program has the file open) is
// tried again. When the second step cannot be done the exchange has still happened, so the
// error is opStranded and names the file that holds what came out.
type twoStepExchange struct {
	replace   func(file, spare, backup string) error
	move      func(from, to string) error
	retryable func(error) bool
	pause     func()
}

// stepsTried is how often a rename is tried before it is given up.
const stepsTried = 20

func (t twoStepExchange) exchange(file, spare string) error {
	// A name of the spare's length: the spare's name ends in "-0".
	backup := spare[:len(spare)-1] + "x"
	if err := t.replace(file, spare, backup); err != nil {
		return err
	}
	var err error
	for attempt := 0; attempt < stepsTried; attempt++ {
		if err = t.move(backup, spare); err == nil {
			return nil
		}
		if !t.retryable(err) {
			break
		}
		t.pause()
	}
	return &opError{kind: opStranded, err: errors.New("Troy's version is in place, and what was in its place is kept as " + backup + " (" + reason(err) + ")")}
}

// putBack moves the old content back to the file's name after a replacement that stopped
// half way (ERROR_UNABLE_TO_MOVE_REPLACEMENT_2: nothing is at the file's name). When that
// fails too the error says where the content is.
func (t twoStepExchange) putBack(backup, file string, cause error) error {
	var err error
	for attempt := 0; attempt < stepsTried; attempt++ {
		if err = t.move(backup, file); err == nil {
			return &opError{kind: opOther, err: cause}
		}
		if !t.retryable(err) {
			break
		}
		t.pause()
	}
	return &opError{kind: opStranded, err: errors.New("nothing is at its name now; its content is kept as " + backup + " (" + reason(err) + ")")}
}
