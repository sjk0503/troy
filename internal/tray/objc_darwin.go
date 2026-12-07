//go:build darwin

package tray

import (
	"errors"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"
)

// Calling AppKit without cgo. Go reaches libSystem through the runtime's own call into C
// (syscall.syscall6, which golang.org/x/sys uses the same way, as internal/core does for
// getattrlist). That call passes six integers. Objective-C methods also take and return
// floating point values (a CGFloat, an NSSize), so the call goes to a trampoline of this
// package (objc_darwin_*.s) that fills the integer and the floating point registers from a
// callFrame and keeps what comes back.
//
// AppKit is loaded with dlopen only when the icon is shown, so no other troy command pays for
// loading it. Nothing here calls back into Go: the menu's items send their action to an
// NSMutableArray (see tray_darwin.go), which the event loop reads.

//go:cgo_import_dynamic tray_libc_dlopen dlopen "/usr/lib/libSystem.B.dylib"
//go:cgo_import_dynamic tray_libc_dlsym dlsym "/usr/lib/libSystem.B.dylib"

// Set by objc_darwin_*.s: the trampolines' addresses.
var trayCallAddr, trayDlopenAddr, trayDlsymAddr uintptr

// Implemented in the runtime package (runtime/sys_darwin.go).
//
//go:linkname traySyscall6 syscall.syscall6
func traySyscall6(fn, a1, a2, a3, a4, a5, a6 uintptr) (r1, r2 uintptr, err syscall.Errno)

// callFrame is what the trampoline reads and writes. Its layout is the trampoline's.
type callFrame struct {
	fn     uintptr
	ints   [8]uintptr
	floats [8]float64
	r0, r1 uintptr
	f0, f1 float64
}

// At most this many integer arguments go in registers on amd64; arm64 has eight.
const integerRegisters = 6

// cCall calls the C function fn with integer and floating point arguments, and returns the
// integer and the floating point result.
func cCall(fn uintptr, ints []uintptr, floats []float64) (uintptr, float64) {
	if len(ints) > integerRegisters || len(floats) > len(callFrame{}.floats) {
		panic("tray: too many arguments for a C call")
	}
	frame := callFrame{fn: fn}
	copy(frame.ints[:], ints)
	copy(frame.floats[:], floats)
	traySyscall6(trayCallAddr, uintptr(unsafe.Pointer(&frame)), 0, 0, 0, 0, 0)
	runtime.KeepAlive(&frame)
	return frame.r0, frame.f0
}

// heapSink puts what is stored in it on the heap. A buffer whose address C is handed must not
// live on a goroutine's stack: the stack can move (when it grows on a call between taking the
// address and the call into C), and the address would then point at what is left behind.
var heapSink atomic.Pointer[[]byte]

// onHeap returns buffer, which the compiler then keeps on the heap.
func onHeap(buffer []byte) []byte {
	heapSink.Store(&buffer)
	heapSink.Store(nil)
	return buffer
}

// cText is text as C reads it: UTF-8 with a closing NUL, on the heap. Keep the result alive
// (runtime.KeepAlive) until the call that reads it has returned.
func cText(text string) []byte {
	buffer := onHeap(make([]byte, len(text)+1))
	copy(buffer, text)
	return buffer
}

const (
	rtldNow    = 0x2
	rtldGlobal = 0x8
	// dlsym's handle for every image loaded in the process: (void *)-2.
	rtldDefault = ^uintptr(1)
)

func dlopen(path string) uintptr {
	name := cText(path)
	handle, _, _ := traySyscall6(trayDlopenAddr, uintptr(unsafe.Pointer(&name[0])), rtldNow|rtldGlobal, 0, 0, 0, 0)
	runtime.KeepAlive(name)
	return handle
}

func dlsym(handle uintptr, symbol string) uintptr {
	name := cText(symbol)
	address, _, _ := traySyscall6(trayDlsymAddr, handle, uintptr(unsafe.Pointer(&name[0])), 0, 0, 0, 0)
	runtime.KeepAlive(name)
	return address
}

// The Objective-C runtime and the frameworks, once loaded.
var (
	runtimeOnce     sync.Once
	runtimeFailure  error
	appKitOnce      sync.Once
	appKitFailure   error
	objcMsgSend     uintptr
	objcGetClass    uintptr
	selRegisterName uintptr

	selectorLock sync.Mutex
	selectors    = map[string]uintptr{}
)

// loadFoundation loads Foundation and the Objective-C runtime once: enough for NSString,
// NSLocale and the like, on any thread.
func loadFoundation() error {
	runtimeOnce.Do(func() {
		if dlopen("/System/Library/Frameworks/Foundation.framework/Foundation") == 0 {
			runtimeFailure = errors.New("tray: Foundation cannot be loaded")
			return
		}
		runtimeLibrary := dlopen("/usr/lib/libobjc.A.dylib")
		objcMsgSend = dlsym(runtimeLibrary, "objc_msgSend")
		objcGetClass = dlsym(runtimeLibrary, "objc_getClass")
		selRegisterName = dlsym(runtimeLibrary, "sel_registerName")
		if runtimeLibrary == 0 || objcMsgSend == 0 || objcGetClass == 0 || selRegisterName == 0 {
			runtimeFailure = errors.New("tray: the Objective-C runtime cannot be loaded")
		}
	})
	return runtimeFailure
}

// loadAppKit loads AppKit, and Foundation first, once. The icon loads it on the main thread.
func loadAppKit() error {
	if err := loadFoundation(); err != nil {
		return err
	}
	appKitOnce.Do(func() {
		if dlopen("/System/Library/Frameworks/AppKit.framework/AppKit") == 0 {
			appKitFailure = errors.New("tray: AppKit cannot be loaded")
		}
	})
	return appKitFailure
}

// object is an Objective-C object (an id); 0 is nil.
type object uintptr

// class is the Objective-C class of that name, or 0.
func class(name string) object {
	text := cText(name)
	result, _ := cCall(objcGetClass, []uintptr{uintptr(unsafe.Pointer(&text[0]))}, nil)
	runtime.KeepAlive(text)
	return object(result)
}

// selector is the selector of that name.
func selector(name string) uintptr {
	selectorLock.Lock()
	defer selectorLock.Unlock()
	if known, ok := selectors[name]; ok {
		return known
	}
	text := cText(name)
	result, _ := cCall(selRegisterName, []uintptr{uintptr(unsafe.Pointer(&text[0]))}, nil)
	runtime.KeepAlive(text)
	selectors[name] = result
	return result
}

// send sends a message to receiver and returns the integer (or object) result. Arguments are
// objects, integers, booleans or float64 (a CGFloat; an NSSize is two). A nil receiver
// answers 0, as in Objective-C.
func send(receiver object, name string, arguments ...any) object {
	result, _ := sendBoth(receiver, name, arguments...)
	return object(result)
}

// sendFloat sends a message whose result is a floating point value (a CGFloat, a double).
func sendFloat(receiver object, name string, arguments ...any) float64 {
	_, result := sendBoth(receiver, name, arguments...)
	return result
}

// sendBool sends a message whose result is a BOOL, which is one byte.
func sendBool(receiver object, name string, arguments ...any) bool {
	result, _ := sendBoth(receiver, name, arguments...)
	return result&0xff != 0
}

func sendBoth(receiver object, name string, arguments ...any) (uintptr, float64) {
	if receiver == 0 {
		return 0, 0
	}
	ints := []uintptr{uintptr(receiver), selector(name)}
	var floats []float64
	for _, argument := range arguments {
		switch value := argument.(type) {
		case object:
			ints = append(ints, uintptr(value))
		case uintptr:
			ints = append(ints, value)
		case int:
			ints = append(ints, uintptr(value))
		case bool:
			if value {
				ints = append(ints, 1)
			} else {
				ints = append(ints, 0)
			}
		case float64:
			floats = append(floats, value)
		default:
			panic("tray: cannot pass this argument to Objective-C")
		}
	}
	return cCall(objcMsgSend, ints, floats)
}

const utf8Encoding = 4 // NSUTF8StringEncoding

// nsString is text as an autoreleased NSString. Text that is not valid UTF-8 is mended and a
// NUL is dropped, so the result is never nil.
func nsString(text string) object {
	text = strings.ToValidUTF8(strings.ReplaceAll(text, "\x00", ""), "�")
	buffer := cText(text)
	allocated := send(class("NSString"), "alloc")
	value := send(allocated, "initWithBytes:length:encoding:", uintptr(unsafe.Pointer(&buffer[0])), len(text), uintptr(utf8Encoding))
	runtime.KeepAlive(buffer)
	return send(value, "autorelease")
}

// goString is the text of an NSString; nil is "".
func goString(value object) string {
	if value == 0 {
		return ""
	}
	length := int(send(value, "lengthOfBytesUsingEncoding:", uintptr(utf8Encoding)))
	buffer := onHeap(make([]byte, length+1))
	copied := sendBool(value, "getCString:maxLength:encoding:", uintptr(unsafe.Pointer(&buffer[0])), len(buffer), uintptr(utf8Encoding))
	runtime.KeepAlive(buffer)
	if !copied {
		return ""
	}
	return string(buffer[:length])
}

// withPool runs body inside an autorelease pool, as AppKit expects of every thread that uses it.
func withPool(body func()) {
	pool := send(send(class("NSAutoreleasePool"), "alloc"), "init")
	defer send(pool, "drain")
	body()
}

// Korean reports whether Korean is the first of the languages the person prefers in System
// Settings. It needs Foundation only, so it may be called on any goroutine.
func Korean() bool {
	if loadFoundation() != nil {
		return koreanLocale(getenv)
	}
	korean := false
	withPool(func() {
		languages := send(class("NSLocale"), "preferredLanguages")
		korean = isKorean(goString(send(languages, "firstObject")))
	})
	return korean
}
