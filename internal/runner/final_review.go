package runner

import (
	"context"
	"errors"
	"fmt"

	"github.com/withnic/reifu/internal/fsx"
	"github.com/withnic/reifu/internal/model"
)

func (e *execution) reviewRun(ctx context.Context) error {
	before, err := snapshotWorktree(ctx, e.Root)
	if err != nil {
		return err
	}
	head, err := currentHead(ctx, e.Root)
	if err != nil {
		return err
	}
	reviewer, err := ResolveReviewer(e.Root, e.Config, e.run.Reviewer, true)
	if err != nil {
		return err
	}
	if e.agySettingsRel != "" && !reviewer.IsCustom && reviewer.Name == "agy" {
		reviewer = withAgySettings(reviewer, e.agySettingsRel)
	}
	// Reuse the arguments probed in preflight; the final review does not probe again.
	reviewer = withCodexScope(reviewer, e.codexScope)
	guide, err := readText(e.Root, reviewPrompt)
	if err != nil {
		return err
	}
	prompt := fmt.Sprintf("%s\n\nReview the combined changes between Git commits %s and %s. Check for inconsistencies across phases. Restrict review to this committed range.\n", guide, e.run.FinalReviewBase, head)
	dir := e.run.RunDir + "/final"
	if err := fsx.EnsureDirWithinRoot(e.Root, dir); err != nil {
		return err
	}
	report := dir + "/final_review.md"
	phase := model.PhaseRunRecord{Name: "final/review"}
	var output agentAnswer
	var log outputCapture
	_, agentErr := e.agentWithInstruction(ctx, len(e.run.Phases)-1, &phase, "final_review",
		reviewer, e.reviewPath, report, []byte(prompt), &log, reviewReadOnlyInstruction+e.codexScope.codexCacheNotice(reviewer), 1, &output)
	response := firstSet(output.response, output.text.String())
	verdict, reason := parseReviewVerdict(response)
	writeErr := fsx.WriteFileAtomic(e.Root, report, []byte(fmt.Sprintf("# Final review\n\nRange: %s..%s\n\n%s\n", e.run.FinalReviewBase, head, response)))
	after, fingerprintErr := snapshotWorktree(ctx, e.Root)
	reviewErr := errors.Join(agentErr, writeErr, fingerprintErr, checkBlocked(e.Root))
	if fingerprintErr == nil && (before.Head != after.Head || len(snapshotChanges(before, after)) > 0) {
		reviewErr = errors.Join(reviewErr, errors.New("Git worktree changed during final review"))
	}
	if reviewErr != nil {
		verdict = VerdictNone
	} else if verdict != VerdictPass {
		reviewErr = &ReviewFailedError{Verdict: verdict, Reason: reason, Report: report}
	}
	e.run.FinalReviewVerdict = verdict
	e.summary()
	if err := e.save(); err != nil {
		return errors.Join(reviewErr, err)
	}
	if reviewErr != nil {
		return &model.ExitError{Code: stepExitCode(reviewErr), Err: reviewErr}
	}
	return nil
}
