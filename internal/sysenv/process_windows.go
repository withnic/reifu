package sysenv

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"unsafe"
)

// KillTreeOnCancel makes context cancellation terminate the whole process
// tree. Agent CLIs are often .cmd shims, so killing only cmd.exe would leave
// the real agent running and editing the worktree.
func KillTreeOnCancel(cmd *exec.Cmd) {
	cmd.Cancel = func() error {
		systemRoot := os.Getenv("SystemRoot")
		if systemRoot == "" {
			systemRoot = `C:\Windows`
		}
		taskkill := filepath.Join(systemRoot, "System32", "taskkill.exe")
		kill := exec.Command(taskkill, "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid))
		if err := kill.Run(); err != nil {
			// Restricted Windows accounts can be denied access by taskkill
			// even when they can terminate processes they started.
			childrenErr := killDescendants(uint32(cmd.Process.Pid))
			rootErr := cmd.Process.Kill()
			if childrenErr == nil {
				return rootErr
			}
			return errors.Join(fmt.Errorf("terminate agent descendants: %w", childrenErr), rootErr)
		}
		return nil
	}
}

func killDescendants(root uint32) error {
	snapshot, err := syscall.CreateToolhelp32Snapshot(syscall.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return err
	}
	defer syscall.CloseHandle(snapshot)
	children := make(map[uint32][]uint32)
	entry := syscall.ProcessEntry32{Size: uint32(unsafe.Sizeof(syscall.ProcessEntry32{}))}
	for err = syscall.Process32First(snapshot, &entry); err == nil; err = syscall.Process32Next(snapshot, &entry) {
		children[entry.ParentProcessID] = append(children[entry.ParentProcessID], entry.ProcessID)
	}
	if !errors.Is(err, syscall.ERROR_NO_MORE_FILES) {
		return err
	}
	const queryLimitedInformation = 0x1000
	process, err := syscall.OpenProcess(queryLimitedInformation, false, root)
	if err != nil {
		return fmt.Errorf("open agent process %d: %w", root, err)
	}
	defer syscall.CloseHandle(process)
	started, err := processCreationTime(process)
	if err != nil {
		return err
	}
	// PID reuse can make the parent map cyclic (e.g. equal creation times or
	// PID 0 listing itself), so never visit a process twice.
	visited := map[uint32]bool{root: true}
	var terminate func(uint32, int64) error
	terminate = func(parent uint32, parentStarted int64) error {
		var result error
		for _, pid := range children[parent] {
			if visited[pid] {
				continue
			}
			visited[pid] = true
			child, err := syscall.OpenProcess(queryLimitedInformation|syscall.PROCESS_TERMINATE, false, pid)
			if err != nil {
				// OpenProcess reports ERROR_INVALID_PARAMETER for a vanished PID.
				if !errors.Is(err, syscall.Errno(87)) {
					result = errors.Join(result, fmt.Errorf("open descendant process %d: %w", pid, err))
				}
				continue
			}
			started, err := processCreationTime(child)
			// A process older than its reported parent belongs to a
			// previous process that had the same parent PID.
			if err == nil && started >= parentStarted {
				err = errors.Join(terminate(pid, started), syscall.TerminateProcess(child, 1))
			}
			if err = errors.Join(err, syscall.CloseHandle(child)); err != nil {
				result = errors.Join(result, fmt.Errorf("kill process %d: %w", pid, err))
			}
		}
		return result
	}
	return terminate(root, started)
}

func processCreationTime(process syscall.Handle) (int64, error) {
	var created, exited, kernel, user syscall.Filetime
	if err := syscall.GetProcessTimes(process, &created, &exited, &kernel, &user); err != nil {
		return 0, fmt.Errorf("read process creation time: %w", err)
	}
	return created.Nanoseconds(), nil
}

// ProcessStartTime reports whether pid is currently running along with a
// creation timestamp that distinguishes it from a later process reusing the PID.
func ProcessStartTime(pid int) (int64, bool) {
	if pid <= 0 {
		return 0, false
	}
	const queryLimitedInformation = 0x1000
	handle, err := syscall.OpenProcess(queryLimitedInformation, false, uint32(pid))
	if err != nil {
		if errors.Is(err, syscall.ERROR_ACCESS_DENIED) {
			return 0, true
		}
		return 0, false
	}
	defer syscall.CloseHandle(handle)
	var created, exited, kernel, user syscall.Filetime
	if err := syscall.GetProcessTimes(handle, &created, &exited, &kernel, &user); err != nil {
		return 0, true
	}
	if exited.LowDateTime != 0 || exited.HighDateTime != 0 {
		return 0, false
	}
	return created.Nanoseconds(), true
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

// KillProcessTree forcibly terminates pid and its descendants when the process
// is still alive and matches expectedStart.
func KillProcessTree(pid int, expectedStart int64) error {
	if pid <= 0 || !ProcessAlive(pid, expectedStart) {
		return nil
	}
	systemRoot := os.Getenv("SystemRoot")
	if systemRoot == "" {
		systemRoot = `C:\Windows`
	}
	taskkill := filepath.Join(systemRoot, "System32", "taskkill.exe")
	kill := exec.Command(taskkill, "/T", "/F", "/PID", strconv.Itoa(pid))
	if err := kill.Run(); err == nil {
		return nil
	}
	if !ProcessAlive(pid, expectedStart) {
		return nil
	}
	childrenErr := killDescendants(uint32(pid))
	handle, err := syscall.OpenProcess(syscall.PROCESS_TERMINATE, false, uint32(pid))
	if err != nil {
		if !ProcessAlive(pid, expectedStart) {
			return childrenErr
		}
		return errors.Join(childrenErr, fmt.Errorf("open process %d: %w", pid, err))
	}
	defer syscall.CloseHandle(handle)
	termErr := syscall.TerminateProcess(handle, 1)
	if termErr != nil && !ProcessAlive(pid, expectedStart) {
		termErr = nil
	}
	return errors.Join(childrenErr, termErr)
}
