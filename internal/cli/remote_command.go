package cli

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/sjk0503/troy/internal/core"
	"github.com/sjk0503/troy/internal/mcp"
	"github.com/sjk0503/troy/internal/remote"
)

// minimumKeyLength is the shortest owner key a server accepts (docs/REMOTE.md).
const minimumKeyLength = 32

// newSessionsNote is said after every change of where Troy keeps its records.
const newSessionsNote = "AI sessions that are running keep what they started with; new sessions use this."

// hookRemoteWait is how long the session-start hook waits for the server, all told.
const hookRemoteWait = 8 * time.Second

// activeRemote is the remote this run uses: one is set, and no local database was asked for
// with `--db` or `$TROY_DB`, which always keep the local database.
func activeRemote(context Context) (remote.Settings, bool, error) {
	if context.DB != nil || os.Getenv("TROY_DB") != "" {
		return remote.Settings{}, false, nil
	}
	settings, err := remote.Load()
	if err != nil {
		return remote.Settings{}, false, err
	}
	return settings, settings.Active(), nil
}

// appRemote is the remote `troy ui` and `troy app` show: as activeRemote, except that a `--db`
// naming the default database does not keep them local. Their login entry and their start in
// the background name the database so (`troy --db <default> app --no-open`), and they are the
// app of this machine, which shows what its agents use.
func appRemote(context Context) (remote.Settings, bool, error) {
	if os.Getenv("TROY_DB") != "" {
		return remote.Settings{}, false, nil
	}
	if context.DB != nil && !isDefaultDatabase(*context.DB) {
		return remote.Settings{}, false, nil
	}
	settings, err := remote.Load()
	if err != nil {
		return remote.Settings{}, false, err
	}
	return settings, settings.Active(), nil
}

// isDefaultDatabase reports whether path names the default database of this machine (with
// TROY_DB unset).
func isDefaultDatabase(path string) bool {
	absolute := func(path string) string {
		path = core.ExpandTilde(path)
		if resolved, err := filepath.Abs(path); err == nil {
			return resolved
		}
		return filepath.Clean(path)
	}
	return core.SamePath(absolute(path), absolute(core.DefaultPath()))
}

// readsLocalDatabase are the commands that read the local database whatever remote is set.
// `ui` and `app` show the remote (appRemote).
var readsLocalDatabase = map[string]bool{
	"now": true, "search": true, "read": true, "projects": true, "export": true, "backup": true,
	"stats": true,
}

// noteRemote says on the standard error that a command reads the local database although a
// remote is set. Anything wrong with the settings is left for the commands that need them.
func noteRemote(console *Console, command string, context Context) {
	if !readsLocalDatabase[command] {
		return
	}
	if settings, active, err := activeRemote(context); err == nil && active {
		console.Err("Troy is set to the remote server " + settings.Host() + "; this command reads the local database, which the remote does not update.")
	}
}

// runBridge is `troy mcp` with a remote set.
func runBridge(settings remote.Settings, console *Console) {
	client := remote.NewClient(settings, mcp.CurrentDirectory(), core.HomeDir(), os.Getenv("TROY_AGENT"))
	(&remote.Bridge{Client: client, Log: console.stderr}).Run(console.In, console.Stdout)
}

// remoteHookText is what the session-start hook prints with a remote set: the server's
// troy_context for this machine's place, framed as the local hook frames it. Empty on any
// failure.
func remoteHookText(settings remote.Settings, project string, maxChars *int) string {
	if strings.TrimSpace(project) == "" {
		project = os.Getenv("TROY_PROJECT")
	}
	arguments := map[string]any{"max_chars": mcp.SessionStartDefaultChars}
	if maxChars != nil {
		arguments["max_chars"] = *maxChars
	}
	if strings.TrimSpace(project) != "" {
		arguments["project"] = strings.TrimSpace(project)
	}
	text, err := remote.ToolText(settings, mcp.CurrentDirectory(), core.HomeDir(), "troy-hook", "troy_context", arguments, hookRemoteWait)
	text = strings.TrimSpace(text)
	if err != nil || text == "" {
		return ""
	}
	if !strings.HasPrefix(text, mcp.SessionStartLine) {
		text = mcp.SessionStartLine + "\n" + text
	}
	return text
}

var remoteCommand = Command{
	Name: "remote", Synopsis: "set <url> | new-key | set-key | key (--env-file <file> | --copy) | status | off | on | forget",
	Summary: "Use a Troy server instead of the local database (docs/REMOTE.md). set <url> names the server (https; http only for this machine) and uses it. new-key makes an owner key and keeps it here; set-key reads one from standard input. key --env-file writes TROY_OWNER_KEY=<key> to a file for the server's settings, key --copy puts the key on the clipboard. status checks the address and the key. off goes back to the local database and keeps the address and the key; on uses them again; forget deletes them. Nothing is moved between the local database and the server. The key is never printed. $TROY_REMOTE and $TROY_REMOTE_KEY override the saved settings. --db or $TROY_DB keeps a command on that local database; only 'troy ui' and 'troy app' with --db naming the default database still follow these settings, as does the app's own switch in its settings.",
	Flags:   []string{"copy"}, Options: []string{"env-file"},
	Run: func(parsed Parsed, console *Console, _ Context) (int, error) {
		if len(parsed.Positionals) == 0 {
			return 0, &UsageError{Message: "remote needs set, new-key, set-key, key, status, off, on or forget."}
		}
		action, rest := parsed.Positionals[0], parsed.Positionals[1:]
		if action != "key" && (parsed.Flags["copy"] || parsed.Options["env-file"] != "") {
			return 0, &UsageError{Message: "--copy and --env-file belong to 'remote key'."}
		}
		takes := func(count int) error {
			if len(rest) != count {
				return &UsageError{Message: fmt.Sprintf("remote %s takes %d argument%s.", action, count, plural(count))}
			}
			return nil
		}
		switch action {
		case "set":
			if err := takes(1); err != nil {
				return 0, err
			}
			address, err := remote.NormalizeURL(rest[0])
			if err != nil {
				return 0, &Failure{Message: err.Error()}
			}
			settings, err := remote.ReadFile()
			if err != nil {
				return 0, err
			}
			settings.URL, settings.Off = address, false
			if err := remote.Save(settings); err != nil {
				return 0, &Failure{Message: "cannot save the settings: " + reason(err)}
			}
			console.Out("Troy now uses the server " + address + ". " + newSessionsNote)
			if settings.Key == "" {
				console.Out("Next: 'troy remote new-key' (the first machine) or 'troy remote set-key' (another machine).")
			}
			return 0, nil
		case "new-key":
			if err := takes(0); err != nil {
				return 0, err
			}
			key, err := remote.NewKey()
			if err != nil {
				return 0, err
			}
			settings, err := remote.ReadFile()
			if err != nil {
				return 0, err
			}
			settings.Key = key
			if err := remote.Save(settings); err != nil {
				return 0, &Failure{Message: "cannot save the settings: " + reason(err)}
			}
			console.Out("Made a new owner key and kept it on this machine. Give it to the server with 'troy remote key --env-file <file>' or 'troy remote key --copy' (TROY_OWNER_KEY); a server that has another key refuses this machine until then.")
			return 0, nil
		case "set-key":
			if err := takes(0); err != nil {
				return 0, err
			}
			line, _ := bufio.NewReaderSize(console.In, 4096).ReadString('\n')
			key := strings.TrimSpace(line)
			if len(key) < minimumKeyLength {
				return 0, &Failure{Message: fmt.Sprintf("the owner key must be at least %d characters; write it on standard input, one line.", minimumKeyLength)}
			}
			settings, err := remote.ReadFile()
			if err != nil {
				return 0, err
			}
			settings.Key = key
			if err := remote.Save(settings); err != nil {
				return 0, &Failure{Message: "cannot save the settings: " + reason(err)}
			}
			console.Out("Kept the owner key on this machine.")
			return 0, nil
		case "key":
			return 0, remoteKey(parsed, rest, console)
		case "status":
			if err := takes(0); err != nil {
				return 0, err
			}
			return remoteStatus(console)
		case "off":
			if err := takes(0); err != nil {
				return 0, err
			}
			settings, err := remote.ReadFile()
			if err != nil {
				return 0, err
			}
			if settings.URL != "" && !settings.Off {
				settings.Off = true
				if err := remote.Save(settings); err != nil {
					return 0, &Failure{Message: "cannot save the settings: " + reason(err)}
				}
			}
			console.Out("Troy uses the local database again. " + newSessionsNote)
			if settings.URL != "" {
				console.Out("The server's address and the owner key stay saved: 'troy remote on' uses them again, 'troy remote forget' deletes them.")
			}
			if os.Getenv(remote.AddressVariable) != "" {
				console.Out("$" + remote.AddressVariable + " is still set in this environment and keeps the remote on.")
			}
			return 0, nil
		case "on":
			if err := takes(0); err != nil {
				return 0, err
			}
			settings, err := remote.ReadFile()
			if err != nil {
				return 0, err
			}
			if settings.URL == "" {
				return 0, &Failure{Message: "no server is saved; run 'troy remote set <url>'."}
			}
			if settings.Off {
				settings.Off = false
				if err := remote.Save(settings); err != nil {
					return 0, &Failure{Message: "cannot save the settings: " + reason(err)}
				}
			}
			console.Out("Troy now uses the server " + settings.URL + ". " + newSessionsNote)
			if settings.Key == "" {
				console.Out("Next: 'troy remote new-key' (the first machine) or 'troy remote set-key' (another machine).")
			}
			return 0, nil
		case "forget":
			if err := takes(0); err != nil {
				return 0, err
			}
			if err := remote.Remove(); err != nil {
				return 0, &Failure{Message: "cannot remove the settings: " + reason(err)}
			}
			console.Out("Deleted the server's address and the owner key from this machine; Troy uses the local database. " + newSessionsNote)
			if os.Getenv(remote.AddressVariable) != "" {
				console.Out("$" + remote.AddressVariable + " is still set in this environment and keeps the remote on.")
			}
			return 0, nil
		}
		return 0, &UsageError{Message: fmt.Sprintf("unknown action '%s'. Actions: set, new-key, set-key, key, status, off, on, forget.", action)}
	},
}

// savedKey is the owner key in force: the file's, or $TROY_REMOTE_KEY.
func savedKey() (string, error) {
	settings, err := remote.ReadFile()
	if err != nil {
		return "", err
	}
	if key := strings.TrimSpace(os.Getenv(remote.KeyVariable)); key != "" {
		return key, nil
	}
	if settings.Key == "" {
		return "", &Failure{Message: "there is no owner key on this machine; run 'troy remote new-key' or 'troy remote set-key'."}
	}
	return settings.Key, nil
}

func remoteKey(parsed Parsed, rest []string, console *Console) error {
	if len(rest) != 0 {
		return &UsageError{Message: "remote key takes no argument; use --env-file <file> or --copy."}
	}
	file, copying := parsed.Options["env-file"], parsed.Flags["copy"]
	if (file == "") == !copying {
		return &UsageError{Message: "remote key needs exactly one of --env-file <file> and --copy."}
	}
	key, err := savedKey()
	if err != nil {
		return err
	}
	if copying {
		if err := copyToClipboard(key); err != nil {
			return &Failure{Message: "cannot copy: " + err.Error()}
		}
		console.Out("Copied")
		return nil
	}
	path := core.ExpandTilde(file)
	if _, err := os.Lstat(path); err == nil {
		return &Failure{Message: path + " exists already; --env-file never overwrites a file. Name a new file, or remove this one."}
	}
	if err := remote.WriteOwnerOnly(path, []byte("TROY_OWNER_KEY="+key+"\n")); err != nil {
		return &Failure{Message: "cannot write " + path + ": " + reason(err)}
	}
	console.Out("Wrote " + path + " (readable by you only).")
	return nil
}

func remoteStatus(console *Console) (int, error) {
	settings, err := remote.Load()
	if err != nil {
		return 0, &Failure{Message: err.Error()}
	}
	if !settings.Active() {
		if saved, err := remote.ReadFile(); err == nil && saved.URL != "" && saved.Off {
			console.Out("The remote " + saved.URL + " is off; Troy uses the local database ('troy remote on' uses the server again).")
			return 0, nil
		}
		console.Out("No remote is set; Troy uses the local database.")
		return 0, nil
	}
	status := remote.Check(settings)
	yes := func(ok bool, yes, no string) string {
		if ok {
			return yes
		}
		return no
	}
	console.Out("server:    " + settings.URL)
	console.Out("reachable: " + yes(status.Reachable, "yes", "no"))
	if status.Reachable {
		console.Out("key:       " + yes(status.KeyAccepted, "accepted", yes(settings.Key == "", "not set", "refused")))
	}
	if status.Version != "" {
		console.Out("version:   " + status.Version)
	}
	if status.Problem != "" {
		console.Out("problem:   " + status.Problem)
		return 1, nil
	}
	return 0, nil
}

// clipboardCommands are the programs that take text on their standard input and put it on the
// clipboard, in the order tried, for a system.
func clipboardCommands(system string) [][]string {
	switch system {
	case "darwin":
		return [][]string{{"pbcopy"}}
	case "windows":
		return [][]string{{"clip.exe"}}
	}
	return [][]string{{"wl-copy"}, {"xclip", "-selection", "clipboard"}, {"xsel", "--clipboard", "--input"}}
}

// copyToClipboard puts text on the clipboard; a variable, so that tests copy nowhere.
var copyToClipboard = func(text string) error {
	for _, command := range clipboardCommands(runtime.GOOS) {
		path, err := exec.LookPath(command[0])
		if err != nil {
			continue
		}
		process := exec.Command(path, command[1:]...)
		process.Env = core.WithoutSecrets(os.Environ())
		process.Stdin = strings.NewReader(text)
		process.Stdout, process.Stderr = io.Discard, io.Discard
		return process.Run()
	}
	return fmt.Errorf("no clipboard program found (%s)", clipboardCommands(runtime.GOOS)[0][0])
}
