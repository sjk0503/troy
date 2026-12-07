package tray

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
)

// The icon on a Linux desktop: a StatusNotifierItem
// (https://www.freedesktop.org/wiki/Specifications/StatusNotifierItem/) with its menu exported
// as com.canonical.dbusmenu, the pair KDE Plasma, Xfce, Cinnamon, MATE, LXQt, Budgie, waybar
// and GNOME's AppIndicator extension show. The item is an object on the session bus; the tray
// (the "watcher") is told its name, reads its properties and menu, and calls it back when the
// person clicks. Plain GNOME has no watcher, and then there is no icon (ErrUnavailable).

const (
	itemPath    = objectPath("/StatusNotifierItem")
	menuPath    = objectPath("/MenuBar")
	busName     = "org.freedesktop.DBus"
	busPath     = objectPath("/org/freedesktop/DBus")
	watcherName = "org.kde.StatusNotifierWatcher"
	watcherPath = objectPath("/StatusNotifierWatcher")

	itemInterface           = "org.kde.StatusNotifierItem"
	menuInterface           = "com.canonical.dbusmenu"
	propertiesInterface     = "org.freedesktop.DBus.Properties"
	introspectableInterface = "org.freedesktop.DBus.Introspectable"
	peerInterface           = "org.freedesktop.DBus.Peer"
)

// The sizes the icon is drawn at for the tray to choose from.
var pixmapSizes = []int{16, 22, 24, 32, 48, 64}

// Menu items without an ID of their own (separators, labels) get one from here up.
const syntheticMenuID = 1 << 30

// statusItem is the object on the bus.
type statusItem struct {
	bus  *busConn
	tray *Tray
	// The name the item is registered under.
	name string
	// The icon in every size, as the property IconPixmap holds it.
	pixmaps []any

	lock     sync.Mutex
	state    State
	revision uint32
	seen     uint64
	// The watcher has a new owner: register again.
	reregister chan struct{}
}

// runStatusItem shows the icon on the session bus until ctx is done or the tray quits.
func runStatusItem(ctx context.Context, t *Tray, getenv func(string) string) error {
	bus, err := dialSessionBus(getenv)
	if err != nil {
		return fmt.Errorf("%w (%v)", ErrUnavailable, err)
	}
	defer bus.close()

	item := &statusItem{bus: bus, tray: t, pixmaps: iconPixmaps(), reregister: make(chan struct{}, 1), revision: 1}
	item.state, item.seen = t.current()
	bus.setHandler(item.handle)

	owned, err := bus.call(busName, busPath, busName, "NameHasOwner", "s", watcherName)
	if err != nil {
		return fmt.Errorf("%w (%v)", ErrUnavailable, err)
	}
	if has, _ := owned.body[0].(bool); !has {
		return ErrUnavailable
	}

	// The conventional name, so a tray that looks at names knows what it is; the unique name
	// when it cannot be had.
	item.name = bus.name
	wanted := fmt.Sprintf("org.kde.StatusNotifierItem-%d-1", os.Getpid())
	const doNotQueue = 4
	if reply, err := bus.call(busName, busPath, busName, "RequestName", "su", wanted, uint32(doNotQueue)); err == nil {
		if code, _ := reply.body[0].(uint32); code == 1 {
			item.name = wanted
		}
	}
	// A tray that restarts (a panel that crashed, a desktop shell reloaded) forgets its items.
	// Its watcher gets a new owner then, and the item registers again.
	rule := "type='signal',sender='" + busName + "',path='" + string(busPath) + "',interface='" + busName +
		"',member='NameOwnerChanged',arg0='" + watcherName + "'"
	if _, err := bus.call(busName, busPath, busName, "AddMatch", "s", rule); err != nil {
		return fmt.Errorf("%w (%v)", ErrUnavailable, err)
	}
	if err := item.register(); err != nil {
		return fmt.Errorf("%w (%v)", ErrUnavailable, err)
	}
	t.shown()

	changed := make(chan struct{}, 1)
	t.setWake(func() {
		select {
		case changed <- struct{}{}:
		default:
		}
	})
	defer t.setWake(nil)
	item.refresh()

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-t.quit:
			return nil
		case <-bus.done:
			return bus.closedError()
		case <-changed:
			item.refresh()
		case <-item.reregister:
			_ = item.register()
		}
	}
}

// register tells the watcher about the item.
func (s *statusItem) register() error {
	_, err := s.bus.call(watcherName, watcherPath, watcherName, "RegisterStatusNotifierItem", "s", s.name)
	return err
}

// refresh takes the tray's state and tells the tray what changed.
func (s *statusItem) refresh() {
	state, revision := s.tray.current()
	s.lock.Lock()
	if revision == s.seen {
		s.lock.Unlock()
		return
	}
	old := s.state
	s.state, s.seen = state, revision
	menuChanged := !sameMenu(old.Menu, state.Menu)
	if menuChanged {
		s.revision++
	}
	layout := s.revision
	s.lock.Unlock()

	if old.Tooltip != state.Tooltip {
		_ = s.bus.emit(itemPath, itemInterface, "NewToolTip", "")
	}
	if old.Badge != state.Badge {
		_ = s.bus.emit(itemPath, itemInterface, "XAyatanaNewLabel", "ss", state.Badge, "")
	}
	if menuChanged {
		_ = s.bus.emit(menuPath, menuInterface, "LayoutUpdated", "ui", layout, int32(0))
	}
}

func sameMenu(a, b []Item) bool {
	if len(a) != len(b) {
		return false
	}
	for index := range a {
		if a[index] != b[index] {
			return false
		}
	}
	return true
}

// handle answers what the bus sends: calls of the tray, and the signal that its watcher has a
// new owner. It runs on the connection's reading goroutine, so it answers and never asks.
func (s *statusItem) handle(m *message) {
	if m.kind == typeSignal {
		if m.member == "NameOwnerChanged" && len(m.body) == 3 && m.body[0] == watcherName && m.body[2] != "" {
			select {
			case s.reregister <- struct{}{}:
			default:
			}
		}
		return
	}
	if err := s.answer(m); err != nil {
		var refused *busError
		if errors.As(err, &refused) {
			_ = s.bus.replyError(m, refused.name, refused.text)
		} else {
			_ = s.bus.replyError(m, "org.freedesktop.DBus.Error.InvalidArgs", err.Error())
		}
	}
}

var (
	errUnknownMethod   = &busError{name: "org.freedesktop.DBus.Error.UnknownMethod", text: "No such method."}
	errUnknownProperty = &busError{name: "org.freedesktop.DBus.Error.UnknownProperty", text: "No such property."}
	errUnknownObject   = &busError{name: "org.freedesktop.DBus.Error.UnknownObject", text: "No such object."}
	errBadArguments    = errors.New("unexpected arguments")
)

func (s *statusItem) answer(m *message) error {
	switch m.iface {
	case peerInterface:
		switch m.member {
		case "Ping":
			return s.bus.reply(m, "")
		case "GetMachineId":
			id, err := os.ReadFile("/etc/machine-id")
			if err != nil {
				return errUnknownMethod
			}
			return s.bus.reply(m, "s", strings.TrimSpace(string(id)))
		}
		return errUnknownMethod
	case introspectableInterface:
		if m.member != "Introspect" {
			return errUnknownMethod
		}
		return s.bus.reply(m, "s", introspection(m.path))
	case propertiesInterface:
		return s.answerProperties(m)
	}
	switch m.path {
	case itemPath:
		if m.iface != "" && m.iface != itemInterface {
			return errUnknownMethod
		}
		switch m.member {
		case "Activate":
			// With ItemIsMenu false the tray asks before it shows the menu; when nobody takes
			// the click, the menu is all there is.
			s.tray.activated()
			return s.bus.reply(m, "")
		case "SecondaryActivate", "ContextMenu", "Scroll", "ProvideXdgActivationToken":
			return s.bus.reply(m, "")
		}
		return errUnknownMethod
	case menuPath:
		if m.iface != "" && m.iface != menuInterface {
			return errUnknownMethod
		}
		return s.answerMenu(m)
	}
	return errUnknownObject
}

func (s *statusItem) answerProperties(m *message) error {
	var properties []dictEntry
	switch m.path {
	case itemPath:
		properties = s.itemProperties()
	case menuPath:
		properties = s.menuProperties()
	default:
		return errUnknownObject
	}
	switch m.member {
	case "GetAll":
		return s.bus.reply(m, "a{sv}", properties)
	case "Get":
		if len(m.body) != 2 {
			return errBadArguments
		}
		name, _ := m.body[1].(string)
		for _, property := range properties {
			if property.key == name {
				return s.bus.reply(m, "v", property.value)
			}
		}
		return errUnknownProperty
	case "Set":
		return &busError{name: "org.freedesktop.DBus.Error.PropertyReadOnly", text: "The properties are read-only."}
	}
	return errUnknownMethod
}

func (s *statusItem) itemProperties() []dictEntry {
	s.lock.Lock()
	state := s.state
	s.lock.Unlock()
	none := []any{}
	text := func(value string) variant { return variant{sig: "s", value: value} }
	return []dictEntry{
		{"Category", text("ApplicationStatus")},
		{"Id", text("troy")},
		{"Title", text("Troy")},
		{"Status", text("Active")},
		{"WindowId", variant{sig: "i", value: int32(0)}},
		{"IconName", text("")},
		{"IconThemePath", text("")},
		{"IconPixmap", variant{sig: "a(iiay)", value: s.pixmaps}},
		{"OverlayIconName", text("")},
		{"OverlayIconPixmap", variant{sig: "a(iiay)", value: none}},
		{"AttentionIconName", text("")},
		{"AttentionIconPixmap", variant{sig: "a(iiay)", value: none}},
		{"AttentionMovieName", text("")},
		{"ToolTip", variant{sig: "(sa(iiay)ss)", value: []any{"", none, "Troy", state.Tooltip}}},
		// With a handler for clicks on the icon the tray asks it first (Activate); without
		// one it shows the menu at once.
		{"ItemIsMenu", variant{sig: "b", value: s.tray.options.Activated == nil}},
		{"Menu", variant{sig: "o", value: menuPath}},
		// Shown next to the icon by the trays of Ubuntu and GNOME's AppIndicator extension.
		{"XAyatanaLabel", text(state.Badge)},
		{"XAyatanaLabelGuide", text("")},
	}
}

func (s *statusItem) menuProperties() []dictEntry {
	return []dictEntry{
		{"Version", variant{sig: "u", value: uint32(3)}},
		{"TextDirection", variant{sig: "s", value: "ltr"}},
		{"Status", variant{sig: "s", value: "normal"}},
		{"IconThemePath", variant{sig: "as", value: []string{}}},
	}
}

// menuEntry is an item of the menu as dbusmenu numbers it.
type menuEntry struct {
	id   int32
	item Item
}

// menuEntries numbers the items: an item that can be chosen keeps its own ID, so a click on
// a menu that changed in the meantime still means the item the person saw; the others are
// numbered from syntheticMenuID up.
func menuEntries(menu []Item) []menuEntry {
	entries := make([]menuEntry, 0, len(menu))
	used := map[int32]bool{0: true}
	for index, item := range menu {
		id := int32(syntheticMenuID + index)
		if item.ID > 0 && item.ID < syntheticMenuID && !item.Separator && !used[int32(item.ID)] {
			id = int32(item.ID)
		}
		used[id] = true
		entries = append(entries, menuEntry{id: id, item: item})
	}
	return entries
}

// entryProperties are an item's properties as dbusmenu has them. A default is left out.
func entryProperties(item Item) []dictEntry {
	if item.Separator {
		return []dictEntry{{"type", variant{sig: "s", value: "separator"}}}
	}
	// An underscore marks the access key; a single one is written twice.
	properties := []dictEntry{{"label", variant{sig: "s", value: strings.ReplaceAll(item.Title, "_", "__")}}}
	if item.Disabled {
		properties = append(properties, dictEntry{"enabled", variant{sig: "b", value: false}})
	}
	if item.Checkable {
		state := int32(0)
		if item.Checked {
			state = 1
		}
		properties = append(properties,
			dictEntry{"toggle-type", variant{sig: "s", value: "checkmark"}},
			dictEntry{"toggle-state", variant{sig: "i", value: state}})
	}
	return properties
}

func (s *statusItem) answerMenu(m *message) error {
	s.lock.Lock()
	entries := menuEntries(s.state.Menu)
	revision := s.revision
	s.lock.Unlock()
	find := func(id int32) (Item, bool) {
		for _, entry := range entries {
			if entry.id == id {
				return entry.item, true
			}
		}
		return Item{}, false
	}
	layoutOf := func(id int32, item Item) []any {
		properties := entryProperties(item)
		return []any{id, properties, []any{}}
	}

	switch m.member {
	case "GetLayout":
		if len(m.body) != 3 {
			return errBadArguments
		}
		parent, _ := m.body[0].(int32)
		depth, _ := m.body[1].(int32)
		if parent != 0 {
			item, ok := find(parent)
			if !ok {
				return &busError{name: "org.freedesktop.DBus.Error.InvalidArgs", text: "No such menu item."}
			}
			return s.bus.reply(m, "u(ia{sv}av)", revision, layoutOf(parent, item))
		}
		children := []any{}
		if depth != 0 {
			for _, entry := range entries {
				children = append(children, variant{sig: "(ia{sv}av)", value: layoutOf(entry.id, entry.item)})
			}
		}
		root := []any{int32(0), []dictEntry{{"children-display", variant{sig: "s", value: "submenu"}}}, children}
		return s.bus.reply(m, "u(ia{sv}av)", revision, root)
	case "GetGroupProperties":
		if len(m.body) != 2 {
			return errBadArguments
		}
		ids, _ := m.body[0].([]any)
		var out []any
		if len(ids) == 0 {
			for _, entry := range entries {
				out = append(out, []any{entry.id, entryProperties(entry.item)})
			}
		}
		for _, raw := range ids {
			id, _ := raw.(int32)
			if item, ok := find(id); ok {
				out = append(out, []any{id, entryProperties(item)})
			}
		}
		if out == nil {
			out = []any{}
		}
		return s.bus.reply(m, "a(ia{sv})", out)
	case "GetProperty":
		if len(m.body) != 2 {
			return errBadArguments
		}
		id, _ := m.body[0].(int32)
		name, _ := m.body[1].(string)
		item, ok := find(id)
		if !ok {
			return &busError{name: "org.freedesktop.DBus.Error.InvalidArgs", text: "No such menu item."}
		}
		for _, property := range entryProperties(item) {
			if property.key == name {
				return s.bus.reply(m, "v", property.value)
			}
		}
		return errUnknownProperty
	case "Event":
		if len(m.body) != 4 {
			return errBadArguments
		}
		id, _ := m.body[0].(int32)
		event, _ := m.body[1].(string)
		if event == "clicked" {
			s.choose(entries, id)
		}
		return s.bus.reply(m, "")
	case "EventGroup":
		if len(m.body) != 1 {
			return errBadArguments
		}
		events, _ := m.body[0].([]any)
		unknown := []any{}
		for _, raw := range events {
			fields, _ := raw.([]any)
			if len(fields) != 4 {
				continue
			}
			id, _ := fields[0].(int32)
			event, _ := fields[1].(string)
			if _, ok := find(id); !ok {
				unknown = append(unknown, id)
				continue
			}
			if event == "clicked" {
				s.choose(entries, id)
			}
		}
		return s.bus.reply(m, "ai", unknown)
	case "AboutToShow":
		return s.bus.reply(m, "b", false)
	case "AboutToShowGroup":
		return s.bus.reply(m, "aiai", []any{}, []any{})
	}
	return errUnknownMethod
}

// choose passes the click on the menu entry id to the tray, when it is an item that can be chosen.
func (s *statusItem) choose(entries []menuEntry, id int32) {
	for _, entry := range entries {
		if entry.id == id {
			if entry.item.ID > 0 && !entry.item.Disabled && !entry.item.Separator {
				s.tray.clicked(entry.item.ID)
			}
			return
		}
	}
}

// iconPixmaps is the icon in every size of pixmapSizes, as IconPixmap has it: width, height,
// and the pixels as ARGB32 in network byte order (alpha first), row by row.
func iconPixmaps() []any {
	var pixmaps []any
	for _, size := range pixmapSizes {
		picture := drawIcon(size, styleApp)
		data := make([]byte, 0, size*size*4)
		for y := 0; y < size; y++ {
			for x := 0; x < size; x++ {
				c := picture.NRGBAAt(x, y)
				data = append(data, c.A, c.R, c.G, c.B)
			}
		}
		pixmaps = append(pixmaps, []any{int32(size), int32(size), data})
	}
	return pixmaps
}

// introspection describes the objects, for trays and tools that ask.
func introspection(path objectPath) string {
	const head = `<!DOCTYPE node PUBLIC "-//freedesktop//DTD D-BUS Object Introspection 1.0//EN" "http://www.freedesktop.org/standards/dbus/1.0/introspect.dtd">` + "\n"
	const common = `<interface name="org.freedesktop.DBus.Introspectable"><method name="Introspect"><arg name="xml" type="s" direction="out"/></method></interface>
<interface name="org.freedesktop.DBus.Peer"><method name="Ping"/><method name="GetMachineId"><arg name="id" type="s" direction="out"/></method></interface>
<interface name="org.freedesktop.DBus.Properties"><method name="Get"><arg name="interface" type="s" direction="in"/><arg name="name" type="s" direction="in"/><arg name="value" type="v" direction="out"/></method><method name="GetAll"><arg name="interface" type="s" direction="in"/><arg name="properties" type="a{sv}" direction="out"/></method><method name="Set"><arg name="interface" type="s" direction="in"/><arg name="name" type="s" direction="in"/><arg name="value" type="v" direction="in"/></method></interface>
`
	switch path {
	case itemPath:
		return head + `<node>` + "\n" + common + `<interface name="org.kde.StatusNotifierItem">
<property name="Category" type="s" access="read"/><property name="Id" type="s" access="read"/><property name="Title" type="s" access="read"/><property name="Status" type="s" access="read"/><property name="WindowId" type="i" access="read"/>
<property name="IconName" type="s" access="read"/><property name="IconThemePath" type="s" access="read"/><property name="IconPixmap" type="a(iiay)" access="read"/>
<property name="OverlayIconName" type="s" access="read"/><property name="OverlayIconPixmap" type="a(iiay)" access="read"/><property name="AttentionIconName" type="s" access="read"/><property name="AttentionIconPixmap" type="a(iiay)" access="read"/><property name="AttentionMovieName" type="s" access="read"/>
<property name="ToolTip" type="(sa(iiay)ss)" access="read"/><property name="ItemIsMenu" type="b" access="read"/><property name="Menu" type="o" access="read"/>
<property name="XAyatanaLabel" type="s" access="read"/><property name="XAyatanaLabelGuide" type="s" access="read"/>
<method name="Activate"><arg name="x" type="i" direction="in"/><arg name="y" type="i" direction="in"/></method>
<method name="SecondaryActivate"><arg name="x" type="i" direction="in"/><arg name="y" type="i" direction="in"/></method>
<method name="ContextMenu"><arg name="x" type="i" direction="in"/><arg name="y" type="i" direction="in"/></method>
<method name="Scroll"><arg name="delta" type="i" direction="in"/><arg name="orientation" type="s" direction="in"/></method>
<signal name="NewTitle"/><signal name="NewIcon"/><signal name="NewAttentionIcon"/><signal name="NewOverlayIcon"/><signal name="NewToolTip"/><signal name="NewStatus"><arg name="status" type="s"/></signal>
<signal name="XAyatanaNewLabel"><arg name="label" type="s"/><arg name="guide" type="s"/></signal>
</interface>
</node>
`
	case menuPath:
		return head + `<node>` + "\n" + common + `<interface name="com.canonical.dbusmenu">
<property name="Version" type="u" access="read"/><property name="TextDirection" type="s" access="read"/><property name="Status" type="s" access="read"/><property name="IconThemePath" type="as" access="read"/>
<method name="GetLayout"><arg name="parentId" type="i" direction="in"/><arg name="recursionDepth" type="i" direction="in"/><arg name="propertyNames" type="as" direction="in"/><arg name="revision" type="u" direction="out"/><arg name="layout" type="(ia{sv}av)" direction="out"/></method>
<method name="GetGroupProperties"><arg name="ids" type="ai" direction="in"/><arg name="propertyNames" type="as" direction="in"/><arg name="properties" type="a(ia{sv})" direction="out"/></method>
<method name="GetProperty"><arg name="id" type="i" direction="in"/><arg name="name" type="s" direction="in"/><arg name="value" type="v" direction="out"/></method>
<method name="Event"><arg name="id" type="i" direction="in"/><arg name="eventId" type="s" direction="in"/><arg name="data" type="v" direction="in"/><arg name="timestamp" type="u" direction="in"/></method>
<method name="EventGroup"><arg name="events" type="a(isvu)" direction="in"/><arg name="idErrors" type="ai" direction="out"/></method>
<method name="AboutToShow"><arg name="id" type="i" direction="in"/><arg name="needUpdate" type="b" direction="out"/></method>
<method name="AboutToShowGroup"><arg name="ids" type="ai" direction="in"/><arg name="updatesNeeded" type="ai" direction="out"/><arg name="idErrors" type="ai" direction="out"/></method>
<signal name="ItemsPropertiesUpdated"><arg name="updatedProps" type="a(ia{sv})"/><arg name="removedProps" type="a(ias)"/></signal>
<signal name="LayoutUpdated"><arg name="revision" type="u"/><arg name="parent" type="i"/></signal>
<signal name="ItemActivationRequested"><arg name="id" type="i"/><arg name="timestamp" type="u"/></signal>
</interface>
</node>
`
	}
	return head + `<node>` + "\n" + common + `<node name="StatusNotifierItem"/><node name="MenuBar"/>
</node>
`
}
