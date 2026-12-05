package runner

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/withnic/reifu/internal/limits"
	"github.com/withnic/reifu/internal/model"
)

func TestUsageLimitIsRecordedAndClearedForBuiltInAgents(t *testing.T) {
	dir := t.TempDir()
	var diag bytes.Buffer
	e := &execution{Options: Options{Root: t.TempDir(), LimitsDir: dir, Diagnostics: &diag}}
	e.run.RunID = "run-1"
	output := []byte("ok\nerror: Individual quota reached. Resets in 2h1m10s.\n")
	if got := e.usageLimit(AgentCommand{Name: "agy", IsCustom: true}, output); got != nil {
		t.Fatalf("custom agent detected: %+v", got)
	}
	limit := e.usageLimit(AgentCommand{Name: "agy"}, output)
	if limit == nil || limit.Until == nil || !strings.HasPrefix(limit.Error(), "agy hit its usage limit; try again after ") {
		t.Fatalf("limit = %+v", limit)
	}
	active, err := limits.Store{Dir: dir}.Active(time.Now())
	if err != nil || active["agy"].RunID != "run-1" || active["agy"].Project != e.Root {
		t.Fatalf("record = %+v (%v)", active, err)
	}
	e.clearLimit(AgentCommand{Name: "agy"})
	if active, _ := (limits.Store{Dir: dir}).Active(time.Now()); len(active) != 0 {
		t.Fatalf("success did not clear: %+v", active)
	}
	if e.usageLimit(AgentCommand{Name: "codex"}, []byte("tests failed\n")) != nil {
		t.Fatal("ordinary failure detected as a limit")
	}
}

func TestApplyLimitAndSummary(t *testing.T) {
	until := time.Date(2026, 11, 29, 14, 30, 0, 0, time.UTC)
	wrapped := errors.Join(errors.New("x"), &UsageLimitError{Agent: "codex", Until: &until, Message: "try again at 11:30 PM."})
	var p model.PhaseRunRecord
	applyLimit(&p, wrapped)
	if p.FailureKind != model.FailureUsageLimit || p.LimitAgent != "codex" || !p.LimitUntil.Equal(until) || p.LimitMessage == "" {
		t.Fatalf("phase = %+v", p)
	}
	root := t.TempDir()
	e := &execution{Options: Options{Root: root, Progress: &bytes.Buffer{}}}
	e.run = model.RunState{RunID: "r", RunDir: ".reifu/runs/r", Phases: []model.PhaseRunRecord{p}}
	e.run.Phases[0].Name, e.run.Phases[0].Status = "01_alpha", model.PhaseFailed
	if err := os.MkdirAll(filepath.Join(root, ".reifu", "runs", "r"), 0o755); err != nil {
		t.Fatal(err)
	}
	e.summary()
	body, err := os.ReadFile(filepath.Join(root, ".reifu", "runs", "r", "summary.md"))
	if err != nil || !strings.Contains(string(body), "failed (usage limit until "+FormatLimitTime(until)+")") {
		t.Fatalf("summary:\n%s (%v)", body, err)
	}
	applyLimit(&p, nil)
	if p.FailureKind != "" || p.LimitUntil != nil {
		t.Fatalf("not cleared: %+v", p)
	}
}

func TestRunRefusesAgentsAtTheirUsageLimit(t *testing.T) {
	opts, progress := fixture(t, false)
	dir := t.TempDir()
	until := time.Now().Add(2 * time.Hour).UTC().Truncate(time.Second)
	if err := (limits.Store{Dir: dir}).Record("codex", model.AgentLimit{DetectedAt: time.Now().UTC(), Until: &until, Message: "m"}); err != nil {
		t.Fatal(err)
	}
	opts.LimitsDir = dir
	opts.Diagnostics = progress
	opts.Implementer = "codex"
	_, err := Run(context.Background(), opts)
	agent, got, ok := LimitOf(err)
	if !ok || agent != "codex" || !got.Equal(until) || !strings.Contains(err.Error(), `run "reifu limits clear codex"`) {
		t.Fatalf("expected refusal, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(opts.Root, ".reifu", "runs")); !os.IsNotExist(err) {
		t.Fatal("refused run created a run folder")
	}

	// The reviewer is checked too, but not with --no-review.
	opts.Implementer, opts.Reviewer = "builder", "codex"
	if _, err := Run(context.Background(), opts); !errors.As(err, new(*ActiveLimitError)) {
		t.Fatalf("reviewer at limit: %v", err)
	}
	opts.NoReview = true
	if _, err := Run(context.Background(), opts); err != nil {
		t.Fatalf("--no-review should not check the reviewer: %v", err)
	}

	// A dry run only warns.
	opts.NoReview, opts.Implementer, opts.Reviewer, opts.DryRun, opts.Force = false, "codex", "builder", true, true
	progress.Reset()
	if _, err := Run(context.Background(), opts); err != nil || !strings.Contains(progress.String(), "warning: codex is at its usage limit until") {
		t.Fatalf("dry run: %v\n%s", err, progress)
	}
}
