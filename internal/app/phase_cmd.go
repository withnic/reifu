package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/withnic/reifu/internal/model"
	"github.com/withnic/reifu/internal/runner"
)

const phaseUsage = `Usage: reifu phase <list|mark|unmark>

  list [dir] [--json]                  Show project-wide phase status and commits
  mark <name>... [--dir <dir>]         Record phases as completed in ` + model.PhaseLedgerPath + `
  unmark <name>... [--dir <dir>]       Record phases as pending again
                                       (mark/unmark: --no-commit, --dry-run, --json)`

func (c CLI) phase(args []string) error {
	if len(args) == 0 {
		return errors.New(phaseUsage)
	}
	switch args[0] {
	case "list":
		return c.phaseList(args[1:])
	case "mark":
		return c.phaseMark(args[1:], model.LedgerCompleted)
	case "unmark":
		return c.phaseMark(args[1:], model.LedgerPending)
	case "--help", "-h", "help":
		_, err := fmt.Fprintln(c.Stdout, phaseUsage)
		return err
	default:
		return fmt.Errorf("unknown phase command %q\n%s", args[0], phaseUsage)
	}
}

func (c CLI) phaseList(args []string) error {
	f := c.flags("phase list", "[dir]")
	asJSON := f.Bool("json", false, "emit the phase list as JSON")
	root, err := c.projectRoot(f, "phase list", args)
	if err != nil {
		return err
	}
	if err := c.rejectHomeDir(root); err != nil {
		return err
	}
	report, err := runner.ListPhases(root)
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(c.Stdout, report)
	}
	table := tabwriter.NewWriter(c.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(table, "PHASE\tSTATUS\tDECIDED BY\tAT (UTC)\tRUN ID\tIMPLEMENT COMMIT\tREVIEW COMMIT")
	for _, phase := range report.Phases {
		at := "-"
		if phase.At != nil {
			at = phase.At.UTC().Format(time.RFC3339)
		}
		fmt.Fprintf(table, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", phase.Name, phase.Status, phase.DecidedBy, at, firstNonEmpty(phase.RunID, "-"), firstNonEmpty(phase.ImplementCommit, "-"), firstNonEmpty(phase.ReviewCommit, "-"))
	}
	if err := table.Flush(); err != nil {
		return err
	}
	if len(report.Orphans) > 0 {
		_, err := fmt.Fprintf(c.Stdout, "\nIn %s without a phase file: %s\n", model.PhaseLedgerPath, strings.Join(report.Orphans, ", "))
		return err
	}
	return nil
}

func (c CLI) phaseMark(args []string, status model.LedgerStatus) error {
	command := "phase mark"
	if status == model.LedgerPending {
		command = "phase unmark"
	}
	f := c.flags(command, "<name>...")
	dir := f.String("dir", "", "project directory (default current directory)")
	noCommit := f.Bool("no-commit", false, "write the ledger without committing it")
	dryRun := f.Bool("dry-run", false, "show the planned ledger without writing it")
	asJSON := f.Bool("json", false, "emit the result as JSON")
	names, err := c.parseFlags(f, command, "<name>...", args)
	if err != nil {
		return err
	}
	if len(names) == 0 {
		return fmt.Errorf("%s requires at least one phase name", command)
	}
	root, err := c.resolveDir(*dir)
	if err != nil {
		return err
	}
	if err := c.rejectHomeDir(root); err != nil {
		return err
	}
	result, err := runner.MarkPhases(context.Background(), runner.MarkOptions{
		Root: root, Names: names, Status: status, NoCommit: *noCommit, DryRun: *dryRun, Diagnostics: c.Stderr,
	})
	if err != nil {
		return err
	}
	report := result.Report
	if *asJSON {
		return writeJSON(c.Stdout, report)
	}
	verb := "marked"
	if report.DryRun {
		verb = "would mark"
	}
	if len(report.Changed) > 0 {
		fmt.Fprintf(c.Stdout, "%s %s: %s\n", verb, status, strings.Join(report.Changed, ", "))
	}
	if len(report.Unchanged) > 0 {
		fmt.Fprintf(c.Stdout, "already %s: %s\n", status, strings.Join(report.Unchanged, ", "))
	}
	if report.Commit != "" {
		fmt.Fprintf(c.Stdout, "commit %s\n", report.Commit)
	}
	if report.DryRun && result.Ledger != nil {
		fmt.Fprintf(c.Stdout, "\n%s:\n", model.PhaseLedgerPath)
		_, err = c.Stdout.Write(result.Ledger)
	}
	return err
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}
