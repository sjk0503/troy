package web

import (
	"bufio"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sjk0503/troy/internal/remote"
)

// GET and PUT /api/mode pass what the settings page asks to the command line's functions and
// nothing else: a request that is not the app's own (another origin, no sign-in, no X-Troy)
// never reaches them, and the answer is what the function returns, never the request.
func TestTheModeEndpoints(t *testing.T) {
	const key = "a-key-typed-into-the-settings-page-0123456789"
	var lock sync.Mutex
	var changes []ModeChange
	var checks []bool
	deps := Deps{
		Mode: func(check bool) (Mode, error) {
			lock.Lock()
			checks = append(checks, check)
			lock.Unlock()
			return Mode{Mode: "local", Saved: "local", Server: "https://troy.example.com", Host: "troy.example.com", HasKey: true, Database: "/Users/me/troy.db"}, nil
		},
		SetMode: func(change ModeChange) (Mode, error) {
			lock.Lock()
			changes = append(changes, change)
			lock.Unlock()
			return Mode{Mode: change.Mode, Saved: change.Mode, Server: "https://troy.example.com", Host: "troy.example.com", HasKey: true}, nil
		},
	}
	h := newHarness(t, withDeps(deps))

	read := h.get("/api/mode").ok().object()
	if read["mode"] != "local" || read["host"] != "troy.example.com" || read["hasKey"] != true {
		t.Errorf("GET /api/mode: %s", h.get("/api/mode").body)
	}
	h.get("/api/mode?check=1").ok()
	lock.Lock()
	if len(checks) != 2 || checks[0] || !checks[1] {
		t.Errorf("checks %v", checks)
	}
	lock.Unlock()

	answer := h.request(http.MethodPut, "/api/mode", map[string]string{"mode": "remote", "server": "https://troy.example.com", "key": key}).ok()
	if strings.Contains(string(answer.body), key) || answer.object()["mode"] != "remote" {
		t.Errorf("PUT /api/mode answered %s", answer.body)
	}
	h.request(http.MethodPut, "/api/mode", map[string]string{"mode": "local"}).ok()
	lock.Lock()
	if len(changes) != 2 || changes[0] != (ModeChange{Mode: "remote", Server: "https://troy.example.com", Key: key}) || changes[1].Mode != "local" {
		t.Errorf("changes %+v", changes)
	}
	lock.Unlock()

	// Refused before the function: a mode that is none, a page of another origin, a request
	// without the sign-in or without X-Troy, a method the endpoint does not have.
	h.request(http.MethodPut, "/api/mode", map[string]string{"mode": "sideways", "key": key}).wantError(http.StatusBadRequest, "invalid")
	h.request(http.MethodPut, "/api/mode", `{"mode": "remote", "key": 42}`).wantError(http.StatusBadRequest, "invalid")
	body := map[string]string{"mode": "remote", "key": key}
	for name, edit := range map[string]func(*http.Request){
		"another origin":           withHeader("Origin", "https://evil.example"),
		"another port":             withHeader("Origin", "http://127.0.0.1:1"),
		"a cross-site fetch":       withHeader("Sec-Fetch-Site", "cross-site"),
		"a same-site fetch":        withHeader("Sec-Fetch-Site", "same-site"),
		"no X-Troy":                without("X-Troy"),
		"another name for the box": withHost("troy.example.com"),
	} {
		reply := h.request(http.MethodPut, "/api/mode", body, edit)
		if reply.status != http.StatusForbidden {
			t.Errorf("%s: %d %s", name, reply.status, reply.body)
		}
	}
	if reply := h.request(http.MethodPut, "/api/mode", body, without("Authorization")); reply.status != http.StatusUnauthorized {
		t.Errorf("no sign-in: %d", reply.status)
	}
	if reply := h.request(http.MethodGet, "/api/mode", nil, withHeader("Origin", "https://evil.example")); reply.status != http.StatusForbidden {
		t.Errorf("GET from another origin: %d", reply.status)
	}
	h.post("/api/mode", body).wantError(http.StatusNotFound, "notFound")
	lock.Lock()
	if len(changes) != 2 {
		t.Errorf("a refused request reached SetMode: %+v", changes[2:])
	}
	lock.Unlock()

	// Without the functions the endpoints say so; troy serve's API has neither.
	bare := newHarness(t)
	bare.get("/api/mode").wantError(http.StatusNotImplemented, "database")
	bare.request(http.MethodPut, "/api/mode", map[string]string{"mode": "local"}).wantError(http.StatusNotImplemented, "database")
	api := NewAPI(APIOptions{Store: bare.store, Version: "0.3.0-test"})
	defer api.Close()
	for _, method := range []string{http.MethodGet, http.MethodPut} {
		request, _ := http.NewRequest(method, "/api/mode", strings.NewReader(`{"mode":"local"}`))
		request.Header.Set("X-Troy", "1")
		recorder := newRecorder()
		api.ServeHTTP(recorder, request)
		if recorder.status != http.StatusNotFound {
			t.Errorf("troy serve's API answered %s /api/mode with %d", method, recorder.status)
		}
	}
}

// The running app switches between the database and a Troy server without a restart: the
// browsers stay signed in, their event streams end (they open them again on the new source),
// the state file says what the app shows, and the old source is released once nothing uses it.
func TestTheAppSwitchesItsSource(t *testing.T) {
	upstream := newUpstream(t)
	if _, err := upstream.store.CreateProject("On the server", "", nil); err != nil {
		t.Fatal(err)
	}
	var app *App
	r := startRun(t, func(options *Options, _ *settings) {
		options.Ready = func(given *App) { app = given }
	})
	if _, err := r.store.CreateProject("On this computer", "", nil); err != nil {
		t.Fatal(err)
	}
	session := r.browserSession()
	projects := func() string {
		t.Helper()
		status, body := r.ask(http.MethodGet, "/api/projects", session)
		if status != http.StatusOK {
			t.Fatalf("GET /api/projects: %d %s", status, body)
		}
		return body
	}
	if body := projects(); !strings.Contains(body, "On this computer") {
		t.Fatalf("before the switch: %s", body)
	}

	// An event stream that is open now ends with the switch.
	stream, err := r.open("/api/events", session)
	if err != nil {
		t.Fatal(err)
	}
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		lines := bufio.NewReader(stream.Body)
		for {
			if _, err := lines.ReadString('\n'); err != nil {
				return
			}
		}
	}()

	api, err := remote.NewAPI(remote.Settings{URL: upstream.http.URL, Key: forwardKey})
	if err != nil {
		t.Fatal(err)
	}
	released, err := app.Use(Source{Upstream: api, Database: r.dbPath})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-ended:
	case <-time.After(patience):
		t.Fatal("the event stream of the database outlived the switch")
	}
	stream.Body.Close()
	select {
	case <-released:
	case <-time.After(patience):
		t.Fatal("the database was not released")
	}
	if body := projects(); !strings.Contains(body, "On the server") || strings.Contains(body, "On this computer") {
		t.Fatalf("after the switch: %s", body)
	}
	if _, running := Running(r.dbPath, upstream.http.URL); !running {
		t.Error("Running does not find the app that shows the server")
	}
	if _, running := Running(r.dbPath, ""); running {
		t.Error("Running finds the app that shows the server for the database")
	}

	// And back, to the database.
	if _, err := app.Use(Source{Store: r.store}); err != nil {
		t.Fatal(err)
	}
	if body := projects(); !strings.Contains(body, "On this computer") {
		t.Fatalf("back on the database: %s", body)
	}
	if _, running := Running(r.dbPath, ""); !running {
		t.Error("Running does not find the app back on the database")
	}
	if _, err := app.Use(Source{}); err == nil {
		t.Error("a source with neither a store nor a server")
	}

	// Once the app stops, it switches no more.
	r.stop()
	r.wait()
	if _, err := app.Use(Source{Store: r.store}); err == nil {
		t.Error("a stopped app switched")
	}
}

// ask sends a request to the running server with a browser's session and returns the status
// and the body.
func (r *running) ask(method, path, session string) (int, string) {
	r.t.Helper()
	request, err := http.NewRequest(method, "http://127.0.0.1:"+strconv.Itoa(r.port)+path, nil)
	if err != nil {
		r.t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer "+session)
	client := &http.Client{Timeout: patience, Transport: &http.Transport{DisableKeepAlives: true}}
	response, err := client.Do(request)
	if err != nil {
		r.t.Fatal(err)
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(response.Body)
	return response.StatusCode, string(body)
}

// open starts a GET whose answer the caller reads and closes (a stream).
func (r *running) open(path, session string) (*http.Response, error) {
	request, err := http.NewRequest(http.MethodGet, "http://127.0.0.1:"+strconv.Itoa(r.port)+path, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Authorization", "Bearer "+session)
	return (&http.Client{Transport: &http.Transport{DisableKeepAlives: true}}).Do(request)
}

// recorder is a ResponseWriter that keeps the status.
type recorder struct {
	header http.Header
	status int
}

func newRecorder() *recorder { return &recorder{header: http.Header{}} }

func (r *recorder) Header() http.Header { return r.header }

func (r *recorder) Write(data []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	return len(data), nil
}

func (r *recorder) WriteHeader(status int) {
	if r.status == 0 {
		r.status = status
	}
}
