//go:build darwin

package clients

import (
	"bytes"
	"encoding/binary"
	"errors"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/unix"
)

// A file's access control list, read and set without cgo. The Swift version used acl_get_file
// and acl_set_file; both come down to the file's extended security, which getattrlist(2) and
// setattrlist(2) read and write as ATTR_CMN_EXTENDED_SECURITY: a kauth_filesec (magic, owner
// and group GUIDs, then the list: entry count, flags, and 24-byte entries). Setting it puts
// exactly that list on the file: no rule of the folder is added, and the entries keep their
// flags, an inherited one included.

const (
	kauthFilesecMagic = 0x012cc16d
	kauthFilesecNoACL = 0xffffffff
	// The list starts after the magic and the two GUIDs.
	filesecListOffset = 4 + 16 + 16
)

var clientsGetattrlistAddr uintptr

//go:cgo_import_dynamic clients_libc_getattrlist getattrlist "/usr/lib/libSystem.B.dylib"

// Implemented in the runtime package (runtime/sys_darwin.go).
//
//go:linkname clientsSyscall6 syscall.syscall6
func clientsSyscall6(fn, a1, a2, a3, a4, a5, a6 uintptr) (r1, r2 uintptr, err syscall.Errno)

// readFilesec is the file's kauth_filesec, or nil when it has no access list.
func readFilesec(path string) ([]byte, error) {
	name, err := unix.BytePtrFromString(path)
	if err != nil {
		return nil, err
	}
	request := unix.Attrlist{Bitmapcount: unix.ATTR_BIT_MAP_COUNT, Commonattr: unix.ATTR_CMN_EXTENDED_SECURITY}
	// The answer: its length, then where the filesec is (offset from that field, length), then
	// the filesec. 128 entries of 24 bytes is more than a file has in practice; a longer list
	// makes the answer say so by its length.
	answer := make([]byte, 12+filesecListOffset+8+24*128)
	for {
		_, _, errno := clientsSyscall6(clientsGetattrlistAddr,
			uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&request)),
			uintptr(unsafe.Pointer(&answer[0])), uintptr(len(answer)), uintptr(unix.FSOPT_NOFOLLOW), 0)
		runtime.KeepAlive(name)
		runtime.KeepAlive(&request)
		if errno != 0 {
			return nil, errno
		}
		total := int(binary.NativeEndian.Uint32(answer[0:4]))
		if total > len(answer) {
			answer = make([]byte, total)
			continue
		}
		offset := int(int32(binary.NativeEndian.Uint32(answer[4:8])))
		length := int(binary.NativeEndian.Uint32(answer[8:12]))
		if length == 0 {
			return nil, nil
		}
		start := 4 + offset
		if start < 12 || start+length > len(answer) || length < filesecListOffset+8 {
			return nil, errors.New("unexpected extended security answer")
		}
		filesec := append([]byte(nil), answer[start:start+length]...)
		if binary.NativeEndian.Uint32(filesec[filesecListOffset:]) == kauthFilesecNoACL {
			return nil, nil
		}
		return filesec, nil
	}
}

// writeFilesec gives the file exactly the list in filesec, or takes its list off when filesec
// is nil. The owner and group GUIDs are left out: only the list is set.
func writeFilesec(path string, filesec []byte) error {
	if filesec == nil {
		filesec = make([]byte, filesecListOffset+8)
		binary.NativeEndian.PutUint32(filesec[0:], kauthFilesecMagic)
		binary.NativeEndian.PutUint32(filesec[filesecListOffset:], kauthFilesecNoACL)
	} else {
		filesec = append([]byte(nil), filesec...)
		clear(filesec[4:filesecListOffset])
	}
	buffer := make([]byte, 8+len(filesec))
	binary.NativeEndian.PutUint32(buffer[0:], 8) // the data follows this reference
	binary.NativeEndian.PutUint32(buffer[4:], uint32(len(filesec)))
	copy(buffer[8:], filesec)
	request := unix.Attrlist{Bitmapcount: unix.ATTR_BIT_MAP_COUNT, Commonattr: unix.ATTR_CMN_EXTENDED_SECURITY}
	return unix.Setattrlist(path, &request, buffer, unix.FSOPT_NOFOLLOW)
}

// aclPart is the list in a filesec (entry count, flags, entries), nil for none or an empty list.
func aclPart(filesec []byte) []byte {
	if len(filesec) < filesecListOffset+8 {
		return nil
	}
	list := filesec[filesecListOffset:]
	count := binary.NativeEndian.Uint32(list)
	if count == 0 || count == kauthFilesecNoACL {
		return nil
	}
	end := 8 + 24*int(count)
	if end > len(list) {
		end = len(list)
	}
	return list[:end]
}

// copyAccessList gives spare exactly the access list of file, and reports whether that is
// what spare now has: the list read back from spare is compared with file's.
func copyAccessList(file, spare string) bool {
	list, err := readFilesec(file)
	if err != nil {
		return false
	}
	if err := writeFilesec(spare, list); err != nil {
		// A volume that keeps no lists: then the old file has none and neither has the new one.
		return list == nil && errors.Is(err, unix.ENOTSUP)
	}
	got, err := readFilesec(spare)
	if err != nil {
		return false
	}
	return bytes.Equal(aclPart(got), aclPart(list))
}
