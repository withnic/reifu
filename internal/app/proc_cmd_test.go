package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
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
	hA, err := store.Register(ctxA, cancelA, "run", projA, []string{"--agent=codex", "--force"}, "2/5 02_cache (implement)")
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
		"2/5 02_cache (implement)", "--agent=codex --force",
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

type frameRecorder struct {
	mu      sync.Mutex
	buf     bytes.Buffer
	frames  []string
	written chan string
	failAt  int
	writes  int
	failErr error
}

func newFrameRecorder() *frameRecorder {
	return &frameRecorder{written: make(chan string, 16)}
}

func (w *frameRecorder) Write(p []byte) (int, error) {
	w.mu.Lock()
	w.writes++
	if w.failAt > 0 && w.writes == w.failAt {
		err := w.failErr
		w.mu.Unlock()
		return 0, err
	}
	s := string(p)
	w.buf.Write(p)
	w.frames = append(w.frames, s)
	ch := w.written
	w.mu.Unlock()
	if ch != nil {
		ch <- s
	}
	return len(p), nil
}

func (w *frameRecorder) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.String()
}

func waitWatchFrame(t *testing.T, ch <-chan string) string {
	t.Helper()
	select {
	case frame := <-ch:
		return frame
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for watch frame")
		return ""
	}
}

func waitWatchExit(t *testing.T, done <-chan model.ExitCode) model.ExitCode {
	t.Helper()
	select {
	case code := <-done:
		return code
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for ps --watch to exit")
		return model.ExitGeneral
	}
}

func applyANSIScreen(screen []string, chunk string) []string {
	row := len(screen)
	if row > 0 {
		row--
	}
	for len(chunk) > 0 {
		if strings.HasPrefix(chunk, "\x1b[H") {
			row = 0
			chunk = chunk[len("\x1b[H"):]
			continue
		}
		if strings.HasPrefix(chunk, "\x1b[J") {
			if row < len(screen) {
				screen = screen[:row]
			}
			chunk = chunk[len("\x1b[J"):]
			continue
		}
		idx := strings.IndexByte(chunk, '\x1b')
		part := chunk
		if idx >= 0 {
			part = chunk[:idx]
			chunk = chunk[idx:]
		} else {
			chunk = ""
		}
		for len(part) > 0 {
			nl := strings.IndexByte(part, '\n')
			var line string
			advance := false
			if nl >= 0 {
				line = part[:nl]
				part = part[nl+1:]
				advance = true
			} else {
				line = part
				part = ""
			}
			for len(screen) <= row {
				screen = append(screen, "")
			}
			screen[row] = line
			if advance {
				row++
			}
		}
	}
	return screen
}

// T1: Immediate empty render before the first tick, followed by start, progress
// & elapsed updates, stop, and return to empty; directory filter excludes other dirs.
func TestPSWatchRefresh(t *testing.T) {
	t.Run("lifecycle_all_dirs", func(t *testing.T) {
		cacheDir := t.TempDir()
		projA := filepath.Join(t.TempDir(), "proj-a")

		var clockMu sync.Mutex
		now := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
		getNow := func() time.Time {
			clockMu.Lock()
			defer clockMu.Unlock()
			return now
		}
		advanceClock := func(d time.Duration) {
			clockMu.Lock()
			now = now.Add(d)
			clockMu.Unlock()
		}

		store := proc.Store{
			Dir:          proc.DirForCache(cacheDir),
			Now:          getNow,
			PollInterval: 5 * time.Millisecond,
		}

		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		ticks := make(chan time.Time)
		tickerReady := make(chan struct{}, 1)
		out := newFrameRecorder()
		var stderr bytes.Buffer

		cli := CLI{
			Stdout:   out,
			Stderr:   &stderr,
			CacheDir: cacheDir,
			WorkDir:  projA,
			psWatch: &psWatchOptions{
				ctx: ctx,
				now: getNow,
				prepareTerminal: func(io.Writer) (bool, func()) {
					return false, func() {}
				},
				newTicker: func(time.Duration) (<-chan time.Time, func()) {
					tickerReady <- struct{}{}
					return ticks, func() {}
				},
			},
		}

		done := make(chan model.ExitCode, 1)
		go func() {
			done <- cli.Run([]string{"ps", "--watch"})
		}()

		// Initial empty render happens before any tick is delivered.
		frame0 := waitWatchFrame(t, out.written)
		if frame0 != "no running reifu processes\n" {
			t.Fatalf("frame0 = %q, want empty message", frame0)
		}
		<-tickerReady

		// Watcher itself must not register in the process registry.
		initialRecords, err := store.List("")
		if err != nil {
			t.Fatalf("store.List: %v", err)
		}
		if len(initialRecords) != 0 {
			t.Fatalf("watcher registered itself in proc store: %+v", initialRecords)
		}

		// Tick 1: process starts.
		ctxA, cancelA := context.WithCancel(context.Background())
		defer cancelA()
		hA, err := store.Register(ctxA, cancelA, "run", projA, []string{"--agent=codex"}, "1/3 01_init (implement)")
		if err != nil {
			t.Fatalf("Register A: %v", err)
		}
		defer hA.Close()

		ticks <- getNow()
		frame1 := waitWatchFrame(t, out.written)
		for _, want := range []string{"ID", "ELAPSED", hA.ID(), "run", "0s", "running", "1/3 01_init (implement)", "--agent=codex", projA} {
			if !strings.Contains(frame1, want) {
				t.Fatalf("frame1 missing %q:\n%s", want, frame1)
			}
		}

		// Tick 2: elapsed time advances and progress changes.
		advanceClock(45 * time.Second)
		hA.UpdateProgress("2/3 02_watch (review)")

		ticks <- getNow()
		frame2 := waitWatchFrame(t, out.written)
		for _, want := range []string{hA.ID(), "45s", "2/3 02_watch (review)"} {
			if !strings.Contains(frame2, want) {
				t.Fatalf("frame2 missing %q:\n%s", want, frame2)
			}
		}
		if strings.Contains(frame2, "1/3 01_init (implement)") {
			t.Fatalf("frame2 still contains old progress:\n%s", frame2)
		}

		// Tick 3: process exits -> returns to empty state.
		hA.Close()
		ticks <- getNow()
		frame3 := waitWatchFrame(t, out.written)
		if !strings.Contains(frame3, "no running reifu processes") {
			t.Fatalf("frame3 = %q, want empty message", frame3)
		}
		if strings.Contains(frame3, hA.ID()) {
			t.Fatalf("frame3 still contains exited process %s:\n%s", hA.ID(), frame3)
		}

		cancel()
		if code := waitWatchExit(t, done); code != model.ExitOK {
			t.Fatalf("ps --watch exit=%d stderr=%s", code, stderr.String())
		}
	})

	t.Run("directory_filter_excludes_other_dirs", func(t *testing.T) {
		cacheDir := t.TempDir()
		projA := filepath.Join(t.TempDir(), "proj-a")
		projB := filepath.Join(t.TempDir(), "proj-b")

		now := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
		getNow := func() time.Time { return now }
		store := proc.Store{
			Dir:          proc.DirForCache(cacheDir),
			Now:          getNow,
			PollInterval: 5 * time.Millisecond,
		}

		// Register projB before watch starts; watching projA must still show empty.
		ctxB, cancelB := context.WithCancel(context.Background())
		defer cancelB()
		hB, err := store.Register(ctxB, cancelB, "spec review", projB, nil, "review")
		if err != nil {
			t.Fatalf("Register B: %v", err)
		}
		defer hB.Close()

		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		ticks := make(chan time.Time)
		out := newFrameRecorder()
		var stderr bytes.Buffer

		cli := CLI{
			Stdout:   out,
			Stderr:   &stderr,
			CacheDir: cacheDir,
			WorkDir:  projB,
			psWatch: &psWatchOptions{
				ctx: ctx,
				now: getNow,
				prepareTerminal: func(io.Writer) (bool, func()) {
					return false, func() {}
				},
				newTicker: func(time.Duration) (<-chan time.Time, func()) {
					return ticks, func() {}
				},
			},
		}

		done := make(chan model.ExitCode, 1)
		go func() {
			done <- cli.Run([]string{"ps", projA, "--watch"})
		}()

		frame0 := waitWatchFrame(t, out.written)
		if !strings.Contains(frame0, "no running reifu processes") || strings.Contains(frame0, hB.ID()) {
			t.Fatalf("frame0 should be empty for projA (no projB): %q", frame0)
		}

		// Start projA while projB is still running.
		ctxA, cancelA := context.WithCancel(context.Background())
		defer cancelA()
		hA, err := store.Register(ctxA, cancelA, "run", projA, nil, "1/2 phase")
		if err != nil {
			t.Fatalf("Register A: %v", err)
		}
		defer hA.Close()

		ticks <- now
		frame1 := waitWatchFrame(t, out.written)
		if !strings.Contains(frame1, hA.ID()) || !strings.Contains(frame1, projA) {
			t.Fatalf("frame1 missing projA process:\n%s", frame1)
		}
		if strings.Contains(frame1, hB.ID()) || strings.Contains(frame1, projB) {
			t.Fatalf("frame1 leaked projB process:\n%s", frame1)
		}

		cancel()
		if code := waitWatchExit(t, done); code != model.ExitOK {
			t.Fatalf("ps projA --watch exit=%d stderr=%s", code, stderr.String())
		}
	})
}

// T2: Terminal clears previous longer output, pipe writes plain frames separated
// by blank lines, cancellation unblocks wait without canceling targets or
// performing another read, and read/write errors stop the loop with cleanup.
func TestPSWatchOutputAndStop(t *testing.T) {
	t.Run("terminal_clears_previous_longer_list_and_cleans_up", func(t *testing.T) {
		frames := [][]proc.Record{
			{
				{ID: "aaaa1111", PID: 101, Command: "run", Elapsed: "5s", Progress: "1/3 a", Dir: "/proj/a"},
				{ID: "bbbb2222", PID: 102, Command: "feature", Elapsed: "12s", Progress: "design", Dir: "/proj/b"},
				{ID: "cccc3333", PID: 103, Command: "spec review", Elapsed: "1m00s", Progress: "review", Dir: "/proj/c"},
			},
			{
				{ID: "aaaa1111", PID: 101, Command: "run", Elapsed: "7s", Progress: "2/3 a", Dir: "/proj/a"},
			},
			nil,
		}
		var call int
		var cleanedTerminal, stoppedTicker atomic.Bool
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		ticks := make(chan time.Time)
		out := newFrameRecorder()
		var stderr bytes.Buffer

		cli := CLI{
			Stdout: out,
			Stderr: &stderr,
			psWatch: &psWatchOptions{
				ctx: ctx,
				list: func(string) ([]proc.Record, error) {
					idx := call
					if idx >= len(frames) {
						idx = len(frames) - 1
					}
					call++
					return frames[idx], nil
				},
				prepareTerminal: func(io.Writer) (bool, func()) {
					return true, func() { cleanedTerminal.Store(true) }
				},
				newTicker: func(time.Duration) (<-chan time.Time, func()) {
					return ticks, func() { stoppedTicker.Store(true) }
				},
			},
		}

		done := make(chan model.ExitCode, 1)
		go func() {
			done <- cli.Run([]string{"ps", "--watch"})
		}()

		var screen []string
		chunk0 := waitWatchFrame(t, out.written)
		if !strings.HasPrefix(chunk0, psWatchClearScreen) {
			t.Fatalf("terminal chunk0 missing clear sequence: %q", chunk0)
		}
		screen = applyANSIScreen(screen, chunk0)
		if len(screen) != 4 {
			t.Fatalf("screen after frame0 has %d lines, want 4:\n%s", len(screen), strings.Join(screen, "\n"))
		}

		ticks <- time.Now()
		chunk1 := waitWatchFrame(t, out.written)
		screen = applyANSIScreen(screen, chunk1)
		joined1 := strings.Join(screen, "\n")
		if len(screen) != 2 {
			t.Fatalf("screen after frame1 has %d lines, want 2:\n%s", len(screen), joined1)
		}
		if !strings.Contains(joined1, "aaaa1111") || strings.Contains(joined1, "bbbb2222") || strings.Contains(joined1, "cccc3333") {
			t.Fatalf("stale lines remained after shorter refresh:\n%s", joined1)
		}

		ticks <- time.Now()
		chunk2 := waitWatchFrame(t, out.written)
		screen = applyANSIScreen(screen, chunk2)
		joined2 := strings.Join(screen, "\n")
		if len(screen) != 1 || joined2 != "no running reifu processes" {
			t.Fatalf("screen after empty frame = %q (lines=%d), want single empty message", joined2, len(screen))
		}

		cancel()
		if code := waitWatchExit(t, done); code != model.ExitOK {
			t.Fatalf("terminal watch exit=%d stderr=%s", code, stderr.String())
		}
		if !cleanedTerminal.Load() {
			t.Fatal("terminal cleanup was not called")
		}
		if !stoppedTicker.Load() {
			t.Fatal("ticker stop was not called")
		}
	})

	t.Run("pipe_has_no_escape_sequences_and_separates_frames", func(t *testing.T) {
		frames := [][]proc.Record{
			nil,
			{{ID: "aaaa1111", PID: 101, Command: "run", Elapsed: "2s", Progress: "1/2 p", Dir: "/proj/a"}},
			nil,
		}
		var call int
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		ticks := make(chan time.Time)
		out := newFrameRecorder()
		var stderr bytes.Buffer

		// Omit prepareTerminal to exercise the default non-TTY detection on frameRecorder.
		cli := CLI{
			Stdout: out,
			Stderr: &stderr,
			psWatch: &psWatchOptions{
				ctx: ctx,
				list: func(string) ([]proc.Record, error) {
					idx := call
					call++
					return frames[idx], nil
				},
				newTicker: func(time.Duration) (<-chan time.Time, func()) {
					return ticks, func() {}
				},
			},
		}

		done := make(chan model.ExitCode, 1)
		go func() {
			done <- cli.Run([]string{"ps", "--watch"})
		}()

		waitWatchFrame(t, out.written)
		ticks <- time.Now()
		waitWatchFrame(t, out.written)
		ticks <- time.Now()
		waitWatchFrame(t, out.written)
		cancel()

		if code := waitWatchExit(t, done); code != model.ExitOK {
			t.Fatalf("pipe watch exit=%d stderr=%s", code, stderr.String())
		}
		full := out.String()
		if strings.Contains(full, "\x1b") {
			t.Fatalf("pipe output contains escape sequence: %q", full)
		}
		parts := strings.Split(full, "\n\n")
		if len(parts) != 3 {
			t.Fatalf("expected 3 blank-line separated frames, got %d:\n%q", len(parts), full)
		}
		if parts[0] != "no running reifu processes" {
			t.Fatalf("part0 = %q", parts[0])
		}
		if !strings.Contains(parts[1], "aaaa1111") || !strings.Contains(parts[1], "1/2 p") {
			t.Fatalf("part1 missing process row:\n%s", parts[1])
		}
		if parts[2] != "no running reifu processes\n" {
			t.Fatalf("part2 = %q", parts[2])
		}
	})

	t.Run("interrupt_unblocks_without_canceling_target_or_extra_read", func(t *testing.T) {
		cacheDir := t.TempDir()
		projA := filepath.Join(t.TempDir(), "proj-a")
		store := proc.Store{
			Dir:          proc.DirForCache(cacheDir),
			PollInterval: 5 * time.Millisecond,
		}
		ctxTarget, cancelTarget := context.WithCancel(context.Background())
		defer cancelTarget()
		hTarget, err := store.Register(ctxTarget, cancelTarget, "run", projA, nil, "1/2 step")
		if err != nil {
			t.Fatalf("Register target: %v", err)
		}
		defer hTarget.Close()

		var reads atomic.Int32
		var stoppedTicker, cleanedTerminal atomic.Bool
		ctx, cancel := context.WithCancel(context.Background())
		ticks := make(chan time.Time, 1)
		tickerCreated := make(chan struct{}, 1)
		out := newFrameRecorder()
		var stderr bytes.Buffer

		cli := CLI{
			Stdout:   out,
			Stderr:   &stderr,
			CacheDir: cacheDir,
			psWatch: &psWatchOptions{
				ctx: ctx,
				list: func(dir string) ([]proc.Record, error) {
					reads.Add(1)
					return store.List(dir)
				},
				prepareTerminal: func(io.Writer) (bool, func()) {
					return true, func() { cleanedTerminal.Store(true) }
				},
				newTicker: func(time.Duration) (<-chan time.Time, func()) {
					tickerCreated <- struct{}{}
					return ticks, func() { stoppedTicker.Store(true) }
				},
			},
		}

		done := make(chan model.ExitCode, 1)
		go func() {
			done <- cli.Run([]string{"ps", "--watch"})
		}()

		waitWatchFrame(t, out.written)
		<-tickerCreated

		// Cancel while waiting; even if a tick is queued afterwards, no extra read occurs.
		cancel()
		ticks <- time.Now()

		if code := waitWatchExit(t, done); code != model.ExitOK {
			t.Fatalf("interrupted watch exit=%d, want %d (stderr=%s)", code, model.ExitOK, stderr.String())
		}
		if got := reads.Load(); got != 1 {
			t.Fatalf("list calls = %d, want 1 (no read after interrupt)", got)
		}
		if ctxTarget.Err() != nil {
			t.Fatalf("watched target context was canceled: %v", ctxTarget.Err())
		}
		cancelMarker := filepath.Join(proc.DirForCache(cacheDir), hTarget.ID()+".cancel")
		if _, err := os.Stat(cancelMarker); !os.IsNotExist(err) {
			t.Fatalf("cancel marker unexpectedly exists for watched target: %v", err)
		}
		if !stoppedTicker.Load() || !cleanedTerminal.Load() {
			t.Fatalf("cleanup not invoked: stoppedTicker=%v cleanedTerminal=%v", stoppedTicker.Load(), cleanedTerminal.Load())
		}
	})

	t.Run("read_error_stops_loop_and_returns_error", func(t *testing.T) {
		var reads int
		var stoppedTicker, cleanedTerminal atomic.Bool
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		ticks := make(chan time.Time, 1)
		out := newFrameRecorder()
		var stderr bytes.Buffer

		cli := CLI{
			Stdout: out,
			Stderr: &stderr,
			psWatch: &psWatchOptions{
				ctx: ctx,
				list: func(string) ([]proc.Record, error) {
					reads++
					if reads == 2 {
						return nil, errors.New("registry read failed")
					}
					return nil, nil
				},
				prepareTerminal: func(io.Writer) (bool, func()) {
					return true, func() { cleanedTerminal.Store(true) }
				},
				newTicker: func(time.Duration) (<-chan time.Time, func()) {
					return ticks, func() { stoppedTicker.Store(true) }
				},
			},
		}

		done := make(chan model.ExitCode, 1)
		go func() {
			done <- cli.Run([]string{"ps", "--watch"})
		}()

		waitWatchFrame(t, out.written)
		ticks <- time.Now()
		if code := waitWatchExit(t, done); code != model.ExitGeneral {
			t.Fatalf("read error exit=%d, want %d", code, model.ExitGeneral)
		}
		if !strings.Contains(stderr.String(), "registry read failed") {
			t.Fatalf("stderr = %q, want read error", stderr.String())
		}
		if !stoppedTicker.Load() || !cleanedTerminal.Load() {
			t.Fatalf("cleanup not invoked on read error: stoppedTicker=%v cleanedTerminal=%v", stoppedTicker.Load(), cleanedTerminal.Load())
		}
	})

	t.Run("write_error_stops_loop_and_returns_error", func(t *testing.T) {
		var stoppedTicker, cleanedTerminal atomic.Bool
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		ticks := make(chan time.Time, 1)
		out := newFrameRecorder()
		out.failAt = 2
		out.failErr = errors.New("broken pipe")
		var stderr bytes.Buffer

		cli := CLI{
			Stdout: out,
			Stderr: &stderr,
			psWatch: &psWatchOptions{
				ctx: ctx,
				list: func(string) ([]proc.Record, error) {
					return nil, nil
				},
				prepareTerminal: func(io.Writer) (bool, func()) {
					return true, func() { cleanedTerminal.Store(true) }
				},
				newTicker: func(time.Duration) (<-chan time.Time, func()) {
					return ticks, func() { stoppedTicker.Store(true) }
				},
			},
		}

		done := make(chan model.ExitCode, 1)
		go func() {
			done <- cli.Run([]string{"ps", "--watch"})
		}()

		waitWatchFrame(t, out.written)
		ticks <- time.Now()
		if code := waitWatchExit(t, done); code != model.ExitGeneral {
			t.Fatalf("write error exit=%d, want %d", code, model.ExitGeneral)
		}
		if !strings.Contains(stderr.String(), "broken pipe") {
			t.Fatalf("stderr = %q, want write error", stderr.String())
		}
		if !stoppedTicker.Load() || !cleanedTerminal.Load() {
			t.Fatalf("cleanup not invoked on write error: stoppedTicker=%v cleanedTerminal=%v", stoppedTicker.Load(), cleanedTerminal.Load())
		}
	})

	t.Run("initial_read_and_write_errors_exit_immediately", func(t *testing.T) {
		// Initial read error using a real invalid registry path (regular file).
		cacheDir := t.TempDir()
		if err := os.WriteFile(proc.DirForCache(cacheDir), []byte("not a dir"), 0o644); err != nil {
			t.Fatalf("write blocking file: %v", err)
		}
		var stdout, stderr bytes.Buffer
		var tickerCalled atomic.Bool
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		cli := CLI{
			Stdout:   &stdout,
			Stderr:   &stderr,
			CacheDir: cacheDir,
			psWatch: &psWatchOptions{
				ctx: ctx,
				newTicker: func(time.Duration) (<-chan time.Time, func()) {
					tickerCalled.Store(true)
					cancel()
					return make(chan time.Time), func() {}
				},
			},
		}
		if code := cli.Run([]string{"ps", "--watch"}); code != model.ExitGeneral {
			t.Fatalf("initial read error exit=%d, want %d (stderr=%q)", code, model.ExitGeneral, stderr.String())
		}
		if stderr.Len() == 0 {
			t.Fatal("expected stderr message on initial read error")
		}
		if tickerCalled.Load() {
			t.Fatal("ticker should not start when initial read fails")
		}

		// Initial write error.
		var cleanedTerminal atomic.Bool
		out := newFrameRecorder()
		out.failAt = 1
		out.failErr = errors.New("stdout closed")
		stderr.Reset()
		ctx2, cancel2 := context.WithCancel(context.Background())
		defer cancel2()
		cli = CLI{
			Stdout: out,
			Stderr: &stderr,
			psWatch: &psWatchOptions{
				ctx:  ctx2,
				list: func(string) ([]proc.Record, error) { return nil, nil },
				prepareTerminal: func(io.Writer) (bool, func()) {
					return true, func() { cleanedTerminal.Store(true) }
				},
				newTicker: func(time.Duration) (<-chan time.Time, func()) {
					tickerCalled.Store(true)
					cancel2()
					return make(chan time.Time), func() {}
				},
			},
		}
		if code := cli.Run([]string{"ps", "--watch"}); code != model.ExitGeneral {
			t.Fatalf("initial write error exit=%d, want %d", code, model.ExitGeneral)
		}
		if !strings.Contains(stderr.String(), "stdout closed") {
			t.Fatalf("stderr = %q, want stdout closed", stderr.String())
		}
		if !cleanedTerminal.Load() {
			t.Fatal("terminal cleanup should run when initial write fails")
		}
		if tickerCalled.Load() {
			t.Fatal("ticker should not start when initial write fails")
		}
	})
}

// T3: Default 2s and explicit --interval values reach the ticker; invalid
// intervals and flag combinations fail before watching starts; single-shot
// text/JSON and help output work as expected.
func TestPSWatchFlags(t *testing.T) {
	t.Run("default_and_explicit_intervals", func(t *testing.T) {
		cases := []struct {
			name string
			args []string
			want time.Duration
		}{
			{name: "default_2s", args: []string{"ps", "--watch"}, want: 2 * time.Second},
			{name: "500ms", args: []string{"ps", "--watch", "--interval", "500ms"}, want: 500 * time.Millisecond},
			{name: "5s_with_dir", args: []string{"ps", "./sub", "--watch", "--interval", "5s"}, want: 5 * time.Second},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				ctx, cancel := context.WithCancel(context.Background())
				var gotInterval time.Duration
				var stdout, stderr bytes.Buffer
				cli := CLI{
					Stdout:  &stdout,
					Stderr:  &stderr,
					WorkDir: t.TempDir(),
					psWatch: &psWatchOptions{
						ctx:  ctx,
						list: func(string) ([]proc.Record, error) { return nil, nil },
						newTicker: func(d time.Duration) (<-chan time.Time, func()) {
							gotInterval = d
							cancel()
							return make(chan time.Time), func() {}
						},
					},
				}
				if code := cli.Run(tc.args); code != model.ExitOK {
					t.Fatalf("args=%v exit=%d stderr=%s", tc.args, code, stderr.String())
				}
				if gotInterval != tc.want {
					t.Fatalf("interval = %v, want %v", gotInterval, tc.want)
				}
			})
		}
	})

	t.Run("invalid_flags_fail_before_watching", func(t *testing.T) {
		cases := []struct {
			name string
			args []string
		}{
			{name: "unitless_number", args: []string{"ps", "--watch", "--interval", "5"}},
			{name: "zero", args: []string{"ps", "--watch", "--interval", "0"}},
			{name: "zero_seconds", args: []string{"ps", "--watch", "--interval", "0s"}},
			{name: "negative", args: []string{"ps", "--watch", "--interval", "-1s"}},
			{name: "invalid_duration", args: []string{"ps", "--watch", "--interval", "abc"}},
			{name: "interval_without_watch", args: []string{"ps", "--interval", "2s"}},
			{name: "interval_with_watch_false", args: []string{"ps", "--watch=false", "--interval", "2s"}},
			{name: "watch_with_json", args: []string{"ps", "--watch", "--json"}},
			{name: "too_many_args", args: []string{"ps", "a", "b", "--watch"}},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				var listCalled, termCalled, tickerCalled atomic.Bool
				var stdout, stderr bytes.Buffer
				cli := CLI{
					Stdout: &stdout,
					Stderr: &stderr,
					psWatch: &psWatchOptions{
						list: func(string) ([]proc.Record, error) {
							listCalled.Store(true)
							return nil, nil
						},
						prepareTerminal: func(io.Writer) (bool, func()) {
							termCalled.Store(true)
							return false, func() {}
						},
						newTicker: func(time.Duration) (<-chan time.Time, func()) {
							tickerCalled.Store(true)
							return make(chan time.Time), func() {}
						},
					},
				}
				if code := cli.Run(tc.args); code != model.ExitGeneral {
					t.Fatalf("args=%v exit=%d, want %d (stdout=%q stderr=%q)", tc.args, code, model.ExitGeneral, stdout.String(), stderr.String())
				}
				if listCalled.Load() || termCalled.Load() || tickerCalled.Load() {
					t.Fatalf("args=%v started watching before validation failed: list=%v term=%v ticker=%v",
						tc.args, listCalled.Load(), termCalled.Load(), tickerCalled.Load())
				}
				if stdout.Len() != 0 {
					t.Fatalf("args=%v wrote unexpected stdout: %q", tc.args, stdout.String())
				}
				if stderr.Len() == 0 {
					t.Fatalf("args=%v wrote empty stderr", tc.args)
				}
			})
		}
	})

	t.Run("single_shot_and_help", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		var tickerCalled atomic.Bool
		cli := CLI{
			Stdout: &stdout,
			Stderr: &stderr,
			psWatch: &psWatchOptions{
				list: func(string) ([]proc.Record, error) {
					return []proc.Record{{ID: "deadbeef", PID: 42, Command: "run", Elapsed: "3s", Dir: "/proj"}}, nil
				},
				newTicker: func(time.Duration) (<-chan time.Time, func()) {
					tickerCalled.Store(true)
					return make(chan time.Time), func() {}
				},
			},
		}
		if code := cli.Run([]string{"ps"}); code != model.ExitOK {
			t.Fatalf("single-shot ps exit=%d stderr=%s", code, stderr.String())
		}
		if tickerCalled.Load() {
			t.Fatal("single-shot ps should not start watch ticker")
		}
		if !strings.Contains(stdout.String(), "deadbeef") {
			t.Fatalf("single-shot ps output = %q", stdout.String())
		}

		stdout.Reset()
		stderr.Reset()
		if code := cli.Run([]string{"ps", "--json"}); code != model.ExitOK {
			t.Fatalf("ps --json exit=%d stderr=%s", code, stderr.String())
		}
		var rep psReport
		if err := json.Unmarshal(stdout.Bytes(), &rep); err != nil {
			t.Fatalf("unmarshal ps --json: %v", err)
		}
		if len(rep.Processes) != 1 || rep.Processes[0].ID != "deadbeef" {
			t.Fatalf("unexpected ps --json report: %+v", rep)
		}

		stdout.Reset()
		stderr.Reset()
		if code := cli.Run([]string{"help", "ps"}); code != model.ExitOK {
			t.Fatalf("help ps exit=%d stderr=%s", code, stderr.String())
		}
		helpOut := stdout.String()
		for _, want := range []string{"-watch", "-interval", "reifu ps --watch", "reifu ps ./my-app --watch --interval 5s", "Ctrl+C"} {
			if !strings.Contains(helpOut, want) {
				t.Fatalf("help ps missing %q:\n%s", want, helpOut)
			}
		}
	})
}
