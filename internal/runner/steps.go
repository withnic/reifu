package runner

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/withnic/reifu/internal/fsx"
	"github.com/withnic/reifu/internal/model"
	"github.com/withnic/reifu/internal/sysenv"
)

func markdownLink(name string) string {
	return url.PathEscape(name)
}

func resumeStep(p model.PhaseRunRecord) string {
	if p.ResumeStep != "" {
		return p.ResumeStep
	}
	switch p.Status {
	case model.PhaseImplemented, model.PhaseReviewing:
		return reviewStep
	default:
		return implementStep
	}
}

func (e *execution) executePhase(ctx context.Context, i int, p *model.PhaseRunRecord) error {
	step := resumeStep(*p)
	switch step {
	case implementStep, implementCommitStep, reviewStep, reviewCommitStep:
	default:
		return fmt.Errorf("invalid resume step %q for %q", step, p.Name)
	}
	start := time.Now()
	event := e.phaseEvent(model.EventPhaseStarted, i, p)
	event.Step = step
	e.emit(event)
	if !e.NoHooks && step == implementStep && e.Config.Runner.Hooks != nil && len(e.Config.Runner.Hooks.BeforePhase) > 0 {
		logRel := e.run.RunDir + "/" + p.Name + "_" + hookBeforePhase + ".log"
		if err := e.runHookCommands(ctx, hookBeforePhase, e.Config.Runner.Hooks.BeforePhase, logRel, p.Name, i+1); err != nil {
			p.DurationMS += time.Since(start).Milliseconds()
			return e.fail(ctx, i, p, err)
		}
	}
	if err := e.runPhase(ctx, i, p, step, start); err != nil {
		p.DurationMS += time.Since(start).Milliseconds()
		return e.fail(ctx, i, p, err)
	}
	p.DurationMS += time.Since(start).Milliseconds()
	p.Status, p.ResumeStep, p.Error = model.PhaseCompleted, "", ""
	p.FailureWorktree = nil
	applyLimit(p, nil)
	if err := e.save(); err != nil {
		return err
	}
	if !e.NoHooks && e.Config.Runner.Hooks != nil && len(e.Config.Runner.Hooks.AfterPhase) > 0 {
		logRel := e.run.RunDir + "/" + p.Name + "_" + hookAfterPhase + ".log"
		if err := e.runHookCommands(ctx, hookAfterPhase, e.Config.Runner.Hooks.AfterPhase, logRel, p.Name, i+1); err != nil {
			return e.fail(ctx, i, p, err)
		}
	}
	event = e.phaseEvent(model.EventPhaseCompleted, i, p)
	event.Status, event.ElapsedMS = p.Status, p.DurationMS
	e.emit(event)
	return nil
}

func (e *execution) transition(p *model.PhaseRunRecord, status model.PhaseStatus, step string) error {
	p.Status, p.ResumeStep, p.Error = status, step, ""
	applyLimit(p, nil)
	return e.save()
}

func (e *execution) runPhase(ctx context.Context, i int, p *model.PhaseRunRecord, step string, started time.Time) error {
	noReview := e.run.NoReview || p.ReviewMode == "none"
	if err := ctx.Err(); err != nil {
		return err
	}
	// The implementer's review mode request lives in memory until it is
	// decided; a resumed implement_commit has none (spec 037 §2.4).
	var reviewRequest *reviewModeRequest
	if step == implementStep {
		p.Agent = e.implementer.Name
		if e.gitRepo && p.BaseCommit == "" {
			head, err := currentHead(ctx, e.Root)
			if err != nil {
				return err
			}
			p.BaseCommit = head
		}
		if err := e.transition(p, model.PhaseImplementing, implementStep); err != nil {
			return err
		}
		request, err := e.implement(ctx, i, p)
		if err != nil {
			return err
		}
		reviewRequest = request
		step = implementCommitStep
		if err := e.beforeCommit(ctx, p, model.PhaseImplementing, step); err != nil {
			return err
		}
	}
	if step == implementCommitStep {
		if err := e.passGate(ctx, i, p, implementStep, e.implementer, e.implementPath); err != nil {
			return err
		}
		if err := e.scanBeforeCommit(ctx, i, p, implementCommitStep); err != nil {
			return err
		}
		// Decide before the ledger: an adopted none puts it in this commit.
		if err := e.applyReviewModeRequest(ctx, p, reviewRequest); err != nil {
			return err
		}
		noReview = e.run.NoReview || p.ReviewMode == "none"
		if noReview {
			// The implementation commit is the phase's last commit.
			if err := e.recordCompleted(p); err != nil {
				return err
			}
		}
		if !e.run.NoCommit {
			sha, err := e.commit(ctx, p, "feat(phase): complete "+p.Name)
			if err != nil {
				return err
			}
			if sha == "" {
				sha, err = e.headIfAdvanced(ctx, p.BaseCommit)
				if err != nil {
					return err
				}
			}
			p.ImplementCommit = sha
			p.CommitBase = nil
		}
		e.banner(i, p, implementStep, e.implementer, "completed", p.ImplementCommit, p.ImplementLog, time.Since(started))
		step = reviewStep
		if err := e.transition(p, model.PhaseImplemented, step); err != nil {
			return err
		}
		e.stepCompleted(i, p, implementStep, e.implementer.Name, p.ImplementCommit, p.ImplementLog, time.Since(started))
	}
	if noReview {
		return nil
	}
	reviewStarted := time.Now()
	if step == reviewStep {
		if e.gitRepo && p.ReviewBase == "" {
			head, err := currentHead(ctx, e.Root)
			if err != nil {
				return err
			}
			p.ReviewBase = head
		}
		if err := e.transition(p, model.PhaseReviewing, reviewStep); err != nil {
			return err
		}
		if err := e.reviewLoop(ctx, i, p); err != nil {
			return err
		}
	}
	if !e.run.ReviewFix {
		// A resumed review_commit needs this too: files may have been edited by hand.
		if err := e.verifyReview(ctx, i, p); err != nil {
			return err
		}
	}
	if step == reviewStep {
		if err := e.beforeCommit(ctx, p, model.PhaseReviewing, reviewCommitStep); err != nil {
			return err
		}
	}
	if e.run.ReviewFix {
		if err := e.passGate(ctx, i, p, reviewStep, e.reviewer, e.reviewPath); err != nil {
			return err
		}
	}
	if err := e.scanBeforeCommit(ctx, i, p, reviewCommitStep); err != nil {
		return err
	}
	// Include the ledger update in the review commit, the phase's last commit.
	if err := e.recordCompleted(p); err != nil {
		return err
	}
	if !e.run.NoCommit {
		sha, err := e.commit(ctx, p, "fix(review): address review for "+p.Name)
		if err != nil {
			return err
		}
		if sha == "" {
			sha, err = e.headIfAdvanced(ctx, p.ReviewBase)
			if err != nil {
				return err
			}
		}
		p.ReviewCommit = sha
		p.CommitBase = nil
	}
	e.banner(i, p, reviewStep, e.reviewer, "completed", p.ReviewCommit, p.ReviewReport, time.Since(reviewStarted))
	e.stepCompleted(i, p, reviewStep, e.reviewer.Name, p.ReviewCommit, p.ReviewReport, time.Since(reviewStarted))
	return nil
}

// verifyReview runs the gate when anything changed since the review started.
// It asks for no fixes, so the verdict still applies to what is committed.
func (e *execution) verifyReview(ctx context.Context, i int, p *model.PhaseRunRecord) error {
	if len(e.phaseGateSteps(p)) == 0 {
		return nil
	}
	if e.gitRepo && p.ReviewAttempts == 0 {
		changes, err := e.stat(ctx, p.ReviewBase)
		if err != nil {
			return err
		}
		if changes == "" {
			return nil
		}
	}
	failure, err := e.runGate(ctx, i, p, reviewStep+"_gate", 0)
	if err != nil {
		return err
	}
	if failure != nil {
		p.GateCommand = failure.command
		return &GateFailedError{Command: failure.command, Detail: failure.detail}
	}
	p.GateCommand = ""
	return nil
}

// recordCompleted writes the phase to the ledger as completed by this run.
// A resumed step whose entry is already written leaves the ledger untouched.
func (e *execution) recordCompleted(p *model.PhaseRunRecord) error {
	ledger, existed, err := ledgerForWrite(e.Root, e.Diagnostics)
	if err != nil {
		return err
	}
	if existed {
		if _, entry, ok := ledgerEntry(ledger, p.Name); ok && entry.Status == model.LedgerCompleted &&
			entry.Source == model.LedgerSourceRun && entry.RunID == e.run.RunID {
			return nil
		}
	}
	setLedgerEntry(ledger, p.Name, model.PhaseLedgerEntry{
		Status: model.LedgerCompleted, At: time.Now(), Source: model.LedgerSourceRun, RunID: e.run.RunID,
	})
	if err := writeLedger(e.Root, ledger); err != nil {
		return err
	}
	e.ledger = ledger
	return nil
}

func (e *execution) stepCompleted(i int, p *model.PhaseRunRecord, step, agent, sha, path string, elapsed time.Duration) {
	if sha != "" {
		event := e.phaseEvent(model.EventCommit, i, p)
		event.Step, event.Commit = step, sha
		e.emit(event)
	}
	event := e.phaseEvent(model.EventStepCompleted, i, p)
	event.Step, event.Agent, event.Commit, event.Path, event.ElapsedMS = step, agent, sha, path, elapsed.Milliseconds()
	event.Attempt = reviewAttempt(p, step)
	e.emit(event)
}

func (e *execution) beforeCommit(ctx context.Context, p *model.PhaseRunRecord, status model.PhaseStatus, step string) error {
	if !e.run.NoCommit {
		head, err := currentHead(ctx, e.Root)
		if err != nil {
			return err
		}
		p.CommitBase = &head
	}
	return e.transition(p, status, step)
}

func (e *execution) commit(ctx context.Context, p *model.PhaseRunRecord, message string) (string, error) {
	if p.CommitBase != nil {
		head, err := currentHead(ctx, e.Root)
		if err != nil {
			return "", err
		}
		if head != *p.CommitBase {
			// A prior command may have committed before its result was persisted.
			// Only reuse HEAD when its parent and subject match this checkpoint.
			if head == "" {
				return "", fmt.Errorf("Git HEAD disappeared while committing %q", p.Name)
			}
			details, err := git(ctx, e.Root, "show", "-s", "--format=%P%x00%s", "HEAD")
			if err != nil {
				return "", err
			}
			if details != *p.CommitBase+"\x00"+message {
				return "", fmt.Errorf("Git HEAD changed since the commit checkpoint for %q", p.Name)
			}
			return HeadShortSHA(ctx, e.Root)
		}
	}
	return CommitAll(ctx, e.Root, message)
}

const emptyGitTree = "4b825dc642cb6eb9a060e54bf8d69288fbee4904"

func (e *execution) headIfAdvanced(ctx context.Context, base string) (string, error) {
	if !e.gitRepo {
		return "", nil
	}
	head, err := currentHead(ctx, e.Root)
	if err != nil || head == "" || head == base {
		return "", err
	}
	return HeadShortSHA(ctx, e.Root)
}

func (e *execution) stat(ctx context.Context, base string) (string, error) {
	if !e.gitRepo {
		return "", nil
	}
	head, err := currentHead(ctx, e.Root)
	if err != nil {
		return "", err
	}
	if base != "" {
		return worktreeStat(ctx, e.Root, base)
	}
	if head != "" {
		return worktreeStat(ctx, e.Root, emptyGitTree)
	}
	return worktreeStat(ctx, e.Root, "")
}

// implement runs the implementer and returns its review mode request, if any.
func (e *execution) implement(ctx context.Context, i int, p *model.PhaseRunRecord) (*reviewModeRequest, error) {
	prompt, err := readText(e.Root, p.File)
	if err != nil {
		return nil, err
	}
	path, err := projectPath(e.Root, p.ImplementLog)
	if err != nil {
		return nil, err
	}
	if info, err := os.Lstat(path); err == nil {
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("append log %q: target must be a regular file", path)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	log, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644)
	if err != nil {
		return nil, err
	}
	_, err = fmt.Fprintf(log, "[%s] %s (%s)\n", time.Now().UTC().Format(time.RFC3339), p.File, e.implementer.Name)
	var hasOutput bool
	capture := &outputCapture{}
	var answer agentAnswer
	if err == nil {
		hasOutput, err = e.agentWithAnswer(ctx, i, p, implementStep, e.implementer, e.implementPath, p.ImplementLog, prompt, io.MultiWriter(log, capture), &answer)
	}
	if err := errors.Join(checkBlocked(e.Root), err, log.Close()); err != nil {
		return nil, err
	}
	if incomplete, reason := reportsIncomplete(capture.String()); incomplete {
		return nil, &ImplementIncompleteError{Reason: reason, Log: p.ImplementLog}
	}
	p.ImplementDiff, err = e.stat(ctx, p.BaseCommit)
	if err != nil {
		return nil, err
	}
	if e.gitRepo && strings.TrimSpace(p.ImplementDiff) == "" && !hasOutput {
		advanced, headErr := e.headIfAdvanced(ctx, p.BaseCommit)
		if headErr != nil {
			return nil, headErr
		}
		if advanced == "" {
			return nil, fmt.Errorf("%s with %q in %q: agent exited 0 with no repository changes and no output", implementStep, e.implementer.Name, e.Root)
		}
	}
	if e.run.NoReview {
		return nil, nil
	}
	// Only the agent's own answer: codex echoes the prompt to stderr.
	request, found := parseReviewModeRequest(firstSet(answer.response, answer.text.String()))
	if !found {
		return nil, nil
	}
	return &request, nil
}

func reviewAttempt(p *model.PhaseRunRecord, step string) int {
	switch step {
	case reviewStep:
		return p.ReviewAttempts + 1
	case reviewFixStep:
		return p.ReviewAttempts
	default:
		return 0
	}
}

func (e *execution) reviewLoop(ctx context.Context, i int, p *model.PhaseRunRecord) error {
	retries := e.run.ReviewRetries
	if p.ReviewMode == "light" {
		retries = min(retries, 1)
	}
	for {
		start := time.Now()
		output, verdictErr, err := e.review(ctx, i, p)
		if err != nil {
			return err
		}
		if verdictErr == nil {
			return nil
		}
		e.stepCompleted(i, p, reviewStep, e.reviewer.Name, "", p.ReviewReport, time.Since(start))
		if e.run.ReviewFix || p.ReviewAttempts >= retries {
			return verdictErr
		}
		p.ReviewAttempts++
		if err := e.save(); err != nil {
			return err
		}
		start = time.Now()
		if err := e.fixReview(ctx, i, p, output, retries); err != nil {
			return err
		}
		e.stepCompleted(i, p, reviewFixStep, e.implementer.Name, "", p.ImplementLog, time.Since(start))
		if err := e.passGate(ctx, i, p, reviewFixStep, e.implementer, e.implementPath); err != nil {
			return err
		}
	}
}

// reviewFeedbackBytes bounds the tail of a review report attached to retry
// prompts (spec 049).
const reviewFeedbackBytes = 8 << 10

func (e *execution) fixReview(ctx context.Context, i int, p *model.PhaseRunRecord, output []byte, retries int) error {
	prompt, err := readText(e.Root, p.File)
	if err != nil {
		return err
	}
	prompt = fmt.Appendf(prompt, "\n\n---\n\n## レビュー差し戻し（%d / %d 回目）\n\n", p.ReviewAttempts, e.run.ReviewRetries)
	prompt = append(prompt, "以下のレビュー指摘を確認し、必要な修正を行ってください。テストの削除・緩和・スキップは禁止です。\n\n### レビュー出力（末尾）\n\n"...)
	prompt = append(prompt, lastBytes(output, reviewFeedbackBytes)...)
	log, err := e.openPhaseLog(p)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(log, "[%s] %s %d/%d (%s)\n", time.Now().UTC().Format(time.RFC3339), reviewFixStep, p.ReviewAttempts, retries, e.implementer.Name)
	capture := &outputCapture{}
	if err == nil {
		_, err = e.agent(ctx, i, p, reviewFixStep, e.implementer, e.implementPath, p.ImplementLog, prompt, io.MultiWriter(log, capture))
	}
	if err := errors.Join(checkBlocked(e.Root), err, log.Close()); err != nil {
		return err
	}
	if incomplete, reason := reportsIncomplete(capture.String()); incomplete {
		return &ImplementIncompleteError{Reason: reason, Log: p.ImplementLog}
	}
	return nil
}

func (e *execution) review(ctx context.Context, i int, p *model.PhaseRunRecord) ([]byte, *ReviewFailedError, error) {
	prompt := []byte("Review the main changes in the diff and the exit criteria in the phase file. Report any unmet criteria or defects in the diff. Reuse verification already completed by the runner's gate.")
	if p.ReviewMode != "light" {
		guide, err := readText(e.Root, reviewPrompt)
		if err != nil {
			return nil, nil, err
		}
		prompt = guide
	}
	prior, err := readText(e.Root, p.ReviewReport)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, nil, err
	}
	metadata := fmt.Sprintf("# Phase %s\n\nFile: %s\n\nAgent: %s\n\nImplementation commit: %s\n\n## Implementation diff stat\n\n%s\n",
		p.Name, p.File, firstSet(p.Agent, e.run.Agent), firstSet(p.ImplementCommit, "(none)"), p.ImplementDiff)
	header := metadata
	if p.ReviewAttempts > 0 {
		// The fixes are committed only after a pass, so the commit above lacks them.
		changes, err := e.stat(ctx, p.ReviewBase)
		if err != nil {
			return nil, nil, err
		}
		header += fmt.Sprintf("\n## Review fix diff stat (attempt %d, includes uncommitted changes)\n\n%s\n", p.ReviewAttempts, changes)
	}
	header += e.gatePassedHeader(p)
	input := append([]byte(header+"\n---\n\n"), bytes.TrimRight(prompt, "\n")...)
	var output bytes.Buffer
	_, agentErr := e.agent(ctx, i, p, reviewStep, e.reviewer, e.reviewPath, p.ReviewReport, input, &output)
	blockedErr := checkBlocked(e.Root)
	// A step timeout does not cancel the parent context. On interruption preserve
	// the output even if Git can no longer provide a diff.
	stat, statErr := e.stat(ctx, p.ReviewBase)
	var report strings.Builder
	if len(prior) == 0 {
		report.WriteString(metadata)
	} else {
		// Demote the previous final verdict into its round's history.
		if at := bytes.LastIndex(prior, []byte("\n## Verdict\n\n")); at >= 0 {
			report.Write(prior[:at])
			report.WriteString("\n#")
			report.Write(prior[at+1:])
		} else {
			report.Write(prior)
		}
	}
	fmt.Fprintf(&report, "\n## Review round %d\n\n### Reviewer output (%s)\n\n%s\n\n### Review diff stat\n\n%s\n",
		reviewAttempt(p, reviewStep), e.reviewer.Name, output.String(), stat)
	if err := errors.Join(blockedErr, agentErr, statErr); err != nil {
		fmt.Fprintf(&report, "\n## Step error\n\n%s\n", err)
	}
	var verdictErr *ReviewFailedError
	if errors.Join(blockedErr, agentErr, statErr) == nil {
		verdict, reason := parseReviewVerdict(output.String())
		p.ReviewVerdict = verdict
		fmt.Fprintf(&report, "\n## Verdict\n\n%s\n", verdict)
		if verdict != VerdictPass {
			verdictErr = &ReviewFailedError{Verdict: verdict, Reason: reason, Report: p.ReviewReport}
		}
	}
	saveErr := fsx.WriteFileAtomic(e.Root, p.ReviewReport, []byte(report.String()))
	return output.Bytes(), verdictErr, errors.Join(blockedErr, agentErr, statErr, saveErr)
}

func (e *execution) banner(i int, p *model.PhaseRunRecord, step string, a AgentCommand, event, sha, path string, elapsed time.Duration) {
	fmt.Fprintf(e.Progress, "[%s] [%d/%d] %s %s (%s: %s, commit %s, elapsed %s) %s\n",
		time.Now().Format("15:04:05"), i+1, len(e.run.Phases), event, p.Name, step, a.Name, firstSet(sha, "-"),
		elapsed.Round(time.Millisecond), path)
}

func (e *execution) agent(ctx context.Context, i int, p *model.PhaseRunRecord, step string, a AgentCommand, executable, path string, prompt []byte, log io.Writer) (bool, error) {
	return e.agentWithAnswer(ctx, i, p, step, a, executable, path, prompt, log, nil)
}

// agentWithAnswer is agent with a non-nil answer receiving the agent's own text.
func (e *execution) agentWithAnswer(ctx context.Context, i int, p *model.PhaseRunRecord, step string, a AgentCommand, executable, path string, prompt []byte, log io.Writer, answer *agentAnswer) (bool, error) {
	instruction := ""
	if step == implementStep || step == reviewFixStep {
		instruction = implementReportInstruction
	}
	if step == implementStep && !e.run.NoReview {
		instruction = reviewModeInstruction(p.ReviewMode, p.ReviewModeLocked, e.run.NoCommit,
			e.Config.Workflow.EffectiveReviewDowngradeMaxLines()) + instruction
	}
	if step == implementStep {
		prompt = bytes.TrimRight(prompt, "\n")
	}
	if step == reviewStep {
		instruction = reviewReadOnlyInstruction
		if e.run.ReviewFix {
			instruction = reviewVerdictInstruction
		} else {
			instruction += e.gateVerifiedReviewNotice(p)
		}
		instruction += e.codexScope.codexCacheNotice(a)
	}
	// Gate-fix retries fix a concrete gate failure log and can run up to 9
	// times, so skip re-attaching review lessons on those steps (spec 049).
	if !strings.HasSuffix(step, "_gate_fix") {
		var err error
		prompt, err = e.withLessons(codeLessons, prompt, step == reviewFixStep || (step == reviewStep && e.run.ReviewFix))
		if err != nil {
			return false, err
		}
	}
	// Every phase step (implement, review, review_fix and their gate fixes)
	// comes through here and runs at the phase's test size (spec 043 §2.6).
	instruction = e.testSizeInstruction(p) + instruction
	return e.agentWithEnv(ctx, i, p, step, a, executable, path, prompt, log, instruction, reviewAttempt(p, step), answer, p.EffectiveTestSize())
}

// gatePassedHeader summarizes the gate commands reifu already ran and passed
// for this phase before handing off to the reviewer (spec 048 §2.3).
func (e *execution) gatePassedHeader(p *model.PhaseRunRecord) string {
	steps := e.phaseGateSteps(p)
	if len(steps) == 0 {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "\n## Gate verification already passed\n\nreifu already ran and passed the following gate commands on the current changes (test size: %s):\n", p.EffectiveTestSize())
	for _, step := range steps {
		fmt.Fprintf(&b, "- `%s`\n", model.CommandLine(step))
	}
	return b.String()
}

// gateVerifiedReviewNotice instructs the read-only reviewer not to re-run
// commands that the runner's gate already verified (spec 048 §2.3).
func (e *execution) gateVerifiedReviewNotice(p *model.PhaseRunRecord) string {
	if len(e.phaseGateSteps(p)) == 0 {
		return ""
	}
	_, sized, _ := model.ResolveTestSize(e.gate.TestSizes, p.EffectiveTestSize())
	if len(sized) > 0 {
		return "\n直前の実装・修正に対し、reifu のゲートが上記のコマンド（リンターおよびこのフェーズの大きさのテスト）を通過済みです。指摘のみモードではこれらを再実行せず、差分・仕様整合性・セキュリティ・テストの妥当性の確認に集中してください（ゲート対象外の個別テストだけ必要時に実行可）。\n"
	}
	return "\n直前の実装・修正に対し、reifu のゲートが上記のコマンドを通過済みです。指摘のみモードでは通過済みのコマンドを再実行しないでください（テストがゲート対象外の場合は必要に応じ変更範囲のテストのみ確認してください）。\n"
}

// testSizeInstruction tells the phase's agents its test size (spec 043 §2.6),
// only when it is not full and test sizes are configured.
func (e *execution) testSizeInstruction(p *model.PhaseRunRecord) string {
	size := p.EffectiveTestSize()
	verifySizes, gateSizes := e.Config.Workflow.TestSizes, e.gate.TestSizes
	if size == model.TestSizeFull || (len(verifySizes) == 0 && len(gateSizes) == 0) {
		return ""
	}
	verify := "`reifu hook verify` は `workflow.verify_steps` だけを回します。"
	if name, _, _ := model.ResolveTestSize(verifySizes, size); name != "" {
		verify = fmt.Sprintf("`reifu hook verify` は `workflow.verify_steps` と `workflow.test_sizes` の `%s` のコマンドを回します。", name)
	}
	gate := ""
	if _, steps, _ := model.ResolveTestSize(gateSizes, size); len(steps) > 0 {
		commands := make([]string, len(steps))
		for i, step := range steps {
			commands[i] = model.CommandLine(step)
		}
		gate = fmt.Sprintf("ゲートは `gate_steps` のあとに `%s` を回します。", strings.Join(commands, "; "))
	}
	return fmt.Sprintf(`

---

## このフェーズのテストの大きさ（reifu）

このフェーズの大きさは `+"`%s`"+` です。%s%s
自分で回すテストも、変えた範囲の `+"`%s`"+` までにしてください。このフェーズで書く・変える、それより大きいテストがあれば、そのテストだけを回してください。
全体のテストは、フェーズ計画の最後のフェーズで reifu が回します。
`, size, verify, gate, size)
}

// agentAnswer separates what the agent itself wrote from the combined log,
// which can also hold an echoed prompt and tool output (codex writes both to
// stderr).
type agentAnswer struct {
	text     outputCapture
	response string
}

// agentWithInstruction appends instruction after the per-agent additions. A
// non-nil answer receives the agent's own text.
func (e *execution) agentWithInstruction(ctx context.Context, i int, p *model.PhaseRunRecord, step string, a AgentCommand, executable, path string, prompt []byte, log io.Writer, instruction string, attempt int, answer *agentAnswer) (bool, error) {
	return e.agentWithEnv(ctx, i, p, step, a, executable, path, prompt, log, instruction, attempt, answer, "")
}

// agentWithEnv is agentWithInstruction with REIFU_TEST_SIZE=testSize in the
// agent's environment; an empty testSize only drops an inherited value.
func (e *execution) agentWithEnv(ctx context.Context, i int, p *model.PhaseRunRecord, step string, a AgentCommand, executable, path string, prompt []byte, log io.Writer, instruction string, attempt int, answer *agentAnswer, testSize string) (bool, error) {
	prompt = bytes.TrimPrefix(prompt, []byte{0xef, 0xbb, 0xbf})
	if !a.IsCustom {
		prompt = withPromptAddition(prompt, a.Name, e.promptAdditions[a.Name])
	}
	prompt = append(prompt, instruction...)
	promptBytes := int64(len(prompt))
	if p != nil {
		p.PromptBytes += promptBytes
		p.AgentCalls++
	}
	e.warnReadOnlyCaches(a)
	var cmdArgs []string
	var stdin io.Reader
	if usesPromptArg(a.Argv) {
		var err error
		cmdArgs, err = e.buildPromptArgs(executable, a.Argv[1:], p.Name, step, prompt)
		if err != nil {
			return false, fmt.Errorf("%s with %q in %q: %w", step, a.Name, e.Root, err)
		}
	} else {
		cmdArgs = a.Argv[1:]
		stdin = bytes.NewReader(prompt)
	}
	parent := ctx
	if e.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, e.Timeout)
		defer cancel()
	}
	event := e.phaseEvent(model.EventStepStarted, i, p)
	event.Step, event.Agent, event.Path = step, a.Name, path
	event.Attempt = attempt
	event.PromptBytes = promptBytes
	if a.IsCustom {
		event.Warning = fmt.Sprintf("executing custom agent %q: %q", a.Name, a.Argv)
		fmt.Fprintf(e.Progress, "warning: %s\n", event.Warning)
	}
	e.banner(i, p, step, a, "starting", "", path, 0)
	e.emit(event)
	start := time.Now()
	stream := &agentStream{out: log, last: start, first: true}
	if e.EventSink == nil {
		stream.out = io.MultiWriter(log, e.Progress)
	} else {
		stream.onText = func(text string) {
			event := e.phaseEvent(model.EventLog, i, p)
			event.Step, event.Agent, event.Text = step, a.Name, text
			event.Attempt = attempt
			e.emit(event)
		}
	}
	done := make(chan struct{})
	heartbeatDone := make(chan struct{})
	go func() {
		defer close(heartbeatDone)
		timer := time.NewTimer(e.HeartbeatInterval)
		defer timer.Stop()
		for {
			select {
			case <-done:
				return
			case <-timer.C:
				stream.mu.Lock()
				now := time.Now()
				idle := now.Sub(stream.last)
				if idle >= e.HeartbeatInterval {
					if e.EventSink == nil {
						fmt.Fprintf(e.Progress, "[%s]   ... running [%d/%d] %s (%s: %s, elapsed %s)\n",
							now.Format("15:04:05"), i+1, len(e.run.Phases), p.Name, step, a.Name, now.Sub(start).Round(time.Millisecond))
					} else {
						event := e.phaseEvent(model.EventHeartbeat, i, p)
						event.Step, event.Agent, event.ElapsedMS = step, a.Name, now.Sub(start).Milliseconds()
						event.Attempt = attempt
						e.emit(event)
					}
					stream.last = now
					idle = 0
				}
				stream.mu.Unlock()
				timer.Reset(e.HeartbeatInterval - idle)
			}
		}
	}()
	cmd := exec.CommandContext(ctx, executable, cmdArgs...)
	cmd.Dir = e.Root
	cmd.Env = withTestSize(agentEnvironment(cmd), testSize)
	cmd.Stdin = stdin
	var parser outputParser
	tail := &tailBuffer{}
	var claudeStderr tailBuffer
	var readable io.Writer = stream
	if answer != nil {
		readable = io.MultiWriter(stream, &answer.text)
	}
	if agyMode := detectAgyOutputMode(a); agyMode != agyOutputText {
		parser = newAgyOutputParser(agyMode, step, a.Name, readable)
	} else if usesClaudeStream(a) {
		parser = newClaudeOutputParser(step, a, readable)
	}
	if parser != nil {
		cmd.Stdout = io.MultiWriter(parser, tail)
		cmd.Stderr = io.MultiWriter(stream, tail)
		if usesClaudeStream(a) {
			cmd.Stderr = io.MultiWriter(stream, tail, &claudeStderr)
		}
	} else if answer != nil {
		cmd.Stdout = io.MultiWriter(readable, tail)
		cmd.Stderr = io.MultiWriter(stream, tail)
	} else {
		out := io.MultiWriter(stream, tail)
		cmd.Stdout, cmd.Stderr = out, out
	}
	cmd.WaitDelay = 2 * time.Second
	sysenv.KillTreeOnCancel(cmd)
	runErr := cmd.Run()
	close(done)
	<-heartbeatDone
	var parseErr, recordErr error
	if parser != nil {
		outcome := parser.finish()
		if answer != nil {
			answer.response = outcome.Response
		}
		if p != nil && !outcome.Usage.Empty() {
			if p.Usage == nil {
				p.Usage = &model.TokenUsage{}
			}
			p.Usage.Add(outcome.Usage)
		}
		recordErr = e.recordPhaseCommands(p, step, outcome.Commands)
		if len(outcome.DeniedCommands) != 0 {
			for _, line := range strings.Split(string(claudeStderr.Bytes()), "\n") {
				if strings.Contains(line, "has not been trusted") {
					if e.Progress == io.Discard && e.EventSink == nil {
						fmt.Fprintln(e.Diagnostics, "warning: claude reported this workspace has not been trusted; run `reifu trust --agent claude`")
					} else {
						fmt.Fprintln(e.Diagnostics, strings.TrimSpace(line))
					}
					break
				}
			}
		}
		if runErr == nil && ctx.Err() == nil {
			parseErr = outcome.Err
			if _, denied := parseErr.(*agentPermissionError); denied && len(e.phaseGateSteps(p)) > 0 {
				report, _, _ := lastMarker(outcome.Response, implementReportKey)
				verdict, _ := parseReviewVerdict(outcome.Response)
				if ((step == implementStep || step == reviewFixStep) && report == "complete") ||
					(step == reviewStep && e.run.ReviewFix && verdict == VerdictPass) {
					fmt.Fprintf(e.Diagnostics, "warning: %v; continuing to the approved verification gate\n", parseErr)
					parseErr = nil
				}
			}
		}
	}
	flushErr := stream.flush()
	hasOutput := stream.hasOutput()
	if err := errors.Join(runErr, ctx.Err(), parseErr, recordErr, flushErr); err != nil {
		if limit := e.usageLimit(a, tail.Bytes()); limit != nil && ctx.Err() == nil {
			return hasOutput, fmt.Errorf("%s with %q in %q: %w", step, a.Name, e.Root, limit)
		}
		if parent.Err() == nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return hasOutput, fmt.Errorf("%s with %q in %q: %w", step, a.Name, e.Root, &StepTimeoutError{Timeout: e.Timeout})
		}
		return hasOutput, fmt.Errorf("%s with %q in %q: %w", step, a.Name, e.Root, err)
	}
	e.clearLimit(a)
	return hasOutput, nil
}

func (e *execution) recordPhaseCommands(p *model.PhaseRunRecord, step string, records []model.CommandRecord) error {
	rel := e.run.RunDir + "/" + p.Name + "_commands.json"
	var merged []model.CommandRecord
	if existing, err := readText(e.Root, rel); err == nil {
		var prev model.PhaseCommandsLog
		if json.Unmarshal(existing, &prev) == nil {
			for _, rec := range prev.Commands {
				if rec.Step != step {
					merged = append(merged, rec)
				}
			}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("read command log %q: %w", rel, err)
	}
	merged = append(merged, records...)
	var denied []string
	for _, rec := range merged {
		if rec.Status == model.CommandDenied && rec.DeniedBy == "headless_auto_deny" {
			label := firstSet(rec.Command, rec.Tool)
			if label != "" && !slices.Contains(denied, label) {
				denied = append(denied, label)
			}
		}
	}
	p.DeniedCommands = denied
	if len(merged) == 0 && p.CommandsLog == "" {
		return nil
	}
	if merged == nil {
		merged = []model.CommandRecord{}
	}
	doc := model.PhaseCommandsLog{
		Version:  1,
		Phase:    p.Name,
		Commands: merged,
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(doc); err != nil {
		return fmt.Errorf("encode command log %q: %w", rel, err)
	}
	if err := fsx.WriteFileAtomic(e.Root, rel, buf.Bytes()); err != nil {
		return fmt.Errorf("write command log %q: %w", rel, err)
	}
	p.CommandsLog = rel
	return nil
}

func (e *execution) buildPromptArgs(executable string, templateArgs []string, phaseName, step string, prompt []byte) ([]string, error) {
	if bytes.IndexByte(prompt, 0) >= 0 {
		return nil, fmt.Errorf("prompt contains NUL byte and cannot be passed as an argument")
	}
	normalized := bytes.ReplaceAll(prompt, []byte("\r\n"), []byte("\n"))
	normalized = bytes.ReplaceAll(normalized, []byte("\r"), []byte("\n"))
	args := expandPromptArgs(templateArgs, string(normalized))
	if commandLineUTF16Len(executable, args) <= maxInlineCommandUTF16Len {
		return args, nil
	}
	promptRel := fmt.Sprintf("%s/%s_%s_prompt.md", e.run.RunDir, phaseName, step)
	if err := fsx.WriteFileAtomic(e.Root, promptRel, normalized); err != nil {
		return nil, fmt.Errorf("write spilled prompt %q: %w", promptRel, err)
	}
	pointer := fmt.Sprintf("Read the full instructions from %s and follow them completely.", promptRel)
	args = expandPromptArgs(templateArgs, pointer)
	if n := commandLineUTF16Len(executable, args); n > maxWindowsCommandUTF16Len {
		return nil, fmt.Errorf("command line length (%d UTF-16 code units) exceeds the %d-unit Windows limit even after spilling prompt to %q", n, maxWindowsCommandUTF16Len, promptRel)
	}
	return args, nil
}

// agentStream normalizes text across pipe reads, including split UTF-8
// sequences and CRLF pairs. The same writer receives both child streams.
type agentStream struct {
	mu          sync.Mutex
	out         io.Writer
	last        time.Time
	pending     []byte
	first       bool
	hasNonSpace bool
	onText      func(string)
}

func (s *agentStream) hasOutput() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.hasNonSpace
}

func (s *agentStream) Write(data []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.last = time.Now()
	s.pending = append(s.pending, data...)
	if err := s.writeText(false); err != nil {
		return 0, err
	}
	return len(data), nil
}

func (s *agentStream) flush() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.writeText(true)
}

func (s *agentStream) writeText(final bool) error {
	remaining := s.pending
	var text strings.Builder
	for len(remaining) > 0 {
		if !final && (!utf8.FullRune(remaining) || (remaining[0] == '\r' && len(remaining) == 1)) {
			break
		}
		r, n := utf8.DecodeRune(remaining)
		remaining = remaining[n:]
		if s.first {
			s.first = false
			if r == '\ufeff' {
				continue
			}
		}
		if r == '\r' {
			r = '\n'
			if len(remaining) > 0 && remaining[0] == '\n' {
				remaining = remaining[1:]
			}
		}
		text.WriteRune(r)
	}
	s.pending = append(s.pending[:0], remaining...)
	if text.Len() == 0 {
		return nil
	}
	outText := text.String()
	if strings.TrimSpace(outText) != "" {
		s.hasNonSpace = true
	}
	_, err := io.WriteString(s.out, outText)
	if s.onText != nil {
		s.onText(outText)
	}
	return err
}
