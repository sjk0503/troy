//go:build windows

package tray

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The icon in the notification area of the taskbar: Shell_NotifyIconW with a hidden window
// that receives its messages. A left click opens the program (Options.Activated), a right
// click shows the menu (TrackPopupMenuEx). Everything runs on one locked thread, which owns
// the window and its message loop; Set and Quit post a message to it.

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	shell32  = windows.NewLazySystemDLL("shell32.dll")
	gdi32    = windows.NewLazySystemDLL("gdi32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")

	procRegisterClassExW              = user32.NewProc("RegisterClassExW")
	procUnregisterClassW              = user32.NewProc("UnregisterClassW")
	procCreateWindowExW               = user32.NewProc("CreateWindowExW")
	procDestroyWindow                 = user32.NewProc("DestroyWindow")
	procDefWindowProcW                = user32.NewProc("DefWindowProcW")
	procGetMessageW                   = user32.NewProc("GetMessageW")
	procTranslateMessage              = user32.NewProc("TranslateMessage")
	procDispatchMessageW              = user32.NewProc("DispatchMessageW")
	procPostMessageW                  = user32.NewProc("PostMessageW")
	procPostQuitMessage               = user32.NewProc("PostQuitMessage")
	procRegisterWindowMessageW        = user32.NewProc("RegisterWindowMessageW")
	procFindWindowW                   = user32.NewProc("FindWindowW")
	procCreatePopupMenu               = user32.NewProc("CreatePopupMenu")
	procAppendMenuW                   = user32.NewProc("AppendMenuW")
	procDestroyMenu                   = user32.NewProc("DestroyMenu")
	procSetMenuDefaultItem            = user32.NewProc("SetMenuDefaultItem")
	procTrackPopupMenuEx              = user32.NewProc("TrackPopupMenuEx")
	procSetForegroundWindow           = user32.NewProc("SetForegroundWindow")
	procGetCursorPos                  = user32.NewProc("GetCursorPos")
	procGetSystemMetrics              = user32.NewProc("GetSystemMetrics")
	procCreateIconIndirect            = user32.NewProc("CreateIconIndirect")
	procDestroyIcon                   = user32.NewProc("DestroyIcon")
	procSetProcessDpiAwarenessContext = user32.NewProc("SetProcessDpiAwarenessContext")
	procSetProcessDPIAware            = user32.NewProc("SetProcessDPIAware")
	procShellNotifyIconW              = shell32.NewProc("Shell_NotifyIconW")
	procCreateDIBSection              = gdi32.NewProc("CreateDIBSection")
	procCreateBitmap                  = gdi32.NewProc("CreateBitmap")
	procDeleteObject                  = gdi32.NewProc("DeleteObject")
	procGetModuleHandleW              = kernel32.NewProc("GetModuleHandleW")
	procGetUserDefaultUILanguage      = kernel32.NewProc("GetUserDefaultUILanguage")
)

const (
	wmNull        = 0x0000
	wmDestroy     = 0x0002
	wmClose       = 0x0010
	wmContextMenu = 0x007b
	wmUser        = 0x0400
	wmApp         = 0x8000
	ninSelect     = wmUser + 0
	ninKeySelect  = wmUser + 1

	// The icon's messages, and the one Set and Quit post.
	trayMessage = wmApp + 1
	wakeMessage = wmApp + 2

	nimAdd        = 0
	nimModify     = 1
	nimDelete     = 2
	nimSetVersion = 4
	nifMessage    = 0x01
	nifIcon       = 0x02
	nifTip        = 0x04
	nifShowTip    = 0x80
	iconVersion4  = 4

	mfString    = 0x0000
	mfGrayed    = 0x0001
	mfChecked   = 0x0008
	mfSeparator = 0x0800

	tpmRightButton = 0x0002
	tpmBottomAlign = 0x0020
	tpmNoNotify    = 0x0080
	tpmReturnCmd   = 0x0100

	smCxSmIcon = 49

	langKorean = 0x12
)

type wndClassEx struct {
	size       uint32
	style      uint32
	wndProc    uintptr
	clsExtra   int32
	wndExtra   int32
	instance   windows.Handle
	icon       windows.Handle
	cursor     windows.Handle
	background windows.Handle
	menuName   *uint16
	className  *uint16
	iconSm     windows.Handle
}

type point32 struct{ x, y int32 }

type winMsg struct {
	hwnd    windows.HWND
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      point32
	private uint32
}

// notifyIconData is NOTIFYICONDATAW.
type notifyIconData struct {
	size            uint32
	wnd             windows.HWND
	id              uint32
	flags           uint32
	callbackMessage uint32
	icon            windows.Handle
	tip             [128]uint16
	state           uint32
	stateMask       uint32
	info            [256]uint16
	version         uint32
	infoTitle       [64]uint16
	infoFlags       uint32
	guidItem        windows.GUID
	balloonIcon     windows.Handle
}

type bitmapInfoHeader struct {
	size          uint32
	width         int32
	height        int32
	planes        uint16
	bitCount      uint16
	compression   uint32
	sizeImage     uint32
	xPelsPerMeter int32
	yPelsPerMeter int32
	clrUsed       uint32
	clrImportant  uint32
}

type iconInfo struct {
	isIcon   int32
	xHotspot uint32
	yHotspot uint32
	mask     windows.Handle
	color    windows.Handle
}

// windowsTray is the icon while it runs. One per process.
type windowsTray struct {
	tray      *Tray
	hwnd      windows.HWND
	icon      windows.Handle
	instance  windows.Handle
	className *uint16
	// The taskbar says it started again (Explorer restarted): the icon is added again.
	taskbarCreated uint32
	shown          State
	added          bool
}

var (
	activeLock     sync.Mutex
	active         *windowsTray
	windowProcOnce sync.Once
	windowProc     uintptr
)

func run(ctx context.Context, t *Tray) error {
	// The window, its messages and the menu belong to this thread.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	taskbar, _ := windows.UTF16PtrFromString("Shell_TrayWnd")
	if found, _, _ := procFindWindowW.Call(uintptr(unsafe.Pointer(taskbar)), 0); found == 0 {
		return ErrUnavailable
	}
	// Sharp text in the menu, and an icon drawn for the screen's size rather than stretched.
	if procSetProcessDpiAwarenessContext.Find() == nil {
		const perMonitorAwareV2 = ^uintptr(3) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 is -4
		procSetProcessDpiAwarenessContext.Call(perMonitorAwareV2)
	} else if procSetProcessDPIAware.Find() == nil {
		procSetProcessDPIAware.Call()
	}

	w := &windowsTray{tray: t}
	activeLock.Lock()
	if active != nil {
		activeLock.Unlock()
		return errors.New("tray: an icon is already running in this process")
	}
	active = w
	activeLock.Unlock()
	defer func() {
		activeLock.Lock()
		active = nil
		activeLock.Unlock()
	}()

	if err := w.create(); err != nil {
		return fmt.Errorf("%w (%v)", ErrUnavailable, err)
	}
	defer w.destroy()

	w.shown, _ = t.current()
	// Explorer may still be starting (a program started at sign-in): it is asked a few times.
	for attempt := 0; ; attempt++ {
		if w.add() {
			break
		}
		if attempt == 4 {
			return ErrUnavailable
		}
		time.Sleep(time.Second)
	}
	t.shown()

	t.setWake(func() { procPostMessageW.Call(uintptr(w.hwnd), wakeMessage, 0, 0) })
	defer t.setWake(nil)
	stop := context.AfterFunc(ctx, t.Quit)
	defer stop()
	if t.quitting() {
		procDestroyWindow.Call(uintptr(w.hwnd))
	}

	var message winMsg
	for {
		got, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&message)), 0, 0, 0)
		if int32(got) <= 0 {
			// 0 is WM_QUIT, posted when the window was destroyed; -1 an error.
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&message)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&message)))
	}
	return nil
}

// create registers the window class and makes the hidden window that receives the icon's
// messages. It is a top-level window, never shown, because a message-only window does not
// hear that the taskbar was created again.
func (w *windowsTray) create() error {
	windowProcOnce.Do(func() { windowProc = windows.NewCallback(dispatch) })
	instance, _, _ := procGetModuleHandleW.Call(0)
	w.instance = windows.Handle(instance)
	w.className, _ = windows.UTF16PtrFromString("TroyTrayWindow")
	class := wndClassEx{wndProc: windowProc, instance: w.instance, className: w.className}
	class.size = uint32(unsafe.Sizeof(class))
	if atom, _, err := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&class))); atom == 0 {
		return fmt.Errorf("RegisterClassExW: %w", err)
	}
	created, _ := windows.UTF16PtrFromString("TaskbarCreated")
	message, _, _ := procRegisterWindowMessageW.Call(uintptr(unsafe.Pointer(created)))
	w.taskbarCreated = uint32(message)
	title, _ := windows.UTF16PtrFromString("Troy")
	hwnd, _, err := procCreateWindowExW.Call(0, uintptr(unsafe.Pointer(w.className)), uintptr(unsafe.Pointer(title)),
		0, 0, 0, 0, 0, 0, 0, uintptr(w.instance), 0)
	if hwnd == 0 {
		procUnregisterClassW.Call(uintptr(unsafe.Pointer(w.className)), uintptr(w.instance))
		return fmt.Errorf("CreateWindowExW: %w", err)
	}
	w.hwnd = windows.HWND(hwnd)
	size, _, _ := procGetSystemMetrics.Call(smCxSmIcon)
	if size == 0 {
		size = 16
	}
	icon, err := makeIcon(int(size))
	if err != nil {
		return err
	}
	w.icon = icon
	return nil
}

func (w *windowsTray) destroy() {
	if w.added {
		w.notify(nimDelete, 0)
		w.added = false
	}
	if w.icon != 0 {
		procDestroyIcon.Call(uintptr(w.icon))
	}
	if w.hwnd != 0 {
		procDestroyWindow.Call(uintptr(w.hwnd))
	}
	procUnregisterClassW.Call(uintptr(unsafe.Pointer(w.className)), uintptr(w.instance))
}

// add puts the icon in the notification area and asks for the messages of version 4.
func (w *windowsTray) add() bool {
	if !w.notify(nimAdd, nifMessage|nifIcon|nifTip|nifShowTip) {
		return false
	}
	w.added = true
	w.notify(nimSetVersion, 0)
	return true
}

func (w *windowsTray) notify(action uintptr, flags uint32) bool {
	data := notifyIconData{wnd: w.hwnd, id: 1, flags: flags, callbackMessage: trayMessage, icon: w.icon, version: iconVersion4}
	data.size = uint32(unsafe.Sizeof(data))
	copyText(data.tip[:], tooltipText(w.shown))
	done, _, _ := procShellNotifyIconW.Call(action, uintptr(unsafe.Pointer(&data)))
	return done != 0
}

// tooltipText is what the icon says on hover: the tooltip, or the program's name.
func tooltipText(state State) string {
	if state.Tooltip != "" {
		return state.Tooltip
	}
	return "Troy"
}

// copyText writes text into a fixed buffer of UTF-16, cut to fit with its closing NUL.
func copyText(buffer []uint16, text string) {
	encoded, err := windows.UTF16FromString(strings.ReplaceAll(text, "\x00", ""))
	if err != nil {
		return
	}
	if len(encoded) > len(buffer) {
		encoded = encoded[:len(buffer)]
		encoded[len(encoded)-1] = 0
		// Not half of a surrogate pair at the end.
		if last := encoded[len(encoded)-2]; last >= 0xd800 && last < 0xdc00 {
			encoded[len(encoded)-2] = 0
		}
	}
	copy(buffer, encoded)
}

// dispatch is the window procedure. It runs on the tray's thread, also while the menu is open.
func dispatch(hwnd, message, wParam, lParam uintptr) uintptr {
	activeLock.Lock()
	w := active
	activeLock.Unlock()
	if w == nil || windows.HWND(hwnd) != w.hwnd {
		result, _, _ := procDefWindowProcW.Call(hwnd, message, wParam, lParam)
		return result
	}
	switch uint32(message) {
	case trayMessage:
		switch lParam & 0xffff {
		case ninSelect, ninKeySelect:
			if !w.tray.activated() {
				w.showMenu(wParam)
			}
		case wmContextMenu:
			w.showMenu(wParam)
		}
		return 0
	case wakeMessage:
		if w.tray.quitting() {
			procDestroyWindow.Call(hwnd)
			return 0
		}
		state, _ := w.tray.current()
		if tooltipText(state) != tooltipText(w.shown) {
			w.shown = state
			w.notify(nimModify, nifTip|nifShowTip)
		}
		w.shown = state
		return 0
	case wmClose:
		procDestroyWindow.Call(hwnd)
		return 0
	case wmDestroy:
		if w.added {
			w.notify(nimDelete, 0)
			w.added = false
		}
		w.hwnd = 0
		procPostQuitMessage.Call(0)
		return 0
	}
	if w.taskbarCreated != 0 && uint32(message) == w.taskbarCreated {
		w.add()
		return 0
	}
	result, _, _ := procDefWindowProcW.Call(hwnd, message, wParam, lParam)
	return result
}

// showMenu shows the menu at the icon and passes the choice on. With version 4 the anchor's
// screen position comes in wParam; the cursor's is the fallback.
func (w *windowsTray) showMenu(anchor uintptr) {
	state, _ := w.tray.current()
	menu, commands := buildMenu(state.Menu)
	if menu == 0 {
		return
	}
	defer procDestroyMenu.Call(menu)
	x, y := int32(int16(anchor&0xffff)), int32(int16((anchor>>16)&0xffff))
	if anchor == 0 {
		var cursor point32
		procGetCursorPos.Call(uintptr(unsafe.Pointer(&cursor)))
		x, y = cursor.x, cursor.y
	}
	// Without this the menu does not close when the person clicks elsewhere.
	procSetForegroundWindow.Call(uintptr(w.hwnd))
	chosen, _, _ := procTrackPopupMenuEx.Call(menu, tpmRightButton|tpmBottomAlign|tpmNoNotify|tpmReturnCmd,
		uintptr(x), uintptr(y), uintptr(w.hwnd), 0)
	procPostMessageW.Call(uintptr(w.hwnd), wmNull, 0, 0)
	if index := int(chosen) - 1; index >= 0 && index < len(commands) {
		w.tray.clicked(commands[index])
	}
}

// buildMenu makes the popup menu. Commands are numbered from 1 in the order of the items, so a
// large ID never meets the 16 bits some menu messages keep; commands[n-1] is the ID of command n.
func buildMenu(items []Item) (menu uintptr, commands []int) {
	menu, _, _ = procCreatePopupMenu.Call()
	if menu == 0 {
		return 0, nil
	}
	for _, item := range items {
		if item.Separator {
			procAppendMenuW.Call(menu, mfSeparator, 0, 0)
			continue
		}
		flags := uintptr(mfString)
		command := uintptr(0)
		if item.Disabled || item.ID <= 0 {
			flags |= mfGrayed
		} else {
			commands = append(commands, item.ID)
			command = uintptr(len(commands))
		}
		if item.Checkable && item.Checked {
			flags |= mfChecked
		}
		title, err := windows.UTF16PtrFromString(menuText(item.Title))
		if err != nil {
			continue
		}
		procAppendMenuW.Call(menu, flags, command, uintptr(unsafe.Pointer(title)))
		if item.Default && command != 0 {
			procSetMenuDefaultItem.Call(menu, command, 0)
		}
	}
	return menu, commands
}

// menuText is a title as a menu shows it: & marks an access key and a tab starts the shortcut
// column, so both are written to mean themselves.
func menuText(title string) string {
	title = strings.ReplaceAll(title, "\x00", "")
	title = strings.ReplaceAll(title, "\t", " ")
	return strings.ReplaceAll(title, "&", "&&")
}

// makeIcon draws the icon at size × size pixels as an icon handle: a 32-bit colour bitmap with
// its alpha, and an empty mask.
func makeIcon(size int) (windows.Handle, error) {
	picture := drawIcon(size, styleApp)
	header := bitmapInfoHeader{width: int32(size), height: -int32(size), planes: 1, bitCount: 32}
	header.size = uint32(unsafe.Sizeof(header))
	var bits unsafe.Pointer
	colour, _, err := procCreateDIBSection.Call(0, uintptr(unsafe.Pointer(&header)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if colour == 0 || bits == nil {
		return 0, fmt.Errorf("CreateDIBSection: %w", err)
	}
	defer procDeleteObject.Call(colour)
	pixels := unsafe.Slice((*byte)(bits), size*size*4)
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			c := picture.NRGBAAt(x, y)
			at := (y*size + x) * 4
			pixels[at], pixels[at+1], pixels[at+2], pixels[at+3] = c.B, c.G, c.R, c.A
		}
	}
	// Rows of a monochrome bitmap are padded to 16 bits.
	maskBits := make([]byte, ((size+15)/16)*2*size)
	mask, _, err := procCreateBitmap.Call(uintptr(size), uintptr(size), 1, 1, uintptr(unsafe.Pointer(&maskBits[0])))
	if mask == 0 {
		return 0, fmt.Errorf("CreateBitmap: %w", err)
	}
	defer procDeleteObject.Call(mask)
	info := iconInfo{isIcon: 1, mask: windows.Handle(mask), color: windows.Handle(colour)}
	icon, _, err := procCreateIconIndirect.Call(uintptr(unsafe.Pointer(&info)))
	if icon == 0 {
		return 0, fmt.Errorf("CreateIconIndirect: %w", err)
	}
	return windows.Handle(icon), nil
}

// Korean reports whether Windows shows its own text in Korean.
func Korean() bool {
	if procGetUserDefaultUILanguage.Find() != nil {
		return false
	}
	language, _, _ := procGetUserDefaultUILanguage.Call()
	return language&0x3ff == langKorean
}
