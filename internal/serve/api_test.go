package serve

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

// The app's API under /api/: what a `troy ui` in remote mode forwards to.

func apiRequest(method, path, body string, header map[string]string) request {
	merged := map[string]string{"X-Troy": "1"}
	for name, value := range header {
		merged[name] = value
	}
	return request{method: method, path: path, body: body, header: merged}
}

func jsonError(t *testing.T, recorder *httptest.ResponseRecorder) string {
	t.Helper()
	var value struct {
		Error struct {
			Kind    string `json:"kind"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &value); err != nil || value.Error.Kind == "" {
		t.Fatalf("not an error of the API (%v): %q", err, recorder.Body.String())
	}
	return value.Error.Message
}

func TestAPIRequiresTheOwnerKey(t *testing.T) {
	f := newFixture(t, nil)
	for name, header := range map[string]map[string]string{
		"missing":      {},
		"wrong":        {"Authorization": "Bearer wrong"},
		"not bearer":   {"Authorization": "Basic " + testKey},
		"key as query": {},
	} {
		path := "/api/meta"
		if name == "key as query" {
			path += "?key=" + testKey
		}
		recorder := f.do(request{method: http.MethodGet, path: path, header: header, noKey: true})
		statusOf(t, recorder, http.StatusUnauthorized)
		if recorder.Header().Get("WWW-Authenticate") != `Bearer realm="troy"` || recorder.Body.Len() != 0 {
			t.Errorf("%s: %v %q", name, recorder.Header(), recorder.Body.String())
		}
	}
	// Nothing without the key touches the database.
	if _, err := os.Stat(f.db); err == nil {
		t.Error("requests without the key opened the database")
	}

	recorder := f.do(request{method: http.MethodGet, path: "/api/meta"})
	statusOf(t, recorder, http.StatusOK)
	var meta map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &meta); err != nil || meta["dbPath"] != f.db {
		t.Errorf("meta %v (%v)", meta, err)
	}
	if strings.Contains(recorder.Body.String(), testKey) {
		t.Error("meta holds the key")
	}
}

func TestAPIRefusesWebPagesBeforeTheKey(t *testing.T) {
	f := newFixture(t, nil)
	for _, header := range []map[string]string{
		{"Origin": "https://example.com"},
		{"Origin": "null"},
		{"Sec-Fetch-Site": "cross-site"},
		{"Sec-Fetch-Site": "same-origin"},
		{"Sec-Fetch-Site": "none"},
	} {
		// With the key: refused all the same.
		recorder := f.do(request{method: http.MethodGet, path: "/api/now", header: header})
		statusOf(t, recorder, http.StatusForbidden)
		if recorder.Body.Len() != 0 {
			t.Errorf("%v: body %q", header, recorder.Body.String())
		}
	}
	// Without the key, as often as a page likes: never counted as a failed sign-in.
	for range failureBudget + 5 {
		statusOf(t, f.do(request{method: http.MethodGet, path: "/api/now", header: map[string]string{"Sec-Fetch-Site": "cross-site"}, noKey: true}), http.StatusForbidden)
		statusOf(t, f.do(request{method: http.MethodGet, path: "/api/now", header: map[string]string{"Origin": "https://example.com"}, noKey: true}), http.StatusForbidden)
	}
	statusOf(t, f.do(request{method: http.MethodGet, path: "/api/now", header: map[string]string{"Authorization": "Bearer wrong"}, noKey: true}), http.StatusUnauthorized)
	// /mcp refuses Origin as before.
	statusOf(t, f.post(pingBody, map[string]string{"Origin": "https://example.com"}), http.StatusForbidden)
}

func TestAPIAndMCPShareTheFailureBudget(t *testing.T) {
	f := newFixture(t, nil)
	wrong := map[string]string{"Authorization": "Bearer wrong"}
	for attempt := 1; attempt <= failureBudget; attempt++ {
		statusOf(t, f.do(request{method: http.MethodGet, path: "/api/now", header: wrong, noKey: true}), http.StatusUnauthorized)
	}
	recorder := f.do(request{method: http.MethodGet, path: "/api/now", header: wrong, noKey: true})
	statusOf(t, recorder, http.StatusTooManyRequests)
	if recorder.Header().Get("Retry-After") == "" {
		t.Error("no Retry-After")
	}
	statusOf(t, f.post(pingBody, wrong), http.StatusTooManyRequests)
	// The owner is never limited.
	statusOf(t, f.do(request{method: http.MethodGet, path: "/api/now"}), http.StatusOK)
}

func TestAPIRoutes(t *testing.T) {
	f := newFixture(t, func(c *Config) {
		c.Stats = func(days int) (any, bool, error) { return map[string]any{"exists": true, "days": days}, true, nil }
	})
	statusOf(t, f.do(request{method: http.MethodGet, path: "/api/now"}), http.StatusOK)

	// Writes need X-Troy, as in the app's own server.
	recorder := f.do(request{method: http.MethodPost, path: "/api/projects", body: `{"name":"Shop"}`})
	statusOf(t, recorder, http.StatusForbidden)
	jsonError(t, recorder)
	recorder = f.do(apiRequest(http.MethodPost, "/api/projects", `{"name":"Shop"}`, nil))
	if recorder.Code != http.StatusCreated && recorder.Code != http.StatusOK {
		t.Fatalf("POST /api/projects: %d %s", recorder.Code, recorder.Body.String())
	}
	recorder = f.do(request{method: http.MethodGet, path: "/api/projects"})
	statusOf(t, recorder, http.StatusOK)
	if !strings.Contains(recorder.Body.String(), `"Shop"`) {
		t.Errorf("projects: %s", recorder.Body.String())
	}
	// The project is the database's, as an agent sees it over /mcp.
	if names := projectNames(t, f.db); len(names) != 1 || names[0] != "Shop" {
		t.Errorf("the database holds %v", names)
	}
	recorder = f.do(request{method: http.MethodGet, path: "/api/stats?days=3"})
	statusOf(t, recorder, http.StatusOK)
	if !strings.Contains(recorder.Body.String(), `"days":3`) {
		t.Errorf("stats: %s", recorder.Body.String())
	}

	// The endpoints about a machine are a `troy ui`'s own: the server has none of them.
	for _, route := range [][2]string{
		{http.MethodGet, "/api/clients"}, {http.MethodPost, "/api/clients/codex/connect"},
		{http.MethodPost, "/api/clients/codex/disconnect"}, {http.MethodGet, "/api/guide"},
		{http.MethodPost, "/api/sign-in-code"}, {http.MethodGet, "/api/run"},
		{http.MethodGet, "/api/nothing"}, {http.MethodGet, "/api/records/1/2"},
	} {
		recorder := f.do(apiRequest(route[0], route[1], "", nil))
		statusOf(t, recorder, http.StatusNotFound)
		jsonError(t, recorder)
	}
	// Paths beside /api/ stay plain 404s, with or without the key.
	for _, path := range []string{"/api", "/apix", "/API/now", "/x/api/now"} {
		for _, noKey := range []bool{false, true} {
			recorder := f.do(request{method: http.MethodGet, path: path, noKey: noKey})
			statusOf(t, recorder, http.StatusNotFound)
			if recorder.Body.Len() != 0 {
				t.Errorf("%s: body %q", path, recorder.Body.String())
			}
		}
	}
	// Every answer carries the server's headers.
	recorder = f.do(request{method: http.MethodGet, path: "/api/now"})
	for header, want := range map[string]string{"Cache-Control": "no-store", "X-Content-Type-Options": "nosniff", "Referrer-Policy": "no-referrer"} {
		if got := recorder.Header().Get(header); got != want {
			t.Errorf("%s is %q", header, got)
		}
	}
	// The log names the path, never the query.
	f.do(request{method: http.MethodGet, path: "/api/search?q=secret-words"})
	if strings.Contains(f.log.String(), "secret-words") || !strings.Contains(f.log.String(), `"/api/search"`) {
		t.Errorf("log:\n%s", f.log.String())
	}
}

func TestAPIRequestsAndStreamsAreBoundedApart(t *testing.T) {
	f := newFixture(t, func(c *Config) { c.MaxInFlight, c.MaxStreams = 1, 1 })
	f.server.streams <- struct{}{}
	recorder := f.do(request{method: http.MethodGet, path: "/api/events"})
	statusOf(t, recorder, http.StatusServiceUnavailable)
	if recorder.Header().Get("Retry-After") == "" {
		t.Error("no Retry-After")
	}
	// An open stream does not hold a request up.
	statusOf(t, f.do(request{method: http.MethodGet, path: "/api/now"}), http.StatusOK)
	<-f.server.streams

	f.server.slots <- struct{}{}
	statusOf(t, f.do(request{method: http.MethodGet, path: "/api/now"}), http.StatusServiceUnavailable)
	statusOf(t, f.post(pingBody, troySession(1)), http.StatusServiceUnavailable)
	<-f.server.slots
	if len(f.server.slots) != 0 || len(f.server.streams) != 0 {
		t.Error("a request kept its slot")
	}
}

// The event stream lives longer than the server lets a request take to be read, and ends when
// the server stops.
func TestAPIEventStreamOutlivesTheReadTimeoutAndEndsOnShutdown(t *testing.T) {
	saved := readTimeout
	readTimeout = 200 * time.Millisecond
	t.Cleanup(func() { readTimeout = saved })

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server, err := New(Config{Database: t.TempDir() + "/troy.db", Key: testKey, Listener: listener})
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- server.Run(ctx) }()
	base := "http://" + listener.Addr().String()

	call := func(method, path, body string) *http.Response {
		t.Helper()
		request, _ := http.NewRequest(method, base+path, strings.NewReader(body))
		request.Header.Set("Authorization", "Bearer "+testKey)
		request.Header.Set("X-Troy", "1")
		request.Header.Set("Content-Type", "application/json")
		var response *http.Response
		for range 100 {
			if response, err = http.DefaultClient.Do(request); err == nil {
				return response
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal(err)
		return nil
	}
	stream := call(http.MethodGet, "/api/events", "")
	if stream.StatusCode != http.StatusOK || stream.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatalf("GET /api/events: %d %v", stream.StatusCode, stream.Header)
	}
	lines := make(chan string, 100)
	go func() {
		defer close(lines)
		scanner := bufio.NewScanner(stream.Body)
		for scanner.Scan() {
			lines <- scanner.Text()
		}
	}()
	time.Sleep(3 * readTimeout)
	created := call(http.MethodPost, "/api/projects", `{"name":"Shop"}`)
	io.Copy(io.Discard, created.Body)
	created.Body.Close()
	deadline := time.After(10 * time.Second)
	for changed := false; !changed; {
		select {
		case line, open := <-lines:
			if !open {
				t.Fatal("the stream ended before the change came")
			}
			changed = line == "event: change"
		case <-deadline:
			t.Fatal("no change came on the stream")
		}
	}

	stop()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
	case <-time.After(shutdownGrace / 2):
		t.Fatal("an open stream held the shutdown up")
	}
	for range lines {
	}
	stream.Body.Close()
}
