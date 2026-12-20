package web

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sync"

	"github.com/sjk0503/troy/internal/core"
)

// Switching the app between the local database and a Troy server while it runs.
//
// The app's server keeps its port, the secret of its run and the sessions of the browsers
// signed in; what changes is where the data comes from (a Source). App.Use puts a server for
// the new source in front of the listener, ends the event streams of the old one (each browser
// opens its stream again, now on the new source, and loads what it shows again) and says when
// the old source is no longer used, so that the caller may close it.
//
// GET and PUT /api/mode let the settings page show and change where this machine's Troy keeps
// its records. The work is the command line's (Deps.Mode, Deps.SetMode): it saves the
// settings and calls Use. The owner key goes one way only, from the browser to the settings
// file: no answer holds it.

// Source is where the app's data is. Exactly one of Store and Upstream is set.
type Source struct {
	// The local database, opened with the agent label "app".
	Store *core.Store
	// Or the Troy server that holds the data.
	Upstream Upstream
	// With Upstream: the local database whose folder holds the state file.
	Database string
	Deps     Deps
}

// Mode is where this machine's Troy keeps its records, as GET /api/mode answers. It never
// holds the owner key.
type Mode struct {
	// "local" or "remote": what the app shows now.
	Mode string `json:"mode"`
	// "local" or "remote": what the settings say, which new AI sessions use. It differs from
	// Mode only while the app has not caught up with a change, or when Fixed is set.
	Saved string `json:"saved"`
	// The address of the saved Troy server and its host, also while the database is used;
	// empty when none is saved.
	Server string `json:"server"`
	Host   string `json:"host"`
	// An owner key is saved for it. The key itself is never sent.
	HasKey bool `json:"hasKey"`
	// The local database.
	Database string `json:"database"`
	// Why this app cannot switch: "database" (it was started on a database of its own, with
	// --db or TROY_DB), "environment" (TROY_REMOTE or TROY_REMOTE_KEY is set), or "".
	Fixed string `json:"fixed"`
	// What is wrong with the saved settings, or "".
	Problem string `json:"problem,omitempty"`
	// With ?check=1 and a server to check: what it answered.
	Check *ModeCheck `json:"check,omitempty"`
}

// ModeCheck is what the Troy server answered when asked.
type ModeCheck struct {
	Reachable   bool   `json:"reachable"`
	KeyAccepted bool   `json:"keyAccepted"`
	Version     string `json:"version,omitempty"`
	Problem     string `json:"problem,omitempty"`
}

// ModeChange is the body of PUT /api/mode.
type ModeChange struct {
	// "local" or "remote".
	Mode string `json:"mode"`
	// With "remote": the server to use, when it is not the saved one.
	Server string `json:"server"`
	// With "remote": the owner key to save, when it is not the saved one. Written to the
	// settings file and never sent back.
	Key string `json:"key"`
}

// UpstreamError is a failure an Upstream reports without asking the server, such as that no
// owner key is saved. Its message says what to do and is shown as it is; it is not retried.
type UpstreamError struct{ Message string }

func (e *UpstreamError) Error() string { return e.Message }

// App is the running app, as Options.Ready hands it over.
type App struct {
	set       settings
	port      int
	version   string
	isApp     bool
	statePath string
	startedAt int64

	// Held for reading while a request picks its server, and for writing while the server
	// changes. A request counts itself in its server's users before the lock is let go, so
	// once a server is out of front no request starts on it.
	lock    sync.RWMutex
	current *server
	closed  bool
	// One switch at a time.
	switching sync.Mutex
}

// ServeHTTP hands the request to the server of the current source.
func (a *App) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	a.lock.RLock()
	s := a.current
	s.users.Add(1)
	a.lock.RUnlock()
	defer s.users.Done()
	s.ServeHTTP(w, r)
}

// Address makes an address that opens the app and signs a browser in: a sign-in code of its
// own each time, good once, for ten minutes. route is where the app opens, a route of its
// router such as "#/p/3/now?r=42", or "" for its start. `troy app` opens the app from its menu
// with it.
func (a *App) Address(route string) (string, error) {
	if route != "" && !validRoute(route) {
		return "", fmt.Errorf("%q is not a route of the app", route)
	}
	a.lock.RLock()
	s := a.current
	a.lock.RUnlock()
	code, err := s.newSignInCode()
	if err != nil {
		return "", errors.New("cannot make a sign-in code: " + err.Error())
	}
	return routeAddress(a.port, code, route), nil
}

// Use makes source the app's source from the next request on. The event streams open now end,
// and the browsers open them again on the new source. The channel is closed once no request
// uses the old source any more: then the caller may close it. Use fails once the app stops.
func (a *App) Use(source Source) (<-chan struct{}, error) {
	if (source.Store == nil) == (source.Upstream == nil) {
		return nil, errors.New("the app needs a store or a server to forward to, and not both")
	}
	a.switching.Lock()
	defer a.switching.Unlock()

	a.lock.RLock()
	old := a.current
	a.lock.RUnlock()
	next := newServer(Options{Store: source.Store, Upstream: source.Upstream, Database: source.Database, Version: a.version, Deps: source.Deps},
		old.assets, old.token, a.set)
	// The same browsers stay signed in, and the idle limit counts both.
	next.signIns, next.activity = old.signIns, old.activity
	next.begin()

	a.lock.Lock()
	if a.closed {
		a.lock.Unlock()
		next.end()
		return nil, errors.New("Troy is stopping")
	}
	a.current = next
	a.lock.Unlock()

	if a.statePath != "" && next.upstream != nil {
		_ = os.MkdirAll(filepath.Dir(a.statePath), 0o700)
	}
	a.writeState(next)
	old.end()
	released := make(chan struct{})
	go func() {
		old.users.Wait()
		close(released)
	}()
	return released, nil
}

// close stops the app: its state file goes, no switch is made any more, and the event streams
// end.
func (a *App) close() {
	a.switching.Lock()
	defer a.switching.Unlock()
	a.lock.Lock()
	a.closed = true
	current := a.current
	a.lock.Unlock()
	if a.statePath != "" {
		removeState(a.statePath, current.token)
	}
	current.end()
}

// writeState says in the state file where the server is and what it shows. Without the file a
// second `troy ui` starts a second server, which is harmless.
func (a *App) writeState(s *server) {
	if a.statePath == "" {
		return
	}
	_ = writeState(a.statePath, uiState{
		PID: os.Getpid(), Port: a.port, Token: s.token, StartedAt: a.startedAt,
		Database: s.dbPath, Remote: s.remoteAddress(), Version: a.version, App: a.isApp,
	})
}

// begin starts what a server runs besides its requests: the watcher of the database for the
// event stream, and the context that ends forwarded streams.
func (s *server) begin() {
	stopping, stop := context.WithCancel(context.Background())
	s.stopping, s.stop = stopping, stop
	if s.hub != nil {
		stopListening := s.store.OnChange(s.hub.changed)
		go s.hub.run()
		s.stop = func() {
			stop()
			stopListening()
			s.hub.close()
		}
	}
}

// end stops what begin started; its event streams end. Requests that are not streams finish.
func (s *server) end() {
	if s.stop != nil {
		s.stop()
	}
}

// GET /api/mode, and with ?check=1 the saved server is asked whether it answers and takes the
// key.
func (c *call) mode() (answer, error) {
	if c.server.deps.Mode == nil {
		return answer{}, notConnected("the choice between the local database and a Troy server")
	}
	mode, err := c.server.deps.Mode(c.request.URL.Query().Get("check") == "1")
	if err != nil {
		return answer{}, err
	}
	return jsonAnswer(mode)
}

// PUT /api/mode: { "mode": "local" } or { "mode": "remote", "server"?: url, "key"?: key }.
func (c *call) setMode() (answer, error) {
	if c.server.deps.SetMode == nil {
		return answer{}, notConnected("the choice between the local database and a Troy server")
	}
	var change ModeChange
	if err := readBody(c.writer, c.request, &change); err != nil {
		return answer{}, err
	}
	if change.Mode != "local" && change.Mode != "remote" {
		return answer{}, invalid("mode is \"local\" or \"remote\".")
	}
	mode, err := c.server.deps.SetMode(change)
	if err != nil {
		return answer{}, err
	}
	return jsonAnswer(mode)
}
