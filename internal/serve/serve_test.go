package serve

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sjk0503/troy/internal/core"
	"github.com/sjk0503/troy/internal/mcp"
	"github.com/sjk0503/troy/internal/sqlitedb"
)

const testKey = "test-owner-key-0123456789-abcdefghij"

type clock struct {
	lock sync.Mutex
	at   time.Time
}

func (c *clock) now() time.Time {
	c.lock.Lock()
	defer c.lock.Unlock()
	return c.at
}

func (c *clock) advance(by time.Duration) {
	c.lock.Lock()
	defer c.lock.Unlock()
	c.at = c.at.Add(by)
}

type fixture struct {
	t       *testing.T
	server  *Server
	handler http.Handler
	log     *bytes.Buffer
	clock   *clock
	db      string
}

func newFixture(t *testing.T, change func(*Config)) *fixture {
	t.Helper()
	f := &fixture{t: t, log: &bytes.Buffer{}, clock: &clock{at: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)}}
	f.db = filepath.Join(t.TempDir(), "troy.db")
	config := Config{Database: f.db, Key: testKey, Log: f.log, Now: f.clock.now}
	if change != nil {
		change(&config)
	}
	server, err := New(config)
	if err != nil {
		t.Fatal(err)
	}
	f.server, f.handler = server, server.Handler()
	t.Cleanup(server.Close)
	return f
}

type request struct {
	method, path, body string
	header             map[string]string
	noKey              bool
}

func (f *fixture) do(r request) *httptest.ResponseRecorder {
	f.t.Helper()
	if r.method == "" {
		r.method = http.MethodPost
	}
	if r.path == "" {
		r.path = "/mcp"
	}
	req := httptest.NewRequest(r.method, r.path, strings.NewReader(r.body))
	if r.method == http.MethodPost {
		req.Header.Set("Content-Type", "application/json")
	}
	if !r.noKey {
		req.Header.Set("Authorization", "Bearer "+testKey)
	}
	for name, value := range r.header {
		if value == "" {
			req.Header.Del(name)
		} else {
			req.Header.Set(name, value)
		}
	}
	recorder := httptest.NewRecorder()
	f.handler.ServeHTTP(recorder, req)
	return recorder
}

func (f *fixture) post(body string, header map[string]string) *httptest.ResponseRecorder {
	return f.do(request{body: body, header: header})
}

const (
	initializeBody = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"test-client","version":"1"}}}`
	listBody       = `{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`
	pingBody       = `{"jsonrpc":"2.0","id":3,"method":"ping"}`
)

func troySession(n int) map[string]string {
	return map[string]string{"Troy-Session": fmt.Sprintf("session-number-%04d", n)}
}

// session is the headers of session n, started with `initialize` when the server does not
// know it yet: any other message for an unknown Troy-Session answers 404.
func (f *fixture) session(n int) map[string]string {
	f.t.Helper()
	header := troySession(n)
	f.server.pool.lock.Lock()
	_, known := f.server.pool.entries["t:"+header["Troy-Session"]]
	f.server.pool.lock.Unlock()
	if !known {
		statusOf(f.t, f.post(initializeBody, header), http.StatusOK)
	}
	return header
}

func statusOf(t *testing.T, recorder *httptest.ResponseRecorder, want int) {
	t.Helper()
	if recorder.Code != want {
		t.Fatalf("status %d, want %d; body %q", recorder.Code, want, recorder.Body.String())
	}
}

func TestSignInRequiresTheOwnerKey(t *testing.T) {
	f := newFixture(t, nil)
	for name, header := range map[string]map[string]string{
		"missing":   {"Authorization": ""},
		"wrong":     {"Authorization": "Bearer " + strings.Repeat("x", 40)},
		"no scheme": {"Authorization": testKey},
		"basic":     {"Authorization": "Basic " + testKey},
		"prefix":    {"Authorization": "Bearer " + testKey[:20]},
		"suffixed":  {"Authorization": "Bearer " + testKey + "x"},
	} {
		recorder := f.post(pingBody, header)
		statusOf(t, recorder, http.StatusUnauthorized)
		if recorder.Header().Get("WWW-Authenticate") != `Bearer realm="troy"` {
			t.Errorf("%s: WWW-Authenticate %q", name, recorder.Header().Get("WWW-Authenticate"))
		}
		if recorder.Body.Len() != 0 {
			t.Errorf("%s: body %q", name, recorder.Body.String())
		}
	}
	statusOf(t, f.post(pingBody, f.session(1)), http.StatusOK)
	// The key is checked before the body is read: a body that is too large is still a 401.
	big := strings.Repeat("a", MaxBodyBytes+10)
	statusOf(t, f.do(request{body: big, header: map[string]string{"Authorization": "Bearer nope"}}), http.StatusUnauthorized)
}

func TestFailureLimiter(t *testing.T) {
	f := newFixture(t, nil)
	wrong := map[string]string{"Authorization": "Bearer wrong"}
	for attempt := 1; attempt <= failureBudget; attempt++ {
		statusOf(t, f.post(pingBody, wrong), http.StatusUnauthorized)
	}
	recorder := f.post(pingBody, wrong)
	statusOf(t, recorder, http.StatusTooManyRequests)
	if recorder.Header().Get("Retry-After") == "" {
		t.Error("no Retry-After")
	}
	// The owner is never limited.
	statusOf(t, f.post(pingBody, f.session(1)), http.StatusOK)
	statusOf(t, f.post(pingBody, wrong), http.StatusTooManyRequests)
	// When the minute is over the budget starts again.
	f.clock.advance(failureWindow)
	statusOf(t, f.post(pingBody, wrong), http.StatusUnauthorized)
}

func TestOriginIsRefused(t *testing.T) {
	f := newFixture(t, nil)
	statusOf(t, f.post(pingBody, map[string]string{"Origin": "https://example.com"}), http.StatusForbidden)
	// Also without the key, and without counting against the failure budget.
	for range failureBudget + 5 {
		statusOf(t, f.post(pingBody, map[string]string{"Origin": "https://example.com", "Authorization": ""}), http.StatusForbidden)
	}
	statusOf(t, f.post(pingBody, map[string]string{"Authorization": "Bearer wrong"}), http.StatusUnauthorized)
}

func TestContentTypeAndBodySize(t *testing.T) {
	f := newFixture(t, nil)
	statusOf(t, f.post(pingBody, map[string]string{"Content-Type": "text/plain"}), http.StatusUnsupportedMediaType)
	statusOf(t, f.post(pingBody, map[string]string{"Content-Type": "application/json-seq"}), http.StatusUnsupportedMediaType)
	statusOf(t, f.post(pingBody, map[string]string{"Content-Type": "application/json; charset=utf-8", "Troy-Session": f.session(1)["Troy-Session"]}), http.StatusOK)
	statusOf(t, f.post(strings.Repeat(" ", MaxBodyBytes+1), f.session(1)), http.StatusRequestEntityTooLarge)
	statusOf(t, f.post("", f.session(1)), http.StatusBadRequest)
}

func TestMethodsAndRoutes(t *testing.T) {
	f := newFixture(t, nil)
	recorder := f.do(request{method: http.MethodGet, path: "/mcp"})
	statusOf(t, recorder, http.StatusMethodNotAllowed)
	if recorder.Header().Get("Allow") != "POST, DELETE" {
		t.Errorf("Allow %q", recorder.Header().Get("Allow"))
	}
	statusOf(t, f.do(request{method: http.MethodPut, path: "/mcp"}), http.StatusMethodNotAllowed)
	// A GET needs the key as well.
	statusOf(t, f.do(request{method: http.MethodGet, path: "/mcp", noKey: true}), http.StatusUnauthorized)

	recorder = f.do(request{method: http.MethodGet, path: "/healthz", noKey: true})
	statusOf(t, recorder, http.StatusOK)
	if recorder.Body.String() != "ok\n" {
		t.Errorf("healthz %q", recorder.Body.String())
	}
	recorder = f.do(request{method: http.MethodGet, path: "/robots.txt", noKey: true})
	statusOf(t, recorder, http.StatusOK)
	if recorder.Body.String() != "User-agent: *\nDisallow: /\n" {
		t.Errorf("robots %q", recorder.Body.String())
	}
	for _, path := range []string{"/", "/mcp/", "/MCP", "/healthz/", "/admin", "/../mcp"} {
		recorder = f.do(request{method: http.MethodGet, path: path, noKey: true})
		statusOf(t, recorder, http.StatusNotFound)
		if recorder.Body.Len() != 0 {
			t.Errorf("%s: body %q", path, recorder.Body.String())
		}
	}
	if _, err := os.Stat(f.db); err == nil {
		t.Error("health checks and unknown paths created the database")
	}
}

func TestResponseHeaders(t *testing.T) {
	f := newFixture(t, nil)
	for name, recorder := range map[string]*httptest.ResponseRecorder{
		"healthz": f.do(request{method: http.MethodGet, path: "/healthz", noKey: true}),
		"404":     f.do(request{method: http.MethodGet, path: "/x", noKey: true}),
		"401":     f.do(request{noKey: true}),
		"mcp":     f.post(pingBody, f.session(1)),
		"405":     f.do(request{method: http.MethodGet}),
	} {
		for header, want := range map[string]string{
			"Cache-Control": "no-store", "X-Content-Type-Options": "nosniff", "Referrer-Policy": "no-referrer",
		} {
			if got := recorder.Header().Get(header); got != want {
				t.Errorf("%s: %s is %q", name, header, got)
			}
		}
	}
}

func TestInitializeMintsASessionID(t *testing.T) {
	f := newFixture(t, nil)
	recorder := f.post(initializeBody, nil)
	statusOf(t, recorder, http.StatusOK)
	id := recorder.Header().Get("Mcp-Session-Id")
	if !validSessionID(id) {
		t.Fatalf("session id %q", id)
	}
	if recorder.Header().Get("Content-Type") != "application/json" || !strings.Contains(recorder.Body.String(), `"result"`) {
		t.Errorf("reply %q (%s)", recorder.Body.String(), recorder.Header().Get("Content-Type"))
	}
	other := f.post(initializeBody, nil).Header().Get("Mcp-Session-Id")
	if other == id {
		t.Error("two initializes got the same id")
	}
	recorder = f.post(listBody, map[string]string{"Mcp-Session-Id": id})
	statusOf(t, recorder, http.StatusOK)
	if !strings.Contains(recorder.Body.String(), "troy_save") {
		t.Errorf("tools/list: %q", recorder.Body.String())
	}
	if recorder.Header().Get("Mcp-Session-Id") != "" {
		t.Error("the id is handed out once, by initialize")
	}
	statusOf(t, f.post(listBody, map[string]string{"Mcp-Session-Id": strings.Repeat("a", 32)}), http.StatusNotFound)
	statusOf(t, f.post(listBody, map[string]string{"Mcp-Session-Id": "short"}), http.StatusNotFound)
	// Neither a session nor initialize nor the stateless revision.
	statusOf(t, f.post(listBody, nil), http.StatusBadRequest)
}

func TestTroySessionStartsASessionAndKeepsItsLabel(t *testing.T) {
	f := newFixture(t, nil)
	a, b := f.session(1), f.session(2)
	statusOf(t, f.post(initializeBody, a), http.StatusOK)
	if f.post(initializeBody, a).Header().Get("Mcp-Session-Id") != "" {
		t.Error("a bridge names its own session: no id is minted")
	}
	statusOf(t, f.post(initializeBody, b), http.StatusOK)
	label := func(n int) string {
		return f.server.pool.entries["t:"+f.session(n)["Troy-Session"]].server.AgentLabel()
	}
	first := label(1)
	statusOf(t, f.post(listBody, a), http.StatusOK)
	statusOf(t, f.post(pingBody, a), http.StatusOK)
	if label(1) != first || !strings.HasPrefix(first, "test-client/") {
		t.Errorf("label changed or unexpected: %q then %q", first, label(1))
	}
	if label(2) == first {
		t.Errorf("two sessions share the label %q", first)
	}
	if f.server.pool.count() != 2 {
		t.Errorf("%d sessions", f.server.pool.count())
	}
	// Troy-Agent is passed on to the mcp.Server (what it does with it is tested in internal/mcp).
	statusOf(t, f.post(pingBody, map[string]string{"Troy-Session": a["Troy-Session"], "Troy-Agent": "ci-runner"}), http.StatusOK)
	// A Troy-Session of the wrong shape.
	for _, bad := range []string{"short", strings.Repeat("a", 129), "has space in it 1234", "semi;colon;1234567"} {
		statusOf(t, f.post(pingBody, map[string]string{"Troy-Session": bad}), http.StatusBadRequest)
	}
}

func TestToolsWorkThroughASession(t *testing.T) {
	f := newFixture(t, nil)
	h := f.session(1)
	call := func(id int, name, arguments string) string {
		recorder := f.post(fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":{"name":%q,"arguments":%s}}`, id, name, arguments), h)
		statusOf(t, recorder, http.StatusOK)
		var reply struct {
			Result struct {
				IsError bool `json:"isError"`
				Content []struct {
					Text string `json:"text"`
				} `json:"content"`
			} `json:"result"`
		}
		if err := json.Unmarshal(recorder.Body.Bytes(), &reply); err != nil || len(reply.Result.Content) == 0 {
			t.Fatalf("%s: %v %q", name, err, recorder.Body.String())
		}
		if reply.Result.IsError {
			t.Fatalf("%s failed: %s", name, reply.Result.Content[0].Text)
		}
		return reply.Result.Content[0].Text
	}
	call(1, "troy_new_project", `{"name":"Shop"}`)
	if text := call(2, "troy_projects", `{}`); !strings.Contains(text, "Shop") {
		t.Errorf("projects: %s", text)
	}
	call(3, "troy_save", `{"project":"Shop","kind":"task","title":"Write the cart","status":"doing"}`)
	text := call(4, "troy_read", `{"ids":[1]}`)
	label := f.server.pool.entries["t:"+h["Troy-Session"]].server.AgentLabel()
	if !strings.Contains(text, label) {
		t.Errorf("the record does not name the session's label %q:\n%s", label, text)
	}
}

func TestNotificationsAnswer202(t *testing.T) {
	f := newFixture(t, nil)
	recorder := f.post(`{"jsonrpc":"2.0","method":"notifications/initialized"}`, f.session(1))
	statusOf(t, recorder, http.StatusAccepted)
	if recorder.Body.Len() != 0 {
		t.Errorf("body %q", recorder.Body.String())
	}
	statusOf(t, f.post(`{"jsonrpc":"2.0","id":5,"result":{}}`, f.session(1)), http.StatusAccepted)
}

func TestBadMessagesGetAnswers(t *testing.T) {
	f := newFixture(t, nil)
	recorder := f.post(`{not json`, f.session(1))
	statusOf(t, recorder, http.StatusOK)
	if !strings.Contains(recorder.Body.String(), "-32700") {
		t.Errorf("reply %q", recorder.Body.String())
	}
	statusOf(t, f.post(`{not json`, nil), http.StatusBadRequest)
}

func TestStatelessRequestsShareASessionPerClient(t *testing.T) {
	f := newFixture(t, nil)
	stateless := func(client string) string {
		info := ""
		if client != "" {
			info = fmt.Sprintf(`,"io.modelcontextprotocol/clientInfo":{"name":%q,"version":"1"}`, client)
		}
		return `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28"` + info + `}}}`
	}
	for range 3 {
		statusOf(t, f.post(stateless("Agent One"), nil), http.StatusOK)
	}
	statusOf(t, f.post(stateless("agent two"), nil), http.StatusOK)
	statusOf(t, f.post(stateless(""), nil), http.StatusOK)
	statusOf(t, f.post(stateless(""), nil), http.StatusOK)
	if f.server.pool.count() != 3 {
		t.Errorf("%d sessions, want one per client name and one anonymous", f.server.pool.count())
	}
	// A named session wins over the stateless rule.
	statusOf(t, f.post(stateless("Agent One"), f.session(1)), http.StatusOK)
	if f.server.pool.count() != 4 {
		t.Errorf("%d sessions", f.server.pool.count())
	}
}

func TestDeleteEndsTheSession(t *testing.T) {
	f := newFixture(t, nil)
	id := f.post(initializeBody, nil).Header().Get("Mcp-Session-Id")
	entry := f.server.pool.entries["m:"+id]
	headers := map[string]string{"Mcp-Session-Id": id}
	statusOf(t, f.do(request{method: http.MethodDelete, header: headers}), http.StatusNoContent)
	if !entry.closed {
		t.Error("the mcp.Server was not closed")
	}
	statusOf(t, f.do(request{method: http.MethodDelete, header: headers}), http.StatusNotFound)
	statusOf(t, f.post(listBody, headers), http.StatusNotFound)
	statusOf(t, f.do(request{method: http.MethodDelete}), http.StatusNotFound)
	statusOf(t, f.do(request{method: http.MethodDelete, noKey: true}), http.StatusUnauthorized)
	// A Troy-Session is ended the same way. A message other than `initialize` for it is then
	// refused (the client starts the session over), and `initialize` starts a new one.
	statusOf(t, f.post(pingBody, f.session(1)), http.StatusOK)
	statusOf(t, f.do(request{method: http.MethodDelete, header: troySession(1)}), http.StatusNoContent)
	statusOf(t, f.do(request{method: http.MethodDelete, header: troySession(1)}), http.StatusNotFound)
	statusOf(t, f.post(pingBody, troySession(1)), http.StatusNotFound)
	statusOf(t, f.post(initializeBody, troySession(1)), http.StatusOK)
	statusOf(t, f.post(pingBody, troySession(1)), http.StatusOK)
}

func TestPlaceHeader(t *testing.T) {
	f := newFixture(t, nil)
	statusOf(t, f.post(pingBody, map[string]string{"Troy-Session": f.session(1)["Troy-Session"], "Troy-Place": "!!not base64!!"}), http.StatusBadRequest)
	encoded, _ := mcp.EncodePlace(mcp.Place{Folder: "/Users/me/dev/shop", Canonical: "/Users/me/dev/shop"})
	statusOf(t, f.post(pingBody, map[string]string{"Troy-Session": f.session(1)["Troy-Session"], "Troy-Place": encoded}), http.StatusOK)
	empty, _ := mcp.EncodePlace(mcp.Place{})
	statusOf(t, f.post(pingBody, map[string]string{"Troy-Session": f.session(1)["Troy-Session"], "Troy-Place": empty}), http.StatusBadRequest)
	if f.server.pool.count() != 1 {
		t.Errorf("a bad place started %d sessions", f.server.pool.count())
	}
}

func TestSessionCapEvictsTheOneUnusedLongest(t *testing.T) {
	f := newFixture(t, func(c *Config) { c.MaxSessions = 3 })
	entries := map[int]*entry{}
	for n := 1; n <= 3; n++ {
		statusOf(t, f.post(pingBody, f.session(n)), http.StatusOK)
		entries[n] = f.server.pool.entries["t:"+f.session(n)["Troy-Session"]]
		f.clock.advance(time.Minute)
	}
	// Using session 1 again makes session 2 the one unused longest.
	statusOf(t, f.post(pingBody, f.session(1)), http.StatusOK)
	f.clock.advance(time.Minute)
	statusOf(t, f.post(pingBody, f.session(4)), http.StatusOK)
	f.server.pool.wait()
	if f.server.pool.count() != 3 {
		t.Fatalf("%d sessions, cap is 3", f.server.pool.count())
	}
	if !entries[2].closed || entries[1].closed || entries[3].closed {
		t.Errorf("closed: 1=%v 2=%v 3=%v", entries[1].closed, entries[2].closed, entries[3].closed)
	}
	// An evicted Mcp-Session-Id is gone: the client starts over.
	id := f.post(initializeBody, nil).Header().Get("Mcp-Session-Id")
	for n := 10; n < 14; n++ {
		f.clock.advance(time.Minute)
		statusOf(t, f.post(pingBody, f.session(n)), http.StatusOK)
	}
	statusOf(t, f.post(pingBody, map[string]string{"Mcp-Session-Id": id}), http.StatusNotFound)
	if f.server.pool.count() > 3 {
		t.Errorf("%d sessions", f.server.pool.count())
	}
}

func TestIdleSessionsExpire(t *testing.T) {
	f := newFixture(t, nil)
	id := f.post(initializeBody, nil).Header().Get("Mcp-Session-Id")
	entry := f.server.pool.entries["m:"+id]
	one := f.session(1)
	f.clock.advance(DefaultIdleExpiry - time.Hour)
	statusOf(t, f.post(pingBody, one), http.StatusOK) // keeps session 1 alive
	f.clock.advance(time.Hour + time.Minute)
	f.server.pool.expire()
	f.server.pool.wait()
	if f.server.pool.count() != 1 || !entry.closed {
		t.Fatalf("%d sessions, closed=%v", f.server.pool.count(), entry.closed)
	}
	statusOf(t, f.post(pingBody, map[string]string{"Mcp-Session-Id": id}), http.StatusNotFound)
	// A session the janitor has not reached yet is still refused when it is looked up late.
	f.clock.advance(DefaultIdleExpiry + time.Minute)
	first := f.server.pool.entries["t:"+one["Troy-Session"]]
	statusOf(t, f.post(pingBody, one), http.StatusNotFound)
	f.server.pool.wait()
	if !first.closed || f.server.pool.entries["t:"+one["Troy-Session"]] != nil {
		t.Error("an expired session was used again")
	}
	statusOf(t, f.post(initializeBody, one), http.StatusOK)
	if f.server.pool.entries["t:"+one["Troy-Session"]] == first {
		t.Error("an expired session came back")
	}
}

func TestSessionsRunSideBySideAndRequestsOfOneInOrder(t *testing.T) {
	f := newFixture(t, nil)
	var wait sync.WaitGroup
	for n := 1; n <= 8; n++ {
		header := f.session(n)
		for range 5 {
			wait.Add(1)
			go func() {
				defer wait.Done()
				recorder := f.post(listBody, header)
				if recorder.Code != http.StatusOK {
					t.Errorf("status %d", recorder.Code)
				}
			}()
		}
	}
	wait.Wait()
	if f.server.pool.count() != 8 {
		t.Errorf("%d sessions", f.server.pool.count())
	}
}

func TestKeyMustBeLongEnoughAndNeverAppearsInLogs(t *testing.T) {
	for _, key := range []string{"", "short", strings.Repeat("k", MinKeyLength-1), strings.Repeat("k", 31) + " ", strings.Repeat("k", 31) + "\n"} {
		_, err := New(Config{Database: "x.db", Key: key})
		if err == nil {
			t.Errorf("key %q was accepted", key)
		} else if key != "" && strings.Contains(err.Error(), key) {
			t.Errorf("the error repeats the key: %v", err)
		}
	}
	if _, err := New(Config{Database: "x.db", Key: strings.Repeat("k", MinKeyLength)}); err != nil {
		t.Errorf("a key of %d characters: %v", MinKeyLength, err)
	}
	f := newFixture(t, nil)
	f.session(1)
	statusOf(t, f.post(pingBody, map[string]string{"Authorization": "Bearer secret-attempt-value"}), http.StatusUnauthorized)
	for _, secret := range []string{testKey, "secret-attempt-value", f.session(1)["Troy-Session"], "test-client"} {
		if strings.Contains(f.log.String(), secret) {
			t.Errorf("the log holds %q:\n%s", secret, f.log.String())
		}
	}
	lines := strings.Split(strings.TrimSpace(f.log.String()), "\n")
	if len(lines) != 2 || !strings.HasPrefix(lines[0], `POST "/mcp" 200 `) || !strings.HasPrefix(lines[1], `POST "/mcp" 401 `) {
		t.Errorf("log lines: %q", lines)
	}
}

// MARK: Importing a database

func makeTroyDatabase(t *testing.T, path, project string) {
	t.Helper()
	store, err := core.Open(path, core.Options{Agent: "test"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateProject(project, "", nil); err != nil {
		t.Fatal(err)
	}
	store.Close()
}

func projectNames(t *testing.T, path string) []string {
	t.Helper()
	store, err := core.Open(path, core.Options{Agent: "test"})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	projects, err := store.Projects(true)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, project := range projects {
		names = append(names, project.Project.Name)
	}
	return names
}

func TestImportReplacesTheDatabaseAndKeepsTheOldOne(t *testing.T) {
	folder := t.TempDir()
	db := filepath.Join(folder, "troy.db")
	makeTroyDatabase(t, db, "Old")
	makeTroyDatabase(t, db+".import", "Imported")
	// Stand-ins for the files of a running database.
	for _, suffix := range []string{"-wal", "-shm"} {
		if err := os.WriteFile(db+suffix, []byte("left over"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	at := time.Date(2026, 12, 3, 9, 8, 7, 0, time.UTC)
	replaced, imported, err := ImportDatabase(db, at)
	if err != nil || !imported {
		t.Fatalf("imported=%v err=%v", imported, err)
	}
	if want := db + ".replaced-20261203T090807Z"; replaced != want {
		t.Fatalf("replaced %q, want %q", replaced, want)
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		if _, err := os.Stat(replaced + suffix); err != nil {
			t.Errorf("%s was not kept: %v", suffix, err)
		}
		if _, err := os.Stat(db + suffix); err == nil {
			t.Errorf("%s of the old database stayed beside the new one", suffix)
		}
	}
	if names := projectNames(t, db); len(names) != 1 || names[0] != "Imported" {
		t.Errorf("the database holds %v", names)
	}
	if names := projectNames(t, replaced); len(names) != 1 || names[0] != "Old" {
		t.Errorf("the old database holds %v", names)
	}
	if _, err := os.Stat(db + ".import"); err == nil {
		t.Error("the import is still there")
	}
	// Nothing to import: nothing happens.
	if replaced, imported, err := ImportDatabase(db, at); replaced != "" || imported || err != nil {
		t.Errorf("second run: %q %v %v", replaced, imported, err)
	}
}

func TestImportWithoutADatabaseJustMovesIn(t *testing.T) {
	db := filepath.Join(t.TempDir(), "troy.db")
	makeTroyDatabase(t, db+".import", "First")
	replaced, imported, err := ImportDatabase(db, time.Now())
	if replaced != "" || !imported || err != nil {
		t.Fatalf("%q %v %v", replaced, imported, err)
	}
	if names := projectNames(t, db); len(names) != 1 || names[0] != "First" {
		t.Errorf("the database holds %v", names)
	}
}

func TestInvalidImportRefusesAndTouchesNothing(t *testing.T) {
	notTroy := func(path string) {
		db, err := sqlitedb.Open(path, true)
		if err != nil {
			t.Fatal(err)
		}
		if err := db.Execute("CREATE TABLE other (a)"); err != nil {
			t.Fatal(err)
		}
		db.Close()
	}
	cases := map[string]func(path string){
		"garbage": func(path string) {
			_ = os.WriteFile(path, []byte("this is not a database at all, not even close"), 0o600)
		},
		"empty":      func(path string) { _ = os.WriteFile(path, nil, 0o600) },
		"not a troy": notTroy,
	}
	for name, write := range cases {
		t.Run(name, func(t *testing.T) {
			folder := t.TempDir()
			db := filepath.Join(folder, "troy.db")
			makeTroyDatabase(t, db, "Old")
			write(db + ".import")
			before := snapshot(t, folder)
			f := newFixtureAt(t, db)
			listener, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			f.server.config.Listener = listener
			err = f.server.Run(context.Background())
			if err == nil || !strings.Contains(err.Error(), "nothing was changed") {
				t.Fatalf("Run: %v", err)
			}
			if after := snapshot(t, folder); after != before {
				t.Errorf("files changed:\n%s\nbefore:\n%s", after, before)
			}
			if strings.Contains(err.Error(), testKey) {
				t.Error("the key is in the error")
			}
		})
	}
}

func newFixtureAt(t *testing.T, db string) *fixture {
	t.Helper()
	f := newFixture(t, func(c *Config) { c.Database = db })
	f.db = db
	return f
}

// snapshot lists the files of a folder with their sizes and contents' length, to see that
// nothing changed.
func snapshot(t *testing.T, folder string) string {
	t.Helper()
	entries, err := os.ReadDir(folder)
	if err != nil {
		t.Fatal(err)
	}
	var text strings.Builder
	for _, entry := range entries {
		data, err := os.ReadFile(filepath.Join(folder, entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&text, "%s %d %x\n", entry.Name(), len(data), data[:min(len(data), 64)])
	}
	return text.String()
}

func TestRunServesImportsAndShutsDownCleanly(t *testing.T) {
	folder := t.TempDir()
	db := filepath.Join(folder, "troy.db")
	makeTroyDatabase(t, db, "Old")
	makeTroyDatabase(t, db+".import", "Imported")
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	log := &syncBuffer{}
	server, err := New(Config{Database: db, Key: testKey, Listener: listener, Log: log, JanitorInterval: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- server.Run(ctx) }()

	base := "http://" + listener.Addr().String()
	var response *http.Response
	for range 100 {
		if response, err = http.Get(base + "/healthz"); err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	request, _ := http.NewRequest(http.MethodPost, base+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"troy_projects","arguments":{}}}`))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+testKey)
	request.Header.Set("Troy-Session", troySession(1)["Troy-Session"])
	start, _ := http.NewRequest(http.MethodPost, base+"/mcp", strings.NewReader(initializeBody))
	start.Header = request.Header.Clone()
	if response, err = http.DefaultClient.Do(start); err != nil || response.StatusCode != 200 {
		t.Fatalf("initialize: %v %v", response, err)
	}
	response.Body.Close()
	response, err = http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(response.Body)
	response.Body.Close()
	if response.StatusCode != 200 || !strings.Contains(string(body), "Imported") || strings.Contains(string(body), "Old") {
		t.Errorf("status %d: %s", response.StatusCode, body)
	}

	stop()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("Run did not return after shutdown")
	}
	if server.pool.count() != 0 {
		t.Errorf("%d sessions after shutdown", server.pool.count())
	}
	text := log.String()
	for _, want := range []string{"listening on " + listener.Addr().String(), "database " + db, "troy " + mcp.Version, "imported " + db + ".import", ".replaced-", "GET \"/healthz\" 200"} {
		if !strings.Contains(text, want) {
			t.Errorf("the log lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, testKey) {
		t.Error("the log holds the key")
	}
	if _, err := http.Get(base + "/healthz"); err == nil {
		t.Error("the server still answers after shutdown")
	}
}

type syncBuffer struct {
	lock   sync.Mutex
	buffer bytes.Buffer
}

func (b *syncBuffer) Write(data []byte) (int, error) {
	b.lock.Lock()
	defer b.lock.Unlock()
	return b.buffer.Write(data)
}

func (b *syncBuffer) String() string {
	b.lock.Lock()
	defer b.lock.Unlock()
	return b.buffer.String()
}

func TestImportWithAStrayLogIsRefusedBeforeItIsOpened(t *testing.T) {
	for _, suffix := range []string{"-wal", "-shm"} {
		t.Run(suffix, func(t *testing.T) {
			folder := t.TempDir()
			db := filepath.Join(folder, "troy.db")
			makeTroyDatabase(t, db, "Old")
			makeTroyDatabase(t, db+".import", "Imported")
			if err := os.WriteFile(db+".import"+suffix, []byte("stray"), 0o600); err != nil {
				t.Fatal(err)
			}
			before := snapshot(t, folder)
			if _, imported, err := ImportDatabase(db, time.Now()); err == nil || imported || !strings.Contains(err.Error(), "one complete file") {
				t.Fatalf("imported=%v err=%v", imported, err)
			}
			// Opening the import would have replayed or deleted the stray file.
			if after := snapshot(t, folder); after != before {
				t.Errorf("files changed:\n%s\nbefore:\n%s", after, before)
			}
		})
	}
}

// MARK: Retries, lost sessions, Troy-Agent, load

func newProjectBody(id int, name string) string {
	return fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":{"name":"troy_new_project","arguments":{"name":%q}}}`, id, name)
}

func with(header map[string]string, name, value string) map[string]string {
	copied := map[string]string{name: value}
	for key, existing := range header {
		copied[key] = existing
	}
	return copied
}

func TestARepeatedTroyRequestGetsTheStoredAnswerWithoutRunning(t *testing.T) {
	f := newFixture(t, nil)
	h := f.session(1)
	first := f.post(newProjectBody(7, "Replay"), with(h, "Troy-Request", "5"))
	statusOf(t, first, http.StatusOK)
	// The same message again (a retry after the answer was lost): the same answer, no second run.
	again := f.post(newProjectBody(7, "Replay"), with(h, "Troy-Request", "5"))
	statusOf(t, again, http.StatusOK)
	if again.Body.String() != first.Body.String() || again.Header().Get("Content-Type") != "application/json" {
		t.Errorf("replayed %q, first %q", again.Body.String(), first.Body.String())
	}
	if names := projectNames(t, f.db); len(names) != 1 {
		t.Errorf("projects %v: the request ran twice", names)
	}
	// A notification's answer is replayed as 202.
	note := `{"jsonrpc":"2.0","method":"notifications/initialized"}`
	statusOf(t, f.post(note, with(h, "Troy-Request", "6")), http.StatusAccepted)
	statusOf(t, f.post(note, with(h, "Troy-Request", "6")), http.StatusAccepted)
	// A different number, or none, runs again (here it is refused: the name is taken).
	other := f.post(newProjectBody(8, "Replay"), with(h, "Troy-Request", "9"))
	if other.Body.String() == first.Body.String() {
		t.Errorf("a new number runs: %s", other.Body.String())
	}
	// Only the last finished request is kept: 5 is gone after 6 and 9.
	third := f.post(newProjectBody(7, "Replay"), with(h, "Troy-Request", "5"))
	if third.Body.String() == first.Body.String() {
		t.Error("an older number is not replayed")
	}
	// Another session has its own memory of the last request.
	b := f.session(2)
	statusOf(t, f.post(newProjectBody(10, "Second"), with(b, "Troy-Request", "5")), http.StatusOK)
	if names := projectNames(t, f.db); len(names) != 2 {
		t.Errorf("projects %v", names)
	}
}

func TestARetryThatArrivesWhileTheFirstTryRunsWaitsForItsAnswer(t *testing.T) {
	f := newFixture(t, nil)
	h := with(f.session(1), "Troy-Request", "1")
	var wait sync.WaitGroup
	bodies := make([]string, 6)
	for i := range bodies {
		wait.Add(1)
		go func() {
			defer wait.Done()
			recorder := f.post(newProjectBody(1, "Once"), h)
			if recorder.Code != http.StatusOK {
				t.Errorf("status %d", recorder.Code)
			}
			bodies[i] = recorder.Body.String()
		}()
	}
	wait.Wait()
	for _, body := range bodies {
		if body != bodies[0] {
			t.Errorf("answers differ: %q and %q", body, bodies[0])
		}
	}
	if names := projectNames(t, f.db); len(names) != 1 {
		t.Errorf("projects %v: the request ran more than once", names)
	}
}

func TestTroyRequestAndTroyAgentAreChecked(t *testing.T) {
	f := newFixture(t, nil)
	h := f.session(1)
	for _, bad := range []string{"abc", "-1", "1.5", "1 2", strings.Repeat("1", 21), "٣"} {
		statusOf(t, f.post(pingBody, with(h, "Troy-Request", bad)), http.StatusBadRequest)
	}
	statusOf(t, f.post(pingBody, with(h, "Troy-Request", strings.Repeat("9", 20))), http.StatusOK)
	statusOf(t, f.post(pingBody, with(h, "Troy-Request", "0")), http.StatusOK)
	for _, bad := range []string{"has space", "semi;colon", "tab\there", strings.Repeat("a", 65), "é", "a,b", "a:b"} {
		statusOf(t, f.post(pingBody, with(h, "Troy-Agent", bad)), http.StatusBadRequest)
	}
	statusOf(t, f.post(pingBody, with(h, "Troy-Agent", strings.Repeat("a", 64))), http.StatusOK)
	statusOf(t, f.post(pingBody, with(h, "Troy-Agent", "ci.runner_1/x-y")), http.StatusOK)
}

func TestASessionMayUseOnlyFewDistinctAgentValues(t *testing.T) {
	f := newFixture(t, nil)
	h := f.session(1)
	for n := 1; n <= mcp.MaxAgentOverrides; n++ {
		statusOf(t, f.post(pingBody, with(h, "Troy-Agent", fmt.Sprintf("agent-%d", n))), http.StatusOK)
	}
	statusOf(t, f.post(pingBody, with(h, "Troy-Agent", "agent-fresh")), http.StatusBadRequest)
	// One it has used is still fine, and so is none.
	statusOf(t, f.post(pingBody, with(h, "Troy-Agent", "agent-2")), http.StatusOK)
	statusOf(t, f.post(pingBody, h), http.StatusOK)
}

func TestOnlyInitializeAndStatelessRequestsStartATroySession(t *testing.T) {
	f := newFixture(t, nil)
	h := troySession(1)
	for _, body := range []string{pingBody, listBody, `{"jsonrpc":"2.0","method":"notifications/initialized"}`, `{not json`} {
		recorder := f.post(body, h)
		statusOf(t, recorder, http.StatusNotFound)
		if recorder.Body.Len() != 0 {
			t.Errorf("body %q", recorder.Body.String())
		}
	}
	if f.server.pool.count() != 0 {
		t.Errorf("%d sessions were made", f.server.pool.count())
	}
	statusOf(t, f.post(initializeBody, h), http.StatusOK)
	statusOf(t, f.post(pingBody, h), http.StatusOK)
	// A request of the stateless revision starts one too.
	statusOf(t, f.post(`{"jsonrpc":"2.0","id":1,"method":"ping","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-06-01","io.modelcontextprotocol/clientInfo":{"name":"x"}}}}`, troySession(2)), http.StatusOK)
	if f.server.pool.count() != 2 {
		t.Errorf("%d sessions", f.server.pool.count())
	}
}

func TestRequestsInFlightAreBounded(t *testing.T) {
	f := newFixture(t, func(c *Config) { c.MaxInFlight = 2 })
	// Take both slots by hand, as two long calls would.
	f.server.slots <- struct{}{}
	f.server.slots <- struct{}{}
	recorder := f.post(pingBody, troySession(1))
	statusOf(t, recorder, http.StatusServiceUnavailable)
	if recorder.Header().Get("Retry-After") != "1" {
		t.Errorf("Retry-After %q", recorder.Header().Get("Retry-After"))
	}
	statusOf(t, f.do(request{method: http.MethodGet, path: "/healthz", noKey: true}), http.StatusOK)
	statusOf(t, f.do(request{method: http.MethodGet, path: "/robots.txt", noKey: true}), http.StatusOK)
	<-f.server.slots
	statusOf(t, f.post(initializeBody, troySession(1)), http.StatusOK)
	if len(f.server.slots) != 1 {
		t.Errorf("%d slots held after the request: it must give its slot back", len(f.server.slots))
	}
	<-f.server.slots
	if DefaultMaxInFlight != 32 {
		t.Errorf("default %d", DefaultMaxInFlight)
	}
}
