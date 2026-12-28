package main

import (
	"os"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	kernel32              = windows.NewLazySystemDLL("kernel32.dll")
	freeConsole           = kernel32.NewProc("FreeConsole")
	getConsoleProcessList = kernel32.NewProc("GetConsoleProcessList")
)

// leaveConsole closes the console window if Windows opened it just for this
// program, as it does at login.
func leaveConsole() {
	var processes [2]uint32
	count, _, _ := getConsoleProcessList.Call(uintptr(unsafe.Pointer(&processes[0])), uintptr(len(processes)))
	if count == 1 {
		freeConsole.Call()
	}
}

// isUnknownTerminal recognizes the terminals of Git Bash and Cygwin. Windows
// sees them as pipes, so what the user types there can't be hidden.
func isUnknownTerminal() bool {
	var info struct {
		length uint32
		name   [windows.MAX_PATH]uint16
	}
	err := windows.GetFileInformationByHandleEx(windows.Handle(os.Stdin.Fd()), windows.FileNameInfo,
		(*byte)(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)))
	name := windows.UTF16ToString(info.name[:])
	return err == nil && (strings.HasPrefix(name, `\msys-`) || strings.HasPrefix(name, `\cygwin-`)) && strings.Contains(name, "-pty")
}
