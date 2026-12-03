package cli

import (
	"fmt"
	"io"
	"strconv"
	"strings"
)

// UsageError is a wrong command line: printed with the usage line, exit status 2.
type UsageError struct {
	Message string
	// Usage is the usage line to print; empty means the command's own.
	Usage string
}

func (e *UsageError) Error() string { return e.Message }

// Failure is a failure while running: printed on stderr, exit status 1.
type Failure struct {
	Message string
}

func (e *Failure) Error() string { return e.Message }

// Parsed is the command line of one command, taken apart.
type Parsed struct {
	Positionals []string
	Flags       map[string]bool
	Options     map[string]string
}

// Int returns an option that holds a whole number, or nil when the option was not given.
func (p Parsed) Int(name string) (*int, error) {
	text, ok := p.Options[name]
	if !ok {
		return nil, nil
	}
	value, err := strconv.Atoi(strings.TrimFunc(text, isBlank))
	if err != nil {
		return nil, &UsageError{Message: fmt.Sprintf("--%s needs a whole number, got \"%s\".", name, text)}
	}
	return &value, nil
}

// Command is one `troy` command: what `troy help` says about it and the function that runs it.
//
// To add a command, add a Command to the list in Commands (commands.go). Name is what follows
// `troy`; Flags are the options that take no value and Options the ones that take one, both
// without their dashes; Run gets the command line already taken apart, and returns the exit
// status, or an error that Main prints (a *UsageError with the usage line and status 2, any
// other error with status 1).
type Command struct {
	Name string
	// Synopsis is what follows `troy <name>`, for example `<words…> [--project <id|name>]`.
	Synopsis string
	Summary  string
	Flags    []string
	Options  []string
	Run      func(parsed Parsed, console *Console, context Context) (int, error)
}

// Usage is the usage line of the command.
func (c Command) Usage() string {
	usage := "usage: troy [--db <path>] " + c.Name
	if c.Synopsis != "" {
		usage += " " + c.Synopsis
	}
	return usage
}

func (c Command) parse(arguments []string) (Parsed, error) {
	parsed := Parsed{Flags: map[string]bool{}, Options: map[string]string{}}
	onlyPositionals := false
	for index := 0; index < len(arguments); {
		argument := arguments[index]
		index++
		if onlyPositionals || !strings.HasPrefix(argument, "-") || argument == "-" {
			parsed.Positionals = append(parsed.Positionals, argument)
			continue
		}
		if argument == "--" {
			onlyPositionals = true
			continue
		}
		if !strings.HasPrefix(argument, "--") {
			return Parsed{}, &UsageError{Message: fmt.Sprintf("unknown option %s for '%s'.", argument, c.Name), Usage: c.Usage()}
		}
		option, inline, hasInline := strings.Cut(argument[2:], "=")
		switch {
		case listed(c.Flags, option):
			if hasInline {
				return Parsed{}, &UsageError{Message: fmt.Sprintf("--%s takes no value.", option), Usage: c.Usage()}
			}
			parsed.Flags[option] = true
		case listed(c.Options, option):
			if hasInline {
				parsed.Options[option] = inline
			} else if index < len(arguments) {
				parsed.Options[option] = arguments[index]
				index++
			} else {
				return Parsed{}, &UsageError{Message: fmt.Sprintf("--%s needs a value.", option), Usage: c.Usage()}
			}
		default:
			return Parsed{}, &UsageError{Message: fmt.Sprintf("unknown option --%s for '%s'.", option, c.Name), Usage: c.Usage()}
		}
	}
	return parsed, nil
}

// isBlank: a space or a tab, without the line ends.
func isBlank(r rune) bool {
	switch r {
	case '\t', ' ', 0x00A0, 0x1680, 0x202F, 0x205F, 0x3000:
		return true
	}
	return r >= 0x2000 && r <= 0x200B
}

// listed reports whether wanted is one of list.
func listed(list []string, wanted string) bool {
	for _, item := range list {
		if item == wanted {
			return true
		}
	}
	return false
}

// Context is what was said before the command: the database to use.
type Context struct {
	// DB is the path given with `--db`; nil when it was not given.
	DB *string
}

// Console is where a command reads and writes.
type Console struct {
	// In is the standard input: what `troy mcp` reads its messages from.
	In io.Reader
	// Stdout is the standard output as it is, for `troy mcp`, which writes its own lines.
	Stdout io.Writer
	stderr io.Writer
}

// Out prints text on the standard output, followed by a line end unless it has one.
func (c *Console) Out(text string) { writeLine(c.Stdout, text) }

// Err prints text on the standard error, followed by a line end unless it has one.
func (c *Console) Err(text string) { writeLine(c.stderr, text) }

func writeLine(to io.Writer, text string) {
	if !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	_, _ = io.WriteString(to, text)
}
