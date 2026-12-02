import Foundation
import Testing
@testable import TroyMCP

/// The session-start hook in a client's hooks file. The file belongs to the person and to other
/// tools, so these tests are mostly about what must not change.
@Suite struct HookTests {
    let ours = "/Applications/Troy.app/Contents/Helpers/troy context --quiet"

    /// A hooks file as another tool keeps it: several events, one group each, two-space indentation.
    let shared = """
    {
      "hooks": {
        "SessionStart": [
          {
            "hooks": [
              {
                "type": "command",
                "command": ": other-tool; if [ -n \\"${PANE-}\\" ]; then echo \\"[x]\\" ] } ; fi",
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

    """

    func parse(_ text: String) throws -> [String: Any] {
        try #require(try JSONSerialization.jsonObject(with: Data(text.utf8)) as? [String: Any])
    }

    func groups(_ text: String) throws -> [Any] {
        try #require(((try parse(text))["hooks"] as? [String: Any])?["SessionStart"] as? [Any])
    }

    func added(_ result: SessionHook.Added) throws -> String {
        guard case .added(let text) = result else { throw MCPClients.Failure("not added: \(result)") }
        return text
    }

    // MARK: Adding

    @Test func aMissingOrBlankFileGetsTheHookAndNothingElse() throws {
        for start in [nil, "", " \n"] as [String?] {
            let text = try added(try SessionHook.adding(command: ours, to: start, shown: "hooks.json"))
            #expect(text == SessionHook.document(command: ours) + "\n")
            #expect(try groups(text).count == 1)
        }
        #expect(SessionHook.group(command: ours) == "{ \"hooks\": [ { \"type\": \"command\", \"command\": \"\(ours)\", \"timeout\": 10 } ] }")
    }

    /// The hook goes to the end of the list and every other character stays where it was: taking
    /// the added characters out again gives the file back.
    @Test func addingChangesNothingElseInAFileOtherToolsUse() throws {
        let text = try added(try SessionHook.adding(command: ours, to: shared, shown: "hooks.json"))
        let entry = SessionHook.group(command: ours)
        #expect(text.replacingOccurrences(of: ",\n      \(entry)", with: "") == shared)
        let list = try groups(text)
        #expect(list.count == 2)
        // The other tool's hook keeps its place, which is what Codex ties the person's trust to.
        #expect(SessionHook.kind(ofGroup: list[0]) == .other)
        #expect(SessionHook.kind(ofGroup: list[1]) == .standard(command: ours))
        #expect(((try parse(text))["hooks"] as? [String: Any])?["Stop"] != nil)
        // Again: nothing to do.
        #expect(try SessionHook.adding(command: ours, to: text, shown: "hooks.json") == .present)
        #expect(SessionHook.isPresent(in: text) == true)
        #expect(SessionHook.isPresent(in: shared) == false)
    }

    @Test func addingFitsTheLayoutItFinds() throws {
        let entry = SessionHook.group(command: ours)
        // No list, no table, nothing: the missing part is added after what is there.
        #expect(try added(try SessionHook.adding(command: ours, to: "{}", shown: "f")) == "{\"hooks\": { \"SessionStart\": [ \(entry) ] }}")
        let settings = "{\n  \"model\": \"x\",\n  \"permissions\": { \"allow\": [\"a\"] }\n}\n"
        #expect(try added(try SessionHook.adding(command: ours, to: settings, shown: "f"))
            == "{\n  \"model\": \"x\",\n  \"permissions\": { \"allow\": [\"a\"] },\n  \"hooks\": { \"SessionStart\": [ \(entry) ] }\n}\n")
        let otherEvents = "{\n  \"hooks\": {\n    \"Stop\": []\n  }\n}"
        #expect(try added(try SessionHook.adding(command: ours, to: otherEvents, shown: "f"))
            == "{\n  \"hooks\": {\n    \"Stop\": [],\n    \"SessionStart\": [ \(entry) ]\n  }\n}")
        // An empty list in a file with lines, and one in a file without.
        #expect(try added(try SessionHook.adding(command: ours, to: "{\n  \"hooks\": {\n    \"SessionStart\": []\n  }\n}", shown: "f"))
            == "{\n  \"hooks\": {\n    \"SessionStart\": [\n      \(entry)\n    ]\n  }\n}")
        #expect(try added(try SessionHook.adding(command: ours, to: "{\"hooks\":{\"SessionStart\":[]}}", shown: "f"))
            == "{\"hooks\":{\"SessionStart\":[\(entry)]}}")
        // A list on one line.
        #expect(try added(try SessionHook.adding(command: ours, to: "{\"hooks\":{\"SessionStart\":[{\"hooks\":[]}]}}", shown: "f"))
            == "{\"hooks\":{\"SessionStart\":[{\"hooks\":[]}, \(entry)]}}")
        // Tabs, and a byte order mark in front.
        let tabbed = "\u{FEFF}{\n\t\"hooks\": {\n\t\t\"SessionStart\": [\n\t\t\t{ \"hooks\": [] }\n\t\t]\n\t}\n}"
        #expect(try added(try SessionHook.adding(command: ours, to: tabbed, shown: "f"))
            == "\u{FEFF}{\n\t\"hooks\": {\n\t\t\"SessionStart\": [\n\t\t\t{ \"hooks\": [] },\n\t\t\t\(entry)\n\t\t]\n\t}\n}")
    }

    /// A binary that moved is corrected where the hook stands, so no hook changes its place.
    @Test func troysOwnHookFollowsTheBinary() throws {
        let old = "/Users/me/.local/bin/troy context --quiet"
        let text = try added(try SessionHook.adding(command: old, to: shared, shown: "f"))
        let moved = try SessionHook.adding(command: "'/Apps/My Troy.app/Contents/Helpers/troy' context --quiet", to: text, shown: "f")
        guard case .updated(let updated, was: let was) = moved else {
            Issue.record("not updated: \(moved)")
            return
        }
        #expect(was == old)
        #expect(updated == text.replacingOccurrences(of: old, with: "'/Apps/My Troy.app/Contents/Helpers/troy' context --quiet"))
        let list = try groups(updated)
        #expect(list.count == 2)
        #expect(SessionHook.kind(ofGroup: list[1]) == .standard(command: "'/Apps/My Troy.app/Contents/Helpers/troy' context --quiet"))
    }

    /// A hook the person arranged themselves counts as there and is not touched: not by adding,
    /// not by a moved binary, not by removing.
    @Test func aHookOfThePersonsOwnIsLeftAsItIs() throws {
        let own = [
            // Only when a session is resumed.
            "{ \"matcher\": \"resume\", \"hooks\": [ { \"type\": \"command\", \"command\": \"/opt/troy context --quiet\" } ] }",
            // Another database.
            "{ \"hooks\": [ { \"type\": \"command\", \"command\": \"/opt/troy --db /work/team.db context --quiet\" } ] }",
            // Set through the environment.
            "{ \"hooks\": [ { \"type\": \"command\", \"command\": \"env TROY_DB=/work/team.db /opt/troy context --quiet\" } ] }",
            // Next to another hook in one group.
            "{ \"hooks\": [ { \"type\": \"command\", \"command\": \"/opt/troy context --quiet\" }, { \"type\": \"command\", \"command\": \"true\" } ] }",
            // With a setting Troy does not write.
            "{ \"hooks\": [ { \"type\": \"command\", \"command\": \"/opt/troy context --quiet\", \"timeout\": 10, \"statusMessage\": \"Troy\" } ] }",
            // Another time limit than Troy writes, or none (as an older `troy guide --hook` printed it).
            "{ \"hooks\": [ { \"type\": \"command\", \"command\": \"/opt/troy context --quiet\", \"timeout\": 60 } ] }",
            "{ \"hooks\": [ { \"type\": \"command\", \"command\": \"/opt/troy context --quiet\" } ] }",
            // The path written the person's way.
            "{ \"hooks\": [ { \"type\": \"command\", \"command\": \"\\\"$HOME/bin/troy\\\" context --quiet\", \"timeout\": 10 } ] }",
            "{ \"hooks\": [ { \"type\": \"command\", \"command\": \"/opt/troy  context --quiet\", \"timeout\": 10 } ] }",
            // A binary chosen per project, or left to the search path.
            "{ \"hooks\": [ { \"type\": \"command\", \"command\": \"./tools/troy context --quiet\", \"timeout\": 10 } ] }",
            "{ \"hooks\": [ { \"type\": \"command\", \"command\": \"troy context --quiet\", \"timeout\": 10 } ] }",
            // Wrapped.
            "{ \"matcher\": \"resume\", \"hooks\": [ { \"type\": \"command\", \"command\": \"exec /opt/troy context --quiet\" } ] }",
            "{ \"hooks\": [ { \"type\": \"command\", \"command\": \"sh -c '/opt/troy context --quiet'\", \"timeout\": 10 } ] }",
        ]
        for group in own {
            let text = "{\n  \"hooks\": {\n    \"SessionStart\": [\n      \(group)\n    ]\n  }\n}\n"
            #expect(SessionHook.kind(ofGroup: try groups(text)[0]) == .custom, "\(group)")
            #expect(try SessionHook.adding(command: ours, to: text, shown: "f") == .custom)
            #expect(try SessionHook.removing(from: text, shown: "f") == .nothing(customLeft: true))
            #expect(SessionHook.isPresent(in: text) == true)
        }
    }

    /// Where versions are kept side by side the binary is `troy-1.2` behind a link called `troy`,
    /// and the hook names the file itself. It is still Troy's: found again, moved with the next
    /// version and taken out, instead of one more hook with every connect.
    @Test func aVersionedBinaryIsStillTroys() throws {
        #expect(SessionHook.isTroy("/opt/bin/troy-1.2") && SessionHook.isTroy("troy") && SessionHook.isTroy("/x/troy.real"))
        #expect(!SessionHook.isTroy("/opt/bin/destroy") && !SessionHook.isTroy("/opt/troy/run") && !SessionHook.isTroy("/opt/bin/troyan"))
        let first = "/opt/bin/troy-1.2 context --quiet"
        let text = try added(try SessionHook.adding(command: first, to: shared, shown: "f"))
        #expect(try SessionHook.adding(command: first, to: text, shown: "f") == .present)
        guard case .updated(let next, was: first) = try SessionHook.adding(command: "/opt/bin/troy-1.3 context --quiet", to: text, shown: "f") else {
            Issue.record("the next version did not take the place of the first")
            return
        }
        #expect(try groups(next).count == 2)
        #expect(try SessionHook.removing(from: next, shown: "f") == .removed(shared, count: 1, customLeft: false))
    }

    @Test func whatRunsTroy() {
        #expect(SessionHook.runsTroy(ours))
        #expect(SessionHook.runsTroy("'/opt/my tools/troy' --db '/data/my troy.db' context --quiet"))
        #expect(SessionHook.runsTroy("TROY_DB=/x.db /opt/troy context --quiet"))
        // However it is wrapped: missing one would put a second hook next to it.
        #expect(SessionHook.runsTroy("exec /opt/troy context --quiet"))
        #expect(SessionHook.runsTroy("sh -c '\"$HOME/bin/troy\" context --quiet'"))
        #expect(SessionHook.runsTroy("cd /work && env TROY_DB=x /opt/troy --db y context --quiet; true"))
        // Broad on purpose: this one only prints the words, and is still left alone.
        #expect(SessionHook.runsTroy("echo /opt/troy context --quiet"))
        #expect(!SessionHook.runsTroy("/opt/troy context"))
        #expect(!SessionHook.runsTroy("/opt/troy mcp"))
        #expect(!SessionHook.runsTroy("/opt/destroy context --quiet"))
        #expect(!SessionHook.runsTroy("context --quiet /opt/troy"))
        #expect(!SessionHook.runsTroy(""))
        #expect(SessionHook.words("'/opt/my tools/troy' a\\ b \"c d\" 'it'\\''s'") == ["/opt/my tools/troy", "a b", "c d", "it's"])
        #expect(SessionHook.command(binary: "/opt/my tools/troy") == "'/opt/my tools/troy' context --quiet")
        #expect(SessionHook.kind(ofGroup: ["hooks": [["type": "command", "command": "'/opt/my tools/troy' context --quiet", "timeout": 10]]])
            == .standard(command: "'/opt/my tools/troy' context --quiet"))
        #expect(SessionHook.kind(ofGroup: ["hooks": [["type": "command", "command": "true"]]]) == .other)
        #expect(SessionHook.kind(ofGroup: "text") == .other)
    }

    @Test func filesTroyCannotBeSureOfAreRefused() throws {
        let refused = [
            "// a comment\n{ \"hooks\": {} }",
            "[1, 2]",
            "{ \"hooks\": [] }",
            "{ \"hooks\": { \"SessionStart\": {} } }",
            "{ \"hooks\": { \"SessionStart\": \"x\" } }",
            "{ \"hooks\": ",
        ]
        for text in refused {
            #expect(throws: MCPClients.Failure.self) { try SessionHook.adding(command: ours, to: text, shown: "hooks.json") }
            #expect(throws: MCPClients.Failure.self) { try SessionHook.removing(from: text, shown: "hooks.json") }
            #expect(SessionHook.isPresent(in: text) == nil)
        }
        // A key written twice, at any depth: parsers do not agree on which one counts, so the
        // client could read another hook than the one Troy edits. Nothing is written. In the
        // last one a parser that takes the first `command` sees Troy's own hook and one that
        // takes the second sees a hook that runs `true`.
        for twice in ["{ \"hooks\": { \"SessionStart\": [] }, \"hooks\": { \"Stop\": [] } }",
                      "{ \"hooks\": { \"SessionStart\": [], \"SessionStart\": [] } }",
                      "{ \"a\": [ { \"b\": 1, \"b\": 2 } ], \"hooks\": { \"SessionStart\": [] } }",
                      "{ \"hooks\": { \"SessionStart\": [ { \"hooks\": [ { \"type\": \"command\", \"command\": \"/opt/troy context --quiet\", \"command\": \"true\", \"timeout\": 10 } ] } ] } }"] {
            #expect(throws: MCPClients.Failure.self) { try SessionHook.adding(command: ours, to: twice, shown: "hooks.json") }
            #expect(throws: MCPClients.Failure.self) { try SessionHook.removing(from: twice, shown: "hooks.json") }
        }
    }

    // MARK: Removing

    @Test func removingTakesOutOnlyWhatTroyWrote() throws {
        let entry = SessionHook.group(command: ours)
        let other = "{ \"hooks\": [ { \"type\": \"command\", \"command\": \"true\" } ] }"
        func file(_ list: [String]) -> String {
            "{\n  \"hooks\": {\n    \"SessionStart\": [\n" + list.map { "      " + $0 }.joined(separator: ",\n") + "\n    ],\n    \"Stop\": []\n  }\n}\n"
        }
        // Wherever it stands, and more than one of them, even for another binary.
        let stale = SessionHook.group(command: "/old/troy context --quiet")
        for (list, kept) in [([other, entry], [other]), ([entry, other], [other]), ([other, entry, other], [other, other]),
                             ([entry, other, stale], [other])] {
            guard case .removed(let text, count: let count, customLeft: false) = try SessionHook.removing(from: file(list), shown: "f") else {
                Issue.record("not removed from \(list)")
                continue
            }
            #expect(text == file(kept))
            #expect(count == list.count - kept.count)
        }
        // The only group: the list stays, empty.
        guard case .removed(let alone, count: 1, customLeft: false) = try SessionHook.removing(from: file([entry]), shown: "f") else {
            Issue.record("not removed")
            return
        }
        #expect(alone == "{\n  \"hooks\": {\n    \"SessionStart\": [],\n    \"Stop\": []\n  }\n}\n")
        // Adding and removing give the file back.
        let round = try added(try SessionHook.adding(command: ours, to: shared, shown: "f"))
        #expect(try SessionHook.removing(from: round, shown: "f") == .removed(shared, count: 1, customLeft: false))
        // Nothing of Troy's.
        #expect(try SessionHook.removing(from: shared, shown: "f") == .nothing(customLeft: false))
        #expect(try SessionHook.removing(from: "{}", shown: "f") == .nothing(customLeft: false))
    }

    // MARK: Codex

    @Test func codexSettingsThatDeclareHooksAreRecognised() {
        // As Codex writes its own file: a feature switch and the person's trust, no declaration.
        let plain = """
        model = "x"

        [features]
        hooks = true

        [mcp_servers.troy]
        command = "/x/troy"
        args = ["mcp"]

        [hooks.state]

        [hooks.state."/Users/me/.codex/hooks.json:session_start:0:0"]
        enabled = true
        trusted_hash = "sha256:abc"
        """
        #expect(!SessionHook.declaresHooksInline(plain))
        #expect(!SessionHook.declaresHooksInline(""))
        #expect(SessionHook.declaresHooksInline(plain + "\n\n[[hooks.SessionStart]]\n[[hooks.SessionStart.hooks]]\ntype = \"command\"\ncommand = \"x\"\n"))
        #expect(SessionHook.declaresHooksInline("[hooks]\nSessionStart = []\n"))
        #expect(SessionHook.declaresHooksInline("hooks = {}\n\n[features]\nhooks = true\n"))
        #expect(SessionHook.declaresHooksInline("hooks.Stop = []\n"))
        #expect(SessionHook.declaresHooksInline("  [hooks.Stop]\n"))
        #expect(!SessionHook.declaresHooksInline("# [[hooks.SessionStart]]\n[hooks]\nstate = {}\n"))
        // Keys may be quoted and have spaces around their dots.
        #expect(SessionHook.declaresHooksInline("[[\"hooks\".SessionStart]]\n"))
        #expect(SessionHook.declaresHooksInline("[ hooks . 'Stop' ]\n"))
        #expect(SessionHook.declaresHooksInline("\"hooks\" = {}\n"))
        #expect(SessionHook.declaresHooksInline("'hooks' . Stop = []\n"))
        #expect(!SessionHook.declaresHooksInline("[hooks.\"state\".\"/x/hooks.json:stop:0:0\"]\nenabled = true\n"))
        // What stands in a multi-line string is text: it neither opens a table nor declares a hook.
        #expect(SessionHook.declaresHooksInline("instructions = \"\"\"\nUse the checklist:\n[review]\n\"\"\"\n\"hooks\".SessionStart = []\n"))
        #expect(!SessionHook.declaresHooksInline("instructions = '''\n[[hooks.SessionStart]]\nhooks = {}\n'''\nmodel = \"x\"\n"))
        #expect(!SessionHook.declaresHooksInline("note = \"\"\"one line\"\"\"\n[features]\nhooks = true\n"))
    }

    // MARK: Files

    func folder() throws -> String {
        let path = NSTemporaryDirectory() + "troy-hooks-\(UUID().uuidString)"
        try FileManager.default.createDirectory(atPath: path, withIntermediateDirectories: true)
        return path
    }

    func guide(hooks: String, inline: String? = nil) -> MCPClientGuide {
        MCPClientGuide(
            id: "test", name: "Test Client", method: .command(argv: ["true"]), removeArgv: ["true"], statusFile: hooks,
            statusKey: nil, appPath: nil, manual: "", hooks: HooksPlace(file: hooks, inlineFile: inline, note: "It runs once trusted."))
    }

    @Test func connectingAddsTheHookAndDisconnectingTakesItOut() throws {
        let home = try folder()
        defer { try? FileManager.default.removeItem(atPath: home) }
        let file = home + "/nested/hooks.json"
        let client = guide(hooks: file, inline: home + "/config.toml")
        #expect(MCPClients.hasHook(client) == false)

        // No file yet: it is written, in a folder that is made for it.
        #expect(MCPClients.hookAdded(client, binary: "/x/troy") == " Added the session-start hook to \(file). It runs once trusted.")
        #expect(try String(contentsOfFile: file, encoding: .utf8) == SessionHook.document(command: "/x/troy context --quiet") + "\n")
        #expect(MCPClients.hasHook(client) == true)
        #expect(MCPClients.hookAdded(client, binary: "/x/troy") == " The session-start hook is already in \(file). It runs once trusted.")
        #expect(MCPClients.hookAdded(client, binary: "/y/troy") == " The session-start hook in \(file) now runs this binary. It runs once trusted.")
        #expect(try String(contentsOfFile: file, encoding: .utf8).contains("/y/troy context --quiet"))
        #expect(MCPClients.hookRemoved(client) == " Removed the session-start hook from \(file).")
        #expect(MCPClients.hasHook(client) == false)
        #expect(MCPClients.hookRemoved(client) == "")

        // A file other tools use: what was there is still there, byte for byte, and a copy of
        // the file as it was is kept.
        try shared.write(toFile: file, atomically: true, encoding: .utf8)
        #expect(try MCPClients.addHook(try #require(client.hooks), binary: "/x/troy") == .added)
        let after = try String(contentsOfFile: file, encoding: .utf8)
        #expect(after.replacingOccurrences(of: ",\n      " + SessionHook.group(command: "/x/troy context --quiet"), with: "") == shared)
        #expect(try String(contentsOfFile: file + ".troy-backup", encoding: .utf8) == shared)
        #expect(try MCPClients.removeHook(try #require(client.hooks)) == (removed: true, customLeft: false))
        #expect(try String(contentsOfFile: file, encoding: .utf8) == shared)
    }

    @Test func aHookThatCannotBeAddedIsReportedAndNothingIsWritten() throws {
        let home = try folder()
        defer { try? FileManager.default.removeItem(atPath: home) }
        let file = home + "/hooks.json"
        let settings = home + "/config.toml"
        let client = guide(hooks: file, inline: settings)

        // The client's settings declare hooks themselves: a second place would make it warn.
        try "[[hooks.Stop]]\n".write(toFile: settings, atomically: true, encoding: .utf8)
        let inline = MCPClients.hookAdded(client, binary: "/x/troy")
        #expect(inline.hasPrefix(" The session-start hook was not added: \(settings) declares hooks itself"))
        #expect(!FileManager.default.fileExists(atPath: file))
        try "[features]\nhooks = true\n".write(toFile: settings, atomically: true, encoding: .utf8)

        // A file that is not plain JSON, and a hook of the person's own.
        try "// mine\n{}".write(toFile: file, atomically: true, encoding: .utf8)
        #expect(MCPClients.hookAdded(client, binary: "/x/troy") == " The session-start hook was not added: \(file) is not plain JSON, so Troy will not edit it.")
        #expect(MCPClients.hasHook(client) == nil)
        #expect(try String(contentsOfFile: file, encoding: .utf8) == "// mine\n{}")
        let own = "{ \"hooks\": { \"SessionStart\": [ { \"matcher\": \"resume\", \"hooks\": [ { \"type\": \"command\", \"command\": \"/x/troy context --quiet\" } ] } ] } }"
        try own.write(toFile: file, atomically: true, encoding: .utf8)
        #expect(MCPClients.hookAdded(client, binary: "/x/troy") == " \(file) already has a hook of your own that runs Troy; it was left as it is.")
        #expect(MCPClients.hookRemoved(client) == " A hook of your own that runs Troy is still in \(file).")
        #expect(try String(contentsOfFile: file, encoding: .utf8) == own)
        // A client without hooks says nothing about them.
        var none = client
        none.hooks = nil
        #expect(MCPClients.hookAdded(none, binary: "/x/troy") == "" && MCPClients.hookRemoved(none) == "" && MCPClients.hasHook(none) == nil)
    }

    /// What is on disk comes back byte for byte around the added hook: a byte order mark stays,
    /// and a file that is not valid text is not touched.
    @Test func theFilesBytesAreKept() throws {
        let home = try folder()
        defer { try? FileManager.default.removeItem(atPath: home) }
        let file = home + "/hooks.json"
        let place = try #require(guide(hooks: file).hooks)
        let mark = Data([0xEF, 0xBB, 0xBF])
        try (mark + Data("{}".utf8)).write(to: URL(fileURLWithPath: file))
        #expect(try MCPClients.addHook(place, binary: "/x/troy") == .added)
        let written = try Data(contentsOf: URL(fileURLWithPath: file))
        #expect(written.prefix(3) == mark)
        #expect(try JSONSerialization.jsonObject(with: written.dropFirst(3)) is [String: Any])
        #expect(try MCPClients.removeHook(place).removed)
        #expect(try Data(contentsOf: URL(fileURLWithPath: file)).prefix(3) == mark)

        let broken = Data([0x7B, 0x22, 0xFF, 0xFE, 0x22, 0x3A, 0x31, 0x7D])  // {"<two bytes that are no text>":1}
        try broken.write(to: URL(fileURLWithPath: file))
        #expect(throws: MCPClients.Failure.self) { try MCPClients.addHook(place, binary: "/x/troy") }
        #expect(try Data(contentsOf: URL(fileURLWithPath: file)) == broken)
    }

    /// An access rule set on the file itself goes to the file that replaces it.
    @Test func theFilesAccessRulesAreKept() throws {
        let home = try folder()
        defer { try? FileManager.default.removeItem(atPath: home) }
        let file = home + "/hooks.json"
        try "{}".write(toFile: file, atomically: true, encoding: .utf8)
        func run(_ tool: String, _ arguments: [String]) throws -> String {
            let process = Process()
            process.executableURL = URL(fileURLWithPath: tool)
            process.arguments = arguments
            let pipe = Pipe()
            process.standardOutput = pipe
            process.standardError = pipe
            try process.run()
            let output = pipe.fileHandleForReading.readDataToEndOfFile()
            process.waitUntilExit()
            return String(decoding: output, as: UTF8.self)
        }
        _ = try run("/bin/chmod", ["+a", "everyone allow read", file])
        try #require(try run("/bin/ls", ["-le", file]).contains("everyone allow read"), "this volume keeps no access lists")
        let place = try #require(guide(hooks: file).hooks)
        #expect(try MCPClients.addHook(place, binary: "/x/troy") == .added)
        #expect(try run("/bin/ls", ["-le", file]).contains("everyone allow read"))
        // A file that may not be replaced at all is left as it is, and that is reported.
        _ = try run("/bin/chmod", ["+a", "everyone deny delete", file])
        let before = try Data(contentsOf: URL(fileURLWithPath: file))
        #expect(throws: MCPClients.Failure.self) { try MCPClients.removeHook(place) }
        #expect(try Data(contentsOf: URL(fileURLWithPath: file)) == before)
        _ = try run("/bin/chmod", ["-N", file])

        // A rule the folder hands to new files does not reach a file that is older than the
        // rule: the replacement is readable by exactly those who could read the file before.
        let later = home + "/later.json"
        try "{}".write(toFile: later, atomically: true, encoding: .utf8)
        _ = try run("/bin/chmod", ["+a", "everyone allow read,file_inherit", home])
        defer { _ = try? run("/bin/chmod", ["-N", home]) }
        #expect(!(try run("/bin/ls", ["-le", later]).contains("everyone")))
        #expect(try MCPClients.addHook(try #require(guide(hooks: later).hooks), binary: "/x/troy") == .added)
        #expect(!(try run("/bin/ls", ["-le", later]).contains("everyone")))
    }

    @Test func aHookNeedsTheBinarysFullPath() throws {
        let home = try folder()
        defer { try? FileManager.default.removeItem(atPath: home) }
        let client = guide(hooks: home + "/hooks.json")
        #expect(MCPClients.hookAdded(client, binary: "troy").hasPrefix(" The session-start hook was not added: the troy binary's full path is not known"))
        #expect(!FileManager.default.fileExists(atPath: home + "/hooks.json"))
    }

    /// A run that stopped half way is finished by running the same command again: a client that
    /// refuses to register a name twice still gets the hook, and a server that is already gone
    /// does not keep the hook from being removed.
    @Test func connectingAgainFinishesWhatAFirstRunLeft() throws {
        let home = try folder()
        defer { try? FileManager.default.removeItem(atPath: home) }
        let file = home + "/hooks.json"
        let status = home + "/config.toml"
        func client(adding: String, removing: String) -> MCPClientGuide {
            MCPClientGuide(
                id: "test", name: "Test Client", method: .command(argv: [adding]), removeArgv: [removing], statusFile: status,
                statusKey: nil, appPath: nil, manual: "", hooks: HooksPlace(file: file, inlineFile: nil, note: "Note."))
        }
        // Registered before, and the client's own command refuses to do it twice.
        try "[mcp_servers.troy]\ncommand = \"/x/troy\"\n".write(toFile: status, atomically: true, encoding: .utf8)
        let again = try MCPClients.connect(client(adding: "false", removing: "true"), binary: "/x/troy")
        #expect(again == "Test Client: the server \"troy\" is already registered. Added the session-start hook to \(file). Note.")
        #expect(MCPClients.hasHook(client(adding: "false", removing: "true")) == true)
        // The usual way.
        #expect(try MCPClients.connect(client(adding: "true", removing: "true"), binary: "/x/troy")
            == "Test Client: registered the server \"troy\". The session-start hook is already in \(file). Note.")

        // The server is gone, the hook is not: removing still takes the hook out, once.
        try "".write(toFile: status, atomically: true, encoding: .utf8)
        #expect(try MCPClients.disconnect(client(adding: "true", removing: "false"))
            == "Test Client: the server \"troy\" was not registered. Removed the session-start hook from \(file).")
        #expect(throws: MCPClients.Failure.self) { try MCPClients.disconnect(client(adding: "true", removing: "false")) }
        // Not registered and the command fails: that is still an error, and no hook is added.
        #expect(throws: MCPClients.Failure.self) { try MCPClients.connect(client(adding: "false", removing: "true"), binary: "/x/troy") }
        #expect(MCPClients.hasHook(client(adding: "true", removing: "true")) == false)

        // Registered for a binary that is somewhere else now: repairing only the hook would
        // leave the server starting the old one, so that is said and nothing is added.
        try "[mcp_servers.\"troy\"]\ncommand = \"/old/troy\"\nargs = [\"mcp\"]\n".write(toFile: status, atomically: true, encoding: .utf8)
        #expect(MCPClients.isConnected(client(adding: "true", removing: "true")) == true)
        #expect(MCPClients.registeredCommand(client(adding: "true", removing: "true")) == "/old/troy")
        do {
            _ = try MCPClients.connect(client(adding: "false", removing: "true"), binary: "/x/troy")
            Issue.record("connected over another binary")
        } catch let failure as MCPClients.Failure {
            #expect(failure.description.contains("that runs /old/troy, not /x/troy") && failure.description.contains("troy connect test --remove"))
        }
        #expect(MCPClients.hasHook(client(adding: "true", removing: "true")) == false)

        // Whether the server is registered cannot be told (the file is there and cannot be
        // read): a failed removal is then an error, and the hook stays.
        #expect(try MCPClients.connect(client(adding: "true", removing: "true"), binary: "/x/troy").contains("Added the session-start hook"))
        try FileManager.default.setAttributes([.posixPermissions: 0o000], ofItemAtPath: status)
        defer { try? FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: status) }
        #expect(MCPClients.isConnected(client(adding: "true", removing: "false")) == nil)
        #expect(throws: MCPClients.Failure.self) { try MCPClients.disconnect(client(adding: "true", removing: "false")) }
        #expect(MCPClients.hasHook(client(adding: "true", removing: "true")) == true)
    }
}
