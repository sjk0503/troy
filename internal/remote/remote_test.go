package remote

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/sjk0503/troy/internal/mcp"
)

// isolate points Troy's data folder at an empty temporary one and clears the variables.
func isolate(t *testing.T) string {
	t.Helper()
	folder := t.TempDir()
	t.Setenv("TROY_DB", filepath.Join(folder, "troy.db"))
	t.Setenv(AddressVariable, "")
	t.Setenv(KeyVariable, "")
	return folder
}

const testKey = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func TestSettingsAreOwnerOnlyAndWrittenWhole(t *testing.T) {
	folder := isolate(t)
	if err := Save(Settings{URL: "https://troy.example.com", Key: testKey}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(folder, FileName)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("mode %v, want 0600", info.Mode().Perm())
	}
	var saved Settings
	data, _ := os.ReadFile(path)
	if err := json.Unmarshal(data, &saved); err != nil || saved.Key != testKey || saved.URL != "https://troy.example.com" {
		t.Errorf("file holds %q (%v)", data, err)
	}
	entries, _ := os.ReadDir(folder)
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".tmp") {
			t.Errorf("left behind: %s", entry.Name())
		}
	}
	// Written again over the first: still whole, still owner-only.
	if err := Save(Settings{URL: "https://other.example.com"}); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load()
	if err != nil || loaded.URL != "https://other.example.com" || loaded.Key != "" {
		t.Errorf("loaded %+v, %v", loaded, err)
	}
	if err := Remove(); err != nil || Remove() != nil {
		t.Errorf("remove: %v", err)
	}
	if loaded, _ := Load(); loaded.Active() {
		t.Error("still active after remove")
	}
}

func TestEnvironmentOverridesTheFile(t *testing.T) {
	isolate(t)
	if err := Save(Settings{URL: "https://file.example.com", Key: "filekey"}); err != nil {
		t.Fatal(err)
	}
	t.Setenv(AddressVariable, "https://env.example.com/")
	t.Setenv(KeyVariable, "envkey")
	loaded, err := Load()
	if err != nil || loaded.URL != "https://env.example.com" || loaded.Key != "envkey" {
		t.Errorf("loaded %+v, %v", loaded, err)
	}
	if loaded.Host() != "env.example.com" {
		t.Errorf("host %q", loaded.Host())
	}
	// The file itself is untouched by the environment.
	if file, _ := ReadFile(); file.URL != "https://file.example.com" {
		t.Errorf("file read as %+v", file)
	}
}

// Settings that are off keep the address and the key and are not in force: Troy uses the local
// database until they are on again, or until TROY_REMOTE names a server (the saved one keeps
// its saved key).
func TestSettingsThatAreOffAreNotInForce(t *testing.T) {
	isolate(t)
	if err := Save(Settings{URL: "https://troy.example.com", Key: testKey, Off: true}); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load()
	if err != nil || loaded.Active() || loaded.Off {
		t.Errorf("off: %+v, %v", loaded.URL, err)
	}
	saved, err := ReadFile()
	if err != nil || !saved.Off || saved.URL != "https://troy.example.com" || saved.Key != testKey {
		t.Errorf("the file lost what it keeps: %+v, %v", saved.URL, err)
	}
	t.Setenv(AddressVariable, "https://troy.example.com")
	if loaded, _ := Load(); !loaded.Active() || loaded.Key != testKey {
		t.Errorf("TROY_REMOTE of the saved server: active %v, key kept %v", loaded.Active(), loaded.Key == testKey)
	}
	t.Setenv(AddressVariable, "https://other.example.com")
	if loaded, _ := Load(); !loaded.Active() || loaded.Key != "" {
		t.Errorf("TROY_REMOTE of another server got the saved key: %v", loaded.Key != "")
	}
}

func TestAddressValidation(t *testing.T) {
	good := map[string]string{
		"https://troy.example.com":       "https://troy.example.com",
		"https://troy.example.com/":      "https://troy.example.com",
		" https://troy.example.com:8443": "https://troy.example.com:8443",
		"http://127.0.0.1:8080":          "http://127.0.0.1:8080",
		"http://localhost:9":             "http://localhost:9",
		"http://[::1]:8080/":             "http://[::1]:8080",
	}
	for in, want := range good {
		if got, err := NormalizeURL(in); err != nil || got != want {
			t.Errorf("%q: %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{
		"http://troy.example.com", "ftp://troy.example.com", "troy.example.com", "https://", "",
		"https://user:pass@troy.example.com", "https://troy.example.com?x=1", "http://127.0.0.1.example.com",
	} {
		if got, err := NormalizeURL(in); err == nil {
			t.Errorf("%q accepted as %q", in, got)
		}
	}
}

func TestNewKeyIs64Hex(t *testing.T) {
	first, _ := NewKey()
	second, _ := NewKey()
	if len(first) != 64 || first == second || strings.Trim(first, "0123456789abcdef") != "" {
		t.Errorf("keys %q %q", first, second)
	}
}

// fake is a Troy server that records what it is sent.
type fake struct {
	*httptest.Server
	lock     sync.Mutex
	requests []seen
	handle   func(w http.ResponseWriter, r *http.Request, body []byte, call int)
}

type seen struct {
	method string
	header http.Header
	body   string
}

func newFake(t *testing.T, handle func(w http.ResponseWriter, r *http.Request, body []byte, call int)) *fake {
	f := &fake{handle: handle}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		f.lock.Lock()
		f.requests = append(f.requests, seen{r.Method, r.Header.Clone(), string(body)})
		call := len(f.requests)
		f.lock.Unlock()
		f.handle(w, r, body, call)
	}))
	t.Cleanup(f.Close)
	return f
}

func (f *fake) seen() []seen {
	f.lock.Lock()
	defer f.lock.Unlock()
	return append([]seen(nil), f.requests...)
}

func echo(w http.ResponseWriter, r *http.Request, body []byte, _ int) {
	switch {
	case r.Method == http.MethodDelete:
		w.WriteHeader(http.StatusNoContent)
	case !bytes.Contains(body, []byte(`"id"`)):
		w.WriteHeader(http.StatusAccepted)
	default:
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"echo":true}}` + "\n"))
	}
}

// exampleFolder and exampleHome are a made-up working folder and home folder in the style of
// the system the tests run on, since a place's paths must be absolute in its client's style.
var exampleFolder, exampleHome = func() (string, string) {
	if runtime.GOOS == "windows" {
		return `C:\Users\me\dev\shop`, `C:\Users\me`
	}
	return "/Users/me/dev/shop", "/Users/me"
}()

func bridgeFor(f *fake, agent string) *Bridge {
	settings := Settings{URL: f.URL, Key: testKey}
	client := NewClient(settings, exampleFolder, exampleHome, agent)
	return &Bridge{Client: client, Patience: 600 * time.Millisecond, Backoff: 20 * time.Millisecond}
}

func TestBridgeForwardsLinesAndHeaders(t *testing.T) {
	f := newFake(t, echo)
	b := bridgeFor(f, "reviewer")
	var out bytes.Buffer
	b.Run(strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`+"\n\n"+`{"jsonrpc":"2.0","method":"notifications/initialized"}`+"\n"+`{"jsonrpc":"2.0","id":1,"method":"ping"}`), &out)
	lines := strings.Split(strings.TrimRight(out.String(), "\n"), "\n")
	if len(lines) != 2 || !strings.Contains(lines[0], `"echo":true`) {
		t.Fatalf("output %q", out.String())
	}
	requests := f.seen()
	if len(requests) != 4 || requests[3].method != http.MethodDelete {
		t.Fatalf("requests %+v", requests)
	}
	session := requests[0].header.Get("Troy-Session")
	if len(session) != 32 {
		t.Errorf("session %q", session)
	}
	for _, r := range requests {
		if r.header.Get("Authorization") != "Bearer "+testKey || r.header.Get("Troy-Session") != session || r.header.Get("Troy-Agent") != "reviewer" {
			t.Errorf("headers %v", r.header)
		}
		place, err := mcp.DecodePlace(r.header.Get("Troy-Place"))
		if err != nil || place.Folder != exampleFolder {
			t.Errorf("place %v %v", place, err)
		}
	}
	if requests[0].method != http.MethodPost || !strings.Contains(requests[0].body, "ping") {
		t.Errorf("first %+v", requests[0])
	}
}

func TestBridgeSendsNoAgentHeaderWithoutOne(t *testing.T) {
	f := newFake(t, echo)
	bridgeFor(f, "").Run(strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`+"\n"), io.Discard)
	if _, present := f.seen()[0].header["Troy-Agent"]; present {
		t.Error("Troy-Agent sent")
	}
}

func TestBridgeWritesNothingFor202(t *testing.T) {
	f := newFake(t, func(w http.ResponseWriter, r *http.Request, _ []byte, _ int) { w.WriteHeader(http.StatusAccepted) })
	var out bytes.Buffer
	bridgeFor(f, "").Run(strings.NewReader(`{"jsonrpc":"2.0","method":"notifications/initialized"}`+"\n"), &out)
	if out.Len() != 0 {
		t.Errorf("wrote %q", out.String())
	}
}

func TestBridgeWritesEachEventOfAStream(t *testing.T) {
	f := newFake(t, func(w http.ResponseWriter, r *http.Request, _ []byte, _ int) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Write([]byte("event: message\ndata: {\"jsonrpc\":\"2.0\",\"method\":\"notifications/progress\"}\n\ndata: {\"jsonrpc\":\"2.0\",\"id\":7,\n" +
			"data: \"result\":{}}\n\n"))
	})
	var out bytes.Buffer
	bridgeFor(f, "").Run(strings.NewReader(`{"jsonrpc":"2.0","id":7,"method":"x"}`+"\n"), &out)
	want := `{"jsonrpc":"2.0","method":"notifications/progress"}` + "\n" + `{"jsonrpc":"2.0","id":7,"result":{}}` + "\n"
	if out.String() != want {
		t.Errorf("got %q want %q", out.String(), want)
	}
}

func TestBridgeRetriesAServerThatIsWaking(t *testing.T) {
	f := newFake(t, func(w http.ResponseWriter, r *http.Request, body []byte, call int) {
		if r.Method == http.MethodPost && call < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		echo(w, r, body, call)
	})
	var out bytes.Buffer
	bridgeFor(f, "").Run(strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`+"\n"), &out)
	if !strings.Contains(out.String(), `"echo":true`) {
		t.Errorf("output %q", out.String())
	}
}

func TestBridgeAnswersARequestWhenTheServerIsUnreachable(t *testing.T) {
	f := newFake(t, echo)
	f.Close()
	var out bytes.Buffer
	b := bridgeFor(f, "")
	b.Run(strings.NewReader(`{"jsonrpc":"2.0","id":"abc","method":"tools/list"}`+"\n"+`{"jsonrpc":"2.0","method":"notifications/initialized"}`+"\n"), &out)
	lines := strings.Split(strings.TrimRight(out.String(), "\n"), "\n")
	if len(lines) != 1 {
		t.Fatalf("output %q", out.String())
	}
	var reply struct {
		ID    string `json:"id"`
		Error struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(lines[0]), &reply); err != nil || reply.ID != "abc" || reply.Error.Code != -32000 ||
		!strings.HasPrefix(reply.Error.Message, "Troy server 127.0.0.1:") || !strings.Contains(reply.Error.Message, "is not reachable: ") {
		t.Errorf("reply %q (%v)", lines[0], err)
	}
	if strings.Contains(out.String(), testKey) {
		t.Error("the key is in the output")
	}
}

func TestBridgeSaysWhenTheKeyIsRefused(t *testing.T) {
	f := newFake(t, func(w http.ResponseWriter, r *http.Request, _ []byte, _ int) { w.WriteHeader(http.StatusUnauthorized) })
	var out bytes.Buffer
	bridgeFor(f, "").Run(strings.NewReader(`{"jsonrpc":"2.0","id":3,"method":"ping"}`+"\n"), &out)
	if !strings.Contains(out.String(), `"id":3`) || !strings.Contains(out.String(), "refused the owner key") {
		t.Errorf("output %q", out.String())
	}
	if n := len(f.seen()); n != 2 { // one POST (never retried) and the DELETE
		t.Errorf("%d requests", n)
	}
}

func TestBridgePassesOnAJSONRPCErrorBody(t *testing.T) {
	f := newFake(t, func(w http.ResponseWriter, r *http.Request, _ []byte, _ int) {
		w.WriteHeader(http.StatusNotFound)
		w.Write([]byte(`{"jsonrpc":"2.0","id":1,"error":{"code":-32001,"message":"gone"}}`))
	})
	var out bytes.Buffer
	bridgeFor(f, "").Run(strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`+"\n"), &out)
	if !strings.Contains(out.String(), `"gone"`) {
		t.Errorf("output %q", out.String())
	}
}

func TestToolTextAndCheck(t *testing.T) {
	f := newFake(t, func(w http.ResponseWriter, r *http.Request, body []byte, _ int) {
		switch {
		case r.URL.Path == "/healthz":
			w.Write([]byte("ok"))
		case r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		case r.Header.Get("Authorization") != "Bearer "+testKey:
			w.WriteHeader(http.StatusUnauthorized)
		case strings.Contains(string(body), `"ping"`):
			w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"_meta":{"io.modelcontextprotocol/serverInfo":{"name":"troy","version":"9.9.9"}}}}`))
		default:
			w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"content":[{"type":"text","text":"Project #1 \"shop\""}]}}`))
		}
	})
	settings := Settings{URL: f.URL, Key: testKey}
	text, err := ToolText(settings, exampleFolder, exampleHome, "troy-hook", "troy_context", map[string]any{"max_chars": 2400}, 8*time.Second)
	if err != nil || text != `Project #1 "shop"` {
		t.Fatalf("%q %v", text, err)
	}
	var call struct {
		Params struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
			Meta      map[string]any `json:"_meta"`
		} `json:"params"`
	}
	for _, r := range f.seen() {
		if r.method == http.MethodPost {
			json.Unmarshal([]byte(r.body), &call)
		}
	}
	info, _ := call.Params.Meta["io.modelcontextprotocol/clientInfo"].(map[string]any)
	if call.Params.Name != "troy_context" || call.Params.Meta["io.modelcontextprotocol/protocolVersion"] != mcp.ModernVersion || info["name"] != "troy-hook" {
		t.Errorf("call %+v", call)
	}
	if last := f.seen()[len(f.seen())-1]; last.method != http.MethodDelete {
		t.Error("session not ended")
	}

	status := Check(settings)
	if !status.Reachable || !status.KeyAccepted || status.Version != "9.9.9" || status.Problem != "" {
		t.Errorf("status %+v", status)
	}
	status = Check(Settings{URL: f.URL, Key: "wrong"})
	if !status.Reachable || status.KeyAccepted || status.Problem == "" {
		t.Errorf("wrong key: %+v", status)
	}
	f.Close()
	if status = Check(settings); status.Reachable {
		t.Errorf("closed: %+v", status)
	}
}

func TestSavedKeyIsNotUsedForAnotherAddress(t *testing.T) {
	isolate(t)
	if err := Save(Settings{URL: "https://file.example.com", Key: "filekey"}); err != nil {
		t.Fatal(err)
	}
	t.Setenv(AddressVariable, "https://env.example.com")
	loaded, err := Load()
	if err != nil || loaded.URL != "https://env.example.com" || loaded.Key != "" {
		t.Errorf("another address, no key: %+v, %v", loaded, err)
	}
	t.Setenv(KeyVariable, "envkey")
	if loaded, _ = Load(); loaded.Key != "envkey" {
		t.Errorf("the environment's own key is used: %+v", loaded)
	}
	t.Setenv(KeyVariable, "")
	// The saved address itself, spelled differently, keeps the saved key.
	t.Setenv(AddressVariable, "https://FILE.example.com/")
	if loaded, _ = Load(); loaded.Key != "filekey" {
		t.Errorf("the same address keeps its key: %+v", loaded)
	}
}

func TestNoClientFollowsARedirect(t *testing.T) {
	target := newFake(t, echo)
	f := newFake(t, func(w http.ResponseWriter, r *http.Request, _ []byte, _ int) {
		http.Redirect(w, r, target.URL+r.URL.Path, http.StatusFound)
	})
	settings := Settings{URL: f.URL, Key: testKey}

	var out bytes.Buffer
	bridgeFor(f, "").Run(strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`+"\n"), &out)
	if !strings.Contains(out.String(), "HTTP 302") {
		t.Errorf("the bridge names the status: %q", out.String())
	}
	if _, err := ToolText(settings, "", "", "troy-hook", "troy_context", map[string]any{}, 8*time.Second); err == nil || !strings.Contains(err.Error(), "302") {
		t.Errorf("ToolText: %v", err)
	}
	if status := Check(settings); status.Reachable || !strings.Contains(status.Problem, "302") {
		t.Errorf("Check: %+v", status)
	}
	if got := target.seen(); len(got) != 0 {
		t.Errorf("the redirect target was reached with %d requests (the key went along)", len(got))
	}
}

func TestBridgeNumbersMessagesAndKeepsTheNumberOnRetry(t *testing.T) {
	f := newFake(t, func(w http.ResponseWriter, r *http.Request, body []byte, call int) {
		if r.Method == http.MethodPost && (call == 1 || call == 2) { // the first message is tried three times
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		echo(w, r, body, call)
	})
	var out bytes.Buffer
	bridgeFor(f, "").Run(strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`+"\n"+`{"jsonrpc":"2.0","id":2,"method":"ping"}`+"\n"), &out)
	var numbers []string
	for _, r := range f.seen() {
		if r.method == http.MethodPost {
			numbers = append(numbers, r.header.Get("Troy-Request"))
		} else if _, present := r.header["Troy-Request"]; present {
			t.Error("the DELETE carries a Troy-Request")
		}
	}
	if strings.Join(numbers, ",") != "1,1,1,2" {
		t.Errorf("numbers %v", numbers)
	}
}

func TestBridgeStartsALostSessionOverAndTriesTheMessageOnce(t *testing.T) {
	lost := true
	f := newFake(t, func(w http.ResponseWriter, r *http.Request, body []byte, call int) {
		if r.Method == http.MethodPost && lost && strings.Contains(string(body), `"tools/list"`) {
			lost = false
			w.WriteHeader(http.StatusNotFound)
			return
		}
		echo(w, r, body, call)
	})
	initialize := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"clientInfo":{"name":"x"}}}`
	initialized := `{"jsonrpc":"2.0","method":"notifications/initialized"}`
	list := `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`
	var out bytes.Buffer
	bridgeFor(f, "").Run(strings.NewReader(initialize+"\n"+initialized+"\n"+list+"\n"), &out)
	var bodies []string
	for _, r := range f.seen() {
		if r.method == http.MethodPost {
			bodies = append(bodies, r.body)
		}
	}
	want := []string{initialize, initialized, list, initialize, initialized, list}
	if strings.Join(bodies, "\n") != strings.Join(want, "\n") {
		t.Errorf("posts:\n%s", strings.Join(bodies, "\n"))
	}
	// The client sees one reply for its initialize and one for its list; the replayed
	// initialize's reply is discarded.
	if lines := strings.Count(out.String(), "\n"); lines != 2 {
		t.Errorf("output %q", out.String())
	}
	// A session lost again is not started over again: the client gets an error.
	f2 := newFake(t, func(w http.ResponseWriter, r *http.Request, body []byte, call int) {
		if r.Method == http.MethodPost && strings.Contains(string(body), `"tools/list"`) {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		echo(w, r, body, call)
	})
	out.Reset()
	bridgeFor(f2, "").Run(strings.NewReader(initialize+"\n"+list+"\n"), &out)
	if !strings.Contains(out.String(), `"id":2`) || !strings.Contains(out.String(), "does not know this session") {
		t.Errorf("output %q", out.String())
	}
	posts := 0
	for _, r := range f2.seen() {
		if r.method == http.MethodPost {
			posts++
		}
	}
	if posts != 4 { // initialize, list, initialize again, list once more
		t.Errorf("%d posts", posts)
	}
}

func TestBridgeEndsItsSessionOnASignal(t *testing.T) {
	for _, name := range []string{"SIGTERM", "SIGINT", "SIGHUP"} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t, echo)
			b := bridgeFor(f, "")
			signals := make(chan os.Signal, 1)
			exited := make(chan int, 1)
			b.Signals, b.Exit = signals, func(code int) { exited <- code }
			reader, writer := io.Pipe()
			defer writer.Close()
			done := make(chan struct{})
			go func() { b.Run(reader, io.Discard); close(done) }()
			writer.Write([]byte(`{"jsonrpc":"2.0","id":1,"method":"ping"}` + "\n"))
			time.Sleep(50 * time.Millisecond)
			signals <- map[string]os.Signal{"SIGTERM": syscall.SIGTERM, "SIGINT": syscall.SIGINT, "SIGHUP": syscall.SIGHUP}[name]
			select {
			case code := <-exited:
				if code != 0 {
					t.Errorf("exit %d", code)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("the bridge did not exit")
			}
			seen := f.seen()
			if last := seen[len(seen)-1]; last.method != http.MethodDelete {
				t.Errorf("the session was not ended: %+v", last)
			}
			writer.Close() // the end of stdin afterwards must not end the session a second time
			<-done
			deletes := 0
			for _, r := range f.seen() {
				if r.method == http.MethodDelete {
					deletes++
				}
			}
			if deletes != 1 {
				t.Errorf("%d DELETEs", deletes)
			}
		})
	}
}

func TestBridgeAnswersAMessageOverFourMiBWithAnError(t *testing.T) {
	f := newFake(t, echo)
	huge := `{"jsonrpc":"2.0","id":9,"method":"x","params":"` + strings.Repeat("a", MaxLine) + `"}` + "\n"
	var out, logged bytes.Buffer
	b := bridgeFor(f, "")
	b.Log = &logged
	b.Run(strings.NewReader(huge+`{"jsonrpc":"2.0","id":1,"method":"ping"}`+"\n"), &out)
	lines := strings.Split(strings.TrimRight(out.String(), "\n"), "\n")
	if len(lines) != 2 {
		t.Fatalf("output %q", out.String())
	}
	var reply struct {
		ID    json.RawMessage `json:"id"`
		Error struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(lines[0]), &reply); err != nil || string(reply.ID) != "null" || reply.Error.Code != -32600 || !strings.Contains(reply.Error.Message, "4 MiB") {
		t.Errorf("reply %q (%v)", lines[0], err)
	}
	if !strings.Contains(logged.String(), "4 MiB") {
		t.Errorf("log %q", logged.String())
	}
	if !strings.Contains(lines[1], `"echo":true`) {
		t.Errorf("the next message was not served: %q", lines[1])
	}
}

func TestBridgeSaysClearlyWhenThereIsNoKey(t *testing.T) {
	f := newFake(t, func(w http.ResponseWriter, r *http.Request, _ []byte, _ int) { w.WriteHeader(http.StatusUnauthorized) })
	b := bridgeFor(f, "")
	b.Client.Settings.Key = ""
	var out bytes.Buffer
	b.Run(strings.NewReader(`{"jsonrpc":"2.0","id":3,"method":"ping"}`+"\n"), &out)
	if !strings.Contains(out.String(), "has none for it") {
		t.Errorf("output %q", out.String())
	}
	if _, sent := f.seen()[0].header["Authorization"]; sent {
		t.Error("an Authorization header without a key")
	}
}
