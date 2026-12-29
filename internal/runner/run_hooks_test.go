package runner

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/withnic/reifu/internal/model"
)

func TestRunHookHelperProcess(t *testing.T) {
	if os.Getenv("REIFU_HOOK_HELPER") != "1" {
		return
	}
	if os.Args[len(os.Args)-1] == "fail" {
		os.Exit(7)
	}
	logPath := os.Getenv("REIFU_HOOK_TRACE")
	hook := os.Getenv("REIFU_HOOK")
	phase := os.Getenv("REIFU_PHASE")
	idx := os.Getenv("REIFU_PHASE_INDEX")
	total := os.Getenv("REIFU_PHASE_TOTAL")
	line := hook + "|" + phase + "|" + idx + "|" + total + "\n"
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(line); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	os.Exit(0)
}

func TestRunLifecycleHooksOrder(t *testing.T) {
	opts, _ := fixture(t, false)
	opts.NoReview, opts.NoCommit = true, true
	put(t, opts.Root, "prompts/phases/03_gamma.md", "# Phase 3\n")
	trace := filepath.Join(t.TempDir(), "trace.txt")
	t.Setenv("REIFU_HOOK_HELPER", "1")
	t.Setenv("REIFU_HOOK_TRACE", trace)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := []string{exe, "-test.run=^TestRunHookHelperProcess$", "--", "ok"}
	after := model.CommandList{cmd}
	opts.Config.Runner.Hooks = &model.RunnerHooksConfig{
		BeforeRun:   model.CommandList{cmd},
		BeforePhase: model.CommandList{cmd},
		AfterPhase:  model.CommandList{cmd},
		AfterRun:    &after,
	}

	result, err := Run(context.Background(), opts)
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	if result.State.Summary().Status != model.PhaseCompleted {
		t.Fatalf("status = %s", result.State.Summary().Status)
	}
	raw, err := os.ReadFile(trace)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(strings.ReplaceAll(string(raw), "\r\n", "\n")), "\n")
	want := []string{
		"before_run|||3",
		"before_phase|01_alpha|1|3",
		"after_phase|01_alpha|1|3",
		"before_phase|02_beta|2|3",
		"after_phase|02_beta|2|3",
		"before_phase|03_gamma|3|3",
		"after_phase|03_gamma|3|3",
		"after_run|||3",
	}
	if !slices.Equal(lines, want) {
		t.Fatalf("hook trace:\ngot:  %q\nwant: %q", lines, want)
	}
}

func TestRunLifecycleHooksSinglePhaseAndFailures(t *testing.T) {
	t.Setenv("REIFU_HOOK_HELPER", "1")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	okCmd := []string{exe, "-test.run=^TestRunHookHelperProcess$", "--", "ok"}
	failCmd := []string{exe, "-test.run=^TestRunHookHelperProcess$", "--", "fail"}

	t.Run("single phase runs before_run and after_run", func(t *testing.T) {
		opts, _ := fixture(t, false)
		opts.NoReview, opts.NoCommit, opts.Phase = true, true, "01_alpha"
		trace := filepath.Join(t.TempDir(), "trace.txt")
		t.Setenv("REIFU_HOOK_TRACE", trace)
		after := model.CommandList{okCmd}
		opts.Config.Runner.Hooks = &model.RunnerHooksConfig{
			BeforeRun: model.CommandList{okCmd},
			AfterRun:  &after,
		}
		if _, err := Run(context.Background(), opts); err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(trace)
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(strings.TrimSpace(strings.ReplaceAll(string(raw), "\r\n", "\n")), "\n")
		want := []string{"before_run|||1", "after_run|||1"}
		if !slices.Equal(lines, want) {
			t.Fatalf("got %q, want %q", lines, want)
		}
	})

	t.Run("no-hooks skips all hooks", func(t *testing.T) {
		opts, _ := fixture(t, false)
		opts.NoReview, opts.NoCommit, opts.NoHooks = true, true, true
		trace := filepath.Join(t.TempDir(), "trace.txt")
		t.Setenv("REIFU_HOOK_TRACE", trace)
		after := model.CommandList{okCmd}
		opts.Config.Runner.Hooks = &model.RunnerHooksConfig{
			BeforeRun:   model.CommandList{okCmd},
			BeforePhase: model.CommandList{okCmd},
			AfterPhase:  model.CommandList{okCmd},
			AfterRun:    &after,
		}
		if _, err := Run(context.Background(), opts); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(trace); !os.IsNotExist(err) {
			t.Fatalf("expected no trace file with NoHooks, got err=%v", err)
		}
	})

	t.Run("stop mode halts on hook failure and skips after_run", func(t *testing.T) {
		opts, _ := fixture(t, false)
		opts.NoReview, opts.NoCommit = true, true
		trace := filepath.Join(t.TempDir(), "trace.txt")
		t.Setenv("REIFU_HOOK_TRACE", trace)
		after := model.CommandList{okCmd}
		opts.Config.Runner.Hooks = &model.RunnerHooksConfig{
			BeforePhase: model.CommandList{failCmd},
			AfterRun:    &after,
		}
		if _, err := Run(context.Background(), opts); err == nil || !strings.Contains(err.Error(), "before_phase") {
			t.Fatalf("expected before_phase failure, got %v", err)
		}
		if _, err := os.Stat(trace); !os.IsNotExist(err) {
			t.Fatalf("expected after_run not to execute, got err=%v", err)
		}
	})

	t.Run("warn mode continues on hook failure", func(t *testing.T) {
		opts, diagnostics := fixture(t, false)
		opts.Diagnostics = diagnostics
		opts.NoReview, opts.NoCommit, opts.Phase = true, true, "01_alpha"
		trace := filepath.Join(t.TempDir(), "trace.txt")
		t.Setenv("REIFU_HOOK_TRACE", trace)
		after := model.CommandList{okCmd}
		opts.Config.Runner.Hooks = &model.RunnerHooksConfig{
			BeforePhase: model.CommandList{failCmd},
			AfterRun:    &after,
			OnFailure:   model.HookFailWarn,
		}
		if _, err := Run(context.Background(), opts); err != nil {
			t.Fatalf("expected warn mode to continue, got %v", err)
		}
		if !strings.Contains(diagnostics.String(), "warning: hook before_phase") {
			t.Fatalf("missing warning in diagnostics: %s", diagnostics.String())
		}
		raw, err := os.ReadFile(trace)
		if err != nil {
			t.Fatal(err)
		}
		if strings.TrimSpace(string(raw)) != "after_run|||1" {
			t.Fatalf("unexpected trace: %q", string(raw))
		}
	})

	t.Run("default after_run runs lessons extract cleanly with no review history", func(t *testing.T) {
		opts, _ := fixture(t, false)
		opts.NoReview, opts.NoCommit = true, true
		opts.Config.Runner.Hooks = nil
		// Hooks nil -> default after_run calls ExtractLessons (0 reports -> no agent call).
		if _, err := Run(context.Background(), opts); err != nil {
			t.Fatalf("default after_run failed with no history: %v", err)
		}
	})

	t.Run("empty after_run disables default lessons extract", func(t *testing.T) {
		opts, _ := fixture(t, false)
		opts.NoReview, opts.NoCommit = true, true
		empty := model.CommandList{}
		opts.Config.Runner.Hooks = &model.RunnerHooksConfig{AfterRun: &empty}
		if opts.Config.Runner.Hooks.UsesDefaultAfterRun() {
			t.Fatal("expected empty after_run to disable default")
		}
		if _, err := Run(context.Background(), opts); err != nil {
			t.Fatalf("run with disabled after_run failed: %v", err)
		}
	})
}
