//go:build darwin

package core

import (
	"encoding/binary"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/unix"
)

// fileSystemSpelling is the path the file system itself gives for an existing, resolved path:
// case as stored on disk, firmlinks resolved (`/System/Volumes/Data/Users` → `/Users`).
// The Swift version read URLResourceKey.canonicalPathKey; this asks the same of getattrlist(2)
// (ATTR_CMN_FULLPATH). Only the name is asked for, never the content, so a folder the
// process may not read (privacy protection of Documents, Desktop, other volumes) is no obstacle
// and brings up no permission prompt.
func fileSystemSpelling(path string) (string, bool) {
	name, err := unix.BytePtrFromString(path)
	if err != nil {
		return "", false
	}
	request := unix.Attrlist{Bitmapcount: unix.ATTR_BIT_MAP_COUNT, Commonattr: unix.ATTR_CMN_FULLPATH}
	// The answer: its length (4 bytes), then where the path is, as an offset from that field
	// and a length that counts the closing NUL (4 bytes each), then the path itself.
	var answer [12 + 4*1024]byte
	_, _, errno := syscall6(getattrlistTrampolineAddr,
		uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&request)),
		uintptr(unsafe.Pointer(&answer[0])), uintptr(len(answer)), uintptr(unix.FSOPT_NOFOLLOW), 0)
	runtime.KeepAlive(name)
	runtime.KeepAlive(&request)
	if errno != 0 {
		return "", false
	}
	total := int(binary.NativeEndian.Uint32(answer[0:4]))
	offset := int(int32(binary.NativeEndian.Uint32(answer[4:8])))
	length := int(binary.NativeEndian.Uint32(answer[8:12]))
	start := 4 + offset
	if total > len(answer) || start < 12 || length < 2 || start+length > total {
		return "", false
	}
	end := start + length
	for end > start && answer[end-1] == 0 {
		end--
	}
	return string(answer[start:end]), true
}

// getattrlist(2) is not among the calls golang.org/x/sys/unix exports, so it is reached the
// way that package reaches libSystem: a trampoline (spelling_darwin.s) and the runtime's call
// into C. No cgo is involved.

var getattrlistTrampolineAddr uintptr

//go:cgo_import_dynamic libc_getattrlist getattrlist "/usr/lib/libSystem.B.dylib"

// Implemented in the runtime package (runtime/sys_darwin.go).
//
//go:linkname syscall6 syscall.syscall6
func syscall6(fn, a1, a2, a3, a4, a5, a6 uintptr) (r1, r2 uintptr, err syscall.Errno)
