import Foundation

/// How one AI client is told about the Troy MCP server.
public struct MCPClientGuide: Identifiable, Hashable, Sendable {
    public enum Method: Hashable, Sendable {
        /// The client's own command line tool registers the server. `argv[0]` is the tool's name.
        case command(argv: [String])
        /// The server is an entry in a JSON settings file: `file[key]["troy"]`.
        case jsonFile(path: String, key: String)
    }

    /// Stable identifier: "claude-code", "codex", "claude-desktop", "cursor", "vscode", "gemini".
    public var id: String
    public var name: String
    public var method: Method
    /// Command that removes the registration, when the client has one.
    public var removeArgv: [String]?
    /// The file that shows whether the server is registered. Tilde is not expanded.
    public var statusFile: String
    /// The JSON key holding the servers in `statusFile`; `nil` for Codex's TOML file.
    public var statusKey: String?
    /// The application bundle that shows the client is installed, when it is an app.
    public var appPath: String?
    /// What to run or paste when connecting by hand.
    public var manual: String
    /// What the person still has to do themselves after the server is registered, when the
    /// client needs it before agents can use Troy unasked. Troy never changes these settings.
    public var followUp: String?
    /// Where the client keeps its hooks, when connecting also adds Troy's session-start hook.
    public var hooks: HooksPlace?
}

/// The file a client reads its hooks from, in the shape `hooks.SessionStart` (see `SessionHook`).
public struct HooksPlace: Hashable, Sendable {
    /// The hooks file. Tilde is not expanded.
    public var file: String
    /// A settings file of the same client that can declare hooks too. When it does, Troy adds
    /// nothing: Codex warns at every start about a folder that declares hooks in both.
    public var inlineFile: String?
    /// What the client does with a hook that is in the file, as a sentence.
    public var note: String
}

/// Registering Troy with the AI clients installed on this Mac: the server, and for a client
/// that has hooks the session-start hook.
///
/// Nothing here runs on its own. The app calls `connect` when the person clicks Connect,
/// and `troy connect <client>` calls it from the command line.
public enum MCPClients {
    public static let serverName = "troy"

    public struct Failure: Error, CustomStringConvertible, Sendable {
        public var description: String
        public init(_ description: String) { self.description = description }
    }

    /// Every client Troy knows how to connect, for a `troy` binary at `binary`.
    public static func guides(binary: String) -> [MCPClientGuide] {
        guides(binary: binary, environment: ProcessInfo.processInfo.environment)
    }

    static func guides(binary: String, environment: [String: String]) -> [MCPClientGuide] {
        let entry = "{\"command\": \"\(escape(binary))\", \"args\": [\"mcp\"]}"
        let vscodeEntry = "{\"name\":\"troy\",\"type\":\"stdio\",\"command\":\"\(escape(binary))\",\"args\":[\"mcp\"]}"
        func snippet(_ key: String) -> String { "{\n  \"\(key)\": {\n    \"troy\": \(entry)\n  }\n}" }
        func shell(_ argv: [String]) -> String { argv.map(quote).joined(separator: " ") }

        let claudeCode = ["claude", "mcp", "add", "--transport", "stdio", "--scope", "user", serverName, "--", binary, "mcp"]
        let codex = ["codex", "mcp", "add", serverName, "--", binary, "mcp"]
        let vscode = ["code", "--add-mcp", vscodeEntry]
        let gemini = ["gemini", "mcp", "add", "--scope", "user", serverName, binary, "mcp"]
        let claudeDesktopFile = "~/Library/Application Support/Claude/claude_desktop_config.json"
        let cursorFile = "~/.cursor/mcp.json"
        let codexFolder = codexHome(environment)
        let claude = claudeFiles(environment)

        return [
            MCPClientGuide(
                id: "claude-code", name: "Claude Code", method: .command(argv: claudeCode),
                removeArgv: ["claude", "mcp", "remove", serverName, "--scope", "user"],
                statusFile: claude.state, statusKey: "mcpServers", appPath: nil, manual: shell(claudeCode),
                followUp: claudeCodeFollowUp,
                hooks: HooksPlace(file: claude.settings, inlineFile: nil, note: "Claude Code runs it when a session starts.")),
            MCPClientGuide(
                id: "codex", name: "Codex", method: .command(argv: codex),
                removeArgv: ["codex", "mcp", "remove", serverName],
                statusFile: "\(codexFolder)/config.toml", statusKey: nil, appPath: nil, manual: shell(codex),
                hooks: HooksPlace(
                    file: "\(codexFolder)/hooks.json", inlineFile: "\(codexFolder)/config.toml",
                    note: "Codex runs it only after you have reviewed and trusted it: /hooks in the CLI, Review hooks in the app.")),
            MCPClientGuide(
                id: "claude-desktop", name: "Claude Desktop", method: .jsonFile(path: claudeDesktopFile, key: "mcpServers"),
                removeArgv: nil, statusFile: claudeDesktopFile, statusKey: "mcpServers",
                appPath: "/Applications/Claude.app", manual: snippet("mcpServers")),
            MCPClientGuide(
                id: "cursor", name: "Cursor", method: .jsonFile(path: cursorFile, key: "mcpServers"),
                removeArgv: nil, statusFile: cursorFile, statusKey: "mcpServers",
                appPath: "/Applications/Cursor.app", manual: snippet("mcpServers")),
            MCPClientGuide(
                id: "vscode", name: "VS Code", method: .command(argv: vscode), removeArgv: nil,
                statusFile: "~/Library/Application Support/Code/User/mcp.json", statusKey: "servers",
                appPath: "/Applications/Visual Studio Code.app", manual: shell(vscode)),
            MCPClientGuide(
                id: "gemini", name: "Gemini CLI", method: .command(argv: gemini),
                removeArgv: ["gemini", "mcp", "remove", "--scope", "user", serverName],
                statusFile: "~/.gemini/settings.json", statusKey: "mcpServers", appPath: nil, manual: shell(gemini)),
        ]
    }

    /// Claude Code asks before each call of a tool that no rule allows, and a session nobody
    /// watches (`claude -p`, a delegated worker) is refused instead: measured on 2026-11-24, when
    /// the one session that tried `troy_context` got "you haven't granted it yet". Permissions
    /// are the person's to give, so `connect` says how and changes no permission.
    public static let claudeCodeFollowUp = """
    One more step, yours to take: allow Troy's tools in ~/.claude/settings.json.
    Until then Claude Code asks before every call, and sessions nobody watches (claude -p, delegated workers) are refused.
        "permissions": { "allow": ["mcp__troy"] }
    """

    /// A folder named in the environment, without a slash at its end. Nil when the variable is not set.
    private static func folder(_ name: String, in environment: [String: String]) -> String? {
        guard let custom = environment[name]?.trimmingCharacters(in: .whitespaces), !custom.isEmpty else { return nil }
        return custom.count > 1 && custom.hasSuffix("/") ? String(custom.dropLast()) : custom
    }

    /// Codex keeps its settings in `$CODEX_HOME`, by default `~/.codex`.
    static func codexHome(_ environment: [String: String] = ProcessInfo.processInfo.environment) -> String {
        folder("CODEX_HOME", in: environment) ?? "~/.codex"
    }

    /// Claude Code keeps its settings, and the file its servers are registered in, in
    /// `$CLAUDE_CONFIG_DIR` when that is set: a second profile has its own of both, and connecting
    /// one must not put a hook into the other, or take one out of it.
    static func claudeFiles(_ environment: [String: String] = ProcessInfo.processInfo.environment) -> (settings: String, state: String) {
        guard let custom = folder("CLAUDE_CONFIG_DIR", in: environment) else { return ("~/.claude/settings.json", "~/.claude.json") }
        return ("\(custom)/settings.json", "\(custom)/.claude.json")
    }

    /// The `troy` binary other programs should start: the one inside the app bundle when this
    /// code runs in the app, otherwise the running executable itself.
    public static func defaultBinary() -> String {
        let helper = Bundle.main.bundleURL.appendingPathComponent("Contents/Helpers/troy").path
        if FileManager.default.isExecutableFile(atPath: helper) { return helper }
        let executable = URL(fileURLWithPath: CommandLine.arguments.first ?? "troy").standardizedFileURL
        if executable.lastPathComponent == "troy", FileManager.default.isExecutableFile(atPath: executable.path) {
            return executable.resolvingSymlinksInPath().path
        }
        return locate("troy") ?? "troy"
    }

    /// The absolute path of a command line tool. Looks in the usual install folders first,
    /// then asks the person's login shell, because apps started from Finder get a short PATH.
    public static func locate(_ tool: String) -> String? {
        guard !tool.isEmpty, !tool.contains("/") else {
            return FileManager.default.isExecutableFile(atPath: tool) ? tool : nil
        }
        let home = NSHomeDirectory()
        let folders = (ProcessInfo.processInfo.environment["PATH"] ?? "").split(separator: ":").map(String.init) + [
            "\(home)/.local/bin", "\(home)/.claude/local", "/opt/homebrew/bin", "/usr/local/bin",
            "\(home)/.bun/bin", "\(home)/.volta/bin", "\(home)/.npm-global/bin", "/usr/bin", "/bin",
        ]
        for folder in folders {
            let candidate = "\(folder)/\(tool)"
            if FileManager.default.isExecutableFile(atPath: candidate) { return candidate }
        }
        guard let found = try? loginShell("command -v \(quote(tool))"), found.status == 0 else { return nil }
        let line = found.output.split(whereSeparator: \.isNewline).last.map(String.init) ?? ""
        return line.hasPrefix("/") && FileManager.default.isExecutableFile(atPath: line) ? line : nil
    }

    /// Whether the client appears to be installed on this Mac.
    public static func isInstalled(_ guide: MCPClientGuide) -> Bool {
        let files = FileManager.default
        if let appPath = guide.appPath, files.fileExists(atPath: appPath) { return true }
        if case .command(let argv) = guide.method, let tool = argv.first, locate(tool) != nil { return true }
        let folder = (expand(guide.statusFile) as NSString).deletingLastPathComponent
        // A settings folder directly under the home folder (~/.codex, ~/.cursor) means the client ran here.
        return folder != NSHomeDirectory() && files.fileExists(atPath: folder)
    }

    /// Whether the client already has a server named "troy". `nil` when the file cannot be read as expected.
    public static func isConnected(_ guide: MCPClientGuide) -> Bool? {
        let path = expand(guide.statusFile)
        guard let data = FileManager.default.contents(atPath: path) else {
            // No file: not connected. A file that is there and cannot be read: not known.
            return FileManager.default.fileExists(atPath: path) ? nil : false
        }
        guard let key = guide.statusKey else {
            let text = String(decoding: data, as: UTF8.self)
            return text.split(whereSeparator: \.isNewline).contains(where: isServerHeader)
        }
        guard let root = try? JSONSerialization.jsonObject(with: data) as? [String: Any] else {
            // Settings files with comments are not strict JSON; do not guess.
            return nil
        }
        return (root[key] as? [String: Any])?[serverName] != nil
    }

    /// Whether a line of a TOML file opens the server's own table. The name may be quoted.
    private static func isServerHeader(_ line: some StringProtocol) -> Bool {
        String(line.filter { !$0.isWhitespace && $0 != "\"" && $0 != "'" }) == "[mcp_servers.\(serverName)]"
    }

    /// The command the client has registered under the server's name. Nil when it cannot be told.
    static func registeredCommand(_ guide: MCPClientGuide) -> String? {
        guard let data = FileManager.default.contents(atPath: expand(guide.statusFile)) else { return nil }
        if let key = guide.statusKey {
            let root = try? JSONSerialization.jsonObject(with: data) as? [String: Any]
            return ((root?[key] as? [String: Any])?[serverName] as? [String: Any])?["command"] as? String
        }
        var inside = false
        for raw in String(decoding: data, as: UTF8.self).split(whereSeparator: \.isNewline) {
            let line = raw.trimmingCharacters(in: .whitespaces)
            if line.hasPrefix("[") {
                inside = isServerHeader(line)
            } else if inside, line.hasPrefix("command"), let equals = line.firstIndex(of: "=") {
                // A TOML basic string reads as a JSON string for every path a binary can have.
                let value = line[line.index(after: equals)...].trimmingCharacters(in: .whitespaces)
                return (try? JSONSerialization.jsonObject(with: Data("[\(value)]".utf8)) as? [String])?.first
            }
        }
        return nil
    }

    /// The process environment, with the folders a client may be pointed at taken from the login
    /// shell where this process does not have them. An app started from Finder does not see what
    /// a shell profile exports, while the client's own command, which runs through that shell,
    /// does: without this the server would be registered in one profile and the hook written
    /// into another.
    static let clientEnvironment: [String: String] = {
        var environment = ProcessInfo.processInfo.environment
        let names = ["CLAUDE_CONFIG_DIR", "CODEX_HOME"].filter { (environment[$0] ?? "").isEmpty }
        guard !names.isEmpty else { return environment }
        let script = names.map { "printf 'TROYENV \($0)=%s\\n' \"${\($0)-}\"" }.joined(separator: "; ")
        guard let result = try? loginShell(script), result.status == 0 else { return environment }
        for line in result.output.split(whereSeparator: \.isNewline) where line.hasPrefix("TROYENV ") {
            let pair = line.dropFirst("TROYENV ".count)
            guard let equals = pair.firstIndex(of: "=") else { continue }
            let value = String(pair[pair.index(after: equals)...])
            if !value.isEmpty { environment[String(pair[..<equals])] = value }
        }
        return environment
    }()

    /// The guide with its files where the client's own command will look for them (see
    /// `clientEnvironment`). Only a guide that points where this process would look is re-aimed;
    /// one that was built to point elsewhere keeps its files.
    static func settled(
        _ guide: MCPClientGuide, process: [String: String] = ProcessInfo.processInfo.environment,
        shell: @autoclosure () -> [String: String] = clientEnvironment
    ) -> MCPClientGuide {
        guard let place = guide.hooks else { return guide }
        func files(_ environment: [String: String]) -> (status: String, hooks: String, inline: String?)? {
            switch guide.id {
            case "claude-code":
                let claude = claudeFiles(environment)
                return (claude.state, claude.settings, nil)
            case "codex":
                let home = codexHome(environment)
                return ("\(home)/config.toml", "\(home)/hooks.json", "\(home)/config.toml")
            default:
                return nil
            }
        }
        guard let here = files(process), here.status == guide.statusFile, here.hooks == place.file, let there = files(shell()) else {
            return guide
        }
        var settled = guide
        settled.statusFile = there.status
        settled.hooks = HooksPlace(file: there.hooks, inlineFile: there.inline, note: place.note)
        return settled
    }

    /// Registers the server and returns a one-line description of what was done.
    /// A JSON file is rewritten with the entry merged in; the previous file is kept next to it
    /// with the extension `troy-backup`.
    @discardableResult
    public static func connect(_ guide: MCPClientGuide, binary: String) throws -> String {
        let guide = settled(guide)
        switch guide.method {
        case .command(let argv):
            var text = "\(guide.name): registered the server \"\(serverName)\"."
            do {
                try run(argv)
            } catch {
                // Claude Code refuses a name it already has. The server being there must not keep
                // the hook from being added, or repaired, by running the same command again.
                guard guide.hooks != nil, isConnected(guide) == true else { throw error }
                // Registered for a binary that is somewhere else now: the hook would be repaired
                // and the server would still start the old one.
                if let registered = registeredCommand(guide), registered != binary {
                    throw Failure("\(guide.name) already has a server named \"\(serverName)\" that runs \(registered), not \(binary). Remove it and connect again: troy connect \(guide.id) --remove")
                }
                text = "\(guide.name): the server \"\(serverName)\" is already registered."
            }
            return text + hookAdded(guide, binary: binary)
        case .jsonFile(let path, let key):
            try edit(file: expand(path), shown: path, guide: guide) { root in
                var servers: [String: Any] = [:]
                if let existing = root[key] {
                    // A list, or anything else that is not a name-to-server table, is a format Troy does not know.
                    guard let table = existing as? [String: Any] else {
                        throw Failure("\"\(key)\" in \(path) is not a table of servers, so Troy will not rewrite it. Add this entry by hand:\n\(guide.manual)")
                    }
                    servers = table
                }
                // Keep whatever else the entry already carries (an env with TROY_DB, for example).
                var entry = servers[serverName] as? [String: Any] ?? [:]
                entry["command"] = binary
                entry["args"] = ["mcp"]
                servers[serverName] = entry
                root[key] = servers
            }
            return "\(guide.name): added \"\(serverName)\" to \(path). Restart \(guide.name) to load it."
        }
    }

    /// Removes the registration and returns a one-line description of what was done.
    @discardableResult
    public static func disconnect(_ guide: MCPClientGuide) throws -> String {
        let guide = settled(guide)
        if let argv = guide.removeArgv {
            do {
                try run(argv)
            } catch {
                // The server is gone already, as after a removal that stopped half way: the hook
                // still has to go, and only when there is nothing to remove at all is that an error.
                guard let place = guide.hooks, isConnected(guide) == false, (try? removeHook(place))?.removed == true else { throw error }
                return "\(guide.name): the server \"\(serverName)\" was not registered. Removed the session-start hook from \(place.file)."
            }
            return "\(guide.name): removed the server \"\(serverName)\"." + hookRemoved(guide)
        }
        guard let key = guide.statusKey else {
            throw Failure("Remove the [mcp_servers.\(serverName)] section from \(guide.statusFile) by hand.")
        }
        let missing = Failure("\(guide.name) has no server named \"\(serverName)\" in \(guide.statusFile).")
        guard FileManager.default.fileExists(atPath: expand(guide.statusFile)) else { throw missing }
        try edit(file: expand(guide.statusFile), shown: guide.statusFile, guide: guide) { root in
            guard var servers = root[key] as? [String: Any], servers[serverName] != nil else { throw missing }
            servers[serverName] = nil
            root[key] = servers
        }
        return "\(guide.name): removed \"\(serverName)\" from \(guide.statusFile)."
    }

    // MARK: The session-start hook

    /// An agent told to read the project's state still decides when, and whether: measured on
    /// 2026-12-01, a Codex session asked a plain question never did, and a team lead did after it
    /// had delegated. The hook puts the state there before the first turn, so connecting a client
    /// that has hooks adds it. For Codex nothing runs before the person has reviewed and trusted
    /// the hook; `HooksPlace.note` says so.
    public enum HookChange: Equatable, Sendable {
        case added
        /// Troy's own hook pointed at another binary and now points at this one.
        case updated
        case alreadyThere
        /// A hook of the person's own already runs Troy; it was left as it is.
        case custom
    }

    /// Adds the hook to the file, changing nothing else in it.
    @discardableResult
    static func addHook(_ place: HooksPlace, binary: String) throws -> HookChange {
        if let inline = place.inlineFile, let settings = FileManager.default.contents(atPath: expand(inline)),
           SessionHook.declaresHooksInline(String(decoding: settings, as: UTF8.self)) {
            throw Failure("\(inline) declares hooks itself, and a second place for them makes the client warn at every start. Add Troy's hook there by hand: `troy guide --hook` prints the command.")
        }
        // A hook runs in whatever folder a session starts in, so only a full path names one binary.
        guard binary.hasPrefix("/") else {
            throw Failure("the troy binary's full path is not known (got \"\(binary)\"), and a hook needs it.")
        }
        let command = SessionHook.command(binary: binary)
        let (file, before, text) = try hooksFile(place)
        let new: String
        let change: HookChange
        switch try SessionHook.adding(command: command, to: text, shown: place.file) {
        case .present: return .alreadyThere
        case .custom: return .custom
        case .added(let edited): (new, change) = (edited, .added)
        case .updated(let edited, _): (new, change) = (edited, .updated)
        }
        try FileManager.default.createDirectory(atPath: (file as NSString).deletingLastPathComponent, withIntermediateDirectories: true)
        try replace(file, with: Data(new.utf8), expecting: before, shown: place.file, strict: true)
        return change
    }

    /// Takes the hook Troy wrote out of the file. Returns whether there was one, and whether a
    /// hook of the person's own that runs Troy is still there.
    @discardableResult
    static func removeHook(_ place: HooksPlace) throws -> (removed: Bool, customLeft: Bool) {
        let (file, before, text) = try hooksFile(place)
        guard let text, !text.allSatisfy(\.isWhitespace) else { return (false, false) }
        switch try SessionHook.removing(from: text, shown: place.file) {
        case .nothing(let customLeft): return (false, customLeft)
        case .removed(let edited, _, let customLeft):
            try replace(file, with: Data(edited.utf8), expecting: before, shown: place.file, strict: true)
            return (true, customLeft)
        }
    }

    /// Whether the client's hooks file has a hook that runs Troy. Nil for a client without
    /// hooks, and when the file cannot be read as expected.
    public static func hasHook(_ guide: MCPClientGuide) -> Bool? {
        guard let place = guide.hooks else { return nil }
        guard let (_, _, text) = try? hooksFile(place) else { return nil }
        guard let text, !text.allSatisfy(\.isWhitespace) else { return false }
        return SessionHook.isPresent(in: text)
    }

    /// The hooks file itself rather than a link to it, what it holds now, and that as text.
    private static func hooksFile(_ place: HooksPlace) throws -> (file: String, before: Data?, text: String?) {
        let file = URL(fileURLWithPath: expand(place.file)).resolvingSymlinksInPath().path
        let before = FileManager.default.contents(atPath: file)
        if before == nil, FileManager.default.fileExists(atPath: file) {
            throw Failure("\(place.file) cannot be read, so Troy will not edit it.")
        }
        guard let before else { return (file, nil, nil) }
        // Every byte has to come back out as it went in, a byte order mark included, because
        // what is written is this text with a few characters added.
        let text = String(decoding: before, as: UTF8.self)
        guard Data(text.utf8) == before else {
            throw Failure("\(place.file) is not text Troy can read, so Troy will not edit it.")
        }
        return (file, before, text)
    }

    /// What connecting did about the hook, as sentences for the reply. The server is registered
    /// by then, so a hook that could not be added is reported and not thrown.
    static func hookAdded(_ guide: MCPClientGuide, binary: String) -> String {
        guard let place = guide.hooks else { return "" }
        do {
            switch try addHook(place, binary: binary) {
            case .added: return " Added the session-start hook to \(place.file). \(place.note)"
            case .updated: return " The session-start hook in \(place.file) now runs this binary. \(place.note)"
            case .alreadyThere: return " The session-start hook is already in \(place.file). \(place.note)"
            case .custom: return " \(place.file) already has a hook of your own that runs Troy; it was left as it is."
            }
        } catch {
            let reason = (error as? Failure)?.description ?? error.localizedDescription
            return " The session-start hook was not added: \(reason)"
        }
    }

    static func hookRemoved(_ guide: MCPClientGuide) -> String {
        guard let place = guide.hooks else { return "" }
        do {
            let result = try removeHook(place)
            var text = result.removed ? " Removed the session-start hook from \(place.file)." : ""
            if result.customLeft { text += " A hook of your own that runs Troy is still in \(place.file)." }
            return text
        } catch {
            let reason = (error as? Failure)?.description ?? error.localizedDescription
            return " The session-start hook is still in \(place.file): \(reason)"
        }
    }

    /// Rewrites a client's JSON settings file with `change` applied, losing nothing else in it.
    /// - The file must be a JSON object; anything else (comments, a list) is refused, not repaired.
    /// - The file that was replaced is kept next to the new one as `<name>.troy-backup`.
    /// - If the client saved the file while Troy was editing it, the client's version stays,
    ///   nothing of Troy's is written and the caller is asked to try again.
    static func edit(
        file path: String, shown: String, guide: MCPClientGuide, _ change: (inout [String: Any]) throws -> Void
    ) throws {
        let files = FileManager.default
        // The file itself rather than a link to it, so settings kept in a dotfiles folder stay linked.
        let file = URL(fileURLWithPath: path).resolvingSymlinksInPath().path
        let before = files.contents(atPath: file)
        if before == nil, files.fileExists(atPath: file) {
            throw Failure("\(shown) cannot be read, so Troy will not rewrite it. Add this entry by hand:\n\(guide.manual)")
        }
        var root: [String: Any] = [:]
        if let before, !before.allSatisfy({ $0 == 0x20 || $0 == 0x0A || $0 == 0x0D || $0 == 0x09 }) {
            guard let parsed = try? JSONSerialization.jsonObject(with: before) as? [String: Any] else {
                throw Failure("\(shown) is not plain JSON, so Troy will not rewrite it. Add this entry by hand:\n\(guide.manual)")
            }
            root = parsed
        }
        try change(&root)
        let data = try JSONSerialization.data(withJSONObject: root, options: [.prettyPrinted, .sortedKeys, .withoutEscapingSlashes])
        try files.createDirectory(atPath: (file as NSString).deletingLastPathComponent, withIntermediateDirectories: true)
        try replace(file, with: data, expecting: before, shown: shown)
    }

    /// Puts `data` in place of `file`, which held `expected` when Troy read it (`nil`: no file).
    ///
    /// Comparing the file and then writing it would leave a moment in which a save by the client
    /// is overwritten. Instead the new file and the old one trade places in a single step of the
    /// file system, and what came out is compared afterwards. When it is not what was read, the
    /// client saved in between, and its version goes back the same way.
    ///
    /// A client cannot be locked out of its own file, so one gap is left: for the instant
    /// between the exchange and the exchange back, Troy's version is what a reader finds, and a
    /// client that reads it then may save on top of it, during the exchanges or after them.
    /// The rule that covers it: once the client has saved in between, a copy of every save of
    /// its that came out of an exchange is kept next to the file, and the error names them.
    ///
    /// `strict` is for a file the person's permissions and other tools' entries live in (a hooks
    /// file): where the two files cannot trade places in one step nothing is written, instead of
    /// falling back to compare-then-rename, and the file's access rules go to the new file or
    /// nothing is written either.
    ///
    /// `exchanged` is called after every exchange (tests use it to play the client).
    static func replace(
        _ file: String, with data: Data, expecting expected: Data?, shown: String, strict: Bool = false, exchanged: () -> Void = {}
    ) throws {
        #if canImport(Darwin)
        let files = FileManager.default
        let changed = Failure("\(shown) changed while Troy was editing it. Nothing was written; try again.")
        let noExchange = Failure("\(shown) is on a volume where two files cannot trade places in one step, so Troy will not edit it: a save by the client at that moment would be lost.")
        func reason(_ code: Int32) -> String { String(cString: strerror(code)) }

        // The spare file is number 0 and the kept saves are 1, 2, …: names of one length, so a
        // folder that took the name of the spare file takes theirs too.
        let tag = UUID().uuidString.prefix(8)
        func side(_ number: Int) -> String { "\(file).troy-\(tag)-\(number)" }
        let spare = side(0)
        guard files.createFile(atPath: spare, contents: data, attributes: [.posixPermissions: 0o600]) else {
            throw Failure("\(shown) could not be written: its folder does not take a new file next to it.")
        }
        var spareIsDisposable = true
        defer { if spareIsDisposable { try? files.removeItem(atPath: spare) } }

        guard let expected else {
            // There was no file. Refuse to replace one that has appeared since.
            if renamex_np(spare, file, UInt32(RENAME_EXCL)) == 0 { return }
            let code = errno
            if code == EEXIST { throw changed }
            guard code == ENOTSUP else { throw Failure("\(shown) could not be written: \(reason(code)).") }
            if strict { throw noExchange }
            return try replaceByRename(file, with: data, expecting: nil, shown: shown)
        }
        if let mode = (try? files.attributesOfItem(atPath: file))?[.posixPermissions] {
            try? files.setAttributes([.posixPermissions: mode], ofItemAtPath: spare)
        }
        // The new file gets the access list of the one it replaces and nothing else: what was
        // set on the file itself would stay behind with the old file, and what the folder hands
        // to new files (the old one may be older than that rule) would let others read it.
        if !copyAccessList(from: file, to: spare), strict {
            throw Failure("\(shown) has access rules that could not be carried over, so Troy will not replace it.")
        }

        var inPlace: Data? = expected  // what the file is believed to hold
        var arriving: Data? = data     // what the spare file holds; the next exchange puts it in place
        var unseen: [Data] = []        // saves by the client that came out of an exchange, oldest first

        /// What the spare file holds when Troy steps back.
        enum Spare { case troysVersion, savedElsewhere, onlyCopy }

        /// A failure that says where the client's saves in `versions` are kept. They are written
        /// only now, so that Troy's version is not in place for longer than the exchanges take.
        func steppedBack(_ text: String, keeping versions: [Data], spare holds: Spare) -> Failure {
            var names: [String] = []
            var missing = false
            for (index, version) in versions.enumerated() {
                let name = side(index + 1)
                if files.createFile(atPath: name, contents: version, attributes: [.posixPermissions: 0o600]) {
                    names.append(name)
                } else {
                    missing = true
                }
            }
            if holds == .onlyCopy || (holds == .savedElsewhere && missing) {
                spareIsDisposable = false
                names.append(spare)
            }
            var message = names.isEmpty ? text : "\(text) What the client saved meanwhile is kept as \(names.joined(separator: ", "))."
            if missing { message += " Not every copy could be written." }
            return Failure(message)
        }

        for round in 0..<6 {
            guard renamex_np(spare, file, UInt32(RENAME_SWAP)) == 0 else {
                let code = errno
                if round > 0 {
                    // The client's newest save is in the spare file and could not go back in place.
                    throw steppedBack(
                        "\(shown) changed while Troy was editing it and could not be restored (\(reason(code))).",
                        keeping: Array(unseen.dropLast()), spare: .onlyCopy)
                }
                if code == ENOENT { throw changed }
                guard code == ENOTSUP else { throw Failure("\(shown) could not be written: \(reason(code)).") }
                if strict { throw noExchange }
                return try replaceByRename(file, with: data, expecting: expected, shown: shown)
            }
            exchanged()
            // The spare file now holds whatever the exchange displaced.
            let displaced = files.contents(atPath: spare)
            if displaced == inPlace {
                if round == 0 {
                    // The file Troy read made way for the new one. It becomes the backup; if it
                    // cannot take that name it stays under its spare name rather than being lost.
                    if rename(spare, file + ".troy-backup") != 0 { spareIsDisposable = false }
                    return
                }
                // What came out is what Troy had put there: its own version in round 1, an earlier
                // save of the client after that. The client's latest save is in place again. The
                // copies stay even so: the client may have read Troy's version in the meantime.
                if round == 1 {
                    throw steppedBack(changed.description, keeping: unseen, spare: .troysVersion)
                }
                throw steppedBack(
                    "\(shown) changed more than once while Troy was editing it, so Troy stepped back. The file may miss something from the client's earlier saves.",
                    keeping: unseen, spare: .savedElsewhere)
            }
            // A save Troy had not seen. It goes back in place with the next exchange.
            unseen.append(displaced ?? Data())
            inPlace = arriving
            arriving = displaced
        }
        throw steppedBack(
            "\(shown) kept changing while Troy was editing it, so Troy stepped back.",
            keeping: Array(unseen.dropLast()), spare: .onlyCopy)
        #else
        try replaceByRename(file, with: data, expecting: expected, shown: shown)
        #endif
    }

    /// Gives `spare` exactly the access list of `file`. False when that could not be done.
    private static func copyAccessList(from file: String, to spare: String) -> Bool {
        #if canImport(Darwin)
        if let list = acl_get_file(file, ACL_TYPE_EXTENDED) {
            defer { acl_free(UnsafeMutableRawPointer(list)) }
            return acl_set_file(spare, ACL_TYPE_EXTENDED, list) == 0
        }
        // No list on the file (ENOENT), or a volume that keeps none: then none on its replacement.
        guard errno == ENOENT else { return errno == ENOTSUP }
        guard let none = acl_init(0) else { return false }
        defer { acl_free(UnsafeMutableRawPointer(none)) }
        return acl_set_file(spare, ACL_TYPE_EXTENDED, none) == 0 || errno == ENOTSUP
        #else
        return true
        #endif
    }

    /// For volumes without an atomic exchange: compare, then rename over the file. A save by the
    /// client in the instant between the two is still lost there.
    static func replaceByRename(_ file: String, with data: Data, expecting expected: Data?, shown: String) throws {
        let files = FileManager.default
        guard files.contents(atPath: file) == expected, expected != nil || !files.fileExists(atPath: file) else {
            throw Failure("\(shown) changed while Troy was editing it. Nothing was written; try again.")
        }
        if let expected {
            try expected.write(to: URL(fileURLWithPath: file + ".troy-backup"), options: .atomic)
        }
        try data.write(to: URL(fileURLWithPath: file), options: .atomic)
    }

    // MARK: Running commands

    private static func run(_ argv: [String]) throws {
        guard let tool = argv.first else { throw Failure("Nothing to run.") }
        guard locate(tool) != nil else {
            throw Failure("The command \"\(tool)\" was not found. Install it, or run this yourself:\n\(argv.map(quote).joined(separator: " "))")
        }
        // Through the login shell, so tools that need the person's PATH (node, for example) start.
        let result = try loginShell(argv.map(quote).joined(separator: " "))
        guard result.status == 0 else {
            let detail = result.output.trimmingCharacters(in: .whitespacesAndNewlines)
            throw Failure("\"\(tool)\" exited with status \(result.status).\(detail.isEmpty ? "" : "\n" + String(detail.suffix(600)))")
        }
    }

    private static func loginShell(_ command: String, timeout: TimeInterval = 30) throws -> (status: Int32, output: String) {
        let process = Process()
        let shell = ProcessInfo.processInfo.environment["SHELL"] ?? "/bin/zsh"
        process.executableURL = URL(fileURLWithPath: FileManager.default.isExecutableFile(atPath: shell) ? shell : "/bin/zsh")
        process.arguments = ["-lic", command]
        process.standardInput = FileHandle.nullDevice
        let pipe = Pipe()
        process.standardOutput = pipe
        process.standardError = pipe
        try process.run()
        let deadline = DispatchTime.now() + timeout
        let finished = DispatchSemaphore(value: 0)
        let collected = OutputBox()
        DispatchQueue.global(qos: .utility).async {
            collected.data = pipe.fileHandleForReading.readDataToEndOfFile()
            finished.signal()
        }
        if finished.wait(timeout: deadline) == .timedOut {
            process.terminate()
            throw Failure("The command did not finish within \(Int(timeout)) seconds.")
        }
        process.waitUntilExit()
        return (process.terminationStatus, String(decoding: collected.data, as: UTF8.self))
    }

    private final class OutputBox: @unchecked Sendable { var data = Data() }

    // MARK: Text helpers

    static func expand(_ path: String) -> String { (path as NSString).expandingTildeInPath }

    /// The path of a file the person named, with the tilde expanded and a relative path taken from the current folder.
    static func absolute(_ path: String) -> String { URL(fileURLWithPath: expand(path)).standardizedFileURL.path }

    /// Single-quotes a word for a POSIX shell.
    static func quote(_ word: String) -> String {
        if !word.isEmpty, word.allSatisfy({ $0.isLetter || $0.isNumber || "-_./=:@".contains($0) }) { return word }
        return "'" + word.replacingOccurrences(of: "'", with: "'\\''") + "'"
    }

    /// Escapes a string for use inside a JSON string literal.
    static func escape(_ text: String) -> String {
        text.replacingOccurrences(of: "\\", with: "\\\\").replacingOccurrences(of: "\"", with: "\\\"")
    }
}
