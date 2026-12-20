//go:build windows

package tray

import (
	"context"
	"errors"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	procGetMenuItemCount = user32.NewProc("GetMenuItemCount")
	procGetMenuStringW   = user32.NewProc("GetMenuStringW")
	procGetMenuState     = user32.NewProc("GetMenuState")
)

const mfByPosition = 0x0400

func TestMakeIcon(t *testing.T) {
	for _, size := range []int{16, 20, 24, 32} {
		icon, err := makeIcon(size)
		if err != nil {
			t.Fatalf("size %d: %v", size, err)
		}
		procDestroyIcon.Call(uintptr(icon))
	}
}

func TestBuildMenu(t *testing.T) {
	menu, commands := buildMenu([]Item{
		{ID: 10, Title: "Open Troy", Default: true},
		{Separator: true},
		{Title: "2 in progress", Disabled: true},
		{ID: 100042, Title: "#42 Fish & chips\tnow"},
		{ID: 11, Title: "Open at login", Checkable: true, Checked: true},
	})
	if menu == 0 {
		t.Fatal("no menu")
	}
	defer procDestroyMenu.Call(menu)
	if count, _, _ := procGetMenuItemCount.Call(menu); count != 5 {
		t.Fatalf("%d items", count)
	}
	if len(commands) != 3 || commands[0] != 10 || commands[1] != 100042 || commands[2] != 11 {
		t.Fatalf("commands %v", commands)
	}
	text := func(position int) string {
		buffer := make([]uint16, 128)
		procGetMenuStringW.Call(menu, uintptr(position), uintptr(unsafe.Pointer(&buffer[0])), uintptr(len(buffer)), mfByPosition)
		return windows.UTF16ToString(buffer)
	}
	if got := text(3); got != "#42 Fish && chips now" {
		t.Errorf("item text %q", got)
	}
	state := func(position int) uintptr {
		value, _, _ := procGetMenuState.Call(menu, uintptr(position), mfByPosition)
		return value
	}
	if state(2)&mfGrayed == 0 {
		t.Error("the label can be chosen")
	}
	if state(4)&mfChecked == 0 {
		t.Error("the toggle is not checked")
	}
}

func TestCopyText(t *testing.T) {
	buffer := make([]uint16, 4)
	copyText(buffer, "Troy: 2 in progress")
	if windows.UTF16ToString(buffer) != "Tro" {
		t.Errorf("got %q", windows.UTF16ToString(buffer))
	}
	buffer = make([]uint16, 4)
	copyText(buffer, "ab😀")
	if got := windows.UTF16ToString(buffer); got != "ab" {
		t.Errorf("half a surrogate pair was kept: %q", got)
	}
}

// Runs the icon where there is a taskbar: a click on it reaches Activated, Set is taken, and
// the context ends it.
func TestRunInTheNotificationArea(t *testing.T) {
	activatedCalls := make(chan struct{}, 1)
	shownCalls := make(chan struct{}, 1)
	tray := New(Options{State: State{Tooltip: "Troy"}, Activated: func() { activatedCalls <- struct{}{} },
		Shown: func() { shownCalls <- struct{}{} }})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- tray.Run(ctx) }()
	var hwnd windows.HWND
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		select {
		case err := <-done:
			cancel()
			if errors.Is(err, ErrUnavailable) {
				t.Skip("no notification area in this session")
			}
			t.Fatalf("Run returned %v", err)
		default:
		}
		activeLock.Lock()
		if active != nil && active.added {
			hwnd = active.hwnd
		}
		activeLock.Unlock()
		if hwnd != 0 {
			break
		}
	}
	if hwnd == 0 {
		cancel()
		t.Fatal("the icon was not added")
	}
	select {
	case <-shownCalls:
	case <-time.After(5 * time.Second):
		t.Error("Shown was not called once the icon was added")
	}
	procPostMessageW.Call(uintptr(hwnd), trayMessage, 0, ninSelect)
	select {
	case <-activatedCalls:
	case <-time.After(5 * time.Second):
		t.Error("a click on the icon did not reach Activated")
	}
	tray.Set(State{Tooltip: "Troy: 1 in progress"})
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run returned %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return after the context ended")
	}
}
