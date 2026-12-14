package runner

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/withnic/reifu/internal/model"
)

func TestParseReviewVerdict(t *testing.T) {
	for _, tc := range []struct {
		name, output, verdict, reason string
	}{
		{"pass", "直しました。\nREIFU_REVIEW: pass\n", VerdictPass, ""},
		{"decorated and case-insensitive", "> **reifu_review: PASS.**\r\n", VerdictPass, ""},
		{"backquoted", "`REIFU_REVIEW: pass`", VerdictPass, ""},
		{"fail with reason", "テストが落ちたまま。\n\nPhase 4 に進まないでください。\nREIFU_REVIEW: fail\n", VerdictFail, "テストが落ちたまま。 / Phase 4 に進まないでください。"},
		{"missing", "直しました。\n", VerdictNone, ""},
		{"unknown value", "REIFU_REVIEW: maybe\n", VerdictNone, ""},
		{"the last line wins", "REIFU_REVIEW: pass\n追加の確認で落ちた。\nREIFU_REVIEW: fail\n", VerdictFail, "REIFU_REVIEW: pass / 追加の確認で落ちた。"},
		// A reply after the Stop hook that repeats no verdict keeps the earlier one.
		{"a later reply without a verdict", "REIFU_REVIEW: pass\n\nフックの指摘も確認しました。\n", VerdictPass, ""},
		{"mentioned mid-line is not a verdict", "最後に REIFU_REVIEW: pass と書きます\n", VerdictNone, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			verdict, reason := parseReviewVerdict(tc.output)
			if verdict != tc.verdict || reason != tc.reason {
				t.Fatalf("parseReviewVerdict = %q, %q; want %q, %q", verdict, reason, tc.verdict, tc.reason)
			}
		})
	}
	if incomplete, reason := reportsIncomplete("テストが残った。\nREIFU_IMPLEMENT: incomplete\n"); !incomplete || reason != "テストが残った。" {
		t.Fatalf("reportsIncomplete = %v, %q", incomplete, reason)
	}
	if incomplete, _ := reportsIncomplete("REIFU_IMPLEMENT: done\n"); incomplete {
		t.Fatal("only incomplete stops the phase")
	}
}

func TestReviewVerdictStopsThePhase(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, verdict, want string
	}{
		{"fail", "Phase 3 は未完了です。\r\nREIFU_REVIEW: fail", VerdictFail},
		{"no verdict", "直しました。", VerdictNone},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			opts, progress := fixture(t, true)
			opts.ReviewFix, opts.ReviewFixSet = true, true
			setAgentsEnv(&opts.Config, "REIFU_HELPER_VERDICT", tc.verdict)
			var events []model.RunEvent
			opts.EventSink = func(event model.RunEvent) { events = append(events, event) }
			first, err := Run(context.Background(), opts)
			var failed *ReviewFailedError
			if model.ExitCodeOf(err) != model.ExitDrift || !errors.As(err, &failed) || first.State == nil {
				t.Fatalf("run: %v\n%s", err, progress)
			}
			p := first.State.Phases[0]
			if p.Status != model.PhaseFailed || p.ResumeStep != reviewStep || p.FailureKind != model.FailureReviewFailed ||
				p.ReviewVerdict != tc.want || p.ReviewAttempts != 0 || p.ReviewCommit != "" || len(first.State.Phases) != 2 || first.State.Phases[1].Status != model.PhasePending {
				t.Fatalf("phases: %+v", first.State.Phases)
			}
			if tc.want == VerdictFail && !strings.Contains(p.Error, "Phase 3 は未完了です。") {
				t.Fatalf("error should carry the reason: %q", p.Error)
			}
			i := slices.IndexFunc(events, func(e model.RunEvent) bool { return e.Type == model.EventPhaseFailed })
			if i < 0 || events[i].FailureKind != model.FailureReviewFailed || events[i].ReviewVerdict != tc.want {
				t.Fatalf("events: %+v", events)
			}
			if _, err := os.Stat(filepath.Join(opts.Root, "02_beta-implement.txt")); !os.IsNotExist(err) {
				t.Fatalf("the next phase ran: %v", err)
			}
			// The review's changes stay in the working tree and the ledger is not written.
			if _, err := os.Stat(filepath.Join(opts.Root, "01_alpha-review.txt")); err != nil {
				t.Fatal(err)
			}
			if ledger, err := loadLedger(opts.Root); err != nil {
				t.Fatal(err)
			} else if ledger != nil {
				if _, entry, ok := ledgerEntry(ledger, "01_alpha"); ok && entry.Status == model.LedgerCompleted {
					t.Fatalf("ledger marked a failed review completed: %+v", entry)
				}
			}
			report, err := os.ReadFile(filepath.Join(opts.Root, filepath.FromSlash(p.ReviewReport)))
			if err != nil || !strings.Contains(string(report), "## Verdict\n\n"+tc.want) {
				t.Fatalf("review report: %s (%v)", report, err)
			}

			// --resume runs the review again; it does not skip to the commit.
			setAgentsEnv(&opts.Config, "REIFU_HELPER_VERDICT", "")
			opts.Resume, opts.AllowDirty = true, true
			opts.ReviewFix, opts.ReviewFixSet = false, false
			progress.Reset()
			second, err := Run(context.Background(), opts)
			if err != nil {
				t.Fatalf("resume: %v\n%s", err, progress)
			}
			for _, phase := range second.State.Phases {
				if phase.Status != model.PhaseCompleted || phase.ReviewVerdict != VerdictPass || phase.ReviewCommit == "" {
					t.Fatalf("resumed phase: %+v", phase)
				}
			}
			report, err = os.ReadFile(filepath.Join(opts.Root, filepath.FromSlash(second.State.Phases[0].ReviewReport)))
			if err != nil || !strings.Contains(string(report), "## Verdict\n\npass") {
				t.Fatalf("the resumed review did not run: %s (%v)", report, err)
			}
			_, entry, ok := ledgerEntry(readLedgerFixture(t, opts.Root), "01_alpha")
			if !ok || entry.Status != model.LedgerCompleted {
				t.Fatalf("ledger after the passing review: %+v", entry)
			}
		})
	}
}

func TestImplementIncompleteStopsBeforeTheCommit(t *testing.T) {
	t.Parallel()
	opts, progress := fixture(t, true)
	opts.Phase = "01_alpha"
	setAgentsEnv(&opts.Config, "REIFU_HELPER_IMPLEMENT_REPORT", "画面が残っています。\nREIFU_IMPLEMENT: incomplete")
	head := gitOK(t, opts.Root, "rev-parse", "HEAD")
	res, err := Run(context.Background(), opts)
	var incomplete *ImplementIncompleteError
	if model.ExitCodeOf(err) != model.ExitDrift || !errors.As(err, &incomplete) || res.State == nil {
		t.Fatalf("run: %v\n%s", err, progress)
	}
	p := res.State.Phases[0]
	if p.Status != model.PhaseFailed || p.ResumeStep != implementStep || p.FailureKind != model.FailureImplementIncomplete ||
		p.ImplementCommit != "" || !strings.Contains(p.Error, "画面が残っています。") {
		t.Fatalf("phase: %+v", p)
	}
	if after := gitOK(t, opts.Root, "rev-parse", "HEAD"); after != head {
		t.Fatalf("committed an incomplete implementation: %s -> %s", head, after)
	}
	if _, err := os.Stat(filepath.Join(opts.Root, "01_alpha-review.txt")); !os.IsNotExist(err) {
		t.Fatalf("the review ran: %v", err)
	}
}

func TestReviewReturnLoop(t *testing.T) {
	t.Parallel()
	for _, exhaust := range []bool{false, true} {
		name := "pass after fix"
		if exhaust {
			name = "exhausted and resumed"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			opts, _ := gateFixture(t, 0)
			put(t, opts.Root, "gate-ok", "ready\n")
			gitOK(t, opts.Root, "add", "gate-ok")
			gitOK(t, opts.Root, "commit", "-m", "prepare gate fixture")
			setAgentsEnv(&opts.Config, "REIFU_HELPER_MODE", "review-loop")
			if exhaust {
				opts.ReviewRetries, opts.ReviewRetriesSet = 1, true
				setAgentsEnv(&opts.Config, "REIFU_HELPER_KEEP_FAILING", "1")
			}
			var steps []string
			opts.EventSink = func(event model.RunEvent) {
				if event.Type == model.EventStepStarted {
					steps = append(steps, fmt.Sprintf("%s:%d", event.Step, event.Attempt))
				}
			}
			ctx := context.Background()
			result, err := Run(ctx, opts)
			if result.State == nil {
				t.Fatalf("missing state: %v", err)
			}
			p := result.State.Phases[0]
			if p.ReviewAttempts != 1 {
				t.Fatalf("review attempts: %+v (%v)", p, err)
			}
			want := []string{"implement:0", "implement_gate:1", "review:1", "review_fix:1", "review_fix_gate:1", "review:2"}
			if !exhaust {
				want = append(want, "review_gate:1")
			}
			if !slices.Equal(steps, want) {
				t.Fatalf("step order: got %v, want %v", steps, want)
			}
			if exhaust {
				var failed *ReviewFailedError
				if model.ExitCodeOf(err) != model.ExitDrift || !errors.As(err, &failed) ||
					p.FailureKind != model.FailureReviewFailed || p.ResumeStep != reviewStep || p.ReviewCommit != "" {
					t.Fatalf("review exhaustion: %+v (%v)", p, err)
				}
				setAgentsEnv(&opts.Config, "REIFU_HELPER_KEEP_FAILING", "")
				opts.Phase, opts.Resume, opts.AllowDirty = "", true, true
				opts.ReviewRetriesSet = false
				builder := opts.Config.Runner.Agents["builder"]
				opts.Config.Runner.Agents["builder"] = []string{"missing-review-fix-agent"}
				if _, err := Run(ctx, opts); model.ExitCodeOf(err) != model.ExitGeneral || !strings.Contains(err.Error(), "missing-review-fix-agent") {
					t.Fatalf("review resume preflight: %v", err)
				}
				opts.Config.Runner.Agents["builder"] = builder
				steps = nil
				result, err = Run(ctx, opts)
				if err != nil || result.State.RunID == "" || result.State.ReviewRetries != 1 ||
					!slices.Equal(steps, []string{"review:2", "review_gate:1"}) {
					t.Fatalf("resume: %+v, steps %v (%v)", result.State, steps, err)
				}
				p = result.State.Phases[0]
			}
			if err != nil || p.Status != model.PhaseCompleted || p.ReviewVerdict != VerdictPass || p.ReviewCommit == "" || p.ReviewAttempts != 1 {
				t.Fatalf("completed phase: %+v (%v)", p, err)
			}
			if got := gitOK(t, opts.Root, "show", p.ReviewCommit+":review-fixed.txt"); got != "fixed" {
				t.Fatalf("review fix missing from commit: %q", got)
			}
			log, err := ReadPhaseLog(opts.Root, *result.State, p.Name)
			if err != nil || !strings.Contains(string(log), "review issue fixed") {
				t.Fatalf("implementation log missing fix output (%v)", err)
			}
			report, err := ReadReviews(opts.Root, *result.State, p.Name)
			if err != nil || !strings.Contains(string(report), "## Review round 1") ||
				!strings.Contains(string(report), "## Review round 2") || !strings.Contains(string(report), "fix the review issue") ||
				!strings.HasSuffix(string(report), "## Verdict\n\npass\n") {
				t.Fatalf("review report missing history or final verdict (%v)", err)
			}
		})
	}
}

func TestReviewFixStops(t *testing.T) {
	t.Parallel()
	for mode, kind := range map[string]string{"incomplete": model.FailureImplementIncomplete, "blocked": ""} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			opts, _ := fixture(t, true)
			opts.Phase = "01_alpha"
			setAgentsEnv(&opts.Config, "REIFU_HELPER_MODE", "review-loop", "REIFU_HELPER_FIX", mode)
			reviews := 0
			opts.EventSink = func(event model.RunEvent) {
				if event.Type == model.EventStepStarted && event.Step == reviewStep {
					reviews++
				}
			}
			result, err := Run(context.Background(), opts)
			if model.ExitCodeOf(err) != model.ExitDrift || result.State == nil {
				t.Fatalf("review fix: %+v (%v)", result.State, err)
			}
			p := result.State.Phases[0]
			if reviews != 1 || p.FailureKind != kind || p.ResumeStep != reviewStep || p.ReviewAttempts != 1 || p.ReviewCommit != "" {
				t.Fatalf("after %d reviews: %+v", reviews, p)
			}
			if mode == "blocked" && p.Status != model.PhaseBlocked {
				t.Fatalf("status = %q", p.Status)
			}
		})
	}
}

func TestReviewWithoutVerdictIsReturned(t *testing.T) {
	t.Parallel()
	opts, _ := fixture(t, true)
	opts.Phase = "01_alpha"
	setAgentsEnv(&opts.Config, "REIFU_HELPER_MODE", "review-loop", "REIFU_HELPER_VERDICT", "none")
	result, err := Run(context.Background(), opts)
	if err != nil || result.State.Phases[0].ReviewAttempts != 1 || result.State.Phases[0].Status != model.PhaseCompleted {
		t.Fatalf("review without a verdict: %+v (%v)", result.State, err)
	}
}

// Files edited by hand between a stop and --resume must pass the gate, even
// when no review fix ran.
func TestResumedReviewRunsGate(t *testing.T) {
	t.Parallel()
	for _, step := range []string{reviewStep, reviewCommitStep} {
		t.Run(step, func(t *testing.T) {
			t.Parallel()
			opts, _ := gateFixture(t, 0)
			put(t, opts.Root, "gate-ok", "ready\n")
			gitOK(t, opts.Root, "add", "gate-ok")
			gitOK(t, opts.Root, "commit", "-m", "prepare gate fixture")
			setAgentsEnv(&opts.Config, "REIFU_HELPER_MODE", "review-noop")
			opts.ReviewRetriesSet = true // No review fixes.
			if step == reviewStep {
				setAgentsEnv(&opts.Config, "REIFU_HELPER_VERDICT", "REIFU_REVIEW: fail")
			}
			reviewGates := 0
			opts.EventSink = func(event model.RunEvent) {
				if event.Type == model.EventStepStarted && event.Step == "review_gate" {
					reviewGates++
				}
			}
			ctx := context.Background()
			first, err := Run(ctx, opts)
			if first.State == nil || (err == nil) != (step == reviewCommitStep) || reviewGates != 0 {
				t.Fatalf("first run: %+v, %d review gates (%v)", first.State, reviewGates, err)
			}
			if step == reviewCommitStep {
				// Rebuild the checkpoint of a run that stopped before its review commit.
				e := execution{Options: opts, run: *first.State}
				p := &e.run.Phases[0]
				gitOK(t, opts.Root, "reset", "--hard", p.ReviewBase)
				p.Status, p.ResumeStep, p.ReviewCommit, p.CommitBase = model.PhaseFailed, reviewCommitStep, "", &p.ReviewBase
				if err := e.save(); err != nil {
					t.Fatal(err)
				}
			}
			setAgentsEnv(&opts.Config, "REIFU_HELPER_VERDICT", "")
			if err := os.Remove(filepath.Join(opts.Root, "gate-ok")); err != nil {
				t.Fatal(err)
			}
			head := gitOK(t, opts.Root, "rev-parse", "HEAD")
			opts.Phase, opts.Resume, opts.AllowDirty = "", true, true
			opts.ReviewRetriesSet = false
			second, err := Run(ctx, opts)
			var failed *GateFailedError
			if !errors.As(err, &failed) || reviewGates != 1 || second.State.Phases[0].ResumeStep != step ||
				gitOK(t, opts.Root, "rev-parse", "HEAD") != head {
				t.Fatalf("resume without a passing gate: %+v, %d review gates (%v)", second.State, reviewGates, err)
			}
			put(t, opts.Root, "gate-ok", "fixed by hand\n")
			third, err := Run(ctx, opts)
			if err != nil || reviewGates != 2 || third.State.Phases[0].Status != model.PhaseCompleted {
				t.Fatalf("resume with a passing gate: %+v, %d review gates (%v)", third.State, reviewGates, err)
			}
		})
	}
}

func TestResumeChecksSavedReviewSettings(t *testing.T) {
	t.Parallel()
	opts, _ := fixture(t, true)
	opts.Phase = "01_alpha"
	setAgentsEnv(&opts.Config, "REIFU_HELPER_VERDICT", "REIFU_REVIEW: fail")
	opts.ReviewRetriesSet = true
	first, err := Run(context.Background(), opts)
	if first.State == nil || err == nil {
		t.Fatalf("first run: %v", err)
	}
	e := execution{Options: opts, run: *first.State}
	opts.Phase, opts.Resume, opts.AllowDirty, opts.DryRun = "", true, true, true
	opts.ReviewRetriesSet = false
	// The saved zero wins over the configured value.
	retries := 5
	opts.Config.Runner.ReviewRetries, opts.Config.Runner.ReviewFix = &retries, true
	plan, err := Run(context.Background(), opts)
	if err != nil || plan.Plan.ReviewRetries != 0 || plan.Plan.ReviewFix {
		t.Fatalf("saved settings: %+v (%v)", plan.Plan, err)
	}
	e.run.ReviewRetries = 10
	if err := e.save(); err != nil {
		t.Fatal(err)
	}
	if _, err := Run(context.Background(), opts); model.ExitCodeOf(err) != model.ExitGeneral || !strings.Contains(err.Error(), "between 0 and 9") {
		t.Fatalf("out-of-range saved retries: %v", err)
	}
}

func TestInstructionsReferToCoreMD(t *testing.T) {
	if !strings.Contains(reviewReadOnlyInstruction, "`CORE.md`（ない場合は `AGENTS.md`）のテスト方針") {
		t.Fatalf("review instruction does not refer to CORE.md:\n%s", reviewReadOnlyInstruction)
	}
	for _, kind := range []lessonKind{codeLessons, specLessons} {
		if got := lessonQuality(kind); !strings.Contains(got, "CORE.md・AGENTS.md 等の単なる言い換え") {
			t.Fatalf("lesson instruction does not refer to CORE.md:\n%s", got)
		}
	}
}
