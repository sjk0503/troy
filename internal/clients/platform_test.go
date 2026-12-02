package clients

import (
	"encoding/json"
	"strings"
	"testing"
)

// The per-OS decisions that are pure data or text: they run on every OS by describing the
// System, so a Windows table is checked on Linux and the other way round.

var windowsRules = hookRules{windows: true}

func windowsSystem() *System {
	return &System{OS: "windows", Home: `C:\Users\me`, Env: map[string]string{
		"APPDATA": `C:\Users\me\AppData\Roaming`, "LOCALAPPDATA": `C:\Users\me\AppData\Local`,
		"ProgramFiles": `C:\Program Files`,
	}, prober: fakeProbe{}, shortNames: func(string) string { return "" }}
}

// fakeProbe answers what is on a made-up disk.
type fakeProbe struct {
	files    map[string]bool
	packages []string
}

func (p fakeProbe) exists(path string) bool { return p.files[path] }
func (p fakeProbe) glob(pattern string) []string {
	if strings.HasSuffix(pattern, `\Packages\Claude_*`) {
		return p.packages
	}
	return nil
}

func TestPlatformClientFilesPerSystem(t *testing.T) {
	mac := (&System{OS: "darwin", Home: "/Users/me"}).Files(nil)
	if mac.ClaudeSettings != "~/.claude/settings.json" || mac.ClaudeState != "~/.claude.json" || mac.CodexHome != "~/.codex" ||
		mac.ClaudeDesktop != "~/Library/Application Support/Claude/claude_desktop_config.json" || mac.Cursor != "~/.cursor/mcp.json" ||
		mac.VSCode != "~/Library/Application Support/Code/User/mcp.json" || mac.Gemini != "~/.gemini/settings.json" ||
		mac.ClaudeApp[0] != "/Applications/Claude.app" || mac.VSCodeApp[0] != "/Applications/Visual Studio Code.app" {
		t.Errorf("macOS files %+v", mac)
	}

	linux := &System{OS: "linux", Home: "/home/me"}
	files := linux.Files(nil)
	if files.ClaudeDesktop != "~/.config/Claude/claude_desktop_config.json" || files.VSCode != "~/.config/Code/User/mcp.json" ||
		files.Cursor != "~/.cursor/mcp.json" || files.Gemini != "~/.gemini/settings.json" || files.ClaudeSettings != "~/.claude/settings.json" {
		t.Errorf("Linux files %+v", files)
	}
	files = linux.Files(map[string]string{"XDG_CONFIG_HOME": "/data/config/", "CLAUDE_CONFIG_DIR": "/work/claude/", "CODEX_HOME": "/work/codex"})
	if files.ClaudeDesktop != "/data/config/Claude/claude_desktop_config.json" || files.VSCode != "/data/config/Code/User/mcp.json" ||
		files.ClaudeSettings != "/work/claude/settings.json" || files.ClaudeState != "/work/claude/.claude.json" || files.CodexHome != "/work/codex" {
		t.Errorf("Linux files with the environment %+v", files)
	}
	// A relative XDG_CONFIG_HOME is ignored, as the XDG base directory rules say.
	if files = linux.Files(map[string]string{"XDG_CONFIG_HOME": "config"}); files.VSCode != "~/.config/Code/User/mcp.json" {
		t.Errorf("relative XDG_CONFIG_HOME used: %s", files.VSCode)
	}

	windows := windowsSystem()
	files = windows.Files(windows.Env)
	want := ClientFiles{
		ClaudeSettings: `C:\Users\me\.claude\settings.json`, ClaudeState: `C:\Users\me\.claude.json`, CodexHome: `C:\Users\me\.codex`,
		ClaudeDesktop: `C:\Users\me\AppData\Roaming\Claude\claude_desktop_config.json`, Cursor: `C:\Users\me\.cursor\mcp.json`,
		VSCode: `C:\Users\me\AppData\Roaming\Code\User\mcp.json`, Gemini: `C:\Users\me\.gemini\settings.json`,
	}
	if files.ClaudeSettings != want.ClaudeSettings || files.ClaudeState != want.ClaudeState || files.CodexHome != want.CodexHome ||
		files.ClaudeDesktop != want.ClaudeDesktop || files.Cursor != want.Cursor || files.VSCode != want.VSCode || files.Gemini != want.Gemini {
		t.Errorf("Windows files\n got %+v\nwant %+v", files, want)
	}
	if files.VSCodeApp[0] != `C:\Users\me\AppData\Local\Programs\Microsoft VS Code\Code.exe` || files.VSCodeApp[1] != `C:\Program Files\Microsoft VS Code\Code.exe` {
		t.Errorf("VS Code apps %v", files.VSCodeApp)
	}
	// CLAUDE_CONFIG_DIR and CODEX_HOME are followed, a backslash at their end dropped; the
	// variable names match without regard to case, as Windows matches them.
	files = windows.Files(map[string]string{"claude_config_dir": `D:\profiles\claude\`, "CODEX_HOME": `D:\codex`})
	if files.ClaudeSettings != `D:\profiles\claude\settings.json` || files.ClaudeState != `D:\profiles\claude\.claude.json` || files.CodexHome != `D:\codex` {
		t.Errorf("Windows files with the environment %+v", files)
	}
	// Without APPDATA the usual place under the home folder.
	if files = windows.Files(map[string]string{}); files.VSCode != `C:\Users\me\AppData\Roaming\Code\User\mcp.json` {
		t.Errorf("VS Code without APPDATA: %s", files.VSCode)
	}
}

// The Microsoft Store build of Claude Desktop reads its own copy of the settings when it has
// one, else the one in %APPDATA%; a new file goes where the app would write it.
func TestPlatformClaudeDesktopFromTheMicrosoftStore(t *testing.T) {
	windows := windowsSystem()
	pkg := `C:\Users\me\AppData\Local\Packages\Claude_pzs8sxrjxfjjc`
	private := pkg + `\LocalCache\Roaming\Claude\claude_desktop_config.json`
	plain := `C:\Users\me\AppData\Roaming\Claude\claude_desktop_config.json`
	cases := []struct {
		probe fakeProbe
		want  string
	}{
		{fakeProbe{}, plain},
		{fakeProbe{packages: []string{pkg}}, private},
		{fakeProbe{packages: []string{pkg}, files: map[string]bool{plain: true}}, plain},
		{fakeProbe{packages: []string{pkg}, files: map[string]bool{plain: true, private: true}}, private},
	}
	for _, c := range cases {
		windows.prober = c.probe
		if got := windows.Files(windows.Env).ClaudeDesktop; got != c.want {
			t.Errorf("%+v: got %s", c.probe, got)
		}
	}
	windows.prober = fakeProbe{packages: []string{pkg}}
	if apps := windows.Files(windows.Env).ClaudeApp; len(apps) != 2 || apps[1] != pkg {
		t.Errorf("the package does not count as installed: %v", apps)
	}
}

func TestPlatformGuidesPerSystem(t *testing.T) {
	windows := windowsSystem()
	binary := `C:\Users\me\AppData\Local\Programs\Troy\troy.exe`
	guides := windows.Guides(binary)
	ids := make([]string, len(guides))
	for i, guide := range guides {
		ids[i] = guide.ID
	}
	if strings.Join(ids, ",") != "claude-code,codex,claude-desktop,cursor,vscode,gemini" {
		t.Errorf("ids %v", ids)
	}
	// What to type by hand reads the same in PowerShell and Command Prompt: double quotes,
	// `--` quoted for PowerShell's sake.
	if guides[0].Manual != `claude mcp add --transport stdio --scope user troy "--" C:\Users\me\AppData\Local\Programs\Troy\troy.exe mcp` {
		t.Errorf("Claude Code manual %q", guides[0].Manual)
	}
	if got := windows.Guides(`C:\Program Files\Troy\troy.exe`)[1].Manual; got != `codex mcp add troy "--" "C:\Program Files\Troy\troy.exe" mcp` {
		t.Errorf("Codex manual %q", got)
	}
	// VS Code's file is edited on Windows; its entry gets the type VS Code expects.
	vscode := guides[4]
	if vscode.Method.Kind != ByJSONFile || vscode.Method.Key != "servers" || vscode.Method.EntryType != "stdio" ||
		vscode.Method.Path != `C:\Users\me\AppData\Roaming\Code\User\mcp.json` {
		t.Errorf("VS Code method %+v", vscode.Method)
	}
	if !strings.Contains(vscode.Manual, `"command": "C:\\Users\\me\\AppData\\Local\\Programs\\Troy\\troy.exe"`) {
		t.Errorf("VS Code manual %q", vscode.Manual)
	}
	if guides[0].Hooks == nil || !guides[0].Hooks.Exec || guides[0].Hooks.File != `C:\Users\me\.claude\settings.json` {
		t.Errorf("Claude Code hooks %+v", guides[0].Hooks)
	}
	if guides[1].Hooks.File != `C:\Users\me\.codex\hooks.json` || guides[1].Hooks.InlineFile != `C:\Users\me\.codex\config.toml` || guides[1].Hooks.Exec {
		t.Errorf("Codex hooks %+v", guides[1].Hooks)
	}
	for _, os := range []string{"darwin", "linux"} {
		unix := &System{OS: os, Home: "/home/me"}
		g := unix.Guides("/opt/my tools/troy")
		if g[4].Method.Kind != ByCommand || g[4].Method.Argv[0] != "code" || g[0].Hooks.Exec {
			t.Errorf("%s: VS Code %+v", os, g[4].Method)
		}
		if !strings.Contains(g[0].Manual, "'/opt/my tools/troy'") {
			t.Errorf("%s: manual %q", os, g[0].Manual)
		}
	}
}

// On Windows the client picks the shell, so the hook's string must run in Git Bash,
// PowerShell and cmd alike.
func TestPlatformWindowsHookCommand(t *testing.T) {
	windows := windowsSystem()
	plain := `C:\Users\me\AppData\Local\Programs\Troy\troy.exe`
	hook, err := windows.HookFor(plain, "", false)
	if err != nil || hook.Command != "C:/Users/me/AppData/Local/Programs/Troy/troy.exe context --quiet" || hook.IsExec() || hook.Note != "" {
		t.Errorf("bare form %+v %v", hook, err)
	}
	// Claude Code takes the same string when no quoting is needed.
	if exec, _ := windows.HookFor(plain, "", true); !exec.equal(hook) {
		t.Errorf("Claude Code form %+v", exec)
	}
	spaced := `C:\Program Files\Troy\troy.exe`
	// Claude Code: the exec form, no shell at all.
	hook, err = windows.HookFor(spaced, "", true)
	if err != nil || !hook.IsExec() || hook.Command != spaced || strings.Join(hook.Args, " ") != "context --quiet" {
		t.Errorf("exec form %+v %v", hook, err)
	}
	if hook.Group() != `{ "hooks": [ { "type": "command", "command": "C:\\Program Files\\Troy\\troy.exe", "args": ["context", "--quiet"], "timeout": 10 } ] }` {
		t.Errorf("exec group %s", hook.Group())
	}
	if !isStandardExec(windowsRules.kind(mustParse(t, hook.Group())), spaced) {
		t.Error("the exec form Troy writes is not its own")
	}
	// Codex: troy is not on PATH here, so double quotes, and the note says what they need.
	hook, err = windows.HookFor(spaced, "", false)
	if err != nil || hook.Command != `"C:/Program Files/Troy/troy.exe" context --quiet` || hook.Note != windowsQuotedNote {
		t.Errorf("quoted form %+v %v", hook, err)
	}
	// A database is written the same way.
	hook, _ = windows.HookFor(plain, `D:\data\team.db`, false)
	if hook.Command != "C:/Users/me/AppData/Local/Programs/Troy/troy.exe --db D:/data/team.db context --quiet" {
		t.Errorf("with a database %q", hook.Command)
	}
	hook, _ = windows.HookFor(plain, `D:\my data\team.db`, true)
	if strings.Join(hook.Args, "|") != `--db|D:\my data\team.db|context|--quiet` {
		t.Errorf("exec with a database %+v", hook)
	}
	// Characters no shell takes in double quotes: no hook, and the person is told.
	if _, err := windows.HookFor(`C:\100% sure\troy.exe`, "", false); !isFailure(err) {
		t.Errorf("a %% in the path: %v", err)
	}
	// The printed hook (troy guide --hook) is the string form.
	document, note, err := windows.SessionStartHook(spaced, "")
	if err != nil || !strings.Contains(document, `"command": "\"C:/Program Files/Troy/troy.exe\" context --quiet"`) || note == "" {
		t.Errorf("printed hook %s %q %v", document, note, err)
	}
	if _, err := parseJSON([]byte(document)); err != nil {
		t.Error(err)
	}
}

func mustParse(t *testing.T, text string) any {
	t.Helper()
	value, err := parseJSON([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func isStandardExec(kind hookKind, command string) bool {
	return kind.tag == kindStandard && kind.hook.IsExec() && kind.hook.Command == command
}

// Recognising Troy's own hook on Windows accepts every form written there, and stays as
// narrow as the Swift rules otherwise.
func TestPlatformWindowsHookRecognition(t *testing.T) {
	group := func(hook string) any {
		return mustParse(t, `{ "hooks": [ `+hook+` ] }`)
	}
	standard := []string{
		`{ "type": "command", "command": "C:/Users/me/bin/troy.exe context --quiet", "timeout": 10 }`,
		`{ "type": "command", "command": "\"C:/Program Files/Troy/troy.exe\" context --quiet", "timeout": 10 }`,
		`{ "type": "command", "command": "troy context --quiet", "timeout": 10 }`,
		`{ "type": "command", "command": "C:/Users/me/bin/Troy-1.2.EXE context --quiet", "timeout": 10 }`,
		`{ "type": "command", "command": "C:\\Program Files\\Troy\\troy.exe", "args": ["context", "--quiet"], "timeout": 10 }`,
	}
	for _, hook := range standard {
		if windowsRules.kind(group(hook)).tag != kindStandard {
			t.Errorf("not Troy's own: %s", hook)
		}
	}
	custom := []string{
		// Backslashes in the string form: Git Bash would eat them; Troy never writes it.
		`{ "type": "command", "command": "C:\\Users\\me\\bin\\troy.exe context --quiet", "timeout": 10 }`,
		// Quotes around a path that needs none, another time limit, a relative path.
		`{ "type": "command", "command": "\"C:/Users/me/bin/troy.exe\" context --quiet", "timeout": 10 }`,
		`{ "type": "command", "command": "C:/Users/me/bin/troy.exe context --quiet", "timeout": 60 }`,
		`{ "type": "command", "command": "./troy.exe context --quiet", "timeout": 10 }`,
		`{ "type": "command", "command": "& \"C:/Program Files/Troy/troy.exe\" context --quiet", "timeout": 10 }`,
		// Exec forms Troy does not write. Another database is the person's own, as in the string form.
		`{ "type": "command", "command": "C:\\Program Files\\Troy\\troy.exe", "args": ["--db", "D:\\team.db", "context", "--quiet"], "timeout": 10 }`,
		`{ "type": "command", "command": "C:\\Troy\\troy.exe", "args": ["context", "--quiet", "--max-chars", "900"], "timeout": 10 }`,
		`{ "type": "command", "command": "C:\\Troy\\troy.exe", "args": ["context", "--quiet"] }`,
		`{ "type": "command", "command": "C:\\Troy\\troy.exe", "args": ["context", "--quiet"], "timeout": 10, "shell": "bash" }`,
		`{ "type": "command", "command": "troy.exe", "args": ["context", "--quiet"], "timeout": 10 }`,
	}
	for _, hook := range custom {
		if windowsRules.kind(group(hook)).tag != kindCustom {
			t.Errorf("not the person's own: %s", hook)
		}
	}
	if windowsRules.kind(group(`{ "type": "command", "command": "C:\\Troy\\troy.exe", "args": ["mcp"], "timeout": 10 }`)).tag != kindOther {
		t.Error("troy mcp is not a context hook")
	}
	if !windowsRules.isTroy(`C:\x\Troy.EXE`) || windowsRules.isTroy(`C:\x\destroy.exe`) {
		t.Error("isTroy on Windows")
	}
}

// A hook that already runs this binary in another form Troy writes is left as it is: Codex
// would ask the person to trust a changed command again. A quoted one makes way for a form
// every shell takes once that is possible.
func TestPlatformWindowsHookIsNotRewrittenWhenItIsAlreadyRight(t *testing.T) {
	windows := windowsSystem()
	spaced := `C:\Program Files\Troy\troy.exe`
	quoted, _ := windows.HookFor(spaced, "", false)
	text := addedText(t, windowsRules, quoted.Command, nil)
	// The same binary, spelled with backslashes and another case.
	result, err := windowsRules.adding(quoted, &text, "f", windows.sameHook(`c:\program files\troy\TROY.exe`, quoted))
	if err != nil || result.tag != addedPresent {
		t.Errorf("rewritten: %+v %v", result, err)
	}
	// Claude Code: the exec form takes the place of the quoted string where it stands.
	exec, _ := windows.HookFor(spaced, "", true)
	result, err = windowsRules.adding(exec, &text, "f", windows.sameHook(spaced, exec))
	if err != nil || result.tag != addedUpdated || result.was != quoted.Command {
		t.Fatalf("not updated to the exec form: %+v %v", result, err)
	}
	if !strings.Contains(result.text, exec.Group()) || len(groupsOf(t, result.text)) != 1 {
		t.Errorf("updated text %s", result.text)
	}
	// And the exec form is found again, and taken out.
	again, err := windowsRules.adding(exec, &result.text, "f", windows.sameHook(spaced, exec))
	if err != nil || again.tag != addedPresent {
		t.Errorf("exec form not present: %+v %v", again, err)
	}
	removed, err := windowsRules.removing(result.text, "f")
	if err != nil || !removed.removed || len(groupsOf(t, removed.text)) != 0 {
		t.Errorf("exec form not removed: %+v %v", removed, err)
	}
	// Another binary: the exec form follows it, in place.
	moved, _ := windows.HookFor(`D:\Other Place\troy.exe`, "", true)
	result2, err := windowsRules.adding(moved, &result.text, "f", windows.sameHook(`D:\Other Place\troy.exe`, moved))
	if err != nil || result2.tag != addedUpdated || !strings.Contains(result2.text, moved.Group()) {
		t.Errorf("exec form did not follow the binary: %+v %v", result2, err)
	}
}

func TestPlatformQuotingForPowerShellAndBatchFiles(t *testing.T) {
	cases := map[string]string{
		"mcp": "mcp", "--": `"--"`, "--scope": "--scope", `C:\x\troy.exe`: `C:\x\troy.exe`,
		`C:\Program Files\troy.exe`: `"C:\Program Files\troy.exe"`, "it's": `"it's"`, "": `""`, "@x": `"@x"`,
		"a;b": `"a;b"`, `C:\dir\`: `C:\dir\`,
	}
	for word, want := range cases {
		if got, only := quoteWindows(word); got != want || only {
			t.Errorf("quoteWindows(%q) = %q %v, want %q", word, got, only, want)
		}
	}
	// What only PowerShell reads in single quotes, and the message then says so.
	for word, want := range map[string]string{"$HOME": "'$HOME'", `{"a":1}`: `'{"a":1}'`, "100%": "'100%'", `C:\my dir\`: `'C:\my dir\'`, "it's $x": "'it''s $x'"} {
		if got, only := quoteWindows(word); got != want || !only {
			t.Errorf("quoteWindows(%q) = %q %v, want %q for PowerShell", word, got, only, want)
		}
	}
	if got := byHand("windows", []string{"code", "--add-mcp", `{"a":1}`}); got != "run this yourself in PowerShell:\ncode --add-mcp '{\"a\":1}'" {
		t.Errorf("byHand %q", got)
	}
	if got := byHand("windows", []string{"codex", "mcp", "add", "troy", "--", `C:\Program Files\troy.exe`}); got != "run this yourself:\ncodex mcp add troy \"--\" \"C:\\Program Files\\troy.exe\"" {
		t.Errorf("byHand %q", got)
	}
	line, err := batchCommandLine(`C:\Users\me\AppData\Roaming\npm\claude.cmd`, []string{"mcp", "add", "--", `C:\Program Files (x86)\Troy\troy.exe`, `C:\dir\`, "a&b"})
	want := `/d /v:off /s /c ""C:\Users\me\AppData\Roaming\npm\claude.cmd" "mcp" "add" "--" "C:\Program Files (x86)\Troy\troy.exe" "C:\dir\\" "a&b""`
	if err != nil || line != want {
		t.Errorf("batch line\n got %s\nwant %s (%v)", line, want, err)
	}
	for _, unsafe := range []string{`{"name":"troy"}`, "100%", "wow!", "a\nb"} {
		if _, err := batchCommandLine(`C:\npm\code.cmd`, []string{unsafe}); err == nil {
			t.Errorf("%q passed to a batch file", unsafe)
		}
	}
}

func TestPlatformJSONWriting(t *testing.T) {
	root, _ := parseObject([]byte(`{"b":{"x":[]},"a":{"c":1.50,"d":[true,null,"/x\n"]},"e":{}}`))
	want := "{\n  \"a\" : {\n    \"c\" : 1.50,\n    \"d\" : [\n      true,\n      null,\n      \"/x\\n\"\n    ]\n  },\n  \"b\" : {\n    \"x\" : [\n\n    ]\n  },\n  \"e\" : {\n\n  }\n}"
	if got := prettyJSON(root); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if jsonString("a\"\\\u0001\u007f\u2028é") != `"a\"\\\u0001\u007f\u2028é"` {
		t.Errorf("jsonString %s", jsonString("a\"\\\u0001\u007f\u2028é"))
	}
	style := styleOf([]byte("\xEF\xBB\xBF{\r\n}"))
	if got := string(style.apply("{\n  \"a\" : 1\n}")); got != "\xEF\xBB\xBF{\r\n  \"a\" : 1\r\n}" {
		t.Errorf("style %q", got)
	}
	if got := string(styleOf([]byte("{\n}")).apply("{\n}")); got != "{\n}" {
		t.Errorf("a byte order mark was added: %q", got)
	}
	if !jsonEqual(json.Number("10"), json.Number("1e1")) || jsonEqual(json.Number("10"), "10") {
		t.Error("jsonEqual on numbers")
	}
}
