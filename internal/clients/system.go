package clients

import (
	"github.com/sjk0503/troy/internal/core"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// Failure is an error whose text is meant for the person: it says what happened and, where
// there is one, what to do instead. It is the Swift MCPClients.Failure.
type Failure struct {
	Description string
}

func (f *Failure) Error() string { return f.Description }

func failure(text string) error { return &Failure{Description: text} }

// System is the machine Troy registers with clients on: its operating system, the person's
// home folder and the environment. Everything that depends on them goes through a System, so
// tests can describe any of the three systems on any of them, and never touch the real home
// folder.
type System struct {
	// OS is a GOOS value: "darwin", "linux" or "windows".
	OS string
	// Home is the person's home folder.
	Home string
	// Env is the environment, by name. On Windows names are matched without regard to case,
	// as Windows matches them.
	Env map[string]string
	// LoginShell lets the System ask the person's login shell (macOS and Linux) for a tool the
	// usual folders do not have, for CLAUDE_CONFIG_DIR and CODEX_HOME when the environment lacks
	// them, and run the clients' tools through it. An app started from Finder or a desktop
	// launcher gets a short PATH and no shell profile; the client's own command, typed into a
	// terminal, has both.
	LoginShell bool
	// Timeout bounds every command run. Zero means 30 seconds.
	Timeout time.Duration

	shellOnce sync.Once
	shellEnv  map[string]string
	// prober replaces the file system for the lookups Files makes; nil means the disk.
	prober prober
	// shortNames replaces Windows' 8.3 short names (tests); nil means asking Windows.
	shortNames func(string) string
}

var (
	currentOnce sync.Once
	current     *System
)

// Current is the System this process runs on, with its own environment and the login shell.
func Current() *System {
	currentOnce.Do(func() {
		current = &System{OS: runtime.GOOS, Home: homeFolder(), LoginShell: runtime.GOOS != "windows"}
		env := map[string]string{}
		for _, pair := range os.Environ() {
			if equals := strings.IndexByte(pair, '='); equals > 0 {
				env[pair[:equals]] = pair[equals+1:]
			}
		}
		current.Env = env
	})
	return current
}

// homeFolder is the person's home folder: $HOME (%USERPROFILE%), else the user database, as
// NSHomeDirectory reads it. Empty when neither knows it; then no file under `~` is used.
func homeFolder() string {
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return home
	}
	if account, err := user.Current(); err == nil && account.HomeDir != "" {
		return account.HomeDir
	}
	return ""
}

// place is the file a path names, with `~` expanded. A path that is not absolute then (the
// home folder is not known, or the path was relative) is refused: taken from the current
// folder it would be another program's project settings.
func (s *System) place(path string) (string, error) {
	expanded := s.expand(path)
	if !isAbsoluteOn(s.OS, expanded) {
		return "", failure(path + " is not a full path (the home folder is not known), so Troy will not use it.")
	}
	return expanded, nil
}

// getenv is the value of an environment variable, or "".
func (s *System) getenv(name string) string {
	return lookupEnv(s.OS, s.Env, name)
}

func lookupEnv(goos string, env map[string]string, name string) string {
	if value, ok := env[name]; ok {
		return value
	}
	if goos == "windows" {
		for key, value := range env {
			if strings.EqualFold(key, name) {
				return value
			}
		}
	}
	return ""
}

// environ is the environment as a list for a child process.
func (s *System) environ() []string {
	list := make([]string, 0, len(s.Env))
	for key, value := range s.Env {
		if !core.IsSecretVariable(key) {
			list = append(list, key+"="+value)
		}
	}
	return list
}

func (s *System) timeout() time.Duration {
	if s.Timeout > 0 {
		return s.Timeout
	}
	return 30 * time.Second
}

// separator is the path separator of the System's operating system.
func (s *System) separator() string {
	if s.OS == "windows" {
		return `\`
	}
	return "/"
}

// join puts path parts together with the System's separator. It does not clean them, so a
// path keeps the spelling the person gave it (a `~` stays a `~`).
func (s *System) join(parts ...string) string {
	sep := s.separator()
	out := ""
	for _, part := range parts {
		if part == "" {
			continue
		}
		if out == "" {
			out = part
			continue
		}
		if strings.HasSuffix(out, sep) || strings.HasSuffix(out, "/") {
			out += part
		} else {
			out += sep + part
		}
	}
	return out
}

// expand replaces a leading `~` with the home folder.
func (s *System) expand(path string) string {
	if path == "~" {
		return s.Home
	}
	if strings.HasPrefix(path, "~/") || (s.OS == "windows" && strings.HasPrefix(path, `~\`)) {
		return s.join(s.Home, path[2:])
	}
	return path
}

// absolute is the path of a file the person named, with the tilde expanded and a relative path
// taken from the current folder.
func (s *System) absolute(path string) string {
	path = s.expand(path)
	if s.OS == runtime.GOOS {
		if absolute, err := filepath.Abs(path); err == nil {
			return absolute
		}
		return path
	}
	return path
}

// sameFile reports whether two paths name the same file: the same text, on Windows without
// regard to case or to the kind of slash, or the same file on disk.
func (s *System) sameFile(a, b string) bool {
	if a == b {
		return true
	}
	if s.OS == "windows" {
		normal := func(p string) string { return strings.ToLower(strings.ReplaceAll(p, "/", `\`)) }
		if normal(a) == normal(b) {
			return true
		}
	}
	if s.OS != runtime.GOOS {
		return false
	}
	first, err := os.Stat(a)
	if err != nil {
		return false
	}
	second, err := os.Stat(b)
	return err == nil && os.SameFile(first, second)
}

// folderFromEnv is a folder named in the environment, without a separator at its end. Empty
// when the variable is not set or blank.
func (s *System) folderFromEnv(env map[string]string, name string) string {
	custom := trimHorizontal(lookupEnv(s.OS, env, name))
	if custom == "" {
		return ""
	}
	if len(custom) > 1 && (strings.HasSuffix(custom, "/") || (s.OS == "windows" && strings.HasSuffix(custom, `\`))) {
		custom = custom[:len(custom)-1]
	}
	return custom
}

// fileExists reports whether something is at path (following links).
func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
