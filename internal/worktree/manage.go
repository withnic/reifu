package worktree

import (
	"context"
	"fmt"
	"os"
	"os/exec"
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
	if !opts.Force {
		if err := ensureMerged(ctx, repo, cfg.Worktree, entry); err != nil {
			return result, err
		}
	}
	deleteBranch := opts.DeleteBranch && !entry.Detached && entry.Branch != ""
	if opts.DryRun {
		result.BranchDeleted = deleteBranch
		return result, nil
	}
	args := []string{"worktree", "remove"}
	if opts.Force {
		args = append(args, "--force")
	}
	if _, err := git(ctx, repo.Dir, append(args, "--", entry.Path)...); err != nil {
		return result, err
	}
	// Git for Windows can leave behind junctions and their parent directories.
	if err := fsx.RemoveEmptyDirTree(entry.Path); err != nil {
		return result, fmt.Errorf("worktree %q removed from Git but directory cleanup failed: %w", entry.Path, err)
	}
	if deleteBranch {
		flag := "-d"
		if opts.Force {
			flag = "-D"
		}
		if _, err := git(ctx, repo.Dir, "branch", flag, "--", entry.Branch); err != nil {
			return result, fmt.Errorf("worktree %q removed but branch deletion failed: %w", entry.Path, err)
		}
		result.BranchDeleted = true
	}
	return result, nil
}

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

func ensureMerged(ctx context.Context, repo Repo, cfg model.WorktreeConfig, entry model.WorktreeEntry) error {
	ref := entry.Head
	label := entry.Head
	if !entry.Detached && entry.Branch != "" {
		ref = "refs/heads/" + entry.Branch
		label = entry.Branch
	}
	if ref == "" {
		return nil
	}
	bases := mergeBaseCandidates(ctx, repo, cfg)
	if len(bases) == 0 {
		return nil
	}
	for _, base := range bases {
		if _, err := git(ctx, repo.CommonDir, "merge-base", "--is-ancestor", ref, "refs/heads/"+base); err == nil {
			return nil
		} else if !exitCode(err, 1) {
			return fmt.Errorf("check merge status of %q against %q: %w", label, base, err)
		}
	}
	return fmt.Errorf("worktree %q (%s) is not merged into %s; merge it first or pass --force", entry.Name, label, strings.Join(bases, "/"))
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
