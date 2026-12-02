package clients

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Swift HookTests, the part on files.

func hookGuide(hooks, inline string) Guide {
	return Guide{
		ID: "test", Name: "Test Client", Method: Method{Kind: ByCommand, Argv: []string{"succeed"}}, RemoveArgv: []string{"succeed"},
		StatusFile: hooks, Hooks: &HooksPlace{File: hooks, InlineFile: inline, Note: "It runs once trusted."},
	}
}

func hasHook(s *System, g Guide) string {
	has, known := s.HasHook(g)
	if !known {
		return "unknown"
	}
	if has {
		return "yes"
	}
	return "no"
}

func TestHookConnectingAddsTheHookAndDisconnectingTakesItOut(t *testing.T) {
	s := testSystem(t)
	home := t.TempDir()
	file := filepath.Join(home, "nested", "hooks.json")
	client := hookGuide(file, filepath.Join(home, "config.toml"))
	if hasHook(s, client) != "no" {
		t.Fatal("hook before")
	}
	x, y := testBinary("x"), testBinary("y")
	commandX, commandY := hookCommand(t, s, x), hookCommand(t, s, y)

	// No file yet: it is written, in a folder that is made for it.
	if got := s.hookAdded(client, x); got != " Added the session-start hook to "+file+". It runs once trusted." {
		t.Errorf("added %q", got)
	}
	if readText(t, file) != HookDocument(commandX)+"\n" {
		t.Errorf("file %q", readText(t, file))
	}
	if hasHook(s, client) != "yes" {
		t.Error("no hook after adding")
	}
	if got := s.hookAdded(client, x); got != " The session-start hook is already in "+file+". It runs once trusted." {
		t.Errorf("again %q", got)
	}
	if got := s.hookAdded(client, y); got != " The session-start hook in "+file+" now runs this binary. It runs once trusted." {
		t.Errorf("moved %q", got)
	}
	if !strings.Contains(readText(t, file), jsonString(commandY)) {
		t.Error("not updated")
	}
	if got := s.hookRemoved(client); got != " Removed the session-start hook from "+file+"." {
		t.Errorf("removed %q", got)
	}
	if hasHook(s, client) != "no" {
		t.Error("hook after removing")
	}
	if got := s.hookRemoved(client); got != "" {
		t.Errorf("removed again %q", got)
	}

	// A file other tools use: what was there is still there, byte for byte, and a copy of
	// the file as it was is kept.
	writeText(t, file, shared)
	change, _, err := s.AddHook(*client.Hooks, x)
	if err != nil || change != HookAdded {
		t.Fatalf("%v %v", change, err)
	}
	after := readText(t, file)
	if strings.ReplaceAll(after, ",\n      "+hookGroup(commandX), "") != shared {
		t.Errorf("after %q", after)
	}
	if readText(t, file+".troy-backup") != shared {
		t.Error("backup")
	}
	removed, customLeft, err := s.RemoveHook(*client.Hooks)
	if err != nil || !removed || customLeft {
		t.Errorf("%v %v %v", removed, customLeft, err)
	}
	if readText(t, file) != shared {
		t.Error("not given back")
	}
}

func TestHookAHookThatCannotBeAddedIsReportedAndNothingIsWritten(t *testing.T) {
	s := testSystem(t)
	home := t.TempDir()
	file := filepath.Join(home, "hooks.json")
	settings := filepath.Join(home, "config.toml")
	client := hookGuide(file, settings)
	x := testBinary("x")

	// The client's settings declare hooks themselves: a second place would make it warn.
	writeText(t, settings, "[[hooks.Stop]]\n")
	if got := s.hookAdded(client, x); !strings.HasPrefix(got, " The session-start hook was not added: "+settings+" declares hooks itself") {
		t.Errorf("inline %q", got)
	}
	if fileExists(file) {
		t.Error("written")
	}
	writeText(t, settings, "[features]\nhooks = true\n")

	// A file that is not plain JSON, and a hook of the person's own.
	writeText(t, file, "// mine\n{}")
	if got := s.hookAdded(client, x); got != " The session-start hook was not added: "+file+" is not plain JSON, so Troy will not edit it." {
		t.Errorf("not JSON %q", got)
	}
	if hasHook(s, client) != "unknown" {
		t.Error("hasHook of a file that is not JSON")
	}
	if readText(t, file) != "// mine\n{}" {
		t.Error("changed")
	}
	own := `{ "hooks": { "SessionStart": [ { "matcher": "resume", "hooks": [ { "type": "command", "command": "/x/troy context --quiet" } ] } ] } }`
	writeText(t, file, own)
	if got := s.hookAdded(client, x); got != " "+file+" already has a hook of your own that runs Troy; it was left as it is." {
		t.Errorf("own %q", got)
	}
	if got := s.hookRemoved(client); got != " A hook of your own that runs Troy is still in "+file+"." {
		t.Errorf("own removed %q", got)
	}
	if readText(t, file) != own {
		t.Error("own changed")
	}
	// A client without hooks says nothing about them.
	none := client
	none.Hooks = nil
	if s.hookAdded(none, x) != "" || s.hookRemoved(none) != "" || hasHook(s, none) != "unknown" {
		t.Error("a client without hooks")
	}
}

// What is on disk comes back byte for byte around the added hook: a byte order mark stays,
// and a file that is not valid text is not touched.
func TestHookTheFilesBytesAreKept(t *testing.T) {
	s := testSystem(t)
	file := filepath.Join(t.TempDir(), "hooks.json")
	place := *hookGuide(file, "").Hooks
	mark := "\xEF\xBB\xBF"
	writeText(t, file, mark+"{}")
	if change, _, err := s.AddHook(place, testBinary("x")); err != nil || change != HookAdded {
		t.Fatal(change, err)
	}
	written := readText(t, file)
	if !strings.HasPrefix(written, mark) {
		t.Error("mark lost")
	}
	if _, ok := parseObject([]byte(written)); !ok {
		t.Error("not JSON")
	}
	if removed, _, err := s.RemoveHook(place); err != nil || !removed {
		t.Fatal(removed, err)
	}
	if !strings.HasPrefix(readText(t, file), mark) {
		t.Error("mark lost on removing")
	}

	broken := string([]byte{0x7B, 0x22, 0xFF, 0xFE, 0x22, 0x3A, 0x31, 0x7D}) // {"<two bytes that are no text>":1}
	writeText(t, file, broken)
	if _, _, err := s.AddHook(place, testBinary("x")); !isFailure(err) || err.Error() != file+" is not text Troy can read, so Troy will not edit it." {
		t.Errorf("broken %v", err)
	}
	if readText(t, file) != broken {
		t.Error("broken changed")
	}
}

func TestHookAHookNeedsTheBinarysFullPath(t *testing.T) {
	s := testSystem(t)
	home := t.TempDir()
	client := hookGuide(filepath.Join(home, "hooks.json"), "")
	if got := s.hookAdded(client, "troy"); !strings.HasPrefix(got, " The session-start hook was not added: the troy binary's full path is not known") {
		t.Errorf("%q", got)
	}
	if fileExists(filepath.Join(home, "hooks.json")) {
		t.Error("written")
	}
}

// A run that stopped half way is finished by running the same command again: a client that
// refuses to register a name twice still gets the hook, and a server that is already gone
// does not keep the hook from being removed.
func TestHookConnectingAgainFinishesWhatAFirstRunLeft(t *testing.T) {
	s := testSystem(t)
	home := t.TempDir()
	file := filepath.Join(home, "hooks.json")
	status := filepath.Join(home, "config.toml")
	client := func(adding, removing string) Guide {
		return Guide{
			ID: "test", Name: "Test Client", Method: Method{Kind: ByCommand, Argv: []string{adding}}, RemoveArgv: []string{removing},
			StatusFile: status, Hooks: &HooksPlace{File: file, Note: "Note."},
		}
	}
	x, old := testBinary("x"), testBinary("old")
	// Registered before, and the client's own command refuses to do it twice.
	writeText(t, status, "[mcp_servers.troy]\ncommand = "+jsonString(x)+"\n")
	again, err := s.Connect(client("fail", "succeed"), x)
	if err != nil || again != "Test Client: the server \"troy\" is already registered. Added the session-start hook to "+file+". Note." {
		t.Errorf("%q %v", again, err)
	}
	if hasHook(s, client("fail", "succeed")) != "yes" {
		t.Error("no hook")
	}
	// The usual way.
	usual, err := s.Connect(client("succeed", "succeed"), x)
	if err != nil || usual != "Test Client: registered the server \"troy\". The session-start hook is already in "+file+". Note." {
		t.Errorf("%q %v", usual, err)
	}

	// The server is gone, the hook is not: removing still takes the hook out, once.
	writeText(t, status, "")
	gone, err := s.Disconnect(client("succeed", "fail"))
	if err != nil || gone != "Test Client: the server \"troy\" was not registered. Removed the session-start hook from "+file+"." {
		t.Errorf("%q %v", gone, err)
	}
	if _, err := s.Disconnect(client("succeed", "fail")); !isFailure(err) {
		t.Errorf("second removal %v", err)
	}
	// Not registered and the command fails: that is still an error, and no hook is added.
	if _, err := s.Connect(client("fail", "succeed"), x); !isFailure(err) || !strings.HasPrefix(err.Error(), "\"fail\" exited with status 1.") {
		t.Errorf("failed command %v", err)
	}
	if hasHook(s, client("succeed", "succeed")) != "no" {
		t.Error("hook added")
	}

	// Registered for a binary that is somewhere else now: repairing only the hook would
	// leave the server starting the old one, so that is said and nothing is added.
	writeText(t, status, "[mcp_servers.\"troy\"]\ncommand = "+jsonString(old)+"\nargs = [\"mcp\"]\n")
	if connected(s, client("succeed", "succeed")) != "yes" {
		t.Error("not connected")
	}
	if command, ok := s.registeredCommand(client("succeed", "succeed")); !ok || command != old {
		t.Errorf("registered %q", command)
	}
	_, err = s.Connect(client("fail", "succeed"), x)
	if !isFailure(err) || !strings.Contains(err.Error(), "that runs "+old+", not "+x) || !strings.Contains(err.Error(), "troy connect test --remove") {
		t.Errorf("connected over another binary: %v", err)
	}
	if hasHook(s, client("succeed", "succeed")) != "no" {
		t.Error("hook added")
	}

	// Whether the server is registered cannot be told (something is there that cannot be
	// read): a failed removal is then an error, and the hook stays. The Swift test takes the
	// read permission away; a folder in the file's place does the same for every user, root
	// included, and on Windows.
	if got, err := s.Connect(client("succeed", "succeed"), x); err != nil || !strings.Contains(got, "Added the session-start hook") {
		t.Fatalf("%q %v", got, err)
	}
	if err := os.Remove(status); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(status, 0o755); err != nil {
		t.Fatal(err)
	}
	if connected(s, client("succeed", "fail")) != "unknown" {
		t.Error("known")
	}
	if _, err := s.Disconnect(client("succeed", "fail")); !isFailure(err) {
		t.Errorf("removal %v", err)
	}
	if hasHook(s, client("succeed", "succeed")) != "yes" {
		t.Error("hook gone")
	}
}

// The tool's arguments arrive as they were given, spaces and all (not in the Swift tests). On
// macOS and Linux without the login shell the tool is started directly; on Windows a real
// .exe is started directly.
func TestHookToolsGetTheirArgumentsAsGiven(t *testing.T) {
	s := testSystem(t)
	log := filepath.Join(t.TempDir(), "args.log")
	s.Env["TROY_CLIENTS_FAKE_LOG"] = log
	args := []string{"succeed", "mcp", "add", "troy", "--", `C:\Program Files (x86)\Troy\troy.exe`, "it's \"quoted\"", "a&b|c", "mcp"}
	if err := s.run(args); err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(readText(t, log)); got != `["mcp","add","troy","--","C:\\Program Files (x86)\\Troy\\troy.exe","it's \"quoted\"","a\u0026b|c","mcp"]` {
		t.Errorf("arguments %s", got)
	}
	if err := s.run([]string{"no-such-tool", "a b"}); err == nil || !strings.HasPrefix(err.Error(), "The command \"no-such-tool\" was not found. Install it, or run this yourself:\nno-such-tool ") {
		t.Errorf("missing tool %v", err)
	}
	if runtime.GOOS != "windows" {
		if s.Locate("succeed") != filepath.Join(fakeTools, "succeed") {
			t.Errorf("locate %q", s.Locate("succeed"))
		}
	}
}
