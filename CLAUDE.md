# Troy: notes for AI coding agents

Read `CONTRIBUTING.md` (build, rules, module map) and `docs/ARCHITECTURE.md` (data model and
the rules the code enforces) before changing anything.

## Where you can build

Troy is macOS only. `swift build` and `swift test` need macOS 14+ and Swift 6.2+: the core
imports the system `SQLite3` module, the UI targets use SwiftUI and AppKit, and file
replacement uses Darwin calls (`renamex_np`, ACLs).

- **On a Mac:** run `swift build` and `swift test` yourself. Run one Swift build at a time.
- **In a Linux sandbox (Claude Code on the web, other cloud agents):** nothing builds there,
  so do not try to install a toolchain or port the package to get it building. Edit, then
  push a branch and open a pull request. GitHub Actions (`.github/workflows/ci.yml`,
  `macos-26`) runs `swift build`, `swift test --no-parallel` and assembles the app. That
  is the check. Read its log when it fails, fix, and push again.

## Rules that are easy to miss

- Everything internal is English: code, comments, MCP tool text, CLI output, hook output,
  errors. Korean appears only in user-facing app strings, written as
  `L("English", ko: "한국어")`.
- This repository is public. Never put a person's folder names, project or customer names,
  usage numbers or anything from their local Troy database into code, tests, docs or
  commit messages. Use made-up examples (`/Users/me/dev/shop`).
- Never edit a released migration; append to `Schema.migrations`.
- No third-party dependencies, no Xcode project, no SwiftPM resources.
- Add a test for any storage or protocol rule you change.
