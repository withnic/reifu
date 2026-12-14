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
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/withnic/reifu/internal/proc"
	"github.com/withnic/reifu/internal/sysenv"
)

const (
	defaultPSWatchInterval = 2 * time.Second
	psWatchClearScreen     = "\x1b[H\x1b[J"
)

type psWatchOptions struct {
	ctx             context.Context
	list            func(filterDir string) ([]proc.Record, error)
	now             func() time.Time
	prepareTerminal func(io.Writer) (bool, func())
	newTicker       func(time.Duration) (<-chan time.Time, func())
}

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
	watch := f.Bool("watch", false, "continuously refresh the process list (Ctrl+C to stop)")
	interval := f.Duration("interval", defaultPSWatchInterval, "refresh interval for --watch (e.g. 500ms, 5s)")
	asJSON := f.Bool("json", false, "emit running processes as JSON")
	operands, err := c.parseFlags(f, "ps", "[dir]", args)
	if errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(c.Stdout, "\nExamples:\n  reifu ps --watch\n  reifu ps ./my-app --watch --interval 5s\n\nPress Ctrl+C to stop watching (running processes are not canceled).")
		return err
	}
	if err != nil {
		return err
	}
	if len(operands) > 1 {
		return errors.New("Usage: reifu ps [dir] [--watch] [--interval <duration>] [--json]")
	}
	intervalSet := false
	f.Visit(func(fl *flag.Flag) {
		if fl.Name == "interval" {
			intervalSet = true
		}
	})
	if *watch && *asJSON {
		return errors.New("--watch cannot be combined with --json")
	}
	if intervalSet && !*watch {
		return errors.New("--interval requires --watch")
	}
	if *watch && *interval <= 0 {
		return errors.New("--interval must be a positive duration (e.g. 500ms, 5s)")
	}
	filterDir := ""
	if len(operands) == 1 {
		filterDir, err = c.resolveDir(operands[0])
		if err != nil {
			return err
		}
	}
	var list func(string) ([]proc.Record, error)
	if c.psWatch != nil && c.psWatch.list != nil {
		list = c.psWatch.list
	} else {
		store, err := c.procStore()
		if err != nil {
			return fmt.Errorf("locate process registry: %w", err)
		}
		if c.psWatch != nil && c.psWatch.now != nil {
			store.Now = c.psWatch.now
		}
		list = store.List
	}
	if !*watch {
		records, err := list(filterDir)
		if err != nil {
			return err
		}
		if *asJSON {
			if records == nil {
				records = []proc.Record{}
			}
			return writeJSON(c.Stdout, psReport{Processes: records})
		}
		_, err = io.WriteString(c.Stdout, formatPSRecords(records))
		return err
	}
	var ctx context.Context
	var stopSignal context.CancelFunc
	if c.psWatch != nil && c.psWatch.ctx != nil {
		ctx = c.psWatch.ctx
		stopSignal = func() {}
	} else {
		ctx, stopSignal = signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	}
	defer stopSignal()

	prepareTerminal := sysenv.PrepareVirtualTerminal
	if c.psWatch != nil && c.psWatch.prepareTerminal != nil {
		prepareTerminal = c.psWatch.prepareTerminal
	}
	newTicker := defaultPSWatchTicker
	if c.psWatch != nil && c.psWatch.newTicker != nil {
		newTicker = c.psWatch.newTicker
	}
	return runPSWatch(ctx, c.Stdout, *interval, func() ([]proc.Record, error) {
		return list(filterDir)
	}, prepareTerminal, newTicker)
}

func formatPSRecords(records []proc.Record) string {
	if len(records) == 0 {
		return "no running reifu processes\n"
	}
	var b strings.Builder
	tw := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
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
	_ = tw.Flush()
	return b.String()
}

func defaultPSWatchTicker(interval time.Duration) (<-chan time.Time, func()) {
	ticker := time.NewTicker(interval)
	return ticker.C, ticker.Stop
}

func runPSWatch(
	ctx context.Context,
	out io.Writer,
	interval time.Duration,
	list func() ([]proc.Record, error),
	prepareTerminal func(io.Writer) (bool, func()),
	newTicker func(time.Duration) (<-chan time.Time, func()),
) error {
	if ctx.Err() != nil {
		return nil
	}
	interactive := false
	cleanupTerminal := func() {}
	if prepareTerminal != nil {
		var cleanup func()
		interactive, cleanup = prepareTerminal(out)
		if cleanup != nil {
			cleanupTerminal = cleanup
		}
	}
	defer cleanupTerminal()

	render := func(frame int) error {
		records, err := list()
		if err != nil {
			return err
		}
		body := formatPSRecords(records)
		payload := body
		if interactive {
			payload = psWatchClearScreen + body
		} else if frame > 0 {
			payload = "\n" + body
		}
		_, err = io.WriteString(out, payload)
		return err
	}

	if err := render(0); err != nil {
		return err
	}
	if ctx.Err() != nil {
		return nil
	}
	ticks, stopTicker := newTicker(interval)
	if stopTicker != nil {
		defer stopTicker()
	}
	for frame := 1; ; frame++ {
		if ctx.Err() != nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return nil
		case _, ok := <-ticks:
			if !ok {
				return nil
			}
			if ctx.Err() != nil {
				return nil
			}
			if err := render(frame); err != nil {
				return err
			}
		}
	}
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
