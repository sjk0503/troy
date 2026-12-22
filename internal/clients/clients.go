package clients

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Registering Troy with the AI clients installed on this machine: the server, and for a client
// that has hooks the session-start hook.
//
// Nothing here runs on its own. The UI calls Connect when the person clicks Connect, and
// `troy connect <client>` calls it from the command line.

// parent is the folder a path is in, by the System's separators.
func (s *System) parent(path string) string {
	cut := strings.LastIndex(path, "/")
	if s.OS == "windows" {
		if i := strings.LastIndex(path, `\`); i > cut {
			cut = i
		}
	}
	if cut <= 0 {
		return path
	}
	return path[:cut]
}

// IsInstalled reports whether the client appears to be installed: its app is there, its
// command line tool is found, or it has a settings folder of its own.
func (s *System) IsInstalled(guide Guide) bool {
	for _, app := range guide.AppPaths {
		if path, err := s.place(app); err == nil && fileExists(path) {
			return true
		}
	}
	if guide.Method.Kind == ByCommand && len(guide.Method.Argv) > 0 && s.Locate(guide.Method.Argv[0]) != "" {
		return true
	}
	status, err := s.place(guide.StatusFile)
	if err != nil {
		return false
	}
	folder := s.parent(status)
	// A settings folder directly under the home folder (~/.codex, ~/.cursor) means the client ran here.
	return !s.sameFile(folder, s.Home) && fileExists(folder)
}

// IsConnected reports whether the client already has a server named "troy". known is false
// when the file is there and cannot be read as expected.
func (s *System) IsConnected(guide Guide) (connected, known bool) {
	path, err := s.place(guide.StatusFile)
	if err != nil {
		return false, false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		// No file: not connected. A file that is there and cannot be read: not known.
		if _, statErr := os.Stat(path); statErr == nil {
			return false, false
		}
		return false, true
	}
	if guide.StatusKey == "" {
		for _, line := range splitLines(withoutMark(string(data))) {
			if isServerHeader(line) {
				return true, true
			}
		}
		return false, true
	}
	root, ok := parseObject(data)
	if !ok {
		// Settings files with comments are not strict JSON; do not guess.
		return false, false
	}
	servers, _ := root[guide.StatusKey].(map[string]any)
	_, has := servers[ServerName]
	return has, true
}

// isServerHeader reports whether a line of a TOML file opens the server's own table. The name may be quoted.
func isServerHeader(line string) bool {
	plain := strings.Map(func(c rune) rune {
		if c == '"' || c == '\'' || unicode.IsSpace(c) {
			return -1
		}
		return c
	}, line)
	return plain == "[mcp_servers."+ServerName+"]"
}

// registeredCommand is the command the client has registered under the server's name, and
// whether it could be told.
func (s *System) registeredCommand(guide Guide) (string, bool) {
	path, err := s.place(guide.StatusFile)
	if err != nil {
		return "", false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	if guide.StatusKey != "" {
		root, _ := parseObject(data)
		servers, _ := root[guide.StatusKey].(map[string]any)
		entry, _ := servers[ServerName].(map[string]any)
		command, ok := entry["command"].(string)
		return command, ok
	}
	return registeredInTOML(s.OS, string(data))
}

// registeredInTOML is the command of the server's table in a Codex config.toml.
func registeredInTOML(goos, text string) (string, bool) {
	inside := false
	for _, raw := range splitLines(withoutMark(text)) {
		line := trimHorizontal(raw)
		if strings.HasPrefix(line, "[") {
			inside = isServerHeader(line)
		} else if inside && strings.HasPrefix(line, "command") {
			equals := strings.IndexByte(line, '=')
			if equals < 0 {
				continue
			}
			value := trimHorizontal(line[equals+1:])
			// A TOML basic string reads as a JSON string for every path a binary can have.
			var list []string
			if json.Unmarshal([]byte("["+value+"]"), &list) == nil && len(list) == 1 {
				return list[0], true
			}
			// A literal string, which a Windows path may be written as: no escapes in it.
			if goos == "windows" && len(value) >= 2 && strings.HasPrefix(value, "'") && strings.HasSuffix(value, "'") && !strings.HasPrefix(value, "'''") {
				return value[1 : len(value)-1], true
			}
			return "", false
		}
	}
	return "", false
}

// sameBinary reports whether a registered command is binary: the same text on macOS and
// Linux, as in the Swift version; on Windows also without regard to case and slashes.
func (s *System) sameBinary(registered, binary string) bool {
	if s.OS == "windows" {
		return s.sameFile(registered, binary)
	}
	return registered == binary
}

// Connect registers the server and returns a one-line description of what was done. A JSON
// file is rewritten with the entry merged in; the previous file is kept next to it with the
// extension `troy-backup` (when it cannot take that name, the reply says where it is). For a
// client with hooks it also adds the session-start hook.
func (s *System) Connect(guide Guide, binary string) (string, error) {
	guide = s.settled(guide, s.Env, s.clientEnvironment)
	switch guide.Method.Kind {
	case ByCommand:
		text := guide.Name + ": registered the server \"" + ServerName + "\"."
		if err := s.run(guide.Method.Argv); err != nil {
			// Claude Code refuses a name it already has. The server being there must not keep
			// the hook from being added, or repaired, by running the same command again.
			if connected, known := s.IsConnected(guide); guide.Hooks == nil || !connected || !known {
				return "", err
			}
			// Registered for a binary that is somewhere else now: the hook would be repaired
			// and the server would still start the old one.
			if registered, ok := s.registeredCommand(guide); ok && !s.sameBinary(registered, binary) {
				return "", failure(guide.Name + " already has a server named \"" + ServerName + "\" that runs " + registered + ", not " + binary + ". Remove it and connect again: troy connect " + guide.ID + " --remove")
			}
			text = guide.Name + ": the server \"" + ServerName + "\" is already registered."
		}
		return text + s.hookAdded(guide, binary), nil
	default:
		path, key := guide.Method.Path, guide.Method.Key
		file, err := s.place(path)
		if err != nil {
			return "", err
		}
		note, err := s.edit(file, path, guide, func(root map[string]any) error {
			servers := map[string]any{}
			if existing, has := root[key]; has {
				// A list, or anything else that is not a name-to-server table, is a format Troy does not know.
				table, ok := existing.(map[string]any)
				if !ok {
					return failure("\"" + key + "\" in " + path + " is not a table of servers, so Troy will not rewrite it. Add this entry by hand:\n" + guide.Manual)
				}
				servers = table
			}
			// Keep whatever else the entry already carries (an env with TROY_DB, for example).
			entry, _ := servers[ServerName].(map[string]any)
			if entry == nil {
				entry = map[string]any{}
			}
			entry["command"] = binary
			entry["args"] = []any{"mcp"}
			if guide.Method.EntryType != "" {
				if _, has := entry["type"]; !has {
					entry["type"] = guide.Method.EntryType
				}
			}
			servers[ServerName] = entry
			root[key] = servers
			return nil
		})
		if err != nil {
			return "", err
		}
		return withNote(guide.Name+": added \""+ServerName+"\" to "+path+". Restart "+guide.Name+" to load it.", note), nil
	}
}

// Disconnect removes the registration, and the session-start hook Troy wrote, and returns a
// one-line description of what was done.
func (s *System) Disconnect(guide Guide) (string, error) {
	guide = s.settled(guide, s.Env, s.clientEnvironment)
	if guide.RemoveArgv != nil {
		if err := s.run(guide.RemoveArgv); err != nil {
			// The server is gone already, as after a removal that stopped half way: the hook
			// still has to go, and only when there is nothing to remove at all is that an error.
			place := guide.Hooks
			if place == nil {
				return "", err
			}
			if connected, known := s.IsConnected(guide); connected || !known {
				return "", err
			}
			removed, hookErr := s.removeHooks(*place)
			if hookErr != nil || (!removed.start && removed.trail == 0) {
				return "", err
			}
			what := "the session-start hook"
			switch {
			case removed.start && removed.trail > 0:
				what = "the session-start and session-trail hooks"
			case !removed.start:
				what = "the session-trail hooks"
			}
			return withNote(guide.Name+": the server \""+ServerName+"\" was not registered. Removed "+what+" from "+place.File+".", removed.note), nil
		}
		return guide.Name + ": removed the server \"" + ServerName + "\"." + s.hookRemoved(guide), nil
	}
	key := guide.StatusKey
	if key == "" {
		return "", failure("Remove the [mcp_servers." + ServerName + "] section from " + guide.StatusFile + " by hand.")
	}
	missing := failure(guide.Name + " has no server named \"" + ServerName + "\" in " + guide.StatusFile + ".")
	status, err := s.place(guide.StatusFile)
	if err != nil {
		return "", err
	}
	if !fileExists(status) {
		return "", missing
	}
	note, err := s.edit(status, guide.StatusFile, guide, func(root map[string]any) error {
		servers, ok := root[key].(map[string]any)
		if !ok {
			return missing
		}
		if _, has := servers[ServerName]; !has {
			return missing
		}
		delete(servers, ServerName)
		root[key] = servers
		return nil
	})
	if err != nil {
		return "", err
	}
	return withNote(guide.Name+": removed \""+ServerName+"\" from "+guide.StatusFile+".", note), nil
}

// The session-start hook

// HookChange is what adding the session-start hook did.
//
// An agent told to read the project's state still decides when, and whether: measured on
// 2026-12-01, a Codex session asked a plain question never did, and a team lead did after it
// had delegated. The hook puts the state there before the first turn, so connecting a client
// that has hooks adds it. For Codex nothing runs before the person has reviewed and trusted
// the hook; HooksPlace.Note says so.
type HookChange int

const (
	HookAdded HookChange = iota
	// HookUpdated: Troy's own hook pointed at another binary and now points at this one.
	HookUpdated
	HookAlreadyThere
	// HookCustom: a hook of the person's own already runs Troy; it was left as it is.
	HookCustom
)

func (s *System) rules() hookRules { return hookRules{windows: s.OS == "windows"} }

// AddHook adds the hook to the file, changing nothing else in it. The Hook is the one Troy
// meant to write (its Note may say something about the form). It is AddHookNoted without
// the note.
func (s *System) AddHook(place HooksPlace, binary string) (HookChange, Hook, error) {
	change, hook, _, err := s.AddHookNoted(place, binary)
	return change, hook, err
}

// AddHookNoted is AddHook that also returns a sentence for the reply when the hooks file was
// rewritten but what it held before could not be given the backup name `<name>.troy-backup`:
// the sentence names the file that holds it. It is empty otherwise. Where the place takes the
// session trail (HooksPlace.Trail), its hooks are added in the same write; addHooks says how
// that went.
func (s *System) AddHookNoted(place HooksPlace, binary string) (HookChange, Hook, string, error) {
	added, err := s.addHooks(place, binary)
	return added.start, added.hook, added.note, err
}

// hooksAdded is what adding the hooks did.
type hooksAdded struct {
	start HookChange
	hook  Hook
	// trail is what was done about the trail hook of each of TrailEvents, in that order. Empty
	// when the place takes no trail, or when trailErr says why they were not added.
	trail    []HookChange
	trailErr error
	note     string
}

// addHooks adds the session-start hook and, where the place takes it, the session-trail hooks
// (one group in each of TrailEvents), all in one write. The start hook decides: when it cannot
// be added nothing is written. The trail hooks are added all together or not at all, and a
// trail hook that cannot be added does not keep the start hook out.
func (s *System) addHooks(place HooksPlace, binary string) (hooksAdded, error) {
	if place.InlineFile != "" {
		inline, err := s.place(place.InlineFile)
		if err != nil {
			return hooksAdded{}, err
		}
		if settings, err := os.ReadFile(inline); err == nil && declaresHooksInline(string(settings)) {
			return hooksAdded{}, failure(place.InlineFile + " declares hooks itself, and a second place for them makes the client warn at every start. Add Troy's hook there by hand: `troy guide --hook` prints the command.")
		}
	}
	// A hook runs in whatever folder a session starts in, so only a full path names one binary.
	if !isAbsoluteOn(s.OS, binary) {
		return hooksAdded{}, failure("the troy binary's full path is not known (got \"" + binary + "\"), and a hook needs it.")
	}
	hook, err := s.HookFor(binary, "", place.Exec)
	if err != nil {
		return hooksAdded{}, err
	}
	file, before, text, err := s.hooksFile(place)
	if err != nil {
		return hooksAdded{}, err
	}
	rules := s.rules()
	result, err := rules.adding(hook, text, place.File, s.sameHook(binary, hook))
	if err != nil {
		return hooksAdded{}, err
	}
	added := hooksAdded{hook: hook}
	current := text
	switch result.tag {
	case addedPresent:
		added.start = HookAlreadyThere
	case addedCustom:
		added.start = HookCustom
	case addedNew:
		added.start = HookAdded
		current = &result.text
	case addedUpdated:
		added.start = HookUpdated
		current = &result.text
	}
	if place.Trail {
		current, added.trail, added.trailErr = s.addTrailHooks(rules, current, place.File, binary, place.Exec)
	}
	if current == text {
		return added, nil
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return hooksAdded{}, failure(place.File + " could not be written: " + reason(err) + ".")
	}
	note, err := replaceFileNoted(diskFS{}, file, []byte(*current), before, text != nil, place.File, true, nil)
	if err != nil {
		return hooksAdded{}, err
	}
	added.note = note
	return added, nil
}

// addTrailHooks is text with Troy's trail hook in each of TrailEvents, and what was done for
// each. On any error the text comes back as it was given.
func (s *System) addTrailHooks(rules hookRules, text *string, shown, binary string, exec bool) (*string, []HookChange, error) {
	hook, err := s.TrailHookFor(binary, exec)
	if err != nil {
		return text, nil, err
	}
	current := text
	var changes []HookChange
	for _, event := range TrailEvents {
		result, err := rules.forSpec(trailSpec(event)).adding(hook, current, shown, s.sameHook(binary, hook))
		if err != nil {
			return text, nil, err
		}
		switch result.tag {
		case addedPresent:
			changes = append(changes, HookAlreadyThere)
		case addedCustom:
			changes = append(changes, HookCustom)
		case addedNew:
			changes = append(changes, HookAdded)
			current = &result.text
		case addedUpdated:
			changes = append(changes, HookUpdated)
			current = &result.text
		}
	}
	return current, changes, nil
}

// RemoveHook takes the hook Troy wrote out of the file. It returns whether there was one, and
// whether a hook of the person's own that runs Troy is still there. It is RemoveHookNoted
// without the note.
func (s *System) RemoveHook(place HooksPlace) (removed, customLeft bool, err error) {
	removed, customLeft, _, err = s.removeHook(place)
	return removed, customLeft, err
}

// RemoveHookNoted is RemoveHook that also returns a sentence for the reply when the hooks file
// was rewritten but what it held before could not be given the backup name
// `<name>.troy-backup`: the sentence names the file that holds it. It is empty otherwise.
func (s *System) RemoveHookNoted(place HooksPlace) (removed, customLeft bool, note string, err error) {
	return s.removeHook(place)
}

func (s *System) removeHook(place HooksPlace) (bool, bool, string, error) {
	removed, err := s.removeHooks(place)
	return removed.start || removed.trail > 0, removed.startCustom, removed.note, err
}

// hooksRemoved is what removing the hooks did.
type hooksRemoved struct {
	start       bool
	startCustom bool
	// trail is how many trail groups were taken out; trailCustom, whether a trail hook of the
	// person's own is still there; trailErr, why the trail hooks could not be looked at.
	trail       int
	trailCustom bool
	trailErr    error
	note        string
}

// removeHooks takes the session-start hook and the session-trail hooks Troy wrote out of the
// file, in one write. Trail hooks are looked for whatever the place says, so a hook written by
// an earlier connect always goes. A trail list Troy cannot read keeps nothing else from going.
func (s *System) removeHooks(place HooksPlace) (hooksRemoved, error) {
	file, before, text, err := s.hooksFile(place)
	if err != nil {
		return hooksRemoved{}, err
	}
	if text == nil || isBlank(*text) {
		return hooksRemoved{}, nil
	}
	rules := s.rules()
	result, err := rules.removing(*text, place.File)
	if err != nil {
		return hooksRemoved{}, err
	}
	removed := hooksRemoved{start: result.removed, startCustom: result.customLeft}
	current := *text
	if result.removed {
		current = result.text
	}
	trailText := current
	for _, event := range TrailEvents {
		trail, err := rules.forSpec(trailSpec(event)).removing(trailText, place.File)
		if err != nil {
			removed.trail, removed.trailCustom, removed.trailErr = 0, false, err
			trailText = current
			break
		}
		removed.trailCustom = removed.trailCustom || trail.customLeft
		if trail.removed {
			removed.trail += trail.count
			trailText = trail.text
		}
	}
	current = trailText
	if current == *text {
		return removed, nil
	}
	note, err := replaceFileNoted(diskFS{}, file, []byte(current), before, true, place.File, true, nil)
	if err != nil {
		return hooksRemoved{}, err
	}
	removed.note = note
	return removed, nil
}

// HasHook reports whether the client's hooks file has a hook that runs Troy. known is false
// for a client without hooks, and when the file cannot be read as expected.
func (s *System) HasHook(guide Guide) (has, known bool) {
	if guide.Hooks == nil {
		return false, false
	}
	_, _, text, err := s.hooksFile(*guide.Hooks)
	if err != nil {
		return false, false
	}
	if text == nil || isBlank(*text) {
		return false, true
	}
	return s.rules().isPresent(*text)
}

// hooksFile is the hooks file itself rather than a link to it, what it holds now, and that as
// text (nil: no file).
func (s *System) hooksFile(place HooksPlace) (string, []byte, *string, error) {
	expanded, err := s.place(place.File)
	if err != nil {
		return "", nil, nil, err
	}
	file := resolveLinks(expanded)
	before, err := os.ReadFile(file)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			if _, statErr := os.Lstat(file); statErr != nil {
				return file, nil, nil, nil
			}
		}
		return "", nil, nil, failure(place.File + " cannot be read, so Troy will not edit it.")
	}
	// Every byte has to come back out as it went in, a byte order mark included, because
	// what is written is this text with a few characters added.
	if !utf8.Valid(before) {
		return "", nil, nil, failure(place.File + " is not text Troy can read, so Troy will not edit it.")
	}
	text := string(before)
	return file, before, &text, nil
}

// hookAdded is what connecting did about the hooks, as sentences for the reply. The server is
// registered by then, so a hook that could not be added is reported and not returned as an error.
func (s *System) hookAdded(guide Guide, binary string) string {
	place := guide.Hooks
	if place == nil {
		return ""
	}
	added, err := s.addHooks(*place, binary)
	if err != nil {
		return " The session-start hook was not added: " + err.Error()
	}
	note := ""
	if added.hook.Note != "" {
		note = " " + added.hook.Note
	}
	var text string
	switch added.start {
	case HookAdded:
		text = " Added the session-start hook to " + place.File + ". " + place.Note + note
	case HookUpdated:
		text = " The session-start hook in " + place.File + " now runs this binary. " + place.Note + note
	case HookAlreadyThere:
		text = " The session-start hook is already in " + place.File + ". " + place.Note
	default:
		text = " " + place.File + " already has a hook of your own that runs Troy; it was left as it is."
	}
	if place.Trail {
		text += trailAdded(*place, added)
	}
	return withNote(text, added.note)
}

// trailAdded is the sentence about the session-trail hooks after connecting.
func trailAdded(place HooksPlace, added hooksAdded) string {
	if added.trailErr != nil {
		return " The session-trail hooks were not added: " + added.trailErr.Error()
	}
	events := strings.Join(TrailEvents, ", ")
	wrote, moved, custom := false, false, false
	for _, change := range added.trail {
		switch change {
		case HookAdded:
			wrote = true
		case HookUpdated:
			moved = true
		case HookCustom:
			custom = true
		}
	}
	text := ""
	switch {
	case wrote:
		text = " Added the session-trail hooks (" + events + ") to " + place.File + "."
	case moved:
		text = " The session-trail hooks in " + place.File + " now run this binary."
	case !custom:
		text = " The session-trail hooks (" + events + ") are already in " + place.File + "."
	}
	if custom {
		text += " A session-trail hook of your own that runs Troy is in " + place.File + "; it was left as it is."
	}
	if (wrote || moved) && place.TrailNote != "" {
		text += " " + place.TrailNote
	}
	return text
}

func (s *System) hookRemoved(guide Guide) string {
	place := guide.Hooks
	if place == nil {
		return ""
	}
	removed, err := s.removeHooks(*place)
	if err != nil {
		return " The session-start hook is still in " + place.File + ": " + err.Error()
	}
	text := ""
	if removed.start {
		text = " Removed the session-start hook from " + place.File + "."
	}
	if removed.trail > 0 {
		text += " Removed the session-trail hooks from " + place.File + "."
	}
	if removed.startCustom {
		text += " A hook of your own that runs Troy is still in " + place.File + "."
	}
	if removed.trailCustom {
		text += " A session-trail hook of your own that runs Troy is still in " + place.File + "."
	}
	if removed.trailErr != nil {
		text += " The session-trail hooks were left in " + place.File + ": " + removed.trailErr.Error()
	}
	return withNote(text, removed.note)
}

// withNote is a reply with a note of the file replacement after it, if there is one.
func withNote(reply, note string) string {
	if note == "" {
		return reply
	}
	return strings.TrimRight(reply, " ") + " " + note
}

// edit rewrites a client's JSON settings file with change applied, losing nothing else in it.
//   - The file must be a JSON object; anything else (comments, a list) is refused, not repaired.
//   - The file that was replaced is kept next to the new one as `<name>.troy-backup`.
//   - If the client saved the file while Troy was editing it, the client's version stays,
//     nothing of Troy's is written and the caller is asked to try again.
//   - The file keeps its line endings and its byte order mark, if it has one.
//
// The string is the note of replaceFileNoted for the reply (empty: nothing to say).
func (s *System) edit(path, shown string, guide Guide, change func(root map[string]any) error) (string, error) {
	// The file itself rather than a link to it, so settings kept in a dotfiles folder stay linked.
	file := resolveLinks(path)
	before, err := os.ReadFile(file)
	existed := err == nil
	if err != nil && !(errors.Is(err, fs.ErrNotExist) && !lexists(file)) {
		return "", failure(shown + " cannot be read, so Troy will not rewrite it. Add this entry by hand:\n" + guide.Manual)
	}
	root := map[string]any{}
	if existed && len(bytes.Trim(before, " \n\r\t")) > 0 {
		parsed, ok := parseObject(before)
		if !ok {
			return "", failure(shown + " is not plain JSON, so Troy will not rewrite it. Add this entry by hand:\n" + guide.Manual)
		}
		root = parsed
	}
	if err := change(root); err != nil {
		return "", err
	}
	data := styleOf(before).apply(prettyJSON(root))
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return "", failure(shown + " could not be written: " + reason(err) + ".")
	}
	return replaceFileNoted(diskFS{}, file, data, before, existed, shown, false, nil)
}

func lexists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// resolveLinks is path with every link in it resolved, as Foundation's resolvingSymlinksInPath
// does: also when the file itself does not exist yet, and for a link that points nowhere.
func resolveLinks(path string) string {
	path = filepath.Clean(path)
	for range 40 {
		if resolved, err := filepath.EvalSymlinks(path); err == nil {
			return resolved
		}
		info, err := os.Lstat(path)
		if err == nil && info.Mode()&os.ModeSymlink != 0 {
			target, err := os.Readlink(path)
			if err != nil {
				return path
			}
			if !filepath.IsAbs(target) {
				// Relative to the folder the link really lies in: when that folder is reached
				// through a link, ".." in the target applies to where the folder is, not to
				// the path as typed.
				target = filepath.Join(resolveLinks(filepath.Dir(path)), target)
			}
			path = filepath.Clean(target)
			continue
		}
		parent := filepath.Dir(path)
		if parent == path {
			return path
		}
		return filepath.Join(resolveLinks(parent), filepath.Base(path))
	}
	return path
}
