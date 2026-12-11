package verifycache

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/withnic/reifu/internal/fsx"
)

const (
	// StatePath is where the fingerprint of the last passing state is kept.
	StatePath    = ".reifu/verify-state.json"
	stateDir     = ".reifu"
	stateVersion = 1
	// maxStateSize bounds the bytes read from the state file.
	maxStateSize = 4 << 10
)

type state struct {
	Version     int    `json:"version"`
	Fingerprint string `json:"fingerprint"`
}

// Load returns the saved fingerprint. Any problem (a link on the path, a
// missing or non-regular file, a file over 4 KiB, a bad format) reads as no
// saved state.
func Load(root string) (string, bool) {
	path, err := fsx.PathWithoutLinks(root, StatePath)
	if err != nil {
		return "", false
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return "", false
	}
	file, err := os.Open(path)
	if err != nil {
		return "", false
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return "", false
	}
	data, err := io.ReadAll(io.LimitReader(file, maxStateSize+1))
	if err != nil || len(data) > maxStateSize {
		return "", false
	}
	var s state
	if json.Unmarshal(data, &s) != nil || s.Version != stateVersion || !validFingerprint(s.Fingerprint) {
		return "", false
	}
	return s.Fingerprint, true
}

// Save atomically writes the fingerprint, refusing links on the path.
func Save(root, fingerprint string) error {
	if !validFingerprint(fingerprint) {
		return errors.New("save verify state: invalid fingerprint")
	}
	if _, err := fsx.PathWithoutLinks(root, StatePath); err != nil {
		return fmt.Errorf("save verify state %s: %w", StatePath, err)
	}
	if err := fsx.EnsureDirWithinRoot(root, stateDir); err != nil {
		return fmt.Errorf("save verify state %s: %w", StatePath, err)
	}
	// .reifu may have been swapped for a link while it was being created.
	if _, err := fsx.PathWithoutLinks(root, StatePath); err != nil {
		return fmt.Errorf("save verify state %s: %w", StatePath, err)
	}
	data, err := json.Marshal(state{Version: stateVersion, Fingerprint: fingerprint})
	if err != nil {
		return fmt.Errorf("encode verify state: %w", err)
	}
	if err := fsx.WriteFileAtomic(root, StatePath, append(data, '\n')); err != nil {
		return fmt.Errorf("save verify state %s: %w", StatePath, err)
	}
	return nil
}

// Clear removes the saved state. A missing file is not an error; a link on
// the path or a non-regular file is never removed and returns an error.
func Clear(root string) error {
	path, err := fsx.PathWithoutLinks(root, StatePath)
	if err != nil {
		return fmt.Errorf("remove verify state %s: %w", StatePath, err)
	}
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("inspect verify state %s: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("remove verify state %s: not a regular file", path)
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("remove verify state %s: %w", path, err)
	}
	return nil
}

func validFingerprint(s string) bool {
	if len(s) != 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}
