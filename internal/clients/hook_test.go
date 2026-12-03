package clients

import (
	"encoding/json"
	"strings"
	"testing"
)

// The session-start hook in a client's hooks file (Swift HookTests). The file belongs to the
// person and to other tools, so these tests are mostly about what must not change. The rules
// here are the macOS and Linux ones; hook_windows_rules_test.go has the Windows forms.

const ours = "/Applications/Troy.app/Contents/Helpers/troy context --quiet"

// shared is a hooks file as another tool keeps it: several events, one group each, two-space indentation.
const shared = `{
  "hooks": {
    "SessionStart": [
      {
        "hooks": [
          {
            "type": "command",
            "command": ": other-tool; if [ -n \"${PANE-}\" ]; then echo \"[x]\" ] } ; fi",
            "timeout": 10,
            "statusMessage": "Reporting"
          }
        ]
      }
    ],
    "Stop": [
      { "hooks": [ { "type": "command", "command": "true" } ] }
    ]
  }
}
`

var unixRules = hookRules{}

func ptr(text string) *string { return &text }

func parseT(t *testing.T, text string) map[string]any {
	t.Helper()
	root, ok := parseObject([]byte(text))
	if !ok {
		t.Fatalf("not a JSON object: %q", text)
	}
	return root
}

func groupsOf(t *testing.T, text string) []any {
	t.Helper()
	hooks, _ := parseT(t, text)["hooks"].(map[string]any)
	list, ok := hooks["SessionStart"].([]any)
	if !ok {
		t.Fatalf("no SessionStart list in %q", text)
	}
	return list
}

func addedText(t *testing.T, r hookRules, command string, text *string) string {
	t.Helper()
	result, err := r.adding(Hook{Command: command}, text, "f", nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.tag != addedNew {
		t.Fatalf("not added: %+v", result)
	}
	return result.text
}

func addTag(t *testing.T, r hookRules, command, text string) addedResult {
	t.Helper()
	result, err := r.adding(Hook{Command: command}, &text, "f", nil)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func isStandard(kind hookKind, command string) bool {
	return kind.tag == kindStandard && !kind.hook.IsExec() && kind.hook.Command == command
}

// Adding

func TestHookAMissingOrBlankFileGetsTheHookAndNothingElse(t *testing.T) {
	for _, start := range []*string{nil, ptr(""), ptr(" \n")} {
		text := addedText(t, unixRules, ours, start)
		if text != HookDocument(ours)+"\n" {
			t.Errorf("got %q", text)
		}
		if len(groupsOf(t, text)) != 1 {
			t.Error("not one group")
		}
	}
	if hookGroup(ours) != `{ "hooks": [ { "type": "command", "command": "`+ours+`", "timeout": 10 } ] }` {
		t.Errorf("group is %q", hookGroup(ours))
	}
}

// The hook goes to the end of the list and every other character stays where it was: taking
// the added characters out again gives the file back.
func TestHookAddingChangesNothingElseInAFileOtherToolsUse(t *testing.T) {
	text := addedText(t, unixRules, ours, ptr(shared))
	entry := hookGroup(ours)
	if strings.ReplaceAll(text, ",\n      "+entry, "") != shared {
		t.Errorf("other characters changed:\n%s", text)
	}
	list := groupsOf(t, text)
	if len(list) != 2 {
		t.Fatalf("%d groups", len(list))
	}
	// The other tool's hook keeps its place, which is what Codex ties the person's trust to.
	if unixRules.kind(list[0]).tag != kindOther || !isStandard(unixRules.kind(list[1]), ours) {
		t.Error("kinds are wrong")
	}
	if hooks, _ := parseT(t, text)["hooks"].(map[string]any); hooks["Stop"] == nil {
		t.Error("Stop is gone")
	}
	// Again: nothing to do.
	if addTag(t, unixRules, ours, text).tag != addedPresent {
		t.Error("not present the second time")
	}
	if present, ok := unixRules.isPresent(text); !present || !ok {
		t.Error("isPresent after adding")
	}
	if present, ok := unixRules.isPresent(shared); present || !ok {
		t.Error("isPresent before adding")
	}
}

func TestHookAddingFitsTheLayoutItFinds(t *testing.T) {
	entry := hookGroup(ours)
	cases := []struct{ in, out string }{
		// No list, no table, nothing: the missing part is added after what is there.
		{"{}", `{"hooks": { "SessionStart": [ ` + entry + ` ] }}`},
		{"{\n  \"model\": \"x\",\n  \"permissions\": { \"allow\": [\"a\"] }\n}\n",
			"{\n  \"model\": \"x\",\n  \"permissions\": { \"allow\": [\"a\"] },\n  \"hooks\": { \"SessionStart\": [ " + entry + " ] }\n}\n"},
		{"{\n  \"hooks\": {\n    \"Stop\": []\n  }\n}",
			"{\n  \"hooks\": {\n    \"Stop\": [],\n    \"SessionStart\": [ " + entry + " ]\n  }\n}"},
		// An empty list in a file with lines, and one in a file without.
		{"{\n  \"hooks\": {\n    \"SessionStart\": []\n  }\n}",
			"{\n  \"hooks\": {\n    \"SessionStart\": [\n      " + entry + "\n    ]\n  }\n}"},
		{`{"hooks":{"SessionStart":[]}}`, `{"hooks":{"SessionStart":[` + entry + `]}}`},
		// A list on one line.
		{`{"hooks":{"SessionStart":[{"hooks":[]}]}}`, `{"hooks":{"SessionStart":[{"hooks":[]}, ` + entry + `]}}`},
		// Tabs, and a byte order mark in front.
		{"\uFEFF{\n\t\"hooks\": {\n\t\t\"SessionStart\": [\n\t\t\t{ \"hooks\": [] }\n\t\t]\n\t}\n}",
			"\uFEFF{\n\t\"hooks\": {\n\t\t\"SessionStart\": [\n\t\t\t{ \"hooks\": [] },\n\t\t\t" + entry + "\n\t\t]\n\t}\n}"},
		// Windows line endings stay Windows line endings (not in the Swift tests).
		{"{\r\n  \"hooks\": {\r\n    \"SessionStart\": [\r\n      { \"hooks\": [] }\r\n    ]\r\n  }\r\n}\r\n",
			"{\r\n  \"hooks\": {\r\n    \"SessionStart\": [\r\n      { \"hooks\": [] },\r\n      " + entry + "\r\n    ]\r\n  }\r\n}\r\n"},
		{"{\r\n  \"hooks\": {\r\n    \"SessionStart\": []\r\n  }\r\n}",
			"{\r\n  \"hooks\": {\r\n    \"SessionStart\": [\r\n      " + entry + "\r\n    ]\r\n  }\r\n}"},
	}
	for _, c := range cases {
		if got := addedText(t, unixRules, ours, ptr(c.in)); got != c.out {
			t.Errorf("from %q\n got %q\nwant %q", c.in, got, c.out)
		}
	}
}

// A binary that moved is corrected where the hook stands, so no hook changes its place.
func TestHookTroysOwnHookFollowsTheBinary(t *testing.T) {
	old := "/Users/me/.local/bin/troy context --quiet"
	moved := "'/Apps/My Troy.app/Contents/Helpers/troy' context --quiet"
	text := addedText(t, unixRules, old, ptr(shared))
	result := addTag(t, unixRules, moved, text)
	if result.tag != addedUpdated {
		t.Fatalf("not updated: %+v", result)
	}
	if result.was != old {
		t.Errorf("was %q", result.was)
	}
	if result.text != strings.ReplaceAll(text, old, moved) {
		t.Errorf("updated text %q", result.text)
	}
	list := groupsOf(t, result.text)
	if len(list) != 2 || !isStandard(unixRules.kind(list[1]), moved) {
		t.Error("the moved hook is not Troy's own in its place")
	}
}

// A hook the person arranged themselves counts as there and is not touched: not by adding,
// not by a moved binary, not by removing.
func TestHookAHookOfThePersonsOwnIsLeftAsItIs(t *testing.T) {
	own := []string{
		// Only when a session is resumed.
		`{ "matcher": "resume", "hooks": [ { "type": "command", "command": "/opt/troy context --quiet" } ] }`,
		// Another database.
		`{ "hooks": [ { "type": "command", "command": "/opt/troy --db /work/team.db context --quiet" } ] }`,
		// Set through the environment.
		`{ "hooks": [ { "type": "command", "command": "env TROY_DB=/work/team.db /opt/troy context --quiet" } ] }`,
		// Next to another hook in one group.
		`{ "hooks": [ { "type": "command", "command": "/opt/troy context --quiet" }, { "type": "command", "command": "true" } ] }`,
		// With a setting Troy does not write.
		`{ "hooks": [ { "type": "command", "command": "/opt/troy context --quiet", "timeout": 10, "statusMessage": "Troy" } ] }`,
		// Another time limit than Troy writes, or none (as an older ` + "`troy guide --hook`" + ` printed it).
		`{ "hooks": [ { "type": "command", "command": "/opt/troy context --quiet", "timeout": 60 } ] }`,
		`{ "hooks": [ { "type": "command", "command": "/opt/troy context --quiet" } ] }`,
		// The path written the person's way.
		`{ "hooks": [ { "type": "command", "command": "\"$HOME/bin/troy\" context --quiet", "timeout": 10 } ] }`,
		`{ "hooks": [ { "type": "command", "command": "/opt/troy  context --quiet", "timeout": 10 } ] }`,
		// A binary chosen per project, or left to the search path.
		`{ "hooks": [ { "type": "command", "command": "./tools/troy context --quiet", "timeout": 10 } ] }`,
		`{ "hooks": [ { "type": "command", "command": "troy context --quiet", "timeout": 10 } ] }`,
		// Wrapped.
		`{ "matcher": "resume", "hooks": [ { "type": "command", "command": "exec /opt/troy context --quiet" } ] }`,
		`{ "hooks": [ { "type": "command", "command": "sh -c '/opt/troy context --quiet'", "timeout": 10 } ] }`,
	}
	for _, group := range own {
		text := "{\n  \"hooks\": {\n    \"SessionStart\": [\n      " + group + "\n    ]\n  }\n}\n"
		if unixRules.kind(groupsOf(t, text)[0]).tag != kindCustom {
			t.Errorf("not custom: %s", group)
		}
		if addTag(t, unixRules, ours, text).tag != addedCustom {
			t.Errorf("adding touched %s", group)
		}
		removed, err := unixRules.removing(text, "f")
		if err != nil || removed.removed || !removed.customLeft {
			t.Errorf("removing touched %s: %+v %v", group, removed, err)
		}
		if present, ok := unixRules.isPresent(text); !present || !ok {
			t.Errorf("not present: %s", group)
		}
	}
}

// Where versions are kept side by side the binary is `troy-1.2` behind a link called `troy`,
// and the hook names the file itself. It is still Troy's: found again, moved with the next
// version and taken out, instead of one more hook with every connect.
func TestHookAVersionedBinaryIsStillTroys(t *testing.T) {
	for _, path := range []string{"/opt/bin/troy-1.2", "troy", "/x/troy.real"} {
		if !unixRules.isTroy(path) {
			t.Errorf("%s is troy", path)
		}
	}
	for _, path := range []string{"/opt/bin/destroy", "/opt/troy/run", "/opt/bin/troyan"} {
		if unixRules.isTroy(path) {
			t.Errorf("%s is not troy", path)
		}
	}
	first := "/opt/bin/troy-1.2 context --quiet"
	text := addedText(t, unixRules, first, ptr(shared))
	if addTag(t, unixRules, first, text).tag != addedPresent {
		t.Error("not present")
	}
	next := addTag(t, unixRules, "/opt/bin/troy-1.3 context --quiet", text)
	if next.tag != addedUpdated || next.was != first {
		t.Fatalf("the next version did not take the place of the first: %+v", next)
	}
	if len(groupsOf(t, next.text)) != 2 {
		t.Error("groups")
	}
	removed, err := unixRules.removing(next.text, "f")
	if err != nil || !removed.removed || removed.text != shared || removed.count != 1 || removed.customLeft {
		t.Errorf("removing: %+v %v", removed, err)
	}
}

func TestHookWhatRunsTroy(t *testing.T) {
	yes := []string{
		ours,
		"'/opt/my tools/troy' --db '/data/my troy.db' context --quiet",
		"TROY_DB=/x.db /opt/troy context --quiet",
		// However it is wrapped: missing one would put a second hook next to it.
		"exec /opt/troy context --quiet",
		`sh -c '"$HOME/bin/troy" context --quiet'`,
		"cd /work && env TROY_DB=x /opt/troy --db y context --quiet; true",
		// Broad on purpose: this one only prints the words, and is still left alone.
		"echo /opt/troy context --quiet",
	}
	for _, command := range yes {
		if !unixRules.runsTroy(command) {
			t.Errorf("runs troy: %s", command)
		}
	}
	for _, command := range []string{"/opt/troy context", "/opt/troy mcp", "/opt/destroy context --quiet", "context --quiet /opt/troy", ""} {
		if unixRules.runsTroy(command) {
			t.Errorf("does not run troy: %s", command)
		}
	}
	words := hookWords(`'/opt/my tools/troy' a\ b "c d" 'it'\''s'`)
	if strings.Join(words, "|") != "/opt/my tools/troy|a b|c d|it's" {
		t.Errorf("words %q", words)
	}
	unix := &System{OS: "darwin", Home: "/Users/me"}
	if hook, _ := unix.HookFor("/opt/my tools/troy", "", false); hook.Command != "'/opt/my tools/troy' context --quiet" {
		t.Errorf("command %q", hook.Command)
	}
	group := map[string]any{"hooks": []any{map[string]any{"type": "command", "command": "'/opt/my tools/troy' context --quiet", "timeout": json.Number("10")}}}
	if !isStandard(unixRules.kind(group), "'/opt/my tools/troy' context --quiet") {
		t.Error("quoted path is not standard")
	}
	// A time limit written as 10.0 is the same number.
	group["hooks"].([]any)[0].(map[string]any)["timeout"] = json.Number("10.0")
	if unixRules.kind(group).tag != kindStandard {
		t.Error("10.0 is not 10")
	}
	if unixRules.kind(map[string]any{"hooks": []any{map[string]any{"type": "command", "command": "true"}}}).tag != kindOther {
		t.Error("true is not other")
	}
	// The exec form (`args`) is read as on macOS by the Swift rules: its command alone does not
	// run `context --quiet`, so it is not Troy's (not in the Swift tests; Windows differs).
	exec := map[string]any{"hooks": []any{map[string]any{"type": "command", "command": "/opt/troy", "args": []any{"context", "--quiet"}, "timeout": json.Number("10")}}}
	if unixRules.kind(exec).tag != kindOther {
		t.Error("the exec form is not other on macOS and Linux")
	}
	if unixRules.kind("text").tag != kindOther {
		t.Error("text is not other")
	}
}

func TestHookFilesTroyCannotBeSureOfAreRefused(t *testing.T) {
	refused := []string{
		"// a comment\n{ \"hooks\": {} }",
		"[1, 2]",
		`{ "hooks": [] }`,
		`{ "hooks": { "SessionStart": {} } }`,
		`{ "hooks": { "SessionStart": "x" } }`,
		`{ "hooks": `,
	}
	for _, text := range refused {
		if _, err := unixRules.adding(Hook{Command: ours}, ptr(text), "hooks.json", nil); !isFailure(err) {
			t.Errorf("adding to %q: %v", text, err)
		}
		if _, err := unixRules.removing(text, "hooks.json"); !isFailure(err) {
			t.Errorf("removing from %q: %v", text, err)
		}
		if _, ok := unixRules.isPresent(text); ok {
			t.Errorf("isPresent of %q is known", text)
		}
	}
	// A key written twice, at any depth: parsers do not agree on which one counts, so the
	// client could read another hook than the one Troy edits. Nothing is written. In the
	// last one a parser that takes the first `command` sees Troy's own hook and one that
	// takes the second sees a hook that runs `true`.
	twice := []string{
		`{ "hooks": { "SessionStart": [] }, "hooks": { "Stop": [] } }`,
		`{ "hooks": { "SessionStart": [], "SessionStart": [] } }`,
		`{ "a": [ { "b": 1, "b": 2 } ], "hooks": { "SessionStart": [] } }`,
		`{ "hooks": { "SessionStart": [ { "hooks": [ { "type": "command", "command": "/opt/troy context --quiet", "command": "true", "timeout": 10 } ] } ] } }`,
	}
	for _, text := range twice {
		if _, err := unixRules.adding(Hook{Command: ours}, ptr(text), "hooks.json", nil); !isFailure(err) {
			t.Errorf("adding to %q: %v", text, err)
		}
		if _, err := unixRules.removing(text, "hooks.json"); !isFailure(err) {
			t.Errorf("removing from %q: %v", text, err)
		}
	}
	// The messages, as the Swift version words them.
	_, err := unixRules.adding(Hook{Command: ours}, ptr("[1]"), "hooks.json", nil)
	if err == nil || err.Error() != "hooks.json is not plain JSON, so Troy will not edit it." {
		t.Errorf("message %v", err)
	}
	_, err = unixRules.adding(Hook{Command: ours}, ptr(twice[0]), "hooks.json", nil)
	if err == nil || err.Error() != "hooks.json could not be read part by part, or writes a key twice, so Troy left it as it is." {
		t.Errorf("message %v", err)
	}
	_, err = unixRules.adding(Hook{Command: ours}, ptr(refused[2]), "hooks.json", nil)
	if err == nil || err.Error() != `"hooks" in hooks.json is not a table of events, so Troy will not edit it.` {
		t.Errorf("message %v", err)
	}
	_, err = unixRules.adding(Hook{Command: ours}, ptr(refused[3]), "hooks.json", nil)
	if err == nil || err.Error() != `"hooks.SessionStart" in hooks.json is not a list, so Troy will not edit it.` {
		t.Errorf("message %v", err)
	}
}

// Removing

func TestHookRemovingTakesOutOnlyWhatTroyWrote(t *testing.T) {
	entry := hookGroup(ours)
	other := `{ "hooks": [ { "type": "command", "command": "true" } ] }`
	file := func(list []string) string {
		lines := make([]string, len(list))
		for i, item := range list {
			lines[i] = "      " + item
		}
		return "{\n  \"hooks\": {\n    \"SessionStart\": [\n" + strings.Join(lines, ",\n") + "\n    ],\n    \"Stop\": []\n  }\n}\n"
	}
	// Wherever it stands, and more than one of them, even for another binary.
	stale := hookGroup("/old/troy context --quiet")
	cases := []struct{ list, kept []string }{
		{[]string{other, entry}, []string{other}},
		{[]string{entry, other}, []string{other}},
		{[]string{other, entry, other}, []string{other, other}},
		{[]string{entry, other, stale}, []string{other}},
	}
	for _, c := range cases {
		result, err := unixRules.removing(file(c.list), "f")
		if err != nil || !result.removed || result.customLeft {
			t.Errorf("not removed from %v: %+v %v", c.list, result, err)
			continue
		}
		if result.text != file(c.kept) {
			t.Errorf("got %q", result.text)
		}
		if result.count != len(c.list)-len(c.kept) {
			t.Errorf("count %d", result.count)
		}
	}
	// The only group: the list stays, empty.
	alone, err := unixRules.removing(file([]string{entry}), "f")
	if err != nil || !alone.removed || alone.count != 1 || alone.text != "{\n  \"hooks\": {\n    \"SessionStart\": [],\n    \"Stop\": []\n  }\n}\n" {
		t.Errorf("alone: %+v %v", alone, err)
	}
	// Adding and removing give the file back.
	round := addedText(t, unixRules, ours, ptr(shared))
	if back, err := unixRules.removing(round, "f"); err != nil || back.text != shared || back.count != 1 || back.customLeft {
		t.Errorf("round trip: %+v %v", back, err)
	}
	// Nothing of Troy's.
	for _, text := range []string{shared, "{}"} {
		if result, err := unixRules.removing(text, "f"); err != nil || result.removed || result.customLeft {
			t.Errorf("removing from %q: %+v %v", text, result, err)
		}
	}
}

// Codex

func TestHookCodexSettingsThatDeclareHooksAreRecognised(t *testing.T) {
	// As Codex writes its own file: a feature switch and the person's trust, no declaration.
	plain := `model = "x"

[features]
hooks = true

[mcp_servers.troy]
command = "/x/troy"
args = ["mcp"]

[hooks.state]

[hooks.state."/Users/me/.codex/hooks.json:session_start:0:0"]
enabled = true
trusted_hash = "sha256:abc"`
	cases := []struct {
		toml     string
		declares bool
	}{
		{plain, false},
		{"", false},
		{plain + "\n\n[[hooks.SessionStart]]\n[[hooks.SessionStart.hooks]]\ntype = \"command\"\ncommand = \"x\"\n", true},
		{"[hooks]\nSessionStart = []\n", true},
		{"hooks = {}\n\n[features]\nhooks = true\n", true},
		{"hooks.Stop = []\n", true},
		{"  [hooks.Stop]\n", true},
		{"# [[hooks.SessionStart]]\n[hooks]\nstate = {}\n", false},
		// Keys may be quoted and have spaces around their dots.
		{"[[\"hooks\".SessionStart]]\n", true},
		{"[ hooks . 'Stop' ]\n", true},
		{"\"hooks\" = {}\n", true},
		{"'hooks' . Stop = []\n", true},
		{"[hooks.\"state\".\"/x/hooks.json:stop:0:0\"]\nenabled = true\n", false},
		// What stands in a multi-line string is text: it neither opens a table nor declares a hook.
		{"instructions = \"\"\"\nUse the checklist:\n[review]\n\"\"\"\n\"hooks\".SessionStart = []\n", true},
		{"instructions = '''\n[[hooks.SessionStart]]\nhooks = {}\n'''\nmodel = \"x\"\n", false},
		{"note = \"\"\"one line\"\"\"\n[features]\nhooks = true\n", false},
		// Windows line endings (not in the Swift tests).
		{"[features]\r\nhooks = true\r\n", false},
		{"[hooks]\r\nSessionStart = []\r\n", true},
	}
	for _, c := range cases {
		if got := declaresHooksInline(c.toml); got != c.declares {
			t.Errorf("declaresHooksInline(%q) = %v", c.toml, got)
		}
	}
}

// The layout reader on its own (the Swift tests reach it through SessionHook only).
func TestJSONLayoutReadsWhereThingsAre(t *testing.T) {
	layout := newJSONLayout("\uFEFF { \"a\" : [1, \"x\\\"]\", {\"b\": null}], \"c\": true }")
	object, ok := layout.object(layout.root())
	if !ok || len(object.members) != 2 || object.members[0].key != "a" || object.members[1].key != "c" {
		t.Fatalf("object %+v %v", object, ok)
	}
	value, _ := object.value("a")
	array, ok := layout.array(value.lower)
	if !ok || len(array.elements) != 3 {
		t.Fatalf("array %+v", array)
	}
	if got := string(layout.bytes[array.elements[1].lower:array.elements[1].upper]); got != `"x\"]"` {
		t.Errorf("element %q", got)
	}
	if layout.repeatsAKey() {
		t.Error("repeats")
	}
	if got := layout.removingElement(1, array); got != "\uFEFF { \"a\" : [1, {\"b\": null}], \"c\": true }" {
		t.Errorf("removing %q", got)
	}
	if got := layout.removingElement(0, array); got != "\uFEFF { \"a\" : [\"x\\\"]\", {\"b\": null}], \"c\": true }" {
		t.Errorf("removing first %q", got)
	}
}
