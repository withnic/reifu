package runner

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/withnic/reifu/internal/fsx"
	"github.com/withnic/reifu/internal/model"
	"github.com/withnic/reifu/internal/sysenv"
	"github.com/withnic/reifu/internal/template"
)

// gateOutputBytes is how much of a failed gate's output goes into the fix
// prompt (spec 049).
const gateOutputBytes = 8 << 10

// GateUnapprovedError refuses a run whose gate differs from the approval.
type GateUnapprovedError struct {
	Gate     model.Gate
	Approved *model.Gate
}

func (e *GateUnapprovedError) Error() string {
	var b strings.Builder
	b.WriteString("the gate commands are not approved; check them and run \"reifu gate approve\"\n  gate:")
	writeGate(&b, e.Gate)
	if e.Approved != nil {
		b.WriteString("\n  approved:")
		writeGate(&b, *e.Approved)
	}
	return b.String()
}

func writeGate(b *strings.Builder, g model.Gate) {
	for _, step := range g.Steps {
		fmt.Fprintf(b, " [%s]", model.CommandLine(step))
	}
	for _, size := range g.TestSizes.Names() {
		for _, step := range g.TestSizes[size] {
			fmt.Fprintf(b, " (%s) [%s]", size, model.CommandLine(step))
		}
	}
	fmt.Fprintf(b, " (retries %d, timeout %s)", g.Retries, g.Timeout)
}

// phaseGateSteps are the commands the gate runs for a phase: gate_steps, then
// the gate_test_sizes commands resolved for the phase's effective test size
// (spec 043 §2.6). Empty means the phase runs no gate.
func (e *execution) phaseGateSteps(p *model.PhaseRunRecord) [][]string {
	// An effective size is never large, so resolving cannot fail.
	_, sized, _ := model.ResolveTestSize(e.gate.TestSizes, p.EffectiveTestSize())
	if len(sized) == 0 {
		return e.gate.Steps
	}
	return append(slices.Clip(e.gate.Steps), sized...)
}

// withTestSize drops an inherited REIFU_TEST_SIZE from env and, when size is
// not empty, sets it (spec 043 §2.6).
func withTestSize(env []string, size string) []string {
	env = slices.DeleteFunc(env, func(entry string) bool {
		name, _, _ := strings.Cut(entry, "=")
		return sysenv.EnvNameEqual(name, model.TestSizeEnv)
	})
	if size != "" {
		env = append(env, model.TestSizeEnv+"="+size)
	}
	return env
}

// GateFailedError is a gate that still failed after the allowed fixes.
type GateFailedError struct {
	Command  string
	Attempts int
	Detail   string
}

func (e *GateFailedError) Error() string {
	return fmt.Sprintf("gate %q failed (%s) after %d fix attempts", e.Command, e.Detail, e.Attempts)
}

// StepTimeoutError is an agent step stopped by the step timeout.
type StepTimeoutError struct {
	Timeout time.Duration
}

func (e *StepTimeoutError) Error() string {
	return fmt.Sprintf("step timed out after %s (%v); resume with a longer --timeout", e.Timeout, context.DeadlineExceeded)
}

// Unwrap keeps errors.Is(err, context.DeadlineExceeded) working.
func (e *StepTimeoutError) Unwrap() error { return context.DeadlineExceeded }

// FailureOf classifies err for run_failed events (ADR-016, ADR-017).
func FailureOf(err error) (kind, gateCommand, timeout string) {
	var unapproved *GateUnapprovedError
	var failed *GateFailedError
	var timedOut *StepTimeoutError
	var review *ReviewFailedError
	var incomplete *ImplementIncompleteError
	switch {
	case errors.As(err, &review):
		return model.FailureReviewFailed, "", ""
	case errors.As(err, &incomplete):
		return model.FailureImplementIncomplete, "", ""
	case errors.As(err, &unapproved):
		return model.FailureGateUnapproved, "", ""
	case errors.As(err, &failed):
		return model.FailureGateFailed, failed.Command, ""
	case errors.As(err, &timedOut):
		return model.FailureTimeout, "", timedOut.Timeout.String()
	}
	return "", "", ""
}

// noGateWarning is shown when verify_steps exist but nothing checks them
// before a commit (spec 024). verify_steps are instructions to the agents.
const noGateWarning = "warning: workflow.verify_steps があり、workflow.gate_steps が空です。verify_steps はエージェントへの指示で、reifu はコミットの前に検査しません。エージェントが検証を飛ばしたり失敗のまま終えたりしても、フェーズは進みます。コミットの前に reifu に検査させるには、gate_steps に書いて reifu gate approve で承認してください。"

func (e *execution) checkGate() error {
	e.gate = e.Config.Gate()
	if e.gate.Empty() {
		if len(e.Config.Workflow.VerifySteps) > 0 || len(e.Config.Workflow.TestSizes) > 0 {
			e.gateWarning = noGateWarning
			fmt.Fprintln(e.Diagnostics, noGateWarning)
		}
		return nil
	}
	if e.GateApproved == nil {
		return &GateUnapprovedError{Gate: e.gate}
	}
	approved, ok, err := e.GateApproved()
	if err != nil {
		return err
	}
	if ok && approved.Equal(e.gate) {
		return nil
	}
	refused := &GateUnapprovedError{Gate: e.gate}
	if ok {
		refused.Approved = &approved
	}
	return refused
}

type gateFailure struct {
	command string
	detail  string
	output  []byte
}

// passGate runs the gate after step and asks the step's agent to fix each
// failure, up to the configured number of attempts, escalating through
// Level 1..3 stage prompts and carrying FAIL_REASON history across attempts.
func (e *execution) passGate(ctx context.Context, i int, p *model.PhaseRunRecord, step string, a AgentCommand, executable string) error {
	if len(e.phaseGateSteps(p)) == 0 {
		return nil
	}
	fixed := false
	level := 1
	levelAttempts := 0
	var ngHistory []string
	var prevOutput string
	var hasPrevOutput bool
	recordedAttempt := 0
	stopEarly := false
	justEscalated := false

	recordHistory := func(lvl, att int, summary string) {
		if recordedAttempt == att {
			return
		}
		recordedAttempt = att
		ngHistory = append(ngHistory, fmt.Sprintf("- Level %d (試行 %d): %s", lvl, att, summary))
	}

	for attempt := 0; ; attempt++ {
		failure, err := e.runGate(ctx, i, p, step+"_gate", attempt)
		if err != nil {
			return err
		}
		if failure == nil {
			break
		}
		if stopEarly || attempt >= e.gate.Retries {
			p.GateCommand = failure.command
			return &GateFailedError{Command: failure.command, Attempts: attempt, Detail: failure.detail}
		}
		normOut := strings.TrimSpace(string(failure.output))
		if !justEscalated && hasPrevOutput && normOut == prevOutput {
			recordHistory(level, attempt, fmt.Sprintf("同一エラー継続 (%s: %s)", failure.command, failure.detail))
			if level < 3 {
				level++
				levelAttempts = 0
			}
		} else if attempt > 0 {
			recordHistory(level, attempt, fmt.Sprintf("%s (%s)", failure.command, failure.detail))
		}
		justEscalated = false
		prevOutput = normOut
		hasPrevOutput = true

		p.GateAttempts++
		if err := e.save(); err != nil {
			return err
		}
		failReason, err := e.fixGate(ctx, i, p, step, a, executable, failure, attempt+1, level, ngHistory)
		if err != nil {
			return err
		}
		levelAttempts++
		if failReason != "" {
			recordHistory(level, attempt+1, failReason)
			if level < 3 {
				level++
				levelAttempts = 0
				justEscalated = true
			} else {
				stopEarly = true
			}
		} else if levelAttempts >= 3 && level < 3 {
			recordHistory(level, attempt+1, fmt.Sprintf("%s (%s)", failure.command, failure.detail))
			level++
			levelAttempts = 0
			justEscalated = true
		}
		fixed = true
	}
	p.GateCommand = ""
	if !fixed {
		return nil
	}
	if step == implementStep {
		var err error
		if p.ImplementDiff, err = e.stat(ctx, p.BaseCommit); err != nil {
			return err
		}
	}
	// The fixes may have committed; commit what is left on top of HEAD.
	if !e.run.NoCommit {
		head, err := currentHead(ctx, e.Root)
		if err != nil {
			return err
		}
		p.CommitBase = &head
	}
	return e.save()
}

func (e *execution) openPhaseLog(p *model.PhaseRunRecord) (*os.File, error) {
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
	return os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644)
}

// runGate runs every gate command in order and returns the first failure.
func (e *execution) runGate(ctx context.Context, i int, p *model.PhaseRunRecord, gateStep string, attempt int) (*gateFailure, error) {
	log, err := e.openPhaseLog(p)
	if err != nil {
		return nil, err
	}
	defer log.Close()
	for _, argv := range e.phaseGateSteps(p) {
		command := model.CommandLine(argv)
		if _, err := fmt.Fprintf(log, "[%s] gate (%s): %s\n", time.Now().UTC().Format(time.RFC3339), gateStep, command); err != nil {
			return nil, err
		}
		failure, err := e.runGateCommand(ctx, i, p, gateStep, attempt, argv, log)
		if err != nil || failure != nil {
			return failure, err
		}
	}
	return nil, nil
}

// resolveGateCommand resolves relative path commands (such as ./gradlew)
// within root and matches Windows .bat/.cmd/.exe wrappers when no extension is
// given (spec 047 §2.3). Bare command names and absolute paths pass through.
func resolveGateCommand(root, raw, goos string) (string, bool, error) {
	if filepath.IsAbs(raw) || !strings.ContainsAny(raw, `/\:`) {
		return raw, false, nil
	}
	if err := fsx.ValidateWithinRoot(root, raw); err != nil {
		return "", false, err
	}
	normalized := strings.ReplaceAll(raw, `\`, "/")
	resolved := filepath.Join(root, filepath.FromSlash(normalized))
	if goos == "windows" && filepath.Ext(resolved) == "" {
		for _, ext := range []string{".bat", ".cmd", ".exe"} {
			if err := fsx.ValidateWithinRoot(root, raw+ext); err != nil {
				return "", false, err
			}
			candidate := filepath.Join(root, filepath.FromSlash(normalized+ext))
			if info, err := os.Stat(candidate); err == nil && info.Mode().IsRegular() {
				return candidate, true, nil
			}
		}
	}
	return resolved, true, nil
}

func (e *execution) runGateCommand(ctx context.Context, i int, p *model.PhaseRunRecord, gateStep string, attempt int, argv []string, log io.Writer) (*gateFailure, error) {
	resolved, local, err := resolveGateCommand(e.Root, argv[0], runtime.GOOS)
	if err != nil {
		return nil, fmt.Errorf("resolve gate command %q: %w", argv[0], err)
	}
	var factory sysenv.CommandFactory
	if local {
		factory, err = sysenv.PrepareCommand(resolved, argv[1:])
		if err != nil {
			return nil, fmt.Errorf("prepare gate command %q: %w", argv[0], err)
		}
	}
	command := model.CommandLine(argv)
	event := e.phaseEvent(model.EventStepStarted, i, p)
	event.Step, event.GateCommand, event.Attempt = gateStep, command, attempt+1
	e.emit(event)
	fmt.Fprintf(e.Progress, "[%s] gate [%d/%d] %s: %s\n", time.Now().Format("15:04:05"), i+1, len(e.run.Phases), p.Name, command)
	start := time.Now()
	timeout := e.gate.TimeoutDuration()
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	stream := &agentStream{out: log, last: start, first: true}
	if e.EventSink == nil {
		stream.out = io.MultiWriter(log, e.Progress)
	} else {
		stream.onText = func(text string) {
			event := e.phaseEvent(model.EventLog, i, p)
			event.Step, event.Text = gateStep, text
			e.emit(event)
		}
	}
	tail := &tailBuffer{}
	var cmd *exec.Cmd
	if factory != nil {
		cmd = factory(runCtx)
	} else {
		cmd = exec.CommandContext(runCtx, resolved, argv[1:]...)
	}
	cmd.Dir = e.Root
	// The gate checks before a commit, so `reifu hook verify` in a gate step
	// always verifies (spec 038 §2.7). cmd.Environ keeps PWD=<Dir> on
	// non-Windows systems, which os.Environ would drop. `reifu hook verify`
	// in a gate step runs the phase's test size (spec 043 §2.6).
	cmd.Env = append(withTestSize(cmd.Environ(), p.EffectiveTestSize()), "REIFU_VERIFY_FORCE=1")
	out := io.MultiWriter(stream, tail)
	cmd.Stdout, cmd.Stderr = out, out
	cmd.WaitDelay = 2 * time.Second
	sysenv.KillTreeOnCancel(cmd)
	runErr := cmd.Run()
	flushErr := stream.flush()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var failure *gateFailure
	if runErr != nil {
		detail := runErr.Error()
		var exitErr *exec.ExitError
		switch {
		case errors.Is(runCtx.Err(), context.DeadlineExceeded):
			detail = "timed out after " + timeout.String()
		case errors.As(runErr, &exitErr):
			detail = fmt.Sprintf("exit code %d", exitErr.ExitCode())
		}
		fmt.Fprintf(log, "\n[gate failed: %s]\n", detail)
		failure = &gateFailure{command: command, detail: detail, output: lastBytes(tail.Bytes(), gateOutputBytes)}
	}
	completed := e.phaseEvent(model.EventStepCompleted, i, p)
	completed.Step, completed.GateCommand, completed.Attempt = gateStep, command, attempt+1
	completed.ElapsedMS = time.Since(start).Milliseconds()
	if failure != nil {
		completed.Status, completed.Error = model.PhaseFailed, failure.detail
	}
	e.emit(completed)
	return failure, flushErr
}

// lastBytes keeps the last n bytes, starting at a UTF-8 boundary.
func lastBytes(data []byte, n int) []byte {
	if len(data) <= n {
		return data
	}
	data = data[len(data)-n:]
	for len(data) > 0 && !utf8.RuneStart(data[0]) {
		data = data[1:]
	}
	return data
}

// gateLevel follows the three-stage repair loop in CORE.md (AGENTS.md in older projects): three
// attempts per level.
func gateLevel(attempt int) int {
	return min((attempt-1)/3+1, 3)
}

var gateLevelText = [...]string{
	1: "失敗した箇所を局所的に直してください（該当する関数・ロジック・型の不整合）。",
	2: "これまでの直しを整理したうえで、テストの前提・OS の差・環境への依存など、別の層から直してください。",
	3: "受け入れ基準を満たす、よりシンプルな作りに切り替えてください。",
}

// GatePrompt is the fix request appended to the phase prompt.
func GatePrompt(command, detail string, output []byte, attempt, retries int) string {
	level := gateLevel(attempt)
	var b strings.Builder
	fmt.Fprintf(&b, "\n\n---\n\n## reifu のゲートが失敗しました（直し %d / %d 回目・Level %d）\n\n", attempt, retries, level)
	b.WriteString("reifu が、エージェントのサンドボックスの外でゲートのコマンドを実行しました。\n\n")
	fmt.Fprintf(&b, "* コマンド: `%s`\n* 結果: %s\n\n", command, detail)
	b.WriteString("### 出力（最後の部分）\n\n```text\n")
	b.WriteString(strings.ReplaceAll(string(output), "```", "`​``"))
	if len(output) > 0 && output[len(output)-1] != '\n' {
		b.WriteByte('\n')
	}
	b.WriteString("```\n\n### 直し方\n\n")
	b.WriteString(gateLevelText[level])
	b.WriteString("\n\nこのコマンドはサンドボックスの中では動かない場合があります。自分で実行して確かめられないときは、出力から原因を読み取って直してください。reifu が直したあとにもう一度実行します。\n\n")
	b.WriteString("テストを消したり緩めたり、ゲートの設定（`.reifu.jsonc` の `workflow.gate_*`）を変えたりしないでください。直せないときは `BLOCKED_REPORT.md` に理由を書いて終了してください。\n")
	return b.String()
}

func stagePromptPath(level int) string {
	switch level {
	case 1:
		return "docs/prompts/stage1_local.md"
	case 2:
		return "docs/prompts/stage2_expand.md"
	default:
		return "docs/prompts/stage3_pivot.md"
	}
}

func loadStagePrompt(root string, level int) (string, error) {
	rel := stagePromptPath(level)
	raw, err := readText(root, rel)
	if errors.Is(err, os.ErrNotExist) {
		raw, err = template.StagePrompt(level)
	}
	if err != nil {
		return "", err
	}
	return strings.ReplaceAll(string(raw), "\r\n", "\n"), nil
}

func renderStagePrompt(tmpl, taskSpec, targetFiles, ngHistory, errorLog string) string {
	return strings.NewReplacer(
		"{{TASK_SPEC}}", strings.TrimRight(taskSpec, "\n"),
		"{{TARGET_FILES}}", targetFiles,
		"{{NG_HISTORY}}", ngHistory,
		"{{ERROR_LOG}}", errorLog,
	).Replace(tmpl)
}

func gateMetaPrompt(command, detail string, output []byte, attempt, retries, level int, includeOutput bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, "\n\n---\n\n## reifu のゲートが失敗しました（直し %d / %d 回目・Level %d）\n\n", attempt, retries, level)
	b.WriteString("reifu が、エージェントのサンドボックスの外でゲートのコマンドを実行しました。\n\n")
	fmt.Fprintf(&b, "* コマンド: `%s`\n* 結果: %s\n", command, detail)
	if includeOutput {
		b.WriteString("\n### 出力（最後の部分）\n\n```text\n")
		b.WriteString(strings.ReplaceAll(string(output), "```", "`​``"))
		if len(output) > 0 && output[len(output)-1] != '\n' {
			b.WriteByte('\n')
		}
		b.WriteString("```\n")
	}
	b.WriteString("\nこのコマンドはサンドボックスの中では動かない場合があります。自分で実行して確かめられないときは、出力から原因を読み取って直してください。reifu が直したあとにもう一度実行します。\n\n")
	b.WriteString("テストを消したり緩めたり、ゲートの設定（`.reifu.jsonc` の `workflow.gate_*`）を変えたりしないでください。直せないときは `BLOCKED_REPORT.md` に理由を書いて終了してください。\n")
	return b.String()
}

func (e *execution) gateTargetFiles(ctx context.Context, p *model.PhaseRunRecord) string {
	var files []string
	if e.gitRepo {
		if entries, err := changedEntries(ctx, e.Root); err == nil {
			for _, entry := range entries {
				if len(entry) < 4 {
					continue
				}
				file := entry[3:]
				if file != "" && !slices.Contains(files, file) {
					files = append(files, file)
				}
			}
		}
		if len(files) == 0 && p.BaseCommit != "" {
			if out, err := git(ctx, e.Root, append([]string{"diff", "--name-only", "--end-of-options", p.BaseCommit}, sourcePaths()...)...); err == nil && out != "" {
				for _, line := range strings.Split(strings.ReplaceAll(out, "\r\n", "\n"), "\n") {
					line = strings.TrimSpace(line)
					if line != "" {
						files = append(files, line)
					}
				}
			}
		}
	}
	if len(files) == 0 {
		files = []string{p.File}
	}
	var b strings.Builder
	for i, f := range files {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString("- ")
		b.WriteString(f)
	}
	return b.String()
}

func (e *execution) fixGate(ctx context.Context, i int, p *model.PhaseRunRecord, step string, a AgentCommand, executable string, failure *gateFailure, attempt, level int, ngHistory []string) (string, error) {
	taskSpec, err := readText(e.Root, p.File)
	if err != nil {
		return "", err
	}
	stageTmpl, err := loadStagePrompt(e.Root, level)
	if err != nil {
		return "", err
	}
	historyText := "（なし）"
	if len(ngHistory) > 0 {
		historyText = strings.Join(ngHistory, "\n")
	}
	escapedLog := strings.TrimRight(strings.ReplaceAll(string(failure.output), "```", "`​``"), "\n")
	body := renderStagePrompt(stageTmpl, string(taskSpec), e.gateTargetFiles(ctx, p), historyText, escapedLog)
	body += gateMetaPrompt(failure.command, failure.detail, failure.output, attempt, e.gate.Retries, level, !strings.Contains(stageTmpl, "{{ERROR_LOG}}"))
	prompt := []byte(body)
	log, err := e.openPhaseLog(p)
	if err != nil {
		return "", err
	}
	_, err = fmt.Fprintf(log, "[%s] %s gate fix %d/%d (%s) [Level %d]\n", time.Now().UTC().Format(time.RFC3339), p.File, attempt, e.gate.Retries, a.Name, level)
	capture := &outputCapture{}
	if err == nil {
		_, err = e.agent(ctx, i, p, step+"_gate_fix", a, executable, p.ImplementLog, prompt, io.MultiWriter(log, capture))
	}
	reason, _ := parseFailReason(capture.String())
	return reason, errors.Join(checkBlocked(e.Root), err, log.Close())
}
