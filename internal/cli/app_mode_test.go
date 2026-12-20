package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sjk0503/troy/internal/core"
	"github.com/sjk0503/troy/internal/remote"
	server "github.com/sjk0503/troy/internal/serve"
	"github.com/sjk0503/troy/internal/web"
)

// A home of its own for a test, so that its default database and its remote settings are
// nobody else's.
func ownHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	for _, name := range []string{"HOME", "USERPROFILE", "XDG_DATA_HOME", "LOCALAPPDATA", "APPDATA"} {
		t.Setenv(name, home)
	}
	return home
}

// appUnderTest is `troy ui` running in the test, with a browser signed in.
type appUnderTest struct {
	t       *testing.T
	data    *appData
	base    string
	session string
	// Every answer the app gave, for the test that the key is in none of them.
	answers bytes.Buffer
}

func startAppUnderTest(t *testing.T) *appUnderTest {
	t.Helper()
	data, err := openAppData(Context{})
	check(t, err)
	a := &appUnderTest{t: t, data: data}
	options := data.options(0, false, &Console{Stdout: io.Discard, stderr: io.Discard})
	ready := make(chan struct{})
	options.Ready = func(app *web.App) {
		data.ready(app)
		close(ready)
	}
	ctx, stop := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		if err := web.Run(ctx, options); err != nil {
			t.Error(err)
		}
	}()
	t.Cleanup(func() {
		stop()
		<-stopped
		data.close()
	})
	select {
	case <-ready:
	case <-time.After(10 * time.Second):
		t.Fatal("the app did not start")
	}
	// Signed in as a browser is, with the address a second `troy ui` would open.
	address, running := web.Running(data.database, data.remoteAddress())
	if !running {
		t.Fatal("the app is not found")
	}
	client := &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Get(address)
	check(t, err)
	response.Body.Close()
	session, found := strings.CutPrefix(response.Header.Get("Location"), "/#s=")
	if !found {
		t.Fatalf("signing in sent the browser to %q", response.Header.Get("Location"))
	}
	a.session = session
	a.base = address[:strings.Index(address, "/?")]
	return a
}

// ask sends a request as the app's page does and returns the status and the answer.
func (a *appUnderTest) ask(method, path string, body any, headers ...string) (int, map[string]any) {
	a.t.Helper()
	var payload io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		check(a.t, err)
		payload = bytes.NewReader(data)
	}
	request, err := http.NewRequest(method, a.base+path, payload)
	check(a.t, err)
	request.Header.Set("Authorization", "Bearer "+a.session)
	request.Header.Set("X-Troy", "1")
	request.Header.Set("Content-Type", "application/json")
	for index := 0; index+1 < len(headers); index += 2 {
		request.Header.Set(headers[index], headers[index+1])
	}
	response, err := (&http.Client{Timeout: 60 * time.Second}).Do(request)
	check(a.t, err)
	defer response.Body.Close()
	data, err := io.ReadAll(response.Body)
	check(a.t, err)
	a.answers.Write(data)
	for name, values := range response.Header {
		a.answers.WriteString(name + ": " + strings.Join(values, ",") + "\n")
	}
	var object map[string]any
	_ = json.Unmarshal(data, &object)
	return response.StatusCode, object
}

// projectNames are the names GET /api/projects lists.
func (a *appUnderTest) projectNames() string {
	a.t.Helper()
	request, err := http.NewRequest(http.MethodGet, a.base+"/api/projects", nil)
	check(a.t, err)
	request.Header.Set("Authorization", "Bearer "+a.session)
	response, err := (&http.Client{Timeout: 60 * time.Second}).Do(request)
	check(a.t, err)
	defer response.Body.Close()
	data, _ := io.ReadAll(response.Body)
	a.answers.Write(data)
	if response.StatusCode != http.StatusOK {
		a.t.Fatalf("GET /api/projects: %d %s", response.StatusCode, data)
	}
	return string(data)
}

// The settings page switches where the records are kept, both ways, through the app itself:
// the settings are saved as `troy remote` saves them, the app shows the other store at once,
// nothing is moved, and the owner key is never in an answer. A server is used only once it
// has accepted the key. A change made with `troy remote` is followed too.
func TestTheAppSwitchesWhereRecordsAreKept(t *testing.T) {
	ownHome(t)
	local, err := core.Open(core.DefaultPath(), core.Options{Agent: "test"})
	check(t, err)
	_, err = local.CreateProject("On this computer", "", nil)
	check(t, err)
	local.Close()

	serverDatabase := filepath.Join(t.TempDir(), "server.db")
	serverStore, err := core.Open(serverDatabase, core.Options{Agent: "test"})
	check(t, err)
	_, err = serverStore.CreateProject("On the server", "", nil)
	check(t, err)
	serverStore.Close()
	instance, err := server.New(server.Config{Database: serverDatabase, Key: remoteTestKey})
	check(t, err)
	t.Cleanup(instance.Close)
	troyServer := httptest.NewServer(instance.Handler())
	t.Cleanup(troyServer.Close)

	app := startAppUnderTest(t)
	status, mode := app.ask(http.MethodGet, "/api/mode", nil)
	if status != http.StatusOK || mode["mode"] != "local" || mode["saved"] != "local" || mode["server"] != "" || mode["hasKey"] != false || mode["fixed"] != "" {
		t.Fatalf("at the start: %d %v", status, mode)
	}
	if names := app.projectNames(); !strings.Contains(names, "On this computer") {
		t.Fatalf("local: %s", names)
	}

	// A key the server refuses changes nothing.
	wrong := strings.Repeat("0", 64)
	status, answer := app.ask(http.MethodPut, "/api/mode", map[string]string{"mode": "remote", "server": troyServer.URL, "key": wrong})
	if status != http.StatusConflict || !strings.Contains(errorMessage(answer), "Nothing was changed") {
		t.Errorf("refused key: %d %v", status, answer)
	}
	if saved, _ := remote.ReadFile(); saved.URL != "" || saved.Key != "" {
		t.Errorf("a refused key was saved: %+v", saved.URL)
	}
	// So does a key too short to be one, or an address that is not https.
	status, _ = app.ask(http.MethodPut, "/api/mode", map[string]string{"mode": "remote", "server": troyServer.URL, "key": "short"})
	expect(t, status == http.StatusBadRequest, "short key: %d", status)
	status, _ = app.ask(http.MethodPut, "/api/mode", map[string]string{"mode": "remote", "server": "http://troy.example.com", "key": remoteTestKey})
	expect(t, status == http.StatusBadRequest, "http address: %d", status)
	status, _ = app.ask(http.MethodPut, "/api/mode", map[string]string{"mode": "remote"})
	expect(t, status == http.StatusBadRequest, "no server: %d", status)

	// A page of another origin is refused, whatever it sends.
	status, _ = app.ask(http.MethodPut, "/api/mode", map[string]string{"mode": "remote", "server": troyServer.URL, "key": remoteTestKey}, "Origin", "https://evil.example")
	expect(t, status == http.StatusForbidden, "another origin: %d", status)
	status, _ = app.ask(http.MethodGet, "/api/mode", nil, "Sec-Fetch-Site", "cross-site")
	expect(t, status == http.StatusForbidden, "a cross-site read: %d", status)
	if saved, _ := remote.ReadFile(); saved.URL != "" {
		t.Errorf("a request of another origin was saved: %+v", saved.URL)
	}

	// To the server: checked, saved, shown.
	status, mode = app.ask(http.MethodPut, "/api/mode", map[string]string{"mode": "remote", "server": troyServer.URL + "/", "key": "  " + remoteTestKey + " "})
	if status != http.StatusOK || mode["mode"] != "remote" || mode["saved"] != "remote" || mode["server"] != troyServer.URL || mode["hasKey"] != true {
		t.Fatalf("to the server: %d %v", status, mode)
	}
	saved, err := remote.ReadFile()
	check(t, err)
	expect(t, saved.URL == troyServer.URL && saved.Key == remoteTestKey && !saved.Off, "saved %+v off %v", saved.URL, saved.Off)
	if names := app.projectNames(); !strings.Contains(names, "On the server") || strings.Contains(names, "On this computer") {
		t.Fatalf("on the server: %s", names)
	}
	if _, running := web.Running(app.data.database, troyServer.URL); !running {
		t.Error("the state file does not say the app shows the server")
	}
	status, mode = app.ask(http.MethodGet, "/api/mode?check=1", nil)
	checked, _ := mode["check"].(map[string]any)
	if status != http.StatusOK || checked["reachable"] != true || checked["keyAccepted"] != true {
		t.Errorf("check: %d %v", status, mode)
	}

	// Back to this computer: the address and the key stay saved, and nothing was moved.
	status, mode = app.ask(http.MethodPut, "/api/mode", map[string]string{"mode": "local"})
	if status != http.StatusOK || mode["mode"] != "local" || mode["saved"] != "local" || mode["server"] != troyServer.URL || mode["hasKey"] != true {
		t.Fatalf("to this computer: %d %v", status, mode)
	}
	saved, _ = remote.ReadFile()
	expect(t, saved.Off && saved.Key == remoteTestKey, "after the switch to this computer: off %v", saved.Off)
	if names := app.projectNames(); !strings.Contains(names, "On this computer") || strings.Contains(names, "On the server") {
		t.Fatalf("back on this computer: %s", names)
	}
	status, _ = app.ask(http.MethodPut, "/api/mode", map[string]string{"mode": "local", "key": remoteTestKey})
	expect(t, status == http.StatusBadRequest, "local with a key: %d", status)

	// And to the saved server again, with nothing typed.
	status, mode = app.ask(http.MethodPut, "/api/mode", map[string]string{"mode": "remote"})
	if status != http.StatusOK || mode["mode"] != "remote" {
		t.Fatalf("to the saved server: %d %v", status, mode)
	}

	// `troy remote off` in a terminal: the app follows.
	succeeded(t, troy(t, "remote", "off"))
	app.data.catchUp()
	if names := app.projectNames(); !strings.Contains(names, "On this computer") {
		t.Fatalf("after troy remote off: %s", names)
	}
	_, mode = app.ask(http.MethodGet, "/api/mode", nil)
	expect(t, mode["mode"] == "local", "after troy remote off: %v", mode)

	// The key is in no answer and in no file but the settings.
	if strings.Contains(app.answers.String(), remoteTestKey) {
		t.Error("an answer of the app holds the owner key")
	}
	state, err := os.ReadFile(web.StatePath(app.data.database))
	check(t, err)
	if strings.Contains(string(state), remoteTestKey) {
		t.Error("the state file holds the owner key")
	}
}

// An app started on a database of its own, or with the remote in its environment, shows where
// its records are and does not switch.
func TestAnAppThatCannotSwitchSaysWhy(t *testing.T) {
	ownHome(t)
	other := filepath.Join(t.TempDir(), "other.db")
	data, err := openAppData(Context{DB: &other})
	check(t, err)
	defer data.close()
	mode, err := data.mode(false)
	check(t, err)
	expect(t, mode.Fixed == "database" && mode.Mode == "local", "--db: %+v", mode)
	if _, err := data.setMode(web.ModeChange{Mode: "remote"}); core.KindOf(err) != core.ErrorConflict {
		t.Errorf("--db switched: %v", err)
	}

	t.Setenv(remote.AddressVariable, "https://troy.example.com")
	t.Setenv(remote.KeyVariable, remoteTestKey)
	data, err = openAppData(Context{})
	check(t, err)
	defer data.close()
	mode, err = data.mode(false)
	check(t, err)
	expect(t, mode.Fixed == "environment" && mode.Mode == "remote" && mode.Host == "troy.example.com" && mode.HasKey, "environment: %+v", mode)
	if _, err := data.setMode(web.ModeChange{Mode: "local"}); core.KindOf(err) != core.ErrorConflict {
		t.Errorf("TROY_REMOTE switched: %v", err)
	}
	if saved, _ := remote.ReadFile(); saved.Off || saved.URL != "" {
		t.Error("a refused switch wrote the settings")
	}
}

// The menu says where the records are and offers the other place: this computer from a server,
// the saved server from this computer, or the settings when no server and key are saved.
func TestTheMenuOffersTheOtherPlace(t *testing.T) {
	ownHome(t)
	data, err := openAppData(Context{})
	check(t, err)
	defer data.close()
	app := newResidentApp(data, &Console{Stdout: io.Discard, stderr: io.Discard})
	if place := app.place(); place.host != "" || place.offer != "choose" {
		t.Errorf("nothing saved: %+v", place)
	}
	check(t, remote.Save(remote.Settings{URL: "https://troy.example.com", Key: remoteTestKey, Off: true}))
	if place := app.place(); place.host != "" || place.offer != "remote" || place.savedHost != "troy.example.com" {
		t.Errorf("a saved server: %+v", place)
	}
	data.lock.Lock()
	data.upstream = keyless{remote.Settings{URL: "https://troy.example.com"}}
	data.lock.Unlock()
	if place := app.place(); place.host != "troy.example.com" || place.offer != "local" {
		t.Errorf("on the server: %+v", place)
	}
	data.lock.Lock()
	data.upstream = nil
	data.lock.Unlock()
	data.fixed = "database"
	if place := app.place(); place.offer != "" {
		t.Errorf("an app that cannot switch: %+v", place)
	}
	state := menuState(language{}, nil, nil, menuPlace{host: "troy.example.com", offer: "local", notice: "Could not switch; see Settings"})
	if !hasTitle(state, "Records: Troy server troy.example.com") || !hasTitle(state, "Use This Computer's Database") || !hasTitle(state, "Could not switch") {
		t.Errorf("menu %+v", state.Menu)
	}
}

func errorMessage(answer map[string]any) string {
	failure, _ := answer["error"].(map[string]any)
	message, _ := failure["message"].(string)
	return message
}
