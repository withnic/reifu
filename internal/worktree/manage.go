package worktree

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path"
	"slices"
	"strings"
	"unicode"

	"github.com/withnic/reifu/internal/fsx"
	"github.com/withnic/reifu/internal/model"
	"github.com/withnic/reifu/internal/sysenv"
)

type RemoveOptions struct {
	Dir, Name                   string
	DryRun, Force, DeleteBranch bool
	Warnings                    io.Writer
}

func Remove(ctx context.Context, opts RemoveOptions) (model.WorktreeRemoveResult, error) {
	result := model.WorktreeRemoveResult{DryRun: opts.DryRun}
	repo, err := ResolveRepo(ctx, opts.Dir)
	if err != nil {
		return result, err
	}
	entry, err := repo.selectEntry(opts.Name)
	if err != nil {
		return result, err
	}
	result.Name, result.Path, result.Branch = entry.Name, entry.Path, entry.Branch
	target := entry.Path
	if resolved, err := sysenv.ResolvePath(target); err == nil {
		target = resolved
	} else if !os.IsNotExist(err) {
		return result, err
	}
	cwd, err := os.Getwd()
	if err != nil {
		return result, err
	}
	cwd, err = sysenv.ResolvePath(cwd)
	if err != nil {
		return result, err
	}
	if containsPath(target, repo.Dir) || containsPath(target, cwd) {
		return result, fmt.Errorf("cannot remove worktree %q containing the current directory", entry.Path)
	}
	cfg, _, err := loadConfig(repo.SourceWorktree)
	if err != nil {
		return result, err
	}
	if !entry.Detached && entry.Branch != "" && isProtectedBranch(ctx, repo, cfg.Worktree, entry.Branch) {
		return result, fmt.Errorf("cannot remove protected branch worktree %q (branch %q); adjust worktree.protected_branches in .reifu.jsonc if intentional", entry.Path, entry.Branch)
	}
	merged := false
	if !opts.Force {
		if merged, err = ensureMerged(ctx, repo, cfg.Worktree, entry); err != nil {
			return result, err
		}
	}
	deleteBranch := opts.DeleteBranch && !entry.Detached && entry.Branch != ""
	if deleteBranch && !opts.Force && !merged {
		// Without a base branch to check against, git branch -d decides by the
		// current HEAD. Check it before removing anything so a refused branch
		// deletion does not leave the worktree already removed.
		if _, err := git(ctx, repo.Dir, "merge-base", "--is-ancestor", "refs/heads/"+entry.Branch, "HEAD"); err != nil {
			if exitCode(err, 1) {
				return result, fmt.Errorf("branch %q is not merged into HEAD; merge it first or pass --force", entry.Branch)
			}
			return result, fmt.Errorf("check merge status of %q against HEAD: %w", entry.Branch, err)
		}
	}
	if opts.DryRun {
		result.BranchDeleted = deleteBranch
		statusUpdated, err := syncStatusFile(repo.BareRoot, true, nil, func(s string) (string, bool) {
			return markStatusRemoved(s, entry.Name, entry.Branch)
		})
		if err != nil {
			return result, fmt.Errorf("update %s: %w", statusFileName, err)
		}
		result.StatusUpdated = statusUpdated
		return result, nil
	}
	unlinked, err := removeSkillLinks(target)
	if err != nil {
		return result, fmt.Errorf("remove skill links in worktree %q: %w", entry.Path, err)
	}
	args := []string{"worktree", "remove"}
	if opts.Force {
		args = append(args, "--force")
	}
	if _, err := git(ctx, repo.Dir, append(args, "--", entry.Path)...); err != nil {
		if unlinked > 0 {
			return result, fmt.Errorf("%w; its skill links were already removed, so run reifu link in %q to restore them", err, entry.Path)
		}
		return result, err
	}
	// Git for Windows can leave behind junctions and their parent directories.
	if err := fsx.RemoveEmptyDirTree(entry.Path); err != nil {
		return result, fmt.Errorf("worktree %q removed from Git but directory cleanup failed: %w", entry.Path, err)
	}
	if deleteBranch {
		// git branch -d checks the current HEAD, which differs from the base
		// branches ensureMerged already checked when run from another worktree.
		flag := "-d"
		if opts.Force || merged {
			flag = "-D"
		}
		if _, err := git(ctx, repo.Dir, "branch", flag, "--", entry.Branch); err != nil {
			return result, fmt.Errorf("worktree %q removed but branch deletion failed: %w", entry.Path, err)
		}
		result.BranchDeleted = true
	}
	statusUpdated, err := syncStatusFile(repo.BareRoot, false, opts.Warnings, func(s string) (string, bool) {
		return markStatusRemoved(s, entry.Name, entry.Branch)
	})
	if err != nil {
		return result, fmt.Errorf("update %s: %w", statusFileName, err)
	}
	result.StatusUpdated = statusUpdated
	return result, nil
}

// removeSkillLinks removes the skill links recorded in the worktree's
// .reifu.state.json, leaving their sources alone. Git for Windows deletes a
// worktree in name order: it removes the link sources (.agents/skills/...)
// first, then fails on the now dangling junctions (.claude/skills/...) and
// leaves the rest of the worktree behind after unregistering it.
func removeSkillLinks(root string) (int, error) {
	const name = ".reifu.state.json"
	statePath, err := fsx.PathWithoutLinks(root, name)
	if err != nil {
		return 0, err
	}
	info, err := os.Lstat(statePath)
	if os.IsNotExist(err) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxStateSize {
		return 0, fmt.Errorf("%s is not a regular file of at most %d bytes", statePath, maxStateSize)
	}
	data, err := os.ReadFile(statePath)
	if err != nil {
		return 0, err
	}
	var state model.ReifuState
	if err := json.Unmarshal(data, &state); err != nil {
		return 0, fmt.Errorf("parse %s: %w", statePath, err)
	}
	removed := 0
	for _, dir := range slices.Sorted(maps.Keys(state.ManagedSkills)) {
		for _, skill := range state.ManagedSkills[dir] {
			target := path.Join(dir, skill)
			_, linked, err := fsx.InspectDirEntry(root, target)
			if err != nil {
				return removed, err
			}
			if !linked {
				continue
			}
			if err := fsx.RemoveDirLink(root, target); err != nil {
				return removed, fmt.Errorf("remove skill link %s: %w", target, err)
			}
			removed++
		}
	}
	return removed, nil
}

// maxStateSize bounds the .reifu.state.json read before removing a worktree.
const maxStateSize = 4 << 20

func isProtectedBranch(ctx context.Context, repo Repo, cfg model.WorktreeConfig, branch string) bool {
	if slices.Contains(cfg.EffectiveProtectedBranches(), branch) {
		return true
	}
	if len(cfg.ProtectedBranches) == 0 && repo.BareRoot != "" {
		if head, err := git(ctx, repo.CommonDir, "symbolic-ref", "--short", "HEAD"); err == nil && strings.TrimSpace(head) == branch {
			return true
		}
	}
	return false
}

// ensureMerged rejects a worktree whose branch (or detached HEAD) is not merged
// into any base branch. It reports whether the merge was verified, which is
// false when there is no ref or no base branch to check against.
func ensureMerged(ctx context.Context, repo Repo, cfg model.WorktreeConfig, entry model.WorktreeEntry) (bool, error) {
	ref := entry.Head
	label := entry.Head
	if !entry.Detached && entry.Branch != "" {
		ref = "refs/heads/" + entry.Branch
		label = entry.Branch
	}
	if ref == "" {
		return false, nil
	}
	bases := mergeBaseCandidates(ctx, repo, cfg)
	if len(bases) == 0 {
		return false, nil
	}
	for _, base := range bases {
		if _, err := git(ctx, repo.CommonDir, "merge-base", "--is-ancestor", ref, "refs/heads/"+base); err == nil {
			return true, nil
		} else if !exitCode(err, 1) {
			return false, fmt.Errorf("check merge status of %q against %q: %w", label, base, err)
		}
	}
	return false, fmt.Errorf("worktree %q (%s) is not merged into %s; merge it first or pass --force", entry.Name, label, strings.Join(bases, "/"))
}

func mergeBaseCandidates(ctx context.Context, repo Repo, cfg model.WorktreeConfig) []string {
	var candidates []string
	add := func(name string) {
		name = strings.TrimSpace(name)
		if name == "" || slices.Contains(candidates, name) {
			return
		}
		if _, err := git(ctx, repo.CommonDir, "show-ref", "--verify", "--quiet", "refs/heads/"+name); err == nil {
			candidates = append(candidates, name)
		}
	}
	if repo.BareRoot != "" {
		if head, err := git(ctx, repo.CommonDir, "symbolic-ref", "--short", "HEAD"); err == nil {
			add(head)
		}
	}
	for _, branch := range cfg.EffectiveProtectedBranches() {
		add(branch)
	}
	return candidates
}

// StartFunc starts an editor with the given argv, including the worktree path.
type StartFunc func(argv []string) error

type OpenOptions struct {
	Dir, Name, Editor string
	DryRun            bool
	StartFunc         StartFunc
}

func Open(ctx context.Context, opts OpenOptions) (model.WorktreeOpenResult, error) {
	result := model.WorktreeOpenResult{DryRun: opts.DryRun}
	repo, err := ResolveRepo(ctx, opts.Dir)
	if err != nil {
		return result, err
	}
	entry, err := repo.selectEntry(opts.Name)
	if err != nil {
		return result, err
	}
	result.Name, result.Path = entry.Name, entry.Path
	var configured []string
	if strings.TrimSpace(opts.Editor) == "" && strings.TrimSpace(os.Getenv("REIFU_EDITOR")) == "" {
		cfg, _, err := loadConfig(repo.SourceWorktree)
		if err != nil {
			return result, err
		}
		configured = cfg.Worktree.OpenCommand
	}
	result.Command, err = editorCommand(opts.Editor, configured, entry.Path)
	if err != nil || opts.DryRun {
		return result, err
	}
	return result, startEditor(ctx, opts.StartFunc, result.Command)
}

func editorCommand(editor string, configured []string, path string) ([]string, error) {
	editor = strings.TrimSpace(editor)
	if editor == "" {
		editor = strings.TrimSpace(os.Getenv("REIFU_EDITOR"))
	}
	argv := slices.Clone(configured)
	if editor != "" {
		var err error
		argv, err = splitCommand(editor)
		if err != nil {
			return nil, err
		}
	}
	if len(argv) == 0 || strings.TrimSpace(argv[0]) == "" {
		return nil, fmt.Errorf("set an editor with --editor, REIFU_EDITOR, or worktree.open_command")
	}
	return append(argv, path), nil
}

func startEditor(ctx context.Context, start StartFunc, argv []string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if start == nil {
		start = func(argv []string) error {
			cmd := exec.Command(argv[0], argv[1:]...)
			if err := cmd.Start(); err != nil {
				return err
			}
			go func() { _ = cmd.Wait() }()
			return nil
		}
	}
	if err := start(slices.Clone(argv)); err != nil {
		return fmt.Errorf("start editor %q: %w", argv[0], err)
	}
	return nil
}

// splitCommand handles whitespace, single and double quotes, and escaped
// quotes. Ordinary backslashes are retained for Windows paths.
func splitCommand(command string) ([]string, error) {
	var args []string
	var arg strings.Builder
	var quote rune
	started := false
	runes := []rune(command)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		switch {
		case r == '\\' && quote != '\'' && i+1 < len(runes) &&
			((quote == '"' && runes[i+1] == '"') ||
				(quote == 0 && (runes[i+1] == '\'' || runes[i+1] == '"' || unicode.IsSpace(runes[i+1])))):
			i++
			arg.WriteRune(runes[i])
			started = true
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				arg.WriteRune(r)
			}
		case r == '"' || r == '\'':
			quote, started = r, true
		case unicode.IsSpace(r):
			if started {
				args = append(args, arg.String())
				arg.Reset()
				started = false
			}
		default:
			arg.WriteRune(r)
			started = true
		}
	}
	if quote != 0 {
		return nil, fmt.Errorf("unterminated quote in editor command")
	}
	if started {
		args = append(args, arg.String())
	}
	return args, nil
}
