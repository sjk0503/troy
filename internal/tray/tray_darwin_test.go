//go:build darwin

package tray

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"
)

// AppKit runs on the main thread only, and the tests run on goroutines of their own. The main
// goroutine, which init keeps on the main thread, runs what a test hands it here.
var mainThread = make(chan func())

func TestMain(m *testing.M) {
	done := make(chan int)
	go func() { done <- m.Run() }()
	for {
		select {
		case task := <-mainThread:
			task()
		case code := <-done:
			os.Exit(code)
		}
	}
}

// onMain runs task on the main thread and waits for it. The task reports with t.Error, never
// t.Fatal, which would end the main goroutine.
func onMain(task func()) {
	finished := make(chan struct{})
	mainThread <- func() {
		defer close(finished)
		task()
	}
	<-finished
}

// needAppKit loads AppKit on the main thread, where the icon loads it.
func needAppKit(t *testing.T) {
	t.Helper()
	var err error
	onMain(func() { err = loadAppKit() })
	if err != nil {
		t.Fatal(err)
	}
}

// needApplication also makes the NSApplication, as Run does before it builds a menu: a menu
// item sends its action through NSApp, and without one the action goes nowhere. Like Run, it
// needs a window server.
func needApplication(t *testing.T) {
	t.Helper()
	needAppKit(t)
	application := false
	onMain(func() {
		if application = windowServerSession(); application {
			withPool(func() { send(class("NSApplication"), "sharedApplication") })
		}
	})
	if !application {
		t.Skip("no window server in this session")
	}
}

// The bridge passes integers, objects, floating point values and text both ways.
func TestObjectiveCCalls(t *testing.T) {
	needAppKit(t)
	onMain(func() { objectiveCCalls(t) })
}

func objectiveCCalls(t *testing.T) {
	withPool(func() {
		numbers := class("NSNumber")
		if got := sendFloat(send(numbers, "numberWithDouble:", 2.5), "doubleValue"); got != 2.5 {
			t.Errorf("a double came back as %v", got)
		}
		if got := int64(send(send(numbers, "numberWithLongLong:", -7), "longLongValue")); got != -7 {
			t.Errorf("an integer came back as %d", got)
		}
		for _, text := range []string{"", "Troy", "Troy 진행 중 2개", "#42 Fish & chips"} {
			if got := goString(nsString(text)); got != text {
				t.Errorf("%q came back as %q", text, got)
			}
		}
		if got := goString(nsString("a\x00b\xffc")); got != "ab�c" {
			t.Errorf("bad text came back as %q", got)
		}
		if goString(0) != "" || send(0, "count") != 0 {
			t.Error("nil did not answer 0")
		}
		// Two floating point arguments, and an integer and a floating point one together.
		font := send(class("NSFont"), "monospacedDigitSystemFontOfSize:weight:", 15.0, 0.0)
		if got := sendFloat(font, "pointSize"); got != 15 {
			t.Errorf("the font is %v points", got)
		}
		date := send(class("NSDate"), "dateWithTimeIntervalSince1970:", 1.5e9)
		if got := sendFloat(date, "timeIntervalSince1970"); got != 1.5e9 {
			t.Errorf("the date is %v", got)
		}
	})
}

// The drawn icon, used when there is no SF Symbol, is a template of the menu bar's size; its
// size went in as an NSSize, two floating point values.
func TestDrawnImage(t *testing.T) {
	needAppKit(t)
	onMain(func() { drawnImageOnMain(t) })
}

func drawnImageOnMain(t *testing.T) {
	withPool(func() {
		image := drawnImage()
		if image == 0 {
			t.Error("no image")
			return
		}
		if !sendBool(image, "isTemplate") {
			t.Error("not a template")
		}
		if width := sendFloat(image, "size"); width != iconPoints {
			t.Errorf("%v points wide", width)
		}
		if menuBarImage() == 0 {
			t.Error("no icon for the menu bar")
		}
	})
}

// The language is read with Foundation alone, on any goroutine.
func TestKoreanOffTheMainThread(t *testing.T) {
	_ = Korean()
}

// The menu's items reach the array they are aimed at, which is how the event loop learns
// what was chosen.
func TestMenuItemsAddThemselves(t *testing.T) {
	needApplication(t)
	onMain(func() {
		withPool(func() {
			item := menuBarItem{chosenItems: send(send(class("NSMutableArray"), "alloc"), "init")}
			defer send(item.chosenItems, "release")
			menu := buildMenu([]Item{
				{ID: 10, Title: "Open Troy"},
				{Separator: true},
				{Title: "2 in progress", Disabled: true},
				{ID: 100042, Title: "#42 Fish & chips"},
				{ID: 11, Title: "Open at login", Checkable: true, Checked: true},
			}, item.chosenItems)
			defer send(menu, "release")
			if count := int(send(menu, "numberOfItems")); count != 5 {
				t.Errorf("%d items", count)
				return
			}
			entry := func(index int) object { return send(menu, "itemAtIndex:", index) }
			if !sendBool(entry(1), "isSeparatorItem") {
				t.Error("no separator")
			}
			if sendBool(entry(2), "isEnabled") || !sendBool(entry(3), "isEnabled") {
				t.Error("the label can be chosen, or the record cannot")
			}
			if got := goString(send(entry(3), "title")); got != "#42 Fish & chips" {
				t.Errorf("title %q", got)
			}
			if send(entry(4), "state") != controlStateOn || send(entry(0), "state") == controlStateOn {
				t.Error("the check marks are wrong")
			}
			send(menu, "performActionForItemAtIndex:", 3)
			send(menu, "performActionForItemAtIndex:", 0)
			if got := item.chosen(); len(got) != 2 || got[0] != 100042 || got[1] != 10 {
				t.Errorf("chosen %v", got)
			}
			if got := item.chosen(); len(got) != 0 {
				t.Errorf("chosen again: %v", got)
			}
		})
	})
}

func TestRunOffTheMainThread(t *testing.T) {
	needAppKit(t)
	if err := New(Options{}).Run(context.Background()); !errors.Is(err, errNotMainThread) {
		t.Fatalf("got %v", err)
	}
}

// Runs the icon in the menu bar: it takes a new state, passes on the item chosen in its menu,
// and ends with the context.
func TestRunInTheMenuBar(t *testing.T) {
	needAppKit(t)
	clicks := make(chan int, 1)
	shown := make(chan struct{}, 1)
	tray := New(Options{
		Shown:   func() { shown <- struct{}{} },
		State:   State{Tooltip: "Troy", Menu: []Item{{ID: 1, Title: "Open Troy"}, {ID: 2, Title: "Quit Troy"}}},
		Clicked: func(id int) { clicks <- id },
	})
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	// Once the badge is shown, choose the second item, as a click in the open menu would.
	chose := false
	loopHook = func(item menuBarItem) {
		button := send(item.statusItem, "button")
		if !chose && goString(send(button, "title")) == " 1" {
			chose = true
			send(send(item.statusItem, "menu"), "performActionForItemAtIndex:", 1)
		}
	}
	defer func() { loopHook = nil }()
	chosen := 0
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		time.Sleep(300 * time.Millisecond)
		tray.Set(State{Badge: "1", Tooltip: "Troy: 1 in progress", Menu: []Item{{ID: 1, Title: "Open Troy"}, {ID: 7, Title: "#7 Fish"}}})
		select {
		case chosen = <-clicks:
		case <-ctx.Done():
		}
		cancel()
	}()
	var err error
	onMain(func() { err = tray.Run(ctx) })
	cancel()
	<-finished
	if errors.Is(err, ErrUnavailable) {
		t.Skip("no window server in this session")
	}
	if err != nil {
		t.Fatalf("Run returned %v", err)
	}
	if chosen != 7 {
		t.Fatalf("Clicked got %d, want 7", chosen)
	}
	select {
	case <-shown:
	default:
		t.Error("Shown was not called")
	}
}
