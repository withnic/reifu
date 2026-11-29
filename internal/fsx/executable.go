package fsx

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"github.com/withnic/reifu/internal/sysenv"
)

const executableLock = ".reifu-update.lock"

var ErrExecutableLocation = errors.New("cannot write executable location")

// ReplaceExecutable publishes a staged executable and restores the previous one
// if verification fails. The caller supplies the original identity to prevent a
// concurrent update from being overwritten after downloading the replacement.
func ReplaceExecutable(path string, original os.FileInfo, binary []byte, verify func() error) error {
	dir := filepath.Dir(path)
	entered := false
	err := WithNamedFileLock(dir, executableLock, func() (err error) {
		entered = true
		current, err := os.Lstat(path)
		if err != nil {
			return fmt.Errorf("inspect %q: %w", path, err)
		}
		if !os.SameFile(current, original) {
			return fmt.Errorf("%q changed while preparing the update", path)
		}
		staged, err := stageFile(dir, bytes.NewReader(binary), current.Mode().Perm())
		if err != nil {
			return errors.Join(ErrExecutableLocation, err)
		}
		defer func() { err = errors.Join(err, removeTemp(staged)) }()

		var backup string
		if runtime.GOOS == "windows" {
			backup = path + ".old"
			// A backup left by an earlier update (its process was still running
			// at the next start) would make the rename below fail forever.
			if err := removeStaleBackup(backup); err != nil {
				return err
			}
			if err := publishNew(path, backup); err != nil {
				return fmt.Errorf("%w: rename %q to %q: %w", ErrExecutableLocation, path, backup, err)
			}
		} else {
			old, err := OpenRegular(path)
			if err != nil {
				return fmt.Errorf("open %q for backup: %w", path, err)
			}
			backup, err = stageFile(dir, old, current.Mode().Perm())
			if err := errors.Join(err, old.Close()); err != nil {
				return errors.Join(ErrExecutableLocation, err, removeTemp(backup))
			}
		}

		restore := func() error {
			if err := retrySharing(func() error { return os.Rename(backup, path) }); err != nil {
				return fmt.Errorf("restore %q from %q: %w", path, backup, err)
			}
			return nil
		}
		if err := retrySharing(func() error { return os.Rename(staged, path) }); err != nil {
			if runtime.GOOS == "windows" {
				err = errors.Join(err, restore())
			} else {
				err = errors.Join(err, removeTemp(backup))
			}
			return fmt.Errorf("%w: replace %q: %w", ErrExecutableLocation, path, err)
		}
		if err := verify(); err != nil {
			return errors.Join(err, restore())
		}
		if runtime.GOOS != "windows" {
			return removeTemp(backup)
		}
		return nil
	})
	if !entered && errors.Is(err, os.ErrPermission) {
		return errors.Join(ErrExecutableLocation, err)
	}
	return err
}

func removeStaleBackup(backup string) error {
	info, err := os.Lstat(backup)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("inspect previous backup %q: %w", backup, err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("previous backup %q is not a regular file", backup)
	}
	if err := removeTemp(backup); err != nil {
		return fmt.Errorf("remove previous backup %q (close running reifu processes and retry): %w", backup, err)
	}
	return nil
}

// CleanPreviousExecutable removes the backup left by a previous Windows update.
func CleanPreviousExecutable() {
	if runtime.GOOS != "windows" {
		return
	}
	path, err := os.Executable()
	if err != nil {
		return
	}
	if resolved, err := sysenv.ResolvePath(path); err == nil {
		cleanExecutableBackup(resolved)
	}
}

// cleanExecutableBackup is best effort on Windows. The lock also prevents the
// newly installed process used for verification from deleting its own backup.
func cleanExecutableBackup(path string) {
	if runtime.GOOS != "windows" {
		return
	}
	if info, err := os.Lstat(path + ".old"); err != nil || !info.Mode().IsRegular() {
		return
	}
	_ = WithNamedFileLockTimeout(filepath.Dir(path), executableLock, 0, func() error {
		return os.Remove(path + ".old")
	})
}
