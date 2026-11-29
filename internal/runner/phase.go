package runner

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/withnic/reifu/internal/fsx"
	"github.com/withnic/reifu/internal/model"
)

const (
	runLock = ".reifu/run.lock"
	// markLockTimeout keeps `phase mark` from waiting long behind a running `reifu run`.
	markLockTimeout = time.Second
)

func requireProjectDir(root string) error {
	info, err := os.Stat(root)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("project root %q is not a directory", root)
	}
	return nil
}

// ListPhases reports every current phase with its completion decision
// (spec 007 §3.4). A malformed ledger is an error.
func ListPhases(root string) (model.PhaseListReport, error) {
	report := model.PhaseListReport{Root: root, Phases: []model.PhaseListEntry{}, Orphans: []string{}}
	if err := requireProjectDir(root); err != nil {
		return report, err
	}
	phases, err := discoverOptional(root, "", false)
	if err != nil {
		return report, err
	}
	ledger, err := loadLedger(root)
	if err != nil {
		return report, err
	}
	names := phaseNames(phases)
	decisions := decidePhases(root, names, ledger, nil)
	for _, name := range names {
		d := decisions[strings.ToLower(name)]
		entry := model.PhaseListEntry{Name: name, Status: model.LedgerPending, DecidedBy: d.decidedBy, RunID: d.runID}
		if d.completed {
			entry.Status = model.LedgerCompleted
			if d.history != nil && d.history.phase.Status == model.PhaseCompleted {
				entry.ImplementCommit = d.history.phase.ImplementCommit
				entry.ReviewCommit = d.history.phase.ReviewCommit
			}
		}
		if d.decidedBy != model.DecidedByNone {
			at := d.at.UTC()
			if d.decidedBy == model.DecidedByLedger {
				at = at.Truncate(time.Second)
			}
			entry.At = &at
		}
		report.Phases = append(report.Phases, entry)
	}
	if ledger != nil {
		for stored := range ledger.Phases {
			if !slices.ContainsFunc(names, func(name string) bool { return strings.EqualFold(name, stored) }) {
				report.Orphans = append(report.Orphans, stored)
			}
		}
		slices.Sort(report.Orphans)
	}
	return report, nil
}

func phaseNames(phases []model.PhaseRunRecord) []string {
	names := make([]string, len(phases))
	for i, phase := range phases {
		names[i] = phase.Name
	}
	return names
}

// MarkOptions configures MarkPhases.
type MarkOptions struct {
	Root        string
	Names       []string
	Status      model.LedgerStatus
	NoCommit    bool
	DryRun      bool
	Diagnostics io.Writer
	Now         func() time.Time
}

// MarkResult is the outcome of MarkPhases. Ledger holds the content that was
// (or, with DryRun, would be) written; it is nil when nothing changed.
type MarkResult struct {
	Report model.PhaseMarkReport
	Ledger []byte
}

// MarkPhases records phases as completed or pending by hand (spec 007 §3.4).
func MarkPhases(ctx context.Context, opts MarkOptions) (MarkResult, error) {
	result := MarkResult{Report: model.PhaseMarkReport{Root: opts.Root, Changed: []string{}, Unchanged: []string{}, DryRun: opts.DryRun}}
	switch opts.Status {
	case model.LedgerCompleted, model.LedgerPending:
	default:
		return result, fmt.Errorf("invalid phase status %q", opts.Status)
	}
	if len(opts.Names) == 0 {
		return result, errors.New("specify at least one phase name")
	}
	if opts.Diagnostics == nil {
		opts.Diagnostics = io.Discard
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if err := requireProjectDir(opts.Root); err != nil {
		return result, err
	}
	phases, err := discoverOptional(opts.Root, "", false)
	if err != nil {
		return result, err
	}
	names, err := resolvePhaseNames(phaseNames(phases), opts.Names)
	if err != nil {
		return result, err
	}
	apply := func() error {
		ledger, existed, err := ledgerForWrite(opts.Root, opts.Diagnostics)
		if err != nil {
			return err
		}
		var decisions map[string]phaseDecision
		if existed {
			decisions = decidePhases(opts.Root, names, ledger, nil)
		}
		wantCompleted := opts.Status == model.LedgerCompleted
		now := opts.Now()
		for _, name := range names {
			if existed {
				if _, entry, ok := ledgerEntry(ledger, name); ok && entry.Status == opts.Status &&
					decisions[strings.ToLower(name)].completed == wantCompleted {
					result.Report.Unchanged = append(result.Report.Unchanged, name)
					continue
				}
			}
			setLedgerEntry(ledger, name, model.PhaseLedgerEntry{Status: opts.Status, At: now, Source: model.LedgerSourceManual})
			result.Report.Changed = append(result.Report.Changed, name)
		}
		if len(result.Report.Changed) == 0 {
			return nil
		}
		result.Ledger, err = encodeLedger(ledger)
		if err != nil || opts.DryRun {
			return err
		}
		if err := writeLedger(opts.Root, ledger); err != nil {
			return err
		}
		if opts.NoCommit {
			return nil
		}
		result.Report.Commit, err = commitLedger(ctx, opts.Root, opts.Status, result.Report.Changed, opts.Diagnostics)
		return err
	}
	if opts.DryRun {
		dir, err := projectPath(opts.Root, ".reifu")
		if err != nil {
			return result, err
		}
		if _, err := os.Stat(dir); errors.Is(err, os.ErrNotExist) {
			return result, apply() // Nothing has run here yet, so no lock to check.
		} else if err != nil {
			return result, err
		}
	} else if err := fsx.EnsureDirWithinRoot(opts.Root, ".reifu"); err != nil {
		return result, err
	}
	err = fsx.WithNamedFileLockTimeout(opts.Root, runLock, markLockTimeout, apply)
	if errors.Is(err, fsx.ErrLockTimeout) {
		return result, fmt.Errorf("a reifu run is in progress in %q (%s is locked); retry after it finishes: %w", opts.Root, runLock, err)
	}
	return result, err
}

func commitLedger(ctx context.Context, root string, status model.LedgerStatus, names []string, diag io.Writer) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if repo, err := IsGitRepo(ctx, root); err != nil || !repo {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		fmt.Fprintf(diag, "%q is not a Git worktree; wrote %s but did not commit\n", root, ledgerPath)
		return "", nil
	}
	if _, err := git(ctx, root, "add", "--", ledgerPath); err != nil {
		return "", err
	}
	dirty, err := hasDiff(ctx, root, "diff", "--cached", "--quiet", "--", ledgerPath)
	if err != nil {
		return "", err
	}
	if !dirty {
		return "", nil
	}
	message := fmt.Sprintf("chore(phase): mark %s %s", status, strings.Join(names, ", "))
	// A pathspec commits only the ledger, leaving other staged changes staged.
	if _, err := git(ctx, root, "commit", "-q", "-m", message, "--", ledgerPath); err != nil {
		return "", err
	}
	return HeadShortSHA(ctx, root)
}

// resolvePhaseNames maps requested names to phase file spellings, sorted and
// deduplicated. Unknown names fail with suggestions.
func resolvePhaseNames(current, requested []string) ([]string, error) {
	var resolved, unknown []string
	for _, want := range requested {
		want = strings.TrimSuffix(want, ".md")
		i := slices.IndexFunc(current, func(name string) bool { return strings.EqualFold(name, want) })
		if i < 0 {
			unknown = append(unknown, want)
			continue
		}
		if !slices.Contains(resolved, current[i]) {
			resolved = append(resolved, current[i])
		}
	}
	if len(unknown) > 0 {
		var msgs []string
		for _, name := range unknown {
			msg := fmt.Sprintf("unknown phase %q", name)
			if near := similarNames(current, name); len(near) > 0 {
				msg += fmt.Sprintf(" (did you mean %s?)", strings.Join(near, ", "))
			}
			msgs = append(msgs, msg)
		}
		return nil, errors.New(strings.Join(msgs, "; "))
	}
	slices.Sort(resolved)
	return resolved, nil
}

func similarNames(current []string, want string) []string {
	type candidate struct {
		name string
		dist int
	}
	lower := strings.ToLower(want)
	var found []candidate
	for _, name := range current {
		cand := strings.ToLower(name)
		dist := editDistance(lower, cand)
		if (lower != "" && (strings.Contains(cand, lower) || strings.Contains(lower, cand))) || dist <= max(2, len([]rune(lower))/3) {
			found = append(found, candidate{name, dist})
		}
	}
	slices.SortStableFunc(found, func(a, b candidate) int { return a.dist - b.dist })
	var names []string
	for _, c := range found[:min(len(found), 3)] {
		names = append(names, fmt.Sprintf("%q", c.name))
	}
	return names
}

func editDistance(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	prev := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur := make([]int, len(rb)+1)
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return prev[len(rb)]
}
