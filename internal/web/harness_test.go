package web

import (
	"bytes"
	"encoding/json"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/sjk0503/troy/internal/core"
)

// What the tests share: a server on a real store in a temporary folder, reached over HTTP the
// way a browser reaches it.

// A fixed moment, so `stale` and the ages in texts do not depend on the day the tests run.
var testStart = time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC)

// clock is a time the test moves by hand.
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

// The app's files in the tests: a few of each kind the server knows.
func testAssets() fstest.MapFS {
	return fstest.MapFS{
		"index.html":         {Data: []byte("<!doctype html><title>Troy</title><div id=app></div>")},
		"favicon.svg":        {Data: []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`)},
		"css/app.css":        {Data: []byte("body { margin: 0 }")},
		"js/main.js":         {Data: []byte("export const ready = true;")},
		"js/worker.mjs":      {Data: []byte("export default 1;")},
		"js/data/kinds.json": {Data: []byte(`["task"]`)},
		"notes.xyz":          {Data: []byte("something else")},
	}
}

type harness struct {
	t      *testing.T
	folder string
	dbPath string
	store  *core.Store
	clock  *clock
	server *server
	base   string
	port   int
	client *http.Client
	// The secret of the browser session the harness signs in with.
	session string
}

type harnessOption func(options *Options, set *settings, assets *fs.FS)

func withDeps(deps Deps) harnessOption {
	return func(options *Options, _ *settings, _ *fs.FS) { options.Deps = deps }
}

func withTiming(pollEvery, minInterval, keepAlive time.Duration) harnessOption {
	return func(_ *Options, set *settings, _ *fs.FS) {
		set.pollEvery, set.minInterval, set.keepAlive = pollEvery, minInterval, keepAlive
	}
}

func withAssets(assets fs.FS) harnessOption {
	return func(_ *Options, _ *settings, target *fs.FS) { *target = assets }
}

// newHarness starts a server on a new database. Everything is taken down when the test ends.
func newHarness(t *testing.T, configure ...harnessOption) *harness {
	t.Helper()
	h := &harness{t: t, clock: &clock{at: testStart}}
	h.folder = t.TempDir()
	h.dbPath = filepath.Join(h.folder, "troy.db")
	h.store = openStore(t, h.dbPath, "app", h.clock.now)

	options := Options{Store: h.store, Version: "0.3.0-test"}
	set := settings{now: h.clock.now}
	var assets fs.FS = testAssets()
	for _, apply := range configure {
		apply(&options, &set, &assets)
	}

	listening := httptest.NewUnstartedServer(nil)
	h.port = listening.Listener.Addr().(*net.TCPAddr).Port
	h.server = newServer(options, assets, "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef", set)
	session, err := h.server.newSession()
	if err != nil {
		t.Fatal(err)
	}
	h.session = session
	listening.Config.Handler = h.server
	stopListening := h.store.OnChange(h.server.hub.changed)
	go h.server.hub.run()
	listening.Start()
	h.base = "http://127.0.0.1:" + strconv.Itoa(h.port)
	h.client = &http.Client{
		Timeout: 30 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	t.Cleanup(func() {
		stopListening()
		h.server.hub.close()
		listening.Close()
	})
	return h
}

// openStore opens a store that is closed when the test ends (before its folder is removed:
// on Windows an open database cannot be deleted).
func openStore(t *testing.T, path, agent string, now func() time.Time) *core.Store {
	t.Helper()
	store, err := core.Open(path, core.Options{Agent: agent, Now: now})
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	t.Cleanup(func() { store.Close() })
	return store
}

// outside is a second store on the same file: another process, such as an agent's MCP server.
func (h *harness) outside(agent string) *core.Store {
	h.t.Helper()
	return openStore(h.t, h.dbPath, agent, h.clock.now)
}

// authorization is the header a browser signed in to the harness's server sends.
func (h *harness) authorization() string { return "Bearer " + h.session }

// code is a fresh sign-in code of the harness's server.
func (h *harness) code() string {
	h.t.Helper()
	code, err := h.server.newSignInCode()
	if err != nil {
		h.t.Fatal(err)
	}
	return code
}

// reply is an answer, read to its end.
type reply struct {
	t      *testing.T
	status int
	header http.Header
	body   []byte
}

// request sends one request as the app would: signed in (Authorization: Bearer with the
// browser's session secret), and with X-Troy on a write. edit can
// change it before it goes out.
func (h *harness) request(method, path string, body any, edit ...func(*http.Request)) reply {
	h.t.Helper()
	got, err := h.try(method, path, body, edit...)
	if err != nil {
		h.t.Fatalf("%s %s: %v", method, path, err)
	}
	return got
}

// try is request for goroutines other than the test's own: it returns a failure to send
// instead of stopping the test.
func (h *harness) try(method, path string, body any, edit ...func(*http.Request)) (reply, error) {
	var payload io.Reader
	switch value := body.(type) {
	case nil:
	case string:
		payload = strings.NewReader(value)
	case []byte:
		payload = bytes.NewReader(value)
	default:
		data, err := json.Marshal(value)
		if err != nil {
			return reply{}, err
		}
		payload = bytes.NewReader(data)
	}
	request, err := http.NewRequest(method, h.base+path, payload)
	if err != nil {
		return reply{}, err
	}
	request.Header.Set("Authorization", h.authorization())
	if isWrite(method) {
		request.Header.Set("X-Troy", "1")
	}
	if payload != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	for _, change := range edit {
		change(request)
	}
	response, err := h.client.Do(request)
	if err != nil {
		return reply{}, err
	}
	defer response.Body.Close()
	data, err := io.ReadAll(response.Body)
	if err != nil {
		return reply{}, err
	}
	return reply{t: h.t, status: response.StatusCode, header: response.Header, body: data}, nil
}

func (h *harness) get(path string, edit ...func(*http.Request)) reply {
	h.t.Helper()
	return h.request(http.MethodGet, path, nil, edit...)
}

func (h *harness) post(path string, body any, edit ...func(*http.Request)) reply {
	h.t.Helper()
	return h.request(http.MethodPost, path, body, edit...)
}

func (h *harness) patch(path string, body any, edit ...func(*http.Request)) reply {
	h.t.Helper()
	return h.request(http.MethodPatch, path, body, edit...)
}

func (h *harness) delete(path string, edit ...func(*http.Request)) reply {
	h.t.Helper()
	return h.request(http.MethodDelete, path, nil, edit...)
}

// Edits of a request.

func without(header string) func(*http.Request) {
	return func(request *http.Request) { request.Header.Del(header) }
}

func withHeader(name, value string) func(*http.Request) {
	return func(request *http.Request) { request.Header.Set(name, value) }
}

func withHost(host string) func(*http.Request) {
	return func(request *http.Request) { request.Host = host }
}

// MARK: Reading answers

func (r reply) ok() reply {
	r.t.Helper()
	if r.status != http.StatusOK {
		r.t.Fatalf("status %d, want 200: %s", r.status, r.body)
	}
	return r
}

// object reads the body as a JSON object.
func (r reply) object() map[string]any {
	r.t.Helper()
	var value map[string]any
	if err := json.Unmarshal(r.body, &value); err != nil || value == nil {
		r.t.Fatalf("the answer is not a JSON object (%v): %s", err, r.body)
	}
	return value
}

// array reads the body as a JSON list. null is not a list.
func (r reply) array() []any {
	r.t.Helper()
	var value []any
	if err := json.Unmarshal(r.body, &value); err != nil || value == nil {
		r.t.Fatalf("the answer is not a JSON list (%v): %s", err, r.body)
	}
	return value
}

// wantError checks the status and the error shape, and returns the message.
func (r reply) wantError(status int, kind string) string {
	r.t.Helper()
	if r.status != status {
		r.t.Errorf("status %d, want %d: %s", r.status, status, r.body)
	}
	if got := r.header.Get("Content-Type"); got != "application/json; charset=utf-8" {
		r.t.Errorf("an error is JSON, got Content-Type %q", got)
	}
	var value map[string]map[string]any
	if err := json.Unmarshal(r.body, &value); err != nil {
		r.t.Fatalf("the error is not the error shape (%v): %s", err, r.body)
	}
	failure := value["error"]
	if len(value) != 1 || failure == nil {
		r.t.Fatalf("the error is not the error shape: %s", r.body)
	}
	wantKeys(r.t, map[string]any(failure), "kind", "message")
	if failure["kind"] != kind {
		r.t.Errorf("error kind %v, want %s: %s", failure["kind"], kind, r.body)
	}
	message, _ := failure["message"].(string)
	if message == "" {
		r.t.Errorf("the error has no message: %s", r.body)
	}
	return message
}

// wantKeys checks that a JSON object has exactly these members: a renamed, missing or extra
// field fails.
func wantKeys(t *testing.T, object map[string]any, names ...string) {
	t.Helper()
	got := make([]string, 0, len(object))
	for name := range object {
		got = append(got, name)
	}
	sort.Strings(got)
	want := append([]string{}, names...)
	sort.Strings(want)
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("members\n got  %s\n want %s", strings.Join(got, ", "), strings.Join(want, ", "))
	}
}

// The members of the shapes in docs/HTTP-API.md.
var (
	summaryKeys = []string{
		"id", "projectId", "kind", "status", "title", "headline", "preview", "tags", "paths", "source",
		"assignee", "claimedAt", "stale", "holder", "isSuperseded", "linkCount", "createdAt", "updatedAt",
	}
	recordKeys  = append(append([]string{}, summaryKeys...), "body", "rev")
	projectKeys = []string{"id", "name", "summary", "paths", "status", "createdAt", "updatedAt"}
	statsKeys   = []string{"records", "openTasks", "doing", "lastActivity"}
	linkKeys    = []string{"id", "sourceId", "targetId", "relation", "note", "createdBy", "createdAt"}
)

func member(t *testing.T, object map[string]any, name string) map[string]any {
	t.Helper()
	value, isObject := object[name].(map[string]any)
	if !isObject {
		t.Fatalf("%q is not an object: %v", name, object[name])
	}
	return value
}

func items(t *testing.T, object map[string]any, name string) []any {
	t.Helper()
	value, isList := object[name].([]any)
	if !isList {
		t.Fatalf("%q is not a list: %v", name, object[name])
	}
	return value
}

func asObject(t *testing.T, value any) map[string]any {
	t.Helper()
	object, isObject := value.(map[string]any)
	if !isObject {
		t.Fatalf("not an object: %v", value)
	}
	return object
}

func number(t *testing.T, object map[string]any, name string) int64 {
	t.Helper()
	value, isNumber := object[name].(float64)
	if !isNumber {
		t.Fatalf("%q is not a number: %v", name, object[name])
	}
	return int64(value)
}

// eventually waits for a condition that another goroutine brings about. It gives up after a
// time no machine needs, however busy.
func eventually(condition func() bool) bool {
	deadline := time.Now().Add(10 * time.Second)
	for {
		if condition() {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// MARK: Data

func (h *harness) project(name string, paths ...string) core.Project {
	h.t.Helper()
	project, err := h.store.CreateProject(name, "", paths)
	if err != nil {
		h.t.Fatal(err)
	}
	return project
}

func (h *harness) save(store *core.Store, draft core.RecordDraft) core.Record {
	h.t.Helper()
	result, err := store.Create(draft)
	if err != nil {
		h.t.Fatal(err)
	}
	return result.Record
}

func idPath(prefix string, id int64, suffix ...string) string {
	return prefix + strconv.FormatInt(id, 10) + strings.Join(suffix, "")
}
