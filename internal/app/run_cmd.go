package app

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/withnic/reifu/internal/agenttrust"
	"github.com/withnic/reifu/internal/codextrust"
	"github.com/withnic/reifu/internal/gate"
	"github.com/withnic/reifu/internal/model"
	"github.com/withnic/reifu/internal/runner"
	"github.com/withnic/reifu/internal/syncer"
	"github.com/withnic/reifu/internal/sysenv"
)

// watchRunSignals cancels the run on the first interrupt. Interrupts that
// arrive while the run is still stopping are ignored so the on-finish command
// still runs for canceled runs; once the command is running, an interrupt
// stops it.
func watchRunSignals(signals <-chan os.Signal, finishing *atomic.Bool, cancelRun, cancelFinish func(), done <-chan struct{}) {
	canceled := false
	for {
		select {
		case <-done:
			return
		case <-signals:
			switch {
			case finishing.Load():
				cancelFinish()
			case !canceled:
				canceled = true
				cancelRun()
			}
		}
	}
}

type notifyFlag model.NotifyMode

func (n *notifyFlag) IsBoolFlag() bool { return true }

func (n *notifyFlag) String() string { return string(*n) }

func (n *notifyFlag) Set(value string) error {
	switch value {
	case "true":
		value = string(model.NotifyEnd)
	case "false":
		value = string(model.NotifyOff)
	case "":
		return fmt.Errorf("notification mode must be off, end or phase")
	}
	mode := model.NotifyMode(value)
	if err := mode.Validate(); err != nil {
		return err
	}
	*n = notifyFlag(mode)
	return nil
}

func (c CLI) runPhases(args []string) (runErr error) {
	f := c.flags("run", "[dir]")
	opts := runner.Options{
		Progress:     io.Discard,
		Diagnostics:  c.Stderr,
		ScanIdentity: c.scanIdentity(),
		Notifier:     func(n sysenv.Notification) { sysenv.Notify(n, c.Stderr) },
	}
	if dir, err := c.limitsDir(); err == nil {
		opts.LimitsDir = dir
	} else {
		fmt.Fprintf(c.Stderr, "warning: locate agent limits: %v\n", err)
	}
	f.StringVar(&opts.Agent, "agent", "", "implementation agent (defaults to runner.agent)")
	f.StringVar(&opts.Implementer, "implementer", "", "alias for --agent")
	f.BoolVar(&opts.ReviewFix, "fix", false, "let the reviewer edit files directly")
	f.IntVar(&opts.ReviewRetries, "review-retries", model.DefaultReviewRetries, "maximum review fix attempts (0..9)")
	f.StringVar(&opts.Reviewer, "reviewer", "", "review agent (defaults to runner.reviewer or the implementation agent)")
	f.StringVar(&opts.Phase, "phase", "", "execute one named phase")
	f.StringVar(&opts.From, "from", "", "execute from the named phase onward")
	review := f.Bool("review", false, "enable per-phase review (overrides default no-review)")
	noReview := f.Bool("no-review", false, "skip per-phase review (default; overrides runner.review)")
	f.BoolVar(&opts.NoHooks, "no-hooks", false, "skip lifecycle hooks (before_run, before_phase, after_phase, after_run)")
	f.BoolVar(&opts.FinalReview, "final-review", false, "review committed changes across all phases after implementation")
	f.BoolVar(&opts.NoCommit, "no-commit", false, "skip automatic Git commits")
	f.BoolVar(&opts.AllowDirty, "allow-dirty", false, "allow starting with uncommitted changes")
	f.BoolVar(&opts.Resume, "resume", false, "resume the latest run from its checkpoint")
	f.BoolVar(&opts.Force, "force", false, "re-run completed phases in the selected range instead of skipping them")
	f.DurationVar(&opts.Timeout, "timeout", runner.DefaultTimeout, "timeout per agent step (0 for unlimited; default: workflow.step_timeout, else 30m)")
	f.BoolVar(&opts.DryRun, "dry-run", false, "show the plan without running agents or writing files")
	f.Var((*notifyFlag)(&opts.Notify), "notify", "notify on completion or stop (off, end, phase; bare flag means end)")
	onFinish := f.String("on-finish", "", "execute a command after the run (output saved to on_finish.log; defaults to REIFU_ON_FINISH; empty disables it)")
	verbose := f.Bool("verbose", false, "emit live progress, child output, and full error details to stderr")
	asJSON := f.Bool("json", false, "emit the plan or final run state as JSON (stderr matches default output unless --verbose)")
	streamJSON := f.Bool("stream-json", false, "emit realtime run events (including logs) as NDJSON")
	cancelOnStdinEOF := f.Bool("cancel-on-stdin-eof", false, "cancel the run when stdin closes")
	root, err := c.projectRoot(f, "run", args)
	if errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(c.Stdout, "\nDefault output prints only the final summary and save directory on stdout (warnings and short error reasons on stderr). Use --verbose for live progress and child output. Inspect logs after a stop with `reifu logs --run <id> --phase <name>` (add `--review` for reviews).")
		return err
	}
	if err != nil {
		return err
	}
	specified := make(map[string]bool)
	f.Visit(func(flag *flag.Flag) { specified[flag.Name] = true })
	if specified["agent"] && specified["implementer"] {
		return errors.New("--agent and --implementer are mutually exclusive")
	}
	if specified["review"] && specified["no-review"] {
		return errors.New("--review and --no-review are mutually exclusive")
	}
	if opts.Resume && (specified["review"] || specified["no-review"]) {
		return errors.New("resume cannot be combined with --review or --no-review")
	}
	opts.ReviewFixSet = specified["fix"]
	opts.ReviewRetriesSet = specified["review-retries"]
	if *streamJSON && *asJSON {
		return errors.New("--stream-json and --json are mutually exclusive")
	}
	if *verbose && *streamJSON {
		return errors.New("--verbose and --stream-json are mutually exclusive")
	}
	if *verbose {
		opts.Progress = c.Stderr
	}
	defer c.updateNotice(*asJSON || *streamJSON)
	var result runner.Result
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	finishCtx, cancelFinish := context.WithCancel(context.Background())
	defer cancelFinish()
	var finishing atomic.Bool
	signals := make(chan os.Signal, 2)
	defer signal.Stop(signals)
	defer func() {
		finishing.Store(true)
		result.Finish(finishCtx, model.ExitCodeOf(runErr))
	}()
	if *streamJSON {
		encoder := json.NewEncoder(c.Stdout)
		encoder.SetEscapeHTML(false)
		var mu sync.Mutex
		var terminal bool
		var encodeErr error
		opts.EventSink = func(event model.RunEvent) {
			mu.Lock()
			defer mu.Unlock()
			switch event.Type {
			case model.EventRunPlan, model.EventRunCompleted, model.EventRunFailed:
				terminal = true
			}
			if encodeErr == nil {
				if err := encoder.Encode(event); err != nil {
					encodeErr = fmt.Errorf("write run event: %w", err)
				}
			}
		}
		opts.Progress = io.Discard
		opts.Notifier = func(n sysenv.Notification) { sysenv.Notify(n, c.Stderr) }
		defer func() {
			if runErr != nil && !terminal {
				status := model.PhaseFailed
				if model.ExitCodeOf(runErr) == model.ExitDrift {
					status = model.PhaseBlocked
				}
				event := model.RunEvent{
					SchemaVersion: 1, Type: model.EventRunFailed, Timestamp: time.Now().UTC(),
					Status: status, Error: runErr.Error(), State: result.State,
				}
				if result.State != nil {
					event.RunID = result.State.RunID
				}
				if agent, until, ok := runner.LimitOf(runErr); ok {
					event.FailureKind, event.LimitAgent, event.LimitUntil = model.FailureUsageLimit, agent, until
				} else {
					event.FailureKind, event.GateCommand, event.Timeout = runner.FailureOf(runErr)
				}
				opts.EventSink(event)
			}
			runErr = errors.Join(runErr, encodeErr)
		}()
	}
	command := os.Getenv("REIFU_ON_FINISH")
	f.Visit(func(opt *flag.Flag) {
		if opt.Name == "on-finish" {
			command = *onFinish
		}
	})
	workDir, err := c.resolveDir("")
	if err != nil {
		return err
	}
	opts.OnFinish, err = runner.ResolveOnFinish(workDir, command)
	if err != nil {
		return err
	}
	if err := c.rejectHomeDir(root); err != nil {
		return err
	}
	opts.Root = root
	opts.CodexTrust = codextrust.DefaultStore(c.HomeDir).Check
	opts.AgentTrust = agenttrust.DefaultStore(c.HomeDir).Check
	data, err := readRegular(root, syncer.MasterPath)
	if err != nil {
		return err
	}
	if data != nil {
		opts.Config, err = parseProjectConfig(data)
		if err != nil {
			return err
		}
	}
	if !opts.Resume {
		switch {
		case specified["review"]:
			opts.NoReview = !*review
		case specified["no-review"]:
			opts.NoReview = *noReview
		default:
			opts.NoReview = !opts.Config.Runner.Review
		}
	}
	timeoutSet := false
	f.Visit(func(opt *flag.Flag) { timeoutSet = timeoutSet || opt.Name == "timeout" })
	if timeout, ok := opts.Config.StepTimeout(); ok && !timeoutSet {
		opts.Timeout = timeout
	}
	if dir, err := c.limitsDir(); err == nil {
		store := gate.Store{Dir: dir}
		opts.GateApproved = func() (model.Gate, bool, error) {
			approval, ok, err := store.Approved(root)
			return approval.Gate, ok, err
		}
	}
	if !opts.Config.Sandbox.NetworkAccess {
		switch opts.Config.Project.Preset {
		case "go-cli", "go-library", "go-wails", "rust-cli", "rust-tauri", "rust-rune", "ts-web", "ts-electron", "python-uv", "kotlin-android":
			fmt.Fprintln(c.Stderr, "エージェントのネットワークが許されていません（sandbox.network_access: false）。依存をダウンロードできずに止まることがあります。許すには `reifu sandbox network on` を実行してください。")
		}
	}
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	// Keep signal handling active while the finish command is running.
	go watchRunSignals(signals, &finishing, cancel, cancelFinish, finishCtx.Done())
	if *cancelOnStdinEOF && !opts.DryRun && c.Stdin != nil {
		go func() {
			var buf [256]byte
			for ctx.Err() == nil {
				if _, err := c.Stdin.Read(buf[:]); err != nil {
					cancel()
					return
				}
			}
		}()
	}
	procHandle := c.registerProcess(ctx, cancel, "run", root, opts.DryRun, collectFlagOptions(f), "starting")
	defer procHandle.Close()
	opts.OnProgress = procHandle.UpdateProgress
	result, err = runner.Run(ctx, opts)
	displayErr := err
	if !*verbose && !*streamJSON {
		displayErr = runner.ShortError(err)
	}
	switch {
	case *streamJSON:
		return err
	case result.Plan != nil && *asJSON:
		return errors.Join(displayErr, writeJSON(c.Stdout, result.Plan))
	case result.State != nil && *asJSON:
		state := *result.State
		if !*verbose {
			state = runner.SanitizeStateForDisplay(state, err)
		}
		return errors.Join(displayErr, writeJSON(c.Stdout, state))
	case result.Plan != nil:
		plan := result.Plan
		if plan.Agent.Name != "" {
			if _, err := fmt.Fprintf(c.Stdout, "Agent %s: %q\n", plan.Agent.Name, plan.Agent.Argv); err != nil {
				return err
			}
		}
		if plan.Reviewer != nil {
			if _, err := fmt.Fprintf(c.Stdout, "Reviewer %s: %q\n", plan.Reviewer.Name, plan.Reviewer.Argv); err != nil {
				return err
			}
		}
		timeout := plan.StepTimeout
		if timeout == "" {
			timeout = "unlimited"
		}
		if _, err := fmt.Fprintf(c.Stdout, "Step timeout: %s\n", timeout); err != nil {
			return err
		}
		if plan.Gate != nil {
			for _, step := range plan.Gate.Steps {
				if _, err := fmt.Fprintf(c.Stdout, "Gate: %s\n", model.CommandLine(step)); err != nil {
					return err
				}
			}
			for _, size := range plan.Gate.TestSizes.Names() {
				for _, step := range plan.Gate.TestSizes[size] {
					if _, err := fmt.Fprintf(c.Stdout, "Gate (%s): %s\n", size, model.CommandLine(step)); err != nil {
						return err
					}
				}
			}
		}
		if err := printTestSizes(c.Stdout, opts.Config.Workflow, plan.State.Phases); err != nil {
			return err
		}
		if err := printPlanHooks(c.Stdout, plan.Hooks); err != nil {
			return err
		}
		return errors.Join(c.printRunState(root, plan.State), printSkippedPhases(c.Stdout, result.Skipped))
	case result.State != nil:
		return errors.Join(displayErr, c.printRunSummary(root, *result.State, err), printSkippedPhases(c.Stdout, result.Skipped))
	}
	return displayErr
}

func (c CLI) printRunSummary(root string, run model.RunState, runErr error) error {
	summary := run.Summary()
	header := fmt.Sprintf("Run %s: %s (%d/%d completed)", run.RunID, summary.Status, summary.Completed, summary.Total)
	stoppedPhase, stoppedIndex := stoppedRunPhase(run)
	if stoppedPhase != nil {
		header = fmt.Sprintf("Run %s: %s [%d/%d: %s] (%d/%d completed)",
			run.RunID, summary.Status, stoppedIndex+1, summary.Total, stoppedPhase.Name, summary.Completed, summary.Total)
	} else if run.FinalReview && summary.Total > 0 && run.FinalReviewVerdict != "" && run.FinalReviewVerdict != runner.VerdictPass {
		header = fmt.Sprintf("Run %s: %s [final_review] (%d/%d completed)",
			run.RunID, summary.Status, summary.Completed, summary.Total)
	}
	if _, err := fmt.Fprintln(c.Stdout, header); err != nil {
		return err
	}
	if run.RunDir != "" {
		if _, err := fmt.Fprintf(c.Stdout, "Run dir: %s\n", run.RunDir); err != nil {
			return err
		}
	}
	if runErr != nil || summary.Status == model.PhaseFailed || summary.Status == model.PhaseBlocked {
		if step, detailPath, logCmd := describeRunStop(run, stoppedPhase, runErr); step != "" {
			if stoppedPhase != nil {
				if _, err := fmt.Fprintf(c.Stdout, "Stopped at: %s (step: %s)\n", stoppedPhase.Name, step); err != nil {
					return err
				}
			} else {
				if _, err := fmt.Fprintf(c.Stdout, "Stopped at: %s\n", step); err != nil {
					return err
				}
			}
			if detailPath != "" {
				if logCmd != "" {
					if _, err := fmt.Fprintf(c.Stdout, "Details: %s (%s)\n", detailPath, logCmd); err != nil {
						return err
					}
				} else {
					if _, err := fmt.Fprintf(c.Stdout, "Details: %s\n", detailPath); err != nil {
						return err
					}
				}
			}
		}
	}
	if len(run.Phases) > 0 {
		if err := c.printPhaseTable(run.Phases); err != nil {
			return err
		}
		if line := formatRunMetrics(run.Phases); line != "" {
			if _, err := fmt.Fprintln(c.Stdout, line); err != nil {
				return err
			}
		}
	}
	if run.FinalReviewVerdict != "" {
		if _, err := fmt.Fprintf(c.Stdout, "Final review: %s (%s/final/final_review.md)\n", run.FinalReviewVerdict, run.RunDir); err != nil {
			return err
		}
	}
	denials, err := runner.DenialSummary(root, run)
	if err != nil {
		return err
	}
	_, err = fmt.Fprint(c.Stdout, denials)
	return err
}

func stoppedRunPhase(run model.RunState) (*model.PhaseRunRecord, int) {
	for i := range run.Phases {
		if run.Phases[i].Status == model.PhaseFailed || run.Phases[i].Status == model.PhaseBlocked {
			return &run.Phases[i], i
		}
	}
	for i := range run.Phases {
		if run.Phases[i].Status != model.PhaseCompleted {
			return &run.Phases[i], i
		}
	}
	return nil, -1
}

func describeRunStop(run model.RunState, phase *model.PhaseRunRecord, runErr error) (step, detailPath, logCmd string) {
	if phase == nil {
		if run.FinalReview && run.FinalReviewVerdict != runner.VerdictPass {
			return "final_review", run.RunDir + "/final/final_review.md", ""
		}
		return "", "", ""
	}
	var reviewErr *runner.ReviewFailedError
	if errors.As(runErr, &reviewErr) {
		report := reviewErr.Report
		if report == "" {
			report = phase.ReviewReport
		}
		return "review", report, fmt.Sprintf("reifu logs --run %s --phase %s --review", run.RunID, phase.Name)
	}
	var incompleteErr *runner.ImplementIncompleteError
	if errors.As(runErr, &incompleteErr) {
		step = "implement"
		if phase.ResumeStep == "review" {
			step = "review_fix"
		}
		log := incompleteErr.Log
		if log == "" {
			log = phase.ImplementLog
		}
		return step, log, fmt.Sprintf("reifu logs --run %s --phase %s", run.RunID, phase.Name)
	}
	var gateErr *runner.GateFailedError
	if errors.As(runErr, &gateErr) {
		step = "gate"
		if phase.ResumeStep != "" {
			step = phase.ResumeStep + " / gate"
		}
		return step, phase.ImplementLog, fmt.Sprintf("reifu logs --run %s --phase %s", run.RunID, phase.Name)
	}
	step = phase.ResumeStep
	if step == "" {
		step = "implement"
	}
	switch step {
	case "review":
		if runErr != nil && strings.Contains(runErr.Error(), "review_fix with ") {
			return "review_fix", phase.ImplementLog, fmt.Sprintf("reifu logs --run %s --phase %s", run.RunID, phase.Name)
		}
		return "review", phase.ReviewReport, fmt.Sprintf("reifu logs --run %s --phase %s --review", run.RunID, phase.Name)
	case "review_commit":
		return step, phase.ReviewReport, fmt.Sprintf("reifu logs --run %s --phase %s --review", run.RunID, phase.Name)
	default:
		return step, phase.ImplementLog, fmt.Sprintf("reifu logs --run %s --phase %s", run.RunID, phase.Name)
	}
}

// printTestSizes writes each selected phase's test size for --dry-run (spec
// 043 §2.6), only when test sizes are configured or a phase declares one.
func printTestSizes(w io.Writer, workflow model.WorkflowModel, phases []model.PhaseRunRecord) error {
	declared := slices.ContainsFunc(phases, func(p model.PhaseRunRecord) bool { return p.TestSize != "" })
	if len(workflow.TestSizes) == 0 && len(workflow.GateTestSizes) == 0 && !declared {
		return nil
	}
	for _, p := range phases {
		size := p.EffectiveTestSize()
		if p.TestSizeFinal {
			size += " (last phase)"
		}
		if _, err := fmt.Fprintf(w, "Test size: %s: %s\n", p.Name, size); err != nil {
			return err
		}
	}
	return nil
}

func printPlanHooks(w io.Writer, hooks *model.RunPlanHooks) error {
	if hooks == nil {
		return nil
	}
	for _, entry := range []struct {
		label string
		cmds  [][]string
	}{
		{"before_run", hooks.BeforeRun},
		{"before_phase", hooks.BeforePhase},
		{"after_phase", hooks.AfterPhase},
		{"after_run", hooks.AfterRun},
	} {
		for _, cmd := range entry.cmds {
			if _, err := fmt.Fprintf(w, "Hook (%s): %s\n", entry.label, model.CommandLine(cmd)); err != nil {
				return err
			}
		}
	}
	if hooks.DefaultLessons {
		if _, err := fmt.Fprintln(w, "Hook (after_run): reifu lessons extract (default)"); err != nil {
			return err
		}
	}
	return nil
}

func printSkippedPhases(w io.Writer, skipped []string) error {
	if len(skipped) == 0 {
		return nil
	}
	_, err := fmt.Fprintf(w, "スキップ: 完了済み %d 件（%s。再実行するには --force）\n", len(skipped), runner.FormatSkippedPhases(skipped))
	return err
}

func formatRunMetrics(phases []model.PhaseRunRecord) string {
	var calls, reviewRetries, gateRetries int
	var promptBytes int64
	var usage model.TokenUsage
	for _, p := range phases {
		calls += p.AgentCalls
		promptBytes += p.PromptBytes
		reviewRetries += p.ReviewAttempts
		gateRetries += p.GateAttempts
		usage.Add(p.Usage)
	}
	if calls == 0 {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Metrics: %d agent calls, %s prompts", calls, formatByteSize(promptBytes))
	if !usage.Empty() {
		fmt.Fprintf(&b, ", tokens in %d / out %d", usage.InputTokens, usage.OutputTokens)
		if usage.CacheReadInputTokens > 0 {
			fmt.Fprintf(&b, " / cache_read %d", usage.CacheReadInputTokens)
		}
		if usage.CacheCreationInputTokens > 0 {
			fmt.Fprintf(&b, " / cache_write %d", usage.CacheCreationInputTokens)
		}
	}
	fmt.Fprintf(&b, " (retries: review %d, gate %d)", reviewRetries, gateRetries)
	return b.String()
}

func formatByteSize(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MiB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KiB", float64(n)/(1<<10))
	default:
		return fmt.Sprintf("%d B", n)
	}
}
