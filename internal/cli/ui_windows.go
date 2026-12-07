package cli

import (
	"os"
	"os/exec"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

func interruptSignals() []os.Signal { return []os.Signal{os.Interrupt} }

// detach starts the command without a console and in a process group of its own, so it
// outlives the terminal or the shortcut that started it and shows no window.
func detach(command *exec.Cmd) {
	command.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: windows.DETACHED_PROCESS | windows.CREATE_NEW_PROCESS_GROUP,
		HideWindow:    true,
	}
}

// freeConsole lets go of the console window, which closes once no process uses it.
func freeConsole() {
	procedure := windows.NewLazySystemDLL("kernel32.dll").NewProc("FreeConsole")
	if procedure.Find() == nil {
		procedure.Call()
	}
}

// StartedByDoubleClick reports whether this process has a console window all to itself, which
// is what Windows gives a console program opened from the file explorer. Started from a
// terminal, a script or another program it shares the console (or has none), and the answer
// is no. Any doubt is a no: then troy prints its usage as always.
func StartedByDoubleClick() bool {
	procedure := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetConsoleProcessList")
	if procedure.Find() != nil {
		return false
	}
	var processes [4]uint32
	count, _, _ := procedure.Call(uintptr(unsafe.Pointer(&processes[0])), uintptr(len(processes)))
	return count == 1
}
