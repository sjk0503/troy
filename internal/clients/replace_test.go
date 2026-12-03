package clients

import (
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
)

// Swift ClientSettingsFindingsTests: a client's settings file while Troy edits it. These run on
// the real file system of the OS they run on (renamex_np, renameat2 or ReplaceFileW).

func settingsFile(t *testing.T, contents *string) string {
	t.Helper()
	return temporaryFile(t, "settings.json", contents)
}

func listing(t *testing.T, path string) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	sort.Strings(names)
	return names
}

func others(t *testing.T, path string, except ...string) []string {
	var kept []string
	for _, name := range listing(t, path) {
		skip := false
		for _, e := range except {
			if name == e {
				skip = true
			}
		}
		if !skip {
			kept = append(kept, name)
		}
	}
	return kept
}

func TestReplaceAServerListInAnUnknownShapeIsRefusedNotReplaced(t *testing.T) {
	s := testSystem(t)
	original := `{"mcpServers":[{"name":"other"}]}`
	path := settingsFile(t, &original)
	_, err := s.Connect(jsonGuide(path, "mcpServers"), testBinary("bin"))
	if !isFailure(err) || err.Error() != `"mcpServers" in `+path+" is not a table of servers, so Troy will not rewrite it. Add this entry by hand:\n{}" {
		t.Errorf("%v", err)
	}
	if readText(t, path) != original {
		t.Error("replaced")
	}
}

func TestReplaceReconnectingKeepsWhatTheEntryAlreadyCarries(t *testing.T) {
	s := testSystem(t)
	path := settingsFile(t, ptr(`{"mcpServers":{"troy":{"command":"/old/troy","args":["mcp"],"env":{"TROY_DB":"/data/troy.db"}}}}`))
	if _, err := s.Connect(jsonGuide(path, "mcpServers"), testBinary("new")); err != nil {
		t.Fatal(err)
	}
	troy := readObject(t, path)["mcpServers"].(map[string]any)["troy"].(map[string]any)
	if troy["command"] != testBinary("new") || troy["env"].(map[string]any)["TROY_DB"] != "/data/troy.db" {
		t.Errorf("%v", troy)
	}
}

func TestReplaceDisconnectingKeepsABackupAndTheOtherServers(t *testing.T) {
	s := testSystem(t)
	original := `{"mcpServers":{"other":{"command":"x"},"troy":{"command":"/bin/troy","args":["mcp"]}}}`
	path := settingsFile(t, &original)
	if _, err := s.Disconnect(jsonGuide(path, "mcpServers")); err != nil {
		t.Fatal(err)
	}
	servers := readObject(t, path)["mcpServers"].(map[string]any)
	if servers["troy"] != nil || servers["other"] == nil {
		t.Errorf("%v", servers)
	}
	if readText(t, path+".troy-backup") != original {
		t.Error("backup")
	}
}

func TestReplaceAnEmptyFileIsTreatedAsNoSettings(t *testing.T) {
	s := testSystem(t)
	path := settingsFile(t, ptr("  \n"))
	if _, err := s.Connect(jsonGuide(path, "mcpServers"), testBinary("bin")); err != nil {
		t.Fatal(err)
	}
	if connected(s, jsonGuide(path, "mcpServers")) != "yes" || !fileExists(path+".troy-backup") {
		t.Error("not connected, or no backup")
	}
}

// A save by the client while Troy is editing

func TestReplaceASaveByTheClientDuringTheEditStaysAndTroyBacksOff(t *testing.T) {
	s := testSystem(t)
	saved := `{"mcpServers":{"other":{"command":"x"},"fresh":{"command":"y"}}}`
	path := settingsFile(t, ptr(`{"mcpServers":{"other":{"command":"x"}}}`))
	writeText(t, path+".troy-backup", "earlier backup")
	_, err := s.edit(path, path, jsonGuide(path, "mcpServers"), func(root map[string]any) error {
		// The client saves its settings after Troy has read them.
		writeText(t, path, saved)
		root["mcpServers"] = map[string]any{"troy": map[string]any{"command": "/bin/troy"}}
		return nil
	})
	if !isFailure(err) || !strings.HasPrefix(err.Error(), path+" changed while Troy was editing it. Nothing was written; try again.") {
		t.Errorf("%v", err)
	}
	if readText(t, path) != saved {
		t.Error("the client's save is gone")
	}
	// The backup of an earlier edit is not given up for an edit that did not happen.
	if readText(t, path+".troy-backup") != "earlier backup" {
		t.Error("backup replaced")
	}
	// A copy of the client's save stays. The client may have read Troy's version while it
	// was in place and may yet save on top of it, and then this is the only copy left.
	kept := others(t, path, "settings.json", "settings.json.troy-backup")
	if len(kept) != 1 {
		t.Fatalf("kept %v", kept)
	}
	if readText(t, filepath.Join(filepath.Dir(path), kept[0])) != saved {
		t.Error("the copy is not the save")
	}
	if !strings.Contains(err.Error(), kept[0]) {
		t.Error("the error does not name the copy")
	}
}

func TestReplaceAFileThatAppearsDuringTheEditIsNotReplaced(t *testing.T) {
	s := testSystem(t)
	saved := `{"mcpServers":{"fresh":{"command":"y"}}}`
	path := settingsFile(t, nil)
	_, err := s.edit(path, path, jsonGuide(path, "mcpServers"), func(root map[string]any) error {
		writeText(t, path, saved)
		root["mcpServers"] = map[string]any{"troy": map[string]any{"command": "/bin/troy"}}
		return nil
	})
	if !isFailure(err) {
		t.Errorf("%v", err)
	}
	if readText(t, path) != saved || strings.Join(listing(t, path), ",") != "settings.json" {
		t.Errorf("%v", listing(t, path))
	}
}

func TestReplaceTheReplacedFileBecomesTheBackupAndItsPermissionsCarryOver(t *testing.T) {
	s := testSystem(t)
	original := `{"mcpServers":{"other":{"command":"x","env":{"TOKEN":"secret"}}}}`
	path := settingsFile(t, &original)
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	// On Windows a FileInfo reads the file's identity by its path the first time SameFile asks;
	// asked now, it is the identity of the file that is about to be replaced.
	os.SameFile(before, before)
	if _, err := s.Connect(jsonGuide(path, "mcpServers"), testBinary("bin")); err != nil {
		t.Fatal(err)
	}
	if connected(s, jsonGuide(path, "mcpServers")) != "yes" {
		t.Error("not connected")
	}
	if runtime.GOOS != "windows" {
		if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
			t.Errorf("mode %v", info.Mode())
		}
	}
	if readText(t, path+".troy-backup") != original {
		t.Error("backup")
	}
	// Not a copy: the very file that was exchanged out, which is what makes the check exact.
	backup, err := os.Stat(path + ".troy-backup")
	if err != nil || !os.SameFile(before, backup) {
		t.Error("the backup is not the file that was replaced")
	}
	if strings.Join(listing(t, path), ",") != "settings.json,settings.json.troy-backup" {
		t.Errorf("%v", listing(t, path))
	}
}

func TestReplaceANewSettingsFileLeavesNothingElseBehind(t *testing.T) {
	s := testSystem(t)
	path := settingsFile(t, nil)
	if _, err := s.Connect(jsonGuide(path, "mcpServers"), testBinary("bin")); err != nil {
		t.Fatal(err)
	}
	if connected(s, jsonGuide(path, "mcpServers")) != "yes" || strings.Join(listing(t, path), ",") != "settings.json" {
		t.Errorf("%v", listing(t, path))
	}
}

func TestReplaceALinkedSettingsFileStaysALink(t *testing.T) {
	s := testSystem(t)
	path := settingsFile(t, ptr(`{"mcpServers":{}}`))
	link := filepath.Join(filepath.Dir(path), "linked.json")
	if err := os.Symlink(path, link); err != nil {
		t.Skip("this system makes no symbolic links here:", err)
	}
	if _, err := s.Connect(jsonGuide(link, "mcpServers"), testBinary("bin")); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Error("not a link any more")
	}
	if connected(s, jsonGuide(path, "mcpServers")) != "yes" || connected(s, jsonGuide(link, "mcpServers")) != "yes" {
		t.Error("not connected")
	}
}

func TestReplaceSomethingAtThePathThatCannotBeReadIsLeftAlone(t *testing.T) {
	s := testSystem(t)
	path := settingsFile(t, nil)
	if err := os.Mkdir(path, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Connect(jsonGuide(path, "mcpServers"), testBinary("bin")); !isFailure(err) || !strings.HasPrefix(err.Error(), path+" cannot be read, so Troy will not rewrite it.") {
		t.Errorf("%v", err)
	}
	if info, err := os.Stat(path); err != nil || !info.IsDir() || strings.Join(listing(t, path), ",") != "settings.json" {
		t.Error("touched")
	}
}

// The sequence found in review. The client saves after Troy has read the file; Troy's
// version is exchanged in; before it is exchanged back, the client reads it and saves on
// top of it. The second save lacks what the first one added, so the first one is kept.
func TestReplaceASecondSaveOnTopOfTroysVersionKeepsTheFirstOne(t *testing.T) {
	first := `{"mcpServers":{"x":{"command":"x"}}}`
	troys := `{"mcpServers":{"troy":{"command":"/bin/troy"}}}`
	second := `{"mcpServers":{"troy":{"command":"/bin/troy"},"y":{"command":"y"}}}`
	path := settingsFile(t, &first)
	exchanges := 0
	err := replaceFile(diskFS{}, path, []byte(troys), []byte("{}"), true, path, false, func() {
		exchanges++
		if exchanges == 1 {
			writeText(t, path, second)
		}
	})
	if exchanges != 3 {
		t.Errorf("%d exchanges", exchanges)
	}
	// The client's latest save is what is in place.
	if readText(t, path) != second {
		t.Error("the latest save is not in place")
	}
	kept := others(t, path, "settings.json")
	var contents []string
	for _, name := range kept {
		contents = append(contents, readText(t, filepath.Join(filepath.Dir(path), name)))
		if err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("the error does not name %s: %v", name, err)
		}
	}
	if strings.Join(contents, "|") != first+"|"+second {
		t.Errorf("kept %v", contents)
	}
}

// One save more than the test above: after its first save came back in place, the client
// saves again from what it holds in memory. Its first save is then in neither the file nor
// the last thing exchanged out, and still must not be lost.
func TestReplaceEverySaveTroyTookOutOfTheWayIsKept(t *testing.T) {
	first := `{"mcpServers":{"x":{"command":"x"}}}`
	troys := `{"mcpServers":{"troy":{"command":"/bin/troy"}}}`
	second := `{"mcpServers":{"troy":{"command":"/bin/troy"},"y":{"command":"y"}}}`
	third := `{"mcpServers":{"troy":{"command":"/bin/troy"},"y":{"command":"y"},"z":{"command":"z"}}}`
	path := settingsFile(t, &first)
	exchanges := 0
	err := replaceFile(diskFS{}, path, []byte(troys), []byte("{}"), true, path, false, func() {
		exchanges++
		if exchanges == 1 {
			writeText(t, path, second)
		}
		if exchanges == 2 {
			writeText(t, path, third)
		}
	})
	if exchanges != 4 {
		t.Errorf("%d exchanges", exchanges)
	}
	if readText(t, path) != third {
		t.Error("the latest save is not in place")
	}
	var contents []string
	for _, name := range others(t, path, "settings.json") {
		contents = append(contents, readText(t, filepath.Join(filepath.Dir(path), name)))
		if err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("the error does not name %s", name)
		}
	}
	if strings.Join(contents, "|") != first+"|"+second+"|"+third {
		t.Errorf("kept %v", contents)
	}
}

// The kept copies have names as long as the spare file's. With a settings file whose name
// is close to the limit of the volume, either everything fits or nothing is touched.
func TestReplaceANameNearTheLimitOfTheVolumeLosesNothing(t *testing.T) {
	first := `{"mcpServers":{"x":{"command":"x"}}}`
	second := `{"mcpServers":{"y":{"command":"y"}}}`
	base := t.TempDir()
	// ".troy-12345678-0" adds 16 characters; names may be 255 long.
	for _, c := range []struct {
		length int
		fits   bool
	}{{239, true}, {240, false}} {
		name := strings.Repeat("s", c.length)
		path := filepath.Join(base, name)
		writeText(t, path, first)
		exchanges := 0
		err := replaceFile(diskFS{}, path, []byte("{}"), []byte("read earlier"), true, "settings", false, func() {
			exchanges++
			if exchanges == 1 {
				writeText(t, path, second)
			}
		})
		if !isFailure(err) {
			t.Errorf("%d: %v", c.length, err)
		}
		var contents []string
		for _, other := range others(t, path, name) {
			contents = append(contents, readText(t, filepath.Join(base, other)))
		}
		if c.fits {
			if exchanges != 3 || readText(t, path) != second || strings.Join(contents, "|") != first+"|"+second {
				t.Errorf("fits: %d exchanges, %q, %v", exchanges, readText(t, path), contents)
			}
		} else {
			// The spare file could not even be created, so no exchange was tried.
			if exchanges != 0 || readText(t, path) != first || len(contents) != 0 {
				t.Errorf("does not fit: %d exchanges, %v", exchanges, contents)
			}
		}
		entries, _ := os.ReadDir(base)
		for _, entry := range entries {
			_ = os.Remove(filepath.Join(base, entry.Name()))
		}
	}
}

// The path taken on volumes that cannot exchange two files in one step.
func TestReplaceWithoutAnExchangeTheFileIsComparedBeforeItIsReplaced(t *testing.T) {
	path := settingsFile(t, ptr("old"))
	if err := replaceByRename(diskFS{}, path, []byte("new"), []byte("something else"), true, path); !isFailure(err) {
		t.Errorf("%v", err)
	}
	if err := replaceByRename(diskFS{}, path, []byte("new"), nil, false, path); !isFailure(err) {
		t.Errorf("%v", err)
	}
	if readText(t, path) != "old" || strings.Join(listing(t, path), ",") != "settings.json" {
		t.Error("touched")
	}
	if err := replaceByRename(diskFS{}, path, []byte("new"), []byte("old"), true, path); err != nil {
		t.Fatal(err)
	}
	if readText(t, path) != "new" || readText(t, path+".troy-backup") != "old" {
		t.Error("not replaced")
	}
}

// The decision logic on its own, on a file system in memory where the exchange can be
// switched off or made to fail (not in the Swift tests). These run the same on every OS.

type memoryFS struct {
	files      map[string][]byte
	noExchange bool
	accessOK   bool
	failRound  int // the exchange with this number (1 = first) fails with an error; 0 none
	exchanges  int
	failRename string // a rename to this name fails with an error; "" none
}

func newMemoryFS() *memoryFS { return &memoryFS{files: map[string][]byte{}, accessOK: true} }

func (m *memoryFS) newSpare(spare string, data []byte, like string) (bool, error) {
	if _, taken := m.files[spare]; taken {
		return false, &opError{kind: opExist, err: os.ErrExist}
	}
	m.files[spare] = append([]byte(nil), data...)
	return like == "" || m.accessOK, nil
}

func (m *memoryFS) exchange(file, spare string, strict bool) error {
	if m.noExchange {
		return &opError{kind: opUnsupported, err: os.ErrInvalid}
	}
	m.exchanges++
	if m.exchanges == m.failRound {
		return &opError{kind: opOther, err: os.ErrPermission}
	}
	a, hasA := m.files[file]
	if !hasA {
		return &opError{kind: opNotExist, err: os.ErrNotExist}
	}
	m.files[file], m.files[spare] = m.files[spare], a
	return nil
}

func (m *memoryFS) moveNew(spare, file string) error {
	if m.noExchange {
		return &opError{kind: opUnsupported, err: os.ErrInvalid}
	}
	if _, taken := m.files[file]; taken {
		return &opError{kind: opExist, err: os.ErrExist}
	}
	m.files[file] = m.files[spare]
	delete(m.files, spare)
	return nil
}

func (m *memoryFS) read(path string) ([]byte, bool) {
	data, ok := m.files[path]
	return data, ok
}
func (m *memoryFS) exists(path string) bool { _, ok := m.files[path]; return ok }
func (m *memoryFS) rename(from, to string) error {
	if to == m.failRename {
		return &os.LinkError{Op: "rename", Old: from, New: to, Err: os.ErrPermission}
	}
	m.files[to] = m.files[from]
	delete(m.files, from)
	return nil
}
func (m *memoryFS) writeNew(path string, data []byte) error {
	if _, taken := m.files[path]; taken {
		return os.ErrExist
	}
	m.files[path] = data
	return nil
}
func (m *memoryFS) writeAtomic(path string, data []byte, mode os.FileMode) error {
	m.files[path] = data
	return nil
}
func (m *memoryFS) mode(path string) (os.FileMode, bool) { return 0o600, m.exists(path) }
func (m *memoryFS) remove(path string) bool {
	delete(m.files, path)
	return true
}

func (m *memoryFS) names() []string {
	var names []string
	for name := range m.files {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func TestReplaceDecisions(t *testing.T) {
	const file = "/s/settings.json"
	// The usual way: the new content in place, the old one as the backup, nothing else.
	m := newMemoryFS()
	m.files[file] = []byte("old")
	if err := replaceFile(m, file, []byte("new"), []byte("old"), true, "f", true, nil); err != nil {
		t.Fatal(err)
	}
	if string(m.files[file]) != "new" || string(m.files[file+".troy-backup"]) != "old" || len(m.files) != 2 {
		t.Errorf("%v", m.names())
	}
	// A new file, and one that appeared meanwhile.
	m = newMemoryFS()
	if err := replaceFile(m, file, []byte("new"), nil, false, "f", true, nil); err != nil || string(m.files[file]) != "new" || len(m.files) != 1 {
		t.Errorf("new file: %v %v", err, m.names())
	}
	m = newMemoryFS()
	m.files[file] = []byte("theirs")
	err := replaceFile(m, file, []byte("new"), nil, false, "f", true, nil)
	if err == nil || err.Error() != "f changed while Troy was editing it. Nothing was written; try again." || string(m.files[file]) != "theirs" || len(m.files) != 1 {
		t.Errorf("appeared: %v %v", err, m.names())
	}
	// No exchange on the volume: strict writes nothing; otherwise compare, then rename.
	for _, existed := range []bool{true, false} {
		m = newMemoryFS()
		m.noExchange = true
		var expected []byte
		if existed {
			m.files[file] = []byte("old")
			expected = []byte("old")
		}
		err = replaceFile(m, file, []byte("new"), expected, existed, "f", true, nil)
		if err == nil || err.Error() != "f is on a volume where two files cannot trade places in one step, so Troy will not edit it: a save by the client at that moment would be lost." {
			t.Errorf("strict without exchange: %v", err)
		}
		if existed && string(m.files[file]) != "old" || !existed && m.exists(file) || len(m.files) != map[bool]int{true: 1, false: 0}[existed] {
			t.Errorf("strict without exchange wrote: %v", m.names())
		}
		if err := replaceFile(m, file, []byte("new"), expected, existed, "f", false, nil); err != nil || string(m.files[file]) != "new" {
			t.Errorf("fallback: %v %v", err, m.names())
		}
	}
	// Access rules that cannot be carried over: strict writes nothing, otherwise it goes on.
	m = newMemoryFS()
	m.accessOK = false
	m.files[file] = []byte("old")
	err = replaceFile(m, file, []byte("new"), []byte("old"), true, "f", true, nil)
	if err == nil || err.Error() != "f has access rules that could not be carried over, so Troy will not replace it." || string(m.files[file]) != "old" || len(m.files) != 1 {
		t.Errorf("strict access: %v %v", err, m.names())
	}
	if err := replaceFile(m, file, []byte("new"), []byte("old"), true, "f", false, nil); err != nil || string(m.files[file]) != "new" {
		t.Errorf("access, not strict: %v", err)
	}
	// The file went away meanwhile.
	m = newMemoryFS()
	if err := replaceFile(m, file, []byte("new"), []byte("old"), true, "f", false, nil); err == nil || !strings.HasPrefix(err.Error(), "f changed while") || len(m.files) != 0 {
		t.Errorf("gone: %v %v", err, m.names())
	}
	// The exchange back fails: the client's save stays in the spare file, which is named.
	m = newMemoryFS()
	m.files[file] = []byte("theirs")
	m.failRound = 2
	err = replaceFile(m, file, []byte("new"), []byte("old"), true, "f", false, nil)
	if err == nil || !strings.HasPrefix(err.Error(), "f changed while Troy was editing it and could not be restored (Permission denied). What the client saved meanwhile is kept as /s/settings.json.troy-") {
		t.Errorf("no way back: %v", err)
	}
	var spare string
	for _, name := range m.names() {
		if strings.HasSuffix(name, "-0") {
			spare = name
		}
	}
	if spare == "" || string(m.files[spare]) != "theirs" {
		t.Errorf("the save is not kept: %v", m.names())
	}
	// A client that keeps saving: Troy steps back after six exchanges.
	m = newMemoryFS()
	m.files[file] = []byte("save 0")
	count := 0
	err = replaceFile(m, file, []byte("new"), []byte("old"), true, "f", false, func() {
		count++
		m.files[file] = []byte("save " + string(rune('0'+count)))
	})
	if count != 6 || err == nil || !strings.HasPrefix(err.Error(), "f kept changing while Troy was editing it, so Troy stepped back.") {
		t.Errorf("kept changing: %d %v", count, err)
	}
}
