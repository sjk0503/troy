package clients

import (
	"path/filepath"
	"strings"
	"testing"
)

// The session-trail hooks (`troy trail --quiet` on SessionEnd and PreCompact) go into the same
// hooks file as the session-start hook, under the same rules: at the end of each list, only
// Troy's own changed or removed, everything else left byte for byte.

func trailGuide(hooks string) Guide {
	guide := hookGuide(hooks, "")
	guide.Hooks.Trail = true
	guide.Hooks.TrailNote = "It asks for trust again."
	return guide
}

func trailCommand(t *testing.T, s *System, binary string) string {
	t.Helper()
	hook, err := s.TrailHookFor(binary, false)
	if err != nil {
		t.Fatal(err)
	}
	return hook.Command
}

// trailDocument is what connecting writes into an empty file for binary.
func trailDocument(t *testing.T, s *System, binary string) string {
	t.Helper()
	trail := hookGroupWith(trailCommand(t, s, binary), TrailHookTimeout)
	return "{\n  \"hooks\": {\n    \"SessionStart\": [\n      " + hookGroup(hookCommand(t, s, binary)) + "\n    ],\n" +
		"    \"SessionEnd\": [ " + trail + " ],\n" +
		"    \"PreCompact\": [ " + trail + " ]\n  }\n}\n"
}

func TestTrailHooksAreAddedWithTheSessionStartHookInOneWrite(t *testing.T) {
	s := testSystem(t)
	file := filepath.Join(t.TempDir(), "hooks.json")
	client := trailGuide(file)
	x, y := testBinary("x"), testBinary("y")
	if !strings.HasSuffix(trailCommand(t, s, x), "troy trail --quiet") && !strings.HasSuffix(trailCommand(t, s, x), "troy.exe trail --quiet") {
		t.Errorf("command %q", trailCommand(t, s, x))
	}

	got := s.hookAdded(client, x)
	want := " Added the session-start hook to " + file + ". It runs once trusted. Added the session-trail hooks (SessionEnd, PreCompact) to " + file + ". It asks for trust again."
	if got != want {
		t.Errorf("added %q", got)
	}
	if text := readText(t, file); text != trailDocument(t, s, x) {
		t.Errorf("file %q", text)
	}
	if fileExists(file + ".troy-backup") {
		t.Error("a backup of a file that did not exist")
	}

	// Again: nothing changes, and nothing asks for trust again.
	before := readText(t, file)
	if got := s.hookAdded(client, x); got != " The session-start hook is already in "+file+". It runs once trusted. The session-trail hooks (SessionEnd, PreCompact) are already in "+file+"." {
		t.Errorf("again %q", got)
	}
	if readText(t, file) != before {
		t.Error("rewritten")
	}

	// The binary moved: every hook is changed where it stands.
	if got := s.hookAdded(client, y); got != " The session-start hook in "+file+" now runs this binary. It runs once trusted. The session-trail hooks in "+file+" now run this binary. It asks for trust again." {
		t.Errorf("moved %q", got)
	}
	moved := strings.ReplaceAll(before, jsonString(hookCommand(t, s, x)), jsonString(hookCommand(t, s, y)))
	moved = strings.ReplaceAll(moved, jsonString(trailCommand(t, s, x)), jsonString(trailCommand(t, s, y)))
	if text := readText(t, file); text != moved || moved == before {
		t.Errorf("moved file %q", text)
	}

	// Removing takes all three out and leaves the lists.
	if got := s.hookRemoved(client); got != " Removed the session-start hook from "+file+". Removed the session-trail hooks from "+file+"." {
		t.Errorf("removed %q", got)
	}
	if text := readText(t, file); text != "{\n  \"hooks\": {\n    \"SessionStart\": [],\n    \"SessionEnd\": [],\n    \"PreCompact\": []\n  }\n}\n" {
		t.Errorf("after removing %q", text)
	}
}

// Other tools' hooks on the same events: Troy's go after them, and removing Troy's gives the
// file back exactly as it was.
const sharedEvents = `{
  "model": "x",
  "hooks": {
    "SessionEnd": [
      { "hooks": [ { "type": "command", "command": "/opt/other/save-notes", "timeout": 2 } ] }
    ],
    "PreCompact": [
      { "matcher": "auto", "hooks": [ { "type": "command", "command": "echo compacting" } ] }
    ],
    "Stop": [
      { "hooks": [ { "type": "command", "command": "/opt/other/stop" } ] }
    ]
  }
}
`

func TestTrailHooksLeaveEveryOtherHookUntouched(t *testing.T) {
	s := testSystem(t)
	file := filepath.Join(t.TempDir(), "settings.json")
	client := trailGuide(file)
	x := testBinary("x")
	writeText(t, file, sharedEvents)

	s.hookAdded(client, x)
	text := readText(t, file)
	trail := hookGroupWith(trailCommand(t, s, x), TrailHookTimeout)
	for _, want := range []string{
		"\"save-notes\", \"timeout\": 2 } ] },\n      " + trail + "\n    ],",
		"\"echo compacting\" } ] },\n      " + trail + "\n    ],",
	} {
		if !strings.Contains(strings.ReplaceAll(text, "/opt/other/save-notes", "save-notes"), want) {
			t.Errorf("%q is not in %q", want, text)
		}
	}
	if !strings.Contains(text, "\"Stop\": [\n      { \"hooks\": [ { \"type\": \"command\", \"command\": \"/opt/other/stop\" } ] }\n    ]") {
		t.Errorf("Stop changed: %q", text)
	}
	if readText(t, file+".troy-backup") != sharedEvents {
		t.Error("the backup is not the file as it was")
	}

	removed, _, err := s.RemoveHook(*client.Hooks)
	if err != nil || !removed {
		t.Fatalf("%v %v", removed, err)
	}
	// The session-start list Troy made stays, empty; everything else is as it was.
	if got := readText(t, file); strings.Replace(got, ",\n    \"SessionStart\": []", "", 1) != sharedEvents {
		t.Errorf("not given back: %q", got)
	}
}

func TestTrailHooksOfThePersonsOwnAreLeftAlone(t *testing.T) {
	s := testSystem(t)
	file := filepath.Join(t.TempDir(), "hooks.json")
	client := trailGuide(file)
	x := testBinary("x")
	// A trail hook with a matcher: the person's arrangement. It counts as there, on its event.
	own := `{ "hooks": { "SessionEnd": [ { "matcher": "logout", "hooks": [ { "type": "command", "command": "/x/troy trail --quiet", "timeout": 3 } ] } ] } }`
	writeText(t, file, own)
	got := s.hookAdded(client, x)
	if !strings.Contains(got, "Added the session-trail hooks (SessionEnd, PreCompact)") || !strings.Contains(got, "A session-trail hook of your own that runs Troy is in "+file+"; it was left as it is.") {
		t.Errorf("added %q", got)
	}
	text := readText(t, file)
	if !strings.HasPrefix(text, `{ "hooks": { "SessionEnd": [ { "matcher": "logout", "hooks": [ { "type": "command", "command": "/x/troy trail --quiet", "timeout": 3 } ] } ]`) ||
		strings.Count(text, "trail --quiet") != 2 {
		t.Errorf("file %q", text)
	}
	got = s.hookRemoved(client)
	if !strings.Contains(got, "A session-trail hook of your own that runs Troy is still in "+file+".") {
		t.Errorf("removed %q", got)
	}
	if text := readText(t, file); !strings.Contains(text, `"matcher": "logout"`) || strings.Count(text, "trail --quiet") != 1 {
		t.Errorf("after removing %q", text)
	}
}

func TestTrailHooksThatCannotBeAddedKeepNothingElseOut(t *testing.T) {
	s := testSystem(t)
	file := filepath.Join(t.TempDir(), "hooks.json")
	client := trailGuide(file)
	x := testBinary("x")
	// A PreCompact that is no list: the trail is not added at all, the session-start hook is.
	odd := `{ "hooks": { "PreCompact": "mine" } }`
	writeText(t, file, odd)
	got := s.hookAdded(client, x)
	if got != " Added the session-start hook to "+file+". It runs once trusted. The session-trail hooks were not added: \"hooks.PreCompact\" in "+file+" is not a list, so Troy will not edit it." {
		t.Errorf("added %q", got)
	}
	text := readText(t, file)
	if strings.Contains(text, "trail --quiet") || !strings.Contains(text, "context --quiet") || !strings.Contains(text, `"PreCompact": "mine"`) {
		t.Errorf("file %q", text)
	}
	// Removing takes the start hook out and says why the trail list was left.
	got = s.hookRemoved(client)
	if !strings.HasPrefix(got, " Removed the session-start hook from "+file+". The session-trail hooks were left in "+file+": ") {
		t.Errorf("removed %q", got)
	}
}

func TestTrailHookRulesKnowTheirOwnWords(t *testing.T) {
	rules := hookRules{}.forSpec(trailSpec("SessionEnd"))
	trail, start := map[string]any{}, map[string]any{}
	for _, item := range []struct {
		group map[string]any
		text  string
	}{{trail, `{ "hooks": [ { "type": "command", "command": "/opt/troy trail --quiet", "timeout": 3 } ] }`},
		{start, `{ "hooks": [ { "type": "command", "command": "/opt/troy context --quiet", "timeout": 10 } ] }`}} {
		parsed, _ := parseJSON([]byte(item.text))
		for key, value := range parsed.(map[string]any) {
			item.group[key] = value
		}
	}
	if kind := rules.kind(trail); kind.tag != kindStandard || kind.hook.Command != "/opt/troy trail --quiet" {
		t.Errorf("trail %+v", kind)
	}
	if kind := rules.kind(start); kind.tag != kindOther {
		t.Errorf("a session-start hook taken for a trail hook: %+v", kind)
	}
	if kind := (hookRules{}).kind(trail); kind.tag != kindOther {
		t.Errorf("a trail hook taken for a session-start hook: %+v", kind)
	}
	// Another time limit is the person's choice.
	other, _ := parseJSON([]byte(`{ "hooks": [ { "type": "command", "command": "/opt/troy trail --quiet", "timeout": 10 } ] }`))
	if kind := rules.kind(other); kind.tag != kindCustom {
		t.Errorf("another time limit %+v", kind)
	}
}

// The trail goes to Claude Code only. Codex does not let a hook find its own thread's server by
// the client process, so connecting Codex adds the session-start hook alone; disconnecting it
// still takes out trail hooks that an earlier connect wrote.
func TestTrailHooksAreForClaudeCodeOnly(t *testing.T) {
	mac := &System{OS: "darwin", Home: "/Users/me"}
	for _, guide := range mac.guides("/x/troy", map[string]string{}) {
		if guide.Hooks == nil {
			continue
		}
		if want := guide.ID == "claude-code"; guide.Hooks.Trail != want {
			t.Errorf("%s: trail %v", guide.ID, guide.Hooks.Trail)
		}
	}

	s := testSystem(t)
	file := filepath.Join(t.TempDir(), "hooks.json")
	x := testBinary("x")
	if got := s.hookAdded(trailGuide(file), x); !strings.Contains(got, "Added the session-trail hooks") {
		t.Fatalf("added %q", got)
	}
	// The same file connected later without the trail, as Codex now is.
	client := hookGuide(file, "")
	if got := s.hookAdded(client, x); strings.Contains(got, "session-trail") {
		t.Errorf("connect without the trail mentioned it: %q", got)
	}
	if got := s.hookRemoved(client); got != " Removed the session-start hook from "+file+". Removed the session-trail hooks from "+file+"." {
		t.Errorf("removed %q", got)
	}
	if text := readText(t, file); strings.Contains(text, "trail") {
		t.Errorf("a trail hook is left: %q", text)
	}
}
