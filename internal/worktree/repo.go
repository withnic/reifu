// Package worktree manages Git worktrees and their local setup.
package worktree

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/withnic/reifu/internal/fsx"
	"github.com/withnic/reifu/internal/jsonc"
	"github.com/withnic/reifu/internal/model"
	"github.com/withnic/reifu/internal/sysenv"
)

type Repo struct {
	Dir             string
	CommonDir       string
	BareRoot        string
	SourceWorktree  string
	PrimaryWorktree string
	Entries         []model.WorktreeEntry
}

func git(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git %q in %q: %w: %s", args, dir, errors.Join(err, ctx.Err()), strings.TrimSpace(stderr.String()))
	}
	return string(out), nil
}

func exitCode(err error, code int) bool {
	var exit *exec.ExitError
	return errors.As(err, &exit) && exit.ExitCode() == code
}

func ResolveRepo(ctx context.Context, dir string) (Repo, error) {
	if dir == "" {
		dir = "."
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return Repo{}, err
	}
	dir, err = sysenv.ResolvePath(abs)
	if err != nil {
		return Repo{}, fmt.Errorf("resolve working directory %q: %w", abs, err)
	}
	common, err := git(ctx, dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return Repo{}, err
	}
	common = filepath.Clean(strings.TrimSuffix(strings.TrimSuffix(common, "\n"), "\r"))
	common, err = sysenv.ResolvePath(common)
	if err != nil {
		return Repo{}, fmt.Errorf("resolve Git common directory: %w", err)
	}
	bare, err := git(ctx, dir, "config", "--bool", "--get", "core.bare")
	if err != nil && (ctx.Err() != nil || !exitCode(err, 1)) {
		return Repo{}, err
	}
	entries, err := List(ctx, dir)
	if err != nil {
		return Repo{}, err
	}
	repo := Repo{Dir: dir, CommonDir: common, Entries: entries}
	isBare := strings.TrimSpace(bare) == "true" || (len(entries) != 0 && entries[0].Bare)
	if isBare {
		root := filepath.Dir(common)
		if filepath.Base(common) == ".bare" || hasHubGitFile(ctx, root, common) {
			repo.BareRoot = root
		}
	} else if len(entries) != 0 {
		repo.PrimaryWorktree = entries[0].Path
	}

	var fallback, master, main, current string
	for _, entry := range entries {
		if entry.Bare || entry.Prunable {
			continue
		}
		path, err := sysenv.ResolvePath(entry.Path)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return Repo{}, fmt.Errorf("resolve worktree %q: %w", entry.Path, err)
		}
		if containsPath(path, dir) && len(path) > len(current) {
			current = path
		}
		if fallback == "" {
			fallback = path
		}
		switch entry.Branch {
		case "main":
			main = path
		case "master":
			master = path
		}
	}
	repo.SourceWorktree = current
	if current == "" && isBare {
		for _, candidate := range []string{main, master, fallback} {
			if candidate != "" {
				repo.SourceWorktree = candidate
				break
			}
		}
	}
	return repo, nil
}

// A gitfile provides an explicit hub entry point for a differently named bare directory.
func hasHubGitFile(ctx context.Context, root, common string) bool {
	path := filepath.Join(root, ".git")
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	target, err := git(ctx, root, "rev-parse", "--resolve-git-dir", path)
	if err != nil {
		return false
	}
	target, err = sysenv.ResolvePath(absoluteFrom(root, strings.TrimSuffix(strings.TrimSuffix(target, "\n"), "\r")))
	return err == nil && sysenv.NormalizeProjectPath(target) == sysenv.NormalizeProjectPath(common)
}

func containsPath(parent, child string) bool {
	rel, err := filepath.Rel(sysenv.NormalizeProjectPath(parent), sysenv.NormalizeProjectPath(child))
	return err == nil && filepath.IsLocal(rel)
}

func List(ctx context.Context, dir string) ([]model.WorktreeEntry, error) {
	out, err := git(ctx, dir, "worktree", "list", "--porcelain", "-z")
	if err != nil {
		return nil, err
	}
	return ParsePorcelain(out), nil
}

// ParsePorcelain accepts both line-delimited and NUL-delimited porcelain.
func ParsePorcelain(output string) []model.WorktreeEntry {
	separator := "\n"
	if strings.Contains(output, "\x00") {
		separator = "\x00"
	}
	entries := []model.WorktreeEntry{}
	var entry *model.WorktreeEntry
	for _, record := range strings.Split(output, separator) {
		if separator == "\n" {
			record = strings.TrimSuffix(record, "\r")
		}
		field, value, _ := strings.Cut(record, " ")
		if field == "worktree" {
			if separator == "\n" && strings.HasPrefix(value, "\"") {
				if decoded, err := strconv.Unquote(value); err == nil {
					value = decoded
				}
			}
			path := filepath.FromSlash(value)
			entries = append(entries, model.WorktreeEntry{Name: filepath.Base(path), Path: path})
			entry = &entries[len(entries)-1]
			continue
		}
		if entry == nil {
			continue
		}
		switch field {
		case "":
			entry = nil
		case "HEAD":
			entry.Head = value
		case "branch":
			entry.Branch = strings.TrimPrefix(value, "refs/heads/")
		case "bare":
			entry.Bare = true
		case "detached":
			entry.Detached = true
		case "locked":
			entry.Locked = true
		case "prunable":
			entry.Prunable = true
		}
	}
	return entries
}

func (r Repo) selectEntry(name string) (model.WorktreeEntry, error) {
	if name == "" {
		return model.WorktreeEntry{}, fmt.Errorf("worktree name is required")
	}
	path := absoluteFrom(r.Dir, name)
	if resolved, err := sysenv.ResolvePath(path); err == nil {
		path = resolved
	}
	for _, matches := range []func(model.WorktreeEntry) bool{
		func(e model.WorktreeEntry) bool { return e.Name == name },
		func(e model.WorktreeEntry) bool { return e.Branch == name },
		func(e model.WorktreeEntry) bool {
			candidate := e.Path
			if resolved, err := sysenv.ResolvePath(candidate); err == nil {
				candidate = resolved
			}
			return sysenv.NormalizeProjectPath(candidate) == sysenv.NormalizeProjectPath(path)
		},
	} {
		var found model.WorktreeEntry
		var bare bool
		for _, entry := range r.Entries {
			if !matches(entry) {
				continue
			}
			if entry.Bare {
				bare = true
				continue
			}
			if found.Path != "" {
				return model.WorktreeEntry{}, fmt.Errorf("ambiguous worktree %q", name)
			}
			found = entry
		}
		if found.Path != "" {
			return found, nil
		}
		if bare {
			return model.WorktreeEntry{}, fmt.Errorf("%q refers to the bare repository", name)
		}
	}
	return model.WorktreeEntry{}, fmt.Errorf("worktree %q not found", name)
}

func absoluteFrom(dir, path string) string {
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	return filepath.Join(dir, path)
}

func loadConfig(source string) (model.ReifuConfig, bool, error) {
	var config model.ReifuConfig
	if source == "" {
		return config, false, nil
	}
	const name = ".reifu.jsonc"
	path, err := fsx.PathWithoutLinks(source, name)
	if err != nil {
		return config, false, err
	}
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return config, false, nil
	}
	if err != nil {
		return config, false, err
	}
	if !info.Mode().IsRegular() {
		return config, false, fmt.Errorf("config %q must be a regular file", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return config, false, err
	}
	if err := jsonc.Unmarshal(data, &config); err != nil {
		return config, false, fmt.Errorf("parse %q: %w", path, err)
	}
	config.ApplyDefaults()
	if err := config.Validate(); err != nil {
		return config, false, fmt.Errorf("validate %q: %w", path, err)
	}
	return config, true, nil
}
