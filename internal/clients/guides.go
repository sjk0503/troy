package clients

import (
	"path/filepath"
	"strings"
)

// ServerName is the name Troy's MCP server is registered under in every client.
const ServerName = "troy"

// ClaudeCodeFollowUp is printed after connecting Claude Code.
//
// Claude Code asks before each call of a tool that no rule allows, and a session nobody
// watches (`claude -p`, a delegated worker) is refused instead: measured on 2026-11-24, when
// the one session that tried `troy_context` got "you haven't granted it yet". Permissions
// are the person's to give, so connecting says how and changes no permission.
const ClaudeCodeFollowUp = "One more step, yours to take: allow Troy's tools in ~/.claude/settings.json.\n" +
	"Until then Claude Code asks before every call, and sessions nobody watches (claude -p, delegated workers) are refused.\n" +
	"    \"permissions\": { \"allow\": [\"mcp__troy\"] }"

// MethodKind is how a client is told about the server.
type MethodKind int

const (
	// ByCommand: the client's own command line tool registers the server.
	ByCommand MethodKind = iota
	// ByJSONFile: the server is an entry in a JSON settings file, `file[key]["troy"]`.
	ByJSONFile
)

// Method is how one client is told about the server.
type Method struct {
	Kind MethodKind
	// Argv is the command that registers the server (ByCommand). Argv[0] is the tool's name.
	Argv []string
	// Path and Key name the settings file and the table of servers in it (ByJSONFile).
	Path string
	Key  string
	// EntryType, when not empty, is the "type" an entry gets when it has none (VS Code's
	// `mcp.json`, edited directly on Windows, takes "stdio").
	EntryType string
}

// HooksPlace is the file a client reads its hooks from, in the shape `hooks.SessionStart`.
type HooksPlace struct {
	// File is the hooks file. A leading `~` is not expanded.
	File string
	// InlineFile is a settings file of the same client that can declare hooks too. When it
	// does, Troy adds nothing: Codex warns at every start about a folder that declares hooks in both.
	InlineFile string
	// Note is what the client does with a hook that is in the file, as a sentence.
	Note string
	// Exec allows the exec form (`command` plus `args`, no shell) where the string form would
	// need quoting. Claude Code on Windows only.
	Exec bool
	// Trail: connecting also adds the session-trail hooks (`troy trail --quiet` on each of
	// TrailEvents), in the same write as the session-start hook.
	Trail bool
	// TrailNote is what the client does with the trail hooks once they are in the file.
	TrailNote string
}

// Guide is how one AI client is told about the Troy MCP server.
type Guide struct {
	// ID is stable: "claude-code", "codex", "claude-desktop", "cursor", "vscode", "gemini".
	ID     string
	Name   string
	Method Method
	// RemoveArgv is the command that removes the registration, when the client has one.
	RemoveArgv []string
	// StatusFile shows whether the server is registered. A leading `~` is not expanded.
	StatusFile string
	// StatusKey is the JSON key holding the servers in StatusFile; empty for Codex's TOML file.
	StatusKey string
	// AppPaths are places whose presence shows the client is installed, when it is an app.
	AppPaths []string
	// Manual is what to run or paste when connecting by hand.
	Manual string
	// FollowUp is what the person still has to do themselves after the server is registered,
	// when the client needs it before agents can use Troy unasked. Troy never changes these settings.
	FollowUp string
	// Hooks is where the client keeps its hooks, when connecting also adds Troy's session-start hook.
	Hooks *HooksPlace
}

// ClientFiles is where each client keeps its files on one system. Paths on macOS and Linux
// start with `~` where they are under the home folder, as the Swift version shows them; on
// Windows they are absolute.
type ClientFiles struct {
	ClaudeSettings string // Claude Code settings, where its hooks are
	ClaudeState    string // Claude Code's `.claude.json`, where its servers are registered
	CodexHome      string // Codex's folder: config.toml and hooks.json
	ClaudeDesktop  string // claude_desktop_config.json
	Cursor         string // Cursor's global mcp.json
	VSCode         string // the VS Code user profile's mcp.json
	Gemini         string // Gemini CLI's user settings.json
	ClaudeApp      []string
	CursorApp      []string
	VSCodeApp      []string
}

// Files is where each client keeps its files on this system, with the environment env (the
// process environment, or the login shell's; see settled).
//
// Sources: Claude Code settings and `CLAUDE_CONFIG_DIR` (code.claude.com/docs/en/settings,
// /claude-directory); Codex `CODEX_HOME` (learn.chatgpt.com/docs/hooks); Claude Desktop
// (modelcontextprotocol.io/quickstart/user); VS Code profile folder per OS (Electron's
// user data folder: %APPDATA%, ~/Library/Application Support, $XDG_CONFIG_HOME).
func (s *System) Files(env map[string]string) ClientFiles {
	var f ClientFiles
	if custom := s.folderFromEnv(env, "CLAUDE_CONFIG_DIR"); custom != "" {
		f.ClaudeSettings = s.join(custom, "settings.json")
		f.ClaudeState = s.join(custom, ".claude.json")
	}
	f.CodexHome = s.folderFromEnv(env, "CODEX_HOME")
	switch s.OS {
	case "windows":
		home := s.Home
		if f.ClaudeSettings == "" {
			f.ClaudeSettings = s.join(home, ".claude", "settings.json")
			f.ClaudeState = s.join(home, ".claude.json")
		}
		if f.CodexHome == "" {
			f.CodexHome = s.join(home, ".codex")
		}
		roaming := s.knownFolder(env, "APPDATA", "AppData", "Roaming")
		local := s.knownFolder(env, "LOCALAPPDATA", "AppData", "Local")
		f.ClaudeDesktop = s.claudeDesktopWindows(roaming, local)
		f.Cursor = s.join(home, ".cursor", "mcp.json")
		f.VSCode = s.join(roaming, "Code", "User", "mcp.json")
		f.Gemini = s.join(home, ".gemini", "settings.json")
		f.ClaudeApp = []string{s.join(local, "AnthropicClaude", "claude.exe")}
		if packages := s.claudePackages(local); len(packages) > 0 {
			f.ClaudeApp = append(f.ClaudeApp, packages[0])
		}
		f.CursorApp = []string{s.join(local, "Programs", "cursor", "Cursor.exe")}
		f.VSCodeApp = []string{s.join(local, "Programs", "Microsoft VS Code", "Code.exe")}
		if programs := lookupEnv(s.OS, env, "ProgramFiles"); programs != "" {
			f.VSCodeApp = append(f.VSCodeApp, s.join(programs, "Microsoft VS Code", "Code.exe"))
		}
	case "darwin":
		if f.ClaudeSettings == "" {
			f.ClaudeSettings, f.ClaudeState = "~/.claude/settings.json", "~/.claude.json"
		}
		if f.CodexHome == "" {
			f.CodexHome = "~/.codex"
		}
		f.ClaudeDesktop = "~/Library/Application Support/Claude/claude_desktop_config.json"
		f.Cursor = "~/.cursor/mcp.json"
		f.VSCode = "~/Library/Application Support/Code/User/mcp.json"
		f.Gemini = "~/.gemini/settings.json"
		f.ClaudeApp = []string{"/Applications/Claude.app"}
		f.CursorApp = []string{"/Applications/Cursor.app"}
		f.VSCodeApp = []string{"/Applications/Visual Studio Code.app"}
	default:
		if f.ClaudeSettings == "" {
			f.ClaudeSettings, f.ClaudeState = "~/.claude/settings.json", "~/.claude.json"
		}
		if f.CodexHome == "" {
			f.CodexHome = "~/.codex"
		}
		// XDG base directories: an unset, empty or relative XDG_CONFIG_HOME means ~/.config.
		config := "~/.config"
		if xdg := lookupEnv(s.OS, env, "XDG_CONFIG_HOME"); strings.HasPrefix(xdg, "/") {
			config = strings.TrimSuffix(xdg, "/")
		}
		f.ClaudeDesktop = config + "/Claude/claude_desktop_config.json"
		f.Cursor = "~/.cursor/mcp.json"
		f.VSCode = config + "/Code/User/mcp.json"
		f.Gemini = "~/.gemini/settings.json"
	}
	return f
}

// knownFolder is a Windows folder named by an environment variable, or its usual place under
// the home folder when the variable is not set.
func (s *System) knownFolder(env map[string]string, name string, fallback ...string) string {
	if value := strings.TrimSpace(lookupEnv(s.OS, env, name)); value != "" {
		return value
	}
	return s.join(append([]string{s.Home}, fallback...)...)
}

// claudePackages are the folders of the Microsoft Store (MSIX) build of Claude Desktop.
func (s *System) claudePackages(local string) []string {
	return s.probe().glob(s.join(local, "Packages", "Claude_*"))
}

// claudeDesktopWindows is the settings file Claude Desktop reads on Windows. The installer
// build reads %APPDATA%\Claude. The Microsoft Store (MSIX) build has its AppData writes
// redirected into its package folder (LocalCache\Roaming\Claude), and reads a file there when
// there is one, else the one in %APPDATA% (Windows' copy-on-write for packaged apps). So with
// the package installed: its own file when it exists, else the %APPDATA% file when that
// exists, else its own file (where the app would write it).
// Sources: github.com/anthropics/claude-code/issues/26073 and user reports; not verified on a
// machine with the Store build.
func (s *System) claudeDesktopWindows(roaming, local string) string {
	plain := s.join(roaming, "Claude", "claude_desktop_config.json")
	packages := s.claudePackages(local)
	if len(packages) == 0 {
		return plain
	}
	private := s.join(packages[0], "LocalCache", "Roaming", "Claude", "claude_desktop_config.json")
	if s.probe().exists(private) {
		return private
	}
	if s.probe().exists(plain) {
		return plain
	}
	return private
}

// prober answers what is on disk. Tests give a System a fake one to describe a Windows
// machine on another system.
type prober interface {
	exists(path string) bool
	glob(pattern string) []string
}

type diskProbe struct{}

func (diskProbe) exists(path string) bool { return fileExists(path) }
func (diskProbe) glob(pattern string) []string {
	found, _ := filepath.Glob(pattern)
	return found
}

func (s *System) probe() prober {
	if s.prober != nil {
		return s.prober
	}
	return diskProbe{}
}

// Guides is every client Troy knows how to connect, for a `troy` binary at binary, with the
// files where this process's environment puts them.
func (s *System) Guides(binary string) []Guide {
	return s.guides(binary, s.Env)
}

func (s *System) guides(binary string, env map[string]string) []Guide {
	escaped := escapeJSON(binary)
	entry := "{\"command\": \"" + escaped + "\", \"args\": [\"mcp\"]}"
	vscodeEntry := "{\"name\":\"troy\",\"type\":\"stdio\",\"command\":\"" + escaped + "\",\"args\":[\"mcp\"]}"
	snippet := func(key, entry string) string {
		return "{\n  \"" + key + "\": {\n    \"troy\": " + entry + "\n  }\n}"
	}
	shell := func(argv []string) string {
		line, _ := shellLine(s.OS, argv)
		return line
	}

	claudeCode := []string{"claude", "mcp", "add", "--transport", "stdio", "--scope", "user", ServerName, "--", binary, "mcp"}
	codex := []string{"codex", "mcp", "add", ServerName, "--", binary, "mcp"}
	vscode := []string{"code", "--add-mcp", vscodeEntry}
	gemini := []string{"gemini", "mcp", "add", "--scope", "user", ServerName, binary, "mcp"}
	files := s.Files(env)
	codexConfig := s.join(files.CodexHome, "config.toml")

	vscodeGuide := Guide{
		ID: "vscode", Name: "VS Code", Method: Method{Kind: ByCommand, Argv: vscode},
		StatusFile: files.VSCode, StatusKey: "servers", AppPaths: files.VSCodeApp, Manual: shell(vscode),
	}
	if s.OS == "windows" {
		// `code` is a batch file on Windows, and a JSON argument full of double quotes cannot be
		// handed to a batch file safely; the profile's mcp.json is a documented file, so it is
		// edited directly (code.visualstudio.com/docs/agents/reference/mcp-configuration).
		vscodeGuide.Method = Method{Kind: ByJSONFile, Path: files.VSCode, Key: "servers", EntryType: "stdio"}
		vscodeGuide.Manual = snippet("servers", "{\"type\": \"stdio\", \"command\": \""+escaped+"\", \"args\": [\"mcp\"]}")
	}

	return []Guide{
		{
			ID: "claude-code", Name: "Claude Code", Method: Method{Kind: ByCommand, Argv: claudeCode},
			RemoveArgv: []string{"claude", "mcp", "remove", ServerName, "--scope", "user"},
			StatusFile: files.ClaudeState, StatusKey: "mcpServers", Manual: shell(claudeCode),
			FollowUp: ClaudeCodeFollowUp,
			Hooks: &HooksPlace{
				File: files.ClaudeSettings, Note: "Claude Code runs it when a session starts.", Exec: s.OS == "windows",
				Trail: true, TrailNote: "Claude Code runs them when a session ends and before it compacts the conversation.",
			},
		},
		{
			ID: "codex", Name: "Codex", Method: Method{Kind: ByCommand, Argv: codex},
			RemoveArgv: []string{"codex", "mcp", "remove", ServerName},
			StatusFile: codexConfig, Manual: shell(codex),
			Hooks: &HooksPlace{
				File: s.join(files.CodexHome, "hooks.json"), InlineFile: codexConfig,
				Note: "Codex runs it only after you have reviewed and trusted it: /hooks in the CLI, Review hooks in the app.",
				// No session trail for Codex. The trail finds its session by the client process
				// (usage.HostProcess), and in Codex that does not hold: a Codex hook and the
				// server of the same thread were not seen to share one, and one long-lived
				// app-server process starts the servers of many threads, so a match could mark a
				// task of another thread that is still at work. Disconnecting still takes out
				// trail hooks an earlier connect wrote (removeHooks looks for them anyway).
			},
		},
		{
			ID: "claude-desktop", Name: "Claude Desktop", Method: Method{Kind: ByJSONFile, Path: files.ClaudeDesktop, Key: "mcpServers"},
			StatusFile: files.ClaudeDesktop, StatusKey: "mcpServers", AppPaths: files.ClaudeApp, Manual: snippet("mcpServers", entry),
		},
		{
			ID: "cursor", Name: "Cursor", Method: Method{Kind: ByJSONFile, Path: files.Cursor, Key: "mcpServers"},
			StatusFile: files.Cursor, StatusKey: "mcpServers", AppPaths: files.CursorApp, Manual: snippet("mcpServers", entry),
		},
		vscodeGuide,
		{
			ID: "gemini", Name: "Gemini CLI", Method: Method{Kind: ByCommand, Argv: gemini},
			RemoveArgv: []string{"gemini", "mcp", "remove", "--scope", "user", ServerName},
			StatusFile: files.Gemini, StatusKey: "mcpServers", Manual: shell(gemini),
		},
	}
}

// escapeJSON escapes a string for use inside a JSON string literal, as the Swift `escape` does.
func escapeJSON(text string) string {
	return strings.ReplaceAll(strings.ReplaceAll(text, `\`, `\\`), `"`, `\"`)
}

// settled is the guide with its files where the client's own command will look for them.
// Only a guide that points where this process would look is re-aimed; one that was built to
// point elsewhere keeps its files. process is this process's environment, shell gives the one
// the client's command sees (the login shell's, on macOS and Linux); it is asked only for a
// guide that has hooks and points where this process would look, as in the Swift version.
func (s *System) settled(guide Guide, process map[string]string, shell func() map[string]string) Guide {
	place := guide.Hooks
	if place == nil {
		return guide
	}
	files := func(env map[string]string) (status, hooks, inline string, ok bool) {
		f := s.Files(env)
		switch guide.ID {
		case "claude-code":
			return f.ClaudeState, f.ClaudeSettings, "", true
		case "codex":
			config := s.join(f.CodexHome, "config.toml")
			return config, s.join(f.CodexHome, "hooks.json"), config, true
		}
		return "", "", "", false
	}
	status, hooks, _, ok := files(process)
	if !ok || status != guide.StatusFile || hooks != place.File {
		return guide
	}
	status, hooks, inline, _ := files(shell())
	settled := guide
	settled.StatusFile = status
	settled.Hooks = &HooksPlace{File: hooks, InlineFile: inline, Note: place.Note, Exec: place.Exec, Trail: place.Trail, TrailNote: place.TrailNote}
	return settled
}
