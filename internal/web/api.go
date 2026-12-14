package web

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/sjk0503/troy/internal/core"
)

// APIOptions is what NewAPI needs.
type APIOptions struct {
	// The store the API reads and writes, opened by the caller with the agent label "app". The
	// API does not close it.
	Store   *core.Store
	Version string
	// Brief, Stats, Holder, UsageLogPath and TokenEstimate are used; the functions about a
	// machine (Guide, Clients, Connect, Disconnect) are not, since the API has none of their
	// endpoints.
	Deps Deps
}

// API is the JSON API of the data alone, for troy serve, which decides itself who may call it
// (the owner key) and forwards here every request under /api/. It is what a `troy ui` in remote
// mode forwards to.
//
// It has none of the checks of `troy ui`'s own server (Host, sign-in, origin) and none of the
// endpoints about a machine (the sign-in code, the AI clients, the guide), which a `troy ui`
// answers on its own machine. Writes still need the header X-Troy: 1, as there.
type API struct {
	server *server
	stop   func()
	once   sync.Once
}

// NewAPI makes the API and starts the watcher of its event stream. Close ends both.
func NewAPI(options APIOptions) *API {
	s := &server{
		store:    options.Store,
		version:  options.Version,
		deps:     options.Deps,
		mode:     modeServer,
		dbPath:   absolutePath(options.Store.Path()),
		now:      time.Now,
		signIns:  &signIns{},
		activity: newActivity(),
	}
	s.hub = newHub(s.dataVersion, 0, 0)
	s.addRoutes()
	stopListening := options.Store.OnChange(s.hub.changed)
	go s.hub.run()
	return &API{server: s, stop: func() {
		stopListening()
		s.hub.close()
	}}
}

// Close ends every event stream and the watcher; a request for the stream is then answered 503.
// The other endpoints still answer until the store is closed. Closing again does nothing.
func (a *API) Close() { a.once.Do(a.stop) }

// IsStream reports whether a request is for the event stream, which stays open for as long as
// its client keeps it: troy serve counts those apart from the requests that end.
func IsStream(r *http.Request) bool {
	return r.URL.Path == "/api/events" && (r.Method == http.MethodGet || r.Method == http.MethodHead)
}

// ServeHTTP answers a request whose path is under /api/, as docs/HTTP-API.md describes it.
func (a *API) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s := a.server
	defer func() {
		if failed := recover(); failed != nil {
			if failed == http.ErrAbortHandler {
				panic(failed)
			}
			writeError(w, http.StatusInternalServerError, kindDatabase, fmt.Sprintf("Troy ran into a problem it did not expect: %v", failed))
		}
	}()
	if !strings.HasPrefix(r.URL.Path, "/api/") {
		writeError(w, http.StatusNotFound, kindNotFound, "No such endpoint: "+r.Method+" "+r.URL.Path+".")
		return
	}
	if isWrite(r.Method) && r.Header.Get("X-Troy") != "1" {
		writeError(w, http.StatusForbidden, kindForbidden, "Writes need the header X-Troy: 1.")
		return
	}
	endpoint, args := s.match(r.Method, r.URL.Path)
	if endpoint == nil {
		writeError(w, http.StatusNotFound, kindNotFound, "No such endpoint: "+r.Method+" "+r.URL.Path+".")
		return
	}
	if endpoint.stream != nil {
		endpoint.stream(w, r)
		return
	}
	result, err := s.guarded(endpoint, &call{server: s, writer: w, request: r, args: args, shapes: shapes{now: s.now(), holder: s.deps.Holder}})
	if err != nil {
		writeFailure(w, err)
		return
	}
	result.write(w, r)
}
