package clients

import (
	"runtime"
	"strings"
	"unicode"
)

// quotePOSIX single-quotes a word for a POSIX shell, leaving it bare when it needs no quoting.
// Like the Swift version it looks at characters, not code points: a combining mark, a joiner
// or a variation selector belongs to the character before it, and a character counts as a
// letter or a number by its first code point (Swift's Character.isLetter). After one of
// `-_./=:@` such a mark makes another character, which needs quoting.
func quotePOSIX(word string) string {
	if word != "" && bareForPOSIX(word) {
		return word
	}
	return "'" + strings.ReplaceAll(word, "'", `'\''`) + "'"
}

func bareForPOSIX(word string) bool {
	clusterIsWord := false // the character so far starts with a letter or a number
	for _, c := range word {
		if continuesCharacter(c) {
			if !clusterIsWord {
				return false
			}
			continue
		}
		switch {
		case unicode.IsLetter(c) || unicode.IsNumber(c):
			clusterIsWord = true
		case strings.ContainsRune("-_./=:@", c):
			clusterIsWord = false
		default:
			return false
		}
	}
	return true
}

// continuesCharacter reports whether a code point extends the character before it: a mark,
// a zero-width joiner or non-joiner.
func continuesCharacter(c rune) bool {
	return unicode.Is(unicode.M, c) || c == 0x200C || c == 0x200D
}

// quoteWindows quotes a word for the line a person on Windows types: bare when it needs
// nothing; otherwise in double quotes, which PowerShell and Command Prompt read alike, when the
// word has nothing either expands there (no `"`, `$`, backtick, `%`, `!`) and does not end in a
// backslash; otherwise in single quotes, which only PowerShell reads (the second result is
// then true). `--` is quoted too, because PowerShell takes a bare `--` out of the arguments it
// hands to a script, which is what npm installs as `claude.ps1` or `codex.ps1`.
func quoteWindows(word string) (string, bool) {
	if word != "" && word != "--" && !strings.HasPrefix(word, "@") && strings.IndexFunc(word, func(c rune) bool {
		return !(unicode.IsLetter(c) || unicode.IsNumber(c) || strings.ContainsRune(`-_./=:\`, c))
	}) < 0 {
		return word, false
	}
	if !strings.ContainsAny(word, "\"$`%!\r\n") && !strings.HasSuffix(word, `\`) {
		return `"` + word + `"`, false
	}
	return "'" + strings.ReplaceAll(word, "'", "''") + "'", true
}

// shellLine is argv as one line for the person to type: POSIX quoting on macOS and Linux;
// on Windows a line PowerShell and Command Prompt both read, unless a word could only be
// quoted for PowerShell, which the second result then says.
func shellLine(goos string, argv []string) (string, bool) {
	words := make([]string, len(argv))
	powerShellOnly := false
	for i, word := range argv {
		if goos == "windows" {
			quoted, only := quoteWindows(word)
			words[i] = quoted
			powerShellOnly = powerShellOnly || only
		} else {
			words[i] = quotePOSIX(word)
		}
	}
	return strings.Join(words, " "), powerShellOnly
}

// byHand is "run this yourself" with the line, naming PowerShell when only PowerShell reads it.
func byHand(goos string, argv []string) string {
	line, powerShellOnly := shellLine(goos, argv)
	if powerShellOnly {
		return "run this yourself in PowerShell:\n" + line
	}
	return "run this yourself:\n" + line
}

// isWindowsAbsolute reports whether a path is absolute on Windows: a drive letter followed by
// a slash or a backslash, or a UNC path.
func isWindowsAbsolute(path string) bool {
	if len(path) >= 3 && path[1] == ':' && (path[2] == '\\' || path[2] == '/') {
		c := path[0]
		return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
	}
	return strings.HasPrefix(path, `\\`) || strings.HasPrefix(path, "//")
}

// isAbsoluteOn reports whether a path is absolute on the operating system goos.
func isAbsoluteOn(goos, path string) bool {
	if goos == "windows" {
		return isWindowsAbsolute(path)
	}
	return strings.HasPrefix(path, "/")
}

// windowsBare reports whether a path written with forward slashes needs no quoting in any of
// the shells a Windows client may run a hook command in: Git Bash, PowerShell and cmd.
func windowsBare(path string) bool {
	return path != "" && strings.IndexFunc(path, func(c rune) bool {
		return !(unicode.IsLetter(c) || unicode.IsNumber(c) || strings.ContainsRune("-_./:~", c))
	}) < 0
}

// windowsQuotable reports whether a path can stand in double quotes in Git Bash and cmd alike:
// neither expands anything in it, and cmd /c keeps the quotes of a line that starts with one
// only when no `& < > ( ) @ ^ |` stands between them (cmd's documentation of /c).
func windowsQuotable(path string) bool {
	return !strings.ContainsAny(path, "\"$`%!\r\n&<>()@^|")
}

// windowsQuotedNote is said when a hook names a path in double quotes on Windows.
const windowsQuotedNote = "The hook's command names troy in double quotes, which Git Bash and cmd run and PowerShell does not."

// windowsBareNameNote is said when a hook runs troy by its bare name on Windows.
const windowsBareNameNote = "The hook's command runs troy by its name, found on PATH; under cmd a troy.exe, troy.bat or troy.cmd in the folder a session starts in is started first."

// HookFor is the session-start hook for this system that runs binary, and reads database
// when that is not empty (made absolute here: the hook runs in whatever folder a session
// starts in).
//
// On macOS and Linux the hook is the string `<binary> [--db <database>] context --quiet`
// with each path single-quoted for the shell when it needs it, as the Swift version writes it.
//
// On Windows the client picks the shell (Git Bash, PowerShell or cmd), so the string must run
// in all of them. Paths are written with forward slashes. A path that needs no quoting is
// written bare. Otherwise: with exec true (Claude Code, which runs a hook with `args` without
// a shell) the hook is the exec form with the path as it is. Else, in this order: the path's
// 8.3 short name when that needs no quoting; the path in double quotes when cmd keeps them,
// which Git Bash and cmd run and PowerShell does not (Hook.Note says so); the bare name `troy`
// when `troy` on PATH is this binary (Hook.Note says what cmd looks at first). A database path
// is written bare, by its short name, or in double quotes (not after a quoted binary: cmd would
// take off the first and the last quote of the line). Anything else is an error.
func (s *System) HookFor(binary, database string, exec bool) (Hook, error) {
	return s.hookWith(binary, database, exec, startSpec.words)
}

// TrailHookFor is the session-trail hook for this system that runs binary: the same forms as
// HookFor, with `trail --quiet`. Connecting writes it once for each of TrailEvents.
func (s *System) TrailHookFor(binary string, exec bool) (Hook, error) {
	return s.hookWith(binary, "", exec, trailSpec("").words)
}

// hookWith is HookFor with the words after the binary.
func (s *System) hookWith(binary, database string, exec bool, words []string) (Hook, error) {
	tail := strings.Join(words, " ")
	if s.OS != "windows" {
		selection := ""
		if database != "" {
			selection = " --db " + quotePOSIX(s.absolute(database))
		}
		return Hook{Command: quotePOSIX(binary) + selection + " " + tail}, nil
	}
	forward := toForward(binary)
	var databaseForward string
	if database != "" {
		database = s.absolute(database)
		databaseForward = toForward(database)
	}
	if windowsBare(forward) && (database == "" || windowsBare(databaseForward)) {
		return Hook{Command: windowsLine(forward, databaseForward, tail)}, nil
	}
	if exec {
		args := append([]string(nil), words...)
		if database != "" {
			args = append([]string{"--db", database}, words...)
		}
		return Hook{Command: binary, Args: args}, nil
	}
	note := ""
	word := forward
	quoted := false
	if !windowsBare(forward) {
		if short := toForward(s.shortName(binary)); short != "" && windowsBare(short) {
			word = short
		} else if windowsQuotable(forward) {
			word = `"` + forward + `"`
			quoted = true
			note = windowsQuotedNote
		} else if s.troyOnPathIs(binary) {
			word = "troy"
			note = windowsBareNameNote
		} else {
			return Hook{}, failure("the troy binary's path (" + binary + ") has characters that no shell a client may run the hook in takes as they are. Put troy on PATH and connect again.")
		}
	}
	databaseWord := databaseForward
	if database != "" && !windowsBare(databaseForward) {
		if short := toForward(s.shortName(database)); short != "" && windowsBare(short) {
			databaseWord = short
		} else if !quoted && !strings.ContainsAny(databaseForward, "\"$`%!\r\n") {
			databaseWord = `"` + databaseForward + `"`
		} else {
			return Hook{}, failure("the database path (" + database + ") has characters that no shell a client may run the hook in takes as they are.")
		}
	}
	return Hook{Command: windowsLine(word, databaseWord, tail), Note: note}, nil
}

func toForward(path string) string { return strings.ReplaceAll(path, `\`, "/") }

// shortName is the 8.3 short name of a path on this machine (Windows only), or "".
func (s *System) shortName(path string) string {
	if s.shortNames != nil {
		return s.shortNames(path)
	}
	if s.OS != runtime.GOOS {
		return ""
	}
	return shortPathName(path)
}

func windowsLine(binary, database, tail string) string {
	if database == "" {
		return binary + " " + tail
	}
	return binary + " --db " + database + " " + tail
}

// troyOnPathIs reports whether `troy`, looked up on PATH as a shell would, is binary.
func (s *System) troyOnPathIs(binary string) bool {
	found := s.lookPath("troy")
	return found != "" && s.sameFile(found, binary)
}

// sameHook is the test adding uses to leave a hook of Troy's own alone that already runs
// binary in another form this package writes (Windows), so that a hook Codex was told to
// trust keeps its exact command. The one exception is a path in double quotes when the new hook
// needs none (troy is on PATH now): that one runs in fewer shells, so it is updated. On macOS
// and Linux only the identical command counts, as in the Swift version.
func (s *System) sameHook(binary string, hook Hook) func(Hook) bool {
	if s.OS != "windows" {
		return nil
	}
	return func(existing Hook) bool {
		if !existing.IsExec() && strings.HasPrefix(existing.Command, `"`) && hook.Note == "" {
			return false
		}
		executable := existing.Command
		if existing.IsExec() {
			if len(existing.Args) != 2 {
				return false
			}
		} else {
			words := hookWords(existing.Command)
			if len(words) == 0 {
				return false
			}
			executable = words[0]
		}
		if executable == "troy" {
			return s.troyOnPathIs(binary)
		}
		return s.sameFile(executable, binary)
	}
}

// SessionStartHook is the hooks file `troy guide --hook` prints for this system: the hook for
// binary, reading database when that is not empty. It is the string form on every system,
// because the same text goes to Claude Code and to Codex. The note is for the person, or empty.
func (s *System) SessionStartHook(binary, database string) (document, note string, err error) {
	hook, err := s.HookFor(binary, database, false)
	if err != nil {
		return "", "", err
	}
	return hook.Document(), hook.Note, nil
}

// SessionStartHook is Current().SessionStartHook: the hooks file `troy guide --hook` prints.
func SessionStartHook(binary, database string) (document, note string, err error) {
	return Current().SessionStartHook(binary, database)
}
