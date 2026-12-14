package cli

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sjk0503/troy/internal/core"
	"github.com/sjk0503/troy/internal/remote"
	server "github.com/sjk0503/troy/internal/serve"
	"github.com/sjk0503/troy/internal/sessions"
	"github.com/sjk0503/troy/internal/tray"
	"github.com/sjk0503/troy/internal/web"
)

// `troy ui` and `troy app` show the remote when one is set, also when `--db` names the default
// database (their login entry and their background start do), and not for another database.
func TestTheAppFollowsTheRemote(t *testing.T) {
	setRemote(t, "https://troy.example.com")
	defaultDatabase := core.DefaultPath()
	other := filepath.Join(t.TempDir(), "other.db")
	for name, test := range map[string]struct {
		context Context
		active  bool
	}{
		"no --db":                 {Context{}, true},
		"--db the default":        {Context{DB: &defaultDatabase}, true},
		"--db another database":   {Context{DB: &other}, false},
		"--db the default, tilde": {Context{DB: ptr("~/" + mustRelative(t, core.HomeDir(), defaultDatabase))}, true},
	} {
		settings, active, err := appRemote(test.context)
		check(t, err)
		if active != test.active || (active && settings.URL != "https://troy.example.com") {
			t.Errorf("%s: active %v, settings %+v", name, active, settings.URL)
		}
	}
	t.Setenv("TROY_DB", other)
	if _, active, _ := appRemote(Context{}); active {
		t.Error("TROY_DB keeps the app on that database")
	}
	t.Setenv("TROY_DB", "")

	// A remote without its key is still the remote: every request says what to do, and nothing
	// is sent. The app starts (at login too) instead of failing where nobody reads it.
	check(t, remote.Save(remote.Settings{URL: "https://troy.example.com"}))
	data, err := openAppData(Context{})
	check(t, err)
	defer data.close()
	_, upstream := data.current()
	if upstream == nil || upstream.Address() != "https://troy.example.com" {
		t.Fatalf("no key: %+v", upstream)
	}
	request, _ := http.NewRequest(http.MethodGet, "/api/now", nil)
	if _, err := upstream.Do(request); err == nil || !strings.Contains(err.Error(), "set-key") {
		t.Errorf("no key: %v", err)
	}
	for _, command := range []string{"ui", "app"} {
		if readsLocalDatabase[command] {
			t.Errorf("%s is noted as reading the local database", command)
		}
	}
}

func ptr(text string) *string { return &text }

func mustRelative(t *testing.T, base, path string) string {
	t.Helper()
	relative, err := filepath.Rel(base, path)
	check(t, err)
	return filepath.ToSlash(relative)
}

// In remote mode the menu reads what is in progress from the server (troy serve's /api/now),
// follows its event stream, and says when the server cannot be reached.
func TestTheMenuReadsTheServer(t *testing.T) {
	folder := t.TempDir()
	database := filepath.Join(folder, "server.db")
	store, err := core.Open(database, core.Options{Agent: "codex/a1f"})
	check(t, err)
	t.Cleanup(func() { store.Close() })
	shop, err := store.CreateProject("Shop", "", nil)
	check(t, err)
	docs, err := store.CreateProject("Docs", "", nil)
	check(t, err)
	first, err := store.Create(core.RecordDraft{ProjectID: shop.ID, Kind: core.KindTask, Title: "Price in cents", Status: core.StatusDoing})
	check(t, err)
	time.Sleep(5 * time.Millisecond)
	second, err := store.Create(core.RecordDraft{ProjectID: docs.ID, Kind: core.KindTask, Title: "Write the guide", Status: core.StatusDoing})
	check(t, err)
	_, err = store.Create(core.RecordDraft{ProjectID: shop.ID, Kind: core.KindTask, Title: "Not started"})
	check(t, err)
	session, err := sessions.Open(database).Register("codex/a1f")
	check(t, err)

	instance, err := server.New(server.Config{Database: database, Key: remoteTestKey})
	check(t, err)
	t.Cleanup(instance.Close)
	httpServer := httptest.NewServer(instance.Handler())
	t.Cleanup(httpServer.Close)
	api, err := remote.NewAPI(remote.Settings{URL: httpServer.URL, Key: remoteTestKey})
	check(t, err)

	data := &appData{database: filepath.Join(folder, "troy.db"), upstream: api}
	use := func(upstream web.Upstream) {
		data.lock.Lock()
		data.upstream = upstream
		data.lock.Unlock()
	}
	app := newResidentApp(data, &Console{Stdout: &strings.Builder{}, stderr: &strings.Builder{}})
	app.language = language{korean: false}
	records, err := app.inProgress()
	check(t, err)
	if len(records) != 2 || records[0].ID != second.Record.ID || records[0].Project != "Docs" || records[1].ID != first.Record.ID ||
		records[1].Title != "Price in cents" || records[0].Ended {
		t.Fatalf("records %+v", records)
	}
	check(t, session.Close())
	records, err = app.inProgress()
	check(t, err)
	if len(records) != 2 || !records[0].Ended {
		t.Errorf("after the session ended: %+v", records)
	}
	if state := app.state(); state.Badge != "2" || hasTitle(state, "Cannot reach") {
		t.Errorf("state %+v", state)
	}

	// A change on the server pokes the menu through the event stream.
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	go app.watchServer(ctx, api)
	time.Sleep(200 * time.Millisecond)
	drainPokes(app)
	_, err = store.Create(core.RecordDraft{ProjectID: shop.ID, Kind: core.KindNote, Title: "News"})
	check(t, err)
	select {
	case <-app.changed:
	case <-time.After(10 * time.Second):
		t.Error("the change on the server did not reach the menu")
	}
	stop()

	// A key the server refuses, or a server too old for the app, is said as such.
	refused, err := remote.NewAPI(remote.Settings{URL: httpServer.URL, Key: strings.Repeat("x", 40)})
	check(t, err)
	use(refused)
	if state := app.state(); state.Badge != "2" || !hasTitle(state, "127.0.0.1") || !strings.HasSuffix(titleAt(state, 3), "refused the owner key") {
		t.Errorf("refused: %+v", state.Menu)
	}
	old := httptest.NewServer(http.NotFoundHandler())
	defer old.Close()
	tooOld, err := remote.NewAPI(remote.Settings{URL: old.URL, Key: remoteTestKey})
	check(t, err)
	use(tooOld)
	if state := app.state(); !strings.HasPrefix(titleAt(state, 3), "Update Troy on 127.0.0.1") {
		t.Errorf("too old: %+v", state.Menu)
	}
	use(api)

	// A server that cannot be reached keeps the last records, and the menu says so.
	httpServer.Close()
	state := app.state()
	if state.Badge != "2" || !hasTitle(state, "Cannot reach 127.0.0.1") {
		t.Errorf("unreachable: %+v", state.Menu)
	}
}

func drainPokes(app *residentApp) {
	for {
		select {
		case <-app.changed:
		default:
			return
		}
	}
}

func titleAt(state tray.State, index int) string {
	if index >= len(state.Menu) {
		return ""
	}
	return state.Menu[index].Title
}

func hasTitle(state tray.State, prefix string) bool {
	for _, item := range state.Menu {
		if strings.HasPrefix(item.Title, prefix) {
			return true
		}
	}
	return false
}
