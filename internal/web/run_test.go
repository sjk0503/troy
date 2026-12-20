package web

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sjk0503/troy/internal/core"
)

// Run as the command line calls it: a real listener, the state file, the idle limit.

// printed is what Run wrote to Out, readable while it runs.
type printed struct {
	lock sync.Mutex
	text bytes.Buffer
}

func (p *printed) Write(data []byte) (int, error) {
	p.lock.Lock()
	defer p.lock.Unlock()
	return p.text.Write(data)
}

func (p *printed) lines() []string {
	p.lock.Lock()
	defer p.lock.Unlock()
	text := strings.TrimRight(p.text.String(), "\n")
	if text == "" {
		return nil
	}
	return strings.Split(text, "\n")
}

type running struct {
	t        *testing.T
	dbPath   string
	store    *core.Store
	out      *printed
	listener net.Addr
	// The address that signs in, as printed.
	address string
	port    int
	token   string
	stop    context.CancelFunc
	ended   chan error
}

// startRun runs the server on a new database and waits until it answers.
func startRun(t *testing.T, change func(options *Options, set *settings)) *running {
	t.Helper()
	r := &running{t: t, out: &printed{}, ended: make(chan error, 1)}
	r.dbPath = filepath.Join(t.TempDir(), "troy.db")
	r.store = openStore(t, r.dbPath, "app", nil)
	options := Options{Store: r.store, Version: "0.3.0-test", Out: r.out}
	// No idle limit before the first request unless the test asks for one.
	set := settings{startupGrace: -1}
	if change != nil {
		change(&options, &set)
	}
	up := make(chan struct{})
	set.listening = func(listener net.Addr, address string) {
		r.listener, r.address = listener, address
		close(up)
	}
	ctx, cancel := context.WithCancel(context.Background())
	r.stop = cancel
	go func() { r.ended <- run(ctx, options, set) }()
	select {
	case <-up:
	case err := <-r.ended:
		cancel()
		t.Fatalf("the server did not start: %v", err)
	case <-time.After(patience):
		cancel()
		t.Fatal("the server did not start in time")
	}
	r.port = r.listener.(*net.TCPAddr).Port
	// The secret of the run, from the state file: what the command line signs in with.
	if state, found := readState(StatePath(r.dbPath)); found {
		r.token = state.Token
	}
	t.Cleanup(func() {
		cancel()
		select {
		case <-r.ended:
		case <-time.After(patience):
			t.Error("the server did not stop")
		}
	})
	return r
}

// wait waits for Run to return by itself.
func (r *running) wait() error {
	r.t.Helper()
	select {
	case err := <-r.ended:
		r.ended <- err // for the cleanup
		return err
	case <-time.After(patience):
		r.t.Fatal("the server did not stop")
		return nil
	}
}

func (r *running) stillRunning() bool {
	select {
	case err := <-r.ended:
		r.ended <- err
		return false
	default:
		return true
	}
}

// get asks the running server, signed in.
func (r *running) get(path string) (*http.Response, error) {
	request, err := http.NewRequest(http.MethodGet, "http://127.0.0.1:"+strconv.Itoa(r.port)+path, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Authorization", "Bearer "+r.token)
	client := &http.Client{Timeout: patience, Transport: &http.Transport{DisableKeepAlives: true}}
	return client.Do(request)
}

// browserSession signs a browser in the way a second `troy ui` does (a fresh address from
// Running) and returns its session secret.
func (r *running) browserSession() string {
	r.t.Helper()
	address, ok := Running(r.dbPath, "")
	if !ok {
		r.t.Fatal("Running did not find the server")
	}
	client := &http.Client{Timeout: patience, Transport: &http.Transport{DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Get(address)
	if err != nil {
		r.t.Fatal(err)
	}
	response.Body.Close()
	session, ok := sessionIn(response.Header.Get("Location"))
	if !ok {
		r.t.Fatalf("signing in sent the browser to %q, want /#s=<session>", response.Header.Get("Location"))
	}
	return session
}

// sessionIn is the session secret a sign-in redirect hands the browser in the fragment of
// /#s=<session>.
func sessionIn(location string) (string, bool) {
	session, ok := strings.CutPrefix(location, "/#s=")
	if !ok || !isToken(session) {
		return "", false
	}
	return session, true
}

func (r *running) status(path string) int {
	r.t.Helper()
	response, err := r.get(path)
	if err != nil {
		r.t.Fatalf("GET %s: %v", path, err)
	}
	response.Body.Close()
	return response.StatusCode
}

func TestRunListensOnLoopbackOnlyAndPrintsTheAddress(t *testing.T) {
	r := startRun(t, nil)

	// The loopback address by number, never every interface.
	address := r.listener.(*net.TCPAddr)
	if !address.IP.Equal(net.IPv4(127, 0, 0, 1)) {
		t.Fatalf("the server listens on %v, want 127.0.0.1", address.IP)
	}
	lines := r.out.lines()
	if len(lines) != 1 || !regexp.MustCompile(`^Troy is running at http://127\.0\.0\.1:`+strconv.Itoa(r.port)+`/\?t=[0-9a-f]{64}$`).MatchString(lines[0]) {
		t.Errorf("printed %q, want the one address line", lines)
	}
	if lines[0] != "Troy is running at "+r.address {
		t.Errorf("printed %q, the address is %s", lines[0], r.address)
	}

	// Under any other address of this machine nobody answers.
	others, _ := net.InterfaceAddrs()
	for _, other := range others {
		network, isNetwork := other.(*net.IPNet)
		if !isNetwork || network.IP.IsLoopback() || network.IP.To4() == nil {
			continue
		}
		connection, err := net.DialTimeout("tcp4", net.JoinHostPort(network.IP.String(), strconv.Itoa(r.port)), time.Second)
		if err == nil {
			connection.Close()
			t.Errorf("the server answers on %s", network.IP)
		}
	}

	// The printed address is all a browser needs: it ends at the app, with the browser's own
	// secret in the fragment (which no request carries) and nothing in the cookie jar.
	jar, _ := cookiejar.New(nil)
	browser := &http.Client{Jar: jar, Timeout: patience}
	response, err := browser.Get(r.address)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	final := response.Request.URL
	if response.StatusCode != http.StatusOK || final.Path != "/" || final.RawQuery != "" || !strings.HasPrefix(final.Fragment, "s=") {
		t.Errorf("opening the address ends at %s with status %d, want the app at /#s=<session>", final, response.StatusCode)
	}
	if cookies := jar.Cookies(final); len(cookies) != 0 {
		t.Errorf("signing in set cookies: %v", cookies)
	}
	session := strings.TrimPrefix(final.Fragment, "s=")
	request, _ := http.NewRequest(http.MethodGet, "http://127.0.0.1:"+strconv.Itoa(r.port)+"/api/meta", nil)
	request.Header.Set("Authorization", "Bearer "+session)
	response, err = browser.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	var meta map[string]any
	err = json.NewDecoder(response.Body).Decode(&meta)
	response.Body.Close()
	if err != nil || meta["version"] != "0.3.0-test" || meta["dbPath"] != r.dbPath {
		t.Errorf("/api/meta after sign-in: %v (%v)", meta, err)
	}

	// It serves until it is told to stop, and then nobody answers on the port.
	if !r.stillRunning() {
		t.Fatal("the server stopped by itself")
	}
	r.stop()
	if err := r.wait(); err != nil {
		t.Errorf("a stop that was asked for is no failure: %v", err)
	}
	if connection, err := net.DialTimeout("tcp4", r.listener.String(), 2*time.Second); err == nil {
		connection.Close()
		t.Error("the port still answers after the server stopped")
	}
}

func TestRunSendsWritesThroughToTheEventStream(t *testing.T) {
	// The whole path as wired by Run: a write through the API reaches a connected browser
	// without waiting for the next look at the database.
	r := startRun(t, func(_ *Options, set *settings) { set.pollEvery, set.minInterval = time.Hour, time.Millisecond })
	h := &harness{t: t, store: r.store, dbPath: r.dbPath, port: r.port, base: "http://127.0.0.1:" + strconv.Itoa(r.port),
		server: &server{}, session: r.browserSession(), client: &http.Client{Timeout: patience}}
	events := h.openStream()
	h.post("/api/projects", map[string]any{"name": "Shop"}).ok()
	if announced := events.change(); announced != h.dataVersion() {
		t.Errorf("announced %d, the server is at %d", announced, h.dataVersion())
	}
	// The stream ends with the server.
	r.stop()
	if err := r.wait(); err != nil {
		t.Errorf("stopping with a browser connected: %v", err)
	}
	select {
	case <-events.ended:
	case <-time.After(patience):
		t.Error("the stream stayed open after the server stopped")
	}
}

func TestStateFileSaysWhereTheServerIs(t *testing.T) {
	r := startRun(t, nil)
	path := StatePath(r.dbPath)
	if path != filepath.Join(filepath.Dir(r.dbPath), "ui.json") {
		t.Fatalf("StatePath is %s, want ui.json next to the database", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("no state file while the server runs: %v", err)
	}
	var state map[string]any
	if err := json.Unmarshal(data, &state); err != nil {
		t.Fatalf("the state file is not JSON: %s", data)
	}
	wantKeys(t, state, "pid", "port", "token", "startedAt", "database", "version")
	if number(t, state, "pid") != int64(os.Getpid()) || number(t, state, "port") != int64(r.port) || state["token"] != r.token ||
		state["database"] != r.dbPath || state["version"] != "0.3.0-test" {
		t.Errorf("the state file holds %v", state)
	}
	if started := time.UnixMilli(number(t, state, "startedAt")); time.Since(started) < 0 || time.Since(started) > time.Hour {
		t.Errorf("startedAt is %v", started)
	}
	// It holds the token: for its owner's eyes only. (On Windows the access list says so;
	// see the test of restrictToOwner there.)
	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("the state file's mode is %v (%v), want 0600", info.Mode().Perm(), err)
		}
	}
	// Nothing else was left next to the database.
	entries, _ := os.ReadDir(filepath.Dir(r.dbPath))
	for _, entry := range entries {
		if name := entry.Name(); name != "ui.json" && !strings.HasPrefix(name, "troy.db") {
			t.Errorf("%s was left next to the database", name)
		}
	}

	// Running finds it, under any spelling of the database's path.
	for _, spelling := range []string{
		r.dbPath,
		filepath.Join(filepath.Dir(r.dbPath), "sub", "..", "troy.db"),
		filepath.Dir(r.dbPath) + string(filepath.Separator) + "." + string(filepath.Separator) + "troy.db",
	} {
		// Each time with a fresh sign-in code: the printed one works once.
		address, ok := Running(spelling, "")
		prefix := "http://127.0.0.1:" + strconv.Itoa(r.port) + "/?t="
		if !ok || !strings.HasPrefix(address, prefix) || address == r.address || !isToken(strings.TrimPrefix(address, prefix)) {
			t.Errorf("Running(%s) = %q, %v; want an address on port %d with a fresh code", spelling, address, ok, r.port)
		}
	}
	// Not for another database, even one in the same folder.
	other := filepath.Join(filepath.Dir(r.dbPath), "other.db")
	openStore(t, other, "app", nil)
	for _, wrong := range []string{other, filepath.Join(t.TempDir(), "troy.db"), "", ":memory:"} {
		if address, ok := Running(wrong, ""); ok || address != "" {
			t.Errorf("Running(%q) = %q, %v; want none", wrong, address, ok)
		}
	}

	// A clean stop removes the file, and then nothing is running.
	r.stop()
	if err := r.wait(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("the state file is still there after a clean stop (%v)", err)
	}
	if address, ok := Running(r.dbPath, ""); ok {
		t.Errorf("Running after the stop = %q, true", address)
	}
}

func TestRunningAsksTheServerItself(t *testing.T) {
	// A file alone proves nothing: the server may have been killed, and the port may belong
	// to someone else by now.
	folder := t.TempDir()
	dbPath := filepath.Join(folder, "troy.db")
	openStore(t, dbPath, "app", nil)
	write := func(state uiState) {
		t.Helper()
		if err := writeState(StatePath(dbPath), state); err != nil {
			t.Fatal(err)
		}
	}
	token := strings.Repeat("ab", 32)

	// Nobody listens on the port.
	gone, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	deadPort := gone.Addr().(*net.TCPAddr).Port
	gone.Close()
	write(uiState{PID: 1, Port: deadPort, Token: token, Database: dbPath})
	if address, ok := Running(dbPath, ""); ok {
		t.Errorf("a server that is gone: Running = %q, true", address)
	}
	if _, err := os.Stat(StatePath(dbPath)); err != nil {
		t.Errorf("Running only looks: the file should still be there (%v)", err)
	}

	// Something else answers on the port.
	stranger := newHarness(t)
	write(uiState{PID: 1, Port: stranger.port, Token: token, Database: dbPath})
	if address, ok := Running(dbPath, ""); ok {
		t.Errorf("another server on the port, which does not know the token: Running = %q, true", address)
	}
	// A Troy server that knows the token but serves another database (two databases in one
	// folder share the place of the state file).
	write(uiState{PID: 1, Port: stranger.port, Token: stranger.server.token, Database: dbPath})
	if address, ok := Running(dbPath, ""); ok {
		t.Errorf("a server of another database: Running = %q, true", address)
	}
	// And when it is this database's server, it is found.
	write(uiState{PID: 1, Port: stranger.port, Token: stranger.server.token, Database: stranger.dbPath})
	if err := os.Rename(StatePath(dbPath), StatePath(stranger.dbPath)); err != nil {
		t.Fatal(err)
	}
	if address, ok := Running(stranger.dbPath, ""); !ok || !strings.HasPrefix(address, "http://127.0.0.1:"+strconv.Itoa(stranger.port)+"/?t=") ||
		strings.Contains(address, stranger.server.token) {
		t.Errorf("the database's own server: Running = %q, %v", address, ok)
	}

	// What is not a state file is not believed.
	for _, text := range []string{
		"", "not json", "[]", "{}",
		`{"port": 0, "token": "` + token + `"}`,
		`{"port": 70000, "token": "` + token + `"}`,
		`{"port": ` + strconv.Itoa(stranger.port) + `, "token": "short"}`,
		`{"port": ` + strconv.Itoa(stranger.port) + `, "token": "` + stranger.server.token + `\r\nX-Injected: 1"}`,
		`{"port": ` + strconv.Itoa(stranger.port) + `, "token": "a b c d e f g h i j k l"}`,
	} {
		if err := os.WriteFile(StatePath(stranger.dbPath), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, found := readState(StatePath(stranger.dbPath)); found {
			t.Errorf("a state file holding %q was believed", text)
		}
		if address, ok := Running(stranger.dbPath, ""); ok {
			t.Errorf("a state file holding %q: Running = %q, true", text, address)
		}
	}
}

func TestStateFileIsReplacedWholeAndRemovedOnlyByItsOwner(t *testing.T) {
	folder := t.TempDir()
	path := filepath.Join(folder, "ui.json")
	first := uiState{PID: 1, Port: 4780, Token: strings.Repeat("a", 64), Database: filepath.Join(folder, "troy.db")}
	second := uiState{PID: 2, Port: 4781, Token: strings.Repeat("b", 64), Database: filepath.Join(folder, "other.db")}

	// Over a file that was readable by everyone: the new one is the owner's alone.
	if err := os.WriteFile(path, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := writeState(path, first); err != nil {
		t.Fatal(err)
	}
	if got, found := readState(path); !found || got != first {
		t.Errorf("read back %+v, %v", got, found)
	}
	if runtime.GOOS != "windows" {
		if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
			t.Errorf("mode %v after replacing a file of mode 0644, want 0600", info.Mode().Perm())
		}
	}
	if entries, _ := os.ReadDir(folder); len(entries) != 1 {
		t.Errorf("writing left %d files, want the state file alone", len(entries))
	}

	// Another server wrote its own since: the first one leaves it alone when it stops.
	if err := writeState(path, second); err != nil {
		t.Fatal(err)
	}
	removeState(path, first.Token)
	if got, found := readState(path); !found || got != second {
		t.Errorf("the first server removed the second one's file: %+v, %v", got, found)
	}
	removeState(path, second.Token)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("the owner's removal left the file (%v)", err)
	}
	removeState(path, second.Token) // nothing there: nothing happens

	// A folder that cannot take the file is an error, not a crash.
	if err := writeState(filepath.Join(folder, "missing", "ui.json"), first); err == nil {
		t.Error("writing into a folder that is not there should fail")
	}
}

func TestInMemoryDatabaseHasNoStateFile(t *testing.T) {
	if got := StatePath(":memory:"); got != "" {
		t.Errorf("StatePath(:memory:) = %q", got)
	}
	store, err := core.Open(":memory:", core.Options{Agent: "app"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	here, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	up := make(chan string, 1)
	ctx, cancel := context.WithCancel(context.Background())
	ended := make(chan error, 1)
	go func() {
		ended <- run(ctx, Options{Store: store}, settings{listening: func(_ net.Addr, address string) { up <- address }})
	}()
	select {
	case <-up:
	case err := <-ended:
		t.Fatalf("the server did not start: %v", err)
	}
	if _, err := os.Stat(filepath.Join(here, "ui.json")); err == nil {
		t.Error("a state file was written into the working folder")
	}
	cancel()
	if err := <-ended; err != nil {
		t.Error(err)
	}
}

func TestRunStopsWhenNothingHasUsedItForTheIdleLimit(t *testing.T) {
	// What is checked is only ever "not before the limit has passed since the last use", which
	// a slow machine cannot break: a pause there makes the server stop sooner, and rightly so.
	const limit = 300 * time.Millisecond
	const slack = 50 * time.Millisecond // the server saw each request end a little before the test did
	r := startRun(t, func(options *Options, _ *settings) { options.IdleExit = limit })
	started := time.Now()

	// Requests closer together than the limit, for longer than the limit.
	lastUse := started
	answered := 0
	for time.Since(started) < 2*limit {
		response, err := r.get("/api/meta")
		if err != nil {
			break // it stopped: this machine paused for longer than the limit between two requests
		}
		response.Body.Close()
		lastUse = time.Now()
		answered++
		time.Sleep(limit / 5)
	}
	if answered == 0 {
		t.Fatal("no request was answered")
	}

	// An open event stream keeps it up with no request at all, however long.
	if r.stillRunning() {
		h := &harness{t: t, port: r.port, base: "http://127.0.0.1:" + strconv.Itoa(r.port), server: &server{}, session: r.browserSession()}
		events := h.openStream()
		time.Sleep(2 * limit)
		if !r.stillRunning() {
			t.Fatal("the server stopped while a browser was connected")
		}
		lastUse = time.Now() // before the stream ends, so before the server sees it end
		events.disconnect()
		<-events.ended
	}

	// Nobody is left: the server stops by itself, removes its state file and reports no failure.
	if err := r.wait(); err != nil {
		t.Errorf("an idle stop is no failure: %v", err)
	}
	if idle := time.Since(lastUse); idle < limit-slack {
		t.Errorf("the server stopped %v after it was last used, want the limit of %v to pass first", idle, limit)
	}
	if _, err := os.Stat(StatePath(r.dbPath)); !os.IsNotExist(err) {
		t.Errorf("the state file is still there after an idle stop (%v)", err)
	}
}

func TestIdleTimeIsCountedFromTheEndOfTheLastRequest(t *testing.T) {
	used := newActivity()
	if idle, answered := used.idleFor(); answered != 0 || idle < 0 {
		t.Errorf("a new server: idle %v after %d requests", idle, answered)
	}
	// Two requests at once, one of them an event stream that stays open.
	used.begin()
	used.begin()
	used.end()
	time.Sleep(20 * time.Millisecond)
	if idle, answered := used.idleFor(); idle != 0 || answered != 1 {
		t.Errorf("with a request still being answered: idle %v after %d requests, want 0 after 1", idle, answered)
	}
	used.end()
	time.Sleep(20 * time.Millisecond)
	if idle, answered := used.idleFor(); idle < 20*time.Millisecond || answered != 2 {
		t.Errorf("after the last request ended: idle %v after %d requests, want 20ms or more after 2", idle, answered)
	}
}

func TestIdleLimitBeforeTheFirstRequestIsAtLeastTheGrace(t *testing.T) {
	// A browser that is slow to start must not find the server gone.
	const limit, grace = 50 * time.Millisecond, 600 * time.Millisecond
	started := time.Now()
	r := startRun(t, func(options *Options, set *settings) {
		options.IdleExit = limit
		set.startupGrace = grace
	})
	if err := r.wait(); err != nil {
		t.Fatal(err)
	}
	if lasted := time.Since(started); lasted < grace-50*time.Millisecond {
		t.Errorf("the server gave up after %v without a single request, want at least %v", lasted, grace)
	}

	// Once a request has come, the limit itself counts.
	started = time.Now()
	r = startRun(t, func(options *Options, set *settings) {
		options.IdleExit = limit
		set.startupGrace = time.Hour
	})
	if status := r.status("/"); status != http.StatusOK {
		t.Fatalf("status %d", status)
	}
	if err := r.wait(); err != nil {
		t.Fatal(err)
	}
	if lasted := time.Since(started); lasted > patience {
		t.Errorf("the server took %v to stop after its only request", lasted)
	}
	if defaultStartupGrace != time.Minute {
		t.Errorf("the grace is %v, want a minute", defaultStartupGrace)
	}
}

func TestRunWithoutIdleLimitNeverStopsByItself(t *testing.T) {
	r := startRun(t, func(options *Options, _ *settings) { options.IdleExit = 0 })
	time.Sleep(400 * time.Millisecond)
	if !r.stillRunning() {
		t.Error("the server stopped though it has no idle limit")
	}
	if watchIdle(newActivity(), 0, time.Minute, nil) != nil {
		t.Error("no limit, no watching")
	}
}

func TestRunOpensTheBrowserWhenAsked(t *testing.T) {
	opened := make(chan string, 1)
	r := startRun(t, func(options *Options, set *settings) {
		options.Open = true
		set.launch = func(address string) error {
			opened <- address
			return nil
		}
	})
	select {
	case address := <-opened:
		if address != r.address {
			t.Errorf("the browser was sent to %s, want %s", address, r.address)
		}
	case <-time.After(patience):
		t.Fatal("the browser was not opened")
	}
	if lines := r.out.lines(); len(lines) != 1 {
		t.Errorf("printed %q, want the address line alone", lines)
	}

	// Not asked: nothing is opened.
	quietly := startRun(t, func(_ *Options, set *settings) {
		set.launch = func(string) error {
			t.Error("the browser was opened though nobody asked")
			return nil
		}
	})
	if status := quietly.status("/"); status != http.StatusOK {
		t.Errorf("status %d", status)
	}
}

func TestRunKeepsServingWhenNoBrowserCanBeOpened(t *testing.T) {
	r := startRun(t, func(options *Options, set *settings) {
		options.Open = true
		set.launch = func(string) error { return errNoBrowser }
	})
	if !eventually(func() bool { return len(r.out.lines()) == 2 }) {
		t.Fatalf("printed %q, want the address and a line that says to open it by hand", r.out.lines())
	}
	lines := r.out.lines()
	if !strings.HasPrefix(lines[0], "Troy is running at http://127.0.0.1:") || !strings.Contains(lines[1], "No browser could be opened") {
		t.Errorf("printed %q", lines)
	}
	if status := r.status("/api/meta"); status != http.StatusOK || !r.stillRunning() {
		t.Errorf("the server should keep serving: status %d", status)
	}
}

func TestRunOnAPortOfTheCallersChoice(t *testing.T) {
	// A port that is free right now.
	probe, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := probe.Addr().(*net.TCPAddr).Port
	probe.Close()

	r := startRun(t, func(options *Options, _ *settings) { options.Port = port })
	if r.port != port || !strings.HasPrefix(r.address, "http://127.0.0.1:"+strconv.Itoa(port)+"/?t=") {
		t.Errorf("the server is at %s, want port %d", r.address, port)
	}

	// The same port again: an error that names it, and no second server.
	store := openStore(t, filepath.Join(t.TempDir(), "troy.db"), "app", nil)
	err = run(context.Background(), Options{Store: store, Port: port}, settings{})
	if err == nil || !strings.Contains(err.Error(), "127.0.0.1:"+strconv.Itoa(port)) || !strings.Contains(err.Error(), "another port") {
		t.Errorf("a port in use: %v, want an error that names it and says what to do", err)
	}
	if _, statErr := os.Stat(StatePath(store.Path())); statErr == nil {
		t.Error("a server that did not start left a state file")
	}
}

func TestRunRefusesWhatItCannotStartWith(t *testing.T) {
	store := openStore(t, filepath.Join(t.TempDir(), "troy.db"), "app", nil)
	if err := Run(context.Background(), Options{}); err == nil {
		t.Error("no store: want an error")
	}
	for _, port := range []int{-1, 65536, 100000} {
		if err := Run(context.Background(), Options{Store: store, Port: port}); err == nil || !strings.Contains(err.Error(), strconv.Itoa(port)) {
			t.Errorf("port %d: %v, want an error that names it", port, err)
		}
	}
	missing := filepath.Join(t.TempDir(), "no-such-folder")
	err := run(context.Background(), Options{Store: store}, settings{getenv: func(name string) string {
		if name == AssetsEnv {
			return missing
		}
		return ""
	}})
	if err == nil || !strings.Contains(err.Error(), AssetsEnv) {
		t.Errorf("a folder for the app that is not there: %v, want an error that names %s", err, AssetsEnv)
	}
	// A context that is already done: the server starts, stops and says nothing went wrong.
	done, cancel := context.WithCancel(context.Background())
	cancel()
	if err := Run(done, Options{Store: store}); err != nil {
		t.Errorf("a stop right at the start: %v", err)
	}
	if _, err := os.Stat(StatePath(store.Path())); !os.IsNotExist(err) {
		t.Errorf("the state file is still there (%v)", err)
	}
}

func TestRunServesTheAppFromTheFolderInTheEnvironment(t *testing.T) {
	folder := t.TempDir()
	if err := os.WriteFile(filepath.Join(folder, "index.html"), []byte("<!doctype html><p>being worked on</p>"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := startRun(t, func(_ *Options, set *settings) {
		set.getenv = func(name string) string {
			if name == AssetsEnv {
				return folder
			}
			return ""
		}
	})
	lines := r.out.lines()
	if len(lines) != 2 || lines[1] != "Serving the app from "+folder+" (TROY_UI_ASSETS)." {
		t.Errorf("printed %q, want a second line that says where the app comes from", lines)
	}
	response, err := r.get("/")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var page bytes.Buffer
	_, _ = page.ReadFrom(response.Body)
	if !strings.Contains(page.String(), "being worked on") {
		t.Errorf("/ is not the folder's page: %s", page.String())
	}
}

func TestRunDoesNotCloseTheCallersStore(t *testing.T) {
	r := startRun(t, nil)
	r.stop()
	if err := r.wait(); err != nil {
		t.Fatal(err)
	}
	if _, err := r.store.Projects(false); err != nil {
		t.Errorf("the store was closed by Run: %v", err)
	}
	// A write after the stop goes nowhere but the store: the server no longer listens to it.
	if _, err := r.store.CreateProject("After", "", nil); err != nil {
		t.Errorf("a write after the server stopped: %v", err)
	}
}
