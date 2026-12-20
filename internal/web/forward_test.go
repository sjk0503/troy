package web

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sjk0503/troy/internal/core"
	"github.com/sjk0503/troy/internal/remote"
)

// Remote mode: a server that forwards the data endpoints to a Troy server, as `troy ui` does
// with a remote set. The Troy server here is the API of troy serve (NewAPI) behind an owner
// key, as troy serve puts it; the forwarding goes through remote.API, as the command line's.

const forwardKey = "owner-key-for-the-forwarding-tests-0123456789"

// upstreamServer is the Troy server of a test: the API on a store of its own, behind the key.
type upstreamServer struct {
	t     *testing.T
	store *core.Store
	db    string
	http  *httptest.Server
	// Replaces the answer of every request when set (a server that fails).
	override http.HandlerFunc

	lock     sync.Mutex
	requests []*http.Request
}

func newUpstream(t *testing.T) *upstreamServer {
	t.Helper()
	u := &upstreamServer{t: t}
	u.db = filepath.Join(t.TempDir(), "server.db")
	u.store = openStore(t, u.db, "app", nil)
	api := NewAPI(APIOptions{Store: u.store, Version: "0.3.0-server", Deps: Deps{
		Holder: func(string) string { return "live" },
	}})
	u.http = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u.lock.Lock()
		u.requests = append(u.requests, r.Clone(context.Background()))
		override := u.override
		u.lock.Unlock()
		if override != nil {
			override(w, r)
			return
		}
		// What troy serve checks before the API.
		if r.Header.Get("Origin") != "" || r.Header.Get("Sec-Fetch-Site") != "" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+forwardKey {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		// Headers a server might add that must not reach a browser.
		w.Header().Set("Set-Cookie", "server=1")
		w.Header().Set("X-Server-Secret", "never")
		api.ServeHTTP(w, r)
	}))
	t.Cleanup(func() {
		u.http.Close()
		api.Close()
	})
	return u
}

func (u *upstreamServer) failWith(handler http.HandlerFunc) {
	u.lock.Lock()
	u.override = handler
	u.lock.Unlock()
}

// seen is what the server was sent so far.
func (u *upstreamServer) seen() []*http.Request {
	u.lock.Lock()
	defer u.lock.Unlock()
	return append([]*http.Request(nil), u.requests...)
}

// newForwardingHarness starts a server in remote mode, forwarding to upstream with key. Its
// store is the upstream's, so the tests write the server's data with h.save.
func newForwardingHarness(t *testing.T, upstream *upstreamServer, key string, deps Deps) *harness {
	h, _ := newStoppableForwarding(t, upstream, key, deps)
	return h
}

// newStoppableForwarding is newForwardingHarness, and what Run does to the forwarded streams
// when it stops.
func newStoppableForwarding(t *testing.T, upstream *upstreamServer, key string, deps Deps) (*harness, func()) {
	t.Helper()
	api, err := remote.NewAPI(remote.Settings{URL: upstream.http.URL, Key: key})
	if err != nil {
		t.Fatal(err)
	}
	h := &harness{t: t, clock: &clock{at: testStart}, store: upstream.store, dbPath: upstream.db}
	h.folder = t.TempDir()
	options := Options{Upstream: api, Database: filepath.Join(h.folder, "troy.db"), Version: "0.3.0-test", Deps: deps}
	listening := httptest.NewUnstartedServer(nil)
	h.port = listening.Listener.Addr().(*net.TCPAddr).Port
	h.server = newServer(options, testAssets(), "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
		settings{now: h.clock.now, patience: 300 * time.Millisecond})
	stopping, stop := context.WithCancel(context.Background())
	h.server.stopping = stopping
	session, err := h.server.newSession()
	if err != nil {
		t.Fatal(err)
	}
	h.session = session
	listening.Config.Handler = h.server
	listening.Start()
	h.base = "http://127.0.0.1:" + strconv.Itoa(h.port)
	h.client = &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	t.Cleanup(func() {
		stop()
		listening.Close()
	})
	return h, stop
}

func TestForwardingAnswersTheDataFromTheServer(t *testing.T) {
	upstream := newUpstream(t)
	h := newForwardingHarness(t, upstream, forwardKey, Deps{})
	project := h.project("Shop")
	record := h.save(h.store, core.RecordDraft{ProjectID: project.ID, Kind: core.KindTask, Title: "Price in cents", Status: core.StatusDoing})

	now := h.get("/api/now").ok().object()
	doing := items(t, now, "doing")
	if len(doing) != 1 || number(t, member(t, asObject(t, doing[0]), "record"), "id") != record.ID {
		t.Fatalf("GET /api/now did not come from the server: %s", h.get("/api/now").body)
	}
	got := member(t, h.get(idPath("/api/records/", record.ID)).ok().object(), "record")
	if got["title"] != "Price in cents" {
		t.Errorf("GET /api/records/{id}: %v", got)
	}

	// A write reaches the server, with the app's label.
	created := h.post("/api/records", map[string]any{"projectId": project.ID, "kind": "note", "title": "From the app"})
	if created.status != http.StatusCreated && created.status != http.StatusOK {
		t.Fatalf("POST /api/records: %d %s", created.status, created.body)
	}
	results, err := upstream.store.List(core.RecordQuery{ProjectID: &project.ID})
	if err != nil || len(results) != 2 {
		t.Fatalf("the server's store holds %d records (%v), want 2", len(results), err)
	}

	// The query goes along.
	found := h.get("/api/search?q=cents").ok()
	if !strings.Contains(string(found.body), "Price in cents") {
		t.Errorf("GET /api/search?q=cents: %s", found.body)
	}
	// A JSON error of the server's API is passed on as it is.
	h.get("/api/records/999999").wantError(http.StatusNotFound, kindNotFound)
}

func TestForwardingKeepsTheKeyFromTheBrowser(t *testing.T) {
	upstream := newUpstream(t)
	h := newForwardingHarness(t, upstream, forwardKey, Deps{})
	project := h.project("Shop")

	answer := h.get(idPath("/api/projects/", project.ID, "/overview"), withHeader("Cookie", "browser=1"), withHeader("X-Other", "1"))
	answer.ok()
	for _, name := range []string{"Set-Cookie", "X-Server-Secret", "Www-Authenticate"} {
		if value := answer.header.Get(name); value != "" {
			t.Errorf("the server's %s reached the browser: %q", name, value)
		}
	}
	// The headers of the local server, not the upstream's.
	if answer.header.Get("Content-Security-Policy") == "" || answer.header.Get("Cache-Control") != "no-store" {
		t.Errorf("the local server's own headers are missing: %v", answer.header)
	}
	sent := upstream.seen()
	last := sent[len(sent)-1]
	if got := last.Header.Get("Authorization"); got != "Bearer "+forwardKey {
		t.Errorf("the server got Authorization %q, want the owner key", got)
	}
	for _, name := range []string{"Cookie", "X-Other", "Origin", "Sec-Fetch-Site", "Referer"} {
		if value := last.Header.Get(name); value != "" {
			t.Errorf("the browser's %s reached the server: %q", name, value)
		}
	}
	if strings.Contains(last.Header.Get("Authorization"), h.session) {
		t.Error("the browser's own secret reached the server")
	}

	// No answer of the local server holds the key: not meta, not an error.
	for _, path := range []string{"/api/meta", "/api/now", "/api/records/abc", "/api/nothing"} {
		got := h.get(path)
		if strings.Contains(string(got.body), forwardKey) {
			t.Errorf("GET %s answers with the owner key: %s", path, got.body)
		}
		for name, values := range got.header {
			if strings.Contains(strings.Join(values, " "), forwardKey) {
				t.Errorf("GET %s: header %s holds the owner key", path, name)
			}
		}
	}

	// Signing in is the local server's own: without the browser's secret nothing is forwarded.
	before := len(upstream.seen())
	h.get("/api/now", without("Authorization")).wantError(http.StatusUnauthorized, kindUnauthorized)
	h.get("/api/now", withHeader("Authorization", "Bearer "+forwardKey)).wantError(http.StatusUnauthorized, kindUnauthorized)
	h.post("/api/records", map[string]any{"title": "x"}, without("X-Troy")).wantError(http.StatusForbidden, kindForbidden)
	h.get("/api/now", withHeader("Origin", "http://evil.example")).wantError(http.StatusForbidden, kindForbidden)
	if after := len(upstream.seen()); after != before {
		t.Errorf("%d refused requests were forwarded", after-before)
	}
}

func TestForwardingAnswersThisMachinesEndpointsHere(t *testing.T) {
	upstream := newUpstream(t)
	connected := false
	h := newForwardingHarness(t, upstream, forwardKey, Deps{
		Clients: func() ([]Client, error) { return []Client{{ID: "codex", Name: "Codex", Installed: true}}, nil },
		Connect: func(id string) (string, error) { connected = true; return "Connected " + id, nil },
		Guide:   func() (string, string, string) { return "instructions", "hook", "rule" },
	})
	before := len(upstream.seen())
	if list := h.get("/api/clients").ok().array(); len(list) != 1 {
		t.Errorf("GET /api/clients: %v", list)
	}
	h.post("/api/clients/codex/connect", nil).ok()
	if !connected {
		t.Error("connect ran nowhere")
	}
	if guide := h.get("/api/guide").ok().object(); guide["hook"] != "hook" {
		t.Errorf("GET /api/guide: %v", guide)
	}
	h.post("/api/sign-in-code", nil).wantError(http.StatusForbidden, kindForbidden)
	if after := len(upstream.seen()); after != before {
		t.Errorf("%d requests about this machine went to the server", after-before)
	}

	// Meta: the server's data, this machine's version and the server's address.
	meta := h.get("/api/meta").ok().object()
	if meta["version"] != "0.3.0-test" || meta["remoteVersion"] != "0.3.0-server" || meta["dbPath"] != upstream.store.Path() {
		t.Errorf("GET /api/meta: %v", meta)
	}
	if host := strings.TrimPrefix(upstream.http.URL, "http://"); meta["remote"] != host {
		t.Errorf("meta.remote = %v, want %s", meta["remote"], host)
	}

	// /api/run is for the command line, and names the server.
	h.get("/api/run").wantError(http.StatusForbidden, kindForbidden)
	run := h.get("/api/run", withHeader("Authorization", "Bearer "+h.server.token)).ok().object()
	if run["remote"] != upstream.http.URL || run["database"] != filepath.Join(h.folder, "troy.db") {
		t.Errorf("GET /api/run: %v", run)
	}
}

func TestForwardingReachesOnlyTheRoutesOfTheAPI(t *testing.T) {
	upstream := newUpstream(t)
	h := newForwardingHarness(t, upstream, forwardKey, Deps{})
	before := len(upstream.seen())
	for _, path := range []string{"/api/nothing", "/api/records/1/2/3", "/api/../mcp", "/api/records/..", "/api/records/%2e%2e", "/api/links/..%2Fmcp"} {
		request, err := http.NewRequest(http.MethodGet, h.base+"/", nil)
		if err != nil {
			t.Fatal(err)
		}
		// As sent, without the cleaning a client might do.
		request.URL.Opaque = path
		request.Header.Set("Authorization", h.authorization())
		response, err := h.client.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if response.StatusCode != http.StatusNotFound {
			t.Errorf("GET %s: %d, want 404", path, response.StatusCode)
		}
	}
	h.delete("/api/links/..").wantError(http.StatusNotFound, kindNotFound)
	if after := len(upstream.seen()); after != before {
		for _, request := range upstream.seen()[before:] {
			t.Errorf("forwarded: %s %s", request.Method, request.URL.RequestURI())
		}
	}
	// A value is escaped on its way.
	h.get("/api/records/a%20b").wantError(http.StatusNotFound, kindNotFound)
	sent := upstream.seen()
	if got := sent[len(sent)-1].URL.EscapedPath(); got != "/api/records/a%20b" {
		t.Errorf("forwarded as %s", got)
	}
}

func TestForwardingSaysWhatWentWrongWithTheServer(t *testing.T) {
	upstream := newUpstream(t)

	// A key the server does not accept is not the browser's sign-in: no 401 reaches it.
	refused := newForwardingHarness(t, upstream, "a-key-the-server-does-not-know-0123456789", Deps{})
	message := refused.get("/api/now").wantError(http.StatusBadGateway, kindDatabase)
	if !strings.Contains(message, "owner key") || !strings.Contains(message, "troy remote status") {
		t.Errorf("a refused key: %q", message)
	}
	h := newForwardingHarness(t, upstream, forwardKey, Deps{})
	for _, test := range []struct {
		name    string
		handler http.HandlerFunc
		status  int
		says    string
	}{
		{"an older server without the API", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNotFound) }, http.StatusBadGateway, "does not serve the app"},
		{"a redirect", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Location", "https://elsewhere.example/")
			w.WriteHeader(http.StatusFound)
		}, http.StatusBadGateway, "redirect"},
		{"too many failed sign-ins", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusTooManyRequests) }, http.StatusServiceUnavailable, "too many failed sign-ins"},
		{"a proxy's page", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("<html>oops</html>"))
		}, http.StatusBadGateway, "answered with an error (500)"},
		{"a server that is not ready", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) }, http.StatusBadGateway, "answered with an error (503)"},
	} {
		upstream.failWith(test.handler)
		got := h.get("/api/now")
		message := got.wantError(test.status, kindDatabase)
		if !strings.Contains(message, test.says) || strings.Contains(string(got.body), "oops") {
			t.Errorf("%s: %q", test.name, message)
		}
		if got.header.Get("Location") != "" {
			t.Errorf("%s: a Location reached the browser", test.name)
		}
	}

	// A read is tried again while the server is not ready.
	tries := 0
	upstream.failWith(func(w http.ResponseWriter, r *http.Request) {
		tries++
		if tries < 2 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"dataVersion": 1, "doing": [], "projects": []}`))
	})
	h.get("/api/now").ok()
	// A write is not: the server may have done it.
	tries = 0
	upstream.failWith(func(w http.ResponseWriter, r *http.Request) {
		tries++
		w.WriteHeader(http.StatusServiceUnavailable)
	})
	h.post("/api/records", map[string]any{"title": "x"}).wantError(http.StatusBadGateway, kindDatabase)
	if tries != 1 {
		t.Errorf("a write was sent %d times", tries)
	}

	// A server that is gone.
	upstream.http.Close()
	message = h.post("/api/records", map[string]any{"title": "x"}).wantError(http.StatusBadGateway, kindDatabase)
	if !strings.Contains(message, "cannot reach the Troy server") {
		t.Errorf("a server that is gone: %q", message)
	}
}

func TestForwardingPassesTheEventStreamOn(t *testing.T) {
	upstream := newUpstream(t)
	h, stop := newStoppableForwarding(t, upstream, forwardKey, Deps{})
	project := h.project("Shop")
	stream := h.openStream()
	if got := stream.header.Get("Content-Type"); got != "text/event-stream" {
		t.Errorf("Content-Type %q", got)
	}
	// A write on the server, by anyone, is announced through this server.
	h.save(h.store, core.RecordDraft{ProjectID: project.ID, Kind: core.KindNote, Title: "News"})
	if version := stream.change(); version <= 0 {
		t.Errorf("data version %d", version)
	}

	// Stopping this server ends the stream at once, and the server's with it.
	stop()
	select {
	case <-stream.ended:
	case <-time.After(patience):
		t.Error("the stream outlived the server")
	}
}

func TestRunningFindsTheServerOfTheRemote(t *testing.T) {
	upstream := newUpstream(t)
	api, err := remote.NewAPI(remote.Settings{URL: upstream.http.URL, Key: forwardKey})
	if err != nil {
		t.Fatal(err)
	}
	// The folder of the local database is not there yet: remote mode opens no database.
	database := filepath.Join(t.TempDir(), "Troy", "troy.db")
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan error, 1)
	ready := make(chan struct{})
	go func() {
		done <- run(ctx, Options{Upstream: api, Database: database, Version: "0.3.0-test"}, settings{
			listening: func(net.Addr, string) { close(ready) },
		})
	}()
	select {
	case <-ready:
	case err := <-done:
		t.Fatalf("run: %v", err)
	case <-time.After(patience):
		t.Fatal("the server did not start")
	}
	defer func() {
		stop()
		<-done
	}()
	if _, ok := Running(database, upstream.http.URL); !ok {
		t.Error("Running does not find the server of the remote")
	}
	if address, ok := Running(database, ""); ok {
		t.Errorf("Running for the local database found the server of the remote: %s", address)
	}
	if address, ok := Running(database, "https://another.example"); ok {
		t.Errorf("Running for another remote found it: %s", address)
	}
	state, found := readState(StatePath(database))
	if !found || state.Remote != upstream.http.URL || strings.Contains(mustJSON(t, state), forwardKey) {
		t.Errorf("state file: %+v", state)
	}
}

func mustJSON(t *testing.T, value any) string {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
