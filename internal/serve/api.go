package serve

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/sjk0503/troy/internal/core"
	"github.com/sjk0503/troy/internal/mcp"
	"github.com/sjk0503/troy/internal/sessions"
	"github.com/sjk0503/troy/internal/usage"
	"github.com/sjk0503/troy/internal/web"
)

// The app's API under /api/ (docs/HTTP-API.md), on the server's database: what a `troy ui` or
// `troy app` in remote mode forwards its requests to, adding the owner key itself, so that the
// key never reaches a browser (docs/REMOTE.md, "The app").

// appAgent is the label the API writes with, as the app of a local `troy ui` does: a change
// made in the app is the person's own.
const appAgent = "app"

// serveAPI is /api/: Origin and Sec-Fetch-Site, the key, the bound, then the API.
func (s *Server) serveAPI(w http.ResponseWriter, r *http.Request) {
	// Only a Troy program calls the API, never a web page: a browser says so with Origin (on
	// anything but a plain GET) or Sec-Fetch-Site (on every request of a recent browser),
	// and is refused before the key is looked at, so that a page, even one that loads the
	// address as an image, cannot spend the failure budget and lock the owner out.
	if _, present := r.Header["Origin"]; present {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if _, present := r.Header["Sec-Fetch-Site"]; present {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if !s.signedIn(w, r) {
		return
	}
	if web.IsStream(r) {
		select {
		case s.streams <- struct{}{}:
			defer func() { <-s.streams }()
		default:
			w.Header().Set("Retry-After", "5")
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		// A stream outlives the server's read and write timeouts: net/http stops the read
		// deadline once a request without a body is being answered, and the stream bounds each
		// of its writes itself.
	} else {
		select {
		case s.slots <- struct{}{}:
			defer func() { <-s.slots }()
		default:
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
	}
	api, err := s.openAPI()
	if err != nil {
		writeAPIError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	api.ServeHTTP(w, r)
}

// writeAPIError answers in the error shape of the app's API.
func writeAPIError(w http.ResponseWriter, status int, message string) {
	data, _ := json.Marshal(map[string]any{"error": map[string]string{"kind": "database", "message": message}})
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(status)
	_, _ = w.Write(data)
}

// errStopping is the answer of the API while the server stops.
var errStopping = errors.New("Troy is stopping.")

// openAPI is the API, opened with its own connection to the database at its first use. A
// failure to open is tried again at the next request.
func (s *Server) openAPI() (*web.API, error) {
	s.apiLock.Lock()
	defer s.apiLock.Unlock()
	if s.apiGone {
		return nil, errStopping
	}
	if s.api != nil {
		return s.api, nil
	}
	database := s.config.Database
	store, err := core.Open(database, core.Options{Agent: appAgent})
	if err != nil {
		return nil, errors.New("Troy cannot open its database: " + err.Error())
	}
	registry := sessions.Open(database)
	var holderEnded func(label string) bool
	if registry.Enabled() {
		holderEnded = func(label string) bool { return registry.State(label) == sessions.Ended }
	}
	// A runtime of the server: no folder, home or environment of this process is the client's.
	runtime := mcp.NewRuntime(store, mcp.RuntimeOptions{Remote: true, HolderEnded: holderEnded})
	deps := web.Deps{
		Brief: func(projectID int64, sessionStart bool) (string, error) {
			return runtime.Context(strconv.FormatInt(projectID, 10), mcp.ContextOptions{SessionStart: sessionStart})
		},
		Stats:        s.config.Stats,
		UsageLogPath: usage.PathForDatabase(database),
		Holder:       func(label string) string { return registry.State(label).String() },
	}
	s.apiStore = store
	s.api = web.NewAPI(web.APIOptions{Store: store, Version: mcp.Version, Deps: deps})
	return s.api, nil
}

// endStreams ends the event streams and stops the API from opening again, while the requests
// that are being answered finish.
func (s *Server) endStreams() {
	s.apiLock.Lock()
	defer s.apiLock.Unlock()
	s.apiGone = true
	if s.api != nil {
		s.api.Close()
	}
}

// closeAPI ends the API and closes its store.
func (s *Server) closeAPI() {
	s.apiLock.Lock()
	defer s.apiLock.Unlock()
	s.apiGone = true
	if s.api != nil {
		s.api.Close()
		s.api = nil
	}
	if s.apiStore != nil {
		s.apiStore.Close()
		s.apiStore = nil
	}
}
