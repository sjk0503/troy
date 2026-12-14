package serve

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/sjk0503/troy/internal/core"
)

const sqliteHeader = "SQLite format 3\x00"

// importDatabase is "Moving a database in" of docs/REMOTE.md; it logs one line when it moved one.
func (s *Server) importDatabase() error {
	replaced, imported, err := ImportDatabase(s.config.Database, s.now())
	if err != nil {
		return err
	}
	switch {
	case replaced != "":
		s.log.printf("troy serve: imported %s.import as the database; the previous one is kept as %s\n", s.config.Database, replaced)
	case imported:
		s.log.printf("troy serve: imported %s.import as the database\n", s.config.Database)
	}
	return nil
}

// ImportDatabase moves <database>.import into place when it exists. It first checks that the
// file is a Troy database that can be opened; when it is not, nothing is touched and the error
// says why. The database it replaces, with its -wal and -shm files, is moved to
// <database>.replaced-<UTC yyyymmddThhmmssZ> (replaced names it; "" when there was none).
// imported is true when an import was found and moved in.
func ImportDatabase(database string, now time.Time) (replaced string, imported bool, err error) {
	source := database + ".import"
	info, err := os.Lstat(source)
	if errors.Is(err, os.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("cannot look at %s: %w", source, err)
	}
	if !info.Mode().IsRegular() {
		return "", false, fmt.Errorf("%s is not a regular file", source)
	}
	// Before the import is opened at all: SQLite would replay, and then delete, a stray log.
	for _, suffix := range []string{"-wal", "-shm"} {
		if _, err := os.Lstat(source + suffix); err == nil {
			return "", false, fmt.Errorf("%s%s exists: the import must be one complete file, for example from 'troy backup'", source, suffix)
		}
	}
	if err := checkImport(source); err != nil {
		return "", false, err
	}
	files := []string{"", "-wal", "-shm"}
	present := false
	for _, suffix := range files {
		if _, err := os.Lstat(database + suffix); err == nil {
			present = true
		}
	}
	if present {
		replaced = database + ".replaced-" + now.UTC().Format("20060102T150405Z")
		if _, err := os.Lstat(replaced); err == nil {
			return "", false, fmt.Errorf("%s exists already", replaced)
		}
		for _, suffix := range files {
			if err := os.Rename(database+suffix, replaced+suffix); err != nil && !errors.Is(err, os.ErrNotExist) {
				return "", false, fmt.Errorf("cannot move %s aside: %w", database+suffix, err)
			}
		}
	}
	if err := os.Rename(source, database); err != nil {
		return "", false, fmt.Errorf("cannot move %s into place: %w", source, err)
	}
	return replaced, true, nil
}

// checkImport refuses a file that is not a Troy database Troy can open. Opening it may bring an
// older database up to the current schema, as the server's first use would anyway.
func checkImport(path string) error {
	file, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("cannot read %s: %w", path, err)
	}
	header := make([]byte, len(sqliteHeader))
	_, readErr := io.ReadFull(file, header)
	file.Close()
	if readErr != nil || !bytes.Equal(header, []byte(sqliteHeader)) {
		return fmt.Errorf("%s is not a SQLite database; nothing was changed", path)
	}
	store, err := core.Open(path, core.Options{Agent: "troy-serve"})
	if err != nil {
		return fmt.Errorf("%s is not a Troy database Troy can open (%v); nothing was changed", path, err)
	}
	_, err = store.Projects(true)
	store.Close()
	if err != nil {
		return fmt.Errorf("%s is not a Troy database Troy can read (%v); nothing was changed", path, err)
	}
	return nil
}
