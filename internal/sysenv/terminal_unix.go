//go:build linux || darwin

package sysenv

import (
	"io"
	"os"
	"strings"
	"syscall"
	"unsafe"
)

func IsTerminal(file *os.File) bool {
	if file == nil {
		return false
	}
	var termios syscall.Termios
	_, _, err := syscall.Syscall(syscall.SYS_IOCTL, file.Fd(), terminalRequest, uintptr(unsafe.Pointer(&termios)))
	return err == 0
}

// PrepareVirtualTerminal reports whether w is a terminal capable of ANSI
// screen control. Terminals with an unset or "dumb" TERM are treated as
// non-interactive so raw escape sequences are never written.
func PrepareVirtualTerminal(w io.Writer) (bool, func()) {
	noop := func() {}
	file, ok := w.(*os.File)
	if !ok || file == nil || !IsTerminal(file) {
		return false, noop
	}
	term := strings.TrimSpace(os.Getenv("TERM"))
	if term == "" || strings.EqualFold(term, "dumb") {
		return false, noop
	}
	return true, noop
}
