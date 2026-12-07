//go:build darwin

package tray

import (
	"bytes"
	"context"
	"errors"
	"image/png"
	"runtime"
	"unsafe"
)

// AppKit runs on the main thread only. A goroutine that locks its thread in an init function
// is the main goroutine on the main thread, and stays there, so Run can be called from main.
// Every troy command pays for this lock, which costs nothing when nothing else wants the
// thread.
func init() { runtime.LockOSThread() }

var errNotMainThread = errors.New("tray: on macOS the icon must be run from the main goroutine")

// AppKit's values.
const (
	activationPolicyAccessory = 1  // NSApplicationActivationPolicyAccessory: no Dock icon
	imageOnly                 = 1  // NSImageOnly
	imageLeading              = 7  // NSImageLeading
	controlStateOn            = 1  // NSControlStateValueOn
	variableLength            = -1 // NSVariableStatusItemLength
	fontWeightRegular         = 0  // NSFontWeightRegular
	iconPoints                = 18 // the size of an icon in the menu bar
	// How long the event loop waits for an event before it looks at the state and the context
	// again: the most a new state or Quit waits.
	pollSeconds = 0.25
)

// launched is set once NSApplication has finished launching; it does that once a process.
var launched bool

// Tests only: called on the main thread in every turn of the event loop, after the state is shown.
var loopHook func(menuBarItem)

// run shows the icon as a status item in the menu bar and runs AppKit's events until the
// context ends or Quit is called. Run waits in nextEventMatchingMask for at most a quarter
// of a second at a time, and in between it picks up a new state and the items chosen.
func run(ctx context.Context, t *Tray) error {
	// NSThread is Foundation's: AppKit itself is loaded on the main thread only.
	if loadFoundation() != nil {
		return ErrUnavailable
	}
	if !sendBool(class("NSThread"), "isMainThread") {
		return errNotMainThread
	}
	if loadAppKit() != nil || !windowServerSession() {
		return ErrUnavailable
	}
	var app object
	var item menuBarItem
	withPool(func() {
		app = send(class("NSApplication"), "sharedApplication")
		send(app, "setActivationPolicy:", activationPolicyAccessory)
		if !launched {
			send(app, "finishLaunching")
			launched = true
		}
		item = newMenuBarItem()
	})
	if item.statusItem == 0 {
		return ErrUnavailable
	}
	defer withPool(item.remove)
	t.shown()

	var shown uint64
	var menu []Item
	first := true
	for !t.quitting() && ctx.Err() == nil {
		withPool(func() {
			if state, revision := t.current(); first || revision != shown {
				item.show(state)
				menu, shown, first = state.Menu, revision, false
			}
			if loopHook != nil {
				loopHook(item)
			}
			until := send(class("NSDate"), "dateWithTimeIntervalSinceNow:", pollSeconds)
			const anyEvent = ^uintptr(0)
			event := send(app, "nextEventMatchingMask:untilDate:inMode:dequeue:", anyEvent, until, nsString("kCFRunLoopDefaultMode"), true)
			if event != 0 {
				// A click on the icon opens the menu inside this call, which returns once the
				// menu has closed.
				send(app, "sendEvent:", event)
			}
			for _, id := range item.chosen() {
				if _, ok := chosenItem(menu, id); ok {
					t.clicked(id)
				}
			}
		})
	}
	return nil
}

// windowServerSession reports whether the process can reach the window server: it cannot when
// it runs over ssh, or from a launchd job outside the person's login session.
func windowServerSession() bool {
	copySession := dlsym(rtldDefault, "CGSessionCopyCurrentDictionary")
	release := dlsym(rtldDefault, "CFRelease")
	if copySession == 0 || release == 0 {
		return true
	}
	session, _ := cCall(copySession, nil, nil)
	if session == 0 {
		return false
	}
	cCall(release, []uintptr{session}, nil)
	return true
}

// menuBarItem is the icon in the menu bar and its menu.
type menuBarItem struct {
	statusItem object
	// The menu's items send their action, addObject:, to this NSMutableArray: choosing an
	// item adds the item to it, and the event loop reads their tags (the items' IDs) from it.
	// No Objective-C object calls into Go.
	chosenItems object
}

func newMenuBarItem() menuBarItem {
	bar := send(class("NSStatusBar"), "systemStatusBar")
	statusItem := send(send(bar, "statusItemWithLength:", float64(variableLength)), "retain")
	if statusItem == 0 {
		return menuBarItem{}
	}
	button := send(statusItem, "button")
	send(button, "setImage:", menuBarImage())
	send(button, "setImagePosition:", imageOnly)
	return menuBarItem{
		statusItem:  statusItem,
		chosenItems: send(send(class("NSMutableArray"), "alloc"), "init"),
	}
}

// show puts state on the icon: the badge beside it, the tooltip and the menu.
func (m menuBarItem) show(state State) {
	button := send(m.statusItem, "button")
	if state.Badge != "" {
		send(button, "setTitle:", nsString(" "+state.Badge))
		send(button, "setImagePosition:", imageLeading)
		size := sendFloat(class("NSFont"), "systemFontSize")
		send(button, "setFont:", send(class("NSFont"), "monospacedDigitSystemFontOfSize:weight:", size, float64(fontWeightRegular)))
	} else {
		send(button, "setTitle:", nsString(""))
		send(button, "setImagePosition:", imageOnly)
	}
	label := state.Tooltip
	if label == "" {
		label = "Troy"
	}
	send(button, "setToolTip:", nsString(label))
	send(button, "setAccessibilityLabel:", nsString(label))
	menu := buildMenu(state.Menu, m.chosenItems)
	send(m.statusItem, "setMenu:", menu)
	send(menu, "release")
}

// chosen is the IDs of the items chosen since it was last asked, in the order they were chosen.
func (m menuBarItem) chosen() []int {
	count := int(send(m.chosenItems, "count"))
	if count == 0 {
		return nil
	}
	ids := make([]int, 0, count)
	for index := range count {
		ids = append(ids, int(send(send(m.chosenItems, "objectAtIndex:", index), "tag")))
	}
	send(m.chosenItems, "removeAllObjects")
	return ids
}

func (m menuBarItem) remove() {
	send(send(class("NSStatusBar"), "systemStatusBar"), "removeStatusItem:", m.statusItem)
	send(m.statusItem, "release")
	send(m.chosenItems, "release")
}

// buildMenu makes an NSMenu of the items, retained. The items that can be chosen add
// themselves to target.
func buildMenu(items []Item, target object) object {
	menu := send(send(class("NSMenu"), "alloc"), "initWithTitle:", nsString("Troy"))
	send(menu, "setAutoenablesItems:", false)
	for _, item := range items {
		if item.Separator {
			send(menu, "addItem:", send(class("NSMenuItem"), "separatorItem"))
			continue
		}
		var action uintptr
		if item.ID > 0 {
			action = selector("addObject:")
		}
		entry := send(send(class("NSMenuItem"), "alloc"), "initWithTitle:action:keyEquivalent:", nsString(item.Title), action, nsString(""))
		if item.ID > 0 {
			send(entry, "setTarget:", target)
			send(entry, "setTag:", item.ID)
		}
		send(entry, "setEnabled:", item.ID > 0 && !item.Disabled)
		if item.Checkable && item.Checked {
			send(entry, "setState:", controlStateOn)
		}
		send(menu, "addItem:", entry)
		send(entry, "release")
	}
	return menu
}

// symbolNames are the SF Symbols the icon is drawn with, best first; Troy 0.2 used the same.
var symbolNames = []string{
	"point.3.connected.trianglepath.dotted",
	"point.3.filled.connected.trianglepath.dotted",
	"circle.hexagongrid",
	"network",
}

// menuBarImage is the icon, autoreleased: an SF Symbol, or the glyph drawn here when the
// system has none of them. A template image, which the menu bar colours to match.
func menuBarImage() object {
	images := class("NSImage")
	if sendBool(images, "respondsToSelector:", selector("imageWithSystemSymbolName:accessibilityDescription:")) {
		for _, name := range symbolNames {
			image := send(images, "imageWithSystemSymbolName:accessibilityDescription:", nsString(name), nsString("Troy"))
			if image != 0 {
				send(image, "setTemplate:", true)
				return image
			}
		}
	}
	return drawnImage()
}

// drawnImage is the glyph drawn at twice the menu bar's size, for screens with two pixels to
// a point, as an autoreleased template NSImage.
func drawnImage() object {
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, drawIcon(2*iconPoints, styleTemplate)); err != nil {
		return 0
	}
	data := onHeap(append([]byte(nil), encoded.Bytes()...))
	bytesObject := send(class("NSData"), "dataWithBytes:length:", uintptr(unsafe.Pointer(&data[0])), len(data))
	runtime.KeepAlive(data)
	image := send(send(send(class("NSImage"), "alloc"), "initWithData:", bytesObject), "autorelease")
	send(image, "setSize:", float64(iconPoints), float64(iconPoints))
	send(image, "setTemplate:", true)
	return image
}
