package worktree

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/withnic/reifu/internal/fsx"
	"github.com/withnic/reifu/internal/model"
	"github.com/withnic/reifu/internal/sysenv"
)

// SetupFunc can initialize the new worktree and record setup outcomes in result.
type SetupFunc func(ctx context.Context, path string, trust, approveGate bool, result *model.WorktreeAddResult) error

type AddOptions struct {
	Dir, Name, Path, Branch, From string
	DryRun, NoHook, Open          bool
	Trust, ApproveGate            *bool
	Editor                        string
	SetupFunc                     SetupFunc
	StartFunc                     StartFunc
	HookOutput                    io.Writer
	Warnings                      io.Writer
}

type copyPlan struct {
	name     string
	relative string
	source   string
}

func Add(ctx context.Context, opts AddOptions) (model.WorktreeAddResult, error) {
	result := model.WorktreeAddResult{
		Name: opts.Name, DryRun: opts.DryRun,
		CopiedFiles: []string{}, SkippedFiles: []string{}, HookCommand: []string{},
	}
	if opts.Name == "" || opts.Name == "." || opts.Name == ".." ||
		strings.ContainsAny(opts.Name, "/\\") || strings.ContainsFunc(opts.Name, unicode.IsControl) ||
		!filepath.IsLocal(opts.Name) || strings.Contains(opts.Name, ":") ||
		strings.HasSuffix(opts.Name, ".") || strings.HasSuffix(opts.Name, " ") {
		return result, fmt.Errorf("invalid worktree name %q", opts.Name)
	}
	repo, err := ResolveRepo(ctx, opts.Dir)
	if err != nil {
		return result, err
	}
	switch {
	case opts.Path != "":
		if filepath.VolumeName(opts.Path) != "" && !filepath.IsAbs(opts.Path) {
			return result, fmt.Errorf("worktree path %q is relative to a drive", opts.Path)
		}
		result.Path = absoluteFrom(repo.Dir, opts.Path)
	case repo.BareRoot != "":
		result.Path = filepath.Join(repo.BareRoot, opts.Name)
	case repo.PrimaryWorktree == "":
		base := filepath.Base(repo.CommonDir)
		if base != ".git" {
			base = strings.TrimSuffix(base, ".git")
		}
		result.Path = filepath.Join(filepath.Dir(repo.CommonDir), base+"-"+opts.Name)
	default:
		result.Path = filepath.Join(filepath.Dir(repo.PrimaryWorktree), filepath.Base(repo.PrimaryWorktree)+"-"+opts.Name)
	}
	if err := validateDestination(result.Path, repo); err != nil {
		return result, err
	}
	cfg, _, err := loadConfig(repo.SourceWorktree)
	if err != nil {
		return result, err
	}
	result.Branch = opts.Branch
	if result.Branch == "" {
		result.Branch = opts.Name
	}
	if strings.HasPrefix(result.Branch, "-") {
		return result, fmt.Errorf("invalid branch %q", result.Branch)
	}
	ref := "refs/heads/" + result.Branch
	if _, err := git(ctx, repo.Dir, "check-ref-format", ref); err != nil {
		return result, err
	}
	_, err = git(ctx, repo.Dir, "show-ref", "--verify", "--quiet", ref)
	exists := err == nil
	if !exists && (ctx.Err() != nil || !exitCode(err, 1)) {
		return result, err
	}
	if exists && (opts.Branch != "" || opts.From != "") {
		return result, fmt.Errorf("branch %q already exists", result.Branch)
	}
	start := "HEAD"
	if exists {
		start = ref
	} else if opts.From != "" {
		start = opts.From
	}
	pinned, err := git(ctx, repo.Dir, "rev-parse", "--verify", "--end-of-options", start+"^{commit}")
	if err != nil {
		return result, err
	}
	pinned = strings.TrimSpace(pinned)
	if exists {
		for _, entry := range repo.Entries {
			if !entry.Bare && entry.Branch == result.Branch {
				return result, fmt.Errorf("branch %q already checked out at %q", result.Branch, entry.Path)
			}
		}
	}
	if !opts.NoHook && len(cfg.Worktree.PostCreate) > 0 {
		result.HookCommands = make([][]string, len(cfg.Worktree.PostCreate))
		for i, cmd := range cfg.Worktree.PostCreate {
			result.HookCommands[i] = slices.Clone(cmd)
		}
		if len(result.HookCommands) == 1 {
			result.HookCommand = slices.Clone(result.HookCommands[0])
		}
	}
	var editor []string
	if opts.Open {
		editor, err = editorCommand(opts.Editor, cfg.Worktree.OpenCommand, result.Path)
		if err != nil {
			return result, err
		}
	}

	// Inspect the checkout before making a worktree so dry runs and real runs
	// agree on which tracked files already occupy copy destinations.
	copies, err := planCopies(ctx, repo, cfg.Worktree.CopyFiles, pinned, &result)
	if err != nil {
		return result, err
	}
	if opts.DryRun {
		result.CreatedBranch = !exists
		for _, copy := range copies {
			result.CopiedFiles = append(result.CopiedFiles, copy.name)
		}
		result.Trusted = effectiveBool(opts.Trust, cfg.Worktree.Trust)
		result.GateApproved = effectiveBool(opts.ApproveGate, cfg.Worktree.ApproveGate)
		statusUpdated, err := syncStatusFile(repo.BareRoot, true, nil, func(s string) (string, bool) {
			return upsertStatusRow(s, result.Name, result.Branch)
		})
		if err != nil {
			return result, fmt.Errorf("update %s: %w", statusFileName, err)
		}
		result.StatusUpdated = statusUpdated
		return result, nil
	}

	args := []string{"worktree", "add"}
	if !exists {
		args = append(args, "-b", result.Branch)
	}
	checkout := pinned
	if exists {
		checkout = result.Branch
	}
	args = append(args, "--", result.Path, checkout)
	if _, err := git(ctx, repo.Dir, args...); err != nil {
		return result, err
	}
	result.CreatedBranch = !exists
	statusUpdated, err := syncStatusFile(repo.BareRoot, false, opts.Warnings, func(s string) (string, bool) {
		return upsertStatusRow(s, result.Name, result.Branch)
	})
	if err != nil {
		return result, fmt.Errorf("update %s: %w", statusFileName, err)
	}
	result.StatusUpdated = statusUpdated
	for _, copy := range copies {
		copied, err := copyFile(result.Path, copy)
		if err != nil {
			return result, err
		}
		if copied {
			result.CopiedFiles = append(result.CopiedFiles, copy.name)
		} else {
			result.SkippedFiles = append(result.SkippedFiles, copy.name)
		}
	}
	if opts.SetupFunc != nil {
		if err := opts.SetupFunc(ctx, result.Path, effectiveBool(opts.Trust, cfg.Worktree.Trust), effectiveBool(opts.ApproveGate, cfg.Worktree.ApproveGate), &result); err != nil {
			return result, fmt.Errorf("set up worktree %q: %w", result.Path, err)
		}
	}
	for _, argv := range result.HookCommands {
		cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
		cmd.Dir = result.Path
		cmd.Env = append(cmd.Environ(),
			"REIFU_WORKTREE_PATH="+result.Path,
			"REIFU_WORKTREE_NAME="+result.Name,
			"REIFU_WORKTREE_BRANCH="+result.Branch,
			"REIFU_WORKTREE_SOURCE="+repo.SourceWorktree,
			"REIFU_WORKTREE_BARE_ROOT="+repo.BareRoot,
		)
		cmd.Stdout, cmd.Stderr = opts.HookOutput, opts.HookOutput
		if err := cmd.Start(); err != nil {
			return result, fmt.Errorf("start post_create in %q: %w", result.Path, err)
		}
		result.HookRan = true
		if err := cmd.Wait(); err != nil {
			return result, fmt.Errorf("run post_create in %q: %w", result.Path, err)
		}
	}
	if opts.Open {
		if err := startEditor(ctx, opts.StartFunc, editor); err != nil {
			return result, err
		}
		result.Opened = true
	}
	return result, nil
}

func effectiveBool(override *bool, configured bool) bool {
	if override != nil {
		return *override
	}
	return configured
}

func validateDestination(path string, repo Repo) error {
	for current := path; ; current = filepath.Dir(current) {
		info, err := os.Lstat(current)
		if err == nil {
			if !info.IsDir() || sysenv.IsPathLink(info) {
				return fmt.Errorf("destination component %q must be an ordinary directory", current)
			}
			resolved, err := sysenv.ResolvePath(current)
			if err != nil {
				return err
			}
			if containsPath(repo.CommonDir, resolved) {
				return fmt.Errorf("destination %q is inside the Git common directory", path)
			}
			if current == path {
				files, err := os.ReadDir(path)
				if err != nil {
					return err
				}
				if len(files) != 0 {
					return fmt.Errorf("destination %q is not empty", path)
				}
			}
			return nil
		}
		if !os.IsNotExist(err) || filepath.Dir(current) == current {
			return fmt.Errorf("inspect destination %q: %w", current, err)
		}
	}
}

func planCopies(ctx context.Context, repo Repo, names []string, commit string, result *model.WorktreeAddResult) ([]copyPlan, error) {
	seen := make(map[string]bool)
	var copies []copyPlan
	for _, name := range names {
		relative := filepath.Clean(filepath.FromSlash(strings.ReplaceAll(name, "\\", "/")))
		key := sysenv.NormalizeProjectPath(relative)
		if seen[key] {
			continue
		}
		seen[key] = true
		tracked, err := checkoutBlocksCopy(ctx, repo, commit, relative)
		if err != nil {
			return nil, err
		}
		if tracked {
			result.SkippedFiles = append(result.SkippedFiles, name)
			continue
		}
		found := false
		for _, root := range []string{repo.BareRoot, repo.SourceWorktree} {
			if root == "" {
				continue
			}
			path, err := fsx.PathWithoutLinks(root, relative)
			if err != nil {
				return nil, err
			}
			info, err := os.Lstat(path)
			if os.IsNotExist(err) || (err == nil && !info.Mode().IsRegular()) {
				continue
			}
			if err != nil {
				return nil, fmt.Errorf("inspect copy source %q: %w", path, err)
			}
			copies = append(copies, copyPlan{name: name, relative: relative, source: root})
			found = true
			break
		}
		if !found {
			result.SkippedFiles = append(result.SkippedFiles, name)
		}
	}
	return copies, nil
}

func checkoutBlocksCopy(ctx context.Context, repo Repo, commit, relative string) (bool, error) {
	paths := []string{filepath.ToSlash(relative)}
	for parent := filepath.Dir(relative); parent != "."; parent = filepath.Dir(parent) {
		paths = append(paths, filepath.ToSlash(parent))
	}
	args := []string{"--literal-pathspecs", "ls-tree", "--full-tree", "-t", "-z", commit, "--"}
	out, err := git(ctx, repo.Dir, append(args, paths...)...)
	if err != nil {
		return false, err
	}
	blocked := false
	for _, record := range strings.Split(out, "\x00") {
		header, path, ok := strings.Cut(record, "\t")
		if !ok {
			continue
		}
		mode, _, _ := strings.Cut(header, " ")
		switch {
		case mode == "120000":
			return false, fmt.Errorf("copy destination %q contains checkout symlink %q", relative, path)
		case path == paths[0], mode != "040000":
			blocked = true
		}
	}
	return blocked, nil
}

func copyFile(root string, copy copyPlan) (bool, error) {
	dest, err := fsx.PathWithoutLinks(root, copy.relative)
	if err != nil {
		return false, err
	}
	if _, err := os.Lstat(dest); err == nil {
		return false, nil
	} else if !os.IsNotExist(err) {
		return false, err
	}
	source, err := fsx.PathWithoutLinks(copy.source, copy.relative)
	if err != nil {
		return false, err
	}
	file, err := fsx.OpenRegular(source)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("open copy source %q: %w", source, err)
	}
	data, err := io.ReadAll(file)
	if err := errors.Join(err, file.Close()); err != nil {
		return false, fmt.Errorf("read copy source %q: %w", source, err)
	}
	if parent := filepath.Dir(copy.relative); parent != "." {
		if err := fsx.EnsureDirWithinRoot(root, parent); err != nil {
			return false, err
		}
	}
	err = fsx.WriteNewFileAtomicPreservingBytes(root, copy.relative, data)
	if errors.Is(err, os.ErrExist) {
		return false, nil
	}
	return err == nil, err
}
