package clients

import (
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
)

// Findings of the first review of the port, one test each (they run on every OS).

// Half of a surrogate pair: the Swift version refuses the file; encoding/json would read
// U+FFFD and the file would be written back changed.
func TestFindingHalfASurrogatePairIsNotPlainJSON(t *testing.T) {
	s := testSystem(t)
	for _, original := range []string{
		`{"mcpServers":{"other":{"command":"x","env":{"NOTE":"cut \ud83d"}}}}`,
		`{"mcpServers":{"other":{"command":"x","env":{"NOTE":"cut \ude00 low"}}}}`,
		`{"mcpServers":{"other":{"command":"x","env":{"\ud83d":"key"}}}}`,
	} {
		path := temporaryFile(t, "mcp.json", &original)
		_, err := s.Connect(jsonGuide(path, "mcpServers"), testBinary("x"))
		if !isFailure(err) || err.Error() != path+" is not plain JSON, so Troy will not rewrite it. Add this entry by hand:\n{}" {
			t.Errorf("%s: %v", original, err)
		}
		if readText(t, path) != original {
			t.Errorf("changed: %s", readText(t, path))
		}
	}
	// A whole pair, and text that only looks like an escape, are plain JSON.
	for _, text := range []string{`{"a":"\ud83d\ude00"}`, `{"a":"\\ud83d"}`, `{"a":"\\\ud83d\ude00"}`, `{"\u00e9":"\\"}`} {
		if _, err := parseJSON([]byte(text)); err != nil {
			t.Errorf("%s refused: %v", text, err)
		}
	}
	// The hooks file answers as the Swift version does.
	if _, err := unixRules.adding(Hook{Command: ours}, ptr(`{"x":"\ud83d"}`), "f", nil); err == nil || err.Error() != "f is not plain JSON, so Troy will not edit it." {
		t.Errorf("hooks file: %v", err)
	}
}

// Swift quotes by characters, not code points: a combining mark belongs to the letter before it.
func TestFindingCombiningMarksNeedNoQuotesAfterALetter(t *testing.T) {
	for _, path := range []string{"/Users/me/Cafe\u0301/troy", "/opt/\u304b\u3099/troy", "/opt/\u0e17\u0e35\u0e48/troy", "/opt/\U0001F469\u200D\U0001F4BB/x"} {
		if strings.HasPrefix(path, "/opt/\U0001F469") {
			// An emoji is not a letter: quoted in both versions.
			if quotePOSIX(path) == path {
				t.Errorf("%q left bare", path)
			}
			continue
		}
		if got := quotePOSIX(path); got != path {
			t.Errorf("quotePOSIX(%q) = %q, the Swift quote leaves it bare", path, got)
		}
		written := path + " context --quiet" // what the Swift version wrote
		group := mustParse(t, `{ "hooks": [ { "type": "command", "command": `+jsonString(written)+`, "timeout": 10 } ] }`)
		if kind := unixRules.kind(group); kind.tag != kindStandard {
			t.Errorf("the hook the Swift version wrote for %q is not Troy's own", path)
		}
	}
	// After a character Swift does not accept bare, a mark still means quotes.
	if got := quotePOSIX("/opt/-\u0301/troy"); got != "'/opt/-\u0301/troy'" {
		t.Errorf("mark after a dash: %q", got)
	}
	if got := quotePOSIX("\u0301x"); got != "'\u0301x'" {
		t.Errorf("mark first: %q", got)
	}
}

// The login shell is asked only for a client with hooks, as in the Swift version.
func TestFindingConnectingAClientWithoutHooksStartsNoShell(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no login shell on Windows")
	}
	s := testSystem(t)
	folder := t.TempDir()
	log := filepath.Join(folder, "shell.log")
	shell := filepath.Join(folder, "fake-shell")
	if err := os.WriteFile(shell, []byte("#!/bin/sh\nprintf '%s\\n' \"$*\" >> "+log+"\nexec /bin/sh -c \"$2\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	s.LoginShell = true
	s.Env["SHELL"] = shell
	path := temporaryFile(t, "mcp.json", nil)
	if _, err := s.Connect(jsonGuide(path, "mcpServers"), testBinary("x")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Disconnect(jsonGuide(path, "mcpServers")); err != nil {
		t.Fatal(err)
	}
	if fileExists(log) {
		t.Errorf("the login shell ran: %s", readText(t, log))
	}
}

// Without a home folder no file under `~` is used: taken from the current folder it would be
// a project's own settings.
func TestFindingWithoutAHomeFolderNothingIsWrittenIntoTheCurrentFolder(t *testing.T) {
	project := t.TempDir()
	t.Chdir(project)
	for _, goos := range []string{runtime.GOOS, "windows"} {
		s := &System{OS: goos, Home: "", Env: map[string]string{}, prober: fakeProbe{}, shortNames: func(string) string { return "" }}
		binary := testBinary("opt")
		if goos != runtime.GOOS {
			binary = `C:\opt\troy.exe`
		}
		guides := s.Guides(binary)
		if goos == runtime.GOOS {
			if _, err := s.Connect(guides[3], binary); !isFailure(err) || !strings.Contains(err.Error(), "is not a full path (the home folder is not known), so Troy will not use it.") {
				t.Errorf("%s: Cursor: %v", goos, err)
			}
			if _, _, err := s.AddHook(*guides[0].Hooks, binary); !isFailure(err) {
				t.Errorf("%s: hook: %v", goos, err)
			}
			if _, known := s.IsConnected(guides[3]); known {
				t.Errorf("%s: IsConnected is known", goos)
			}
			if _, known := s.HasHook(guides[0]); known {
				t.Errorf("%s: HasHook is known", goos)
			}
			if s.IsInstalled(guides[3]) {
				t.Errorf("%s: installed", goos)
			}
		}
		for _, folder := range s.extraFolders() {
			if !isAbsoluteOn(goos, folder) {
				t.Errorf("%s: relative tool folder %q", goos, folder)
			}
		}
	}
	entries, _ := os.ReadDir(project)
	if len(entries) != 0 {
		t.Errorf("written into the current folder: %v", entries)
	}
	// $HOME empty: the user database knows the folder.
	if runtime.GOOS != "windows" {
		t.Setenv("HOME", "")
		if homeFolder() == "" {
			t.Error("no home folder from the user database")
		}
	}
}

// Foundation's sortedKeys order: without regard to case, digits by value.
func TestFindingKeysAreInFoundationsOrder(t *testing.T) {
	keys := []string{"Theme", "mcpServers", "server10", "server9", "GitHub", "filesystem", "troy", "A", "a", "b", "x01", "x1", "Ab", "aB", "B"}
	sort.Slice(keys, func(i, j int) bool { return foundationLess(keys[i], keys[j]) })
	// The macOS CI run of TestDarwinFoundationWritesJSONLikePrettyJSON showed this order.
	if got := strings.Join(keys, ","); got != "a,A,aB,Ab,b,B,filesystem,GitHub,mcpServers,server9,server10,Theme,troy,x1,x01" {
		t.Errorf("order %s", got)
	}
}

// Windows: an exec-form hook with another database is the person's own, as with the string form.
func TestFindingAnExecHookWithADatabaseIsThePersonsOwn(t *testing.T) {
	windows := windowsSystem()
	binary := `C:\Program Files\Troy\troy.exe`
	hook, _ := windows.HookFor(binary, "", true)
	text := strings.Replace(hook.Document(), `["context", "--quiet"]`, `["--db", "D:/team/troy.db", "context", "--quiet"]`, 1)
	result, err := windowsRules.adding(hook, &text, "f", windows.sameHook(binary, hook))
	if err != nil || result.tag != addedCustom {
		t.Errorf("adding: %+v %v", result, err)
	}
	removed, err := windowsRules.removing(text, "f")
	if err != nil || removed.removed || !removed.customLeft {
		t.Errorf("removing: %+v %v", removed, err)
	}
}

// Windows: the forms the hook string can take, in their order.
func TestFindingWindowsHookFormsCmdKeepsQuotesOf(t *testing.T) {
	windows := windowsSystem()
	short := map[string]string{`C:\Program Files (x86)\Troy\troy.exe`: `C:\PROGRA~2\Troy\troy.exe`}
	windows.shortNames = func(path string) string { return short[path] }
	// The short name needs no quotes in any shell.
	hook, err := windows.HookFor(`C:\Program Files (x86)\Troy\troy.exe`, "", false)
	if err != nil || hook.Command != "C:/PROGRA~2/Troy/troy.exe context --quiet" || hook.Note != "" {
		t.Errorf("short name: %+v %v", hook, err)
	}
	if !isStandard(windowsRules.kind(mustParse(t, hook.Group())), hook.Command) {
		t.Error("the short form is not Troy's own")
	}
	// Without a short name: cmd /c drops the quotes of a line with ( ) & between them, so no hook.
	for _, path := range []string{`C:\Apps (x86)\Troy\troy.exe`, `C:\Users\Tom & Jerry\troy.exe`} {
		if hook, err := windows.HookFor(path, "", false); !isFailure(err) {
			t.Errorf("%s: %+v", path, hook)
		}
	}
	// A quoted database after a bare binary: cmd keeps the quotes, PowerShell runs it, no note.
	hook, err = windows.HookFor(`C:\x\troy.exe`, `D:\my data\team.db`, false)
	if err != nil || hook.Command != `C:/x/troy.exe --db "D:/my data/team.db" context --quiet` || hook.Note != "" {
		t.Errorf("quoted database: %+v %v", hook, err)
	}
	// Two quoted paths: cmd would take off the first and the last quote of the line.
	if hook, err := windows.HookFor(`C:\Program Files\Troy\troy.exe`, `D:\my data\team.db`, false); !isFailure(err) {
		t.Errorf("two quoted paths: %+v", hook)
	}
}

// A byte order mark in front of config.toml does not hide its first line.
func TestFindingAByteOrderMarkInFrontOfConfigToml(t *testing.T) {
	if !declaresHooksInline("\uFEFF[[hooks.SessionStart]]\r\ncommand = \"x\"\r\n") || !declaresHooksInline("\uFEFFhooks = { }\r\n") {
		t.Error("declaresHooksInline with a mark")
	}
	if command, ok := registeredInTOML("windows", "\uFEFF[mcp_servers.troy]\r\ncommand = 'C:\\x\\troy.exe'\r\nargs = [\"mcp\"]\r\n"); !ok || command != `C:\x\troy.exe` {
		t.Errorf("registeredInTOML %q", command)
	}
	s := testSystem(t)
	path := temporaryFile(t, "config.toml", ptr("\uFEFF[mcp_servers.troy]\r\ncommand = \"/x/troy\"\r\n"))
	if connected(s, Guide{ID: "codex", Name: "Codex", StatusFile: path}) != "yes" {
		t.Error("not connected with a mark")
	}
}
