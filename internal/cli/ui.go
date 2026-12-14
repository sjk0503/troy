package cli

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"time"

	"github.com/sjk0503/troy/internal/clients"
	"github.com/sjk0503/troy/internal/core"
	"github.com/sjk0503/troy/internal/mcp"
	"github.com/sjk0503/troy/internal/remote"
	"github.com/sjk0503/troy/internal/sessions"
	"github.com/sjk0503/troy/internal/usage"
	"github.com/sjk0503/troy/internal/web"
)

// The label the app writes with. A status change made in the app is the person's decision.
const appAgent = "app"

// How long a server started with --detach keeps running with no window open.
const detachedIdle = 10 * time.Minute

// uiCommand opens the app. It has no counterpart in the Swift version, whose app was a
// separate program: here the same binary serves the web app on this computer only.
var uiCommand = Command{
	Name: "ui", Synopsis: "[--port N] [--no-open] [--detach]",
	Summary: "Open the Troy app in your browser: what is in progress, the graph, records and settings. It runs a small server on this computer only, until you stop it (Ctrl+C). --detach starts it in the background, where it stops by itself some minutes after its window is closed.",
	Flags:   []string{"no-open", "detach"}, Options: []string{"port", "idle-exit"},
	Run: func(parsed Parsed, console *Console, context Context) (int, error) {
		port, err := portOption(parsed)
		if err != nil {
			return 0, err
		}
		idle := time.Duration(0)
		if given, err := parsed.Int("idle-exit"); err != nil {
			return 0, err
		} else if given != nil {
			if *given < 0 {
				return 0, &UsageError{Message: fmt.Sprintf("--idle-exit is a number of seconds, got %d.", *given)}
			}
			idle = time.Duration(*given) * time.Second
		}
		open := !parsed.Flags["no-open"]
		database := absoluteDatabase(context)
		upstream, err := appUpstream(context)
		if err != nil {
			return 0, err
		}

		// One server per database: a second `troy ui` shows the one that is running.
		if address, running := web.Running(database, upstreamAddress(upstream)); running {
			console.Out("Troy is already running at " + address)
			if open {
				if err := web.OpenBrowser(address); err != nil {
					console.Out("No browser could be opened. Open the address above in a browser on this machine.")
				}
			}
			return 0, nil
		}

		if parsed.Flags["detach"] {
			return startDetached(database, upstreamAddress(upstream), port, open, console)
		}
		return serve(database, upstream, port, open, idle, console)
	},
}

// portOption is --port: 0 when it is not given, for a free port.
func portOption(parsed Parsed) (int, error) {
	given, err := parsed.Int("port")
	if err != nil || given == nil {
		return 0, err
	}
	if *given < 1 || *given > 65535 {
		return 0, &UsageError{Message: fmt.Sprintf("--port must be between 1 and 65535, got %d.", *given)}
	}
	return *given, nil
}

// absoluteDatabase is the database the command line names, as an absolute path: the state
// file and a login item hold it so.
func absoluteDatabase(context Context) string {
	database := core.ExpandTilde(databasePath(context))
	if absolute, err := filepath.Abs(database); err == nil {
		database = absolute
	}
	return database
}

// serve runs the server in this process until it is interrupted or idle for too long. With an
// upstream (remote mode) it shows the records of that Troy server and opens no database.
func serve(database string, upstream *remote.API, port int, open bool, idle time.Duration, console *Console) (int, error) {
	options := web.Options{Version: mcp.Version, Port: port, Open: open, IdleExit: idle, Out: console.Stdout}
	if upstream != nil {
		options.Upstream, options.Database, options.Deps = upstream, database, machineDeps(database)
		console.Out("Showing the records of the Troy server " + upstream.Host() + ".")
	} else {
		store, err := core.Open(database, core.Options{Agent: appAgent})
		if err != nil {
			return 0, err
		}
		defer store.Close()
		options.Store, options.Deps = store, uiDeps(store, database)
	}

	ctx, stop := signal.NotifyContext(context.Background(), interruptSignals()...)
	defer stop()
	if err := web.Run(ctx, options); err != nil {
		return 0, &Failure{Message: err.Error()}
	}
	return 0, nil
}

// appUpstream is the Troy server `troy ui` and `troy app` show (appRemote), or nil for the local
// database. A remote without an owner key is an error that says what to do.
func appUpstream(context Context) (*remote.API, error) {
	settings, active, err := appRemote(context)
	if err != nil {
		return nil, &Failure{Message: err.Error()}
	}
	if !active {
		return nil, nil
	}
	api, err := remote.NewAPI(settings)
	if err != nil {
		return nil, &Failure{Message: "Troy is set to the remote server " + settings.Host() + ", but " + err.Error() + "."}
	}
	return api, nil
}

// upstreamAddress is the address of the Troy server an app shows, "" for the local database.
func upstreamAddress(upstream *remote.API) string {
	if upstream == nil {
		return ""
	}
	return upstream.Address()
}

// startDetached starts `troy ui` again as a process of its own, waits until that server
// answers, and returns. The new process opens the browser itself. remote is the address of the
// Troy server it shows ("" for the database), as the new process works it out itself.
func startDetached(database, remote string, port int, open bool, console *Console) (int, error) {
	arguments := []string{"--db", database, "ui", "--idle-exit", strconv.Itoa(int(detachedIdle / time.Second))}
	if port != 0 {
		arguments = append(arguments, "--port", strconv.Itoa(port))
	}
	if !open {
		arguments = append(arguments, "--no-open")
	}
	if err := spawnDetached(arguments); err != nil {
		return 0, &Failure{Message: "Cannot start Troy in the background: " + err.Error()}
	}

	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if address, running := web.Running(database, remote); running {
			console.Out("Troy is running in the background at " + address)
			console.Out("It stops by itself " + strconv.Itoa(int(detachedIdle/time.Minute)) + " minutes after its window is closed.")
			return 0, nil
		}
		time.Sleep(150 * time.Millisecond)
	}
	return 0, &Failure{Message: "Troy did not start in the background within 10 seconds. Run 'troy ui' without --detach to see why."}
}

// spawnDetached starts this program with arguments as a process of its own (see detach) and
// does not wait for it.
func spawnDetached(arguments []string) error {
	self, err := os.Executable()
	if err != nil {
		return fmt.Errorf("cannot find the troy program: %w", err)
	}
	command := exec.Command(self, arguments...)
	command.Env = core.WithoutSecrets(os.Environ())
	detach(command)
	if err := command.Start(); err != nil {
		return err
	}
	return command.Process.Release()
}

// uiDeps connects the server to the packages it does not know: the text agents read, the
// usage summary, and what machineDeps gives.
func uiDeps(store *core.Store, database string) web.Deps {
	registry := sessions.Open(database)
	runtime := mcp.NewRuntime(store, mcp.RuntimeOptions{HolderEnded: holderEnded(database)})
	deps := machineDeps(database)
	// With sessionStart: the lean state the session-start hook prints at a session's start.
	deps.Brief = func(projectID int64, sessionStart bool) (string, error) {
		return runtime.Context(strconv.FormatInt(projectID, 10), mcp.ContextOptions{SessionStart: sessionStart})
	}
	deps.Stats = func(days int) (any, bool, error) {
		return statsValue(database, days)
	}
	deps.Holder = func(label string) string {
		return registry.State(label).String()
	}
	deps.UsageLogPath = usage.PathForDatabase(database)
	return deps
}

// machineDeps is what the server answers about this computer in every mode, remote mode
// included: the guide and the AI clients on it. It opens no database.
func machineDeps(database string) web.Deps {
	system := currentClients()
	binary := defaultBinary()

	find := func(id string) (clients.Guide, error) {
		for _, guide := range system.Guides(binary) {
			if guide.ID == id {
				return guide, nil
			}
		}
		return clients.Guide{}, core.NewError(core.ErrorNotFound, fmt.Sprintf("No client '%s'.", id))
	}
	// A refusal from the clients package is a message for the person, not a broken server.
	said := func(message string, err error) (string, error) {
		if err == nil {
			return message, nil
		}
		if core.KindOf(err) != 0 {
			return "", err
		}
		return "", core.NewError(core.ErrorInvalid, err.Error())
	}

	return web.Deps{
		Guide: func() (string, string, string) {
			// The hook names the database only when it is not the default one, as `troy guide --hook` does.
			named := ""
			if database != core.ExpandTilde(core.DefaultPath()) {
				named = database
			}
			hook, _, err := system.SessionStartHook(binary, named)
			if err != nil {
				hook = ""
			}
			return mcp.ProjectSnippet, hook, `{ "permissions": { "allow": ["mcp__troy"] } }`
		},
		Clients: func() ([]web.Client, error) {
			guides := system.Guides(binary)
			list := make([]web.Client, 0, len(guides))
			for _, guide := range guides {
				client := web.Client{
					ID: guide.ID, Name: guide.Name, Installed: system.IsInstalled(guide),
					HasHooks: guide.Hooks != nil, Manual: guide.Manual,
				}
				if connected, known := system.IsConnected(guide); known {
					client.Connected = &connected
				}
				if guide.Hooks != nil {
					if has, known := system.HasHook(guide); known {
						client.Hook = &has
					}
				}
				list = append(list, client)
			}
			return list, nil
		},
		Connect: func(id string) (string, error) {
			guide, err := find(id)
			if err != nil {
				return "", err
			}
			message, err := said(system.Connect(guide, binary))
			if err == nil && guide.FollowUp != "" {
				message += "\n\n" + guide.FollowUp
			}
			return message, err
		},
		Disconnect: func(id string) (string, error) {
			guide, err := find(id)
			if err != nil {
				return "", err
			}
			return said(system.Disconnect(guide))
		},
	}
}
