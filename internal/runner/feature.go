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

const (
	featureDir          = ".reifu/features"
	featureLatest       = featureDir + "/latest.json"
	MaxFeatureInput     = 256 << 10
	maxFeatureQuestions = 10
	featureCommitPrefix = "docs(feature): add "
)

type FeatureOptions struct {
	Root                                                       string
	Config                                                     model.ReifuConfig
	Agent, Reviewer                                            string
	Request, RequestFile                                       string
	Reply, ReplyFile                                           string
	SessionID                                                  string
	Resume, SingleTurn, NoReview, NoCommit, AllowDirty, DryRun bool
	ReviewFix, ReviewFixSet                                    bool
	ReviewRetries                                              int
	ReviewRetriesSet                                           bool
	Timeout, HeartbeatInterval                                 time.Duration
	TimeoutSet                                                 bool
	Progress, Diagnostics                                      io.Writer
	CodexTrust                                                 func(string) string
	AgentTrust                                                 func(agent, root string) string
	ScanIdentity                                               scan.Identity
	LimitsDir                                                  string
	Notify                                                     model.NotifyMode
	Notifier                                                   func(sysenv.Notification)
	EventSink                                                  func(model.FeatureEvent)
	OnProgress                                                 func(string)
	// PromptUser receives the persisted questions and message. An empty
	// answer or io.EOF leaves the session ready to resume.
	PromptUser func(context.Context, []string, string) (string, error)
}

type FeatureResult struct {
	Plan    *model.FeaturePlan    `json:"plan,omitempty"`
	Session *model.FeatureSession `json:"session,omitempty"`
}

type featureExecution struct {
	opts FeatureOptions
	execution
	session  model.FeatureSession
	started  time.Time
	newFiles []string
}

func RunFeature(ctx context.Context, opts FeatureOptions) (FeatureResult, error) {
	root, err := runnerRoot(opts.Root)
	if err != nil {
		return FeatureResult{}, err
	}
	opts.Root = root
	if opts.SessionID != "" {
		if err := model.ValidateRunID(opts.SessionID); err != nil {
			return FeatureResult{}, err
		}
		opts.Resume = true
	}
	if err := opts.validate(); err != nil {
		return FeatureResult{}, err
	}
	if err := checkBlocked(root); err != nil {
		return FeatureResult{}, err
	}
	timeout := opts.Timeout
	if timeout == 0 && !opts.TimeoutSet {
		timeout = DefaultTimeout
		if configured, ok := opts.Config.StepTimeout(); ok {
			timeout = configured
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
	f := &featureExecution{opts: opts, started: time.Now(), execution: execution{Options: Options{
		Root: root, Config: opts.Config, DryRun: opts.DryRun, Timeout: timeout, HeartbeatInterval: opts.HeartbeatInterval,
		Progress: opts.Progress, Diagnostics: opts.Diagnostics, CodexTrust: opts.CodexTrust, AgentTrust: opts.AgentTrust,
		ScanIdentity: opts.ScanIdentity, LimitsDir: opts.LimitsDir,
	}}}
	var result FeatureResult
	run := func() error {
		if err := ctx.Err(); err != nil {
			return featureExit(err)
		}
		if err := checkBlocked(root); err != nil {
			return err
		}
		if err := f.prepare(ctx); err != nil {
			return err
		}
		if opts.DryRun {
			plan := f.plan()
			result.Plan = &plan
			f.emit(model.FeatureEvent{Type: model.EventFeaturePlan, Plan: &plan})
			return nil
		}
		result.Session = &f.session
		return f.runFeature(ctx)
	}
	if opts.DryRun {
		err = run()
	} else {
		if err := fsx.EnsureDirWithinRoot(root, ".reifu"); err != nil {
			return result, err
		}
		err = fsx.WithNamedFileLock(root, runLock, run)
	}
	return result, err
}

func (o FeatureOptions) validate() error {
	switch {
	case o.Request != "" && o.RequestFile != "":
		return fmt.Errorf("request text and --file are mutually exclusive")
	case o.Reply != "" && o.ReplyFile != "":
		return fmt.Errorf("--reply and --reply-file are mutually exclusive")
	case o.Resume && (o.Request != "" || o.RequestFile != ""):
		return fmt.Errorf("cannot supply a new request when resuming")
	case !o.Resume && (o.Reply != "" || o.ReplyFile != ""):
		return fmt.Errorf("a reply requires a saved feature session")
	case o.Timeout < 0:
		return fmt.Errorf("timeout must be nonnegative")
	}
	return nil
}

func readFeatureInput(root, name string) (string, error) {
	if !filepath.IsAbs(name) {
		name = filepath.Join(root, name)
	}
	file, err := fsx.OpenRegular(name)
	if err != nil {
		return "", fmt.Errorf("open input %q: %w", name, err)
	}
	data, err := io.ReadAll(io.LimitReader(file, MaxFeatureInput+1))
	if err := errors.Join(err, file.Close()); err != nil {
		return "", fmt.Errorf("read input %q: %w", name, err)
	}
	value := string(data)
	if err := ValidateFeatureInput(value); err != nil {
		return "", fmt.Errorf("input %q: %w", name, err)
	}
	if strings.TrimSpace(value) == "" {
		return "", fmt.Errorf("input %q is empty", name)
	}
	return value, nil
}

func ValidateFeatureInput(value string) error {
	if len(value) > MaxFeatureInput || !utf8.ValidString(value) || strings.ContainsRune(value, 0) {
		return fmt.Errorf("input must be valid UTF-8 without NUL bytes and at most 256 KiB")
	}
	return nil
}

func loadFeatureSession(root, id string) (model.FeatureSession, error) {
	read := func(rel string) (model.FeatureSession, error) {
		var s model.FeatureSession
		data, err := readText(root, rel)
		if err != nil {
			return s, err
		}
		if err := json.Unmarshal(data, &s); err != nil {
			return s, fmt.Errorf("decode %s: %w", rel, err)
		}
		return s, nil
	}
	if id == "" {
		latest, err := read(featureLatest)
		if err != nil {
			return latest, err
		}
		id = latest.SessionID
	}
	if err := model.ValidateRunID(id); err != nil {
		return model.FeatureSession{}, err
	}
	dir := featureDir + "/" + id
	s, err := read(dir + "/session.json")
	if err != nil {
		return s, err
	}
	if s.Version != 1 || s.SessionID != id || s.SessionDir != dir || s.ReviewAttempts < 0 ||
		(s.BaseCommit != "" && !featureObjectID(s.BaseCommit)) {
		return s, fmt.Errorf("invalid feature session %q", id)
	}
	switch s.Status {
	case model.FeaturePlanning, model.FeatureWaitingInput, model.FeatureReviewing, model.FeatureCommitting,
		model.FeatureCompleted, model.FeatureFailed, model.FeatureBlocked:
	default:
		return s, fmt.Errorf("invalid status in feature session %q", id)
	}
	if s.Status == model.FeatureWaitingInput && (len(s.Turns) == 0 || s.Turns[len(s.Turns)-1].Role != "agent") {
		return s, fmt.Errorf("waiting feature session %q has no question turn", id)
	}
	return s, model.ValidateReviewRetries(s.ReviewRetries)
}

func featureObjectID(value string) bool {
	return (len(value) == 40 || len(value) == 64) && strings.Trim(value, "0123456789abcdef") == ""
}

func (f *featureExecution) prepare(ctx context.Context) error {
	o := f.opts
	cfg := o.Config.Runner
	var err error
	if o.Resume {
		f.session, err = loadFeatureSession(f.Root, o.SessionID)
		if err != nil {
			return err
		}
		if (o.Reply != "" || o.ReplyFile != "") && f.resumeStage() != model.FeatureWaitingInput {
			return fmt.Errorf("a reply requires a session waiting for input")
		}
	} else {
		now := time.Now().UTC()
		f.session = model.FeatureSession{Version: 1, Status: model.FeaturePlanning, StartedAt: now, UpdatedAt: now, Turns: []model.FeatureTurn{},
			Request: o.Request, RequestFile: o.RequestFile, NoReview: o.NoReview, NoCommit: o.NoCommit,
			ReviewFix: cfg.ReviewFix, ReviewRetries: cfg.EffectiveReviewRetries()}
		if !o.DryRun {
			var nonce [8]byte
			if _, err := rand.Read(nonce[:]); err != nil {
				return fmt.Errorf("generate feature session ID: %w", err)
			}
			f.session.SessionID = fmt.Sprintf("%s-%x", now.Format("20060102T150405Z"), nonce)
			f.session.SessionDir = featureDir + "/" + f.session.SessionID
		}
		if o.RequestFile != "" {
			f.session.Request, err = readFeatureInput(f.Root, o.RequestFile)
			if err != nil {
				return err
			}
		}
		if err := ValidateFeatureInput(f.session.Request); err != nil {
			return err
		}
		if !o.DryRun && strings.TrimSpace(f.session.Request) == "" {
			return fmt.Errorf("feature request is empty")
		}
	}
	s := &f.session
	s.NoReview = s.NoReview || o.NoReview
	s.NoCommit = s.NoCommit || o.NoCommit
	if o.ReplyFile != "" {
		f.opts.Reply, err = readFeatureInput(f.Root, o.ReplyFile)
		if err != nil {
			return err
		}
	}
	if err := ValidateFeatureInput(f.opts.Reply); err != nil {
		return err
	}
	if o.ReviewFixSet || o.ReviewFix {
		s.ReviewFix = o.ReviewFix
	}
	if o.ReviewRetriesSet || o.ReviewRetries != 0 {
		s.ReviewRetries = o.ReviewRetries
	}
	if err := model.ValidateReviewRetries(s.ReviewRetries); err != nil {
		return err
	}
	s.Notify = model.NotifyMode(firstSet(string(o.Notify), string(s.Notify), string(cfg.Notify), string(model.NotifyOff)))
	if err := s.Notify.Validate(); err != nil {
		return err
	}
	s.Agent = firstSet(o.Agent, s.Agent, cfg.EffectiveAgent())
	s.Reviewer = firstSet(o.Reviewer, s.Reviewer, cfg.Reviewer, s.Agent)
	if s.Agent == "" {
		return fmt.Errorf("missing design agent; specify --agent or set runner.agent")
	}
	f.implementer, err = ResolveAgent(f.Root, f.Config, s.Agent)
	if err != nil {
		return err
	}
	if !s.NoReview {
		f.reviewer, err = ResolveReviewer(f.Root, f.Config, s.Reviewer, !s.ReviewFix)
		if err != nil {
			return err
		}
	}
	// One placeholder phase makes the shared progress lines read [1/1].
	f.run = model.RunState{RunID: s.SessionID, RunDir: s.SessionDir, NoReview: s.NoReview, ReviewFix: s.ReviewFix,
		Phases: make([]model.PhaseRunRecord, 1)}
	if err := f.checkLimits(); err != nil {
		return err
	}
	f.checkCodexTrust()
	f.checkAgentTrust()
	if err := requireWorktreeRoot(ctx, f.Root); err != nil {
		return err
	}
	inWorktree, err := IsGitRepo(ctx, f.Root)
	if err != nil {
		return err
	}
	if !inWorktree {
		return fmt.Errorf("%q is not a Git worktree", f.Root)
	}
	if !o.AllowDirty && s.Status != model.FeatureCompleted {
		status, err := StatusPorcelain(ctx, f.Root)
		if err != nil {
			return err
		}
		if status != "" {
			return fmt.Errorf("Git worktree has uncommitted changes; inspect them and use --allow-dirty")
		}
	}
	if !o.Resume {
		s.BaseCommit, err = currentHead(ctx, f.Root)
		if err != nil {
			return err
		}
	}
	if o.DryRun || s.Status == model.FeatureCompleted {
		return nil
	}
	if o.Resume {
		if err := f.restoreBase(ctx); err != nil {
			return err
		}
	}
	if err := f.loadPromptAdditions(); err != nil {
		return err
	}
	if err := f.prepareAgySettings(); err != nil {
		return err
	}
	stage := f.resumeStage()
	waiting := stage == model.FeatureWaitingInput && strings.TrimSpace(f.opts.Reply) == "" &&
		(o.SingleTurn || o.PromptUser == nil)
	needsImplementer := !waiting && (stage == model.FeaturePlanning || stage == model.FeatureWaitingInput ||
		(stage == model.FeatureReviewing && !s.ReviewFix && s.ReviewRetries > 0))
	if needsImplementer {
		f.implementPath, err = lookPath(f.Root, f.implementer)
		if err != nil {
			return err
		}
	}
	needsReviewer := !s.NoReview && stage != model.FeatureCommitting && !waiting
	if needsReviewer {
		f.reviewPath, err = lookPath(f.Root, f.reviewer)
		if err != nil {
			return err
		}
	}
	f.probeCodexFor(ctx, needsImplementer, needsReviewer)
	if o.EventSink != nil {
		f.execution.EventSink = func(ev model.RunEvent) {
			f.emit(model.FeatureEvent{Type: model.FeatureEventType(ev.Type), Step: ev.Step, Agent: ev.Agent,
				Attempt: ev.Attempt, Path: ev.Path, Warning: ev.Warning, Text: ev.Text, ElapsedMS: ev.ElapsedMS})
		}
	}
	return nil
}

func (f *featureExecution) requireBase(ctx context.Context) error {
	head, err := currentHead(ctx, f.Root)
	if err != nil {
		return err
	}
	if head != f.session.BaseCommit {
		return fmt.Errorf("Git HEAD changed since the feature session started")
	}
	return nil
}

// restoreBase accepts a HEAD that moved while a session was stopped when that
// is safe. Before a design is accepted there is nothing tied to the old HEAD.
// While committing, HEAD may be our own commit whose result was not saved.
func (f *featureExecution) restoreBase(ctx context.Context) error {
	s := &f.session
	s.Commit = ""
	head, err := currentHead(ctx, f.Root)
	if err != nil || head == s.BaseCommit {
		return err
	}
	switch f.resumeStage() {
	case model.FeaturePlanning, model.FeatureWaitingInput:
		s.BaseCommit = head
		return nil
	case model.FeatureCommitting:
		if s.NoCommit || head == "" {
			break
		}
		details, err := git(ctx, f.Root, "show", "-s", "--format=%P%x00%s", "HEAD")
		if err != nil {
			return err
		}
		parent, subject, _ := strings.Cut(details, "\x00")
		if parent == s.BaseCommit && strings.HasPrefix(subject, featureCommitPrefix) {
			s.Commit, err = HeadShortSHA(ctx, f.Root)
			return err
		}
	}
	return f.requireBase(ctx)
}

func (f *featureExecution) resumeStage() model.FeatureStatus {
	s := &f.session
	if s.Status == model.FeatureReviewing && s.NoReview {
		return model.FeatureCommitting
	}
	if s.Status != model.FeatureFailed && s.Status != model.FeatureBlocked {
		return s.Status
	}
	// Reading an answer failed; the questions are still open.
	if (s.PendingMessage != "" || len(s.PendingQuestions) != 0) && len(s.Turns) != 0 && s.Turns[len(s.Turns)-1].Role == "agent" {
		return model.FeatureWaitingInput
	}
	if len(s.ChangedFiles) == 0 {
		return model.FeaturePlanning
	}
	if s.NoReview || s.ReviewVerdict == VerdictPass {
		return model.FeatureCommitting
	}
	return model.FeatureReviewing
}

func (f *featureExecution) plan() model.FeaturePlan {
	s := f.session
	plan := model.FeaturePlan{Agent: f.implementer, NoReview: s.NoReview, NoCommit: s.NoCommit, ReviewFix: s.ReviewFix,
		ReviewRetries: s.ReviewRetries, StepTimeout: f.stepTimeout(), CodexTrust: f.codexTrust, Trust: f.trust, Session: s}
	if !s.NoReview {
		plan.Reviewer = &f.reviewer
	}
	return plan
}

func (f *featureExecution) snapshotFeature() *model.FeatureSession {
	s := f.session
	s.Turns = slices.Clone(s.Turns)
	for i := range s.Turns {
		s.Turns[i].Questions = slices.Clone(s.Turns[i].Questions)
	}
	s.PendingQuestions = slices.Clone(s.PendingQuestions)
	s.SpecFiles = slices.Clone(s.SpecFiles)
	s.PhaseFiles = slices.Clone(s.PhaseFiles)
	s.ChangedFiles = slices.Clone(s.ChangedFiles)
	s.DeniedCommands = slices.Clone(s.DeniedCommands)
	return &s
}

func (f *featureExecution) emit(ev model.FeatureEvent) {
	if f.opts.OnProgress != nil {
		switch ev.Type {
		case model.EventFeatureStepStarted:
			if step := formatStepAttempt(ev.Step, ev.Attempt); step != "" {
				f.opts.OnProgress(step)
			}
		case model.EventFeatureWaitingInput:
			f.opts.OnProgress("waiting_input")
		case model.EventFeatureCommit:
			f.opts.OnProgress("commit")
		}
	}
	if f.opts.EventSink == nil {
		return
	}
	ev.SchemaVersion, ev.SessionID = 1, f.session.SessionID
	ev.Timestamp = time.Now().UTC()
	// These two report the time of their step, as in reifu run.
	if ev.Type != model.EventFeatureStepCompleted && ev.Type != model.EventFeatureHeartbeat {
		ev.ElapsedMS = time.Since(f.started).Milliseconds()
	}
	f.opts.EventSink(ev)
}

func (f *featureExecution) saveFeature() error {
	f.session.UpdatedAt = time.Now().UTC()
	data, err := json.MarshalIndent(f.session, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if err := fsx.WriteFileAtomic(f.Root, f.session.SessionDir+"/session.json", data); err != nil {
		return err
	}
	return fsx.WriteFileAtomic(f.Root, featureLatest, data)
}

func featureExit(err error) error {
	return &model.ExitError{Code: model.ExitDrift, Err: err}
}

func (f *featureExecution) runFeature(ctx context.Context) error {
	s := &f.session
	if s.Status != model.FeatureCompleted {
		s.Status = f.resumeStage()
		s.Error, s.FailureKind, s.Timeout = "", "", ""
		s.LimitAgent, s.LimitUntil, s.LimitMessage = "", nil, ""
		if err := fsx.EnsureDirWithinRoot(f.Root, s.SessionDir); err != nil {
			return err
		}
		if f.agySettingsRel != "" {
			if err := fsx.WriteFileAtomic(f.Root, f.agySettingsRel, f.agySettingsData); err != nil {
				return err
			}
		}
		if err := f.saveFeature(); err != nil {
			return err
		}
	}
	f.emit(model.FeatureEvent{Type: model.EventFeatureStarted, Session: f.snapshotFeature(), NetworkAccess: &f.Config.Sandbox.NetworkAccess,
		CodexTrust: f.codexTrust, Trust: f.trust, StepTimeout: f.stepTimeout()})
	var runErr error
	if s.Status != model.FeatureCompleted {
		runErr = f.continueFeature(ctx)
	}
	kind := model.EventFeatureCompleted
	switch {
	case runErr != nil:
		kind = model.EventFeatureFailed
		s.Status, s.Error = model.FeatureFailed, runErr.Error()
		if model.ExitCodeOf(runErr) == model.ExitDrift {
			s.Status = model.FeatureBlocked
		}
		var failure model.PhaseRunRecord
		applyLimit(&failure, runErr)
		if failure.FailureKind != "" {
			s.FailureKind = failure.FailureKind
		}
		s.Timeout = failure.Timeout
		s.LimitAgent, s.LimitUntil, s.LimitMessage = failure.LimitAgent, failure.LimitUntil, failure.LimitMessage
		runErr = &model.ExitError{Code: stepExitCode(runErr), Err: errors.Join(runErr, f.saveFeature())}
	case s.Status == model.FeatureWaitingInput:
		kind = model.EventFeatureWaitingInput
	}
	f.emit(model.FeatureEvent{Type: kind, Session: f.snapshotFeature(), Status: s.Status, Commit: s.Commit,
		Questions: slices.Clone(s.PendingQuestions), Message: s.PendingMessage, Error: s.Error, FailureKind: s.FailureKind,
		DeniedCommands: slices.Clone(s.DeniedCommands), LimitAgent: s.LimitAgent, LimitUntil: s.LimitUntil,
		LimitMessage: s.LimitMessage, Timeout: s.Timeout})
	if s.Notify == model.NotifyEnd || s.Notify == model.NotifyPhase {
		n := sysenv.Notification{Title: "reifu feature", Message: fmt.Sprintf("%s: %s", firstSet(f.Config.Project.Name, filepath.Base(f.Root)), s.Status), Success: runErr == nil}
		if f.opts.Notifier != nil {
			f.opts.Notifier(n)
		} else {
			sysenv.Notify(n, f.Progress)
		}
	}
	return runErr
}

func (f *featureExecution) continueFeature(ctx context.Context) error {
	s := &f.session
	if s.Status == model.FeaturePlanning || s.Status == model.FeatureWaitingInput {
		if err := f.design(ctx); err != nil {
			return err
		}
		if s.Status == model.FeatureWaitingInput {
			return nil
		}
	}
	if s.Status == model.FeatureReviewing {
		if err := f.reviewFeature(ctx); err != nil {
			return err
		}
		s.Status = model.FeatureCommitting
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if s.Commit != "" { // restored by restoreBase
		f.emit(model.FeatureEvent{Type: model.EventFeatureCommit, Commit: s.Commit})
		s.Status = model.FeatureCompleted
		return f.saveFeature()
	}
	if err := f.refreshChanges(ctx); err != nil {
		return err
	}
	if len(s.ChangedFiles) == 0 {
		return f.empty()
	}
	if err := f.saveFeature(); err != nil {
		return err
	}
	if !s.NoCommit {
		if err := f.commitFeature(ctx); err != nil {
			return err
		}
	}
	s.Status = model.FeatureCompleted
	return f.saveFeature()
}

func (f *featureExecution) empty() error {
	f.session.FailureKind = "feature_empty"
	return fmt.Errorf("the feature session produced no worktree changes")
}

func (f *featureExecution) design(ctx context.Context) error {
	s := &f.session
	reply := f.opts.Reply
	questionsThisRun := 0
	for {
		if s.Status == model.FeatureWaitingInput {
			if strings.TrimSpace(reply) == "" {
				if f.opts.SingleTurn || f.opts.PromptUser == nil || questionsThisRun >= maxFeatureQuestions || ctx.Err() != nil {
					if questionsThisRun >= maxFeatureQuestions {
						fmt.Fprintln(f.Diagnostics, "question limit reached; resume with a reply to continue")
					}
					return nil
				}
				answer, err := f.opts.PromptUser(ctx, slices.Clone(s.PendingQuestions), s.PendingMessage)
				if errors.Is(err, context.Canceled) || ctx.Err() != nil {
					return nil
				}
				if err != nil && !errors.Is(err, io.EOF) {
					return err
				}
				if strings.TrimSpace(answer) == "" {
					return nil
				}
				reply = answer
			}
			if err := ValidateFeatureInput(reply); err != nil {
				return err
			}
			last := s.Turns[len(s.Turns)-1].Number
			s.Turns = append(s.Turns, model.FeatureTurn{Number: last, Role: "user", Message: reply, At: time.Now().UTC()})
			reply = ""
			s.PendingQuestions, s.PendingMessage, s.Status = nil, "", model.FeaturePlanning
			if err := f.saveFeature(); err != nil {
				return err
			}
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		prompt, err := f.designPrompt()
		if err != nil {
			return err
		}
		number := 1
		if len(s.Turns) > 0 {
			number = s.Turns[len(s.Turns)-1].Number + 1
		}
		log := fmt.Sprintf("turn_%02d.log", number)
		output, err := f.featureAgent(ctx, featurePlanStep, number, log, prompt, featureProtocolInstruction)
		if err != nil {
			return err
		}
		marker, message, questions := parseFeatureAnswer(output)
		s.Turns = append(s.Turns, model.FeatureTurn{Number: number, Role: "agent", At: time.Now().UTC(), Log: s.SessionDir + "/" + log,
			Message: message, Questions: questions})
		switch marker {
		case "need_input":
			questionsThisRun++
			s.Status, s.PendingMessage, s.PendingQuestions = model.FeatureWaitingInput, message, questions
			if err := f.saveFeature(); err != nil {
				return err
			}
		case "ready":
			if err := f.refreshChanges(ctx); err != nil {
				return err
			}
			if len(s.ChangedFiles) == 0 {
				return f.empty()
			}
			// A new design needs its own review.
			s.ReviewVerdict, s.ReviewAttempts = "", 0
			s.Status = model.FeatureReviewing
			if s.NoReview {
				s.Status = model.FeatureCommitting
			}
			return f.saveFeature()
		default:
			s.FailureKind = "feature_failed"
			if marker == "incomplete" {
				s.FailureKind = "feature_incomplete"
			}
			return fmt.Errorf("design agent did not finish the feature; see %s", s.SessionDir+"/"+log)
		}
	}
}

func (f *featureExecution) featureAgent(ctx context.Context, step string, attempt int, log, prompt, instruction string) (*agentAnswer, error) {
	s := &f.session
	input, err := withLessons(f.Root, specLessons, []byte(prompt), step == reviewFixStep || (step == reviewStep && s.ReviewFix))
	if err != nil {
		return nil, err
	}
	a, executable := f.implementer, f.implementPath
	if step == reviewStep {
		a, executable = f.reviewer, f.reviewPath
	}
	rel := s.SessionDir + "/" + log
	if _, err := projectPath(f.Root, rel); err != nil {
		return nil, err
	}
	phase := model.PhaseRunRecord{Name: strings.TrimSuffix(log, path.Ext(log))}
	var output outputCapture
	answer := &agentAnswer{}
	start := time.Now()
	_, runErr := f.agentWithInstruction(ctx, 0, &phase, step, a, executable, rel, input, &output, instruction, attempt, answer)
	for _, denied := range phase.DeniedCommands {
		if !slices.Contains(s.DeniedCommands, denied) {
			s.DeniedCommands = append(s.DeniedCommands, denied)
		}
	}
	if err := fsx.WriteFileAtomic(f.Root, rel, []byte(output.String())); err != nil {
		return nil, errors.Join(runErr, err)
	}
	if blocked := checkBlocked(f.Root); blocked != nil {
		return nil, blocked
	}
	if runErr != nil {
		return nil, runErr
	}
	if err := f.requireBase(ctx); err != nil {
		return nil, err
	}
	f.emit(model.FeatureEvent{Type: model.EventFeatureStepCompleted, Step: step, Agent: a.Name, Attempt: attempt, Path: rel, ElapsedMS: time.Since(start).Milliseconds()})
	return answer, nil
}

func (f *featureExecution) reviewFeature(ctx context.Context) error {
	s := &f.session
	for {
		if err := f.refreshChanges(ctx); err != nil {
			return err
		}
		if len(s.ChangedFiles) == 0 {
			return f.empty()
		}
		prompt, err := f.reviewPrompt(ctx)
		if err != nil {
			return err
		}
		round, err := f.nextReviewRound()
		if err != nil {
			return err
		}
		report := fmt.Sprintf("review_%02d.md", round)
		instruction := reviewReadOnlyInstruction
		if s.ReviewFix {
			instruction = reviewVerdictInstruction
		}
		s.ReviewReport, s.ReviewVerdict = s.SessionDir+"/"+report, ""
		if err := f.saveFeature(); err != nil {
			return err
		}
		answer, err := f.featureAgent(ctx, reviewStep, round, report, prompt, instruction)
		if err != nil {
			return err
		}
		output := answer.text.String()
		verdict, reason := parseReviewVerdict(output)
		s.ReviewVerdict = verdict
		if verdict == VerdictPass {
			return nil
		}
		if s.ReviewFix || s.ReviewAttempts >= s.ReviewRetries {
			return &ReviewFailedError{Verdict: verdict, Reason: reason, Report: s.ReviewReport}
		}
		s.ReviewAttempts++
		if err := f.saveFeature(); err != nil {
			return err
		}
		fixLog := fmt.Sprintf("review_%02d_fix.log", round)
		fix, err := f.featureAgent(ctx, reviewFixStep, s.ReviewAttempts, fixLog,
			featureFixPrompt(prompt, output, s.ReviewAttempts, s.ReviewRetries), featureFixInstruction)
		if err != nil {
			return err
		}
		if marker, _, _ := parseFeatureAnswer(fix); marker == "incomplete" || marker == "need_input" {
			s.FailureKind = "feature_incomplete"
			return fmt.Errorf("design agent did not complete the requested revision; see %s/%s", s.SessionDir, fixLog)
		}
		if incomplete, reason := reportsIncomplete(fix.text.String()); incomplete {
			return &ImplementIncompleteError{Log: s.SessionDir + "/" + fixLog, Reason: reason}
		}
	}
}

func (f *featureExecution) nextReviewRound() (int, error) {
	dir, err := projectPath(f.Root, f.session.SessionDir)
	if err != nil {
		return 0, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0, err
	}
	round := 0
	for _, entry := range entries {
		var n int
		if _, err := fmt.Sscanf(entry.Name(), "review_%d.md", &n); err == nil && n > round {
			round = n
		}
	}
	return round + 1, nil
}

func (f *featureExecution) commitFeature(ctx context.Context) error {
	s := &f.session
	if err := f.requireBase(ctx); err != nil {
		return err
	}
	result, err := scan.Scan(ctx, f.Root, scan.Options{GuardConfig: true, Identity: f.ScanIdentity})
	if err != nil {
		return fmt.Errorf("scan before feature commit: %w", err)
	}
	if result.Errors > 0 {
		counts := make(map[string]int)
		for _, finding := range result.Findings {
			counts[finding.Rule]++
		}
		f.emit(model.FeatureEvent{Type: model.EventFeatureSecretScanFailed, Errors: result.Errors, Warnings: &result.Warnings, RuleCounts: counts})
		s.FailureKind = "secret_scan_failed"
		return fmt.Errorf("feature commit stopped by secret scan (%d errors, %d warnings)", result.Errors, result.Warnings)
	}
	message := "docs(feature): add feature spec and phases"
	for _, file := range s.SpecFiles {
		if slices.Contains(f.newFiles, file) {
			message = featureCommitPrefix + strings.TrimSuffix(path.Base(file), ".md")
			break
		}
	}
	s.Commit, err = CommitAll(ctx, f.Root, message)
	if err != nil {
		return err
	}
	if s.Commit == "" {
		return f.empty()
	}
	f.emit(model.FeatureEvent{Type: model.EventFeatureCommit, Commit: s.Commit})
	return nil
}
