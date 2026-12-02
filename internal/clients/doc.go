// Package clients registers Troy with the AI clients on this machine (Claude Code, Codex,
// Claude Desktop, Cursor, VS Code, Gemini CLI) and keeps Troy's session-start hook in the
// hooks files of the clients that have them. It is the port of the Swift MCPClients,
// SessionHook and JSONLayout.
//
// Everything that depends on the machine goes through a System: Current() for the real one,
// or a System built by hand (OS, home folder, environment) to describe any of windows, darwin
// and linux on any of them. On macOS the files, command lines and messages are the Swift
// version's.
//
// Settings files are replaced so that a save by the client at the same moment is never lost:
// the new file and the old one trade places in one step (renamex_np on macOS, renameat2 on
// Linux; on Windows, which has no exchange, ReplaceFileW and a rename), what came out is compared with what was read, and a save
// by the client in between is put back and reported. The previous file is kept as
// `<name>.troy-backup`; when it cannot take that name it stays under the name it came out
// with, and the success reply says which file that is.
package clients
