package runner

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/withnic/reifu/internal/agenttrust"
	"github.com/withnic/reifu/internal/fsx"
	"github.com/withnic/reifu/internal/model"
	"github.com/withnic/reifu/internal/scan"
	"github.com/withnic/reifu/internal/sysenv"
)

const specReviewsDir = ".reifu/spec-reviews"

var specReference = regexp.MustCompile("docs/specs/[a-zA-Z0-9][a-zA-Z0-9_.-]*\\.md")

type SpecReviewOptions struct {
	Root                         string
	Config                       model.ReifuConfig
	Agent, Reviewer              string
	Phases, Specs                []string
	ReviewFix, ReviewFixSet      bool
	ReviewRetries                int
	ReviewRetriesSet             bool
	NoCommit, AllowDirty, DryRun bool
	Timeout, HeartbeatInterval   time.Duration
	TimeoutSet                   bool
	Progress, Diagnostics        io.Writer
	CodexTrust                   func(string) string
	AgentTrust                   func(agent, root string) string
	CheckLinks, CheckStatus      func() error
	ScanIdentity                 scan.Identity
	LimitsDir                    string
	Notify                       model.NotifyMode
	Notifier                     func(sysenv.Notification)
	EventSink                    func(model.SpecReviewEvent)
	OnProgress                   func(string)
}

type SpecReviewResult struct {
	Plan   *model.SpecReviewPlan   `json:"plan,omitempty"`
	Record *model.SpecReviewRecord `json:"record,omitempty"`
}

type specReviewExecution struct {
	execution
	opts    SpecReviewOptions
	record  model.SpecReviewRecord
	targets string
	base    string
	report  strings.Builder
}

func resolveSpecReviewTargets(root string, requestedPhases, requestedSpecs []string) (model.SpecReviewPlan, string, error) {
	plan := model.SpecReviewPlan{Root: root, Phases: []string{}, Specs: []string{}, DesignDocs: []string{}}
	ledger, err := loadLedger(root)
	if err != nil {
		return plan, "", err
	}
	phases, err := discoverOptional(root, "", false)
	if err != nil {
		return plan, "", err
	}
	names := phaseNames(phases)
	decisions := decidePhases(root, names, ledger, nil)
	selected := names
	if len(requestedPhases) > 0 {
		normalized := make([]string, 0, len(requestedPhases))
		for _, name := range requestedPhases {
			if name == "" || strings.Contains(name, "..") || strings.ContainsAny(name, "/\\:") {
				return plan, "", fmt.Errorf("invalid phase name %q", name)
			}
			if strings.HasSuffix(strings.ToLower(name), ".md") {
				name = name[:len(name)-3] + ".md"
			}
			normalized = append(normalized, name)
		}
		selected, err = resolvePhaseNames(names, normalized)
		if err != nil {
			return plan, "", err
		}
	}
	var contextList strings.Builder
	contextList.WriteString("\n\n## 対象フェーズ\n")
	for _, name := range selected {
		status := model.LedgerPending
		if decisions[strings.ToLower(name)].completed {
			if len(requestedPhases) == 0 {
				continue
			}
			status = model.LedgerCompleted
		}
		rel := phasesDir + "/" + name + ".md"
		plan.Phases = append(plan.Phases, name)
		fmt.Fprintf(&contextList, "- %q (%s)\n", rel, status)
		if len(requestedSpecs) > 0 {
			continue
		}
		body, err := readText(root, rel)
		if err != nil {
			return plan, "", fmt.Errorf("read phase %q: %w", rel, err)
		}
		for _, spec := range specReference.FindAllString(string(body), -1) {
			if strings.EqualFold(spec, "docs/specs/README.md") || slices.Contains(plan.Specs, spec) {
				continue
			}
			if requireFile(root, spec) == nil {
				plan.Specs = append(plan.Specs, spec)
			}
		}
	}
	if len(plan.Phases) == 0 && len(requestedSpecs) == 0 {
		return plan, "", fmt.Errorf("未完了のフェーズがありません。--phase または --spec で対象を指定してください")
	}
	for _, spec := range requestedSpecs {
		// Validate before removing redundant components from the path.
		spec = strings.ReplaceAll(spec, "\\", "/")
		data, err := readText(root, spec)
		if err != nil {
			return plan, "", fmt.Errorf("read specification %q: %w", spec, err)
		}
		if !utf8.Valid(data) {
			return plan, "", fmt.Errorf("specification %q is not valid UTF-8", spec)
		}
		plan.Specs = append(plan.Specs, path.Clean(spec))
	}
	slices.Sort(plan.Specs)
	plan.Specs = slices.Compact(plan.Specs)

	const designDir = "docs/design"
	location, err := projectPath(root, designDir)
	if err != nil {
		return plan, "", err
	}
	entries, err := os.ReadDir(location)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return plan, "", fmt.Errorf("list %s: %w", designDir, err)
	}
	for _, entry := range entries {
		rel := designDir + "/" + entry.Name()
		if strings.HasSuffix(rel, ".md") && requireFile(root, rel) == nil {
			plan.DesignDocs = append(plan.DesignDocs, rel)
		}
	}
	contextList.WriteString("\n## 対象仕様書\n")
	for _, spec := range plan.Specs {
		fmt.Fprintf(&contextList, "- %q\n", spec)
	}
	contextList.WriteString("\n## 設計書\n")
	for _, doc := range plan.DesignDocs {
		fmt.Fprintf(&contextList, "- %q\n", doc)
	}
	return plan, contextList.String(), nil
}

func RunSpecReview(ctx context.Context, opts SpecReviewOptions) (SpecReviewResult, error) {
	root, err := runnerRoot(opts.Root)
	if err != nil {
		return SpecReviewResult{}, err
	}
	if opts.Timeout < 0 {
		return SpecReviewResult{}, fmt.Errorf("timeout must be nonnegative")
	}
	if err := checkBlocked(root); err != nil {
		return SpecReviewResult{}, err
	}
	if opts.Timeout == 0 && !opts.TimeoutSet {
		opts.Timeout = DefaultTimeout
		if configured, ok := opts.Config.StepTimeout(); ok {
			opts.Timeout = configured
		}
	}
	if opts.Progress == nil {
		opts.Progress = os.Stderr
	}
	if opts.Diagnostics == nil {
		opts.Diagnostics = opts.Progress
	}
	if opts.HeartbeatInterval <= 0 {
		opts.HeartbeatInterval = 30 * time.Second
	}
	if opts.AgentTrust == nil {
		opts.AgentTrust = agenttrust.DefaultStore("").Check
	}
	s := &specReviewExecution{opts: opts, execution: execution{Options: Options{
		Root: root, Config: opts.Config, DryRun: opts.DryRun, Timeout: opts.Timeout, HeartbeatInterval: opts.HeartbeatInterval,
		Progress: opts.Progress, Diagnostics: opts.Diagnostics, CodexTrust: opts.CodexTrust, AgentTrust: opts.AgentTrust,
		ScanIdentity: opts.ScanIdentity, LimitsDir: opts.LimitsDir,
	}}}
	var result SpecReviewResult
	run := func() error {
		if err := ctx.Err(); err != nil {
			return &model.ExitError{Code: model.ExitDrift, Err: err}
		}
		if err := checkBlocked(root); err != nil {
			return err
		}
		plan, err := s.prepare(ctx)
		if err != nil {
			return err
		}
		if opts.DryRun {
			result.Plan = &plan
			s.publish(model.SpecReviewEvent{Type: model.EventSpecReviewPlan, Plan: &plan})
			return nil
		}
		if err := s.start(plan); err != nil {
			return err
		}
		result.Record = &s.record
		return s.finish(s.review(ctx))
	}
	if opts.DryRun {
		err = run()
	} else {
		if _, err := fsx.PathWithoutLinks(root, specReviewsDir); err != nil {
			return result, err
		}
		if err := fsx.EnsureDirWithinRoot(root, ".reifu"); err != nil {
			return result, err
		}
		err = fsx.WithNamedFileLock(root, runLock, run)
	}
	return result, err
}

func (s *specReviewExecution) prepare(ctx context.Context) (model.SpecReviewPlan, error) {
	o, cfg := s.opts, s.Config.Runner
	plan, targets, err := resolveSpecReviewTargets(s.Root, o.Phases, o.Specs)
	if err != nil {
		return plan, err
	}
	s.targets = targets
	plan.ReviewFix, plan.ReviewRetries = cfg.ReviewFix, cfg.EffectiveReviewRetries()
	if o.ReviewFixSet || o.ReviewFix {
		plan.ReviewFix = o.ReviewFix
	}
	if o.ReviewRetriesSet || o.ReviewRetries != 0 {
		plan.ReviewRetries = o.ReviewRetries
	}
	if err := model.ValidateReviewRetries(plan.ReviewRetries); err != nil {
		return plan, err
	}
	plan.NoCommit, plan.Timeout = o.NoCommit, s.Timeout.String()
	plan.Notify = model.NotifyMode(firstSet(string(o.Notify), string(cfg.Notify), string(model.NotifyOff)))
	if err := plan.Notify.Validate(); err != nil {
		return plan, err
	}
	agent := firstSet(o.Agent, cfg.EffectiveAgent())
	reviewer := firstSet(o.Reviewer, cfg.Reviewer, agent)
	if reviewer == "" {
		return plan, fmt.Errorf("missing reviewer; specify --reviewer or set runner.reviewer or runner.agent")
	}
	s.reviewer, err = ResolveReviewer(s.Root, s.Config, reviewer, !plan.ReviewFix)
	if err != nil {
		return plan, err
	}
	plan.Reviewer = s.reviewer.Name
	if !plan.ReviewFix && plan.ReviewRetries > 0 {
		if agent == "" {
			return plan, fmt.Errorf("missing revision agent; specify --agent or set runner.agent")
		}
		s.implementer, err = ResolveAgent(s.Root, s.Config, agent)
		if err != nil {
			return plan, err
		}
		plan.Agent = s.implementer.Name
	}
	if err := s.checkLimits(); err != nil {
		return plan, &model.ExitError{Code: model.ExitDrift, Err: err}
	}
	s.checkCodexTrust()
	s.checkAgentTrust()
	if err := s.checkClaudeWorktreeTrust(); err != nil {
		if !o.DryRun {
			return plan, err
		}
		fmt.Fprintf(s.Diagnostics, "warning: %v\n", err)
	}
	_, err = scan.Open(ctx, s.Root)
	if err := ctx.Err(); err != nil {
		return plan, &model.ExitError{Code: model.ExitDrift, Err: err}
	}
	if err != nil && !errors.Is(err, scan.ErrNotRepository) {
		return plan, err
	}
	s.gitRepo = err == nil
	if s.gitRepo {
		if err := requireWorktreeRoot(ctx, s.Root); err != nil {
			return plan, err
		}
		status, err := StatusPorcelain(ctx, s.Root)
		if err != nil {
			return plan, err
		}
		if status != "" && !o.AllowDirty {
			return plan, fmt.Errorf("Git worktree has uncommitted changes; inspect them and use --allow-dirty")
		}
		s.base, err = currentHead(ctx, s.Root)
		if err != nil {
			return plan, err
		}
	}
	if o.DryRun {
		return plan, nil
	}
	if s.implementer.Name != "" {
		s.implementPath, err = lookPath(s.Root, s.implementer)
		if err != nil {
			return plan, err
		}
	}
	s.reviewPath, err = lookPath(s.Root, s.reviewer)
	if err != nil {
		return plan, err
	}
	s.probeCodexFor(ctx, s.implementer.Name != "", true)
	return plan, s.loadPromptAdditions()
}

func (s *specReviewExecution) start(plan model.SpecReviewPlan) error {
	now := time.Now().UTC()
	var nonce [8]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return fmt.Errorf("generate spec review ID: %w", err)
	}
	id := fmt.Sprintf("%s-%x", now.Format("20060102T150405Z"), nonce)
	dir := specReviewsDir + "/" + id
	s.record = model.SpecReviewRecord{
		Version: 1, ReviewID: id, ReviewDir: dir, StartedAt: now, Status: model.SpecReviewRunning,
		Agent: plan.Agent, Reviewer: plan.Reviewer, ReviewFix: plan.ReviewFix, ReviewRetries: plan.ReviewRetries,
		NoCommit: plan.NoCommit, Notify: plan.Notify, Phases: plan.Phases, Specs: plan.Specs, DesignDocs: plan.DesignDocs,
		ChangedFiles: []string{}, ReviewReport: dir + "/review.md",
	}
	// The shared agent runner uses this state for progress and artifact paths.
	s.run = model.RunState{RunID: id, RunDir: dir, ReviewFix: plan.ReviewFix, Phases: make([]model.PhaseRunRecord, 1)}
	if err := s.prepareAgySettings(); err != nil {
		return err
	}
	if err := fsx.EnsureDirWithinRoot(s.Root, specReviewsDir); err != nil {
		return err
	}
	location, err := fsx.PathWithoutLinks(s.Root, dir)
	if err != nil {
		return err
	}
	if err := os.Mkdir(location, 0755); err != nil {
		return fmt.Errorf("create review directory %q: %w", dir, err)
	}
	if s.agySettingsRel != "" {
		if err := fsx.WriteFileAtomic(s.Root, s.agySettingsRel, s.agySettingsData); err != nil {
			return err
		}
	}
	if err := s.save(); err != nil {
		return err
	}
	if s.opts.EventSink != nil {
		s.execution.EventSink = func(ev model.RunEvent) {
			s.publish(model.SpecReviewEvent{Type: model.SpecReviewEventType(ev.Type), Step: ev.Step, Agent: ev.Agent,
				Attempt: ev.Attempt, Path: ev.Path, Text: ev.Text, ElapsedMS: ev.ElapsedMS})
		}
	}
	s.publish(model.SpecReviewEvent{Type: model.EventSpecReviewStarted, Status: s.record.Status, Record: s.snapshot()})
	return nil
}

func (s *specReviewExecution) snapshot() *model.SpecReviewRecord {
	record := s.record
	record.Phases = slices.Clone(record.Phases)
	record.Specs = slices.Clone(record.Specs)
	record.DesignDocs = slices.Clone(record.DesignDocs)
	record.ChangedFiles = slices.Clone(record.ChangedFiles)
	record.DeniedCommands = slices.Clone(record.DeniedCommands)
	return &record
}

func (s *specReviewExecution) publish(event model.SpecReviewEvent) {
	if s.opts.OnProgress != nil {
		switch event.Type {
		case model.EventSpecReviewStepStarted:
			if step := formatStepAttempt(event.Step, event.Attempt); step != "" {
				s.opts.OnProgress(step)
			}
		case model.EventSpecReviewCommit:
			s.opts.OnProgress("commit")
		}
	}
	if s.opts.EventSink != nil {
		event.SchemaVersion, event.Timestamp, event.ReviewID = 1, time.Now().UTC(), s.record.ReviewID
		s.opts.EventSink(event)
	}
}

func (s *specReviewExecution) save() error {
	s.record.UpdatedAt = time.Now().UTC()
	data, err := json.MarshalIndent(s.record, "", "  ")
	if err != nil {
		return fmt.Errorf("encode review record: %w", err)
	}
	return fsx.WriteFileAtomic(s.Root, s.record.ReviewDir+"/review.json", append(data, '\n'))
}

func (s *specReviewExecution) finish(runErr error) error {
	r := &s.record
	kind := model.EventSpecReviewCompleted
	r.Status = model.SpecReviewCompleted
	if runErr == nil {
		runErr = s.save()
	}
	if runErr != nil {
		kind = model.EventSpecReviewFailed
		r.Status, r.Error = model.SpecReviewFailed, runErr.Error()
		if model.ExitCodeOf(runErr) == model.ExitDrift {
			r.Status = model.SpecReviewBlocked
		}
		var failure model.PhaseRunRecord
		applyLimit(&failure, runErr)
		r.FailureKind = firstSet(r.FailureKind, failure.FailureKind)
		r.LimitAgent, r.LimitUntil, r.LimitMessage = failure.LimitAgent, failure.LimitUntil, failure.LimitMessage
		runErr = &model.ExitError{Code: stepExitCode(runErr), Err: errors.Join(runErr, s.save())}
	}
	s.publish(model.SpecReviewEvent{Type: kind, Status: r.Status, Commit: r.Commit, Error: r.Error,
		FailureKind: r.FailureKind, DeniedCommands: slices.Clone(r.DeniedCommands), Record: s.snapshot(),
		ElapsedMS: time.Since(r.StartedAt).Milliseconds()})
	if r.Notify == model.NotifyEnd || r.Notify == model.NotifyPhase {
		n := sysenv.Notification{Title: "reifu spec review",
			Message: fmt.Sprintf("%s: %s", firstSet(s.Config.Project.Name, filepath.Base(s.Root)), r.Status), Success: runErr == nil}
		if s.opts.Notifier != nil {
			s.opts.Notifier(n)
		} else {
			sysenv.Notify(n, s.Progress)
		}
	}
	return runErr
}

func (s *specReviewExecution) review(ctx context.Context) error {
	r := &s.record
	for round := 1; ; round++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		for _, phase := range r.Phases {
			if err := fsx.ValidateWithinRoot(s.Root, phasesDir+"/"+phase+".md"); err != nil {
				return err
			}
		}
		for _, files := range [][]string{r.Specs, r.DesignDocs} {
			for _, file := range files {
				if err := fsx.ValidateWithinRoot(s.Root, file); err != nil {
					return err
				}
			}
		}
		guide, err := featureGuide(s.Root, s.Config, true)
		if err != nil {
			return err
		}
		var summary string
		if s.gitRepo {
			summary, err = worktreeStat(ctx, s.Root, s.base)
			if err != nil {
				return err
			}
		}
		instruction := reviewReadOnlyInstruction
		if r.ReviewFix {
			instruction = "\n\n対象仕様書・設計書・フェーズ計画を直接修正してください。実装・ステージング・コミットは行わないでください。" +
				reviewVerdictInstruction
		}
		prompt := string(guide) + s.targets + "\n## 差分サマリー\n\n" + summary + "\n"
		r.ReviewVerdict = ""
		if err := s.save(); err != nil {
			return err
		}
		output, err := s.runAgent(ctx, reviewStep, round, r.ReviewReport, prompt, instruction)
		verdict, reason := parseReviewVerdict(output)
		if verdict == VerdictNone || err != nil {
			verdict = "unknown"
		}
		r.ReviewVerdict = verdict
		fmt.Fprintf(&s.report, "## Review %d — %s\n\n### Worktree summary\n\n%s\n\n### Reviewer output\n\n%s\n\n", round, verdict, summary, output)
		if writeErr := fsx.WriteFileAtomic(s.Root, r.ReviewReport, []byte(s.report.String())); writeErr != nil {
			return errors.Join(err, writeErr)
		}
		if err != nil {
			return err
		}
		if verdict == VerdictPass {
			return s.commit(ctx)
		}
		if r.ReviewFix || r.ReviewAttempts >= r.ReviewRetries {
			return &ReviewFailedError{Verdict: verdict, Reason: reason, Report: r.ReviewReport}
		}
		r.ReviewAttempts++
		if err := s.save(); err != nil {
			return err
		}
		fixLog := fmt.Sprintf("%s/fix_%02d.log", r.ReviewDir, r.ReviewAttempts)
		fixPrompt := featureFixPrompt(s.targets, output, r.ReviewAttempts, r.ReviewRetries)
		fix, err := s.runAgent(ctx, reviewFixStep, r.ReviewAttempts, fixLog, fixPrompt,
			"\n\nテストの削除・緩和は禁止です。"+featureFixInstruction+implementReportInstruction)
		if err != nil {
			return err
		}
		if incomplete, reason := reportsIncomplete(fix); incomplete {
			return &ImplementIncompleteError{Log: fixLog, Reason: reason}
		}
		if status, _, _ := parseFeatureOutput(fix); status == "incomplete" || status == "need_input" {
			return &ImplementIncompleteError{Log: fixLog}
		}
	}
}

func (s *specReviewExecution) runAgent(ctx context.Context, step string, attempt int, rel, prompt, instruction string) (string, error) {
	r := &s.record
	a, executable := s.reviewer, s.reviewPath
	if step == reviewFixStep {
		a, executable = s.implementer, s.implementPath
	}
	input, err := withLessons(s.Root, specLessons, []byte(prompt), step == reviewFixStep || r.ReviewFix)
	if err != nil {
		return "", err
	}
	if _, err := fsx.PathWithoutLinks(s.Root, r.ReviewDir); err != nil {
		return "", err
	}
	phase := model.PhaseRunRecord{Name: fmt.Sprintf("%s_%02d", step, attempt)}
	var log outputCapture
	var answer agentAnswer
	start := time.Now()
	_, err = s.agentWithInstruction(ctx, 0, &phase, step, a, executable, rel, input, &log, instruction, attempt, &answer)
	output := strings.ToValidUTF8(firstSet(answer.response, answer.text.String()), "\uFFFD")
	if verdict, _ := parseReviewVerdict(output); step == reviewStep && verdict == VerdictPass {
		if denied, ok := soleClaudePermissionError(err); ok {
			if checked, verifyErr := s.verifyDeniedChecks(ctx, phase.DeniedCommands); checked {
				fmt.Fprintf(s.Diagnostics, "warning: %v; reifu ran the denied checks\n", denied)
				err = verifyErr
			}
		}
	}
	for _, denied := range phase.DeniedCommands {
		if !slices.Contains(r.DeniedCommands, denied) {
			r.DeniedCommands = append(r.DeniedCommands, denied)
		}
	}
	if step == reviewFixStep {
		err = errors.Join(err, fsx.WriteFileAtomic(s.Root, rel, []byte(strings.ToValidUTF8(log.String(), "\uFFFD"))))
	}
	err = errors.Join(err, checkBlocked(s.Root))
	if err == nil && s.gitRepo {
		head, headErr := currentHead(ctx, s.Root)
		switch {
		case headErr != nil:
			err = headErr
		case head != s.base:
			err = fmt.Errorf("Git HEAD changed during specification review")
		}
	}
	event := model.SpecReviewEvent{Type: model.EventSpecReviewStepCompleted, Step: step, Agent: a.Name,
		Attempt: attempt, Path: rel, ElapsedMS: time.Since(start).Milliseconds()}
	if err != nil {
		event.Error = err.Error()
	}
	s.publish(event)
	return output, err
}

func soleClaudePermissionError(err error) (*agentPermissionError, bool) {
	for err != nil {
		switch value := err.(type) {
		case *agentPermissionError:
			return value, value.agent == "claude" && len(value.tools) == 0
		case interface{ Unwrap() []error }:
			causes := value.Unwrap()
			if len(causes) != 1 {
				return nil, false
			}
			err = causes[0]
		default:
			err = errors.Unwrap(err)
		}
	}
	return nil, false
}

func (s *specReviewExecution) verifyDeniedChecks(ctx context.Context, denied []string) (bool, error) {
	if len(denied) == 0 {
		return false, nil
	}
	var checks []func() error
	for _, command := range denied {
		switch strings.TrimSpace(command) {
		case "git diff", "git diff --stat", "git status", "git status --short", "git ls-files", "git ls-files --eol", "git log":
			args := strings.Fields(command)[1:]
			switch args[0] {
			case "diff":
				args = append(args, "--no-ext-diff", "--no-textconv")
			case "log":
				args = append(args, "-1", "--no-show-signature")
			}
			checks = append(checks, func() error {
				_, err := git(ctx, s.Root, append([]string{"--no-pager", "-c", "core.fsmonitor=false"}, args...)...)
				return err
			})
		case "reifu link --check":
			if s.opts.CheckLinks == nil {
				return false, nil
			}
			checks = append(checks, s.opts.CheckLinks)
		case "reifu status":
			if s.opts.CheckStatus == nil {
				return false, nil
			}
			checks = append(checks, s.opts.CheckStatus)
		default:
			return false, nil
		}
	}
	for _, check := range checks {
		if err := check(); err != nil {
			return true, err
		}
	}
	return true, nil
}

func (s *specReviewExecution) commit(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !s.gitRepo {
		return nil
	}
	r := &s.record
	entries, err := changedEntries(ctx, s.Root)
	if err != nil {
		return err
	}
	var changed []string
	for _, entry := range entries {
		if len(entry) >= 4 {
			changed = append(changed, entry[3:])
		}
	}
	if len(changed) == 0 {
		return nil
	}
	report, err := scan.Scan(ctx, s.Root, scan.Options{GuardConfig: true, Identity: s.ScanIdentity})
	if err != nil {
		return fmt.Errorf("scan before specification review commit: %w", err)
	}
	if report.Errors > 0 {
		r.FailureKind = "secret_scan_failed"
		message := fmt.Sprintf("specification review stopped by secret scan (%d errors, %d warnings)", report.Errors, report.Warnings)
		// Reviewer output and diff summaries might mention the rejected contents.
		writeErr := fsx.WriteFileAtomic(s.Root, r.ReviewReport, []byte(message+"\n"))
		s.publish(model.SpecReviewEvent{Type: model.EventSpecReviewSecretScanFailed, FailureKind: r.FailureKind, Error: message})
		return errors.Join(errors.New(message), writeErr)
	}
	slices.Sort(changed)
	r.ChangedFiles = slices.Compact(changed)
	if r.NoCommit {
		return nil
	}
	message := "docs(spec): address spec review"
	if len(r.Specs) == 1 {
		file := path.Base(r.Specs[0])
		message = "docs(spec): address review for " + strings.TrimSuffix(file, path.Ext(file))
	}
	r.Commit, err = CommitAll(ctx, s.Root, message)
	if err != nil {
		return err
	}
	if r.Commit != "" {
		s.publish(model.SpecReviewEvent{Type: model.EventSpecReviewCommit, Commit: r.Commit})
	}
	return nil
}
