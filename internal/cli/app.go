package cli

import (
	"context"
	"errors"
	"fmt"
	"os/signal"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/sjk0503/troy/internal/core"
	"github.com/sjk0503/troy/internal/mcp"
	"github.com/sjk0503/troy/internal/sessions"
	"github.com/sjk0503/troy/internal/tray"
	"github.com/sjk0503/troy/internal/web"
)

// `troy app`: Troy as a program that keeps running, with its icon where the system keeps the
// icons of such programs (the menu bar on macOS, the notification area on Windows, the system
// tray on Linux), as the native app of Troy 0.2 had in the menu bar. The icon's menu lists the
// records in progress and opens the app at one of them, at its start or at its settings; the
// server behind the app runs in this process for as long as the icon is there, with no idle
// limit. The menu's words are English, or Korean where the system's language is Korean.
//
// Where there is no place for an icon (GNOME without the AppIndicator extension, a session
// without a desktop) `troy app` does what `troy ui --detach` does: it opens the app and stops
// some minutes after the app's window is closed. At login (--no-open) it waits a while for
// the desktop's tray to start, and then gives up quietly.

var appCommand = Command{
	Name: "app", Synopsis: "[--port N] [--no-open] [--detach] [--login on|off]",
	Summary: "Keep Troy running with its icon in the menu bar (macOS), the notification area (Windows) or the system tray (Linux). The icon's menu shows what is in progress and opens the app. --no-open starts it without opening the app, --detach starts it in the background, and --login on or off sets whether it starts when you log in.",
	Flags:   []string{"no-open", "detach"}, Options: []string{"port", "login"},
	Run: func(parsed Parsed, console *Console, context Context) (int, error) {
		port, err := portOption(parsed)
		if err != nil {
			return 0, err
		}
		database := absoluteDatabase(context)
		if value, given := parsed.Options["login"]; given {
			return setLoginFromCommandLine(value, database, console)
		}
		open := !parsed.Flags["no-open"]

		// One app per database: a second `troy app` shows the one that is running.
		if address, running := web.RunningApp(database, ""); running {
			console.Out("Troy is already running at " + address)
			if open {
				if err := web.OpenBrowser(address); err != nil {
					console.Out("No browser could be opened. Open the address above in a browser on this machine.")
				}
			}
			return 0, nil
		}
		if parsed.Flags["detach"] {
			return startAppDetached(database, port, open, console)
		}
		return runApp(database, port, open, console)
	},
}

// How long `troy app --no-open` waits for a place for its icon, and how often it looks: a
// program started at login can be quicker than the desktop's tray. Tests shorten them.
var (
	loginPatience = 2 * time.Minute
	loginRetry    = 3 * time.Second
)

// How often the menu is read again from the database. A write by this process is shown at
// once; one by another process (an agent's MCP server) within this time.
const menuRefresh = 2 * time.Second

// runApp shows the icon and serves the app until the icon's Quit or an interrupt.
func runApp(database string, port int, open bool, console *Console) (int, error) {
	// Opened from the file explorer or at sign-in, Windows gives troy a console window of its
	// own, which nothing is printed to that anyone reads: it goes.
	if StartedByDoubleClick() {
		freeConsole()
	}
	store, err := core.Open(database, core.Options{Agent: appAgent})
	if err != nil {
		return 0, err
	}
	defer store.Close()
	ctx, stop := signal.NotifyContext(context.Background(), interruptSignals()...)
	defer stop()

	app := newResidentApp(store, database, console)
	stopListening := store.OnChange(app.poke)
	defer stopListening()

	giveUp := time.Now().Add(loginPatience)
	for {
		err := app.runIcon(ctx, port, open)
		if !errors.Is(err, tray.ErrUnavailable) {
			if err != nil {
				return 0, &Failure{Message: err.Error()}
			}
			return 0, nil
		}
		if open {
			console.Out("This desktop has no place for Troy's icon, so Troy runs as 'troy ui --detach' does: it stops by itself " +
				strconv.Itoa(int(detachedIdle/time.Minute)) + " minutes after its window is closed.")
			err := web.Run(ctx, web.Options{
				Store: store, Version: mcp.Version, Port: port, Open: true, IdleExit: detachedIdle, Out: console.Stdout,
				Deps: uiDeps(store, database),
			})
			if err != nil {
				return 0, &Failure{Message: err.Error()}
			}
			return 0, nil
		}
		if ctx.Err() != nil || time.Now().After(giveUp) {
			console.Out("This desktop has no place for Troy's icon, so 'troy app --no-open' has nothing to show. Run 'troy ui' to open Troy.")
			return 0, nil
		}
		select {
		case <-ctx.Done():
		case <-time.After(loginRetry):
		}
	}
}

// residentApp is what the icon's menu needs while `troy app` runs.
type residentApp struct {
	store    *core.Store
	registry *sessions.Registry
	database string
	language language
	console  *Console
	// Where "Open at login" is kept; loginErr when this system has no such place.
	login    loginItem
	loginErr error
	// Asks for the menu to be read again now.
	changed chan struct{}

	lock sync.Mutex
	// What the menu lists now.
	records []inProgress
	// Makes addresses that open the app; set once the server answers.
	address func(route string) (string, error)
	// The icon that runs now.
	icon *tray.Tray
	// The server, once the icon is in place: stops it, and is closed when it has stopped.
	stopServer context.CancelFunc
	serverDone chan struct{}
	serverErr  error
}

func newResidentApp(store *core.Store, database string, console *Console) *residentApp {
	login, loginErr := systemLoginItem()
	return &residentApp{
		store: store, registry: sessions.Open(database), database: database, console: console,
		language: language{korean: tray.Korean()}, login: login, loginErr: loginErr,
		changed: make(chan struct{}, 1),
	}
}

// poke asks for the menu to be read again. It never blocks, so the store may call it.
func (a *residentApp) poke() {
	select {
	case a.changed <- struct{}{}:
	default:
	}
}

// runIcon shows one icon until it is quit or ctx ends, and runs the server while it is there.
// It returns tray.ErrUnavailable when the icon could not be shown; nothing was started then.
func (a *residentApp) runIcon(ctx context.Context, port int, open bool) error {
	icon := tray.New(tray.Options{
		State:     a.state(),
		Clicked:   a.clicked,
		Activated: func() { a.open("") },
		Shown:     func() { a.startServer(port, open) },
	})
	a.lock.Lock()
	a.icon = icon
	a.lock.Unlock()

	watching, stopWatching := context.WithCancel(ctx)
	defer stopWatching()
	go a.keepMenuCurrent(watching, icon)

	err := icon.Run(ctx)
	stopWatching()
	serverErr := a.endServer()
	if err != nil {
		return err
	}
	return serverErr
}

// startServer starts the server behind the app, once the icon is in place. When the server
// stops on its own (it could not listen), the icon goes too.
func (a *residentApp) startServer(port int, open bool) {
	serving, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	a.lock.Lock()
	a.stopServer, a.serverDone = stop, done
	icon := a.icon
	a.lock.Unlock()
	go func() {
		defer close(done)
		err := web.Run(serving, web.Options{
			Store: a.store, Version: mcp.Version, Port: port, Open: open, Out: a.console.Stdout, App: true,
			Ready: func(address func(string) (string, error)) {
				a.lock.Lock()
				a.address = address
				a.lock.Unlock()
			},
			Deps: uiDeps(a.store, a.database),
		})
		a.lock.Lock()
		a.serverErr, a.address = err, nil
		a.lock.Unlock()
		icon.Quit()
	}()
}

// endServer stops the server, if it was started, waits for it and returns its error.
func (a *residentApp) endServer() error {
	a.lock.Lock()
	stop, done := a.stopServer, a.serverDone
	a.stopServer, a.serverDone = nil, nil
	a.lock.Unlock()
	if stop == nil {
		return nil
	}
	stop()
	<-done
	a.lock.Lock()
	defer a.lock.Unlock()
	err := a.serverErr
	a.serverErr = nil
	return err
}

// keepMenuCurrent reads the menu again every menuRefresh, and at once after a write of this
// process, and gives the icon the menu when it has changed.
func (a *residentApp) keepMenuCurrent(ctx context.Context, icon *tray.Tray) {
	shown := a.state()
	ticker := time.NewTicker(menuRefresh)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-a.changed:
		}
		if state := a.state(); !reflect.DeepEqual(state, shown) {
			icon.Set(state)
			shown = state
		}
	}
}

// state is what the icon shows now. When the database cannot be read, the records of the last
// reading stay.
func (a *residentApp) state() tray.State {
	records, err := a.inProgress()
	a.lock.Lock()
	if err == nil {
		a.records = records
	}
	records = a.records
	a.lock.Unlock()
	var login *bool
	if a.loginErr == nil {
		enabled := a.login.enabled()
		login = &enabled
	}
	return menuState(a.language, records, login)
}

// inProgress reads the records in progress in the active projects, most recently changed first.
func (a *residentApp) inProgress() ([]inProgress, error) {
	projects, err := a.store.Projects(false)
	if err != nil {
		return nil, err
	}
	names := map[int64]string{}
	for _, summary := range projects {
		names[summary.Project.ID] = summary.Project.Name
	}
	records, err := a.store.List(core.RecordQuery{Statuses: []core.RecordStatus{core.StatusDoing}, Limit: 100})
	if err != nil {
		return nil, err
	}
	list := []inProgress{}
	for _, record := range records {
		name, active := names[record.ProjectID]
		if !active {
			continue
		}
		ended := record.Assignee != nil && a.registry.State(*record.Assignee) == sessions.Ended
		list = append(list, inProgress{ID: record.ID, ProjectID: record.ProjectID, Title: record.Title, Project: name, Ended: ended})
	}
	return list, nil
}

// clicked does what the chosen item of the menu says.
func (a *residentApp) clicked(id int) {
	switch id {
	case menuQuit:
		a.lock.Lock()
		icon := a.icon
		a.lock.Unlock()
		icon.Quit()
	case menuLogin:
		if err := a.toggleLogin(); err != nil {
			a.console.Err("troy: Open at login: " + err.Error())
		}
		a.poke()
	default:
		a.lock.Lock()
		records := a.records
		a.lock.Unlock()
		if route, ok := menuRoute(id, records); ok {
			a.open(route)
		}
	}
}

// toggleLogin turns "Open at login" on or off.
func (a *residentApp) toggleLogin() error {
	if a.loginErr != nil {
		return a.loginErr
	}
	program, err := loginProgram()
	if err != nil {
		return err
	}
	return a.login.set(!a.login.enabled(), loginCommand(program, a.database))
}

// open shows the app at route in a browser, signed in. Before the server answers there is
// nothing to open.
func (a *residentApp) open(route string) {
	a.lock.Lock()
	address := a.address
	a.lock.Unlock()
	if address == nil {
		return
	}
	url, err := address(route)
	if err != nil {
		return
	}
	// Starting a browser may take a moment, which the next click should not wait for.
	go func() {
		if web.OpenBrowser(url) != nil {
			a.console.Out("No browser could be opened. Open Troy at " + url)
		}
	}()
}

// MARK: The menu

// language picks the words of the menu: Korean when the system's language is Korean, as the
// menu of Troy 0.2 did, and English otherwise.
type language struct{ korean bool }

// L is the English or the Korean text.
func (l language) L(english, korean string) string {
	if l.korean {
		return korean
	}
	return english
}

// inProgress is a record in progress as the menu lists it.
type inProgress struct {
	ID, ProjectID int64
	Title         string
	// The project's name.
	Project string
	// The session that holds it has ended.
	Ended bool
}

// The IDs of the menu's items. A record in progress is menuRecord plus its number.
const (
	menuOpen          = 1
	menuSettings      = 2
	menuLogin         = 3
	menuQuit          = 4
	menuAllInProgress = 5
	menuRecord        = 1_000_000
	// Above this a menu ID does not fit every system (D-Bus menus number their items with
	// 32-bit integers, and the tray package numbers what has no ID from 1<<30).
	menuLastID = 1<<30 - 1
)

// How many records the menu lists (the rest are one item away), and how many characters of
// a title it shows.
const (
	menuRecords    = 8
	menuTitleRunes = 60
)

// menuState is the icon's state for the records in progress: the menu, the count beside the
// icon and its tooltip. login is whether Troy starts at login, nil when the system has no
// place for that.
func menuState(l language, records []inProgress, login *bool) tray.State {
	count := len(records)
	menu := []tray.Item{
		{ID: menuOpen, Title: l.L("Open Troy", "Troy 열기"), Default: true},
		{Separator: true},
	}
	if count == 0 {
		menu = append(menu, tray.Item{Title: l.L("Nothing in progress", "진행 중인 작업 없음"), Disabled: true})
	} else {
		menu = append(menu, tray.Item{Title: l.L(fmt.Sprintf("%d in progress", count), fmt.Sprintf("진행 중 %d개", count)), Disabled: true})
	}
	projects := map[int64]bool{}
	for _, record := range records {
		projects[record.ProjectID] = true
	}
	listed := 0
	for _, record := range records {
		if listed == menuRecords {
			break
		}
		if record.ID <= 0 || record.ID > menuLastID-menuRecord {
			continue
		}
		title := fmt.Sprintf("#%d %s", record.ID, shorten(record.Title, menuTitleRunes))
		if len(projects) > 1 {
			title += " (" + shorten(record.Project, 24) + ")"
		}
		if record.Ended {
			title += l.L(", session ended", ", 세션 종료됨")
		}
		menu = append(menu, tray.Item{ID: menuRecord + int(record.ID), Title: title})
		listed++
	}
	if count > listed {
		more := count - listed
		menu = append(menu, tray.Item{ID: menuAllInProgress, Title: l.L(fmt.Sprintf("%d more…", more), fmt.Sprintf("%d개 더 보기…", more))})
	}
	menu = append(menu, tray.Item{Separator: true}, tray.Item{ID: menuSettings, Title: l.L("Settings…", "설정…")})
	if login != nil {
		menu = append(menu, tray.Item{ID: menuLogin, Title: l.L("Open at Login", "로그인 시 열기"), Checkable: true, Checked: *login})
	}
	menu = append(menu, tray.Item{Separator: true}, tray.Item{ID: menuQuit, Title: l.L("Quit Troy", "Troy 종료")})

	state := tray.State{Menu: menu, Tooltip: "Troy"}
	if count > 0 {
		state.Badge = strconv.Itoa(count)
		state.Tooltip = l.L(fmt.Sprintf("Troy: %d in progress", count), fmt.Sprintf("Troy: 진행 중 %d개", count))
	}
	return state
}

// menuRoute is where the app opens for a menu item: a route of the app's router, "" for its
// start. ok is false for an item that opens nothing.
func menuRoute(id int, records []inProgress) (route string, ok bool) {
	switch {
	case id == menuOpen:
		return "", true
	case id == menuSettings:
		return "#/settings", true
	case id == menuAllInProgress:
		return "#/all/now", true
	case id > menuRecord && id <= menuLastID:
		number := int64(id - menuRecord)
		for _, record := range records {
			if record.ID == number {
				return fmt.Sprintf("#/p/%d/now?r=%d", record.ProjectID, number), true
			}
		}
		// No longer in progress: the app finds it in every project.
		return fmt.Sprintf("#/all/now?r=%d", number), true
	}
	return "", false
}

// shorten cuts text to at most limit characters, ending in … when it was cut. Line ends and
// tabs become spaces.
func shorten(text string, limit int) string {
	text = strings.Join(strings.Fields(text), " ")
	if utf8.RuneCountInString(text) <= limit {
		return text
	}
	runes := []rune(text)
	return strings.TrimRight(string(runes[:limit-1]), " ") + "…"
}

// MARK: Starting

// startAppDetached starts `troy app` again as a process of its own, and returns once it
// answers (or after ten seconds, when it has no icon to show and runs as `troy ui` does).
func startAppDetached(database string, port int, open bool, console *Console) (int, error) {
	arguments := []string{"--db", database, "app"}
	if port != 0 {
		arguments = append(arguments, "--port", strconv.Itoa(port))
	}
	if !open {
		arguments = append(arguments, "--no-open")
	}
	if err := spawnDetached(arguments); err != nil {
		return 0, &Failure{Message: "Cannot start Troy in the background: " + err.Error()}
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if address, running := web.RunningApp(database, ""); running {
			console.Out("Troy is running in the background at " + address)
			return 0, nil
		}
		time.Sleep(150 * time.Millisecond)
	}
	console.Out("Troy was started in the background. If no icon appears, run 'troy app' to see why.")
	return 0, nil
}

// setLoginFromCommandLine is `troy app --login on|off`.
func setLoginFromCommandLine(value, database string, console *Console) (int, error) {
	var enabled bool
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "on":
		enabled = true
	case "off":
	default:
		return 0, &UsageError{Message: fmt.Sprintf("--login is on or off, got '%s'.", value)}
	}
	item, err := systemLoginItem()
	if err != nil {
		return 0, &Failure{Message: "Cannot start Troy at login: " + err.Error() + "."}
	}
	program, err := loginProgram()
	if err != nil {
		return 0, &Failure{Message: "Cannot find the troy program: " + err.Error()}
	}
	if err := item.set(enabled, loginCommand(program, database)); err != nil {
		return 0, &Failure{Message: "Cannot change what starts at login: " + err.Error() + "."}
	}
	if enabled {
		console.Out("Troy's icon now starts when you log in (" + item.where() + ").")
	} else {
		console.Out("Troy no longer starts when you log in.")
	}
	return 0, nil
}
