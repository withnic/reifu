package proc

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/withnic/reifu/internal/fsx"
	"github.com/withnic/reifu/internal/sysenv"
)

const (
	// SubDir is the folder name under the reifu user cache directory.
	SubDir = "processes"

	// DefaultPollInterval is how often a running process checks for its .cancel marker.
	DefaultPollInterval = 250 * time.Millisecond

	// DefaultWaitInterval is how often `reifu cancel --wait` polls for exit.
	DefaultWaitInterval = 100 * time.Millisecond

	// DefaultWaitTimeout is the default timeout for `reifu cancel --wait`.
	DefaultWaitTimeout = 10 * time.Second
)

// Record describes a running long-lived reifu process.
type Record struct {
	SchemaVersion int       `json:"schema_version"`
	ID            string    `json:"id"`
	PID           int       `json:"pid"`
	Command       string    `json:"command"`
	Dir           string    `json:"dir"`
	Options       []string  `json:"options,omitempty"`
	Progress      string    `json:"progress,omitempty"`
	StartedAt     time.Time `json:"started_at"`
	ProcessStart  int64     `json:"process_start,omitempty"`
	Canceling     bool      `json:"canceling"`
	ElapsedMS     int64     `json:"elapsed_ms"`
	Elapsed       string    `json:"elapsed"`
}

// CancelOptions controls how a process is canceled.
type CancelOptions struct {
	Force   bool
	Wait    bool
	Timeout time.Duration
}

// CancelResult describes the outcome of canceling one process.
type CancelResult struct {
	ID      string `json:"id"`
	PID     int    `json:"pid"`
	Command string `json:"command"`
	Dir     string `json:"dir"`
	Forced  bool   `json:"forced"`
	Stopped bool   `json:"stopped"`
}

// Store manages active process records in Dir. An empty Dir disables the store.
type Store struct {
	Dir          string
	Now          func() time.Time
	IsAlive      func(pid int, processStart int64) bool
	KillProcess  func(pid int, processStart int64) error
	PollInterval time.Duration
	WaitInterval time.Duration
}

// Handle represents a registered running process. Call Close on exit.
type Handle struct {
	store  *Store
	id     string
	mu     sync.Mutex
	record Record
	closed bool
	stop   chan struct{}
	done   chan struct{}
	once   sync.Once
}

// DefaultDir returns the default processes directory under os.UserCacheDir().
func DefaultDir() (string, error) {
	base, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "reifu", SubDir), nil
}

// DirForCache returns the processes directory inside a reifu cache directory.
func DirForCache(cacheDir string) string {
	if cacheDir == "" {
		return ""
	}
	return filepath.Join(cacheDir, SubDir)
}

// ValidateID checks that id is an 8-character lowercase hexadecimal string.
func ValidateID(id string) error {
	if len(id) != 8 {
		return fmt.Errorf("invalid process id %q", id)
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return fmt.Errorf("invalid process id %q", id)
		}
	}
	return nil
}

// ID returns the registered process ID, or empty if registration was disabled.
func (h *Handle) ID() string {
	if h == nil {
		return ""
	}
	return h.id
}

// UpdateProgress updates the current progress summary in the process record.
// Identical consecutive updates and calls after Close are ignored.
func (h *Handle) UpdateProgress(progress string) {
	if h == nil || h.store == nil || h.id == "" {
		return
	}
	progress = strings.TrimSpace(progress)
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed || h.record.Progress == progress {
		return
	}
	h.record.Progress = progress
	data, err := json.MarshalIndent(h.record, "", "  ")
	if err != nil {
		return
	}
	_ = fsx.WriteFileAtomic(h.store.Dir, h.id+".json", append(data, '\n'))
}

// Close stops the cancel watcher and removes the process record and marker files.
func (h *Handle) Close() {
	if h == nil || h.store == nil || h.id == "" {
		return
	}
	h.once.Do(func() {
		h.mu.Lock()
		h.closed = true
		h.mu.Unlock()
		close(h.stop)
		<-h.done
		h.store.removeFiles(h.id)
	})
}

func (s Store) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func (s Store) isAlive(pid int, processStart int64) bool {
	if s.IsAlive != nil {
		return s.IsAlive(pid, processStart)
	}
	return sysenv.ProcessAlive(pid, processStart)
}

func (s Store) killProcess(pid int, processStart int64) error {
	if s.KillProcess != nil {
		return s.KillProcess(pid, processStart)
	}
	return sysenv.KillProcessTree(pid, processStart)
}

func (s Store) pollInterval() time.Duration {
	if s.PollInterval > 0 {
		return s.PollInterval
	}
	return DefaultPollInterval
}

func (s Store) waitInterval() time.Duration {
	if s.WaitInterval > 0 {
		return s.WaitInterval
	}
	return DefaultWaitInterval
}

// Register records the current process in Store and starts a watcher that
// invokes cancel when a corresponding .cancel marker appears.
func (s Store) Register(ctx context.Context, cancel context.CancelFunc, command, dir string, options []string, initialProgress string) (*Handle, error) {
	if s.Dir == "" {
		return &Handle{}, nil
	}
	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		return nil, fmt.Errorf("create processes directory %q: %w", s.Dir, err)
	}
	id, err := s.allocateID()
	if err != nil {
		return nil, err
	}
	pid := os.Getpid()
	procStart, _ := sysenv.ProcessStartTime(pid)
	var optsCopy []string
	if len(options) > 0 {
		optsCopy = append([]string(nil), options...)
	}
	rec := Record{
		SchemaVersion: 1,
		ID:            id,
		PID:           pid,
		Command:       command,
		Dir:           dir,
		Options:       optsCopy,
		Progress:      strings.TrimSpace(initialProgress),
		StartedAt:     s.now(),
		ProcessStart:  procStart,
	}
	data, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("marshal process record: %w", err)
	}
	if err := fsx.WriteFileAtomic(s.Dir, id+".json", append(data, '\n')); err != nil {
		return nil, fmt.Errorf("write process record %q: %w", id, err)
	}
	storeCopy := s
	h := &Handle{
		store:  &storeCopy,
		id:     id,
		record: rec,
		stop:   make(chan struct{}),
		done:   make(chan struct{}),
	}
	cancelPath := filepath.Join(s.Dir, id+".cancel")
	interval := s.pollInterval()
	go func() {
		defer close(h.done)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			if markerExists(cancelPath) {
				if cancel != nil {
					cancel()
				}
				return
			}
			select {
			case <-h.stop:
				return
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	return h, nil
}

func (s Store) allocateID() (string, error) {
	var raw [4]byte
	for i := 0; i < 8; i++ {
		if _, err := rand.Read(raw[:]); err != nil {
			return "", fmt.Errorf("generate process id: %w", err)
		}
		id := hex.EncodeToString(raw[:])
		if _, err := os.Lstat(filepath.Join(s.Dir, id+".json")); errors.Is(err, os.ErrNotExist) {
			return id, nil
		}
	}
	return "", errors.New("allocate unique process id: too many collisions")
}

// List returns active processes sorted by start time ascending, pruning stale
// records whose OS process is no longer alive.
func (s Store) List(filterDir string) ([]Record, error) {
	if s.Dir == "" {
		return nil, nil
	}
	entries, err := os.ReadDir(s.Dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			if info, statErr := os.Stat(s.Dir); statErr == nil && !info.IsDir() {
				return nil, fmt.Errorf("read processes directory %q: not a directory", s.Dir)
			}
			return nil, nil
		}
		return nil, fmt.Errorf("read processes directory %q: %w", s.Dir, err)
	}
	now := s.now()
	normalizedFilter := ""
	if filterDir != "" {
		normalizedFilter = sysenv.NormalizeProjectPath(filterDir)
	}
	var records []Record
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".json") {
			continue
		}
		id := strings.TrimSuffix(name, ".json")
		if err := ValidateID(id); err != nil {
			continue
		}
		fullPath := filepath.Join(s.Dir, name)
		info, err := os.Lstat(fullPath)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		data, err := os.ReadFile(fullPath)
		if err != nil {
			continue
		}
		var rec Record
		if err := json.Unmarshal(data, &rec); err != nil || rec.ID != id || rec.PID <= 0 {
			continue
		}
		if !s.isAlive(rec.PID, rec.ProcessStart) {
			s.removeFiles(id)
			continue
		}
		rec.Canceling = markerExists(filepath.Join(s.Dir, id+".cancel"))
		elapsed := now.Sub(rec.StartedAt)
		if elapsed < 0 {
			elapsed = 0
		}
		rec.ElapsedMS = elapsed.Milliseconds()
		rec.Elapsed = FormatElapsed(elapsed)
		if normalizedFilter != "" && sysenv.NormalizeProjectPath(rec.Dir) != normalizedFilter {
			continue
		}
		records = append(records, rec)
	}
	sort.Slice(records, func(i, j int) bool {
		if !records[i].StartedAt.Equal(records[j].StartedAt) {
			return records[i].StartedAt.Before(records[j].StartedAt)
		}
		return records[i].ID < records[j].ID
	})
	return records, nil
}

// Cancel writes a cooperative cancellation marker for rec and optionally force
// terminates or waits until the process exits.
func (s Store) Cancel(ctx context.Context, rec Record, opts CancelOptions) (CancelResult, error) {
	res := CancelResult{
		ID:      rec.ID,
		PID:     rec.PID,
		Command: rec.Command,
		Dir:     rec.Dir,
		Forced:  opts.Force,
	}
	if s.Dir == "" {
		return res, errors.New("process registry is disabled")
	}
	if err := ValidateID(rec.ID); err != nil {
		return res, err
	}
	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		return res, fmt.Errorf("create processes directory %q: %w", s.Dir, err)
	}
	payload := fmt.Sprintf("%s\n", s.now().Format(time.RFC3339Nano))
	if err := fsx.WriteFileAtomic(s.Dir, rec.ID+".cancel", []byte(payload)); err != nil {
		return res, fmt.Errorf("write cancel marker for %s: %w", rec.ID, err)
	}
	if opts.Force {
		if err := s.killProcess(rec.PID, rec.ProcessStart); err != nil {
			return res, fmt.Errorf("force terminate %s (pid %d): %w", rec.ID, rec.PID, err)
		}
		if !s.isAlive(rec.PID, rec.ProcessStart) {
			s.removeFiles(rec.ID)
			res.Stopped = true
			return res, nil
		}
	}
	if !opts.Wait {
		res.Stopped = !s.isAlive(rec.PID, rec.ProcessStart)
		if res.Stopped && opts.Force {
			s.removeFiles(rec.ID)
		}
		return res, nil
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = DefaultWaitTimeout
	}
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	ticker := time.NewTicker(s.waitInterval())
	defer ticker.Stop()
	recordPath := filepath.Join(s.Dir, rec.ID+".json")
	for {
		if !s.isAlive(rec.PID, rec.ProcessStart) || !markerExists(recordPath) {
			if !s.isAlive(rec.PID, rec.ProcessStart) {
				s.removeFiles(rec.ID)
			}
			res.Stopped = true
			return res, nil
		}
		select {
		case <-ctx.Done():
			return res, ctx.Err()
		case <-deadline.C:
			return res, fmt.Errorf("timed out waiting for %s (pid %d) to stop", rec.ID, rec.PID)
		case <-ticker.C:
		}
	}
}

// ResolveTargets selects processes to cancel from active records.
func ResolveTargets(records []Record, query string, all bool, cwd string, resolvePath func(string) (string, error)) ([]Record, error) {
	if all && query != "" {
		return nil, errors.New("--all cannot be combined with a target argument")
	}
	if len(records) == 0 {
		return nil, errors.New("no running reifu processes")
	}
	if all {
		out := make([]Record, len(records))
		copy(out, records)
		return out, nil
	}
	if query == "" {
		normCwd := sysenv.NormalizeProjectPath(cwd)
		var matched []Record
		for _, rec := range records {
			if sysenv.NormalizeProjectPath(rec.Dir) == normCwd {
				matched = append(matched, rec)
			}
		}
		if len(matched) == 0 {
			return nil, fmt.Errorf("no running reifu process in %s (%d running in other directories; use `reifu ps` and `reifu cancel <id>` or `--all`)", cwd, len(records))
		}
		return matched, nil
	}

	lower := strings.ToLower(strings.TrimSpace(query))
	// 1. Exact ID match.
	for _, rec := range records {
		if rec.ID == lower {
			return []Record{rec}, nil
		}
	}
	// 2. Prefix ID match (only when query looks like lowercase hex).
	if isHexPrefix(lower) {
		var prefixMatches []Record
		for _, rec := range records {
			if strings.HasPrefix(rec.ID, lower) {
				prefixMatches = append(prefixMatches, rec)
			}
		}
		if len(prefixMatches) == 1 {
			return prefixMatches, nil
		}
		if len(prefixMatches) > 1 {
			ids := make([]string, len(prefixMatches))
			for i, rec := range prefixMatches {
				ids[i] = rec.ID
			}
			return nil, fmt.Errorf("ambiguous process id prefix %q matches: %s", query, strings.Join(ids, ", "))
		}
	}
	// 3. PID match.
	if pid, err := strconv.Atoi(strings.TrimSpace(query)); err == nil && pid > 0 {
		var pidMatches []Record
		for _, rec := range records {
			if rec.PID == pid {
				pidMatches = append(pidMatches, rec)
			}
		}
		if len(pidMatches) > 0 {
			return pidMatches, nil
		}
	}
	// 4. Directory match.
	targetDir := query
	if resolvePath != nil {
		if resolved, err := resolvePath(query); err == nil {
			targetDir = resolved
		}
	}
	normDir := sysenv.NormalizeProjectPath(targetDir)
	var dirMatches []Record
	for _, rec := range records {
		if sysenv.NormalizeProjectPath(rec.Dir) == normDir {
			dirMatches = append(dirMatches, rec)
		}
	}
	if len(dirMatches) > 0 {
		return dirMatches, nil
	}
	return nil, fmt.Errorf("no running reifu process matches %q (run `reifu ps` to list active processes)", query)
}

// FormatElapsed formats a non-negative duration in a compact human-readable form.
func FormatElapsed(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	totalSeconds := int64(d / time.Second)
	hours := totalSeconds / 3600
	minutes := (totalSeconds % 3600) / 60
	seconds := totalSeconds % 60
	switch {
	case hours > 0:
		return fmt.Sprintf("%dh%02dm", hours, minutes)
	case minutes > 0:
		return fmt.Sprintf("%dm%02ds", minutes, seconds)
	default:
		return fmt.Sprintf("%ds", seconds)
	}
}

func (s Store) removeFiles(id string) {
	if s.Dir == "" || ValidateID(id) != nil {
		return
	}
	_ = os.Remove(filepath.Join(s.Dir, id+".json"))
	_ = os.Remove(filepath.Join(s.Dir, id+".cancel"))
}

func markerExists(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode().IsRegular()
}

func isHexPrefix(s string) bool {
	if len(s) == 0 || len(s) > 8 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}
