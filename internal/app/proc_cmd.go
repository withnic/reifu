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
	"text/tabwriter"

	"github.com/withnic/reifu/internal/proc"
)

type psReport struct {
	Processes []proc.Record `json:"processes"`
}

type cancelReport struct {
	Canceled []proc.CancelResult `json:"canceled"`
}

func (c CLI) procStore() (proc.Store, error) {
	if c.CacheDir != "" {
		return proc.Store{Dir: proc.DirForCache(c.CacheDir)}, nil
	}
	dir, err := proc.DefaultDir()
	if err != nil {
		return proc.Store{}, err
	}
	return proc.Store{Dir: dir}, nil
}

// collectFlagOptions returns a stable, sanitized summary of CLI flags explicitly
// passed by the user for display in `reifu ps`.
func collectFlagOptions(f *flag.FlagSet) []string {
	if f == nil {
		return nil
	}
	var out []string
	f.Visit(func(fl *flag.Flag) {
		switch fl.Name {
		case "reply", "on-finish":
			if fl.Value.String() == "" {
				out = append(out, "--"+fl.Name+"=")
			} else {
				out = append(out, "--"+fl.Name+"=<set>")
			}
			return
		}
		if b, ok := fl.Value.(interface{ IsBoolFlag() bool }); ok && b.IsBoolFlag() {
			if fl.Value.String() == "true" {
				out = append(out, "--"+fl.Name)
				return
			}
		}
		out = append(out, fmt.Sprintf("--%s=%s", fl.Name, fl.Value.String()))
	})
	return out
}

// registerProcess records a long-running command in the user cache registry
// and cancels ctx when `reifu cancel` creates its marker file.
func (c CLI) registerProcess(ctx context.Context, cancel context.CancelFunc, command, root string, dryRun bool, options []string, initialProgress string) *proc.Handle {
	if dryRun {
		return nil
	}
	store, err := c.procStore()
	if err != nil {
		fmt.Fprintf(c.Stderr, "warning: locate process registry: %v\n", err)
		return nil
	}
	handle, err := store.Register(ctx, cancel, command, root, options, initialProgress)
	if err != nil {
		fmt.Fprintf(c.Stderr, "warning: register running process: %v\n", err)
		return nil
	}
	return handle
}

func (c CLI) ps(args []string) error {
	f := c.flags("ps", "[dir]")
	asJSON := f.Bool("json", false, "emit running processes as JSON")
	operands, err := c.parseFlags(f, "ps", "[dir]", args)
	if err != nil {
		return err
	}
	if len(operands) > 1 {
		return errors.New("Usage: reifu ps [dir] [--json]")
	}
	filterDir := ""
	if len(operands) == 1 {
		filterDir, err = c.resolveDir(operands[0])
		if err != nil {
			return err
		}
	}
	store, err := c.procStore()
	if err != nil {
		return fmt.Errorf("locate process registry: %w", err)
	}
	records, err := store.List(filterDir)
	if err != nil {
		return err
	}
	if *asJSON {
		if records == nil {
			records = []proc.Record{}
		}
		return writeJSON(c.Stdout, psReport{Processes: records})
	}
	if len(records) == 0 {
		_, err := fmt.Fprintln(c.Stdout, "no running reifu processes")
		return err
	}
	tw := tabwriter.NewWriter(c.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "ID\tPID\tCOMMAND\tELAPSED\tSTATUS\tPROGRESS\tOPTIONS\tDIR")
	for _, rec := range records {
		status := "running"
		if rec.Canceling {
			status = "canceling"
		}
		progress := rec.Progress
		if progress == "" {
			progress = "-"
		}
		options := "-"
		if len(rec.Options) > 0 {
			options = strings.Join(rec.Options, " ")
		}
		fmt.Fprintf(tw, "%s\t%d\t%s\t%s\t%s\t%s\t%s\t%s\n",
			rec.ID, rec.PID, rec.Command, rec.Elapsed, status, progress, options, rec.Dir)
	}
	return tw.Flush()
}

func (c CLI) cancel(args []string) error {
	f := c.flags("cancel", "[id|pid|dir]")
	all := f.Bool("all", false, "cancel all running reifu processes")
	force := f.Bool("force", false, "forcibly terminate the process tree")
	wait := f.Bool("wait", false, "wait until the process exits")
	timeout := f.Duration("timeout", proc.DefaultWaitTimeout, "maximum time to wait when --wait is set")
	asJSON := f.Bool("json", false, "emit cancellation results as JSON")
	operands, err := c.parseFlags(f, "cancel", "[id|pid|dir]", args)
	if err != nil {
		return err
	}
	if len(operands) > 1 {
		return errors.New("Usage: reifu cancel [id|pid|dir] [--all] [--force] [--wait] [--timeout <duration>] [--json]")
	}
	if *timeout < 0 {
		return errors.New("timeout must be nonnegative")
	}
	query := ""
	if len(operands) == 1 {
		query = operands[0]
	}
	store, err := c.procStore()
	if err != nil {
		return fmt.Errorf("locate process registry: %w", err)
	}
	records, err := store.List("")
	if err != nil {
		return err
	}
	cwd, err := c.resolveDir("")
	if err != nil {
		return err
	}
	targets, err := proc.ResolveTargets(records, query, *all, cwd, c.resolveDir)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	opts := proc.CancelOptions{
		Force:   *force,
		Wait:    *wait,
		Timeout: *timeout,
	}
	results := make([]proc.CancelResult, 0, len(targets))
	var cancelErr error
	for _, target := range targets {
		res, err := store.Cancel(ctx, target, opts)
		results = append(results, res)
		if err != nil {
			cancelErr = errors.Join(cancelErr, err)
		}
	}
	if *asJSON {
		return errors.Join(cancelErr, writeJSON(c.Stdout, cancelReport{Canceled: results}))
	}
	for _, res := range results {
		switch {
		case res.Forced && res.Stopped:
			fmt.Fprintf(c.Stdout, "Force terminated %s (%s, pid %d, %s)\n", res.ID, res.Command, res.PID, res.Dir)
		case res.Forced:
			fmt.Fprintf(c.Stdout, "Sent force termination to %s (%s, pid %d, %s)\n", res.ID, res.Command, res.PID, res.Dir)
		case res.Stopped:
			fmt.Fprintf(c.Stdout, "Canceled %s (%s, pid %d, %s)\n", res.ID, res.Command, res.PID, res.Dir)
		default:
			fmt.Fprintf(c.Stdout, "Requested cancellation for %s (%s, pid %d, %s)\n", res.ID, res.Command, res.PID, res.Dir)
		}
	}
	return cancelErr
}
