package proc

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestRegisterAndCooperativeCancel(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 3, 1, 0, 0, 0, time.UTC)
	store := Store{
		Dir:          dir,
		Now:          func() time.Time { return now },
		IsAlive:      func(int, int64) bool { return true },
		PollInterval: 5 * time.Millisecond,
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	projectDir := filepath.Join(dir, "my-app")
	handle, err := store.Register(ctx, cancel, "run", projectDir, []string{"--agent=codex", "--skip-completed"}, "starting")
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	defer handle.Close()

	if err := ValidateID(handle.ID()); err != nil {
		t.Fatalf("ValidateID(%q): %v", handle.ID(), err)
	}
	handle.UpdateProgress("2/5 02_cache (implement)")

	// Advance clock by 4m12s and verify List reports elapsed time, options, progress, and directory.
	store.Now = func() time.Time { return now.Add(4*time.Minute + 12*time.Second) }
	records, err := store.List("")
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(records) != 1 {
		t.Fatalf("len(records) = %d, want 1", len(records))
	}
	rec := records[0]
	if rec.ID != handle.ID() || rec.Command != "run" || rec.Dir != projectDir {
		t.Fatalf("unexpected record: %+v", rec)
	}
	if rec.Progress != "2/5 02_cache (implement)" {
		t.Fatalf("progress = %q, want 2/5 02_cache (implement)", rec.Progress)
	}
	if len(rec.Options) != 2 || rec.Options[0] != "--agent=codex" || rec.Options[1] != "--skip-completed" {
		t.Fatalf("options = %v, want [--agent=codex --skip-completed]", rec.Options)
	}
	if rec.Elapsed != "4m12s" || rec.ElapsedMS != (4*time.Minute+12*time.Second).Milliseconds() {
		t.Fatalf("elapsed = %q (%dms), want 4m12s", rec.Elapsed, rec.ElapsedMS)
	}
	if rec.Canceling {
		t.Fatalf("Canceling = true before cancel")
	}

	// Request cancellation and verify the watcher triggers ctx cancellation.
	res, err := store.Cancel(context.Background(), rec, CancelOptions{})
	if err != nil {
		t.Fatalf("Cancel: %v", err)
	}
	if res.ID != rec.ID || res.Forced {
		t.Fatalf("unexpected CancelResult: %+v", res)
	}

	select {
	case <-ctx.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for cooperative cancel")
	}

	// Close removes both record and cancel marker.
	handle.Close()
	if _, err := os.Stat(filepath.Join(dir, handle.ID()+".json")); !os.IsNotExist(err) {
		t.Fatalf("record file still exists after Close: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, handle.ID()+".cancel")); !os.IsNotExist(err) {
		t.Fatalf("cancel marker still exists after Close: %v", err)
	}
}

func TestListPrunesStaleAndFiltersDir(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 3, 2, 0, 0, 0, time.UTC)
	writeRecord := func(rec Record, canceling bool) {
		t.Helper()
		data, err := json.Marshal(rec)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, rec.ID+".json"), data, 0o644); err != nil {
			t.Fatal(err)
		}
		if canceling {
			if err := os.WriteFile(filepath.Join(dir, rec.ID+".cancel"), []byte("1\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}

	dirA := filepath.Join(dir, "proj-a")
	dirB := filepath.Join(dir, "proj-b")
	writeRecord(Record{SchemaVersion: 1, ID: "aaaa0001", PID: 101, Command: "run", Dir: dirA, StartedAt: now.Add(-10 * time.Minute)}, false)
	writeRecord(Record{SchemaVersion: 1, ID: "bbbb0002", PID: 102, Command: "feature", Dir: dirB, StartedAt: now.Add(-2 * time.Minute)}, true)
	writeRecord(Record{SchemaVersion: 1, ID: "dead0003", PID: 999, Command: "run", Dir: dirA, StartedAt: now.Add(-30 * time.Minute)}, true)

	store := Store{
		Dir: dir,
		Now: func() time.Time { return now },
		IsAlive: func(pid int, _ int64) bool {
			return pid == 101 || pid == 102
		},
	}

	all, err := store.List("")
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(all) != 2 {
		t.Fatalf("len(all) = %d, want 2", len(all))
	}
	if all[0].ID != "aaaa0001" || all[0].Elapsed != "10m00s" || all[0].Canceling {
		t.Fatalf("unexpected first record: %+v", all[0])
	}
	if all[1].ID != "bbbb0002" || all[1].Elapsed != "2m00s" || !all[1].Canceling {
		t.Fatalf("unexpected second record: %+v", all[1])
	}
	// Stale record and its marker must be pruned.
	if _, err := os.Stat(filepath.Join(dir, "dead0003.json")); !os.IsNotExist(err) {
		t.Fatalf("stale json not pruned: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "dead0003.cancel")); !os.IsNotExist(err) {
		t.Fatalf("stale cancel marker not pruned: %v", err)
	}

	filtered, err := store.List(dirB)
	if err != nil {
		t.Fatalf("List(dirB): %v", err)
	}
	if len(filtered) != 1 || filtered[0].ID != "bbbb0002" {
		t.Fatalf("unexpected filtered records: %+v", filtered)
	}
}

func TestCancelWaitAndForce(t *testing.T) {
	dir := t.TempDir()
	rec := Record{SchemaVersion: 1, ID: "1234abcd", PID: 4242, Command: "run", Dir: dir, StartedAt: time.Now().UTC()}
	data, _ := json.Marshal(rec)
	if err := os.WriteFile(filepath.Join(dir, rec.ID+".json"), data, 0o644); err != nil {
		t.Fatal(err)
	}

	var alive atomic.Bool
	alive.Store(true)
	var killed atomic.Bool

	store := Store{
		Dir:          dir,
		IsAlive:      func(int, int64) bool { return alive.Load() },
		WaitInterval: 5 * time.Millisecond,
		KillProcess: func(int, int64) error {
			killed.Store(true)
			alive.Store(false)
			return nil
		},
	}

	// Test --wait timeout when process stays alive.
	if _, err := store.Cancel(context.Background(), rec, CancelOptions{Wait: true, Timeout: 20 * time.Millisecond}); err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("expected timeout error, got %v", err)
	}

	// Test --force kills and prunes files.
	res, err := store.Cancel(context.Background(), rec, CancelOptions{Force: true})
	if err != nil {
		t.Fatalf("Cancel(--force): %v", err)
	}
	if !killed.Load() || !res.Forced || !res.Stopped {
		t.Fatalf("unexpected force result: killed=%v res=%+v", killed.Load(), res)
	}
	if _, err := os.Stat(filepath.Join(dir, rec.ID+".json")); !os.IsNotExist(err) {
		t.Fatalf("record should be removed after force kill")
	}
}

func TestResolveTargets(t *testing.T) {
	dirA := filepath.Join(t.TempDir(), "alpha")
	dirB := filepath.Join(t.TempDir(), "beta")
	records := []Record{
		{ID: "ab120001", PID: 1001, Command: "run", Dir: dirA},
		{ID: "ab120002", PID: 1002, Command: "feature", Dir: dirB},
		{ID: "cd340003", PID: 1003, Command: "spec review", Dir: dirB},
	}
	identity := func(s string) (string, error) { return s, nil }

	// Exact ID.
	got, err := ResolveTargets(records, "ab120001", false, dirA, identity)
	if err != nil || len(got) != 1 || got[0].ID != "ab120001" {
		t.Fatalf("exact ID: got=%+v err=%v", got, err)
	}
	// Unique prefix.
	got, err = ResolveTargets(records, "cd34", false, dirA, identity)
	if err != nil || len(got) != 1 || got[0].ID != "cd340003" {
		t.Fatalf("unique prefix: got=%+v err=%v", got, err)
	}
	// Ambiguous prefix.
	if _, err := ResolveTargets(records, "ab12", false, dirA, identity); err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Fatalf("ambiguous prefix: expected error, got %v", err)
	}
	// PID match.
	got, err = ResolveTargets(records, "1002", false, dirA, identity)
	if err != nil || len(got) != 1 || got[0].ID != "ab120002" {
		t.Fatalf("PID match: got=%+v err=%v", got, err)
	}
	// Directory match.
	got, err = ResolveTargets(records, dirB, false, dirA, identity)
	if err != nil || len(got) != 2 {
		t.Fatalf("dir match: got=%+v err=%v", got, err)
	}
	// Empty query matches cwd.
	got, err = ResolveTargets(records, "", false, dirA, identity)
	if err != nil || len(got) != 1 || got[0].ID != "ab120001" {
		t.Fatalf("cwd match: got=%+v err=%v", got, err)
	}
	// Empty query with no cwd match suggests ps/cancel.
	if _, err := ResolveTargets(records, "", false, filepath.Join(dirA, "other"), identity); err == nil || !strings.Contains(err.Error(), "reifu ps") {
		t.Fatalf("cwd miss: expected guidance error, got %v", err)
	}
	// --all returns all.
	got, err = ResolveTargets(records, "", true, dirA, identity)
	if err != nil || len(got) != 3 {
		t.Fatalf("--all: got=%+v err=%v", got, err)
	}
}

func TestFormatElapsed(t *testing.T) {
	cases := []struct {
		d    time.Duration
		want string
	}{
		{-5 * time.Second, "0s"},
		{0, "0s"},
		{18 * time.Second, "18s"},
		{4*time.Minute + 5*time.Second, "4m05s"},
		{2*time.Hour + 7*time.Minute + 59*time.Second, "2h07m"},
	}
	for _, tc := range cases {
		if got := FormatElapsed(tc.d); got != tc.want {
			t.Errorf("FormatElapsed(%v) = %q, want %q", tc.d, got, tc.want)
		}
	}
}
