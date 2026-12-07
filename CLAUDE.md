# Troy: notes for AI coding agents

Read `CONTRIBUTING.md` (build, rules, module map) and `docs/ARCHITECTURE.md` (data model and
the rules the code enforces) before changing anything.

## Where you can build

Troy is one Go program for Windows, macOS and Linux. It builds and tests anywhere Go runs,
a Linux sandbox included:

    go build ./...
    go test ./...
    node --test "internal/web/jstest/**/*.test.mjs"     # the web app's own tests, no packages needed

There is no cgo, so every target also cross-compiles from any machine (`Scripts/dist.sh`).
Code that differs per system lives in `_windows.go`, `_darwin.go`, `_linux.go` or `_unix.go`
files. You can run only the system you are on: GitHub Actions (`.github/workflows/ci.yml`)
runs the tests on ubuntu, macos and windows. Push a branch and read its log for the other two.

Until 0.2 Troy was a macOS app written in Swift. The Go code was ported from it and keeps its
behaviour and its database format, so a comment that names a Swift file
(`Sources/TroyCore/Schema.swift`, `Tests/TroyCoreTests/ClaimTests.swift`) points at that
version. It is commit `0b7125b` on `main`: `git show 0b7125b:Sources/TroyCore/Schema.swift`.

## Rules that are easy to miss

- Everything internal is English: code, comments, MCP tool text, CLI output, hook output,
  errors. Korean appears only in user-facing strings of the web app and of the tray icon's
  menu (`internal/cli/app.go`), written at the call site as `L("English", "한국어")`.
- This repository is public. Never put a person's folder names, project or customer names,
  usage numbers or anything from their local Troy database into code, tests, docs or
  commit messages. Use made-up examples (`/Users/me/dev/shop`, `C:\Users\me\dev\shop`).
- The database file format is shared with every earlier release. Never edit a released
  migration; append to the list of migrations.
- Dependencies: the pure-Go SQLite driver (`modernc.org/sqlite`) and `golang.org/x/sys`,
  nothing else. No cgo. The web app is plain HTML, CSS and ES modules with no build step,
  no packages and no CDN.
- Add a test for any storage or protocol rule you change.
