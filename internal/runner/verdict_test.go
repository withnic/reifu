package runner

import (
	"context"
	"errors"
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
	for _, tc := range []struct {
		name, verdict, want string
	}{
		{"fail", "Phase 3 は未完了です。\r\nREIFU_REVIEW: fail", VerdictFail},
		{"no verdict", "直しました。", VerdictNone},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opts, progress := fixture(t, true)
			t.Setenv("REIFU_HELPER_VERDICT", tc.verdict)
			var events []model.RunEvent
			opts.EventSink = func(event model.RunEvent) { events = append(events, event) }
			first, err := Run(context.Background(), opts)
			var failed *ReviewFailedError
			if model.ExitCodeOf(err) != model.ExitDrift || !errors.As(err, &failed) || first.State == nil {
				t.Fatalf("run: %v\n%s", err, progress)
			}
			p := first.State.Phases[0]
			if p.Status != model.PhaseFailed || p.ResumeStep != reviewStep || p.FailureKind != model.FailureReviewFailed ||
				p.ReviewVerdict != tc.want || p.ReviewCommit != "" || len(first.State.Phases) != 2 || first.State.Phases[1].Status != model.PhasePending {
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
			t.Setenv("REIFU_HELPER_VERDICT", "")
			opts.Resume, opts.AllowDirty = true, true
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
	opts, progress := fixture(t, true)
	opts.Phase = "01_alpha"
	t.Setenv("REIFU_HELPER_IMPLEMENT_REPORT", "画面が残っています。\nREIFU_IMPLEMENT: incomplete")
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
