package core

import (
	"errors"
	"io/fs"
	"os"
)

// What renameExclusive reports besides success and a plain failure.
var (
	// The name is taken.
	errNameTaken = errors.New("the name is taken")
	// This system or this volume cannot rename without replacing.
	errNoExclusiveRename = errors.New("no exclusive rename")
)

// place moves a finished copy to its name. Unless replacing, it takes the name only if nothing
// has it, so two backups started for the same new file cannot both succeed.
//
// exclusiveRename false leaves out the rename that fails when the name is taken, as on a
// volume that has none (tests).
func place(partial, target string, replacing, exclusiveRename bool) error {
	cannotWrite := func(err error) error {
		return databaseError("Cannot write " + target + ": " + systemErrorText(err))
	}
	exists := invalid(target + " already exists. Choose another name, or remove it first.")
	if replacing {
		if err := os.Rename(partial, target); err != nil {
			return cannotWrite(err)
		}
		return nil
	}
	if exclusiveRename {
		// One step of the file system: the copy gets the name, or learns that it is taken.
		err := renameExclusive(partial, target)
		switch {
		case err == nil:
			return nil
		case errors.Is(err, errNameTaken):
			return exists
		case !errors.Is(err, errNoExclusiveRename):
			return cannotWrite(err)
		}
	}
	// This volume cannot rename without replacing. Claim the name with an empty file, which
	// every file system creates in one step, and put the copy in its place straight away.
	claim, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		if errors.Is(err, fs.ErrExist) {
			return exists
		}
		return cannotWrite(err)
	}
	claim.Close()
	if err := os.Rename(partial, target); err != nil {
		os.Remove(target)
		return cannotWrite(err)
	}
	return nil
}
