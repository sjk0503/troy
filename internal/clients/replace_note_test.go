package clients

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A successful edit whose old file cannot take the name `<name>.troy-backup` stays under the
// name it came out with, and the reply says where (not in the Swift tests: the Swift version
// said nothing).

func TestReplaceNoteNamesTheOldFileWhenItCannotTakeTheBackupName(t *testing.T) {
	const file = "/s/settings.json"
	for _, strict := range []bool{true, false} {
		m := newMemoryFS()
		m.files[file] = []byte("old")
		m.failRename = file + ".troy-backup"
		note, err := replaceFileNoted(m, file, []byte("new"), []byte("old"), true, "f", strict, nil)
		if err != nil {
			t.Fatalf("strict %v: %v", strict, err)
		}
		spare := nameEnding(m, "-0")
		if string(m.files[file]) != "new" || spare == "" || string(m.files[spare]) != "old" || len(m.files) != 2 {
			t.Errorf("strict %v: %v", strict, m.names())
		}
		want := "What f held before is kept as " + spare + "; it could not take the name /s/settings.json.troy-backup (Permission denied)."
		if note != want {
			t.Errorf("strict %v: note %q", strict, note)
		}
	}
}

func TestReplaceNoNoteInTheUsualCases(t *testing.T) {
	const file = "/s/settings.json"
	m := newMemoryFS()
	m.files[file] = []byte("old")
	if note, err := replaceFileNoted(m, file, []byte("new"), []byte("old"), true, "f", true, nil); err != nil || note != "" {
		t.Errorf("replaced: %q %v", note, err)
	}
	m = newMemoryFS()
	if note, err := replaceFileNoted(m, file, []byte("new"), nil, false, "f", true, nil); err != nil || note != "" {
		t.Errorf("new file: %q %v", note, err)
	}
	m = newMemoryFS()
	m.noExchange = true
	m.files[file] = []byte("old")
	if note, err := replaceFileNoted(m, file, []byte("new"), []byte("old"), true, "f", false, nil); err != nil || note != "" {
		t.Errorf("without an exchange: %q %v", note, err)
	}
	// A failure is an error, never a note.
	m = newMemoryFS()
	m.files[file] = []byte("theirs")
	m.failRename = file + ".troy-backup"
	if note, err := replaceFileNoted(m, file, []byte("new"), []byte("old"), true, "f", false, func() {}); err == nil || note != "" {
		t.Errorf("changed meanwhile: %q %v", note, err)
	}
}

// Windows: the rename after ReplaceFileW fails, and the old file cannot take the backup name
// either. The edit is complete; the note names where the old content is.
func TestTwoStepNoteWhenTheOldFileKeepsItsHalfWayName(t *testing.T) {
	w, m := newWinModel("old")
	w.moveFails = func(from, to string) error {
		if strings.HasSuffix(from, "-x") && strings.HasSuffix(to, "-0") {
			return os.ErrPermission
		}
		return nil
	}
	m.failRename = settingsPath + ".troy-backup"
	note, err := replaceFileNoted(w, settingsPath, []byte("troys"), []byte("old"), true, "settings.json", true, nil)
	kept := nameEnding(m, "-x")
	if err != nil || string(m.files[settingsPath]) != "troys" || kept == "" || string(m.files[kept]) != "old" || len(m.files) != 2 {
		t.Fatalf("%v %v", err, m.names())
	}
	if note != "What settings.json held before is kept as "+kept+"; it could not take the name "+settingsPath+".troy-backup (Permission denied)." {
		t.Errorf("note %q", note)
	}
	// The backup name is free: the edit is complete and there is nothing to say.
	w, m = newWinModel("old")
	w.moveFails = func(from, to string) error {
		if strings.HasSuffix(from, "-x") && strings.HasSuffix(to, "-0") {
			return os.ErrPermission
		}
		return nil
	}
	if note, err := replaceFileNoted(w, settingsPath, []byte("troys"), []byte("old"), true, "settings.json", true, nil); err != nil || note != "" || string(m.files[settingsPath+".troy-backup"]) != "old" {
		t.Errorf("%q %v %v", note, err, m.names())
	}
}

// blockBackup puts a folder with a file in it at the backup name, so that no rename can
// replace it on any system.
func blockBackup(t *testing.T, path string) {
	t.Helper()
	if err := os.Mkdir(path+".troy-backup", 0o755); err != nil {
		t.Fatal(err)
	}
	writeText(t, filepath.Join(path+".troy-backup", "inside"), "x")
}

// keptAs is the file the note names, which must hold content. The note names the files where
// they really are, which is the settings file's folder with links followed: /var is
// /private/var on macOS, and a short folder name on Windows is written out. So the folders
// are compared as folders and only the names as text.
func keptAs(t *testing.T, reply, shown, path, content string) {
	t.Helper()
	prefix := "What " + shown + " held before is kept as "
	at := strings.Index(reply, prefix)
	if at < 0 {
		t.Fatalf("no note: %q", reply)
	}
	kept, after, found := strings.Cut(reply[at+len(prefix):], "; it could not take the name ")
	if !found {
		t.Fatalf("note: %q", reply)
	}
	backup, _, found := strings.Cut(after, " (")
	if !found || filepath.Base(backup) != filepath.Base(path)+".troy-backup" || !sameFolder(t, filepath.Dir(backup), filepath.Dir(path)) {
		t.Fatalf("the note does not name %s.troy-backup: %q", path, reply)
	}
	if !sameFolder(t, filepath.Dir(kept), filepath.Dir(path)) {
		t.Errorf("the kept file %s is not next to %s", kept, path)
	}
	if got := readText(t, kept); got != content {
		t.Errorf("the kept file holds %q", got)
	}
}

// sameFolder is whether two spellings name one folder.
func sameFolder(t *testing.T, a, b string) bool {
	t.Helper()
	first, err := os.Stat(a)
	if err != nil {
		t.Fatal(err)
	}
	second, err := os.Stat(b)
	if err != nil {
		t.Fatal(err)
	}
	return os.SameFile(first, second)
}

func TestReplaceConnectAndDisconnectReplyWhereTheOldSettingsAre(t *testing.T) {
	s := testSystem(t)
	original := `{"mcpServers":{"other":{"command":"x"}}}`
	path := settingsFile(t, &original)
	blockBackup(t, path)
	reply, err := s.Connect(jsonGuide(path, "mcpServers"), testBinary("bin"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(reply, "Test Client: added \"troy\" to "+path+". Restart Test Client to load it. What ") {
		t.Errorf("%q", reply)
	}
	keptAs(t, reply, path, path, original)
	connectedText := readText(t, path)
	reply, err = s.Disconnect(jsonGuide(path, "mcpServers"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(reply, "Test Client: removed \"troy\" from "+path+". What ") {
		t.Errorf("%q", reply)
	}
	keptAs(t, reply, path, path, connectedText)
}

func TestReplaceTheHookRepliesSayWhereTheOldHooksFileIs(t *testing.T) {
	s := testSystem(t)
	file := filepath.Join(t.TempDir(), "hooks.json")
	writeText(t, file, "{}")
	blockBackup(t, file)
	guide := hookGuide(file, "")
	reply, err := s.Connect(guide, testBinary("x"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(reply, "Added the session-start hook to "+file+". It runs once trusted. What ") {
		t.Errorf("%q", reply)
	}
	keptAs(t, reply, file, file, "{}")
	withHook := readText(t, file)
	reply, err = s.Disconnect(guide)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(reply, "Removed the session-start hook from "+file+". What ") {
		t.Errorf("%q", reply)
	}
	keptAs(t, reply, file, file, withHook)

	// The exported variants carry the same note.
	writeText(t, file, "{}")
	change, _, note, err := s.AddHookNoted(*guide.Hooks, testBinary("x"))
	if err != nil || change != HookAdded {
		t.Fatal(change, err)
	}
	keptAs(t, note, file, file, "{}")
	withHook = readText(t, file)
	removed, _, note, err := s.RemoveHookNoted(*guide.Hooks)
	if err != nil || !removed {
		t.Fatal(removed, err)
	}
	keptAs(t, note, file, file, withHook)
}

// The two rarer replies that follow a rewritten hooks file carry the note as well: the hook
// moved to this binary, and the hook taken out when the server was gone already.
func TestReplaceTheRarerHookRepliesSayWhereTheOldHooksFileIs(t *testing.T) {
	s := testSystem(t)
	file := filepath.Join(t.TempDir(), "hooks.json")
	guide := hookGuide(file, "")
	// The file is new here, so this first run keeps nothing and the backup name is free.
	if _, err := s.Connect(guide, testBinary("x")); err != nil {
		t.Fatal(err)
	}
	blockBackup(t, file)
	forX := readText(t, file)
	reply, err := s.Connect(guide, testBinary("y"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(reply, " The session-start hook in "+file+" now runs this binary. It runs once trusted. What ") {
		t.Errorf("%q", reply)
	}
	keptAs(t, reply, file, file, forX)

	home := t.TempDir()
	hooks, status := filepath.Join(home, "hooks.json"), filepath.Join(home, "config.toml")
	gone := Guide{
		ID: "test", Name: "Test Client", Method: Method{Kind: ByCommand, Argv: []string{"succeed"}}, RemoveArgv: []string{"fail"},
		StatusFile: status, Hooks: &HooksPlace{File: hooks, Note: "Note."},
	}
	writeText(t, status, "")
	if change, _, err := s.AddHook(*gone.Hooks, testBinary("x")); err != nil || change != HookAdded {
		t.Fatal(change, err)
	}
	blockBackup(t, hooks)
	withHook := readText(t, hooks)
	reply, err = s.Disconnect(gone)
	if err != nil || !strings.HasPrefix(reply, "Test Client: the server \"troy\" was not registered. Removed the session-start hook from "+hooks+". What ") {
		t.Errorf("%q %v", reply, err)
	}
	keptAs(t, reply, hooks, hooks, withHook)
}

// Windows ends its messages with a period, and the sentence around a reason ends with its own.
func TestReasonHasNoPeriodOfItsOwn(t *testing.T) {
	for text, want := range map[string]string{
		"Access is denied.": "Access is denied",
		"permission denied": "Permission denied",
		"The process cannot access the file because it is being used by another process.\r\n": "The process cannot access the file because it is being used by another process",
		"": "",
	} {
		if got := reason(errors.New(text)); got != want {
			t.Errorf("reason(%q) = %q, want %q", text, got, want)
		}
	}
	note := backupNote("f", "/s/a.troy-1-0", "/s/a.troy-backup", &os.LinkError{Op: "rename", Old: "x", New: "y", Err: errors.New("Access is denied.")})
	if want := "What f held before is kept as /s/a.troy-1-0; it could not take the name /s/a.troy-backup (Access is denied)."; note != want {
		t.Errorf("note %q", note)
	}
}

func TestReplaceRepliesHaveNoNoteInTheUsualCase(t *testing.T) {
	s := testSystem(t)
	path := settingsFile(t, ptr(`{"mcpServers":{}}`))
	for _, step := range []func() (string, error){
		func() (string, error) { return s.Connect(jsonGuide(path, "mcpServers"), testBinary("bin")) },
		func() (string, error) { return s.Disconnect(jsonGuide(path, "mcpServers")) },
	} {
		if reply, err := step(); err != nil || strings.Contains(reply, "held before") {
			t.Errorf("%q %v", reply, err)
		}
	}
	file := filepath.Join(t.TempDir(), "hooks.json")
	writeText(t, file, "{}")
	guide := hookGuide(file, "")
	if reply, err := s.Connect(guide, testBinary("x")); err != nil || reply != "Test Client: registered the server \"troy\". Added the session-start hook to "+file+". It runs once trusted." {
		t.Errorf("%q %v", reply, err)
	}
	if reply, err := s.Disconnect(guide); err != nil || reply != "Test Client: removed the server \"troy\". Removed the session-start hook from "+file+"." {
		t.Errorf("%q %v", reply, err)
	}
	if _, _, note, err := s.AddHookNoted(*guide.Hooks, testBinary("x")); err != nil || note != "" {
		t.Errorf("%q %v", note, err)
	}
	if _, _, note, err := s.RemoveHookNoted(*guide.Hooks); err != nil || note != "" {
		t.Errorf("%q %v", note, err)
	}
}
