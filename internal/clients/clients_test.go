package clients

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Swift ClientsTests.

func temporaryFile(t *testing.T, name string, contents *string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if contents != nil {
		writeText(t, path, *contents)
	}
	return path
}

func jsonGuide(path, key string) Guide {
	return Guide{
		ID: "test", Name: "Test Client", Method: Method{Kind: ByJSONFile, Path: path, Key: key},
		StatusFile: path, StatusKey: key, Manual: "{}",
	}
}

func readObject(t *testing.T, path string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	root, ok := parseObject(data)
	if !ok {
		t.Fatalf("%s is not a JSON object: %q", path, data)
	}
	return root
}

func connected(s *System, g Guide) string {
	value, known := s.IsConnected(g)
	if !known {
		return "unknown"
	}
	if value {
		return "yes"
	}
	return "no"
}

func TestClientsConnectMergesIntoAnExistingFile(t *testing.T) {
	s := testSystem(t)
	path := temporaryFile(t, "settings.json", ptr(`{"theme":"dark","mcpServers":{"other":{"command":"x","args":["y"]}}}`))
	client := jsonGuide(path, "mcpServers")
	if connected(s, client) != "no" {
		t.Fatal("connected before")
	}
	binary := testBinary("Applications/Troy.app/Contents/Helpers")
	message, err := s.Connect(client, binary)
	if err != nil || !strings.Contains(message, "Restart Test Client") {
		t.Fatalf("%q %v", message, err)
	}
	if message != "Test Client: added \"troy\" to "+path+". Restart Test Client to load it." {
		t.Errorf("message %q", message)
	}
	root := readObject(t, path)
	if root["theme"] != "dark" {
		t.Error("theme lost")
	}
	servers := root["mcpServers"].(map[string]any)
	if servers["other"] == nil {
		t.Error("other lost")
	}
	troy := servers["troy"].(map[string]any)
	if troy["command"] != binary || len(troy["args"].([]any)) != 1 || troy["args"].([]any)[0] != "mcp" {
		t.Errorf("entry %v", troy)
	}
	if connected(s, client) != "yes" {
		t.Error("not connected after")
	}
	// The previous file is kept.
	if backup := readObject(t, path+".troy-backup"); backup["mcpServers"].(map[string]any)["troy"] != nil {
		t.Error("backup has troy")
	}
	// Connecting again keeps one entry.
	if _, err := s.Connect(client, testBinary("other")); err != nil {
		t.Fatal(err)
	}
	again := readObject(t, path)["mcpServers"].(map[string]any)
	if len(again) != 2 || again["troy"].(map[string]any)["command"] != testBinary("other") {
		t.Errorf("again %v", again)
	}
}

func TestClientsConnectCreatesMissingFileAndFolder(t *testing.T) {
	s := testSystem(t)
	path := filepath.Join(t.TempDir(), "nested", "deeper", "mcp.json")
	client := jsonGuide(path, "servers")
	if connected(s, client) != "no" {
		t.Fatal("connected before")
	}
	if _, err := s.Connect(client, testBinary("usr/local/bin")); err != nil {
		t.Fatal(err)
	}
	if readObject(t, path)["servers"].(map[string]any)["troy"] == nil {
		t.Error("no entry")
	}
	if connected(s, client) != "yes" {
		t.Error("not connected")
	}
	// A new file is written the way Foundation's JSONSerialization writes it on macOS.
	want := "{\n  \"servers\" : {\n    \"troy\" : {\n      \"args\" : [\n        \"mcp\"\n      ],\n      \"command\" : " + foundationString(testBinary("usr/local/bin")) + "\n    }\n  }\n}"
	if got := readText(t, path); got != want {
		t.Errorf("file\n%s\nwant\n%s", got, want)
	}
}

func TestClientsConnectRefusesFilesItCannotParse(t *testing.T) {
	s := testSystem(t)
	path := temporaryFile(t, "settings.json", ptr("// comment\n{ \"mcpServers\": {} }"))
	client := jsonGuide(path, "mcpServers")
	if connected(s, client) != "unknown" {
		t.Error("known")
	}
	_, err := s.Connect(client, testBinary("x"))
	if !isFailure(err) || err.Error() != path+" is not plain JSON, so Troy will not rewrite it. Add this entry by hand:\n{}" {
		t.Errorf("error %v", err)
	}
	if !strings.HasPrefix(readText(t, path), "// comment") {
		t.Error("file changed")
	}
}

func TestClientsDisconnectRemovesOnlyTroy(t *testing.T) {
	s := testSystem(t)
	path := temporaryFile(t, "settings.json", ptr(`{"mcpServers":{"other":{"command":"x"},"troy":{"command":"y","args":["mcp"]}}}`))
	client := jsonGuide(path, "mcpServers")
	if connected(s, client) != "yes" {
		t.Fatal("not connected")
	}
	message, err := s.Disconnect(client)
	if err != nil || message != "Test Client: removed \"troy\" from "+path+"." {
		t.Fatalf("%q %v", message, err)
	}
	servers := readObject(t, path)["mcpServers"].(map[string]any)
	if len(servers) != 1 || servers["other"] == nil {
		t.Errorf("servers %v", servers)
	}
	if connected(s, client) != "no" {
		t.Error("still connected")
	}
	if _, err := s.Disconnect(client); !isFailure(err) || err.Error() != "Test Client has no server named \"troy\" in "+path+"." {
		t.Errorf("second disconnect %v", err)
	}
}

func TestClientsTomlClientsAreRecognisedByTheirSection(t *testing.T) {
	s := testSystem(t)
	path := temporaryFile(t, "config.toml", ptr("model = \"x\"\n\n[mcp_servers.troy]\ncommand = \"/x/troy\"\n"))
	client := Guide{ID: "codex", Name: "Codex", Method: Method{Kind: ByCommand, Argv: []string{"codex"}}, StatusFile: path}
	if connected(s, client) != "yes" {
		t.Error("not connected")
	}
	writeText(t, path, "[mcp_servers.other]\n")
	if connected(s, client) != "no" {
		t.Error("connected")
	}
	// Windows line endings and a quoted name (not in the Swift tests).
	writeText(t, path, "model = \"x\"\r\n[mcp_servers.\"troy\"]\r\ncommand = \"/x/troy\"\r\n")
	if connected(s, client) != "yes" {
		t.Error("not connected with CRLF")
	}
}

func TestClientsGuidesPointAtTheBinary(t *testing.T) {
	mac := &System{OS: "darwin", Home: "/Users/me"}
	guides := mac.Guides("/opt/my tools/troy")
	var ids []string
	for _, guide := range guides {
		ids = append(ids, guide.ID)
		if !strings.Contains(guide.Manual, "troy") || !strings.Contains(guide.Manual, "mcp") {
			t.Errorf("manual of %s: %q", guide.ID, guide.Manual)
		}
	}
	if strings.Join(ids, ",") != "claude-code,codex,claude-desktop,cursor,vscode,gemini" {
		t.Errorf("ids %v", ids)
	}
	if !strings.Contains(guides[0].Manual, "'/opt/my tools/troy'") {
		t.Errorf("manual %q", guides[0].Manual)
	}
	// The exact lines, as the Swift version prints them.
	if guides[0].Manual != "claude mcp add --transport stdio --scope user troy -- '/opt/my tools/troy' mcp" ||
		guides[4].Manual != `code --add-mcp '{"name":"troy","type":"stdio","command":"/opt/my tools/troy","args":["mcp"]}'` ||
		guides[2].Manual != "{\n  \"mcpServers\": {\n    \"troy\": {\"command\": \"/opt/my tools/troy\", \"args\": [\"mcp\"]}\n  }\n}" {
		t.Errorf("manuals %q / %q / %q", guides[0].Manual, guides[4].Manual, guides[2].Manual)
	}
	printed := func(binary, database string) string {
		document, note, err := mac.SessionStartHook(binary, database)
		if err != nil || note != "" {
			t.Fatal(err, note)
		}
		if _, err := parseJSON([]byte(document)); err != nil {
			t.Errorf("not JSON: %s", document)
		}
		return document
	}
	if !strings.Contains(printed("/x/troy", ""), "/x/troy context --quiet") {
		t.Error("printed hook")
	}
	// The printed hook is the one connecting writes, time limit included.
	if !strings.Contains(printed("/x/troy", ""), hookGroup("/x/troy context --quiet")) {
		t.Error("printed group")
	}
	// A server with a database of its own gets a hook that reads the same one.
	if !strings.Contains(printed("/x/troy", "/data/my troy.db"), "/x/troy --db '/data/my troy.db' context --quiet") {
		t.Error("database")
	}
	// The hook runs in whatever folder a session starts in, so a relative path is made absolute here.
	if runtime.GOOS != "windows" {
		here := &System{OS: runtime.GOOS, Home: "/home/me"}
		document, _, _ := here.SessionStartHook("/x/troy", "team/troy.db")
		cwd, _ := os.Getwd()
		if !strings.Contains(document, "--db "+quotePOSIX(filepath.Join(cwd, "team/troy.db"))+" context --quiet") {
			t.Errorf("relative database: %s", document)
		}
	}
}

// Claude Code refuses a tool no rule allows in a session nobody watches, so connecting it
// says which rule to add. Only the person changes their permissions; Troy prints the line.
func TestClientsClaudeCodeSaysWhichPermissionRuleItStillNeeds(t *testing.T) {
	for _, os := range []string{"darwin", "linux", "windows"} {
		guides := (&System{OS: os, Home: "/home/me", prober: fakeProbe{}}).Guides("/x/troy")
		if !strings.Contains(guides[0].FollowUp, `"permissions": { "allow": ["mcp__troy"] }`) {
			t.Errorf("%s: follow-up %q", os, guides[0].FollowUp)
		}
		for _, guide := range guides[1:] {
			if guide.FollowUp != "" {
				t.Errorf("%s: %s has a follow-up", os, guide.ID)
			}
		}
	}
}

// Connecting a client that has hooks also adds the session-start hook, so each guide says
// where that client keeps them. Codex's folder follows CODEX_HOME.
func TestClientsClientsWithHooksSayWhereTheyKeepThem(t *testing.T) {
	mac := &System{OS: "darwin", Home: "/Users/me"}
	guides := mac.Guides("/x/troy")
	if guides[0].Hooks.File != "~/.claude/settings.json" || guides[0].Hooks.InlineFile != "" {
		t.Errorf("Claude Code %+v", guides[0].Hooks)
	}
	if guides[1].ID != "codex" || !strings.Contains(guides[1].Hooks.Note, "only after you have reviewed and trusted it") {
		t.Errorf("Codex %+v", guides[1].Hooks)
	}
	if guides[1].Hooks.File != "~/.codex/hooks.json" || guides[1].Hooks.InlineFile != "~/.codex/config.toml" || guides[1].StatusFile != "~/.codex/config.toml" {
		t.Errorf("Codex files %+v %s", guides[1].Hooks, guides[1].StatusFile)
	}
	for _, guide := range guides[2:] {
		if guide.Hooks != nil {
			t.Errorf("%s has hooks", guide.ID)
		}
	}
	codex := func(env map[string]string) string { return mac.Files(env).CodexHome }
	if codex(nil) != "~/.codex" || codex(map[string]string{"CODEX_HOME": " "}) != "~/.codex" || codex(map[string]string{"CODEX_HOME": "/work/codex/"}) != "/work/codex" {
		t.Error("CODEX_HOME")
	}
	// A second Claude Code profile has its own settings and its own list of servers.
	if f := mac.Files(nil); f.ClaudeSettings != "~/.claude/settings.json" || f.ClaudeState != "~/.claude.json" {
		t.Errorf("Claude files %+v", f)
	}
	if f := mac.Files(map[string]string{"CLAUDE_CONFIG_DIR": "/work/claude/"}); f.ClaudeSettings != "/work/claude/settings.json" || f.ClaudeState != "/work/claude/.claude.json" {
		t.Errorf("Claude files with CLAUDE_CONFIG_DIR %+v", f)
	}
}

// The client's own command runs through the login shell and may be pointed at another
// profile there than this process knows of (an app started from Finder). The hook then goes
// where the server is registered, not into the default profile.
func TestClientsTheHookGoesToTheProfileTheClientsCommandUses(t *testing.T) {
	mac := &System{OS: "darwin", Home: "/Users/me"}
	shell := map[string]string{"CLAUDE_CONFIG_DIR": "/work/claude", "CODEX_HOME": "/work/codex"}
	guides := mac.guides("/x/troy", map[string]string{})
	claude := mac.settled(guides[0], map[string]string{}, func() map[string]string { return shell })
	if claude.StatusFile != "/work/claude/.claude.json" || claude.Hooks.File != "/work/claude/settings.json" {
		t.Errorf("Claude Code %s %+v", claude.StatusFile, claude.Hooks)
	}
	if claude.Hooks.Note != guides[0].Hooks.Note || claude.Manual != guides[0].Manual {
		t.Error("note or manual changed")
	}
	codex := mac.settled(guides[1], map[string]string{}, func() map[string]string { return shell })
	if codex.StatusFile != "/work/codex/config.toml" || codex.Hooks.File != "/work/codex/hooks.json" || codex.Hooks.InlineFile != "/work/codex/config.toml" {
		t.Errorf("Codex %s %+v", codex.StatusFile, codex.Hooks)
	}
	// Nothing to learn from the shell: as it was.
	if same := mac.settled(guides[0], map[string]string{}, func() map[string]string { return map[string]string{} }); same.StatusFile != guides[0].StatusFile || *same.Hooks != *guides[0].Hooks {
		t.Error("changed without a reason")
	}
	// A guide that was built to point somewhere else keeps its files, as does a client without hooks.
	elsewhere := guides[0]
	place := *elsewhere.Hooks
	place.File = "/tmp/elsewhere/settings.json"
	elsewhere.Hooks = &place
	if kept := mac.settled(elsewhere, map[string]string{}, func() map[string]string { return shell }); kept.Hooks.File != "/tmp/elsewhere/settings.json" || kept.StatusFile != guides[0].StatusFile {
		t.Error("a guide pointing elsewhere was re-aimed")
	}
	if kept := mac.settled(guides[2], map[string]string{}, func() map[string]string { return shell }); kept.StatusFile != guides[2].StatusFile {
		t.Error("Claude Desktop was re-aimed")
	}
}

func TestClientsTheRegisteredCommandIsReadFromEitherKindOfSettingsFile(t *testing.T) {
	s := testSystem(t)
	json := temporaryFile(t, "settings.json", ptr(`{"mcpServers":{"other":{"command":"x"},"troy":{"command":"/opt/my tools/troy","args":["mcp"]}}}`))
	if command, ok := s.registeredCommand(jsonGuide(json, "mcpServers")); !ok || command != "/opt/my tools/troy" {
		t.Errorf("JSON: %q %v", command, ok)
	}
	toml := temporaryFile(t, "config.toml", ptr("[mcp_servers.other]\ncommand = \"x\"\n\n[mcp_servers.troy]\nargs = [\"mcp\"]\ncommand = \"/opt/my tools/troy\"\n\n[tui]\ncommand = \"y\"\n"))
	codex := Guide{ID: "codex", Name: "Codex", Method: Method{Kind: ByCommand, Argv: []string{"codex"}}, StatusFile: toml}
	if command, ok := s.registeredCommand(codex); !ok || command != "/opt/my tools/troy" {
		t.Errorf("TOML: %q %v", command, ok)
	}
	// Not registered, or no file: nothing to tell.
	writeText(t, toml, "[mcp_servers.other]\ncommand = \"x\"\n")
	if _, ok := s.registeredCommand(codex); ok {
		t.Error("TOML without troy")
	}
	if _, ok := s.registeredCommand(jsonGuide(json+".missing", "mcpServers")); ok {
		t.Error("missing file")
	}
	// A Windows path as a TOML basic string and as a literal string (not in the Swift tests).
	windows := &System{OS: "windows", Home: `C:\Users\me`}
	if command, ok := registeredInTOML("windows", "[mcp_servers.troy]\ncommand = \"C:\\\\Program Files\\\\Troy\\\\troy.exe\"\n"); !ok || command != `C:\Program Files\Troy\troy.exe` {
		t.Errorf("basic string: %q", command)
	}
	if command, ok := registeredInTOML("windows", "[mcp_servers.troy]\ncommand = 'C:\\Program Files\\Troy\\troy.exe'\n"); !ok || command != `C:\Program Files\Troy\troy.exe` {
		t.Errorf("literal string: %q", command)
	}
	if _, ok := registeredInTOML("darwin", "[mcp_servers.troy]\ncommand = '/x/troy'\n"); ok {
		t.Error("a literal string on macOS (the Swift version reads none)")
	}
	if !windows.sameBinary(`c:/program files/troy/TROY.EXE`, `C:\Program Files\Troy\troy.exe`) || s.OS != "windows" && s.sameBinary("/X/troy", "/x/troy") {
		t.Error("sameBinary")
	}
}

// A JSON settings file keeps its line endings and byte order mark (not in the Swift tests).
func TestClientsEditKeepsLineEndingsAndByteOrderMark(t *testing.T) {
	s := testSystem(t)
	path := temporaryFile(t, "settings.json", ptr("\xEF\xBB\xBF{\r\n  \"theme\" : \"dark\"\r\n}\r\n"))
	if _, err := s.Connect(jsonGuide(path, "mcpServers"), testBinary("x")); err != nil {
		t.Fatal(err)
	}
	text := readText(t, path)
	if !strings.HasPrefix(text, "\xEF\xBB\xBF{\r\n  \"mcpServers\" : {\r\n") || strings.Count(text, "\n") != strings.Count(text, "\r\n") {
		t.Errorf("%q", text)
	}
	plain := temporaryFile(t, "plain.json", ptr("{}\n"))
	if _, err := s.Connect(jsonGuide(plain, "mcpServers"), testBinary("x")); err != nil {
		t.Fatal(err)
	}
	if text := readText(t, plain); strings.HasPrefix(text, "\xEF\xBB\xBF") || strings.Contains(text, "\r") {
		t.Errorf("%q", text)
	}
}

func TestClientsIsInstalled(t *testing.T) {
	s := testSystem(t)
	home := s.Home
	g := Guide{ID: "x", Name: "X", Method: Method{Kind: ByCommand, Argv: []string{"succeed"}}, StatusFile: filepath.Join(home, "x.json")}
	if !s.IsInstalled(g) {
		t.Error("a tool on PATH")
	}
	g.Method.Argv = []string{"no-such-tool"}
	if s.IsInstalled(g) {
		t.Error("a settings file directly in the home folder does not count")
	}
	g.StatusFile = "~/" + ".x/settings.json"
	if s.OS == "windows" {
		g.StatusFile = `~\.x\settings.json`
	}
	if s.IsInstalled(g) {
		t.Error("no folder")
	}
	if err := os.MkdirAll(filepath.Join(home, ".x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if !s.IsInstalled(g) {
		t.Error("a settings folder of its own")
	}
	g.AppPaths = []string{filepath.Join(home, "App")}
	g.StatusFile = filepath.Join(home, "x.json")
	_ = os.Mkdir(filepath.Join(home, "App"), 0o755)
	if !s.IsInstalled(g) {
		t.Error("the app")
	}
}
