package app

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/withnic/reifu/internal/agenttrust"
	"github.com/withnic/reifu/internal/model"
	"github.com/withnic/reifu/internal/syncer"
	"github.com/withnic/reifu/internal/sysenv"
	"github.com/withnic/reifu/internal/worktree"
)

const worktreeUsage = `Usage: reifu worktree <add|list|remove|open|sync-root>

  add <name>       Create and set up a worktree
  list            List Git worktrees
  remove <name>   Remove a worktree
  open <name>     Open a worktree in an editor
  sync-root       Sync settings and skills to the bare root

Run reifu worktree <command> --help for options.`

func (c CLI) worktree(args []string) error {
	if len(args) == 0 {
		return errors.New(worktreeUsage)
	}
	switch args[0] {
	case "add":
		return c.worktreeAdd(args[1:])
	case "list":
		return c.worktreeList(args[1:])
	case "remove":
		return c.worktreeRemove(args[1:])
	case "open":
		return c.worktreeOpen(args[1:])
	case "sync-root":
		return c.worktreeSyncRoot(args[1:])
	case "-h", "--help", "help":
		_, err := fmt.Fprintln(c.Stdout, worktreeUsage)
		return err
	default:
		return fmt.Errorf("unknown worktree command %q\n%s", args[0], worktreeUsage)
	}
}

func (c CLI) worktreeArgs(f *flag.FlagSet, operand string, args []string) (dir, name string, err error) {
	operands, err := c.parseFlags(f, f.Name(), operand, args)
	if err != nil {
		return "", "", err
	}
	if operand == "" {
		if len(operands) != 0 {
			return "", "", fmt.Errorf("%s takes no positional arguments", f.Name())
		}
	} else {
		if len(operands) != 1 || operands[0] == "" {
			return "", "", fmt.Errorf("%s requires exactly one %s", f.Name(), operand)
		}
		name = operands[0]
	}
	dir, err = c.resolveDir("")
	return dir, name, err
}

func (c CLI) worktreeAdd(args []string) error {
	f := c.flags("worktree add", "<name>")
	var opts worktree.AddOptions
	f.StringVar(&opts.Branch, "b", "", "create a branch with this name (alias: --branch)")
	f.StringVar(&opts.Branch, "branch", "", "create a branch with this name")
	f.StringVar(&opts.From, "from", "", "start the new branch at this ref")
	f.StringVar(&opts.Path, "path", "", "override the destination directory")
	trust := f.Bool("trust", false, "register trust for the new worktree")
	noTrust := f.Bool("no-trust", false, "skip trust registration")
	approveGate := f.Bool("approve-gate", false, "approve gate commands for the new worktree")
	noApproveGate := f.Bool("no-approve-gate", false, "skip gate approval")
	f.BoolVar(&opts.NoHook, "no-hook", false, "skip post_create")
	f.BoolVar(&opts.Open, "open", false, "open the new worktree in an editor")
	f.StringVar(&opts.Editor, "editor", "", "editor command for --open")
	f.BoolVar(&opts.DryRun, "dry-run", false, "preview the worktree creation")
	asJSON := f.Bool("json", false, "emit the result as JSON")
	dir, name, err := c.worktreeArgs(f, "<name>", args)
	if err != nil {
		return err
	}
	var trustSet, noTrustSet, approveGateSet, noApproveGateSet bool
	f.Visit(func(opt *flag.Flag) {
		trustSet = trustSet || opt.Name == "trust"
		noTrustSet = noTrustSet || opt.Name == "no-trust"
		approveGateSet = approveGateSet || opt.Name == "approve-gate"
		noApproveGateSet = noApproveGateSet || opt.Name == "no-approve-gate"
	})
	if trustSet && noTrustSet {
		return errors.New("--trust and --no-trust are mutually exclusive")
	}
	if approveGateSet && noApproveGateSet {
		return errors.New("--approve-gate and --no-approve-gate are mutually exclusive")
	}
	switch {
	case trustSet:
		opts.Trust = trust
	case noTrustSet:
		enabled := !*noTrust
		opts.Trust = &enabled
	}
	switch {
	case approveGateSet:
		opts.ApproveGate = approveGate
	case noApproveGateSet:
		enabled := !*noApproveGate
		opts.ApproveGate = &enabled
	}
	opts.Dir, opts.Name = dir, name
	opts.SetupFunc = c.setupWorktree
	opts.HookOutput = c.Stdout
	opts.Warnings = c.Stderr
	if *asJSON {
		opts.HookOutput = c.Stderr
	}
	result, err := worktree.Add(context.Background(), opts)
	if *asJSON {
		return errors.Join(err, writeJSON(c.Stdout, result))
	}
	if err != nil {
		return err
	}
	action := "Created"
	if result.DryRun {
		action = "Would create"
	}
	_, err = fmt.Fprintf(c.Stdout, "%s %s (branch %s)\nCopied: %s\nSkipped: %s\nLink: %t  Sync: %t  Trust: %t  Hook ran: %t  Opened: %t\n",
		action, result.Path, result.Branch, strings.Join(result.CopiedFiles, ", "), strings.Join(result.SkippedFiles, ", "),
		result.Linked, result.Synced, result.Trusted, result.HookRan, result.Opened)
	if err == nil && result.StatusUpdated {
		if result.DryRun {
			_, err = fmt.Fprintln(c.Stdout, "Would update STATUS.md")
		} else {
			_, err = fmt.Fprintln(c.Stdout, "Updated STATUS.md")
		}
	}
	if err == nil && result.DryRun && len(result.HookCommands) != 0 {
		for _, cmd := range result.HookCommands {
			if _, err = fmt.Fprintf(c.Stdout, "Would run post_create: %q\n", cmd); err != nil {
				break
			}
		}
	}
	if err == nil && result.GateApproved {
		if result.DryRun {
			_, err = fmt.Fprintln(c.Stdout, "Would approve gate")
		} else {
			_, err = fmt.Fprintln(c.Stdout, "Approved gate")
		}
	}
	return err
}

func (c CLI) setupWorktree(ctx context.Context, root string, trust, approveGate bool, result *model.WorktreeAddResult) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := c.rejectHomeDir(root); err != nil {
		return err
	}
	master, err := readRegular(root, syncer.MasterPath)
	if err != nil {
		return err
	}
	if master != nil {
		// Use the link command's preflight and locking without its human output.
		linkCLI := c
		linkCLI.Stdout = io.Discard
		if err := linkCLI.link([]string{"--", root}); err != nil {
			return fmt.Errorf("link: %w", err)
		}
		result.Linked = true
		env, err := sysenv.Detect(root)
		if err != nil {
			return err
		}
		if _, err := syncer.Sync(root, syncer.Options{Create: true, TargetOS: env.TargetOS(), Warnings: c.Stderr}); err != nil {
			return fmt.Errorf("sync: %w", err)
		}
		result.Synced = true
	}
	var cfg model.ReifuConfig
	var cfgLoaded bool
	loadCfg := func() error {
		if cfgLoaded {
			return nil
		}
		loaded, err := projectConfig(root, false)
		if err != nil {
			return err
		}
		cfg = loaded
		cfgLoaded = true
		return nil
	}
	if trust {
		if err := loadCfg(); err != nil {
			return err
		}
		store := agenttrust.DefaultStore(c.HomeDir)
		targets := store.Targets(agentNames(cfg.Agents.Targets))
		_, failed := registerTrust(store, root, targets, false)
		// Each worktree needs its own trust entry above, because Claude Code does
		// not inherit trust from a parent folder. In bare+worktree layouts the
		// common Git directory (e.g. .bare) is registered as well.
		if repo, repoErr := worktree.ResolveRepo(ctx, root); repoErr == nil && repo.BareRoot != "" && repo.CommonDir != "" {
			if _, commonFailed := registerTrust(store, repo.CommonDir, targets, false); len(commonFailed) > 0 {
				failed = append(failed, commonFailed...)
			}
		}
		result.Trusted = len(failed) == 0
		for _, err := range failed {
			result.TrustErrors = append(result.TrustErrors, err.Error())
			fmt.Fprintf(c.Stderr, "warning: trust: %v\n", err)
		}
	}
	if approveGate {
		if err := loadCfg(); err != nil {
			result.GateApproveError = err.Error()
			fmt.Fprintf(c.Stderr, "warning: gate approve: %v\n", err)
		} else if !cfg.Gate().Empty() {
			if err := c.approveGate(root, cfg); err != nil {
				result.GateApproveError = err.Error()
				fmt.Fprintf(c.Stderr, "warning: gate approve: %v\n", err)
			} else {
				result.GateApproved = true
			}
		}
	}
	return nil
}

func (c CLI) worktreeList(args []string) error {
	f := c.flags("worktree list", "")
	asJSON := f.Bool("json", false, "emit the worktree list as JSON")
	dir, _, err := c.worktreeArgs(f, "", args)
	if err != nil {
		return err
	}
	entries, err := worktree.List(context.Background(), dir)
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(c.Stdout, struct {
			Worktrees []model.WorktreeEntry `json:"worktrees"`
		}{entries})
	}
	table := tabwriter.NewWriter(c.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(table, "NAME\tBRANCH\tHEAD\tPATH\tSTATUS")
	for _, entry := range entries {
		status := "active"
		switch {
		case entry.Bare:
			status = "bare"
		case entry.Prunable:
			status = "prunable"
		case entry.Locked:
			status = "locked"
		case entry.Detached:
			status = "detached"
		}
		fmt.Fprintf(table, "%s\t%s\t%s\t%s\t%s\n", entry.Name, entry.Branch, entry.Head, entry.Path, status)
	}
	return table.Flush()
}

func (c CLI) worktreeRemove(args []string) error {
	f := c.flags("worktree remove", "<name>")
	var opts worktree.RemoveOptions
	f.BoolVar(&opts.Force, "force", false, "force worktree and branch removal")
	f.BoolVar(&opts.DeleteBranch, "delete-branch", false, "also delete the associated branch")
	f.BoolVar(&opts.DryRun, "dry-run", false, "preview removal")
	asJSON := f.Bool("json", false, "emit the result as JSON")
	dir, name, err := c.worktreeArgs(f, "<name>", args)
	if err != nil {
		return err
	}
	opts.Dir, opts.Name = dir, name
	opts.Warnings = c.Stderr
	result, err := worktree.Remove(context.Background(), opts)
	if *asJSON {
		return errors.Join(err, writeJSON(c.Stdout, result))
	}
	if err != nil {
		return err
	}
	action := "Removed"
	if result.DryRun {
		action = "Would remove"
	}
	_, err = fmt.Fprintf(c.Stdout, "%s %s (branch %s, delete branch: %t)\n", action, result.Path, result.Branch, result.BranchDeleted)
	if err == nil && result.StatusUpdated {
		if result.DryRun {
			_, err = fmt.Fprintln(c.Stdout, "Would update STATUS.md")
		} else {
			_, err = fmt.Fprintln(c.Stdout, "Updated STATUS.md")
		}
	}
	return err
}

func (c CLI) worktreeOpen(args []string) error {
	f := c.flags("worktree open", "<name>")
	var opts worktree.OpenOptions
	f.StringVar(&opts.Editor, "editor", "", "override the editor command")
	f.BoolVar(&opts.DryRun, "dry-run", false, "preview the editor command")
	asJSON := f.Bool("json", false, "emit the result as JSON")
	dir, name, err := c.worktreeArgs(f, "<name>", args)
	if err != nil {
		return err
	}
	opts.Dir, opts.Name = dir, name
	result, err := worktree.Open(context.Background(), opts)
	if *asJSON {
		return errors.Join(err, writeJSON(c.Stdout, result))
	}
	if err != nil {
		return err
	}
	action := "Opened"
	if result.DryRun {
		action = "Would open"
	}
	_, err = fmt.Fprintf(c.Stdout, "%s %s with %q\n", action, result.Path, result.Command)
	return err
}

func (c CLI) worktreeSyncRoot(args []string) error {
	f := c.flags("worktree sync-root", "")
	dryRun := f.Bool("dry-run", false, "preview bare-root changes")
	asJSON := f.Bool("json", false, "emit the result as JSON")
	dir, _, err := c.worktreeArgs(f, "", args)
	if err != nil {
		return err
	}
	result, err := worktree.SyncRoot(context.Background(), worktree.SyncRootOptions{
		Dir: dir, DryRun: *dryRun, Warnings: c.Stderr,
	})
	if *asJSON {
		return errors.Join(err, writeJSON(c.Stdout, result))
	}
	if err != nil {
		return err
	}
	action := "Synced"
	if *dryRun {
		action = "Would sync"
	}
	_, err = fmt.Fprintf(c.Stdout, "%s %s\nFiles: %s\nSkills: %s\n",
		action, result.BareRoot, strings.Join(result.WrittenFiles, ", "), strings.Join(result.LinkedSkills, ", "))
	if err == nil && len(result.CreatedDirs) > 0 {
		_, err = fmt.Fprintf(c.Stdout, "Dirs: %s\n", strings.Join(result.CreatedDirs, ", "))
	}
	return err
}
