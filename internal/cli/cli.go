// Package cli is the `troy` command line: `troy mcp` runs the MCP server, and the other
// commands print the same text for hooks, scripts and people. It is the port of the Swift
// TroyCLI target.
package cli

import (
	"errors"
	"io"
	"os"
	"runtime"
	"strings"

	"github.com/sjk0503/troy/internal/mcp"
)

// Run runs the command line with the arguments after the program's name, on the standard
// streams of this process, and returns the exit status.
func Run(arguments []string) int {
	return Main(arguments, os.Stdin, os.Stdout, os.Stderr)
}

// Main runs the command line on the streams given and returns the exit status: 0 when the
// command succeeded, 1 when it failed while running, 2 for a wrong command line.
func Main(arguments []string, stdin io.Reader, stdout, stderr io.Writer) int {
	console := &Console{In: stdin, Stdout: stdout, stderr: stderr}
	var context Context
	var rest []string
	// `--db` may appear anywhere before a `--` separator.
	for index := 0; index < len(arguments); {
		argument := arguments[index]
		index++
		if argument == "--" {
			rest = append(rest, argument)
			rest = append(rest, arguments[index:]...)
			break
		}
		if argument == "--db" {
			if index >= len(arguments) {
				console.Err("troy: --db needs a file path.")
				return 2
			}
			context.DB = &arguments[index]
			index++
		} else if value, ok := strings.CutPrefix(argument, "--db="); ok {
			context.DB = &value
		} else {
			rest = append(rest, argument)
		}
	}
	if len(rest) == 0 {
		console.Err(overview())
		return 2
	}
	first, commandArguments := rest[0], rest[1:]
	switch first {
	case "help", "--help", "-h":
		if len(commandArguments) > 0 {
			if command, ok := find(commandArguments[0]); ok {
				console.Out(help(command))
				return 0
			}
		}
		console.Out(overview())
		return 0
	case "version", "--version", "-V":
		console.Out("troy " + mcp.Version)
		return 0
	}
	command, ok := find(first)
	if !ok {
		console.Err("troy: unknown command '" + first + "'.\nRun 'troy help' for the list of commands.")
		return 2
	}
	for _, argument := range commandArguments {
		if argument == "--help" || argument == "-h" {
			console.Out(help(command))
			return 0
		}
	}
	status := 0
	parsed, err := command.parse(commandArguments)
	if err == nil {
		noteRemote(console, command.Name, context)
		status, err = command.Run(parsed, console, context)
	}
	if err == nil {
		return status
	}
	console.Err("troy: " + err.Error())
	var wrongUsage *UsageError
	if errors.As(err, &wrongUsage) {
		usage := wrongUsage.Usage
		if usage == "" {
			usage = command.Usage()
		}
		console.Err(usage)
		return 2
	}
	return 1
}

// help is what `troy help <command>` and `troy <command> --help` print.
func help(command Command) string {
	text := command.Usage() + "\n\n" + command.Summary
	var all []string
	for _, flag := range command.Flags {
		all = append(all, "--"+flag)
	}
	for _, option := range command.Options {
		all = append(all, "--"+option+" <value>")
	}
	if len(all) > 0 {
		text += "\n\nOptions: " + strings.Join(all, ", ")
	}
	return text + "\nGlobal: --db <path> selects the database (default: $TROY_DB or " + defaultDatabaseText(runtime.GOOS) + ")."
}

// defaultDatabaseText names where the database is on a system when nothing says otherwise,
// as the help text shows it.
func defaultDatabaseText(system string) string {
	switch system {
	case "darwin":
		return "~/Library/Application Support/Troy/troy.db"
	case "windows":
		return `%LOCALAPPDATA%\Troy\troy.db`
	}
	return "$XDG_DATA_HOME/troy/troy.db, usually ~/.local/share/troy/troy.db"
}

// overview is what `troy help` prints: every command with its summary.
func overview() string {
	var text strings.Builder
	text.WriteString("troy " + mcp.Version + ": coordination for parallel coding agent sessions\n\nusage: troy [--db <path>] <command> [options]\n\ncommands:\n")
	commands := Commands()
	width := 0
	for _, command := range commands {
		width = max(width, len([]rune(command.Name)))
	}
	if len(commands) == 0 {
		width = 8
	}
	for _, command := range commands {
		text.WriteString("  " + padded(command.Name, width) + "  " + command.Summary + "\n")
	}
	text.WriteString("  " + padded("help", width) + "  show this list, or 'troy help <command>'\n")
	text.WriteString("\nEvery command accepts --help.")
	return text.String()
}

// padded is text brought to exactly width characters: filled with spaces, or cut.
func padded(text string, width int) string {
	characters := []rune(text)
	if len(characters) >= width {
		return string(characters[:width])
	}
	return text + strings.Repeat(" ", width-len(characters))
}
