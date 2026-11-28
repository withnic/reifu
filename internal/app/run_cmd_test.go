package app

import (
	"os"
	"sync/atomic"
	"testing"
	"time"
)

func TestWatchRunSignals(t *testing.T) {
	signals := make(chan os.Signal)
	done := make(chan struct{})
	stopped := make(chan struct{})
	var finishing atomic.Bool
	var runCancels, finishCancels atomic.Int32
	go func() {
		defer close(stopped)
		watchRunSignals(signals, &finishing, func() { runCancels.Add(1) }, func() { finishCancels.Add(1) }, done)
	}()
	send := func() {
		t.Helper()
		select {
		case signals <- os.Interrupt:
		case <-time.After(5 * time.Second):
			t.Fatal("signal watcher stopped receiving")
		}
	}

	// The first interrupt cancels the run; repeats while the run is stopping
	// must not cancel the on-finish command before it starts.
	send()
	send()
	send()
	// Unbuffered sends are received, but the handling may still be in flight.
	send()
	if got := runCancels.Load(); got != 1 {
		t.Fatalf("run canceled %d times, want 1", got)
	}
	if got := finishCancels.Load(); got != 0 {
		t.Fatalf("on-finish canceled %d times before it started", got)
	}

	// While the on-finish command runs, an interrupt stops it.
	finishing.Store(true)
	send()
	send()
	if got := finishCancels.Load(); got < 1 {
		t.Fatal("interrupt while finishing did not cancel the on-finish command")
	}
	if got := runCancels.Load(); got != 1 {
		t.Fatalf("run canceled %d times, want 1", got)
	}

	close(done)
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("signal watcher did not stop")
	}
}
