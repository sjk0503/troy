// Package core is Troy's storage: one SQLite file, its schema, every read and write rule,
// search, link rules and advisories. The MCP server, the command line and the web app all go
// through a Store; nothing else touches the database.
//
// It is the Go port of Sources/TroyCore, file by file (Store+Records.swift is store_records.go,
// Rules.swift is rules.go, and so on), without the usage log, which lives in internal/usage.
// The rules the code enforces are written down in docs/ARCHITECTURE.md, "Data model" and
// "Storage rules".
//
// What differs between operating systems is in files of its own: the canonical spelling of a
// folder (paths_unix.go, spelling_darwin.go, paths_windows.go), the home folder and the default
// database path (home_*.go, defaultpath.go), and the rename that fails when the name is taken
// (place_*.go). The rules that are only text take the system's path style as a value
// (pathStyle in paths.go), so the Windows rules are tested on every system.
package core
