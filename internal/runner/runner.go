package runner

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/withnic/reifu/internal/agenttrust"
	"github.com/withnic/reifu/internal/codextrust"
	"github.com/withnic/reifu/internal/compiler"
	"github.com/withnic/reifu/internal/fsx"
	"github.com/withnic/reifu/internal/model"
	"github.com/withnic/reifu/internal/scan"
	"github.com/withnic/reifu/internal/sysenv"
)

const (
	phasesDir           = "prompts/phases"
	reviewPrompt        = "prompts/review.md"
	blockedReport       = "BLOCKED_REPORT.md"
	implementStep       = "implement"
	reviewStep          = "review"
	reviewFixStep       = "review_fix"
	implementCommitStep = "implement_commit"
	reviewCommitStep    = "review_commit"
)

// DefaultTimeout is the CLI default. A zero Options.Timeout is unlimited.
const DefaultTimeout = 30 * time.Minute

type Options struct {
	Root                                           string
	Config                                         model.ReifuConfig
	Agent, Implementer, Reviewer                   string
	Phase, From                                    string
	Resume, NoReview, NoCommit, AllowDirty, DryRun bool
	FinalReview                                    bool
	NoHooks                                        bool
	Force                                          bool
	ReviewFix, ReviewFixSet                        bool
	ReviewRetries                                  int
	ReviewRetriesSet                               bool
	Timeout, HeartbeatInterval                     time.Duration
	Progress                                       io.Writer
	Diagnostics                                    io.Writer
	CodexTrust                                     func(string) string
	// AgentTrust checks a built-in agent's project trust (spec 018). Nil skips the check.
	AgentTrust      func(agent, root string) string
	ScanIdentity    scan.Identity
	Notify          model.NotifyMode
	Notifier        func(sysenv.Notification)
	EventSink       func(model.RunEvent)
	OnProgress      func(string)
	OnFinish        sysenv.CommandFactory
	OnFinishTimeout time.Duration
	// LimitsDir holds agent-limits.json; empty disables usage limit records.
	LimitsDir string
	// GateApproved returns the approved gate for Root. A nil func approves
	// nothing, so a configured gate refuses the run (ADR-017).
	GateApproved func() (model.Gate, bool, error)
}

type Plan = model.RunPlan

type Result struct {
	Plan    *Plan           `json:"plan,omitempty"`
	State   *model.RunState `json:"state,omitempty"`
	Skipped []string        `json:"-"`
	finish  func(context.Context, model.ExitCode)
}

type execution struct {
	Options
	run                       model.RunState
	implementer, reviewer     AgentCommand
	codexTrust                string
	trust                     map[string]string
	implementPath, reviewPath string
	agySettingsRel            string
	agySettingsData           []byte
	// codexScope is what was probed once per execution for the built-in codex
	// (spec 041 §2.2, spec 042 §2.2). Never persisted.
	codexScope codexScopeResult
	// codexReadOnlyWarned marks that the spec 042 §2.4 read-only cache warning
	// was written in this execution.
	codexReadOnlyWarned bool
	// lessonsSizeWarned marks that the spec 046 §2.2 large-lessons warning was
	// written in this execution.
	lessonsSizeWarned bool
	// promptAdditions holds docs/agents/<agent>.md for agents that have no
	// project file of their own for it (ADR-015).
	promptAdditions map[string][]byte
	gitRepo         bool
	// gate is the gate configuration read at the start of the run.
	gate model.Gate
	// gateWarning is set when verify_steps exist without a gate.
	gateWarning string
	ledger      *model.PhaseLedger
	skipped     []string
	eventMu     sync.Mutex
	finishedAt  time.Time
}

func (e *execution) emit(ev model.RunEvent) {
	if e.OnProgress != nil {
		if summary := formatRunProgress(ev); summary != "" {
			e.OnProgress(summary)
		}
	}
	if e.EventSink == nil {
		return
	}
	e.eventMu.Lock()
	defer e.eventMu.Unlock()
	ev.SchemaVersion = 1
	ev.Timestamp = time.Now().UTC()
	if ev.RunID == "" {
		ev.RunID = e.run.RunID
	}
	e.EventSink(ev)
}

func formatRunProgress(ev model.RunEvent) string {
	prefix := ev.Phase
	if ev.PhaseIndex > 0 && ev.PhaseTotal > 0 {
		prefix = fmt.Sprintf("%d/%d %s", ev.PhaseIndex, ev.PhaseTotal, ev.Phase)
	}
	switch ev.Type {
	case model.EventPhaseStarted:
		return prefix
	case model.EventStepStarted:
		step := formatStepAttempt(ev.Step, ev.Attempt)
		if prefix != "" && step != "" {
			return fmt.Sprintf("%s (%s)", prefix, step)
		}
		if step != "" {
			return step
		}
		return prefix
	case model.EventCommit:
		if prefix != "" {
			return fmt.Sprintf("%s (commit)", prefix)
		}
		return "commit"
	case model.EventPhaseCompleted:
		if prefix != "" {
			return fmt.Sprintf("%s (done)", prefix)
		}
	}
	return ""
}

func formatStepAttempt(step string, attempt int) string {
	if step == "" {
		return ""
	}
	if attempt > 1 {
		return fmt.Sprintf("%s #%d", step, attempt)
	}
	return step
}

func (e *execution) snapshot() *model.RunState {
	state := e.run
	state.Phases = slices.Clone(state.Phases)
	for i := range state.Phases {
		if base := state.Phases[i].CommitBase; base != nil {
			value := *base
			state.Phases[i].CommitBase = &value
		}
		state.Phases[i].DeniedCommands = slices.Clone(state.Phases[i].DeniedCommands)
		if decision := state.Phases[i].ReviewModeDecision; decision != nil {
			value := *decision
			state.Phases[i].ReviewModeDecision = &value
		}
	}
	return &state
}

func (e *execution) phaseEvent(kind model.RunEventType, i int, phase *model.PhaseRunRecord) model.RunEvent {
	return model.RunEvent{Type: kind, Phase: phase.Name, PhaseIndex: i + 1, PhaseTotal: len(e.run.Phases)}
}

func Run(ctx context.Context, opts Options) (Result, error) {
	if opts.Agent != "" && opts.Implementer != "" {
		return Result{}, fmt.Errorf("--agent and --implementer are mutually exclusive")
	}
	if opts.Resume && (opts.ReviewFixSet || opts.ReviewFix) {
		return Result{}, fmt.Errorf("--fix and --resume are mutually exclusive")
	}
	if opts.ReviewRetriesSet {
		if err := model.ValidateReviewRetries(opts.ReviewRetries); err != nil {
			return Result{}, err
		}
	}
	var selections int
	for _, selected := range []bool{opts.Phase != "", opts.From != "", opts.Resume} {
		if selected {
			selections++
		}
	}
	if selections > 1 {
		return Result{}, fmt.Errorf("--phase, --from and --resume are mutually exclusive")
	}
	if opts.Resume && opts.Force {
		return Result{}, fmt.Errorf("--resume and --force are mutually exclusive")
	}
	if opts.Resume && (opts.NoReview || opts.NoCommit) {
		return Result{}, fmt.Errorf("resume cannot be combined with --no-review or --no-commit")
	}
	if opts.Timeout < 0 {
		return Result{}, fmt.Errorf("timeout must be nonnegative")
	}
	root, err := runnerRoot(opts.Root)
	if err != nil {
		return Result{}, err
	}
	opts.Root = root
	if opts.Progress == nil {
		opts.Progress = os.Stderr
	}
	if opts.Diagnostics == nil {
		opts.Diagnostics = opts.Progress
	}
	if opts.HeartbeatInterval <= 0 {
		opts.HeartbeatInterval = 30 * time.Second
	}
	if err := checkBlocked(root); err != nil {
		return Result{}, err
	}
	e := execution{Options: opts}
	if opts.DryRun {
		if err := e.prepare(); err != nil {
			return Result{}, err
		}
		if err := e.checkLimits(); err != nil {
			return Result{}, err
		}
		if err := e.checkGate(); err != nil {
			fmt.Fprintf(e.Diagnostics, "warning: %v\n", err)
		}
		e.checkCodexTrust()
		e.checkAgentTrust()
		if err := e.checkClaudeWorktreeTrust(); err != nil {
			fmt.Fprintf(e.Diagnostics, "warning: %v\n", err)
		}
		plan := &Plan{Agent: e.implementer, ReviewFix: e.run.ReviewFix, ReviewRetries: e.run.ReviewRetries, State: e.run, CodexTrust: e.codexTrust, Trust: e.trust, StepTimeout: e.stepTimeout(), Gate: e.gatePtr(), Hooks: e.planHooks()}
		if e.reviewer.Name != "" {
			plan.Reviewer = &e.reviewer
		}
		if e.codexTrust != "" || len(e.trust) != 0 || e.gateWarning != "" {
			e.emit(model.RunEvent{Type: model.EventRunStarted, State: e.snapshot(), NetworkAccess: &e.Config.Sandbox.NetworkAccess, CodexTrust: e.codexTrust, Trust: e.trust, StepTimeout: e.stepTimeout(), Gate: e.gatePtr(), Warning: e.gateWarning})
		}
		e.emit(model.RunEvent{Type: model.EventRunPlan, Plan: plan, NetworkAccess: &e.Config.Sandbox.NetworkAccess, CodexTrust: e.codexTrust, Trust: e.trust})
		return Result{Plan: plan, Skipped: e.skipped}, nil
	}
	if err := fsx.EnsureDirWithinRoot(root, ".reifu"); err != nil {
		return Result{}, err
	}
	var result Result
	var ranPhases bool
	err = fsx.WithNamedFileLock(root, runLock, func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := checkBlocked(root); err != nil {
			return err
		}
		if err := e.prepare(); err != nil {
			return err
		}
		if err := e.checkLimits(); err != nil {
			return err
		}
		if err := e.checkGate(); err != nil {
			return err
		}
		e.checkCodexTrust()
		e.checkAgentTrust()
		if err := e.checkClaudeWorktreeTrust(); err != nil {
			return err
		}
		if err := e.preflight(ctx); err != nil {
			return err
		}
		result.State = &e.run
		result.Skipped = e.skipped
		ranPhases = e.hasPendingPhases() || (e.run.FinalReview && e.run.FinalReviewVerdict != VerdictPass && len(e.run.Phases) > 0)
		runErr := e.execute(ctx)
		return runErr
	})
	if err == nil && !opts.NoHooks && ranPhases {
		err = e.runAfterRunHook(ctx)
	}
	if opts.OnFinish != nil && !e.finishedAt.IsZero() {
		var once sync.Once
		finalErr := err
		result.finish = func(ctx context.Context, code model.ExitCode) {
			once.Do(func() { e.finishCommand(ctx, finalErr, code) })
		}
	}
	return result, err
}

// stepTimeout shows the agent step timeout; empty means unlimited.
func (e *execution) stepTimeout() string {
	if e.Timeout <= 0 {
		return ""
	}
	return e.Timeout.String()
}

func (e *execution) gatePtr() *model.Gate {
	if e.gate.Empty() {
		return nil
	}
	gate := e.gate
	return &gate
}

func (e *execution) checkCodexTrust() {
	implementer := e.implementer.Name == "codex"
	reviewer := e.reviewer.Name == "codex"
	if !implementer && !reviewer {
		return
	}
	check := e.Options.CodexTrust
	if check == nil {
		check = codextrust.DefaultStore("").Check
	}
	e.codexTrust = check(e.Root)
	builtIn := (implementer && !e.implementer.IsCustom) || (reviewer && !e.reviewer.IsCustom)
	if !builtIn || e.codexTrust == codextrust.Trusted {
		return
	}
	warning := "Codex はこのプロジェクトを信頼していないので、プロジェクトの `.codex/` の設定と rules（`deny_commands` から作った決まり）が効きません。ネットワークと承認の設定は reifu が直接渡します。rules を効かせるには、このフォルダーで `codex` を一度起動して信頼するか、`reifu codex trust` を実行してください。"
	if e.codexTrust == codextrust.Untrusted {
		warning += "明示的な untrusted は `reifu codex trust` では変えません。Codex の設定で直してください。"
	}
	fmt.Fprintln(e.Diagnostics, warning)
}

// checkAgentTrust records the trust of the built-in agents this run uses and
// warns about the ones that do not trust the project. Codex keeps its own warning.
func (e *execution) checkAgentTrust() {
	if e.Options.AgentTrust == nil {
		return
	}
	for _, agent := range []AgentCommand{e.implementer, e.reviewer} {
		if agent.Name == "" || agent.IsCustom || !slices.Contains(agenttrust.Agents, agent.Name) {
			continue
		}
		if _, done := e.trust[agent.Name]; done {
			continue
		}
		if e.trust == nil {
			e.trust = map[string]string{}
		}
		trust := e.Options.AgentTrust(agent.Name, e.Root)
		e.trust[agent.Name] = trust
		if agent.Name != agenttrust.Codex && trust != agenttrust.Trusted && trust != agenttrust.NotRequired {
			fmt.Fprintf(e.Diagnostics, "%s がこのプロジェクトを信頼していません。`reifu trust` で登録できます\n", agent.Name)
		}
	}
}

func (e *execution) checkClaudeWorktreeTrust() error {
	trust, checked := e.trust[agenttrust.Claude]
	if !checked || trust == agenttrust.Trusted || trust == agenttrust.NotRequired {
		return nil
	}
	if key := agenttrust.ClaudeWorktreeKey(e.Root); key != "" {
		return &model.ExitError{Code: model.ExitDrift, Err: fmt.Errorf(
			"Claude Code has not trusted the Git common directory %q; run reifu trust --agent claude in the worktree", key,
		)}
	}
	return nil
}

func checkBlocked(root string) error {
	path, err := projectPath(root, blockedReport)
	if err != nil {
		return err
	}
	if _, err := os.Lstat(path); err == nil {
		return &model.ExitError{Code: model.ExitDrift, Err: fmt.Errorf("resolve %s before continuing", path)}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func phaseRecord(dir, name string) (model.PhaseRunRecord, error) {
	stem := strings.TrimSuffix(name, ".md")
	if stem == "" || !strings.HasSuffix(name, ".md") || !utf8.ValidString(name) ||
		strings.ContainsAny(name, "/\\:") || strings.ContainsFunc(name, unicode.IsControl) {
		return model.PhaseRunRecord{}, fmt.Errorf("invalid phase file name %q", name)
	}
	return model.PhaseRunRecord{
		Name: stem, File: phasesDir + "/" + name, Status: model.PhasePending,
		ImplementLog: dir + "/" + stem + "_implement.log", ReviewReport: dir + "/" + stem + "_review.md",
	}, nil
}

func discover(root, dir string) ([]model.PhaseRunRecord, error) {
	path, err := projectPath(root, phasesDir)
	if err != nil {
		return nil, err
	}
	phases, err := discoverOptional(root, dir, true)
	if err != nil {
		return nil, err
	}
	if len(phases) == 0 {
		return nil, fmt.Errorf("no Markdown phases in %q", path)
	}
	return phases, nil
}

func discoverOptional(root, dir string, requireDir bool) ([]model.PhaseRunRecord, error) {
	path, err := projectPath(root, phasesDir)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(path) // ReadDir sorts by filename.
	if err != nil {
		if !requireDir && errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var phases []model.PhaseRunRecord
	seen := make(map[string]bool)
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".md") {
			continue
		}
		phase, err := phaseRecord(dir, entry.Name())
		if err != nil {
			return nil, err
		}
		key := strings.ToLower(phase.Name)
		if seen[key] {
			return nil, fmt.Errorf("phase log names collide for %q", phase.Name)
		}
		seen[key] = true
		if err := requireFile(root, phase.File); err != nil {
			return nil, err
		}
		phases = append(phases, phase)
	}
	return phases, nil
}

func requireFile(root, rel string) error {
	file, err := openRead(root, rel)
	if err != nil {
		return err
	}
	return file.Close()
}

func (e *execution) prepare() error {
	ledger, err := loadLedger(e.Root)
	if err != nil {
		return err
	}
	e.ledger = ledger
	if e.Resume {
		run, err := loadState(e.Root, checkpoint)
		if err != nil {
			return err
		}
		e.run = run
	} else {
		now := time.Now().UTC()

		// A timestamp provides readable ordering and a random suffix avoids collisions.
		var nonce [8]byte
		if _, err := rand.Read(nonce[:]); err != nil {
			return fmt.Errorf("generate run ID: %w", err)
		}
		id := fmt.Sprintf("%s-%x", now.Format("20060102T150405Z"), nonce)
		e.run = model.RunState{Version: 1, RunID: id, RunDir: runsDir + "/" + id, StartedAt: now, UpdatedAt: now,
			NoReview: e.NoReview, NoCommit: e.NoCommit, FinalReview: e.FinalReview}
		phases, err := discover(e.Root, e.run.RunDir)
		if err != nil {
			return err
		}
		e.run.Phases = phases
		// The selection below deletes from the shared array in place.
		discovered := slices.Clone(phases)
		if e.Phase != "" || e.From != "" {
			i, err := phaseIndex(e.run, firstSet(e.Phase, e.From))
			if err != nil {
				return err
			}
			if e.Phase != "" {
				e.run.Phases = phases[i : i+1]
			} else {
				e.run.Phases = phases[i:]
			}
		}
		// One decision over every phase file serves both the pending selection
		// and the last phase check (spec 043 §2.4).
		warn := e.Diagnostics
		if e.Force {
			warn = io.Discard
		}
		decisions := decidePhases(e.Root, phaseNames(discovered), e.ledger, warn)
		if !e.Force {
			e.selectPendingPhases(decisions)
		}
		for i := range e.run.Phases {
			phase := &e.run.Phases[i]
			mode, locked, err := phaseReviewMode(e.Root, phase.File)
			if err != nil {
				return err
			}
			phase.ReviewMode, phase.ReviewModeLocked = mode, locked
			if phase.TestSize, err = phaseTestSize(e.Root, phase.File); err != nil {
				return err
			}
		}
		markFinalPhase(e.run.Phases, discovered, decisions)
	}
	e.warnTestSizes()
	if e.run.FinalReview && e.run.NoCommit {
		return fmt.Errorf("--final-review requires Git commits and cannot be combined with --no-commit")
	}
	if e.Resume && e.FinalReview && !e.run.FinalReview {
		return fmt.Errorf("--final-review must be selected when starting the run")
	}
	e.run.Notify = model.NotifyMode(firstSet(string(e.Notify), string(e.run.Notify), string(e.Config.Runner.Notify), string(model.NotifyOff)))
	if err := e.run.Notify.Validate(); err != nil {
		return err
	}
	if !e.Resume || !e.run.HasSavedReviewSettings() {
		e.run.ReviewFix = e.Config.Runner.ReviewFix
		if e.ReviewFixSet || e.ReviewFix {
			e.run.ReviewFix = e.ReviewFix
		}
		e.run.ReviewRetries = e.Config.Runner.EffectiveReviewRetries()
	}
	if e.ReviewRetriesSet {
		e.run.ReviewRetries = e.ReviewRetries
	}
	// A resumed value comes from the checkpoint file.
	if err := model.ValidateReviewRetries(e.run.ReviewRetries); err != nil {
		return err
	}
	e.run.Agent = firstSet(e.Agent, e.Implementer, e.run.Agent, e.Config.Runner.EffectiveAgent())
	e.run.Reviewer = firstSet(e.Reviewer, e.run.Reviewer, e.Config.Runner.Reviewer, e.run.Agent)
	if !e.Resume && !e.Force && len(e.run.Phases) == 0 {
		fmt.Fprintln(e.Diagnostics, "実行するフェーズがない")
		return nil
	}
	if e.run.Agent == "" {
		return fmt.Errorf("missing implementation agent; specify --agent or set runner.agent in .reifu.jsonc")
	}
	e.implementer, err = ResolveAgent(e.Root, e.Config, e.run.Agent)
	if err != nil {
		return err
	}
	// Any pending phase may be raised into a review (spec 037 §2.6), but only
	// full reviews and the final review read prompts/review.md.
	phaseReviews := !e.run.NoReview && slices.ContainsFunc(e.run.Phases, func(phase model.PhaseRunRecord) bool {
		return phase.Status != model.PhaseCompleted
	})
	fullReviews := !e.run.NoReview && slices.ContainsFunc(e.run.Phases, func(phase model.PhaseRunRecord) bool {
		return phase.Status != model.PhaseCompleted && (phase.ReviewMode == "full" || phase.ReviewMode == "")
	})
	if phaseReviews || e.run.FinalReview {
		e.reviewer, err = ResolveReviewer(e.Root, e.Config, e.run.Reviewer, !e.run.ReviewFix)
		if err != nil {
			return err
		}
	}
	if e.run.FinalReview && e.run.ReviewFix {
		// The final review always rebuilds a read-only reviewer
		// (final_review.go); resolve it now so an empty tool scope stops the
		// run before any phase is implemented (spec 041 §2.1).
		if _, err := ResolveReviewer(e.Root, e.Config, e.run.Reviewer, true); err != nil {
			return err
		}
	}
	if fullReviews || e.run.FinalReview {
		if err := requireFile(e.Root, reviewPrompt); err != nil {
			return err
		}
	}
	if err := e.loadPromptAdditions(); err != nil {
		return err
	}
	if err := e.prepareAgySettings(); err != nil {
		return err
	}
	pathsToCheck := []string{checkpoint, e.run.RunDir + "/run.json", e.run.RunDir + "/summary.md", e.run.RunDir + "/" + onFinishLogName, ".reifu/run.lock"}
	if e.agySettingsRel != "" {
		pathsToCheck = append(pathsToCheck, e.agySettingsRel)
	}
	for _, rel := range pathsToCheck {
		if _, err := projectPath(e.Root, rel); err != nil {
			return err
		}
	}
	for _, phase := range e.run.Phases {
		if phase.Status == model.PhaseCompleted {
			continue
		}
		for _, rel := range []string{phase.File, phase.ImplementLog, phase.ReviewReport, e.run.RunDir + "/" + phase.Name + "_commands.json"} {
			if _, err := projectPath(e.Root, rel); err != nil {
				return err
			}
		}
	}
	return nil
}

// reviewModeLockSuffixes follow a review mode to forbid lowering it (spec 037).
var reviewModeLockSuffixes = []string{"（固定）", "(固定)", "(locked)"}

// phaseReviewMode reads the phase file's review mode and whether it is locked.
func phaseReviewMode(root, file string) (string, bool, error) {
	body, err := readText(root, file)
	if err != nil {
		return "", false, err
	}
	for _, line := range strings.Split(string(body), "\n") {
		line = strings.TrimSpace(line)
		value, found := strings.CutPrefix(line, "* **レビュー**:")
		if !found {
			value, found = strings.CutPrefix(line, "* **Review**:")
		}
		if found {
			value = strings.TrimSpace(value)
			for _, mode := range reviewModes {
				rest, ok := strings.CutPrefix(value, mode)
				if !ok {
					continue
				}
				if rest = strings.TrimSpace(rest); rest == "" {
					return mode, false, nil
				}
				if slices.Contains(reviewModeLockSuffixes, rest) {
					return mode, true, nil
				}
			}
			return "", false, fmt.Errorf("%s: invalid review mode %q (use full, light, or none)", file, value)
		}
		if strings.HasPrefix(line, "## ") {
			break
		}
	}
	return "", false, nil
}

// FormatSkippedPhases formats skipped phase names concisely for human output.
func FormatSkippedPhases(names []string) string {
	if len(names) <= 3 {
		return strings.Join(names, ", ")
	}
	return fmt.Sprintf("%s 〜 %s", names[0], names[len(names)-1])
}

// phaseTestSize reads the phase file's declared test size (spec 043 §2.3):
// the first "* **テスト**:" or "* **Tests**:" line before the first "## "
// heading. No line is "" (the full tests).
func phaseTestSize(root, file string) (string, error) {
	body, err := readText(root, file)
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(string(body), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "## ") {
			break
		}
		value, found := strings.CutPrefix(line, "* **テスト**:")
		if !found {
			value, found = strings.CutPrefix(line, "* **Tests**:")
		}
		if !found {
			continue
		}
		switch value = strings.TrimSpace(value); value {
		case model.TestSizeSmall, model.TestSizeMedium, model.TestSizeFull:
			return value, nil
		case model.TestSizeLarge:
			return "", fmt.Errorf("%s: test size \"large\" is not run by reifu (use small, medium, or full; describe large tests as manual checks)", file)
		}
		return "", fmt.Errorf("%s: invalid test size %q (use small, medium, or full)", file, value)
	}
	return "", nil
}

// markFinalPhase marks the last selected phase when no phase file after it
// (in discover order) is pending (spec 043 §2.4).
func markFinalPhase(selected, all []model.PhaseRunRecord, decisions map[string]phaseDecision) {
	if len(selected) == 0 {
		return
	}
	last := &selected[len(selected)-1]
	at := slices.IndexFunc(all, func(phase model.PhaseRunRecord) bool { return phase.Name == last.Name })
	if at < 0 {
		return
	}
	for _, later := range all[at+1:] {
		if !decisions[strings.ToLower(later.Name)].completed {
			return
		}
	}
	last.TestSizeFinal = true
}

// testSizesWarning is shown when phases declare sizes that nothing configures
// (spec 043 §2.6).
const testSizesWarning = "warning: phases declare test sizes, but workflow.test_sizes and workflow.gate_test_sizes are empty; every phase runs the full verification"

func (e *execution) warnTestSizes() {
	if len(e.Config.Workflow.TestSizes) != 0 || len(e.Config.Workflow.GateTestSizes) != 0 {
		return
	}
	if slices.ContainsFunc(e.run.Phases, func(phase model.PhaseRunRecord) bool {
		return phase.Status != model.PhaseCompleted && phase.EffectiveTestSize() != model.TestSizeFull
	}) {
		fmt.Fprintln(e.Diagnostics, testSizesWarning)
	}
}

func (e *execution) selectPendingPhases(decisions map[string]phaseDecision) {
	var skipped []string
	e.run.Phases = slices.DeleteFunc(e.run.Phases, func(phase model.PhaseRunRecord) bool {
		if decisions[strings.ToLower(phase.Name)].completed {
			skipped = append(skipped, phase.Name)
			return true
		}
		return false
	})
	e.skipped = skipped
	if len(skipped) > 0 {
		fmt.Fprintf(e.Diagnostics, "完了済みフェーズ %d 件をスキップしました: %s（再実行するには --force）\n", len(skipped), FormatSkippedPhases(skipped))
	}
}

func firstSet(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func (e *execution) preflight(ctx context.Context) error {
	var err error
	finalPending := e.run.FinalReview && e.run.FinalReviewVerdict != VerdictPass && len(e.run.Phases) > 0
	if e.run.Summary().Status == model.PhaseCompleted && !finalPending {
		return nil
	}
	var needsImplementer bool
	needsReviewer := finalPending
	gateCanFix := !e.gate.Empty() && e.gate.Retries > 0
	for _, phase := range e.run.Phases {
		if phase.Status == model.PhaseCompleted {
			continue
		}
		step := resumeStep(phase)
		// An undecided none phase that implements again may still be raised.
		mayRaise := phase.ReviewMode == "none" && phase.ReviewModeDecision == nil && step == implementStep
		phaseReview := !e.run.NoReview && (phase.ReviewMode != "none" || mayRaise)
		needsImplementer = needsImplementer || step == implementStep || (step == implementCommitStep && gateCanFix) ||
			(phaseReview && !e.run.ReviewFix && step != reviewCommitStep && e.run.ReviewRetries > 0)
		needsReviewer = needsReviewer || (phaseReview && (step != reviewCommitStep || (e.run.ReviewFix && gateCanFix)))
	}
	if needsImplementer {
		e.implementPath, err = lookPath(e.Root, e.implementer)
		if err != nil {
			return err
		}
	}
	if needsReviewer {
		e.reviewPath, err = lookPath(e.Root, e.reviewer)
		if err != nil {
			return err
		}
	}
	e.probeCodexFor(ctx, needsImplementer, needsReviewer)
	e.gitRepo, err = IsGitRepo(ctx, e.Root)
	if e.run.NoCommit {
		return ctx.Err()
	}
	if err != nil {
		return err
	}
	if !e.gitRepo {
		return fmt.Errorf("%q is not a Git worktree", e.Root)
	}
	if err := requireWorktreeRoot(ctx, e.Root); err != nil {
		return err
	}
	if finalPending && !e.Resume {
		e.run.FinalReviewBase, err = currentHead(ctx, e.Root)
		if err != nil {
			return err
		}
		if e.run.FinalReviewBase == "" {
			return fmt.Errorf("--final-review requires an initial Git commit")
		}
	}
	if !e.AllowDirty {
		status, err := StatusPorcelain(ctx, e.Root)
		if err != nil {
			return err
		}
		if status != "" {
			if e.Resume {
				for _, phase := range e.run.Phases {
					if phase.Status != model.PhaseFailed && phase.Status != model.PhaseBlocked {
						continue
					}
					if saved := phase.FailureWorktree; saved != nil {
						current, err := snapshotWorktree(ctx, e.Root)
						if err == nil {
							changed := snapshotChanges(saved, current)
							if len(changed) == 0 && saved.Head == current.Head {
								return nil
							}
							if len(changed) > 0 {
								return fmt.Errorf("Git worktree has changes since the failed phase; inspect them and use --resume --allow-dirty to continue: %q", changed)
							}
						}
					}
					break
				}
				return fmt.Errorf("Git worktree has uncommitted changes that could not be matched to the failed phase; inspect them and use --resume --allow-dirty to continue:\n%s", status)
			}
			return fmt.Errorf("Git worktree has uncommitted changes; commit or stash them, or use --allow-dirty to continue")
		}
	}
	return nil
}

func (e *execution) save() error {
	e.run.UpdatedAt = time.Now().UTC()
	data, err := json.MarshalIndent(e.run, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	// Write the run snapshot before the latest checkpoint so readers that
	// discover the run via checkpoint can immediately open run.json.
	if err := fsx.WriteFileAtomic(e.Root, e.run.RunDir+"/run.json", data); err != nil {
		return err
	}
	return fsx.WriteFileAtomic(e.Root, checkpoint, data)
}

func (e *execution) execute(ctx context.Context) (runErr error) {
	project := firstSet(e.Config.Project.Name, filepath.Base(e.Root))
	var phaseName string
	if e.run.Notify == model.NotifyEnd || e.run.Notify == model.NotifyPhase {
		defer func() {
			summary := e.run.Summary()
			if runErr == nil {
				e.notify(fmt.Sprintf("%s: completed (%d/%d)", project, summary.Completed, summary.Total), true)
				return
			}
			status := "failed"
			switch {
			case summary.Status == model.PhaseBlocked:
				status = "blocked"
			case errors.Is(runErr, context.DeadlineExceeded):
				status = "timed out"
			case errors.Is(runErr, context.Canceled):
				status = "canceled"
			}
			if phaseName != "" {
				status += " at " + phaseName
			}
			e.notify(fmt.Sprintf("%s: %s (%d/%d completed)", project, status, summary.Completed, summary.Total), false)
		}()
	}
	if err := fsx.EnsureDirWithinRoot(e.Root, e.run.RunDir); err != nil {
		return err
	}
	if e.agySettingsRel != "" {
		if err := fsx.WriteFileAtomic(e.Root, e.agySettingsRel, e.agySettingsData); err != nil {
			return err
		}
	}
	if err := e.save(); err != nil {
		return err
	}
	if e.EventSink != nil {
		e.emit(model.RunEvent{Type: model.EventRunStarted, State: e.snapshot(), NetworkAccess: &e.Config.Sandbox.NetworkAccess, CodexTrust: e.codexTrust, Trust: e.trust, StepTimeout: e.stepTimeout(), Gate: e.gatePtr(), Warning: e.gateWarning})
	}
	defer func() {
		e.finishedAt = time.Now().UTC()
		if e.EventSink != nil {
			event := e.terminalEvent(runErr)
			event.State = e.snapshot()
			e.emit(event)
		}
	}()
	if !e.Resume && !e.Force && len(e.run.Phases) == 0 {
		e.summary()
	}
	if !e.NoHooks && e.hasPendingPhases() && e.Config.Runner.Hooks != nil && len(e.Config.Runner.Hooks.BeforeRun) > 0 {
		if err := e.runHookCommands(ctx, hookBeforeRun, e.Config.Runner.Hooks.BeforeRun, e.run.RunDir+"/"+hookBeforeRun+".log", "", 0); err != nil {
			return err
		}
	}
	for i := range e.run.Phases {
		phase := &e.run.Phases[i]
		if phase.Status == model.PhaseCompleted {
			continue
		}
		phaseName = phase.Name
		if err := e.executePhase(ctx, i, phase); err != nil {
			return err
		}
		e.summary()
		if e.run.Notify == model.NotifyPhase {
			summary := e.run.Summary()
			if summary.Completed < summary.Total {
				e.notify(fmt.Sprintf("%s: completed %s (%d/%d)", project, phaseName, summary.Completed, summary.Total), true)
			}
		}
	}
	if e.run.FinalReview && e.run.FinalReviewVerdict != VerdictPass && len(e.run.Phases) > 0 {
		phaseName = "final review"
		return e.reviewRun(ctx)
	}
	return nil
}

func (e *execution) terminalEvent(runErr error) model.RunEvent {
	event := model.RunEvent{Type: model.EventRunCompleted, Status: model.PhaseCompleted}
	if runErr != nil {
		event.Type, event.Status, event.Error = model.EventRunFailed, model.PhaseFailed, runErr.Error()
		if e.run.Summary().Status == model.PhaseBlocked {
			event.Status = model.PhaseBlocked
		}
		event.DeniedCommands = e.collectDeniedCommands()
	}
	return event
}

func (e *execution) notify(message string, success bool) {
	n := sysenv.Notification{Title: "reifu run", Message: message, Success: success}
	if e.Notifier != nil {
		e.Notifier(n)
		return
	}
	sysenv.Notify(n, e.Progress)
}

func (e *execution) summary() {
	var body strings.Builder
	fmt.Fprintf(&body, "# Run %s\n\n| Phase | Status | Implementation | Review | Duration (ms) | Reports |\n| --- | --- | --- | --- | ---: | --- |\n", e.run.RunID)
	for _, p := range e.run.Phases {
		reports := ""
		if p.ImplementLog != "" {
			reports = fmt.Sprintf("[log](%s)", summaryLink(e.run.RunDir, p.ImplementLog))
		} else {
			reports = "(phase ledger)"
		}
		if p.ReviewMode != "none" && p.ReviewReport != "" && (!e.run.NoReview || p.ReviewVerdict != "") {
			reports += fmt.Sprintf(" [review](%s)", summaryLink(e.run.RunDir, p.ReviewReport))
		}
		if p.CommandsLog != "" {
			reports += fmt.Sprintf(" [commands](%s)", summaryLink(e.run.RunDir, p.CommandsLog))
		}
		status := string(p.Status)
		if p.FailureKind == model.FailureUsageLimit {
			status += " (usage limit, reset time unknown)"
			if p.LimitUntil != nil {
				status = fmt.Sprintf("%s (usage limit until %s)", p.Status, FormatLimitTime(*p.LimitUntil))
			}
		}
		fmt.Fprintf(&body, "| %s | %s | %s | %s | %d | %s |\n",
			strings.ReplaceAll(p.Name, "|", "\\|"), status, p.ImplementCommit, p.ReviewCommit, p.DurationMS, reports)
	}
	denials, err := DenialSummary(e.Root, e.run)
	if err != nil {
		fmt.Fprintf(e.Diagnostics, "warning: build run summary: %v\n", err)
	}
	body.WriteString(denials)
	if e.run.FinalReviewVerdict != "" {
		fmt.Fprintf(&body, "\nFinal review: [%s](final/final_review.md)\n", e.run.FinalReviewVerdict)
	}
	if err := fsx.WriteFileAtomic(e.Root, e.run.RunDir+"/summary.md", []byte(body.String())); err != nil {
		fmt.Fprintf(e.Diagnostics, "warning: write run summary: %v\n", err)
	}
}

// DenialSummary renders step-specific advice from the detailed command log.
func DenialSummary(root string, run model.RunState) (string, error) {
	var commands, tools, unknown []string
	var readErr error
	for _, phase := range run.Phases {
		// The denied list is built from the command log, so a phase without
		// denials has nothing to show and its log is not read.
		if len(phase.DeniedCommands) == 0 {
			continue
		}
		log, err := ReadPhaseCommands(root, run, phase.Name)
		if err != nil {
			if phase.CommandsLog == "" && errors.Is(err, os.ErrNotExist) {
				for _, label := range phase.DeniedCommands {
					unknown = append(unknown, fmt.Sprintf("- %s: %q", phase.Name, label))
				}
			} else {
				readErr = errors.Join(readErr, fmt.Errorf("read command history for phase %q: %w", phase.Name, err))
			}
			continue
		}
		seen := make(map[string]bool)
		for _, rec := range log.Commands {
			label := firstSet(rec.Command, rec.Tool)
			if rec.Status != model.CommandDenied || rec.DeniedBy != "headless_auto_deny" || !slices.Contains(phase.DeniedCommands, label) {
				continue
			}
			seen[label] = true
			var dest *[]string
			var line string
			if deniedShellCommand(rec.Agent, rec.Tool) {
				dest = &commands
				line = fmt.Sprintf("- %s: %q", phase.Name, label)
			} else {
				dest = &tools
				line = fmt.Sprintf("- %s: %s", phase.Name, toolDenialAdvice(rec))
			}
			if !slices.Contains(*dest, line) {
				*dest = append(*dest, line)
			}
		}
		for _, label := range phase.DeniedCommands {
			if !seen[label] {
				readErr = errors.Join(readErr, fmt.Errorf("command history for phase %q is missing denied action %q", phase.Name, label))
			}
		}
	}
	var body strings.Builder
	if len(commands) > 0 {
		body.WriteString("\n## Denied commands\n\nCandidates to review for `permissions.allow_commands` in `.reifu.jsonc` before `reifu run --resume`:\n\n")
		body.WriteString(strings.Join(commands, "\n") + "\n")
	}
	if len(tools) > 0 {
		body.WriteString("\n## Denied tools\n\n" + strings.Join(tools, "\n") + "\n")
	}
	if len(unknown) > 0 {
		body.WriteString("\n## Denied actions\n\n" + strings.Join(unknown, "\n") + "\n")
	}
	return body.String(), readErr
}

func summaryLink(runDir, rel string) string {
	dir, file := filepath.ToSlash(filepath.Dir(rel)), filepath.Base(rel)
	if dir == runDir {
		return markdownLink(file)
	}
	return "../" + markdownLink(filepath.Base(dir)) + "/" + markdownLink(file)
}

func (e *execution) collectDeniedCommands() []string {
	var denied []string
	for _, p := range e.run.Phases {
		for _, cmd := range p.DeniedCommands {
			if !slices.Contains(denied, cmd) {
				denied = append(denied, cmd)
			}
		}
	}
	return denied
}

func (e *execution) fail(ctx context.Context, i int, phase *model.PhaseRunRecord, err error) error {
	phase.Status = model.PhaseFailed
	if model.ExitCodeOf(err) == model.ExitDrift {
		phase.Status = model.PhaseBlocked
	}
	phase.Error = err.Error()
	phase.FailureWorktree = nil
	if e.gitRepo && !e.run.NoCommit && ctx.Err() == nil {
		if snapshot, snapshotErr := snapshotWorktree(ctx, e.Root); snapshotErr == nil {
			phase.FailureWorktree = snapshot
			fmt.Fprintln(e.Diagnostics, "After resolving the failure, run reifu run --resume.")
		}
	}
	applyLimit(phase, err)
	saveErr := e.save()
	e.summary()
	event := e.phaseEvent(model.EventPhaseFailed, i, phase)
	event.Status, event.Error, event.ElapsedMS = phase.Status, phase.Error, phase.DurationMS
	event.FailureKind, event.LimitAgent, event.LimitUntil, event.LimitMessage = phase.FailureKind, phase.LimitAgent, phase.LimitUntil, phase.LimitMessage
	event.GateCommand, event.Timeout = phase.GateCommand, phase.Timeout
	event.ReviewVerdict = phase.ReviewVerdict
	event.DeniedCommands = slices.Clone(phase.DeniedCommands)
	e.emit(event)
	return &model.ExitError{Code: stepExitCode(err), Field: phase.Name, Err: errors.Join(err, saveErr)}
}

func runnerRoot(dir string) (string, error) {
	root, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("locate home directory: %w", err)
	}
	rootInfo, err := os.Stat(root)
	if err != nil {
		return "", err
	}
	if !rootInfo.IsDir() {
		return "", fmt.Errorf("project root %q is not a directory", root)
	}
	if homeInfo, err := os.Stat(home); err == nil && os.SameFile(rootInfo, homeInfo) {
		return "", fmt.Errorf("refusing to run in home directory %q", root)
	}
	return root, nil
}

func (e *execution) prepareAgySettings() error {
	needsAgyImpl := !e.implementer.IsCustom && e.implementer.Name == "agy"
	needsAgyRev := (!e.run.NoReview || e.run.FinalReview) && !e.reviewer.IsCustom && e.reviewer.Name == "agy"
	if needsAgyImpl || needsAgyRev {
		data, ok, err := compiler.CompileAgySettings(e.Config.ForAgent(model.AgentAgy))
		if err != nil {
			return err
		}
		if ok {
			e.agySettingsRel = e.run.RunDir + "/agy-settings.json"
			e.agySettingsData = data
			if needsAgyImpl {
				e.implementer = withAgySettings(e.implementer, e.agySettingsRel)
			}
			if needsAgyRev {
				e.reviewer = withAgySettings(e.reviewer, e.agySettingsRel)
			}
		}
	}
	return nil
}
