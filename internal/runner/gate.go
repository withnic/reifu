package runner

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/withnic/reifu/internal/model"
	"github.com/withnic/reifu/internal/sysenv"
)

// gateOutputBytes is how much of a failed gate's output goes into the fix
// prompt.
const gateOutputBytes = 16 << 10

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
	fmt.Fprintf(b, " (retries %d, timeout %s)", g.Retries, g.Timeout)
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
		if len(e.Config.Workflow.VerifySteps) > 0 {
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
// failure, up to the configured number of attempts.
func (e *execution) passGate(ctx context.Context, i int, p *model.PhaseRunRecord, step string, a AgentCommand, executable string) error {
	if e.gate.Empty() {
		return nil
	}
	fixed := false
	for attempt := 0; ; attempt++ {
		failure, err := e.runGate(ctx, i, p, step+"_gate", attempt)
		if err != nil {
			return err
		}
		if failure == nil {
			break
		}
		if attempt >= e.gate.Retries {
			p.GateCommand = failure.command
			return &GateFailedError{Command: failure.command, Attempts: attempt, Detail: failure.detail}
		}
		p.GateAttempts++
		if err := e.save(); err != nil {
			return err
		}
		if err := e.fixGate(ctx, i, p, step, a, executable, failure, attempt+1); err != nil {
			return err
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
	for _, argv := range e.gate.Steps {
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

func (e *execution) runGateCommand(ctx context.Context, i int, p *model.PhaseRunRecord, gateStep string, attempt int, argv []string, log io.Writer) (*gateFailure, error) {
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
	cmd := exec.CommandContext(runCtx, argv[0], argv[1:]...)
	cmd.Dir = e.Root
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

// gateLevel follows the three-stage repair loop in AGENTS.md: three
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

func (e *execution) fixGate(ctx context.Context, i int, p *model.PhaseRunRecord, step string, a AgentCommand, executable string, failure *gateFailure, attempt int) error {
	prompt, err := readText(e.Root, p.File)
	if err != nil {
		return err
	}
	prompt = append(prompt, GatePrompt(failure.command, failure.detail, failure.output, attempt, e.gate.Retries)...)
	log, err := e.openPhaseLog(p)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(log, "[%s] %s gate fix %d/%d (%s)\n", time.Now().UTC().Format(time.RFC3339), p.File, attempt, e.gate.Retries, a.Name)
	if err == nil {
		_, err = e.agent(ctx, i, p, step+"_gate_fix", a, executable, p.ImplementLog, prompt, log)
	}
	return errors.Join(checkBlocked(e.Root), err, log.Close())
}
