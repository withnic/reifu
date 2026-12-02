package app

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/withnic/reifu/internal/model"
	"github.com/withnic/reifu/internal/proc"
)

func TestPSAndCancelCLI(t *testing.T) {
	cacheDir := t.TempDir()
	projA := filepath.Join(t.TempDir(), "proj-a")
	projB := filepath.Join(t.TempDir(), "proj-b")

	// Empty ps (text and json).
	var stdout, stderr bytes.Buffer
	cli := CLI{Stdout: &stdout, Stderr: &stderr, CacheDir: cacheDir, WorkDir: projA}
	if code := cli.Run([]string{"ps"}); code != model.ExitOK {
		t.Fatalf("ps empty exit=%d stderr=%s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "no running reifu processes") {
		t.Fatalf("unexpected empty ps output: %q", stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := cli.Run([]string{"ps", "--json"}); code != model.ExitOK {
		t.Fatalf("ps --json empty exit=%d stderr=%s", code, stderr.String())
	}
	var emptyReport psReport
	if err := json.Unmarshal(stdout.Bytes(), &emptyReport); err != nil {
		t.Fatalf("unmarshal empty ps --json: %v", err)
	}
	if emptyReport.Processes == nil || len(emptyReport.Processes) != 0 {
		t.Fatalf("expected non-nil empty slice, got %#v", emptyReport.Processes)
	}

	// Register two active processes in the shared cache directory.
	store := proc.Store{
		Dir:          proc.DirForCache(cacheDir),
		PollInterval: 5 * time.Millisecond,
	}
	ctxA, cancelA := context.WithCancel(context.Background())
	defer cancelA()
	hA, err := store.Register(ctxA, cancelA, "run", projA, []string{"--agent=codex", "--skip-completed"}, "2/5 02_cache (implement)")
	if err != nil {
		t.Fatalf("Register A: %v", err)
	}
	defer hA.Close()

	ctxB, cancelB := context.WithCancel(context.Background())
	defer cancelB()
	hB, err := store.Register(ctxB, cancelB, "spec review", projB, []string{"--fix"}, "review")
	if err != nil {
		t.Fatalf("Register B: %v", err)
	}
	defer hB.Close()

	// ps lists both processes with ID, command, elapsed, status, progress, options, and dir.
	stdout.Reset()
	stderr.Reset()
	if code := cli.Run([]string{"ps"}); code != model.ExitOK {
		t.Fatalf("ps exit=%d stderr=%s", code, stderr.String())
	}
	out := stdout.String()
	for _, want := range []string{
		"ID", "PID", "COMMAND", "ELAPSED", "STATUS", "PROGRESS", "OPTIONS", "DIR",
		hA.ID(), hB.ID(), "run", "spec review",
		"2/5 02_cache (implement)", "--agent=codex --skip-completed",
		"review", "--fix", projA, projB,
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("ps output missing %q:\n%s", want, out)
		}
	}

	// ps [dir] filters to the specified directory.
	stdout.Reset()
	stderr.Reset()
	if code := cli.Run([]string{"ps", projB, "--json"}); code != model.ExitOK {
		t.Fatalf("ps dir --json exit=%d stderr=%s", code, stderr.String())
	}
	var filtered psReport
	if err := json.Unmarshal(stdout.Bytes(), &filtered); err != nil {
		t.Fatalf("unmarshal filtered ps: %v", err)
	}
	if len(filtered.Processes) != 1 || filtered.Processes[0].ID != hB.ID() {
		t.Fatalf("unexpected filtered processes: %+v", filtered.Processes)
	}

	// cancel with no argument cancels the process in WorkDir (projA).
	stdout.Reset()
	stderr.Reset()
	if code := cli.Run([]string{"cancel"}); code != model.ExitOK {
		t.Fatalf("cancel cwd exit=%d stderr=%s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), hA.ID()) {
		t.Fatalf("cancel output missing %s: %q", hA.ID(), stdout.String())
	}
	select {
	case <-ctxA.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for projA cooperative cancel")
	}
	hA.Close()

	// cancel by ID with --json cancels projB.
	stdout.Reset()
	stderr.Reset()
	if code := cli.Run([]string{"cancel", hB.ID()[:4], "--json"}); code != model.ExitOK {
		t.Fatalf("cancel by prefix --json exit=%d stderr=%s", code, stderr.String())
	}
	var report cancelReport
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("unmarshal cancel --json: %v", err)
	}
	if len(report.Canceled) != 1 || report.Canceled[0].ID != hB.ID() {
		t.Fatalf("unexpected cancel report: %+v", report)
	}
	select {
	case <-ctxB.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for projB cooperative cancel")
	}
	hB.Close()

	// cancel when nothing is running fails with exit 1.
	stdout.Reset()
	stderr.Reset()
	if code := cli.Run([]string{"cancel"}); code != model.ExitGeneral {
		t.Fatalf("cancel empty exit=%d, want %d", code, model.ExitGeneral)
	}
}
