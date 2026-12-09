package app

import (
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

func (c CLI) spec(args []string) error {
	const usage = "Usage: reifu spec review [dir] [flags]"
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
		_, err := fmt.Fprintln(c.Stdout, usage)
		return err
	}
	if args[0] != "review" {
		return fmt.Errorf("unknown spec command %q\n%s", args[0], usage)
	}
	return c.specReview(args[1:])
}

type specReviewList []string

func (list *specReviewList) String() string { return strings.Join(*list, ",") }

func (list *specReviewList) Set(value string) error {
	items := strings.Split(value, ",")
	for i, item := range items {
		items[i] = strings.TrimSpace(item)
		if items[i] == "" {
			return errors.New("expected a nonempty list item")
		}
	}
	*list = append(*list, items...)
	return nil
}

func (c CLI) specReview(args []string) (runErr error) {
	const command = "spec review"
	f := c.flags(command, "[dir]")
	opts := runner.SpecReviewOptions{Progress: c.Stderr, Diagnostics: c.Stderr}
	f.StringVar(&opts.Agent, "agent", "", "revision agent (defaults to runner.agent)")
	f.StringVar(&opts.Reviewer, "reviewer", "", "spec review agent (defaults to runner.reviewer, then the revision agent)")
	f.Var((*specReviewList)(&opts.Phases), "phase", "phase name (repeatable or comma-separated)")
	f.Var((*specReviewList)(&opts.Specs), "spec", "project-relative specification path (repeatable or comma-separated)")
	f.BoolVar(&opts.ReviewFix, "fix", false, "let the reviewer edit files directly")
	f.IntVar(&opts.ReviewRetries, "review-retries", 0, "maximum revision attempts (0..9; default: runner.review_retries, else 3)")
	f.BoolVar(&opts.NoCommit, "no-commit", false, "skip automatic Git commits")
	f.BoolVar(&opts.AllowDirty, "allow-dirty", false, "allow starting with uncommitted changes")
	f.DurationVar(&opts.Timeout, "timeout", 0, "timeout per agent step (0 for unlimited; default: workflow.step_timeout, else 30m)")
	f.Var((*notifyFlag)(&opts.Notify), "notify", "notify on completion or stop (off, end, phase; bare flag means end)")
	f.BoolVar(&opts.DryRun, "dry-run", false, "show the plan without running agents or writing review files")
	asJSON := f.Bool("json", false, "emit the plan or final record as JSON")
	streamJSON := f.Bool("stream-json", false, "emit realtime review events as NDJSON")
	cancelOnEOF := f.Bool("cancel-on-stdin-eof", false, "cancel the review when stdin closes")

	root, err := c.projectRoot(f, command, args)
	if errors.Is(err, flag.ErrHelp) {
		return err
	}
	defer c.updateNotice(*asJSON || *streamJSON)
	if *asJSON && *streamJSON {
		return errors.New("--json and --stream-json are mutually exclusive")
	}
	if *streamJSON {
		opts.Progress = io.Discard
		publish, finish := c.specReviewEvents(&runErr)
		opts.EventSink = publish
		defer finish()
	}
	if err != nil {
		return err
	}
	if err := c.rejectHomeDir(root); err != nil {
		return err
	}
	opts.Root = root
	f.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "fix":
			opts.ReviewFixSet = true
		case "review-retries":
			opts.ReviewRetriesSet = true
		case "timeout":
			opts.TimeoutSet = true
		}
	})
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
	opts.CodexTrust = codextrust.DefaultStore(c.HomeDir).Check
	opts.AgentTrust = agenttrust.DefaultStore(c.HomeDir).Check
	opts.CheckLinks = func() error {
		check := c
		check.Stdout = io.Discard
		return check.link([]string{"--check", root})
	}
	opts.CheckStatus = func() error {
		check := c
		check.Stdout = io.Discard
		return check.status([]string{root})
	}
	opts.ScanIdentity = c.scanIdentity()
	if dir, err := c.limitsDir(); err == nil {
		opts.LimitsDir = dir
	} else {
		fmt.Fprintf(c.Stderr, "warning: locate agent limits: %v\n", err)
	}
	opts.Notifier = func(n sysenv.Notification) { sysenv.Notify(n, c.Stderr) }

	signals, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithCancel(signals)
	defer cancel()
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
	procHandle := c.registerProcess(ctx, cancel, "spec review", root, opts.DryRun, collectFlagOptions(f), "starting")
	defer procHandle.Close()
	opts.OnProgress = procHandle.UpdateProgress
	result, err := runner.RunSpecReview(ctx, opts)
	if err != nil && ctx.Err() != nil && result.Record == nil && model.ExitCodeOf(err) != model.ExitDrift {
		err = &model.ExitError{Code: model.ExitDrift, Err: ctx.Err()}
	}
	if *streamJSON {
		return err
	}
	if *asJSON {
		switch {
		case result.Plan != nil:
			return errors.Join(err, writeJSON(c.Stdout, result.Plan))
		case result.Record != nil:
			return errors.Join(err, writeJSON(c.Stdout, result.Record))
		default:
			return err
		}
	}
	return errors.Join(err, c.printSpecReview(result))
}

func (c CLI) specReviewEvents(runErr *error) (publish func(model.SpecReviewEvent), finish func()) {
	encoder := jsonEncoder(c.Stdout)
	start := time.Now()
	var mu sync.Mutex
	var terminal bool
	var encodeErr error
	publish = func(event model.SpecReviewEvent) {
		mu.Lock()
		defer mu.Unlock()
		switch event.Type {
		case model.EventSpecReviewPlan, model.EventSpecReviewCompleted, model.EventSpecReviewFailed:
			terminal = true
		}
		if encodeErr == nil {
			if err := encoder.Encode(event); err != nil {
				encodeErr = fmt.Errorf("write spec review event: %w", err)
			}
		}
	}
	finish = func() {
		if *runErr != nil && !terminal {
			event := model.SpecReviewEvent{
				SchemaVersion: 1, Type: model.EventSpecReviewFailed, Timestamp: time.Now().UTC(),
				ElapsedMS: time.Since(start).Milliseconds(), Error: (*runErr).Error(),
				Status: model.SpecReviewFailed,
			}
			if model.ExitCodeOf(*runErr) == model.ExitDrift {
				event.Status = model.SpecReviewBlocked
			}
			if _, _, ok := runner.LimitOf(*runErr); ok {
				event.FailureKind = model.FailureUsageLimit
			} else {
				event.FailureKind, _, _ = runner.FailureOf(*runErr)
			}
			publish(event)
		}
		*runErr = errors.Join(*runErr, encodeErr)
	}
	return publish, finish
}

func (c CLI) printSpecReview(result runner.SpecReviewResult) error {
	switch {
	case result.Plan != nil:
		plan := result.Plan
		_, err := fmt.Fprintf(c.Stdout,
			"Phases: %s\nSpecs: %s\nDesign docs: %s\nReviewer: %s (direct fix: %t, retries: %d)\nRevision agent: %s\nStep timeout: %s\nAutomatic commit: %t\nNotify: %s\n",
			strings.Join(plan.Phases, ", "), strings.Join(plan.Specs, ", "), strings.Join(plan.DesignDocs, ", "),
			plan.Reviewer, plan.ReviewFix, plan.ReviewRetries, plan.Agent, plan.Timeout, !plan.NoCommit, plan.Notify)
		return err
	case result.Record != nil:
		record := result.Record
		if _, err := fmt.Fprintf(c.Stdout, "Spec review %s.\nPhases: %s\nSpecs: %s\nReport: %s\n",
			record.Status, strings.Join(record.Phases, ", "), strings.Join(record.Specs, ", "), record.ReviewReport); err != nil {
			return err
		}
		if record.Commit != "" {
			_, err := fmt.Fprintln(c.Stdout, "Commit:", record.Commit)
			return err
		}
	}
	return nil
}
