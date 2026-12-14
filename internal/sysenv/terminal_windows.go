//go:build windows

package sysenv

import (
	"io"
	"os"
	"sync"
	"syscall"
)

const enableVirtualTerminalProcessing = 0x0004

var setConsoleMode = syscall.NewLazyDLL("kernel32.dll").NewProc("SetConsoleMode")

func IsTerminal(file *os.File) bool {
	if file == nil {
		return false
	}
	var mode uint32
	return syscall.GetConsoleMode(syscall.Handle(file.Fd()), &mode) == nil
}

// PrepareVirtualTerminal reports whether w is a console capable of ANSI
// virtual terminal sequences, enabling VT processing for the duration of use.
// Callers must always invoke the returned cleanup function.
func PrepareVirtualTerminal(w io.Writer) (bool, func()) {
	noop := func() {}
	file, ok := w.(*os.File)
	if !ok || file == nil {
		return false, noop
	}
	handle := syscall.Handle(file.Fd())
	var mode uint32
	if syscall.GetConsoleMode(handle, &mode) != nil {
		return false, noop
	}
	if mode&enableVirtualTerminalProcessing != 0 {
		return true, noop
	}
	if setConsoleMode.Find() != nil {
		return false, noop
	}
	if r, _, _ := setConsoleMode.Call(uintptr(handle), uintptr(mode|enableVirtualTerminalProcessing)); r == 0 {
		return false, noop
	}
	var once sync.Once
	return true, func() {
		once.Do(func() {
			_, _, _ = setConsoleMode.Call(uintptr(handle), uintptr(mode))
		})
	}
}
