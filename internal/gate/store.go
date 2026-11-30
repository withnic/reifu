// Package gate records which gate commands the user approved for each
// project. The record lives outside the project, in the user cache
// directory, so agents confined to the project cannot approve their own
// commands (ADR-017).
package gate

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/withnic/reifu/internal/fsx"
	"github.com/withnic/reifu/internal/model"
)

// FileName is the per-user record of approved gates.
const FileName = "gate-approvals.json"

const lockName = "gate-approvals.lock"

// Approval is one project's approved gate.
type Approval struct {
	model.Gate
	ApprovedAt time.Time `json:"approved_at"`
	Project    string    `json:"project"`
}

type file struct {
	Version  int                 `json:"version"`
	Projects map[string]Approval `json:"projects"`
}

// Store keeps approvals in Dir/gate-approvals.json. An empty Dir disables
// the store: nothing is approved and approving fails.
type Store struct {
	Dir string
}

// Path is the record's location.
func (s Store) Path() string { return filepath.Join(s.Dir, FileName) }

// Key normalizes a project root for the record.
func Key(root string) string {
	abs, err := filepath.Abs(root)
	if err != nil {
		abs = root
	}
	abs = filepath.Clean(abs)
	if runtime.GOOS == "windows" {
		abs = strings.ToLower(abs)
	}
	return filepath.ToSlash(abs)
}

// Approved returns the approval for root, if any.
func (s Store) Approved(root string) (Approval, bool, error) {
	if s.Dir == "" {
		return Approval{}, false, nil
	}
	f, err := s.read()
	approval, ok := f.Projects[Key(root)]
	return approval, ok, err
}

// Check reports whether gate may run in root: an empty gate needs no
// approval; any other gate must equal the recorded approval.
func (s Store) Check(root string, g model.Gate) (bool, error) {
	if g.Empty() {
		return true, nil
	}
	approval, ok, err := s.Approved(root)
	if err != nil {
		return false, err
	}
	return ok && approval.Equal(g), nil
}

// Approve records g as the approved gate for root.
func (s Store) Approve(root string, g model.Gate) error {
	if s.Dir == "" {
		return errors.New("no location for gate approvals")
	}
	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		return err
	}
	return fsx.WithNamedFileLock(s.Dir, lockName, func() error {
		f, _ := s.read() // a broken file is replaced
		f.Projects[Key(root)] = Approval{Gate: g, ApprovedAt: time.Now().UTC(), Project: root}
		data, err := json.MarshalIndent(f, "", "  ")
		if err != nil {
			return err
		}
		return fsx.WriteFileAtomic(s.Dir, FileName, append(data, '\n'))
	})
}

func (s Store) read() (file, error) {
	f := file{Version: 1, Projects: map[string]Approval{}}
	data, err := os.ReadFile(s.Path())
	if errors.Is(err, os.ErrNotExist) {
		return f, nil
	}
	if err != nil {
		return f, fmt.Errorf("read %s: %w", s.Path(), err)
	}
	var parsed file
	if err := json.NewDecoder(bytes.NewReader(data)).Decode(&parsed); err != nil || parsed.Version != 1 {
		if err == nil {
			err = fmt.Errorf("unsupported version %d", parsed.Version)
		}
		return f, fmt.Errorf("read %s: %w", s.Path(), err)
	}
	for key, approval := range parsed.Projects {
		f.Projects[key] = approval
	}
	return f, nil
}
