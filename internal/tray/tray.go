// Package tray puts Troy's icon where the system keeps the icons of programs that run in the
// background: the menu bar on macOS, the notification area of the taskbar on Windows, and the
// system tray of a Linux desktop (StatusNotifierItem over D-Bus). The icon carries a menu, and
// the program changes that menu while it runs.
//
// There is no cgo and no library: on macOS the package calls AppKit through the Objective-C
// runtime (objc_darwin.go), on Windows the shell's own functions, and on Linux it speaks the
// D-Bus protocol itself (dbus.go). What the menu says is the caller's; this package only
// shows it.
package tray

import (
	"context"
	"errors"
	"sync"
)

// ErrUnavailable is returned by Run when the system has no place for the icon: no desktop
// session, or (on Linux) a desktop without a system tray, such as GNOME without the
// AppIndicator extension. Nothing was shown then.
var ErrUnavailable = errors.New("this desktop has no place for a tray icon")

// Item is one entry of the menu.
type Item struct {
	// What Options.Clicked receives when the item is chosen. Every item that can be chosen
	// has an ID of its own above 0; separators and labels have none.
	ID    int
	Title string
	// Shown, but cannot be chosen.
	Disabled bool
	// A line between groups of items. Nothing else of the item is used.
	Separator bool
	// A toggle: the item shows a check mark while Checked.
	Checkable bool
	Checked   bool
	// The item a double click on the icon chooses, shown in bold (Windows only).
	Default bool
}

// State is what the icon shows. A State is a value: Set takes a copy.
type State struct {
	Menu []Item
	// Short text next to the icon, such as a count: in the menu bar on macOS, as the label of
	// the indicator on Linux desktops that show one. Empty shows the icon alone.
	Badge string
	// What hovering over the icon says (Windows, Linux) and what a screen reader reads.
	Tooltip string
}

// Options says what the icon does.
type Options struct {
	// What the icon shows first.
	State State
	// Called with an item's ID when the person chooses it. It runs on a goroutine of the
	// package's, one call at a time, and should return quickly.
	Clicked func(id int)
	// Called when the icon itself is clicked where the system opens the program on a click:
	// a left click on Windows, "activate" on Linux. nil shows the menu instead. On macOS a
	// click always shows the menu, as it does for every icon in the menu bar.
	Activated func()
	// Called once the icon is in place, as Clicked is, before any click. Run calls it at
	// most once.
	Shown func()
}

// Tray is an icon while it runs.
type Tray struct {
	options Options

	lock  sync.Mutex
	state State
	// Counts the changes of state, so a platform can tell whether it is behind.
	revision uint64
	// Set by the platform while it runs: makes it pick up a new state soon. Called with lock held.
	wake func()

	quit      chan struct{}
	quitOnce  sync.Once
	shownOnce sync.Once
	clicks    chan func()
	// Run has returned and clicks is closed. Held under lock.
	closed bool

	// Tests only: the environment the Linux tray reads the bus address from. nil is os.Getenv.
	getenv func(string) string
}

// New makes an icon that Run then shows.
func New(options Options) *Tray {
	t := &Tray{
		options: options,
		state:   copyState(options.State),
		quit:    make(chan struct{}),
		clicks:  make(chan func(), 16),
	}
	return t
}

// Set changes what the icon shows. It may be called from any goroutine, before or while Run
// runs.
func (t *Tray) Set(state State) {
	t.lock.Lock()
	defer t.lock.Unlock()
	t.state = copyState(state)
	t.revision++
	if t.wake != nil {
		t.wake()
	}
}

// Quit removes the icon and makes Run return. It may be called from any goroutine, more than
// once.
func (t *Tray) Quit() {
	t.quitOnce.Do(func() { close(t.quit) })
	t.lock.Lock()
	defer t.lock.Unlock()
	if t.wake != nil {
		t.wake()
	}
}

// Run shows the icon and keeps it until ctx is done or Quit is called. It returns
// ErrUnavailable, before showing anything, when the system has no place for an icon.
//
// On macOS it must be called from the main goroutine: AppKit runs on the main thread only,
// and the package keeps the main goroutine on that thread (see tray_darwin.go). Elsewhere any
// goroutine will do.
func (t *Tray) Run(ctx context.Context) error {
	select {
	case <-t.quit:
		return nil
	default:
	}
	// Clicks are handed to the caller on a goroutine of their own, so a slow handler never
	// keeps the system's menu or the event loop waiting.
	delivered := make(chan struct{})
	go func() {
		defer close(delivered)
		for deliver := range t.clicks {
			deliver()
		}
	}()
	err := run(ctx, t)
	t.lock.Lock()
	t.closed = true
	close(t.clicks)
	t.lock.Unlock()
	<-delivered
	return err
}

// current is the state to show and its revision.
func (t *Tray) current() (State, uint64) {
	t.lock.Lock()
	defer t.lock.Unlock()
	return copyState(t.state), t.revision
}

// setWake installs (or, with nil, removes) the platform's way to be told about a new state.
func (t *Tray) setWake(wake func()) {
	t.lock.Lock()
	defer t.lock.Unlock()
	t.wake = wake
}

// quitting reports whether Quit was called.
func (t *Tray) quitting() bool {
	select {
	case <-t.quit:
		return true
	default:
		return false
	}
}

// clicked passes the choice of an item to the caller. Never blocks: when the caller is so far
// behind that 16 choices wait, the person is clicking faster than anything can follow.
func (t *Tray) clicked(id int) {
	if t.options.Clicked == nil || id <= 0 {
		return
	}
	handler := t.options.Clicked
	t.deliver(func() { handler(id) })
}

// shown tells the caller that the icon is in place, the first time the platform says so.
func (t *Tray) shown() {
	if t.options.Shown == nil {
		return
	}
	t.shownOnce.Do(func() { t.deliver(t.options.Shown) })
}

// activated passes a click on the icon to the caller, or reports that there is nobody to take it.
func (t *Tray) activated() bool {
	if t.options.Activated == nil {
		return false
	}
	t.deliver(t.options.Activated)
	return true
}

func (t *Tray) deliver(handler func()) {
	t.lock.Lock()
	defer t.lock.Unlock()
	if t.closed {
		return
	}
	select {
	case t.clicks <- handler:
	default:
	}
}

func copyState(state State) State {
	state.Menu = append([]Item(nil), state.Menu...)
	return state
}

// chosenItem is the item with id in the menu, if it can be chosen.
func chosenItem(menu []Item, id int) (Item, bool) {
	if id <= 0 {
		return Item{}, false
	}
	for _, item := range menu {
		if item.ID == id && !item.Separator && !item.Disabled {
			return item, true
		}
	}
	return Item{}, false
}
