package tray

import (
	"bufio"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// These tests run the item on a real bus: a private dbus-daemon started for the test, with the
// test playing the tray's watcher. They are skipped where dbus-daemon is not installed.

func privateBus(t *testing.T) func(string) string {
	t.Helper()
	daemon, err := exec.LookPath("dbus-daemon")
	if err != nil {
		t.Skip("dbus-daemon is not installed")
	}
	socket := filepath.Join(t.TempDir(), "bus")
	command := exec.Command(daemon, "--session", "--nofork", "--print-address=1", "--address=unix:path="+socket)
	output, err := command.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := command.Start(); err != nil {
		t.Skipf("dbus-daemon does not start here: %v", err)
	}
	t.Cleanup(func() {
		command.Process.Kill()
		command.Wait()
	})
	line, err := bufio.NewReader(output).ReadString('\n')
	if err != nil {
		t.Fatalf("dbus-daemon printed no address: %v", err)
	}
	address := strings.TrimSpace(line)
	return func(name string) string {
		if name == "DBUS_SESSION_BUS_ADDRESS" {
			return address
		}
		return ""
	}
}

// fakeWatcher plays org.kde.StatusNotifierWatcher.
type fakeWatcher struct {
	bus        *busConn
	registered chan string
	signals    chan *message
}

func startWatcher(t *testing.T, env func(string) string) *fakeWatcher {
	t.Helper()
	bus, err := dialSessionBus(env)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(bus.close)
	w := &fakeWatcher{bus: bus, registered: make(chan string, 8), signals: make(chan *message, 64)}
	bus.setHandler(func(m *message) {
		switch {
		case m.kind == typeMethodCall && m.member == "RegisterStatusNotifierItem":
			name, _ := firstString(m)
			w.registered <- name
			bus.reply(m, "")
		case m.kind == typeMethodCall:
			bus.replyError(m, "org.freedesktop.DBus.Error.UnknownMethod", "no")
		case m.kind == typeSignal:
			select {
			case w.signals <- m:
			default:
			}
		}
	})
	reply, err := bus.call(busName, busPath, busName, "RequestName", "su", watcherName, uint32(4))
	if err != nil || reply.body[0] != uint32(1) {
		t.Fatalf("cannot own the watcher's name: %v %v", reply, err)
	}
	for _, rule := range []string{"type='signal',path='/MenuBar'", "type='signal',path='/StatusNotifierItem'"} {
		if _, err := bus.call(busName, busPath, busName, "AddMatch", "s", rule); err != nil {
			t.Fatal(err)
		}
	}
	return w
}

func (w *fakeWatcher) nextRegistration(t *testing.T) string {
	t.Helper()
	select {
	case name := <-w.registered:
		return name
	case <-time.After(5 * time.Second):
		t.Fatal("the item did not register")
		return ""
	}
}

// awaitSignals waits until every one of members has arrived, in any order, and returns them by name.
func (w *fakeWatcher) awaitSignals(t *testing.T, members ...string) map[string]*message {
	t.Helper()
	got := map[string]*message{}
	deadline := time.After(5 * time.Second)
	for len(got) < len(members) {
		select {
		case m := <-w.signals:
			for _, member := range members {
				if m.member == member {
					got[member] = m
				}
			}
		case <-deadline:
			t.Fatalf("signals %v did not all arrive; got %v", members, got)
		}
	}
	return got
}

func property(t *testing.T, properties []any, name string) any {
	t.Helper()
	for _, raw := range properties {
		entry := raw.(dictEntry)
		if entry.key == name {
			return entry.value.(variant).value
		}
	}
	t.Fatalf("no property %s", name)
	return nil
}

// menuLabels is each child of a layout as "label", "-" for a separator, with "(off)" for a
// disabled item and "[x]"/"[ ]" for a toggle, and its dbusmenu id.
func menuLabels(t *testing.T, layout []any) ([]string, []int32) {
	t.Helper()
	var labels []string
	var ids []int32
	for _, raw := range layout[2].([]any) {
		child := raw.(variant).value.([]any)
		ids = append(ids, child[0].(int32))
		text := ""
		properties := map[string]any{}
		for _, entry := range child[1].([]any) {
			properties[entry.(dictEntry).key.(string)] = entry.(dictEntry).value.(variant).value
		}
		if properties["type"] == "separator" {
			text = "-"
		} else {
			text = properties["label"].(string)
		}
		if properties["enabled"] == false {
			text += " (off)"
		}
		if properties["toggle-type"] == "checkmark" {
			if properties["toggle-state"] == int32(1) {
				text = "[x] " + text
			} else {
				text = "[ ] " + text
			}
		}
		labels = append(labels, text)
	}
	return labels, ids
}

func TestStatusItemOnARealBus(t *testing.T) {
	env := privateBus(t)
	watcher := startWatcher(t, env)

	clicked := make(chan int, 8)
	shown := make(chan struct{}, 2)
	tray := New(Options{
		Shown: func() { shown <- struct{}{} },
		State: State{
			Menu: []Item{
				{ID: 1, Title: "Open Troy", Default: true},
				{Separator: true},
				{Title: "2 in progress", Disabled: true},
				{ID: 1042, Title: "#42 Fix the_sync"},
				{Separator: true},
				{ID: 2, Title: "Open at login", Checkable: true, Checked: true},
				{ID: 3, Title: "Quit Troy"},
			},
			Badge:   "2",
			Tooltip: "Troy: 2 in progress",
		},
		Clicked: func(id int) { clicked <- id },
	})
	tray.getenv = env
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- tray.Run(ctx) }()
	defer func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("Run returned %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Error("Run did not return after the context ended")
		}
	}()

	name := watcher.nextRegistration(t)
	if !strings.HasPrefix(name, "org.kde.StatusNotifierItem-") {
		t.Errorf("registered as %q, want the conventional name", name)
	}
	select {
	case <-shown:
	case <-time.After(5 * time.Second):
		t.Error("Shown was not called once the item was registered")
	}

	reply, err := watcher.bus.call(name, itemPath, propertiesInterface, "GetAll", "s", itemInterface)
	if err != nil {
		t.Fatal(err)
	}
	properties := reply.body[0].([]any)
	if property(t, properties, "Title") != "Troy" || property(t, properties, "Status") != "Active" ||
		property(t, properties, "Menu") != menuPath || property(t, properties, "ItemIsMenu") != true ||
		property(t, properties, "XAyatanaLabel") != "2" {
		t.Errorf("properties: %v", properties)
	}
	tooltip := property(t, properties, "ToolTip").([]any)
	if tooltip[2] != "Troy" || tooltip[3] != "Troy: 2 in progress" {
		t.Errorf("tooltip %v", tooltip)
	}
	pixmaps := property(t, properties, "IconPixmap").([]any)
	if len(pixmaps) != len(pixmapSizes) {
		t.Fatalf("%d pixmaps", len(pixmaps))
	}
	for index, raw := range pixmaps {
		pixmap := raw.([]any)
		size := int32(pixmapSizes[index])
		if pixmap[0] != size || pixmap[1] != size || len(pixmap[2].([]byte)) != int(size*size*4) {
			t.Errorf("pixmap %d: %v x %v, %d bytes", index, pixmap[0], pixmap[1], len(pixmap[2].([]byte)))
		}
	}

	reply, err = watcher.bus.call(name, menuPath, menuInterface, "GetLayout", "iias", int32(0), int32(-1), []string{})
	if err != nil {
		t.Fatal(err)
	}
	revision := reply.body[0].(uint32)
	labels, ids := menuLabels(t, reply.body[1].([]any))
	want := []string{"Open Troy", "-", "2 in progress (off)", "#42 Fix the__sync", "-", "[x] Open at login", "Quit Troy"}
	if !reflect.DeepEqual(labels, want) {
		t.Fatalf("menu %q, want %q", labels, want)
	}
	if ids[3] != 1042 {
		t.Errorf("the record's item is numbered %d, want its own ID 1042", ids[3])
	}

	// Another implementation of D-Bus reads the same answers: GLib's, through gdbus.
	if gdbus, err := exec.LookPath("gdbus"); err == nil {
		address := env("DBUS_SESSION_BUS_ADDRESS")
		output, err := exec.Command(gdbus, "call", "--address", address, "--dest", name, "--object-path", string(menuPath),
			"--method", "com.canonical.dbusmenu.GetLayout", "0", "int32 -1", "@as []").CombinedOutput()
		if err != nil || !strings.Contains(string(output), "'#42 Fix the__sync'") || !strings.Contains(string(output), "'toggle-state': <1>") {
			t.Errorf("gdbus GetLayout: %v\n%s", err, output)
		}
		output, err = exec.Command(gdbus, "call", "--address", address, "--dest", name, "--object-path", string(itemPath),
			"--method", "org.freedesktop.DBus.Properties.Get", itemInterface, "ToolTip").CombinedOutput()
		if err != nil || !strings.Contains(string(output), "'Troy: 2 in progress'") {
			t.Errorf("gdbus Get ToolTip: %v\n%s", err, output)
		}
		output, err = exec.Command(gdbus, "introspect", "--address", address, "--dest", name, "--object-path", string(menuPath)).CombinedOutput()
		if err != nil || !strings.Contains(string(output), "GetGroupProperties") {
			t.Errorf("gdbus introspect: %v\n%s", err, output)
		}
	}

	// A click on an item reaches Clicked with the item's ID; one on a label does not.
	for _, id := range []int32{ids[2], 1042} {
		if _, err := watcher.bus.call(name, menuPath, menuInterface, "Event", "isvu", id, "clicked", variant{sig: "s", value: ""}, uint32(0)); err != nil {
			t.Fatal(err)
		}
	}
	select {
	case id := <-clicked:
		if id != 1042 {
			t.Fatalf("clicked %d", id)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the click did not arrive")
	}
	select {
	case id := <-clicked:
		t.Fatalf("a second click arrived: %d", id)
	case <-time.After(100 * time.Millisecond):
	}

	// A new state is announced, and the menu reads the new one.
	tray.Set(State{Menu: []Item{{ID: 1, Title: "Open Troy"}, {Title: "Nothing in progress", Disabled: true}}, Tooltip: "Troy"})
	signals := watcher.awaitSignals(t, "LayoutUpdated", "XAyatanaNewLabel", "NewToolTip")
	if updated := signals["LayoutUpdated"]; updated.body[0].(uint32) <= revision {
		t.Errorf("revision went from %d to %v", revision, updated.body[0])
	}
	if label := signals["XAyatanaNewLabel"]; label.body[0] != "" {
		t.Errorf("label signal %v", label.body)
	}
	reply, err = watcher.bus.call(name, menuPath, menuInterface, "GetLayout", "iias", int32(0), int32(-1), []string{"label"})
	if err != nil {
		t.Fatal(err)
	}
	if labels, _ := menuLabels(t, reply.body[1].([]any)); !reflect.DeepEqual(labels, []string{"Open Troy", "Nothing in progress (off)"}) {
		t.Fatalf("menu after Set: %q", labels)
	}

	// Introspection names the interfaces, for trays that look first.
	reply, err = watcher.bus.call(name, itemPath, introspectableInterface, "Introspect", "")
	if err != nil {
		t.Fatal(err)
	}
	if xml, _ := firstString(reply); !strings.Contains(xml, `<interface name="org.kde.StatusNotifierItem">`) {
		t.Errorf("introspection: %s", xml)
	}

	// A watcher that comes back (a panel restarted) gets the item again.
	if _, err := watcher.bus.call(busName, busPath, busName, "ReleaseName", "s", watcherName); err != nil {
		t.Fatal(err)
	}
	again := startWatcher(t, env)
	if second := again.nextRegistration(t); second != name {
		t.Errorf("registered again as %q, want %q", second, name)
	}
	select {
	case <-shown:
		t.Error("Shown was called a second time")
	case <-time.After(100 * time.Millisecond):
	}
}

func TestStatusItemWithoutWatcher(t *testing.T) {
	env := privateBus(t)
	tray := New(Options{Shown: func() { t.Error("Shown without an icon") }})
	tray.getenv = env
	done := make(chan error, 1)
	go func() { done <- tray.Run(context.Background()) }()
	select {
	case err := <-done:
		if !errors.Is(err, ErrUnavailable) {
			t.Fatalf("got %v, want ErrUnavailable", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not give up")
	}
}

func TestStatusItemWithoutBus(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "none")
	tray := New(Options{})
	tray.getenv = func(name string) string {
		if name == "DBUS_SESSION_BUS_ADDRESS" {
			return "unix:path=" + missing
		}
		return ""
	}
	if _, err := os.Stat(missing); err == nil {
		t.Fatal("the socket exists")
	}
	if err := runStatusItem(context.Background(), tray, tray.getenv); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("got %v, want ErrUnavailable", err)
	}
}
