package runner

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/withnic/reifu/internal/model"
)

func TestShortErrorAndSanitizeState(t *testing.T) {
	t.Run("review failed omits reviewer body", func(t *testing.T) {
		orig := &model.ExitError{
			Code:  model.ExitDrift,
			Field: "01_alpha",
			Err: errors.Join(&ReviewFailedError{
				Verdict: VerdictFail,
				Reason:  "SECRET_REVIEW_BODY_MARKER",
				Report:  ".reifu/runs/r1/01_alpha_review.md",
			}),
		}
		short := ShortError(orig)
		if model.ExitCodeOf(short) != model.ExitDrift {
			t.Fatalf("exit code = %d, want %d", model.ExitCodeOf(short), model.ExitDrift)
		}
		if strings.Contains(short.Error(), "SECRET_REVIEW_BODY_MARKER") {
			t.Fatalf("ShortError leaked reviewer body: %q", short.Error())
		}
		if !strings.Contains(short.Error(), "01_alpha: the review did not pass (verdict: fail); see .reifu/runs/r1/01_alpha_review.md") {
			t.Fatalf("unexpected short error: %q", short.Error())
		}
	})

	t.Run("implement incomplete omits child response", func(t *testing.T) {
		orig := &model.ExitError{
			Code:  model.ExitDrift,
			Field: "01_alpha",
			Err:   &ImplementIncompleteError{Reason: "SECRET_IMPL_MARKER", Log: ".reifu/runs/r1/01_alpha_implement.log"},
		}
		short := ShortError(orig)
		if model.ExitCodeOf(short) != model.ExitDrift {
			t.Fatalf("exit code = %d, want %d", model.ExitCodeOf(short), model.ExitDrift)
		}
		if strings.Contains(short.Error(), "SECRET_IMPL_MARKER") {
			t.Fatalf("ShortError leaked implementer body: %q", short.Error())
		}
		if !strings.Contains(short.Error(), ".reifu/runs/r1/01_alpha_implement.log") {
			t.Fatalf("missing log path: %q", short.Error())
		}
	})

	t.Run("agentResultError omits claude and agy child lines", func(t *testing.T) {
		for _, tc := range []struct {
			agent, status, want string
		}{
			{"claude", "error_max_turns", `claude reported "error_max_turns"`},
			{"agy", "FAILED", `agy reported status "FAILED"`},
		} {
			inner := fmt.Errorf("implement with %q in %q: %w", tc.agent, "/proj", &agentResultError{
				Agent: tc.agent, Status: tc.status, Detail: "CHILD_RESULT_MARKER",
			})
			orig := &model.ExitError{Code: model.ExitDrift, Field: "01_alpha", Err: errors.Join(inner)}
			if !strings.Contains(orig.Error(), "CHILD_RESULT_MARKER") {
				t.Fatalf("original error should keep detail: %q", orig.Error())
			}
			short := ShortError(orig)
			if model.ExitCodeOf(short) != model.ExitDrift {
				t.Fatalf("exit code = %d, want %d", model.ExitCodeOf(short), model.ExitDrift)
			}
			if strings.Contains(short.Error(), "CHILD_RESULT_MARKER") {
				t.Fatalf("ShortError leaked child line: %q", short.Error())
			}
			if !strings.Contains(short.Error(), tc.want) {
				t.Fatalf("ShortError = %q, want substring %q", short.Error(), tc.want)
			}
		}
	})

	t.Run("SanitizeStateForDisplay copies and leaves persisted state intact", func(t *testing.T) {
		reviewErr := &ReviewFailedError{
			Verdict: VerdictFail,
			Reason:  "REVIEW_SECRET_MARKER",
			Report:  ".reifu/runs/r1/01_alpha_review.md",
		}
		orig := model.RunState{
			RunID:  "r1",
			RunDir: ".reifu/runs/r1",
			Phases: []model.PhaseRunRecord{
				{
					Name:          "01_alpha",
					Status:        model.PhaseFailed,
					FailureKind:   model.FailureReviewFailed,
					ReviewVerdict: VerdictFail,
					ReviewReport:  ".reifu/runs/r1/01_alpha_review.md",
					Error:         reviewErr.Error(),
				},
				{
					Name:         "02_beta",
					Status:       model.PhaseFailed,
					FailureKind:  model.FailureUsageLimit,
					LimitAgent:   "codex",
					LimitMessage: "USAGE_LIMIT_RAW_LINE_MARKER",
					Error:        `implement with "codex" in "/proj": codex hit its usage limit; the reset time is unknown`,
				},
				{
					Name:   "03_gamma",
					Status: model.PhaseFailed,
					Error:  `implement with "claude" in "/proj": claude reported "error": CLAUDE_SECRET_LINE`,
				},
			},
		}
		runErr := &model.ExitError{Code: model.ExitDrift, Field: "01_alpha", Err: reviewErr}
		display := SanitizeStateForDisplay(orig, runErr)

		// Original (persisted) state must retain full details.
		if !strings.Contains(orig.Phases[0].Error, "REVIEW_SECRET_MARKER") {
			t.Fatalf("original review error mutated: %q", orig.Phases[0].Error)
		}
		if orig.Phases[1].LimitMessage != "USAGE_LIMIT_RAW_LINE_MARKER" {
			t.Fatalf("original limit message mutated: %q", orig.Phases[1].LimitMessage)
		}
		if !strings.Contains(orig.Phases[2].Error, "CLAUDE_SECRET_LINE") {
			t.Fatalf("original claude error mutated: %q", orig.Phases[2].Error)
		}

		// Display copy must omit child text while keeping short reasons.
		if strings.Contains(display.Phases[0].Error, "REVIEW_SECRET_MARKER") || !strings.Contains(display.Phases[0].Error, "01_alpha_review.md") {
			t.Fatalf("display review error = %q", display.Phases[0].Error)
		}
		if display.Phases[1].LimitMessage != "" {
			t.Fatalf("display limit message = %q, want empty", display.Phases[1].LimitMessage)
		}
		if strings.Contains(display.Phases[2].Error, "CLAUDE_SECRET_LINE") || !strings.Contains(display.Phases[2].Error, `claude reported "error"`) {
			t.Fatalf("display claude error = %q", display.Phases[2].Error)
		}
	})
}
