package clients

import (
	"path/filepath"
	"runtime"
	"testing"
)

// The composed replies neither the Swift nor the first Go tests pin, against the Swift
// templates (from the first review).
func TestComposedReplies(t *testing.T) {
	s := testSystem(t)
	home := t.TempDir()
	file := filepath.Join(home, "hooks.json")
	status := filepath.Join(home, "config.toml")
	client := Guide{
		ID: "test", Name: "Test Client", Method: Method{Kind: ByCommand, Argv: []string{"succeed"}}, RemoveArgv: []string{"succeed"},
		StatusFile: status, Hooks: &HooksPlace{File: file, Note: "Note."},
	}
	x := testBinary("x")
	check := func(name, got, want string) {
		t.Helper()
		if got != want {
			t.Errorf("%s\n got %q\nwant %q", name, got, want)
		}
	}
	got, err := s.Connect(client, x)
	check("connect", got, `Test Client: registered the server "troy". Added the session-start hook to `+file+`. Note.`)
	got, err = s.Disconnect(client)
	check("disconnect", got, `Test Client: removed the server "troy". Removed the session-start hook from `+file+`.`)
	got, err = s.Disconnect(client)
	check("disconnect again", got, `Test Client: removed the server "troy".`)
	own := `{ "hooks": { "SessionStart": [ { "matcher": "resume", "hooks": [ { "type": "command", "command": "/x/troy context --quiet" } ] }, ` + hookGroup(hookCommand(t, s, x)) + ` ] } }`
	writeText(t, file, own)
	got, err = s.Disconnect(client)
	check("disconnect with a hook of the person's own", got, `Test Client: removed the server "troy". Removed the session-start hook from `+file+`. A hook of your own that runs Troy is still in `+file+`.`)
	writeText(t, file, "// mine\n{}")
	got, err = s.Disconnect(client)
	check("disconnect, hooks file not JSON", got, `Test Client: removed the server "troy". The session-start hook is still in `+file+`: `+file+` is not plain JSON, so Troy will not edit it.`)
	got, err = s.Connect(client, x)
	check("connect, hooks file not JSON", got, `Test Client: registered the server "troy". The session-start hook was not added: `+file+` is not plain JSON, so Troy will not edit it.`)
	writeText(t, file, `{"hooks":{"SessionStart":{}}}`)
	got, err = s.Connect(client, "troy")
	check("connect, no full path", got, `Test Client: registered the server "troy". The session-start hook was not added: the troy binary's full path is not known (got "troy"), and a hook needs it.`)
	got, err = s.Connect(client, x)
	check("connect, list is a table", got, `Test Client: registered the server "troy". The session-start hook was not added: "hooks.SessionStart" in `+file+` is not a list, so Troy will not edit it.`)
	writeText(t, status, "[[hooks.Stop]]\n")
	inline := client
	inline.Hooks = &HooksPlace{File: file, InlineFile: status, Note: "Note."}
	got, err = s.Connect(inline, x)
	check("connect, inline hooks", got, `Test Client: registered the server "troy". The session-start hook was not added: `+status+" declares hooks itself, and a second place for them makes the client warn at every start. Add Troy's hook there by hand: `troy guide --hook` prints the command.")
	// No command to remove with, and a TOML file.
	toml := Guide{ID: "codex", Name: "Codex", Method: Method{Kind: ByCommand, Argv: []string{"succeed"}}, StatusFile: status}
	_, err = s.Disconnect(toml)
	if err == nil || err.Error() != "Remove the [mcp_servers.troy] section from "+status+" by hand." {
		t.Errorf("by hand: %v", err)
	}
	// A missing tool.
	missing := client
	missing.Method = Method{Kind: ByCommand, Argv: []string{"no-such-tool", "mcp", "add", "troy", "--", "/opt/my tools/troy"}}
	_, err = s.Connect(missing, x)
	want := "The command \"no-such-tool\" was not found. Install it, or run this yourself:\nno-such-tool mcp add troy -- '/opt/my tools/troy'"
	if runtime.GOOS == "windows" {
		want = "The command \"no-such-tool\" was not found. Install it, or run this yourself:\nno-such-tool mcp add troy \"--\" \"/opt/my tools/troy\""
	}
	if err == nil || err.Error() != want {
		t.Errorf("missing tool: %v", err)
	}
	_, err = s.Connect(Guide{ID: "t", Name: "T", Method: Method{Kind: ByCommand}}, x)
	if err == nil || err.Error() != "Nothing to run." {
		t.Errorf("nothing to run: %v", err)
	}
	// Removing from a JSON file that is not there.
	_, err = s.Disconnect(jsonGuide(filepath.Join(home, "none.json"), "mcpServers"))
	if err == nil || err.Error() != `Test Client has no server named "troy" in `+filepath.Join(home, "none.json")+`.` {
		t.Errorf("no file: %v", err)
	}
}
