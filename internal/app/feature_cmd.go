package app

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/withnic/reifu/internal/agenttrust"
	"github.com/withnic/reifu/internal/codextrust"
	"github.com/withnic/reifu/internal/model"
	"github.com/withnic/reifu/internal/runner"
	"github.com/withnic/reifu/internal/syncer"
	"github.com/withnic/reifu/internal/sysenv"
)

func (c CLI) feature(args []string) (runErr error) {
	f := c.flags("feature", "[request...]")
	opts := runner.FeatureOptions{Progress: c.Stderr, Diagnostics: c.Stderr}
	dir := f.String("dir", "", "target project directory")
	f.StringVar(&opts.RequestFile, "file", "", "read requirements from a file")
	f.StringVar(&opts.Agent, "agent", "", "design agent (defaults to runner.agent)")
	f.StringVar(&opts.Reviewer, "reviewer", "", "spec review agent")
	f.BoolVar(&opts.NoReview, "no-review", false, "skip spec review")
	f.BoolVar(&opts.ReviewFix, "fix", false, "let the reviewer edit files directly")
	f.IntVar(&opts.ReviewRetries, "review-retries", 0, "maximum review fix attempts (0..9; default: runner.review_retries, else 3)")
	f.BoolVar(&opts.NoCommit, "no-commit", false, "skip automatic Git commits")
	f.BoolVar(&opts.AllowDirty, "allow-dirty", false, "allow starting with uncommitted changes")
	f.BoolVar(&opts.Resume, "resume", false, "resume the latest saved session")
	f.StringVar(&opts.SessionID, "session", "", "resume a specific session ID")
	f.StringVar(&opts.Reply, "reply", "", "answer the pending questions")
	f.StringVar(&opts.ReplyFile, "reply-file", "", "read answers from a file")
	f.BoolVar(&opts.SingleTurn, "single-turn", false, "stop when the agent asks a question")
	f.DurationVar(&opts.Timeout, "timeout", 0, "timeout per agent step (0 for unlimited; default: workflow.step_timeout, else 30m)")
	f.Var((*notifyFlag)(&opts.Notify), "notify", "notify on completion or stop (off, end, phase; bare flag means end)")
	f.BoolVar(&opts.DryRun, "dry-run", false, "show the plan without running agents or writing files")
	asJSON := f.Bool("json", false, "emit the plan or final session as JSON")
	streamJSON := f.Bool("stream-json", false, "emit realtime feature events as NDJSON")
	cancelOnEOF := f.Bool("cancel-on-stdin-eof", false, "cancel the feature when stdin closes")
	request, err := c.parseFlags(f, "feature", "[request...]", args)
	if errors.Is(err, flag.ErrHelp) {
		return err
	}
	var result runner.FeatureResult
	if *streamJSON && !*asJSON {
		encoder := jsonEncoder(c.Stdout)
		start := time.Now()
		var mu sync.Mutex
		var terminal bool
		var encodeErr error
		opts.Progress = io.Discard
		opts.Notifier = func(n sysenv.Notification) { sysenv.Notify(n, c.Stderr) }
		opts.EventSink = func(event model.FeatureEvent) {
			mu.Lock()
			defer mu.Unlock()
			switch event.Type {
			case model.EventFeaturePlan, model.EventFeatureWaitingInput, model.EventFeatureCompleted, model.EventFeatureFailed:
				terminal = true
			}
			if encodeErr == nil {
				if err := encoder.Encode(event); err != nil {
					encodeErr = fmt.Errorf("write feature event: %w", err)
				}
			}
		}
		defer func() {
			if runErr != nil && !terminal {
				event := model.FeatureEvent{
					SchemaVersion: 1, Type: model.EventFeatureFailed, Timestamp: time.Now().UTC(),
					ElapsedMS: time.Since(start).Milliseconds(), Error: runErr.Error(),
					Status: model.FeatureFailed, Session: result.Session,
				}
				if model.ExitCodeOf(runErr) == model.ExitDrift {
					event.Status = model.FeatureBlocked
				}
				if result.Session != nil {
					event.SessionID = result.Session.SessionID
					event.DeniedCommands = result.Session.DeniedCommands
					event.FailureKind = result.Session.FailureKind
				} else if model.ValidateRunID(opts.SessionID) == nil {
					event.SessionID = opts.SessionID
				}
				if agent, until, ok := runner.LimitOf(runErr); ok {
					event.FailureKind, event.LimitAgent, event.LimitUntil = model.FailureUsageLimit, agent, until
				} else if kind, _, timeout := runner.FailureOf(runErr); kind != "" {
					event.FailureKind, event.Timeout = kind, timeout
				}
				opts.EventSink(event)
			}
			runErr = errors.Join(runErr, encodeErr)
		}()
	}
	if err != nil {
		return err
	}

	specified := make(map[string]bool)
	f.Visit(func(opt *flag.Flag) { specified[opt.Name] = true })
	opts.ReviewFixSet = specified["fix"]
	opts.ReviewRetriesSet = specified["review-retries"]
	opts.TimeoutSet = specified["timeout"]
	switch {
	case *asJSON && *streamJSON:
		return errors.New("--json and --stream-json are mutually exclusive")
	case specified["session"]:
		if err := model.ValidateRunID(opts.SessionID); err != nil {
			return err
		}
		opts.Resume = true
	}

	hasRequest := len(request) != 0 || specified["file"]
	hasReply := specified["reply"] || specified["reply-file"]
	switch {
	case len(request) != 0 && specified["file"]:
		return errors.New("request text and --file are mutually exclusive")
	case specified["reply"] && specified["reply-file"]:
		return errors.New("--reply and --reply-file are mutually exclusive")
	case opts.Resume && hasRequest:
		return errors.New("cannot supply a new request when resuming")
	case !opts.Resume && hasReply:
		return errors.New("a reply requires a saved feature session")
	case specified["file"] && opts.RequestFile == "":
		return errors.New("--file requires a path")
	case specified["reply-file"] && opts.ReplyFile == "":
		return errors.New("--reply-file requires a path")
	case specified["reply"] && strings.TrimSpace(opts.Reply) == "":
		return errors.New("--reply requires a nonempty answer")
	case opts.Timeout < 0:
		return errors.New("timeout must be nonnegative")
	}
	if opts.ReviewRetriesSet {
		if err := model.ValidateReviewRetries(opts.ReviewRetries); err != nil {
			return err
		}
	}

	tty := featureTerminal(c.Stdin)
	opts.SingleTurn = opts.SingleTurn || *asJSON || *streamJSON || !tty
	if *cancelOnEOF && !opts.SingleTurn {
		return errors.New("--cancel-on-stdin-eof cannot be used in interactive mode")
	}
	if !opts.SingleTurn && !opts.DryRun {
		defer c.updateNotice(*asJSON || *streamJSON)
	}
	fromStdin := !opts.Resume && !hasRequest && !opts.DryRun && !tty
	if *cancelOnEOF && fromStdin {
		// Reading the request consumes stdin up to EOF, which would always cancel.
		return errors.New("--cancel-on-stdin-eof requires request text or --file")
	}
	opts.Root, err = c.resolveDir(*dir)
	if err != nil {
		return err
	}
	if err := c.rejectHomeDir(opts.Root); err != nil {
		return err
	}
	for _, file := range []*string{&opts.RequestFile, &opts.ReplyFile} {
		if *file != "" {
			*file, err = c.resolveDir(*file)
			if err != nil {
				return err
			}
		}
	}
	opts.CodexTrust = codextrust.DefaultStore(c.HomeDir).Check
	opts.AgentTrust = agenttrust.DefaultStore(c.HomeDir).Check
	opts.ScanIdentity = c.scanIdentity()
	if dir, err := c.limitsDir(); err == nil {
		opts.LimitsDir = dir
	} else {
		fmt.Fprintf(c.Stderr, "warning: locate agent limits: %v\n", err)
	}
	data, err := readRegular(opts.Root, syncer.MasterPath)
	if err != nil {
		return err
	}
	if data != nil {
		opts.Config, err = parseProjectConfig(data)
		if err != nil {
			return err
		}
	}

	signals, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithCancel(signals)
	defer cancel()
	var input *bufio.Reader
	if !opts.SingleTurn {
		input = bufio.NewReaderSize(c.Stdin, runner.MaxFeatureInput+5)
		opts.PromptUser = func(ctx context.Context, questions []string, message string) (string, error) {
			if len(questions) == 0 {
				fmt.Fprintln(c.Stderr, message)
			}
			for i, question := range questions {
				fmt.Fprintf(c.Stderr, "%d. %s\n", i+1, question)
			}
			return c.promptFeature(ctx, input, "Answer the questions:")
		}
	}
	switch {
	case len(request) != 0:
		opts.Request = strings.Join(request, " ")
	case !opts.Resume && !hasRequest && !opts.DryRun:
		switch {
		case !opts.SingleTurn:
			// Use the same buffered reader for the request and subsequent answers.
			opts.Request, err = c.promptFeature(ctx, input, "Describe the feature:")
		case fromStdin && c.Stdin != nil:
			opts.Request, err = readFeatureText(ctx, func() (string, error) {
				data, err := io.ReadAll(io.LimitReader(c.Stdin, runner.MaxFeatureInput+1))
				return string(data), err
			})
		}
		if err != nil {
			return fmt.Errorf("read feature request: %w", err)
		}
	}
	if !opts.Resume && opts.RequestFile == "" && (hasRequest || !opts.DryRun) && strings.TrimSpace(opts.Request) == "" {
		return errors.New("feature request is empty")
	}
	if err := runner.ValidateFeatureInput(opts.Request); err != nil {
		return fmt.Errorf("invalid feature request: %w", err)
	}
	if err := runner.ValidateFeatureInput(opts.Reply); err != nil {
		return fmt.Errorf("invalid feature reply: %w", err)
	}
	if *cancelOnEOF && !opts.DryRun && c.Stdin != nil {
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
	procHandle := c.registerProcess(ctx, cancel, "feature", opts.Root, opts.DryRun, collectFlagOptions(f), "starting")
	defer procHandle.Close()
	opts.OnProgress = procHandle.UpdateProgress
	result, err = runner.RunFeature(ctx, opts)
	if err != nil && ctx.Err() != nil && result.Session == nil && model.ExitCodeOf(err) != model.ExitDrift {
		err = &model.ExitError{Code: model.ExitDrift, Err: ctx.Err()}
	}
	if *streamJSON {
		return err
	}
	if *asJSON {
		switch {
		case result.Plan != nil:
			return errors.Join(err, writeJSON(c.Stdout, result.Plan))
		case result.Session != nil:
			return errors.Join(err, writeJSON(c.Stdout, result.Session))
		}
		return err
	}
	resume := "reifu feature"
	if *dir != "" {
		resume += ` --dir "` + *dir + `"`
	}
	if opts.AllowDirty {
		resume += " --allow-dirty"
	}
	return errors.Join(err, c.printFeature(result, resume))
}

func featureTerminal(input io.Reader) bool {
	switch input := input.(type) {
	case *os.File:
		return sysenv.IsTerminal(input)
	case interface{ IsTerminal() bool }:
		return input.IsTerminal()
	default:
		return false
	}
}

func (c CLI) promptFeature(ctx context.Context, input *bufio.Reader, label string) (string, error) {
	fmt.Fprintln(c.Stderr, label, "Finish with a dot on its own line, two blank lines, or EOF.")
	return readFeatureText(ctx, func() (string, error) {
		var answer strings.Builder
		blank := false
		for {
			raw, err := input.ReadSlice('\n')
			if errors.Is(err, bufio.ErrBufferFull) || len(raw)+answer.Len() > runner.MaxFeatureInput+5 {
				return "", errors.New("input must be at most 256 KiB")
			}
			line := strings.TrimSuffix(strings.TrimSuffix(string(raw), "\n"), "\r")
			if blank && line == "" {
				return strings.TrimSuffix(answer.String(), "\n\n"), nil
			}
			if line == "." {
				return strings.TrimSuffix(answer.String(), "\n"), nil
			}
			if err != nil {
				if errors.Is(err, io.EOF) {
					answer.WriteString(line)
					return answer.String(), nil
				}
				return "", err
			}
			answer.WriteString(line)
			answer.WriteByte('\n')
			blank = line == ""
		}
	})
}

// A terminal read can block until the user enters a line, even after a signal.
func readFeatureText(ctx context.Context, read func() (string, error)) (string, error) {
	type inputResult struct {
		text string
		err  error
	}
	done := make(chan inputResult, 1)
	go func() {
		value, err := read()
		done <- inputResult{value, err}
	}()
	select {
	case <-ctx.Done():
		return "", &model.ExitError{Code: model.ExitDrift, Err: ctx.Err()}
	case result := <-done:
		return result.text, result.err
	}
}

// printFeature takes the start of the command that resumes a waiting session.
func (c CLI) printFeature(result runner.FeatureResult, resume string) error {
	if plan := result.Plan; plan != nil {
		timeout := plan.StepTimeout
		if timeout == "" {
			timeout = "unlimited"
		}
		if _, err := fmt.Fprintf(c.Stdout, "Agent %s: %q\nStep timeout: %s\n", plan.Agent.Name, plan.Agent.Argv, timeout); err != nil {
			return err
		}
		if plan.Reviewer != nil {
			if _, err := fmt.Fprintf(c.Stdout, "Reviewer %s: %q (direct fix: %t, retries: %d)\n", plan.Reviewer.Name, plan.Reviewer.Argv, plan.ReviewFix, plan.ReviewRetries); err != nil {
				return err
			}
		}
		_, err := fmt.Fprintf(c.Stdout, "Automatic commit: %t\n", !plan.NoCommit)
		return err
	}
	s := result.Session
	if s == nil {
		return nil
	}
	switch s.Status {
	case model.FeatureWaitingInput:
		if _, err := fmt.Fprintf(c.Stdout, "Feature %s is waiting for input.\n%s\n", s.SessionID, s.PendingMessage); err != nil {
			return err
		}
		_, err := fmt.Fprintf(c.Stdout, "Resume with: %s --resume --session %s --reply \"your answer\"\n", resume, s.SessionID)
		return err
	case model.FeatureCompleted:
		if _, err := fmt.Fprintf(c.Stdout, "Feature %s completed.\n", s.SessionID); err != nil {
			return err
		}
		for _, file := range s.SpecFiles {
			if _, err := fmt.Fprintln(c.Stdout, "Spec:", file); err != nil {
				return err
			}
		}
		for _, file := range s.PhaseFiles {
			if _, err := fmt.Fprintln(c.Stdout, "Phase:", file); err != nil {
				return err
			}
		}
		if s.Commit != "" {
			_, err := fmt.Fprintln(c.Stdout, "Commit:", s.Commit)
			return err
		}
	}
	return nil
}
