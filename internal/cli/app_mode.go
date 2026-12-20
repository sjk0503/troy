package cli

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/sjk0503/troy/internal/core"
	"github.com/sjk0503/troy/internal/mcp"
	"github.com/sjk0503/troy/internal/remote"
	"github.com/sjk0503/troy/internal/web"
)

// Where the app (`troy ui`, `troy app`) gets its records: the local database or the Troy server
// of `troy remote`. The app follows the settings while it runs: a change made in its settings
// page or menu (PUT /api/mode), or with `troy remote` in a terminal, switches it without a
// restart. Switching opens the other store and moves or deletes nothing. The owner key goes
// from the settings page to the settings file and from there to the server only.

// How often the app looks whether `troy remote` changed the settings.
var settingsWatch = 2 * time.Second

// appData is the app's source of records, and switching it.
type appData struct {
	// The local database, as an absolute path.
	database string
	// Why the app cannot switch: "database" (--db naming another database, or TROY_DB),
	// "environment" (TROY_REMOTE or TROY_REMOTE_KEY), or "".
	fixed string

	// Held by a switch from start to end, the check of the server included.
	switching sync.Mutex

	lock sync.Mutex
	// One of the two: the local database, or the Troy server.
	store    *core.Store
	upstream web.Upstream
	// Stops telling the menu about the store's changes.
	stopListening func()
	// The settings the source was made from: a remote is set when their URL is.
	settings remote.Settings
	// What is wrong with the settings, or "".
	problem string
	// The running app, once its server answers.
	app *web.App
	// Told after every switch, and of every change of the store (the menu).
	changed func()
	// The settings file as last seen, to notice a change.
	seen fileStamp
}

// fileStamp tells whether a file changed: its size and when it was written, or that it is not
// there.
type fileStamp struct {
	exists bool
	size   int64
	time   time.Time
}

func stampOf(path string) fileStamp {
	info, err := os.Stat(path)
	if err != nil {
		return fileStamp{}
	}
	return fileStamp{exists: true, size: info.Size(), time: info.ModTime()}
}

// openAppData opens what the app shows at its start.
func openAppData(context Context) (*appData, error) {
	d := &appData{database: absoluteDatabase(context)}
	switch {
	case os.Getenv("TROY_DB") != "" || (context.DB != nil && !isDefaultDatabase(*context.DB)):
		d.fixed = "database"
	case os.Getenv(remote.AddressVariable) != "" || os.Getenv(remote.KeyVariable) != "":
		d.fixed = "environment"
	}
	settings, problem := d.wanted()
	if err := d.open(settings, problem); err != nil {
		return nil, err
	}
	d.seen = stampOf(remote.Path())
	return d, nil
}

// wanted is the source the settings ask for now, and what is wrong with them. Settings that
// cannot be read leave the app on the local database, saying so.
func (d *appData) wanted() (remote.Settings, string) {
	if d.fixed == "database" {
		return remote.Settings{}, ""
	}
	settings, err := remote.Load()
	if err != nil {
		return remote.Settings{}, "The remote settings cannot be used: " + err.Error()
	}
	return settings, ""
}

// open makes the source for settings the app's, before its server runs.
func (d *appData) open(settings remote.Settings, problem string) error {
	store, upstream, err := d.make(settings)
	if err != nil {
		return err
	}
	d.lock.Lock()
	defer d.lock.Unlock()
	d.store, d.upstream, d.settings, d.problem = store, upstream, settings, problem
	if store != nil {
		d.stopListening = store.OnChange(d.tell)
	}
	return nil
}

// make opens the source settings ask for: the local database, or the Troy server. A server
// without an owner key is still the server, whose every request fails saying what to do.
func (d *appData) make(settings remote.Settings) (*core.Store, web.Upstream, error) {
	if !settings.Active() {
		store, err := core.Open(d.database, core.Options{Agent: appAgent})
		return store, nil, err
	}
	if settings.Key == "" {
		return nil, keyless{settings}, nil
	}
	api, err := remote.NewAPI(settings)
	if err != nil {
		return nil, nil, &Failure{Message: "Troy is set to the remote server " + settings.Host() + ", but " + err.Error() + "."}
	}
	return nil, api, nil
}

// tell tells the menu that something may have changed. It never blocks for long: the store
// calls it.
func (d *appData) tell() {
	d.lock.Lock()
	changed := d.changed
	d.lock.Unlock()
	if changed != nil {
		changed()
	}
}

// current is the source now: the store, or the server.
func (d *appData) current() (*core.Store, web.Upstream) {
	d.lock.Lock()
	defer d.lock.Unlock()
	return d.store, d.upstream
}

// remoteAddress is the address of the Troy server the app shows, "" for the database.
func (d *appData) remoteAddress() string {
	_, upstream := d.current()
	if upstream == nil {
		return ""
	}
	return upstream.Address()
}

// options are the web server's options for the source now.
func (d *appData) options(port int, open bool, out *Console) web.Options {
	source := d.source()
	options := web.Options{
		Store: source.Store, Upstream: source.Upstream, Database: source.Database, Deps: source.Deps,
		Version: mcp.Version, Port: port, Open: open, Out: out.Stdout,
	}
	options.Ready = d.ready
	return options
}

// source is the web server's source now.
func (d *appData) source() web.Source { return d.sourceOf(d.current()) }

// sourceOf is the web server's source for a store or a server.
func (d *appData) sourceOf(store *core.Store, upstream web.Upstream) web.Source {
	source := web.Source{Database: d.database}
	if upstream != nil {
		source.Upstream, source.Deps = upstream, machineDeps(d.database)
	} else {
		source.Store, source.Deps = store, uiDeps(store, d.database)
	}
	source.Deps.Mode, source.Deps.SetMode = d.mode, d.setMode
	return source
}

// ready is told the running app.
func (d *appData) ready(app *web.App) {
	d.lock.Lock()
	d.app = app
	d.lock.Unlock()
}

// close closes the store, once the server has stopped.
func (d *appData) close() {
	d.switching.Lock()
	defer d.switching.Unlock()
	d.lock.Lock()
	defer d.lock.Unlock()
	if d.stopListening != nil {
		d.stopListening()
		d.stopListening = nil
	}
	if d.store != nil {
		d.store.Close()
		d.store = nil
	}
	d.app = nil
}

// follow switches the app when `troy remote` changed the settings, until ctx ends.
func (d *appData) follow(ctx context.Context) {
	if d.fixed != "" {
		return
	}
	ticker := time.NewTicker(settingsWatch)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			d.catchUp()
		}
	}
}

// catchUp switches the app to what the settings say, when the settings file changed since it
// was last looked at.
func (d *appData) catchUp() {
	stamp := stampOf(remote.Path())
	d.lock.Lock()
	changed := stamp != d.seen
	d.lock.Unlock()
	if !changed {
		return
	}
	d.switching.Lock()
	defer d.switching.Unlock()
	settings, problem := d.wanted()
	if d.switchTo(settings, problem) == nil {
		// Looked at again only when it changes again; after a failure, at the next tick.
		d.lock.Lock()
		d.seen = stamp
		d.lock.Unlock()
	}
}

// switchTo makes the source settings ask for the app's, unless it is that already. The
// caller holds d.switching.
func (d *appData) switchTo(settings remote.Settings, problem string) error {
	d.lock.Lock()
	same := !d.settings.Active() && !settings.Active() || d.settings.URL == settings.URL && d.settings.Key == settings.Key
	app := d.app
	d.problem = problem
	d.lock.Unlock()
	if same {
		d.tell()
		return nil
	}
	if app == nil {
		return core.NewError(core.ErrorConflict, "Troy is still starting; try again in a moment.")
	}
	store, upstream, err := d.make(settings)
	if err != nil {
		return err
	}
	var stopListening func()
	if store != nil {
		stopListening = store.OnChange(d.tell)
	}
	released, err := app.Use(d.sourceOf(store, upstream))
	if err != nil {
		if store != nil {
			stopListening()
			store.Close()
		}
		return core.NewError(core.ErrorConflict, err.Error()+".")
	}

	d.lock.Lock()
	oldStore, oldListening := d.store, d.stopListening
	d.store, d.upstream, d.settings, d.stopListening = store, upstream, settings, stopListening
	d.lock.Unlock()
	if oldListening != nil {
		oldListening()
	}
	if oldStore != nil {
		go func() {
			<-released
			oldStore.Close()
		}()
	}
	d.tell()
	return nil
}

// fixedMessage says why the app cannot switch.
func fixedMessage(fixed string) string {
	if fixed == "database" {
		return "This app was started on a database of its own (--db or TROY_DB) and always shows it. Switch where Troy keeps its records with 'troy remote' instead."
	}
	return "TROY_REMOTE or TROY_REMOTE_KEY is set where this app was started, and decides for it. Switch with 'troy remote' and start the app without them."
}

// mode is GET /api/mode: never the owner key.
func (d *appData) mode(check bool) (web.Mode, error) {
	d.lock.Lock()
	showing, problem := "local", d.problem
	if d.upstream != nil {
		showing = "remote"
	}
	d.lock.Unlock()
	mode := web.Mode{Mode: showing, Saved: "local", Database: d.database, Fixed: d.fixed, Problem: problem}

	// The server is the one in force; while the database is used, the saved one.
	server, err := remote.Load()
	if err != nil {
		mode.Problem = "The remote settings cannot be used: " + err.Error()
		return mode, nil
	}
	if server.Active() {
		mode.Saved = "remote"
	} else if saved, err := remote.ReadFile(); err == nil && saved.URL != "" {
		if address, err := remote.NormalizeURL(saved.URL); err == nil {
			server = remote.Settings{URL: address, Key: saved.Key}
		}
	}
	if server.URL != "" {
		mode.Server, mode.Host, mode.HasKey = server.URL, server.Host(), server.Key != ""
		if check {
			status := remote.Check(server)
			mode.Check = &web.ModeCheck{Reachable: status.Reachable, KeyAccepted: status.KeyAccepted, Version: status.Version, Problem: status.Problem}
		}
	}
	return mode, nil
}

// setMode is PUT /api/mode: it saves the settings as `troy remote off`, `on`, `set` and
// `set-key` do, and switches the app. A server is used only once it has answered and accepted
// the key; until then nothing is saved.
func (d *appData) setMode(change web.ModeChange) (web.Mode, error) {
	if d.fixed != "" {
		return web.Mode{}, core.NewError(core.ErrorConflict, fixedMessage(d.fixed))
	}
	d.switching.Lock()
	defer d.switching.Unlock()
	saved, err := remote.ReadFile()
	if err != nil {
		return web.Mode{}, core.NewError(core.ErrorConflict, "The remote settings cannot be read: "+err.Error()+" Fix or delete "+remote.Path()+" first.")
	}
	switch change.Mode {
	case "local":
		if strings.TrimSpace(change.Server) != "" || change.Key != "" {
			return web.Mode{}, core.NewError(core.ErrorInvalid, "Switching to the local database takes no server and no key.")
		}
		if saved.URL != "" && !saved.Off {
			saved.Off = true
			if err := remote.Save(saved); err != nil {
				return web.Mode{}, core.NewError(core.ErrorDatabase, "Cannot save the settings: "+reason(err))
			}
		}
	case "remote":
		next := saved
		if address := strings.TrimSpace(change.Server); address != "" {
			normal, err := remote.NormalizeURL(address)
			if err != nil {
				return web.Mode{}, core.NewError(core.ErrorInvalid, capitalized(err.Error()))
			}
			next.URL = normal
		}
		if next.URL == "" {
			return web.Mode{}, core.NewError(core.ErrorInvalid, "Enter the address of the Troy server.")
		}
		if change.Key != "" {
			key := strings.TrimSpace(change.Key)
			if len(key) < minimumKeyLength || strings.ContainsAny(key, " \t\r\n") {
				return web.Mode{}, core.NewError(core.ErrorInvalid, fmt.Sprintf("The owner key is one line of at least %d characters, without spaces.", minimumKeyLength))
			}
			next.Key = key
		}
		if next.Key == "" {
			return web.Mode{}, core.NewError(core.ErrorInvalid, "Enter the owner key: the one the server has as TROY_OWNER_KEY ('troy remote key --copy' copies it on a machine that has it).")
		}
		next.Off = false
		if status := remote.Check(next); !status.KeyAccepted {
			return web.Mode{}, core.NewError(core.ErrorConflict, "Nothing was changed: "+status.Problem+".")
		}
		if err := remote.Save(next); err != nil {
			return web.Mode{}, core.NewError(core.ErrorDatabase, "Cannot save the settings: "+reason(err))
		}
	default:
		return web.Mode{}, core.NewError(core.ErrorInvalid, `mode is "local" or "remote".`)
	}
	d.lock.Lock()
	d.seen = stampOf(remote.Path())
	d.lock.Unlock()
	settings, problem := d.wanted()
	if err := d.switchTo(settings, problem); err != nil {
		return web.Mode{}, err
	}
	return d.mode(false)
}

// capitalized starts a sentence of the remote package's with a capital letter.
func capitalized(text string) string {
	if text == "" {
		return text
	}
	return strings.ToUpper(text[:1]) + text[1:]
}

// keyless is a Troy server for which no owner key is saved: every request fails, saying what to
// do, and nothing is sent.
type keyless struct{ settings remote.Settings }

func (k keyless) Address() string { return k.settings.URL }

func (k keyless) Do(*http.Request) (*http.Response, error) {
	return nil, &web.UpstreamError{Message: "No owner key is saved on this machine for the Troy server " + k.settings.Host() +
		". Enter it in Settings, or run 'troy remote set-key'."}
}
