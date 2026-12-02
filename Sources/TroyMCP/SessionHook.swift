import Foundation

/// Troy's session-start hook inside a client's hooks file: finding it, adding it and taking it out.
///
/// Claude Code (`~/.claude/settings.json`) and Codex (`hooks.json`) keep hooks in the same shape:
/// `hooks.SessionStart` is a list of groups, each `{ "hooks": [ { "type": "command", … } ] }`.
/// The file belongs to the person and to other tools, so nothing in it is rewritten:
///
/// - A group is added at the end of the list, where it moves no other hook. Codex keeps the
///   person's trust per place in the list, so a hook that moved has to be reviewed again.
/// - Only a group that is exactly what Troy writes is ever changed or removed. A hook the person
///   arranged themselves (a matcher, another database, more hooks in the group) counts as there
///   and is left as it is.
/// - The text is edited in place (`JSONLayout`), and the result is parsed again and compared with
///   what was meant before anything is written.
enum SessionHook {
    /// Seconds. Without it Codex waits ten minutes for a hook that hangs.
    static let timeout = 10

    /// The command that prints the state: the binary, the database when one was named, `context --quiet`.
    static func command(binary: String, database: String? = nil) -> String {
        // Each path is quoted for the shell (it may contain spaces). The database is absolute,
        // because the hook runs in whatever folder a session starts in.
        let selection = database.map { " --db " + MCPClients.quote(MCPClients.absolute($0)) } ?? ""
        return MCPClients.quote(binary) + selection + " context --quiet"
    }

    /// One group holding the hook, as JSON on one line.
    static func group(command: String) -> String {
        "{ \"hooks\": [ { \"type\": \"command\", \"command\": \(JSON.string(command).text), \"timeout\": \(timeout) } ] }"
    }

    /// A hooks file that holds nothing else.
    static func document(command: String) -> String {
        """
        {
          "hooks": {
            "SessionStart": [
              \(group(command: command))
            ]
          }
        }
        """
    }

    // MARK: Whose hook is it

    /// The words of a command line as a shell splits them: enough for the quoting `MCPClients.quote` writes.
    static func words(_ command: String) -> [String] {
        var words: [String] = []
        var word = ""
        var started = false
        var quote: Character?
        var escaped = false
        for character in command {
            if escaped {
                word.append(character)
                escaped = false
            } else if let open = quote {
                if character == open { quote = nil } else { word.append(character) }
            } else if character == "\\" {
                escaped = true
                started = true
            } else if character == "'" || character == "\"" {
                quote = character
                started = true
            } else if character.isWhitespace {
                if started { words.append(word) }
                word = ""
                started = false
            } else {
                word.append(character)
                started = true
            }
        }
        if started { words.append(word) }
        return words
    }

    /// Whether a command runs some `troy` binary with `context --quiet`, however it is wrapped:
    /// behind `exec` or `env NAME=value`, inside `sh -c '…'`, after `&&`. Broad on purpose. A
    /// hook taken for the person's own is only ever left alone, while one that is missed gets a
    /// second, unconditional hook next to it.
    static func runsTroy(_ command: String) -> Bool {
        let pieces = command.split(whereSeparator: { $0.isWhitespace || "'\"`;&|()<>".contains($0) }).map(String.init)
        for (index, piece) in pieces.enumerated() where isTroy(piece) {
            let rest = pieces[(index + 1)...]
            if zip(rest, rest.dropFirst()).contains(where: { $0 == "context" && $1 == "--quiet" }) { return true }
        }
        return false
    }

    /// Whether a path names a `troy` binary: the file is called `troy`, or `troy-1.2` and the
    /// like, which is what a link called `troy` resolves to where versions are kept side by side.
    static func isTroy(_ path: String) -> Bool {
        let name = (path as NSString).lastPathComponent
        return name == "troy" || ["troy-", "troy.", "troy_"].contains { name.hasPrefix($0) }
    }

    enum Kind: Equatable {
        /// Exactly what Troy writes, for some `troy` binary: Troy's to update and to remove.
        case standard(command: String)
        /// Runs Troy's `context --quiet` in an arrangement of the person's own. There, and not Troy's to touch.
        case custom
        case other
    }

    static func kind(ofGroup group: Any) -> Kind {
        guard let table = group as? [String: Any], let hooks = table["hooks"] as? [Any] else { return .other }
        let commands = hooks.compactMap { ($0 as? [String: Any])?["command"] as? String }
        guard commands.contains(where: runsTroy) else { return .other }
        // Troy's own is what `group(command:)` writes for some binary, and nothing that differs
        // from it: another time limit or another way of writing the path is the person's choice.
        guard table.count == 1, hooks.count == 1, let hook = hooks[0] as? [String: Any],
              Set(hook.keys) == ["type", "command", "timeout"], hook["type"] as? String == "command",
              let command = hook["command"] as? String,
              let limit = hook["timeout"] as? NSNumber, limit.doubleValue == Double(timeout) else { return .custom }
        // Troy only ever writes the binary's full path. A path that depends on the folder the
        // session starts in (`./tools/troy`) picks a binary per project, which is a choice.
        let parts = words(command)
        guard parts.count == 3, parts[0].hasPrefix("/"), isTroy(parts[0]), command == self.command(binary: parts[0]) else {
            return .custom
        }
        return .standard(command: command)
    }

    private static func isStandard(_ kind: Kind) -> Bool {
        if case .standard = kind { return true }
        return false
    }

    // MARK: Reading the file

    /// The file as a table, and the groups of `hooks.SessionStart` (nil when there is no such list).
    private static func structure(of text: String, shown: String) throws -> (root: [String: Any], groups: [Any]?) {
        guard let data = text.data(using: .utf8), let root = try? JSONSerialization.jsonObject(with: data) as? [String: Any] else {
            throw MCPClients.Failure("\(shown) is not plain JSON, so Troy will not edit it.")
        }
        guard let hooks = root["hooks"] else { return (root, nil) }
        guard let table = hooks as? [String: Any] else {
            throw MCPClients.Failure("\"hooks\" in \(shown) is not a table of events, so Troy will not edit it.")
        }
        guard let start = table["SessionStart"] else { return (root, nil) }
        guard let groups = start as? [Any] else {
            throw MCPClients.Failure("\"hooks.SessionStart\" in \(shown) is not a list, so Troy will not edit it.")
        }
        return (root, groups)
    }

    private static func unreadable(_ shown: String) -> MCPClients.Failure {
        MCPClients.Failure("\(shown) could not be read part by part, or writes a key twice, so Troy left it as it is.")
    }

    /// Where `hooks` and `hooks.SessionStart` are in the text. Nil when the text cannot be read
    /// that way, which includes a key written twice anywhere in it: parsers do not agree on
    /// which one counts, so the client could read another hook than the one edited here.
    private static func places(in layout: JSONLayout) -> (top: JSONLayout.ObjectSpan, hooks: JSONLayout.ObjectSpan?, list: JSONLayout.ArraySpan?)? {
        guard !layout.repeatsAKey, let top = layout.object(at: layout.root) else { return nil }
        guard let hooksRange = top.value("hooks") else { return (top, nil, nil) }
        guard let hooks = layout.object(at: hooksRange.lowerBound) else { return nil }
        guard let listRange = hooks.value("SessionStart") else { return (top, hooks, nil) }
        guard let list = layout.array(at: listRange.lowerBound) else { return nil }
        return (top, hooks, list)
    }

    private static func withGroups(_ root: [String: Any], _ groups: [Any]) -> [String: Any] {
        var root = root
        var hooks = root["hooks"] as? [String: Any] ?? [:]
        hooks["SessionStart"] = groups
        root["hooks"] = hooks
        return root
    }

    /// The edit is only kept when the text now says exactly what was meant: every other value as
    /// it was, in a file with keys the layout may have read differently than the parser does.
    private static func check(_ text: String, says wanted: [String: Any], shown: String) throws {
        guard let data = text.data(using: .utf8), let parsed = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
              NSDictionary(dictionary: parsed).isEqual(to: wanted) else {
            throw MCPClients.Failure("\(shown) could not be edited without changing something else in it, so Troy left it as it is.")
        }
    }

    // MARK: Adding

    enum Added: Equatable {
        /// The hook was put at the end of the list; the new text.
        case added(String)
        /// Troy's own hook pointed at another binary and was changed where it stood; the new text.
        case updated(String, was: String)
        /// Already there, exactly.
        case present
        /// A hook of the person's own runs it; nothing was changed.
        case custom
    }

    /// The file's text with the hook in it. `text` is nil or blank for a file that is yet to be written.
    static func adding(command: String, to text: String?, shown: String) throws -> Added {
        guard let text, !text.allSatisfy(\.isWhitespace) else { return .added(document(command: command) + "\n") }
        let (root, groups) = try structure(of: text, shown: shown)
        let layout = JSONLayout(text)
        guard let places = places(in: layout) else { throw unreadable(shown) }
        let kinds = (groups ?? []).map(kind(ofGroup:))
        if kinds.contains(.standard(command: command)) { return .present }

        if let groups, let position = kinds.firstIndex(where: isStandard), case .standard(let old) = kinds[position] {
            // The binary moved. The command changes where it stands, so no hook changes its place.
            guard let list = places.list, list.elements.count == groups.count,
                  let group = layout.object(at: list.elements[position].lowerBound),
                  let inner = group.value("hooks").flatMap({ layout.array(at: $0.lowerBound) }), inner.elements.count == 1,
                  let value = layout.object(at: inner.elements[0].lowerBound)?.value("command")
            else { throw unreadable(shown) }
            let new = layout.replacing(value, with: JSON.string(command).text)
            // What was meant: the same group, its one hook with the new command.
            var hook = ((groups[position] as? [String: Any])?["hooks"] as? [Any])?.first as? [String: Any] ?? [:]
            hook["command"] = command
            var changed = groups
            changed[position] = ["hooks": [hook]]
            try check(new, says: withGroups(root, changed), shown: shown)
            return .updated(new, was: old)
        }
        if kinds.contains(.custom) { return .custom }

        let entry = group(command: command)
        let new: String
        if let list = places.list {
            new = layout.appending(element: entry, to: list)
        } else if let hooks = places.hooks {
            new = layout.appending(member: "SessionStart", value: "[ \(entry) ]", to: hooks)
        } else {
            new = layout.appending(member: "hooks", value: "{ \"SessionStart\": [ \(entry) ] }", to: places.top)
        }
        let added = try JSONSerialization.jsonObject(with: Data(entry.utf8))
        try check(new, says: withGroups(root, (groups ?? []) + [added]), shown: shown)
        return .added(new)
    }

    // MARK: Removing

    enum Removed: Equatable {
        /// The new text, how many groups went, and whether a hook of the person's own stayed.
        case removed(String, count: Int, customLeft: Bool)
        case nothing(customLeft: Bool)
    }

    /// The file's text without the groups Troy wrote.
    static func removing(from text: String, shown: String) throws -> Removed {
        let (root, groups) = try structure(of: text, shown: shown)
        guard places(in: JSONLayout(text)) != nil else { throw unreadable(shown) }
        guard let groups else { return .nothing(customLeft: false) }
        let kinds = groups.map(kind(ofGroup:))
        let customLeft = kinds.contains(.custom)
        let positions = kinds.indices.filter { isStandard(kinds[$0]) }
        guard !positions.isEmpty else { return .nothing(customLeft: customLeft) }
        var current = text
        // From the last one, so the places of the ones still to go do not change.
        for position in positions.reversed() {
            let layout = JSONLayout(current)
            guard let list = places(in: layout)?.list, list.elements.indices.contains(position) else { throw unreadable(shown) }
            current = layout.removing(element: position, from: list)
        }
        let kept = groups.indices.filter { !positions.contains($0) }.map { groups[$0] }
        try check(current, says: withGroups(root, kept), shown: shown)
        return .removed(current, count: positions.count, customLeft: customLeft)
    }

    /// Whether the file has a hook that runs Troy's `context --quiet`. Nil when it cannot be read as expected.
    static func isPresent(in text: String) -> Bool? {
        guard let read = try? structure(of: text, shown: "") else { return nil }
        return (read.groups ?? []).contains { kind(ofGroup: $0) != .other }
    }

    // MARK: Codex

    /// Whether a Codex `config.toml` declares hooks itself. Codex loads hooks from there and from
    /// `hooks.json`, and warns at every start when a folder uses both, so Troy does not add the
    /// second form to a setup that uses the first.
    static func declaresHooksInline(_ toml: String) -> Bool {
        // A key may be quoted and have spaces around its dots: `["hooks" . SessionStart]`.
        func plain(_ name: some StringProtocol) -> String { String(name.filter { !$0.isWhitespace && $0 != "\"" && $0 != "'" }) }
        var table = ""  // the table the current line belongs to; empty at the top of the file
        var text: String?  // the mark that ends the multi-line string the current line is in
        for raw in toml.split(whereSeparator: \.isNewline) {
            // What stands in a multi-line string is text, not a table or a key, whatever it looks like.
            if let mark = text {
                if raw.contains(mark) { text = nil }
                continue
            }
            let line = raw.trimmingCharacters(in: .whitespaces)
            if line.isEmpty || line.hasPrefix("#") { continue }
            for mark in ["\"\"\"", "'''"] where line.components(separatedBy: mark).count % 2 == 0 { text = mark }
            if line.hasPrefix("[") {
                table = plain(line.drop(while: { $0 == "[" }).prefix(while: { $0 != "]" }))
                // `[hooks.state…]` is where Codex keeps the person's trust, not a declaration.
                if table.hasPrefix("hooks."), table != "hooks.state", !table.hasPrefix("hooks.state.") { return true }
                continue
            }
            let key = plain(line.prefix(while: { $0 != "=" }))
            if table.isEmpty, key == "hooks" || (key.hasPrefix("hooks.") && key != "hooks.state" && !key.hasPrefix("hooks.state.")) { return true }
            if table == "hooks", key != "state", !key.hasPrefix("state.") { return true }
        }
        return false
    }
}
