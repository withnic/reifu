//go:build linux || darwin

package sysenv

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"syscall"
)

// KillTreeOnCancel starts the command in its own process group and makes
// context cancellation kill the whole group, including agent subprocesses.
func KillTreeOnCancel(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setpgid = true
	cmd.Cancel = func() error {
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
}

// ProcessStartTime reports whether pid is currently running along with a
// platform start identifier when available (Linux /proc/<pid>/stat starttime).
func ProcessStartTime(pid int) (int64, bool) {
	if pid <= 0 {
		return 0, false
	}
	if runtime.GOOS == "linux" {
		if start, ok, known := linuxProcStartTime(pid); known {
			return start, ok
		}
	}
	err := syscall.Kill(pid, 0)
	if err == nil || errors.Is(err, syscall.EPERM) {
		return 0, true
	}
	return 0, false
}

func linuxProcStartTime(pid int) (start int64, alive bool, known bool) {
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return 0, false, true
		}
		return 0, false, false
	}
	text := string(data)
	closeParen := strings.LastIndexByte(text, ')')
	if closeParen < 0 || closeParen+2 >= len(text) {
		return 0, false, false
	}
	fields := strings.Fields(text[closeParen+2:])
	// fields[0] is field 3 (state); fields[19] is field 22 (starttime).
	if len(fields) <= 19 {
		return 0, false, false
	}
	if fields[0] == "Z" || fields[0] == "X" {
		return 0, false, true
	}
	parsed, err := strconv.ParseInt(fields[19], 10, 64)
	if err != nil {
		return 0, true, true
	}
	return parsed, true, true
}

// ProcessAlive reports whether pid is running and, when both timestamps are
// available, matches expectedStart to guard against PID reuse.
func ProcessAlive(pid int, expectedStart int64) bool {
	start, alive := ProcessStartTime(pid)
	if !alive {
		return false
	}
	if expectedStart != 0 && start != 0 && start != expectedStart {
		return false
	}
	return true
}

// KillProcessTree forcibly terminates pid when it is still alive and matches
// expectedStart.
func KillProcessTree(pid int, expectedStart int64) error {
	if pid <= 0 || !ProcessAlive(pid, expectedStart) {
		return nil
	}
	err := syscall.Kill(pid, syscall.SIGKILL)
	if errors.Is(err, syscall.ESRCH) {
		return nil
	}
	return err
}
