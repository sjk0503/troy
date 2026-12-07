package tray

import (
	"image/color"
	"sync"
	"testing"
	"time"
)

func TestSetCopiesTheState(t *testing.T) {
	menu := []Item{{ID: 1, Title: "Open Troy"}}
	tray := New(Options{State: State{Menu: menu}})
	menu[0].Title = "changed"
	if state, _ := tray.current(); state.Menu[0].Title != "Open Troy" {
		t.Fatal("New kept the caller's slice")
	}
	next := []Item{{ID: 2, Title: "Quit"}}
	tray.Set(State{Menu: next})
	next[0].Title = "changed"
	state, revision := tray.current()
	if state.Menu[0].Title != "Quit" || revision != 1 {
		t.Fatalf("got %+v, revision %d", state, revision)
	}
}

func TestSetAndQuitWakeThePlatform(t *testing.T) {
	tray := New(Options{})
	woken := 0
	tray.setWake(func() { woken++ })
	tray.Set(State{Badge: "1"})
	tray.Quit()
	tray.Quit()
	if woken != 3 || !tray.quitting() {
		t.Fatalf("woken %d times, quitting %v", woken, tray.quitting())
	}
}

func TestClicksReachTheCallerOneAtATime(t *testing.T) {
	var lock sync.Mutex
	var got []int
	running, most := 0, 0
	tray := New(Options{Clicked: func(id int) {
		lock.Lock()
		running++
		most = max(most, running)
		lock.Unlock()
		time.Sleep(time.Millisecond)
		lock.Lock()
		running--
		got = append(got, id)
		lock.Unlock()
	}})
	delivered := make(chan struct{})
	go func() {
		for deliver := range tray.clicks {
			deliver()
		}
		close(delivered)
	}()
	for id := 1; id <= 5; id++ {
		tray.clicked(id)
	}
	// Separators, labels and items without an ID are never passed on.
	tray.clicked(0)
	tray.clicked(-3)
	tray.lock.Lock()
	tray.closed = true
	close(tray.clicks)
	tray.lock.Unlock()
	<-delivered
	// After Run has returned, a click goes nowhere instead of panicking.
	tray.clicked(9)
	if len(got) != 5 || got[0] != 1 || got[4] != 5 || most != 1 {
		t.Fatalf("got %v, at most %d at once", got, most)
	}
}

func TestActivatedWithoutHandler(t *testing.T) {
	if New(Options{}).activated() {
		t.Fatal("a tray without Activated took the click")
	}
	called := false
	tray := New(Options{Activated: func() { called = true }})
	if !tray.activated() {
		t.Fatal("the click was not taken")
	}
	(<-tray.clicks)()
	if !called {
		t.Fatal("Activated was not called")
	}
}

func TestShownOnce(t *testing.T) {
	New(Options{}).shown() // nobody to tell
	calls := 0
	tray := New(Options{Shown: func() { calls++ }})
	tray.shown()
	tray.shown()
	if len(tray.clicks) != 1 {
		t.Fatalf("%d calls waiting", len(tray.clicks))
	}
	(<-tray.clicks)()
	if calls != 1 {
		t.Fatalf("Shown called %d times", calls)
	}
}

func TestChosenItem(t *testing.T) {
	menu := []Item{{ID: 1, Title: "a"}, {ID: 2, Title: "b", Disabled: true}, {ID: 3, Separator: true}, {Title: "label"}}
	if item, ok := chosenItem(menu, 1); !ok || item.Title != "a" {
		t.Error("an enabled item was not found")
	}
	for _, id := range []int{0, 2, 3, 4} {
		if _, ok := chosenItem(menu, id); ok {
			t.Errorf("item %d can be chosen", id)
		}
	}
}

func TestMenuEntriesKeepIDs(t *testing.T) {
	entries := menuEntries([]Item{
		{ID: 5, Title: "a"},
		{Separator: true, ID: 6},
		{Title: "label"},
		{ID: 5, Title: "duplicate"},
		{ID: syntheticMenuID + 1, Title: "too large"},
	})
	ids := []int32{5, syntheticMenuID + 1, syntheticMenuID + 2, syntheticMenuID + 3, syntheticMenuID + 4}
	for index, entry := range entries {
		if entry.id != ids[index] {
			t.Errorf("entry %d numbered %d, want %d", index, entry.id, ids[index])
		}
	}
}

func TestDrawIcon(t *testing.T) {
	for _, size := range []int{16, 20, 24, 32, 48, 64} {
		app := drawIcon(size, styleApp)
		if app.Bounds().Dx() != size || app.Bounds().Dy() != size {
			t.Fatalf("size %d drawn as %v", size, app.Bounds())
		}
		// The rounded corners are transparent and the edges' middles are opaque.
		if app.NRGBAAt(0, 0).A != 0 || app.NRGBAAt(size-1, size-1).A != 0 {
			t.Errorf("size %d: corners not transparent", size)
		}
		if app.NRGBAAt(size/2, 0).A < 200 || app.NRGBAAt(0, size/2).A < 200 {
			t.Errorf("size %d: edges not opaque", size)
		}
		// The ring's hole shows the purple, the top right dot is white.
		hole := pointIn(size, ringCenter)
		if c := app.NRGBAAt(hole[0], hole[1]); c.R > 0xc0 && c.G > 0xc0 {
			t.Errorf("size %d: the ring's hole is white: %v", size, c)
		}
		dot := pointIn(size, dots[0].center)
		if c := app.NRGBAAt(dot[0], dot[1]); c.R < 0xd0 || c.G < 0xd0 || c.B < 0xd0 {
			t.Errorf("size %d: the top right dot is not white: %v", size, c)
		}
		// The template is black where the glyph is and transparent around it.
		template := drawIcon(size, styleTemplate)
		if c := template.NRGBAAt(0, size-1); c.A != 0 {
			t.Errorf("size %d: template corner %v", size, c)
		}
		at := pointAt(size, 0.94, dots[0].center)
		if c := template.NRGBAAt(at[0], at[1]); c != (color.NRGBA{0, 0, 0, 255}) {
			t.Errorf("size %d: template dot %v", size, c)
		}
	}
	if picture := drawIcon(0, styleApp); picture.Bounds().Dx() != 0 {
		t.Error("size 0 drew something")
	}
}

// pointIn is the pixel of a point of the glyph's unit square in the app style at size.
func pointIn(size int, p point) [2]int { return pointAt(size, 0.72, p) }

// pointAt is the pixel of a point of the glyph's unit square when the glyph takes share of the icon.
func pointAt(size int, share float64, p point) [2]int {
	side := float64(size) * share
	margin := (float64(size) - side) / 2
	return [2]int{int(margin + p.x*side), int(margin + p.y*side)}
}

func TestKoreanLocale(t *testing.T) {
	cases := []struct {
		env  map[string]string
		want bool
	}{
		{map[string]string{"LANG": "ko_KR.UTF-8"}, true},
		{map[string]string{"LANG": "en_US.UTF-8"}, false},
		{map[string]string{"LANG": "en_US.UTF-8", "LC_MESSAGES": "ko_KR.UTF-8"}, true},
		{map[string]string{"LC_ALL": "en_US.UTF-8", "LC_MESSAGES": "ko_KR.UTF-8"}, false},
		{map[string]string{"LANG": "en_US.UTF-8", "LANGUAGE": "ko:en"}, true},
		{map[string]string{"LANG": "C", "LANGUAGE": "ko:en"}, false},
		{map[string]string{"LANG": "kok_IN"}, false},
		{map[string]string{}, false},
	}
	for _, c := range cases {
		if got := koreanLocale(func(name string) string { return c.env[name] }); got != c.want {
			t.Errorf("%v: got %v", c.env, got)
		}
	}
	for tag, want := range map[string]bool{"ko": true, "ko-KR": true, "ko-Kore-KR": true, "KO_kr": true, "kok": false, "en-KR": false, "": false} {
		if isKorean(tag) != want {
			t.Errorf("isKorean(%q) != %v", tag, want)
		}
	}
}
