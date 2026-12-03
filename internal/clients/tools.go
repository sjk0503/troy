package clients

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// DefaultBinary is the `troy` binary other programs should start: the running executable when
// it is called troy (troy.exe on Windows), with links resolved; otherwise `troy` found the way
// Locate finds a tool; otherwise the bare name.
func DefaultBinary() string {
	s := Current()
	if executable, err := os.Executable(); err == nil {
		name := filepath.Base(executable)
		if name == "troy" || (s.OS == "windows" && strings.EqualFold(name, "troy.exe")) {
			if resolved, err := filepath.EvalSymlinks(executable); err == nil {
				return resolved
			}
			return executable
		}
	}
	if found := s.Locate("troy"); found != "" {
		return found
	}
	return "troy"
}

// extraFolders are the usual install folders of command line tools, looked at after PATH:
// an app started from Finder or a desktop launcher gets a short PATH. On macOS they are the
// Swift version's list.
func (s *System) extraFolders() []string {
	var absolute []string
	for _, folder := range s.usualFolders() {
		// Without a home folder some are relative, and a tool is never taken from the current folder.
		if isAbsoluteOn(s.OS, folder) {
			absolute = append(absolute, folder)
		}
	}
	return absolute
}

func (s *System) usualFolders() []string {
	home := s.Home
	switch s.OS {
	case "windows":
		roaming := s.knownFolder(s.Env, "APPDATA", "AppData", "Roaming")
		local := s.knownFolder(s.Env, "LOCALAPPDATA", "AppData", "Local")
		folders := []string{
			s.join(home, ".local", "bin"),                         // Claude Code's native installer
			s.join(roaming, "npm"),                                // npm install -g
			s.join(local, "Microsoft", "WinGet", "Links"),         // winget portable packages
			s.join(local, "Programs", "Microsoft VS Code", "bin"), // VS Code user install
		}
		if programs := s.getenv("ProgramFiles"); programs != "" {
			folders = append(folders, s.join(programs, "Microsoft VS Code", "bin"))
		}
		return folders
	case "darwin":
		return []string{
			home + "/.local/bin", home + "/.claude/local", "/opt/homebrew/bin", "/usr/local/bin",
			home + "/.bun/bin", home + "/.volta/bin", home + "/.npm-global/bin", "/usr/bin", "/bin",
		}
	default:
		return []string{
			home + "/.local/bin", home + "/.claude/local", "/home/linuxbrew/.linuxbrew/bin", "/usr/local/bin",
			home + "/.bun/bin", home + "/.volta/bin", home + "/.npm-global/bin", "/usr/bin", "/bin", "/snap/bin",
		}
	}
}

// pathFolders are the folders on PATH, in order. Relative entries are skipped: a tool is never
// taken from the current folder.
func (s *System) pathFolders() []string {
	separator := ":"
	if s.OS == "windows" {
		separator = ";"
	}
	var folders []string
	for _, folder := range strings.Split(s.getenv("PATH"), separator) {
		folder = strings.Trim(folder, `"`)
		if folder != "" && isAbsoluteOn(s.OS, folder) {
			folders = append(folders, folder)
		}
	}
	return folders
}

// pathExtensions are the extensions Windows tries for a bare command name, from PATHEXT.
func (s *System) pathExtensions() []string {
	value := s.getenv("PATHEXT")
	if value == "" {
		value = ".COM;.EXE;.BAT;.CMD"
	}
	var extensions []string
	for _, extension := range strings.Split(value, ";") {
		if extension = strings.TrimSpace(extension); extension != "" {
			if !strings.HasPrefix(extension, ".") {
				extension = "." + extension
			}
			extensions = append(extensions, strings.ToLower(extension))
		}
	}
	return extensions
}

// executableIn is tool in folder when it is a program there, or "". On Windows a name without
// an extension is tried with each of PATHEXT, in that order, as cmd does.
func (s *System) executableIn(folder, tool string) string {
	candidate := s.join(folder, tool)
	if s.OS != "windows" {
		if isExecutableFile(candidate) {
			return candidate
		}
		return ""
	}
	extensions := s.pathExtensions()
	if extension := strings.ToLower(filepath.Ext(tool)); extension != "" {
		for _, known := range extensions {
			if known == extension && isRegularFile(candidate) {
				return candidate
			}
		}
		return ""
	}
	for _, extension := range extensions {
		if isRegularFile(candidate + extension) {
			return candidate + extension
		}
	}
	return ""
}

func isRegularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func isExecutableFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0
}

func hasSeparator(goos, tool string) bool {
	return strings.Contains(tool, "/") || (goos == "windows" && strings.Contains(tool, `\`))
}

// lookPath is tool as a shell would find it on PATH, or "".
func (s *System) lookPath(tool string) string {
	for _, folder := range s.pathFolders() {
		if found := s.executableIn(folder, tool); found != "" {
			return found
		}
	}
	return ""
}

// Locate is the absolute path of a command line tool, or "". It looks on PATH and in the
// usual install folders, then (macOS and Linux, with LoginShell) asks the person's login shell.
// On Windows it follows PATH and PATHEXT, so a tool may be a real `.exe` or an npm `.cmd` shim.
func (s *System) Locate(tool string) string {
	if tool == "" || hasSeparator(s.OS, tool) {
		if tool != "" && ((s.OS == "windows" && isRegularFile(tool)) || (s.OS != "windows" && isExecutableFile(tool))) {
			return tool
		}
		return ""
	}
	if found := s.lookPath(tool); found != "" {
		return found
	}
	for _, folder := range s.extraFolders() {
		if found := s.executableIn(folder, tool); found != "" {
			return found
		}
	}
	if !s.LoginShell || s.OS == "windows" {
		return ""
	}
	status, output, err := s.loginShell("command -v " + quotePOSIX(tool))
	if err != nil || status != 0 {
		return ""
	}
	lines := splitLines(output)
	if len(lines) == 0 {
		return ""
	}
	line := lines[len(lines)-1]
	if strings.HasPrefix(line, "/") && isExecutableFile(line) {
		return line
	}
	return ""
}

// loginShellPath is the person's shell: $SHELL when it is a program, else zsh on macOS and
// bash, then sh, on Linux.
func (s *System) loginShellPath() string {
	if shell := s.getenv("SHELL"); shell != "" && isExecutableFile(shell) {
		return shell
	}
	if s.OS == "darwin" {
		return "/bin/zsh"
	}
	if isExecutableFile("/bin/bash") {
		return "/bin/bash"
	}
	return "/bin/sh"
}

// loginShell runs a command through `$SHELL -lic`, with output and errors together.
func (s *System) loginShell(command string) (int, string, error) {
	return s.execute(exec.Command(s.loginShellPath(), "-lic", command))
}

// execute runs cmd with the System's environment and time limit, and returns its exit status
// and its output and errors together.
func (s *System) execute(cmd *exec.Cmd) (int, string, error) {
	var output bytes.Buffer
	cmd.Stdout = &output
	cmd.Stderr = &output
	cmd.Stdin = nil
	if cmd.Env == nil {
		cmd.Env = s.environ()
	}
	cmd.WaitDelay = time.Second
	if err := cmd.Start(); err != nil {
		return 0, "", err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	timer := time.NewTimer(s.timeout())
	defer timer.Stop()
	select {
	case err := <-done:
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return exit.ExitCode(), output.String(), nil
		}
		if err != nil && !errors.Is(err, exec.ErrWaitDelay) {
			return 0, output.String(), err
		}
		return 0, output.String(), nil
	case <-timer.C:
		_ = cmd.Process.Kill()
		<-done
		return 0, "", failure("The command did not finish within " + strconv.Itoa(int(s.timeout()/time.Second)) + " seconds.")
	}
}

// run runs a client's command line tool, argv[0] being its name.
//
// On macOS and Linux it runs through the login shell (with LoginShell), so tools that need
// the person's PATH (node, for example) start; the line is built from words each quoted for a
// POSIX shell. On Windows a real program (.exe, .com) is started directly. A batch file (an
// npm .cmd shim) runs through cmd.exe, which parses its own command line: it is run only when
// every argument can be quoted for cmd without a doubt, and otherwise the reply gives the
// exact command to run by hand.
func (s *System) run(argv []string) error {
	if len(argv) == 0 {
		return failure("Nothing to run.")
	}
	tool := argv[0]
	path := s.Locate(tool)
	if path == "" {
		return failure("The command \"" + tool + "\" was not found. Install it, or " + byHand(s.OS, argv))
	}
	var cmd *exec.Cmd
	switch {
	case s.OS == "windows":
		extension := strings.ToLower(filepath.Ext(path))
		switch extension {
		case ".exe", ".com":
			cmd = exec.Command(path, argv[1:]...)
		case ".cmd", ".bat":
			line, err := batchCommandLine(path, argv[1:])
			if err != nil {
				return failure("\"" + tool + "\" is a batch file (" + path + "), and these arguments cannot be passed to one safely. R" + byHand(s.OS, argv)[1:])
			}
			cmd = s.batchCommand(line)
		default:
			return failure("\"" + tool + "\" (" + path + ") is not a program Troy can start. R" + byHand(s.OS, argv)[1:])
		}
	case s.LoginShell:
		words := make([]string, len(argv))
		for i, word := range argv {
			words[i] = quotePOSIX(word)
		}
		status, output, err := s.loginShell(strings.Join(words, " "))
		return exitFailure(tool, status, output, err)
	default:
		cmd = exec.Command(path, argv[1:]...)
	}
	status, output, err := s.execute(cmd)
	return exitFailure(tool, status, output, err)
}

func exitFailure(tool string, status int, output string, err error) error {
	if err != nil {
		var known *Failure
		if errors.As(err, &known) {
			return err
		}
		return failure("\"" + tool + "\" could not be started: " + err.Error())
	}
	if status == 0 {
		return nil
	}
	detail := strings.TrimSpace(output)
	text := "\"" + tool + "\" exited with status " + strconv.Itoa(status) + "."
	if detail != "" {
		text += "\n" + lastRunes(detail, 600)
	}
	return failure(text)
}

func lastRunes(text string, count int) string {
	if utf8.RuneCountInString(text) <= count {
		return text
	}
	runes := []rune(text)
	return string(runes[len(runes)-count:])
}

// batchCommandLine is the command line cmd.exe gets to run the batch file path with args:
// `/d /v:off /s /c ""<path>" "<arg>" ..."`. With /s cmd takes off the outer pair of quotes and
// runs the rest as it stands; every word is in double quotes, so spaces, parentheses, `&`, `|`,
// `<`, `>` and `^` are plain text to cmd. A backslash run before a closing quote is doubled, so
// the program the batch file starts (node, through `%*`) reads the word back exactly.
// Characters cmd expands or ends a word at even inside quotes (`"`, `%`, `!`, line breaks) have
// no safe spelling, and a word holding one is refused.
func batchCommandLine(path string, args []string) (string, error) {
	words := append([]string{path}, args...)
	quoted := make([]string, len(words))
	for i, word := range words {
		if strings.ContainsAny(word, "\"%!\r\n\x00") {
			return "", errors.New("unsafe argument for a batch file")
		}
		trailing := len(word) - len(strings.TrimRight(word, `\`))
		quoted[i] = `"` + word + strings.Repeat(`\`, trailing) + `"`
	}
	return `/d /v:off /s /c "` + strings.Join(quoted, " ") + `"`, nil
}

// comspec is cmd.exe's path.
func (s *System) comspec() string {
	if comspec := s.getenv("ComSpec"); comspec != "" {
		return comspec
	}
	root := s.getenv("SystemRoot")
	if root == "" {
		root = `C:\Windows`
	}
	return s.join(root, "System32", "cmd.exe")
}

// clientEnvironment is the process environment, with the folders a client may be pointed at
// taken from the login shell where this process does not have them. An app started from
// Finder does not see what a shell profile exports, while the client's own command, which
// runs through that shell, does: without this the server would be registered in one profile
// and the hook written into another. Asked once per System.
func (s *System) clientEnvironment() map[string]string {
	s.shellOnce.Do(func() {
		environment := map[string]string{}
		for key, value := range s.Env {
			environment[key] = value
		}
		s.shellEnv = environment
		if !s.LoginShell || s.OS == "windows" {
			return
		}
		var names []string
		for _, name := range []string{"CLAUDE_CONFIG_DIR", "CODEX_HOME"} {
			if environment[name] == "" {
				names = append(names, name)
			}
		}
		if len(names) == 0 {
			return
		}
		var script []string
		for _, name := range names {
			script = append(script, "printf 'TROYENV "+name+"=%s\\n' \"${"+name+"-}\"")
		}
		status, output, err := s.loginShell(strings.Join(script, "; "))
		if err != nil || status != 0 {
			return
		}
		for _, line := range splitLines(output) {
			if !strings.HasPrefix(line, "TROYENV ") {
				continue
			}
			pair := strings.TrimPrefix(line, "TROYENV ")
			equals := strings.IndexByte(pair, '=')
			if equals < 0 {
				continue
			}
			if value := pair[equals+1:]; value != "" {
				environment[pair[:equals]] = value
			}
		}
	})
	return s.shellEnv
}
