package app

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/withnic/reifu/internal/agenttrust"
	"github.com/withnic/reifu/internal/codextrust"
	"github.com/withnic/reifu/internal/model"
	"github.com/withnic/reifu/internal/runner"
	"github.com/withnic/reifu/internal/syncer"
)

const lessonsUsage = "Usage: reifu lessons [show] [dir] [--json]\n" +
	"       reifu lessons extract [dir] [options]\n\n" +
	"  show      Display lessons and review history counts\n" +
	"  extract   Update lessons using past reviews\n"

func (c CLI) lessons(args []string) error {
	if len(args) > 0 {
		switch args[0] {
		case "show":
			return c.lessonsShow(args[1:])
		case "extract":
			return c.lessonsExtract(args[1:])
		case "-h", "--help":
			_, err := fmt.Fprint(c.Stdout, lessonsUsage)
			return err
		}
	}
	return c.lessonsShow(args)
}

func (c CLI) lessonsShow(args []string) error {
	const command = "lessons show"
	f := c.flags(command, "[dir]")
	asJSON := f.Bool("json", false, "emit lessons and history counts as JSON")
	root, err := c.projectRoot(f, command, args)
	if err != nil {
		return err
	}
	if err := c.rejectHomeDir(root); err != nil {
		return err
	}
	report, err := runner.InspectLessons(root)
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(c.Stdout, report)
	}
	_, err = fmt.Fprint(c.Stdout, formatLessonsFile(report.Code, ".reifu/runs/")+"\n"+
		formatLessonsFile(report.Spec, ".reifu/features/, .reifu/spec-reviews/"))
	return err
}

func formatLessonsFile(file model.LessonFileReport, historyDir string) string {
	status := "missing"
	if file.Exists {
		status = "present"
	}
	summary := fmt.Sprintf("%s (%s, %d items, %d bytes)\nReview history in %s: %d reports\n",
		file.Path, status, file.Items, file.Bytes, historyDir, file.HistoryReports)
	if file.Content == "" {
		return summary
	}
	return summary + "\n" + strings.TrimSuffix(file.Content, "\n") + "\n"
}

func (c CLI) lessonsExtract(args []string) error {
	const command = "lessons extract"
	opts := runner.LessonsExtractOptions{Progress: c.Stderr, Diagnostics: c.Stderr}
	f := c.flags(command, "[dir]")
	f.StringVar(&opts.Kind, "kind", "all", "lessons to extract (all, code, or spec)")
	f.StringVar(&opts.Agent, "agent", "", "agent to run (default project runner agent)")
	f.IntVar(&opts.Limit, "limit", runner.DefaultLessonsLimit, "maximum review reports per kind (1–100)")
	f.BoolVar(&opts.NoCommit, "no-commit", false, "write lessons without committing them")
	f.BoolVar(&opts.AllowDirty, "allow-dirty", false, "allow an uncommitted worktree (automatic commit includes existing changes)")
	f.BoolVar(&opts.DryRun, "dry-run", false, "show the extraction plan without writing or running the agent")
	f.DurationVar(&opts.Timeout, "timeout", 0, "timeout per agent call (default workflow.step_timeout or 30m, explicit 0 disables)")
	asJSON := f.Bool("json", false, "emit the extraction report as JSON")
	root, err := c.projectRoot(f, command, args)
	if err != nil {
		return err
	}
	defer c.updateNotice(*asJSON)
	if err := c.rejectHomeDir(root); err != nil {
		return err
	}
	if opts.Kind != "all" && opts.Kind != "code" && opts.Kind != "spec" {
		return fmt.Errorf("unknown lessons kind %q", opts.Kind)
	}
	if opts.Limit < 1 || opts.Limit > 100 {
		return errors.New("lessons limit must be between 1 and 100")
	}
	f.Visit(func(opt *flag.Flag) { opts.TimeoutSet = opts.TimeoutSet || opt.Name == "timeout" })
	opts.Root = root
	opts.CodexTrust = codextrust.DefaultStore(c.HomeDir).Check
	opts.AgentTrust = agenttrust.DefaultStore(c.HomeDir).Check
	opts.ScanIdentity = c.scanIdentity()
	if !opts.DryRun {
		if dir, err := c.limitsDir(); err == nil {
			opts.LimitsDir = dir
		} else {
			fmt.Fprintf(c.Stderr, "warning: locate agent limits: %v\n", err)
		}
	}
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
	signals, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithCancel(signals)
	defer cancel()
	procHandle := c.registerProcess(ctx, cancel, "lessons extract", root, opts.DryRun, collectFlagOptions(f), "extracting")
	defer procHandle.Close()
	report, err := runner.ExtractLessons(ctx, opts)
	if err != nil && ctx.Err() != nil && model.ExitCodeOf(err) != model.ExitDrift {
		err = &model.ExitError{Code: model.ExitDrift, Err: err}
	}
	if *asJSON {
		return errors.Join(err, writeJSON(c.Stdout, report))
	}
	if err != nil {
		return err
	}
	return c.printLessonsExtract(report)
}

func (c CLI) printLessonsExtract(report model.LessonsExtractReport) error {
	if report.CodeReports == 0 && report.SpecReports == 0 {
		_, err := fmt.Fprintln(c.Stdout, "抽出対象のレビュー履歴がありません")
		return err
	}
	var output strings.Builder
	if report.DryRun {
		fmt.Fprint(&output, "Would extract lessons")
	} else {
		fmt.Fprint(&output, "Extracted lessons")
	}
	fmt.Fprintf(&output, " with %s from %d code and %d spec review reports.\n",
		report.Agent, report.CodeReports, report.SpecReports)
	if !report.DryRun {
		if len(report.UpdatedFiles) == 0 {
			fmt.Fprintln(&output, "No lessons changed.")
		} else {
			fmt.Fprintf(&output, "Updated: %s\n", strings.Join(report.UpdatedFiles, ", "))
		}
	}
	if report.Commit != "" {
		fmt.Fprintf(&output, "Commit: %s\n", report.Commit)
	}
	_, err := fmt.Fprint(c.Stdout, output.String())
	return err
}
