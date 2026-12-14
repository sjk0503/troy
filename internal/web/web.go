package web

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/sjk0503/troy/internal/core"
)

// Options is what Run needs.
type Options struct {
	// The store the API reads and writes, opened by the caller with the agent label "app".
	// Run does not close it. Exactly one of Store and Upstream is set.
	Store *core.Store
	// Remote mode: the Troy server that holds the data. The endpoints of the data are
	// forwarded to it, with the owner key added by the Upstream and never shown to a browser;
	// the endpoints about this machine (its AI clients, the sign-in) are answered here.
	Upstream Upstream
	// With Upstream: the local database whose folder holds the state file, so that a second
	// `troy ui` finds this server. Empty keeps no state file.
	Database string
	// Troy's version, for /api/meta and the state file.
	Version string
	// The port on 127.0.0.1 to listen on. 0 picks a free one.
	Port int
	// Open the app in a browser once the server is up.
	Open bool
	// Stop after this long with no event stream connected and no request served. 0 never stops.
	// Until the first request has arrived the limit is at least a minute, so a browser that is
	// slow to start does not find the server gone.
	IdleExit time.Duration
	// Where the address line is printed. nil prints nothing.
	Out io.Writer
	// Called once the server answers, with a function that makes an address that opens the
	// app and signs a browser in: a sign-in code of its own each time, good once, for ten
	// minutes. route is where the app opens, a route of its router such as "#/p/3/now?r=42",
	// or "" for its start. The function may be called from any goroutine until Run returns.
	// `troy app` opens the app from its menu with it.
	Ready func(address func(route string) (string, error))
	// The server is the one of `troy app`, which runs until it is quit: the state file says
	// so, and a second `troy app` opens this one instead of starting another (RunningApp).
	App  bool
	Deps Deps
}

// Deps are the things that live in other packages. The command line fills them in; an endpoint
// whose function is nil answers 501 with a message that says so. An error a function returns
// is answered by its kind when it is a *core.Error (404, 400, 409), and as 500 otherwise.
type Deps struct {
	// The text troy_context returns for the project, or with sessionStart what the
	// session-start hook prints (GET /api/projects/{id}/brief).
	Brief func(projectID int64, sessionStart bool) (string, error)
	// The section for AGENTS.md or CLAUDE.md, the session-start hook as JSON and the Claude Code
	// permission rule (GET /api/guide).
	Guide func() (instructions, hook, allowRule string)
	// The AI clients Troy can be connected to (GET /api/clients).
	Clients func() ([]Client, error)
	// Registers Troy with the client and returns what was done (POST /api/clients/{id}/connect).
	// A client id that does not exist should be a core.ErrorNotFound.
	Connect func(id string) (string, error)
	// Removes the registration (POST /api/clients/{id}/disconnect).
	Disconnect func(id string) (string, error)
	// The object `troy stats --json` prints for the last days, and whether a usage log exists
	// (GET /api/stats). The value must encode with encoding/json (json.RawMessage does). Without
	// a log it is the short object `troy stats --json` prints then; nil answers { "exists": false }.
	Stats func(days int) (value any, exists bool, err error)
	// Where the usage log lies, for /api/meta.
	UsageLogPath string
	// The estimated token count of a text, for the brief. nil uses usage.EstimateTokens, the
	// rule of `troy stats`, rounded.
	TokenEstimate func(text string) int
	// Holder says whether the session that claimed records under an agent label is "live",
	// "ended" or "unknown" (RecordSummary.holder). nil answers "unknown" for every label.
	Holder func(label string) string
}

// Client is one AI client as GET /api/clients lists it.
type Client struct {
	// Stable: "claude-code", "codex", "claude-desktop", "cursor", "vscode", "gemini".
	ID        string `json:"id"`
	Name      string `json:"name"`
	Installed bool   `json:"installed"`
	// Whether Troy is registered with it. nil: cannot tell.
	Connected *bool `json:"connected"`
	// This client supports a session-start hook.
	HasHooks bool `json:"hasHooks"`
	// Whether the hook is installed. nil: the client has no hooks, or it cannot be told.
	Hook *bool `json:"hook"`
	// What to run or paste when connecting by hand.
	Manual string `json:"manual"`
}

// Run starts the server on 127.0.0.1, prints the address that opens the app to options.Out and
// serves until ctx is done or the idle limit passes. It returns nil after a stop of either
// kind, and an error when the server could not be started.
//
// While it runs, the state file next to the database says where it is (see Running).
// TROY_UI_ASSETS names a folder to serve the app from instead of the embedded copy.
func Run(ctx context.Context, options Options) error {
	return run(ctx, options, settings{})
}

// settings are the things only tests change. The zero value is what Run uses.
type settings struct {
	// Reads the environment. nil is os.Getenv.
	getenv func(string) string
	// The clock `stale` is measured with. nil is time.Now.
	now func() time.Time
	// The timing of the event stream. 0 is the default of each.
	pollEvery, minInterval, keepAlive time.Duration
	// The least idle limit before the first request. 0 is a minute; negative is none.
	startupGrace time.Duration
	// Opens the browser. nil is OpenBrowser.
	launch func(address string) error
	// Called once the server answers, with where it listens and the address that signs in.
	listening func(listener net.Addr, address string)
	// How long a forwarded read keeps trying a server that is not ready. 0 is forwardPatience.
	patience time.Duration
}

const defaultStartupGrace = time.Minute

// Upstream is the Troy server that holds the data in remote mode. The command line's is
// remote.API.
type Upstream interface {
	// Address is the server's address, such as https://troy.example.com. It identifies the
	// server and holds no secret.
	Address() string
	// Do sends request to the server, with the owner key added. Its URL is a path under /api/
	// with its query; its headers are the ones to send. It never follows a redirect. The caller
	// closes the body of the answer.
	Do(request *http.Request) (*http.Response, error)
}

// mode is what a server's routes are for.
type mode int

const (
	// `troy ui` on a local store: every endpoint, answered from the store.
	modeLocal mode = iota
	// `troy ui` in remote mode: the endpoints about this machine are answered here, the
	// others are forwarded to the server.
	modeForward
	// The API of troy serve (NewAPI): the endpoints of the data, without those about a machine.
	modeServer
)

// newServer puts a server together. It does not listen.
func newServer(options Options, assets fs.FS, token string, set settings) *server {
	now := set.now
	if now == nil {
		now = time.Now
	}
	s := &server{
		store:     options.Store,
		version:   options.Version,
		deps:      options.Deps,
		assets:    assets,
		token:     token,
		now:       now,
		keepAlive: set.keepAlive,
		activity:  newActivity(),
	}
	if options.Upstream != nil {
		s.mode, s.upstream = modeForward, options.Upstream
		s.patience = set.patience
		if s.patience <= 0 {
			s.patience = forwardPatience
		}
		s.dbPath = absolutePath(options.Database)
	} else {
		s.dbPath = absolutePath(options.Store.Path())
		s.hub = newHub(s.dataVersion, set.pollEvery, set.minInterval)
	}
	s.addRoutes()
	return s
}

// addRoutes is every endpoint of docs/HTTP-API.md, in its order, for the server's mode.
func (s *server) addRoutes() {
	// State
	if s.mode == modeForward {
		// The server's answer, with what this machine knows added.
		s.addMachine("GET", "meta", gateNone, (*call).remoteMeta)
	} else {
		s.add("GET", "meta", gateShared, (*call).meta)
	}
	s.addMachine("POST", "sign-in-code", gateNone, (*call).signInCode)
	s.addMachine("GET", "run", gateNone, (*call).run) // not in docs/HTTP-API.md: for Running
	s.add("GET", "now", gateShared, (*call).now)
	s.routes = append(s.routes, route{method: "GET", parts: []string{"events"}, forward: s.mode == modeForward, stream: func(w http.ResponseWriter, r *http.Request) {
		s.hub.stream(w, r, s.keepAlive)
	}})

	// Projects
	s.add("GET", "projects", gateShared, (*call).projects)
	s.add("POST", "projects", gateShared, (*call).createProject)
	s.add("PATCH", "projects/{}", gateShared, (*call).updateProject)
	s.add("DELETE", "projects/{}", gateShared, (*call).deleteProject)
	s.add("GET", "projects/{}/overview", gateShared, (*call).overview)
	s.add("GET", "projects/{}/brief", gateShared, (*call).brief)
	s.add("GET", "projects/{}/export", gateShared, (*call).exportProject)
	s.add("GET", "export", gateShared, (*call).exportAll) // not in docs/HTTP-API.md

	// Records
	s.add("GET", "records", gateShared, (*call).records)
	s.add("GET", "records/{}", gateShared, (*call).record)
	s.add("GET", "records/{}/versions", gateShared, (*call).versions)
	s.add("POST", "records", gateShared, (*call).createRecord)
	s.add("PATCH", "records/{}", gateShared, (*call).updateRecord)
	s.add("DELETE", "records/{}", gateShared, (*call).deleteRecord)
	s.add("GET", "search", gateShared, (*call).search)
	s.add("GET", "similar", gateShared, (*call).similar)
	s.add("GET", "tags", gateShared, (*call).tags)

	// Links
	s.add("POST", "links", gateShared, (*call).createLink)
	s.add("DELETE", "links/{}", gateShared, (*call).deleteLink)

	// Graph
	s.add("GET", "graph", gateShared, (*call).graph)

	// Usage and cost. The functions behind these and the setup endpoints may take a while (they
	// run other programs), so they do not hold the gate.
	s.add("GET", "stats", gateNone, (*call).stats)

	// Setup: the AI clients and the guide are this machine's.
	s.addMachine("GET", "clients", gateNone, (*call).clients)
	s.addMachine("POST", "clients/{}/connect", gateNone, (*call).connect)
	s.addMachine("POST", "clients/{}/disconnect", gateNone, (*call).disconnect)
	s.addMachine("GET", "guide", gateNone, (*call).guide)
	s.add("POST", "demo", gateAlone, (*call).demo)
	s.add("GET", "backup", gateNone, (*call).backup) // holds the gate itself, for the copy only
}

func run(ctx context.Context, options Options, set settings) error {
	if (options.Store == nil) == (options.Upstream == nil) {
		return errors.New("the web server needs a store or a server to forward to, and not both")
	}
	if options.Port < 0 || options.Port > 65535 {
		return fmt.Errorf("%d is not a port: use a number from 1 to 65535, or 0 for a free one", options.Port)
	}
	out := &lineWriter{to: options.Out}
	getenv := set.getenv
	if getenv == nil {
		getenv = os.Getenv
	}
	assets, folder, err := chooseAssets(getenv)
	if err != nil {
		return err
	}
	token, err := newToken()
	if err != nil {
		return fmt.Errorf("cannot make the sign-in token: %w", err)
	}

	// This machine only: the loopback address by number, never a name that could resolve
	// elsewhere and never every interface.
	listener, err := net.Listen("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(options.Port)))
	if err != nil {
		if options.Port != 0 {
			return fmt.Errorf("cannot listen on 127.0.0.1:%d (%w); choose another port, or leave it out for a free one", options.Port, err)
		}
		return fmt.Errorf("cannot listen on 127.0.0.1: %w", err)
	}
	port := listener.Addr().(*net.TCPAddr).Port

	s := newServer(options, assets, token, set)
	stopping, stop := context.WithCancel(context.Background())
	defer stop()
	s.stopping = stopping
	if s.hub != nil {
		stopListening := options.Store.OnChange(s.hub.changed)
		defer stopListening()
		go s.hub.run()
	}

	httpServer := &http.Server{
		Handler:           s,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
		// What the standard library would print about broken connections is of no use to the
		// person at the terminal.
		ErrorLog: log.New(io.Discard, "", 0),
	}
	served := make(chan error, 1)
	go func() { served <- httpServer.Serve(listener) }()

	statePath := StatePath(s.dbPath)
	if statePath != "" && s.upstream != nil {
		// Remote mode opens no database, so its folder may not be there yet.
		_ = os.MkdirAll(filepath.Dir(statePath), 0o700)
	}
	if statePath != "" {
		// Without the file a second `troy ui` starts a second server, which is harmless.
		_ = writeState(statePath, uiState{
			PID: os.Getpid(), Port: port, Token: token, StartedAt: time.Now().UnixMilli(),
			Database: s.dbPath, Remote: s.remoteAddress(), Version: options.Version, App: options.App,
		})
	}

	// The address carries a sign-in code that works once, never the secret of the run: it
	// ends up in the browser's command line, where other accounts of the machine may read it.
	code, err := s.newSignInCode()
	if err != nil {
		httpServer.Close()
		return fmt.Errorf("cannot make the sign-in code: %w", err)
	}
	address := signInAddress(port, code)
	out.line("Troy is running at " + address)
	if folder != "" {
		out.line("Serving the app from " + folder + " (" + AssetsEnv + ").")
	}
	if options.Ready != nil {
		options.Ready(func(route string) (string, error) {
			if route != "" && !validRoute(route) {
				return "", fmt.Errorf("%q is not a route of the app", route)
			}
			code, err := s.newSignInCode()
			if err != nil {
				return "", fmt.Errorf("cannot make a sign-in code: %w", err)
			}
			return routeAddress(port, code, route), nil
		})
	}
	if set.listening != nil {
		set.listening(listener.Addr(), address)
	}
	if options.Open {
		launch := set.launch
		if launch == nil {
			launch = OpenBrowser
		}
		go func() {
			if launch(address) != nil {
				out.line("No browser could be opened. Open the address above in a browser on this machine.")
			}
		}()
	}

	over := make(chan struct{})
	defer close(over)
	grace := set.startupGrace
	if grace == 0 {
		grace = defaultStartupGrace
	}
	idle := watchIdle(s.activity, options.IdleExit, grace, over)

	var failed error
	select {
	case <-ctx.Done():
	case <-idle:
	case err := <-served:
		if !errors.Is(err, http.ErrServerClosed) {
			failed = err
		}
	}

	// Gone from the state file first, so nobody is sent to a server that is on its way out.
	if statePath != "" {
		removeState(statePath, token)
	}
	// The event streams never end by themselves; Shutdown would wait for them.
	stop()
	if s.hub != nil {
		s.hub.close()
	}
	patience, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(patience); err != nil {
		httpServer.Close()
	}
	return failed
}

// watchIdle returns a channel that is closed once nothing has used the server for limit.
// Before the first request has been answered the limit is at least grace. A limit of 0 never
// fires. over ends the watching.
func watchIdle(used *activity, limit, grace time.Duration, over <-chan struct{}) <-chan struct{} {
	if limit <= 0 {
		return nil
	}
	fired := make(chan struct{})
	every := min(max(limit/4, 10*time.Millisecond), time.Second)
	go func() {
		ticker := time.NewTicker(every)
		defer ticker.Stop()
		for {
			select {
			case <-over:
				return
			case <-ticker.C:
				idle, answered := used.idleFor()
				allowed := limit
				if answered == 0 {
					allowed = max(limit, grace)
				}
				if idle >= allowed {
					close(fired)
					return
				}
			}
		}
	}()
	return fired
}

// lineWriter prints whole lines to the caller's writer, from any goroutine.
type lineWriter struct {
	lock sync.Mutex
	to   io.Writer
}

func (w *lineWriter) line(text string) {
	if w.to == nil {
		return
	}
	w.lock.Lock()
	defer w.lock.Unlock()
	_, _ = io.WriteString(w.to, text+"\n")
}
