package cli

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/sjk0503/troy/internal/mcp"
	"github.com/sjk0503/troy/internal/remote"
)

const remoteTestKey = "fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210"

// fakeServer is a Troy server that records the bodies of the POSTs it gets.
type fakeServer struct {
	*httptest.Server
	lock    sync.Mutex
	posts   []string
	headers []http.Header
	deletes int
	reply   func(body string) (int, string)
}

func newFakeServer(t *testing.T, reply func(body string) (int, string)) *fakeServer {
	t.Helper()
	f := &fakeServer{reply: reply}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if r.URL.Path == "/healthz" {
			w.Write([]byte("ok"))
			return
		}
		f.lock.Lock()
		defer f.lock.Unlock()
		if r.Method == http.MethodDelete {
			f.deletes++
			w.WriteHeader(http.StatusNoContent)
			return
		}
		f.posts = append(f.posts, string(body))
		f.headers = append(f.headers, r.Header.Clone())
		if r.Header.Get("Authorization") != "Bearer "+remoteTestKey {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		status, text := f.reply(string(body))
		if text == "" {
			w.WriteHeader(status)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		w.Write([]byte(text))
	}))
	t.Cleanup(f.Close)
	return f
}

func (f *fakeServer) count() int {
	f.lock.Lock()
	defer f.lock.Unlock()
	return len(f.posts)
}

// setRemote saves settings in the test home and removes them when the test ends.
func setRemote(t *testing.T, address string) {
	t.Helper()
	t.Cleanup(func() { remote.Remove() })
	if err := remote.Save(remote.Settings{URL: address, Key: remoteTestKey}); err != nil {
		t.Fatal(err)
	}
}

func contextReply(text string) func(string) (int, string) {
	return func(body string) (int, string) {
		encoded, _ := json.Marshal(text)
		return 200, `{"jsonrpc":"2.0","id":1,"result":{"content":[{"type":"text","text":` + string(encoded) + `}]}}`
	}
}

func TestRemoteCommandsKeepTheSettings(t *testing.T) {
	t.Cleanup(func() { remote.Remove() })
	contains(t, succeeded(t, troy(t, "remote", "status")), "No remote is set")
	run := troy(t, "remote", "set", "http://troy.example.com")
	expect(t, run.status == 1 && strings.Contains(run.stderr, "https://"), "http accepted: %+v", run)
	contains(t, succeeded(t, troy(t, "remote", "set", "https://troy.example.com/")), "https://troy.example.com.")
	saved, err := remote.ReadFile()
	check(t, err)
	equal(t, saved.URL, "https://troy.example.com")

	out := succeeded(t, troy(t, "remote", "new-key"))
	saved, _ = remote.ReadFile()
	expect(t, len(saved.Key) == 64, "key %q", saved.Key)
	expect(t, !strings.Contains(out, saved.Key), "the key was printed")
	equal(t, saved.URL, "https://troy.example.com")

	run = troyWith(t, "too short\n", "remote", "set-key")
	expect(t, run.status == 1, "short key accepted: %+v", run)
	succeeded(t, troyWith(t, "  "+remoteTestKey+"  \n", "remote", "set-key"))
	saved, _ = remote.ReadFile()
	equal(t, saved.Key, remoteTestKey)

	file := filepath.Join(t.TempDir(), "server.env")
	out = succeeded(t, troy(t, "remote", "key", "--env-file", file))
	expect(t, !strings.Contains(out, remoteTestKey), "the key was printed")
	data, err := os.ReadFile(file)
	check(t, err)
	equal(t, string(data), "TROY_OWNER_KEY="+remoteTestKey+"\n")
	if runtime.GOOS != "windows" {
		info, _ := os.Stat(file)
		expect(t, info.Mode().Perm() == 0o600, "mode %v", info.Mode().Perm())
	}

	// A file that is there is never overwritten.
	again := troy(t, "remote", "key", "--env-file", file)
	expect(t, again.status == 1, "key over an existing file: %+v", again)
	contains(t, again.stderr, "exists already")
	data, err = os.ReadFile(file)
	check(t, err)
	equal(t, string(data), "TROY_OWNER_KEY="+remoteTestKey+"\n")

	var copied string
	copyToClipboard = func(text string) error { copied = text; return nil }
	t.Cleanup(func() { copyToClipboard = defaultCopy })
	equal(t, succeeded(t, troy(t, "remote", "key", "--copy")), "Copied\n")
	equal(t, copied, remoteTestKey)
	expect(t, troy(t, "remote", "key").status == 2, "key without a target")
	expect(t, troy(t, "remote", "key", "--copy", "--env-file", file).status == 2, "key with both targets")

	// off goes back to the local database and keeps the address and the key, which on uses
	// again; forget deletes them.
	contains(t, succeeded(t, troy(t, "remote", "off")), "local database")
	saved, _ = remote.ReadFile()
	expect(t, saved.Off && saved.URL == "https://troy.example.com" && saved.Key == remoteTestKey, "after off: %+v", saved.URL)
	loaded, err := remote.Load()
	check(t, err)
	expect(t, !loaded.Active(), "a remote that is off is active")
	contains(t, succeeded(t, troy(t, "remote", "status")), "is off")
	contains(t, succeeded(t, troy(t, "remote", "off")), "local database")
	contains(t, succeeded(t, troy(t, "remote", "on")), "https://troy.example.com")
	saved, _ = remote.ReadFile()
	expect(t, !saved.Off && saved.Key == remoteTestKey, "after on: off %v", saved.Off)
	succeeded(t, troy(t, "remote", "off"))
	contains(t, succeeded(t, troy(t, "remote", "set", "https://troy.example.com")), "now uses")
	saved, _ = remote.ReadFile()
	expect(t, !saved.Off, "set leaves the remote off")
	contains(t, succeeded(t, troy(t, "remote", "forget")), "Deleted")
	expect(t, !fileExists(remote.Path()), "settings left behind")
	run = troy(t, "remote", "on")
	expect(t, run.status == 1 && strings.Contains(run.stderr, "no server is saved"), "on without a server: %+v", run)
	contains(t, succeeded(t, troy(t, "remote", "off")), "local database")
}

var defaultCopy = copyToClipboard

func TestRemoteStatusAgainstAFake(t *testing.T) {
	f := newFakeServer(t, func(body string) (int, string) {
		return 200, `{"jsonrpc":"2.0","id":1,"result":{"_meta":{"io.modelcontextprotocol/serverInfo":{"name":"troy","version":"4.5.6"}}}}`
	})
	setRemote(t, f.URL)
	run := troy(t, "remote", "status")
	expect(t, run.status == 0, "%+v", run)
	contains(t, run.stdout, "reachable: yes")
	contains(t, run.stdout, "key:       accepted")
	contains(t, run.stdout, "version:   4.5.6")
	expect(t, !strings.Contains(run.stdout+run.stderr, remoteTestKey), "the key was printed")
	var ping map[string]any
	check(t, json.Unmarshal([]byte(f.posts[0]), &ping))
	params := ping["params"].(map[string]any)["_meta"].(map[string]any)
	equal(t, params["io.modelcontextprotocol/clientInfo"].(map[string]any)["name"].(string), "troy-remote-status")
	equal(t, params["io.modelcontextprotocol/protocolVersion"].(string), mcp.ModernVersion)

	check(t, remote.Save(remote.Settings{URL: f.URL, Key: strings.Repeat("a", 40)}))
	run = troy(t, "remote", "status")
	expect(t, run.status == 1, "%+v", run)
	contains(t, run.stdout, "key:       refused")

	f.Close()
	run = troy(t, "remote", "status")
	expect(t, run.status == 1, "%+v", run)
	contains(t, run.stdout, "reachable: no")
}

func TestMcpRunsTheBridgeWithARemote(t *testing.T) {
	f := newFakeServer(t, func(body string) (int, string) {
		if !strings.Contains(body, `"id"`) {
			return 202, ""
		}
		return 200, `{"jsonrpc":"2.0","id":5,"result":{"remote":true}}`
	})
	setRemote(t, f.URL)
	t.Setenv("TROY_AGENT", "scout")
	cwd, _ := os.Getwd()
	input := `{"jsonrpc":"2.0","id":5,"method":"tools/list"}` + "\n" + `{"jsonrpc":"2.0","method":"notifications/initialized"}` + "\n"
	run := troyWith(t, input, "mcp")
	equal(t, run.stdout, `{"jsonrpc":"2.0","id":5,"result":{"remote":true}}`+"\n")
	expect(t, f.count() == 2 && f.deletes == 1, "posts %d deletes %d", f.count(), f.deletes)
	place, err := mcp.DecodePlace(f.headers[0].Get("Troy-Place"))
	check(t, err)
	equal(t, place.Folder, cwd)
	equal(t, f.headers[0].Get("Troy-Agent"), "scout")
	equal(t, f.headers[1].Get("Troy-Session"), f.headers[0].Get("Troy-Session"))
}

func TestAnExplicitDatabaseKeepsLocalMode(t *testing.T) {
	f := newFakeServer(t, func(string) (int, string) { return 200, `{"jsonrpc":"2.0","id":1,"result":{}}` })
	setRemote(t, f.URL)
	database := filepath.Join(t.TempDir(), "troy.db")
	input := `{"jsonrpc":"2.0","id":1,"method":"ping"}` + "\n"
	run := troyWith(t, input, "--db", database, "mcp")
	contains(t, run.stdout, `"id":1`)
	t.Setenv("TROY_DB", database)
	troyWith(t, input, "mcp")
	expect(t, f.count() == 0 && f.deletes == 0, "the remote was used: %d", f.count())
	// And the hook.
	t.Chdir(t.TempDir())
	equal(t, succeeded(t, troy(t, "--db", database, "context", "--quiet")), "")
	expect(t, f.count() == 0, "the hook used the remote")
}

func TestTheHookPrintsTheRemoteTextFramed(t *testing.T) {
	f := newFakeServer(t, contextReply(`Project #1 "shop": 3 records`))
	setRemote(t, f.URL)
	t.Chdir(t.TempDir())
	out := succeeded(t, troy(t, "context", "--quiet", "--project", "shop", "--max-chars", "1500"))
	equal(t, out, mcp.SessionStartLine+"\n"+`Project #1 "shop": 3 records`+"\n")
	var call struct {
		Params struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
			Meta      map[string]any `json:"_meta"`
		} `json:"params"`
	}
	check(t, json.Unmarshal([]byte(f.posts[0]), &call))
	equal(t, call.Params.Name, "troy_context")
	equal(t, call.Params.Arguments["project"].(string), "shop")
	expect(t, call.Params.Arguments["max_chars"].(float64) == 1500, "arguments %v", call.Params.Arguments)
	equal(t, call.Params.Meta["io.modelcontextprotocol/clientInfo"].(map[string]any)["name"].(string), "troy-hook")
	expect(t, f.deletes == 1, "session not ended")
	expect(t, f.headers[0].Get("Troy-Place") != "", "no place")
}

func TestTheHookPrintsNothingWhenTheRemoteFails(t *testing.T) {
	t.Chdir(t.TempDir())
	// A server that errors, one that says nothing, one that does not answer.
	for _, reply := range []func(string) (int, string){
		func(string) (int, string) { return 500, "" },
		contextReply("   "),
		func(string) (int, string) {
			return 200, `{"jsonrpc":"2.0","id":1,"result":{"isError":true,"content":[{"type":"text","text":"no project"}]}}`
		},
	} {
		f := newFakeServer(t, reply)
		setRemote(t, f.URL)
		equal(t, succeeded(t, troy(t, "context", "--quiet")), "")
	}
	f := newFakeServer(t, contextReply("x"))
	setRemote(t, f.URL)
	f.Close()
	equal(t, succeeded(t, troy(t, "context", "--quiet")), "")
}

func TestLocalCommandsNoteTheRemote(t *testing.T) {
	setRemote(t, "https://troy.example.com")
	database := filepath.Join(t.TempDir(), "troy.db")
	for _, command := range [][]string{{"projects"}, {"search", "x"}, {"stats"}, {"now"}} {
		run := troy(t, append([]string{"--db", database}, command...)...)
		expect(t, !strings.Contains(run.stderr, "remote server"), "%v noted with --db: %q", command, run.stderr)
	}
	// Without --db the note comes first (the command itself may fail on the missing database).
	run := troy(t, "projects")
	expect(t, strings.HasPrefix(run.stderr, "Troy is set to the remote server troy.example.com; this command reads the local database, which the remote does not update.\n"), "stderr %q", run.stderr)
	// A command that does not read the local database says nothing.
	run = troy(t, "version")
	equal(t, run.stderr, "")
}
