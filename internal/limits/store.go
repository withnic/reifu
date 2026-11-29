package limits

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/withnic/reifu/internal/fsx"
	"github.com/withnic/reifu/internal/model"
)

// FileName is the per-user record of agent usage limits.
const FileName = "agent-limits.json"

const lockName = "agent-limits.lock"

type file struct {
	Version int                         `json:"version"`
	Agents  map[string]model.AgentLimit `json:"agents"`
}

// Store keeps the latest limit for each agent in Dir/agent-limits.json. An
// empty Dir disables the store.
type Store struct {
	Dir string
}

// DefaultDir is the reifu folder under the user cache directory, shared with
// the update check.
func DefaultDir() (string, error) {
	base, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "reifu"), nil
}

// Path is the record's location.
func (s Store) Path() string { return filepath.Join(s.Dir, FileName) }

// Active returns the limits that still apply at now. A missing file is no
// limit; an unreadable one is reported as an error with no limits so callers
// can warn and carry on.
func (s Store) Active(now time.Time) (map[string]model.AgentLimit, error) {
	if s.Dir == "" {
		return nil, nil
	}
	f, err := s.read()
	active := map[string]model.AgentLimit{}
	for agent, limit := range f.Agents {
		if limit.Active(now) {
			active[agent] = limit
		}
	}
	if len(active) == 0 {
		active = nil
	}
	return active, err
}

// Record stores limit as the agent's latest and drops expired entries.
func (s Store) Record(agent string, limit model.AgentLimit) error {
	return s.update(func(f *file, now time.Time) bool {
		f.Agents[agent] = limit
		return true
	})
}

// Clear removes the agent's record. It writes only when there was one.
func (s Store) Clear(agent string) (bool, error) {
	var cleared bool
	if s.Dir == "" {
		return false, nil
	}
	if _, err := os.Stat(s.Path()); errors.Is(err, os.ErrNotExist) {
		return false, nil // nothing to clear; do not create the folder
	}
	err := s.update(func(f *file, now time.Time) bool {
		if limit, ok := f.Agents[agent]; ok {
			cleared = limit.Active(now)
			delete(f.Agents, agent)
			return true
		}
		return false
	})
	return cleared, err
}

func (s Store) update(change func(*file, time.Time) bool) error {
	if s.Dir == "" {
		return nil
	}
	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		return err
	}
	return fsx.WithNamedFileLock(s.Dir, lockName, func() error {
		f, _ := s.read() // a broken file is replaced
		now := time.Now()
		if !change(&f, now) {
			return nil
		}
		for agent, limit := range f.Agents {
			if !limit.Active(now) {
				delete(f.Agents, agent)
			}
		}
		data, err := json.MarshalIndent(f, "", "  ")
		if err != nil {
			return err
		}
		return fsx.WriteFileAtomic(s.Dir, FileName, append(data, '\n'))
	})
}

func (s Store) read() (file, error) {
	f := file{Version: 1, Agents: map[string]model.AgentLimit{}}
	data, err := os.ReadFile(s.Path())
	if errors.Is(err, os.ErrNotExist) {
		return f, nil
	}
	if err != nil {
		return f, fmt.Errorf("read %s: %w", s.Path(), err)
	}
	var parsed file
	decoder := json.NewDecoder(bytes.NewReader(data))
	if err := decoder.Decode(&parsed); err != nil || parsed.Version != 1 {
		if err == nil {
			err = fmt.Errorf("unsupported version %d", parsed.Version)
		}
		return f, fmt.Errorf("read %s: %w", s.Path(), err)
	}
	for agent, limit := range parsed.Agents {
		f.Agents[agent] = limit
	}
	return f, nil
}
