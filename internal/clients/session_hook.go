package clients

import (
	"strings"
	"unicode"
)

// Troy's session-start hook inside a client's hooks file: finding it, adding it and taking it out.
//
// Claude Code (`~/.claude/settings.json`) and Codex (`hooks.json`) keep hooks in the same shape:
// `hooks.SessionStart` is a list of groups, each `{ "hooks": [ { "type": "command", ... } ] }`.
// The file belongs to the person and to other tools, so nothing in it is rewritten:
//
//   - A group is added at the end of the list, where it moves no other hook. Codex keeps the
//     person's trust per place in the list, so a hook that moved has to be reviewed again.
//   - Only a group that is exactly what Troy writes is ever changed or removed. A hook the person
//     arranged themselves (a matcher, another database, more hooks in the group) counts as there
//     and is left as it is.
//   - The text is edited in place (jsonLayout), and the result is parsed again and compared with
//     what was meant before anything is written.

// HookTimeout is the hook's time limit in seconds. Without it Codex waits ten minutes for a
// hook that hangs.
const HookTimeout = 10

// TrailHookTimeout is the time limit of the session-trail hooks in seconds. Codex allows a
// SessionEnd hook at most three; Claude Code gives all its SessionEnd hooks 1.5 seconds
// together unless one asks for more, and this raises that budget to three.
const TrailHookTimeout = 3

// TrailEvents are the events the session trail (`troy trail --quiet`) runs on: a session
// ends, and its context is about to be compacted. Connecting adds them for Claude Code only
// (see the Codex guide).
var TrailEvents = []string{"SessionEnd", "PreCompact"}

// hookSpec is one hook Troy keeps in a hooks file: the event list it goes in, the words after
// the binary, and its time limit.
type hookSpec struct {
	event   string
	words   []string
	timeout int
}

// startSpec is the session-start hook, `troy context --quiet`.
var startSpec = hookSpec{event: "SessionStart", words: []string{"context", "--quiet"}, timeout: HookTimeout}

// trailSpec is the session-trail hook for one of TrailEvents, `troy trail --quiet`.
func trailSpec(event string) hookSpec {
	return hookSpec{event: event, words: []string{"trail", "--quiet"}, timeout: TrailHookTimeout}
}

// dress is hook as this spec writes it: in its event's list, with its time limit.
func (spec hookSpec) dress(hook Hook) Hook {
	hook.Event, hook.Timeout = spec.event, spec.timeout
	return hook
}

// Hook is the session-start hook Troy writes. In the string form (Args nil) Command is one
// command line that the client runs through a shell. In the exec form (Args not nil, Claude Code
// on Windows only) Command is the executable and Args its arguments, run with no shell.
type Hook struct {
	Command string
	Args    []string
	// Note is a sentence for the person about the form chosen, or empty. On Windows a path in
	// double quotes runs in Git Bash and cmd only, and the note says so.
	Note string
	// Event is the list the hook goes in; empty is "SessionStart".
	Event string
	// Timeout is its time limit in seconds; 0 is HookTimeout.
	Timeout int
}

func (h Hook) event() string {
	if h.Event == "" {
		return startSpec.event
	}
	return h.Event
}

func (h Hook) timeout() int {
	if h.Timeout == 0 {
		return HookTimeout
	}
	return h.Timeout
}

// IsExec reports whether the hook is in the exec form.
func (h Hook) IsExec() bool { return h.Args != nil }

// Group is one group holding the hook, as JSON on one line.
func (h Hook) Group() string {
	if h.IsExec() {
		args := make([]string, len(h.Args))
		for i, arg := range h.Args {
			args[i] = jsonString(arg)
		}
		return "{ \"hooks\": [ { \"type\": \"command\", \"command\": " + jsonString(h.Command) +
			", \"args\": [" + strings.Join(args, ", ") + "], \"timeout\": " + itoa(h.timeout()) + " } ] }"
	}
	return hookGroupWith(h.Command, h.timeout())
}

// Document is a hooks file that holds nothing else.
func (h Hook) Document() string {
	return "{\n  \"hooks\": {\n    " + jsonString(h.event()) + ": [\n      " + h.Group() + "\n    ]\n  }\n}"
}

// describe is the hook as one line, for messages.
func (h Hook) describe() string {
	if !h.IsExec() {
		return h.Command
	}
	return strings.Join(append([]string{h.Command}, h.Args...), " ")
}

func (h Hook) equal(other Hook) bool {
	if h.Command != other.Command || h.IsExec() != other.IsExec() || len(h.Args) != len(other.Args) {
		return false
	}
	for i := range h.Args {
		if h.Args[i] != other.Args[i] {
			return false
		}
	}
	return true
}

// hookGroup is one group holding a string-form hook, as JSON on one line.
func hookGroup(command string) string { return hookGroupWith(command, HookTimeout) }

func hookGroupWith(command string, timeout int) string {
	return "{ \"hooks\": [ { \"type\": \"command\", \"command\": " + jsonString(command) + ", \"timeout\": " + itoa(timeout) + " } ] }"
}

// HookDocument is a hooks file that holds nothing but the string-form hook running command.
func HookDocument(command string) string { return Hook{Command: command}.Document() }

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var digits []byte
	negative := n < 0
	if negative {
		n = -n
	}
	for n > 0 {
		digits = append([]byte{byte('0' + n%10)}, digits...)
		n /= 10
	}
	if negative {
		digits = append([]byte{'-'}, digits...)
	}
	return string(digits)
}

// Whose hook is it

// hookWords are the words of a command line as a shell splits them: enough for the quoting
// quotePOSIX and the Windows forms write.
func hookWords(command string) []string {
	var words []string
	var word strings.Builder
	started := false
	var quote rune
	escaped := false
	for _, character := range command {
		switch {
		case escaped:
			word.WriteRune(character)
			escaped = false
		case quote != 0:
			if character == quote {
				quote = 0
			} else {
				word.WriteRune(character)
			}
		case character == '\\':
			escaped = true
			started = true
		case character == '\'' || character == '"':
			quote = character
			started = true
		case unicode.IsSpace(character):
			if started {
				words = append(words, word.String())
			}
			word.Reset()
			started = false
		default:
			word.WriteRune(character)
			started = true
		}
	}
	if started {
		words = append(words, word.String())
	}
	return words
}

// hookRules are the rules that tell Troy's hook from others on one operating system. On macOS
// and Linux they are the Swift rules. On Windows they also accept every form this package can
// write there: a path with forward slashes, bare or in double quotes, the bare name `troy`, and
// (for Claude Code) the exec form.
type hookRules struct {
	windows bool
	// spec is the hook these rules are about; the zero value is the session-start hook.
	spec hookSpec
}

// of is the hook these rules are about.
func (r hookRules) of() hookSpec {
	if r.spec.event == "" {
		return startSpec
	}
	return r.spec
}

// forSpec is these rules for another hook.
func (r hookRules) forSpec(spec hookSpec) hookRules { return hookRules{windows: r.windows, spec: spec} }

// runsTroy reports whether a command runs some `troy` binary with the hook's words
// (`context --quiet`, `trail --quiet`), however
// it is wrapped: behind `exec` or `env NAME=value`, inside `sh -c '...'`, after `&&`. Broad on
// purpose. A hook taken for the person's own is only ever left alone, while one that is missed
// gets a second, unconditional hook next to it.
func (r hookRules) runsTroy(command string) bool {
	pieces := strings.FieldsFunc(command, func(c rune) bool {
		return unicode.IsSpace(c) || strings.ContainsRune("'\"`;&|()<>", c)
	})
	for index, piece := range pieces {
		if r.isTroy(piece) && hasWords(pieces[index+1:], r.of().words) {
			return true
		}
	}
	return false
}

// hasWords reports whether wanted stands in words, one after the other.
func hasWords(words, wanted []string) bool {
	for i := 0; i+len(wanted) <= len(words); i++ {
		if slicesEqual(words[i:i+len(wanted)], wanted) {
			return true
		}
	}
	return false
}

func slicesEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// isTroy reports whether a path names a `troy` binary: the file is called `troy`, or `troy-1.2`
// and the like, which is what a link called `troy` resolves to where versions are kept side by
// side. On Windows the name may end in `.exe`, a backslash separates folders too, and case does
// not matter, as it does not for the file system there.
func (r hookRules) isTroy(path string) bool {
	name := lastComponent(path, r.windows)
	if r.windows {
		name = strings.ToLower(name)
	}
	return name == "troy" || strings.HasPrefix(name, "troy-") || strings.HasPrefix(name, "troy.") || strings.HasPrefix(name, "troy_")
}

// lastComponent is the last part of a path, as NSString.lastPathComponent gives it: trailing
// separators do not count.
func lastComponent(path string, windows bool) string {
	isSeparator := func(c byte) bool { return c == '/' || (windows && c == '\\') }
	end := len(path)
	for end > 1 && isSeparator(path[end-1]) {
		end--
	}
	trimmed := path[:end]
	if len(trimmed) == 1 && isSeparator(trimmed[0]) {
		return trimmed
	}
	start := end
	for start > 0 && !isSeparator(trimmed[start-1]) {
		start--
	}
	return trimmed[start:]
}

type hookKindTag int

const (
	kindOther hookKindTag = iota
	// Exactly what Troy writes, for some `troy` binary: Troy's to update and to remove.
	kindStandard
	// Runs Troy's `context --quiet` in an arrangement of the person's own. There, and not Troy's to touch.
	kindCustom
)

type hookKind struct {
	tag hookKindTag
	// The hook, for kindStandard.
	hook Hook
}

func (r hookRules) kind(group any) hookKind {
	table, ok := group.(map[string]any)
	if !ok {
		return hookKind{tag: kindOther}
	}
	hooks, ok := table["hooks"].([]any)
	if !ok {
		return hookKind{tag: kindOther}
	}
	runs := false
	for _, item := range hooks {
		hook, ok := item.(map[string]any)
		if !ok {
			continue
		}
		command, ok := hook["command"].(string)
		if !ok {
			continue
		}
		if r.runsTroy(command) || (r.windows && r.execRunsTroy(command, hook["args"])) {
			runs = true
			break
		}
	}
	if !runs {
		return hookKind{tag: kindOther}
	}
	// Troy's own is what Hook.Group writes for some binary, and nothing that differs from it:
	// another time limit or another way of writing the path is the person's choice.
	custom := hookKind{tag: kindCustom}
	if len(table) != 1 || len(hooks) != 1 {
		return custom
	}
	hook, ok := hooks[0].(map[string]any)
	if !ok {
		return custom
	}
	if kind, isExec := r.execKind(hook); isExec {
		return kind
	}
	if len(hook) != 3 || !hasKeys(hook, "type", "command", "timeout") {
		return custom
	}
	if kind, _ := hook["type"].(string); kind != "command" {
		return custom
	}
	command, ok := hook["command"].(string)
	if !ok {
		return custom
	}
	if limit, ok := numberValue(hook["timeout"]); !ok || limit != float64(r.of().timeout) {
		return custom
	}
	// Troy only ever writes the binary's full path. A path that depends on the folder the
	// session starts in (`./tools/troy`) picks a binary per project, which is a choice.
	parts := hookWords(command)
	if len(parts) != 1+len(r.of().words) || !r.isTroy(parts[0]) || !r.writtenByTroy(command, parts[0]) {
		return custom
	}
	return hookKind{tag: kindStandard, hook: Hook{Command: command}}
}

// writtenByTroy reports whether command is exactly the string form Troy writes for binary.
func (r hookRules) writtenByTroy(command, binary string) bool {
	tail := " " + strings.Join(r.of().words, " ")
	if !r.windows {
		return strings.HasPrefix(binary, "/") && command == quotePOSIX(binary)+tail
	}
	if binary == "troy" {
		return command == "troy"+tail
	}
	if !isWindowsAbsolute(binary) || strings.Contains(binary, `\`) {
		return false
	}
	if windowsBare(binary) {
		return command == binary+tail
	}
	return command == `"`+binary+`"`+tail
}

// execRunsTroy is runsTroy for an exec-form hook: the executable is some `troy` and the
// arguments hold the hook's words.
func (r hookRules) execRunsTroy(command string, args any) bool {
	list, ok := stringList(args)
	return ok && r.isTroy(command) && hasWords(list, r.of().words)
}

// execKind tells an exec-form hook (one with `args`) apart, on Windows only. Troy's own has the
// keys type, command, args and timeout and nothing else, the full path of a troy binary, and
// the arguments the hook's words (`context --quiet`) and nothing else. With `--db` it is the person's own, as the
// string form with `--db` is: connecting never writes a database into the hook.
func (r hookRules) execKind(hook map[string]any) (hookKind, bool) {
	if _, has := hook["args"]; !has {
		return hookKind{}, false
	}
	custom := hookKind{tag: kindCustom}
	if !r.windows || len(hook) != 4 || !hasKeys(hook, "type", "command", "args", "timeout") {
		return custom, true
	}
	if kind, _ := hook["type"].(string); kind != "command" {
		return custom, true
	}
	if limit, ok := numberValue(hook["timeout"]); !ok || limit != float64(r.of().timeout) {
		return custom, true
	}
	command, _ := hook["command"].(string)
	args, ok := stringList(hook["args"])
	if !ok || !isWindowsAbsolute(command) || !r.isTroy(command) {
		return custom, true
	}
	if !slicesEqual(args, r.of().words) {
		return custom, true
	}
	return hookKind{tag: kindStandard, hook: Hook{Command: command, Args: args}}, true
}

func hasKeys(table map[string]any, keys ...string) bool {
	for _, key := range keys {
		if _, ok := table[key]; !ok {
			return false
		}
	}
	return true
}

func stringList(value any) ([]string, bool) {
	items, ok := value.([]any)
	if !ok {
		return nil, false
	}
	list := make([]string, len(items))
	for i, item := range items {
		s, ok := item.(string)
		if !ok {
			return nil, false
		}
		list[i] = s
	}
	return list, true
}

// Reading the file

// hookStructure is the file as a table, and the groups of `hooks.<event>` (nil when there is
// no such list).
func hookStructure(text, shown, event string) (map[string]any, []any, bool, error) {
	root, ok := parseObject([]byte(text))
	if !ok {
		return nil, nil, false, failure(shown + " is not plain JSON, so Troy will not edit it.")
	}
	hooks, has := root["hooks"]
	if !has {
		return root, nil, false, nil
	}
	table, ok := hooks.(map[string]any)
	if !ok {
		return nil, nil, false, failure("\"hooks\" in " + shown + " is not a table of events, so Troy will not edit it.")
	}
	start, has := table[event]
	if !has {
		return root, nil, false, nil
	}
	groups, ok := start.([]any)
	if !ok {
		return nil, nil, false, failure("\"hooks." + event + "\" in " + shown + " is not a list, so Troy will not edit it.")
	}
	return root, groups, true, nil
}

func unreadable(shown string) error {
	return failure(shown + " could not be read part by part, or writes a key twice, so Troy left it as it is.")
}

type hookPlaces struct {
	top      objectSpan
	hooks    *objectSpan
	list     *arraySpan
	hasHooks bool
}

// places is where `hooks` and `hooks.<event>` are in the text. False when the text cannot
// be read that way, which includes a key written twice anywhere in it: parsers do not agree on
// which one counts, so the client could read another hook than the one edited here.
func places(layout jsonLayout, event string) (hookPlaces, bool) {
	if layout.repeatsAKey() {
		return hookPlaces{}, false
	}
	top, ok := layout.object(layout.root())
	if !ok {
		return hookPlaces{}, false
	}
	hooksRange, ok := top.value("hooks")
	if !ok {
		return hookPlaces{top: top}, true
	}
	hooks, ok := layout.object(hooksRange.lower)
	if !ok {
		return hookPlaces{}, false
	}
	listRange, ok := hooks.value(event)
	if !ok {
		return hookPlaces{top: top, hooks: &hooks}, true
	}
	list, ok := layout.array(listRange.lower)
	if !ok {
		return hookPlaces{}, false
	}
	return hookPlaces{top: top, hooks: &hooks, list: &list}, true
}

func withGroups(root map[string]any, event string, groups []any) map[string]any {
	copied := make(map[string]any, len(root)+1)
	for key, value := range root {
		copied[key] = value
	}
	hooks := map[string]any{}
	if existing, ok := root["hooks"].(map[string]any); ok {
		for key, value := range existing {
			hooks[key] = value
		}
	}
	hooks[event] = groups
	copied["hooks"] = hooks
	return copied
}

// checkSays keeps an edit only when the text now says exactly what was meant: every other
// value as it was, in a file with keys the layout may have read differently than the parser does.
func checkSays(text string, wanted map[string]any, shown string) error {
	parsed, ok := parseObject([]byte(text))
	if !ok || !jsonEqual(parsed, wanted) {
		return failure(shown + " could not be edited without changing something else in it, so Troy left it as it is.")
	}
	return nil
}

// Adding

type addedTag int

const (
	// The hook was put at the end of the list; the new text.
	addedNew addedTag = iota
	// Troy's own hook pointed at another binary and was changed where it stood; the new text.
	addedUpdated
	// Already there, exactly.
	addedPresent
	// A hook of the person's own runs it; nothing was changed.
	addedCustom
)

type addedResult struct {
	tag  addedTag
	text string
	was  string
}

func isBlank(text string) bool { return strings.TrimFunc(text, unicode.IsSpace) == "" }

// adding is the file's text with the hook in it. text is nil (missing) or blank for a file
// that is yet to be written. same, when given, reports whether a hook of Troy's own already
// runs what hook would run; a hook that does is left as it is, because a changed command has
// to be trusted again in Codex.
func (r hookRules) adding(hook Hook, text *string, shown string, same func(Hook) bool) (addedResult, error) {
	event := r.of().event
	hook = r.of().dress(hook)
	if text == nil || isBlank(*text) {
		return addedResult{tag: addedNew, text: hook.Document() + "\n"}, nil
	}
	root, groups, _, err := hookStructure(*text, shown, event)
	if err != nil {
		return addedResult{}, err
	}
	layout := newJSONLayout(*text)
	place, ok := places(layout, event)
	if !ok {
		return addedResult{}, unreadable(shown)
	}
	kinds := make([]hookKind, len(groups))
	for i, group := range groups {
		kinds[i] = r.kind(group)
	}
	for _, kind := range kinds {
		if kind.tag == kindStandard && (kind.hook.equal(hook) || (same != nil && same(kind.hook))) {
			return addedResult{tag: addedPresent}, nil
		}
	}

	for position, kind := range kinds {
		if kind.tag != kindStandard {
			continue
		}
		// The binary moved. The command changes where it stands, so no hook changes its place.
		if place.list == nil || len(place.list.elements) != len(groups) {
			return addedResult{}, unreadable(shown)
		}
		element := place.list.elements[position]
		group, ok := layout.object(element.lower)
		if !ok {
			return addedResult{}, unreadable(shown)
		}
		var updated string
		var meant any
		if !kind.hook.IsExec() && !hook.IsExec() {
			innerRange, ok := group.value("hooks")
			if !ok {
				return addedResult{}, unreadable(shown)
			}
			inner, ok := layout.array(innerRange.lower)
			if !ok || len(inner.elements) != 1 {
				return addedResult{}, unreadable(shown)
			}
			only, ok := layout.object(inner.elements[0].lower)
			if !ok {
				return addedResult{}, unreadable(shown)
			}
			value, ok := only.value("command")
			if !ok {
				return addedResult{}, unreadable(shown)
			}
			updated = layout.replacing(value, jsonString(hook.Command))
			// What was meant: the same group, its one hook with the new command.
			old, _ := groups[position].(map[string]any)["hooks"].([]any)[0].(map[string]any)
			changed := map[string]any{}
			for key, value := range old {
				changed[key] = value
			}
			changed["command"] = hook.Command
			meant = map[string]any{"hooks": []any{changed}}
		} else {
			// Between the string form and the exec form the group changes shape; it is Troy's
			// own and holds nothing else, so the group is written anew where it stands.
			updated = layout.replacing(element, hook.Group())
			meant, _ = parseJSON([]byte(hook.Group()))
		}
		changed := append([]any(nil), groups...)
		changed[position] = meant
		if err := checkSays(updated, withGroups(root, event, changed), shown); err != nil {
			return addedResult{}, err
		}
		return addedResult{tag: addedUpdated, text: updated, was: kind.hook.describe()}, nil
	}
	for _, kind := range kinds {
		if kind.tag == kindCustom {
			return addedResult{tag: addedCustom}, nil
		}
	}

	entry := hook.Group()
	var updated string
	switch {
	case place.list != nil:
		updated = layout.appendingElement(entry, *place.list)
	case place.hooks != nil:
		updated = layout.appendingMember(event, "[ "+entry+" ]", *place.hooks)
	default:
		updated = layout.appendingMember("hooks", "{ "+jsonString(event)+": [ "+entry+" ] }", place.top)
	}
	added, _ := parseJSON([]byte(entry))
	if err := checkSays(updated, withGroups(root, event, append(append([]any(nil), groups...), added)), shown); err != nil {
		return addedResult{}, err
	}
	return addedResult{tag: addedNew, text: updated}, nil
}

// Removing

type removedResult struct {
	removed    bool
	text       string
	count      int
	customLeft bool
}

// removing is the file's text without the groups Troy wrote.
func (r hookRules) removing(text, shown string) (removedResult, error) {
	event := r.of().event
	root, groups, hasList, err := hookStructure(text, shown, event)
	if err != nil {
		return removedResult{}, err
	}
	if _, ok := places(newJSONLayout(text), event); !ok {
		return removedResult{}, unreadable(shown)
	}
	if !hasList {
		return removedResult{}, nil
	}
	customLeft := false
	var positions []int
	for i, group := range groups {
		switch r.kind(group).tag {
		case kindCustom:
			customLeft = true
		case kindStandard:
			positions = append(positions, i)
		}
	}
	if len(positions) == 0 {
		return removedResult{customLeft: customLeft}, nil
	}
	current := text
	// From the last one, so the places of the ones still to go do not change.
	for i := len(positions) - 1; i >= 0; i-- {
		position := positions[i]
		layout := newJSONLayout(current)
		place, ok := places(layout, event)
		if !ok || place.list == nil || position >= len(place.list.elements) {
			return removedResult{}, unreadable(shown)
		}
		current = layout.removingElement(position, *place.list)
	}
	var kept []any
	next := 0
	for i, group := range groups {
		if next < len(positions) && positions[next] == i {
			next++
			continue
		}
		kept = append(kept, group)
	}
	if kept == nil {
		kept = []any{}
	}
	if err := checkSays(current, withGroups(root, event, kept), shown); err != nil {
		return removedResult{}, err
	}
	return removedResult{removed: true, text: current, count: len(positions), customLeft: customLeft}, nil
}

// isPresent reports whether the file has a hook that runs Troy's command for this hook
// (`context --quiet`). The second result is false when the file cannot be read as expected.
func (r hookRules) isPresent(text string) (bool, bool) {
	_, groups, _, err := hookStructure(text, "", r.of().event)
	if err != nil {
		return false, false
	}
	for _, group := range groups {
		if r.kind(group).tag != kindOther {
			return true, true
		}
	}
	return false, true
}

// Codex

// declaresHooksInline reports whether a Codex `config.toml` declares hooks itself. Codex loads
// hooks from there and from `hooks.json`, and warns at every start when a folder uses both, so
// Troy does not add the second form to a setup that uses the first.
func declaresHooksInline(toml string) bool {
	// A key may be quoted and have spaces around its dots: `["hooks" . SessionStart]`.
	plain := func(name string) string {
		return strings.Map(func(c rune) rune {
			if unicode.IsSpace(c) || c == '"' || c == '\'' {
				return -1
			}
			return c
		}, name)
	}
	table := "" // the table the current line belongs to; empty at the top of the file
	text := ""  // the mark that ends the multi-line string the current line is in
	for _, raw := range splitLines(withoutMark(toml)) {
		// What stands in a multi-line string is text, not a table or a key, whatever it looks like.
		if text != "" {
			if strings.Contains(raw, text) {
				text = ""
			}
			continue
		}
		line := trimHorizontal(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		for _, mark := range []string{`"""`, `'''`} {
			if strings.Count(line, mark)%2 == 1 {
				text = mark
			}
		}
		if strings.HasPrefix(line, "[") {
			inside := strings.TrimLeft(line, "[")
			if end := strings.IndexByte(inside, ']'); end >= 0 {
				inside = inside[:end]
			}
			table = plain(inside)
			// `[hooks.state...]` is where Codex keeps the person's trust, not a declaration.
			if strings.HasPrefix(table, "hooks.") && table != "hooks.state" && !strings.HasPrefix(table, "hooks.state.") {
				return true
			}
			continue
		}
		key := line
		if equals := strings.IndexByte(line, '='); equals >= 0 {
			key = line[:equals]
		}
		key = plain(key)
		if table == "" && (key == "hooks" || (strings.HasPrefix(key, "hooks.") && key != "hooks.state" && !strings.HasPrefix(key, "hooks.state."))) {
			return true
		}
		if table == "hooks" && key != "state" && !strings.HasPrefix(key, "state.") {
			return true
		}
	}
	return false
}

// withoutMark is text without one byte order mark in front. A Windows editor may write one, and
// it is not white space, so the first line would not be read for what it is.
func withoutMark(text string) string { return strings.TrimPrefix(text, "\uFEFF") }

// splitLines splits text at every newline character Swift's Character.isNewline knows, with
// "\r\n" as one, and drops empty lines, as `split(whereSeparator: \.isNewline)` does.
func splitLines(text string) []string {
	return strings.FieldsFunc(text, func(c rune) bool {
		return (c >= 0x0A && c <= 0x0D) || c == 0x85 || c == 0x2028 || c == 0x2029
	})
}

// trimHorizontal trims spaces and tabs (and other non-newline white space) at both ends, as
// `trimmingCharacters(in: .whitespaces)` does.
func trimHorizontal(text string) string {
	return strings.TrimFunc(text, func(c rune) bool {
		return unicode.IsSpace(c) && !((c >= 0x0A && c <= 0x0D) || c == 0x85 || c == 0x2028 || c == 0x2029)
	})
}
