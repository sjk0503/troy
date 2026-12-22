# Contributing to Troy

Troy is one Go program, `troy`, for Windows, macOS and Linux. It is the MCP server AI coding
agents talk to, a command line tool, and the server of the web app people look at. Read
`docs/ARCHITECTURE.md` first; it explains the data model and the rules the code enforces.

## Requirements

- Go 1.26 or later. Nothing else to build: there is no cgo and no build step for the web app.
- Node 22 or later, only to run the web app's own tests.
- Python 3, for the MCP smoke test and for the scripts of the benchmarks (`bench/handoff`, `bench/parallel`).

## Build, test, run

    go build -o build/troy ./cmd/troy      # the binary (troy.exe on Windows)
    go test ./...                          # every Go package
    node --test "internal/web/jstest/**/*.test.mjs"    # the web app's tests, no packages needed
    make smoke                             # drives the built MCP server over real pipes
    make install                           # copies troy to ~/.local/bin and adds a launcher
    make dist                              # every supported system, one archive each, into dist/

On Windows without `make`: `go build -o build\troy.exe .\cmd\troy`, then `Scripts\install.ps1`.

Set `TROY_DB=/path/to/test.db` (or pass `--db`) to keep experiments away from your real
database. `make ui` starts the app on a scratch database with the example project.

Every target cross-compiles from any machine (`Scripts/dist.sh`), but you can only run the
system you are on. GitHub Actions runs the tests on ubuntu, macos and windows; push a branch
and read its log for the other two.

## Looking at a screen

    go build -o build/troy ./cmd/troy
    build/troy --db /tmp/scratch.db demo               # or: demo --korean
    TROY_UI_ASSETS=internal/web/assets build/troy --db /tmp/scratch.db ui

`TROY_UI_ASSETS` serves the web app from the folder instead of the copy inside the binary, so
an edit shows after a reload. A development run with `--db` never opens your own database.
To see what an AI client sends the MCP server, set `TROY_TRACE=/tmp/troy-trace.log` in that
client's server configuration.

## Module map

| Package | What it holds |
|---|---|
| `cmd/troy` | The entry point. A few lines. |
| `internal/cli` | The `troy` commands, `troy app` and `troy ui` among them. |
| `internal/mcp` | JSON-RPC over stdio, the tools, the text agents read, the folder and repository rules. |
| `internal/core` | SQLite storage, schema, read and write rules, search, links, advisories. |
| `internal/sqlitedb` | A thin wrapper over one SQLite connection. |
| `internal/usage` | The usage log and the numbers behind `troy stats`. |
| `internal/sessions` | Which `troy mcp` processes are running, so "in progress" can tell a live holder from one that is gone. |
| `internal/clients` | Registering with AI clients, the session-start hook, careful edits of their settings files. |
| `internal/web` | The local HTTP server and JSON API (`docs/HTTP-API.md`). |
| `internal/web/assets` | The web app: plain HTML, CSS and ES modules, embedded in the binary. |
| `internal/tray` | Troy's icon and its menu, for `troy app`: the macOS menu bar (AppKit through the Objective-C runtime, with a small assembly trampoline per processor), the Windows notification area, the Linux system tray (StatusNotifierItem over a D-Bus client of its own). |
| `bench/handoff` | The handoff benchmark behind the numbers in `docs/RESEARCH.md`: a small project of its own (a separate Go module), hidden checks, and Python scripts that prepare, score and price sessions. Not part of the build. |
| `bench/parallel` | The parallel sessions benchmark: two sessions at once in the same small project, with a task file, a rule or Troy. Scripts, hidden checks and results. Not part of the build. |

## The earlier version

Until 0.2 Troy was a macOS app written in Swift. Version 0.3 is a port of it: same data model,
same database file, same texts for agents where they were measured. Comments that name a
Swift file (`Sources/TroyCore/Schema.swift`) say where a rule or a test came from. That
version is commit `0b7125b` on `main`; `git show 0b7125b:Sources/TroyCore/Schema.swift`
prints a file of it.

## Rules

- **`go build` alone must keep working.** No code generation step, no cgo, no build step for
  the web app (no bundler, no packages, no CDN).
- **Dependencies:** the pure-Go SQLite driver (`modernc.org/sqlite`) and `golang.org/x/sys`.
  Nothing else.
- **Three systems.** Code that differs per system lives in `_windows.go`, `_darwin.go`,
  `_linux.go` or `_unix.go` files. Never split or join a path with `/` by hand. Where a rule
  can be written as a function of the system's name, write it that way, so all three variants
  are tested on every machine.
- Tests live next to the code. Add one for any storage or protocol rule you change.
- **The database file format is shared with every earlier release.** A released migration is
  never edited: change the schema by appending a migration. A test pins the text of every
  migration and of the search index.
- **The MCP surface has a size budget.** A test pins the size of the server instructions and
  of the tool definitions. Raise a ceiling only with a reason: that text sits in every request
  of every session.
- `make smoke` drives the built `troy mcp` over real pipes in both protocol generations. Run
  it after touching the server.

## User-facing strings

Everything inside is English: code, comments, MCP tool text, command line output, errors.
The web app is English and Korean, written at the call site with both:

    L("Open project", "프로젝트 열기")

There is no strings file. Anything a person reads in the app needs both languages.

## Pull requests

Keep them small and say what changed and why. CI runs the Go tests, the web app's tests, the
MCP smoke test, a run of the real server and the install scripts on three systems, and the
handoff benchmark's self-test on Linux.
