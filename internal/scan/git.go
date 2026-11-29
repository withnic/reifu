package scan

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/withnic/reifu/internal/fsx"
	"github.com/withnic/reifu/internal/model"
)

const configPath = ".reifu.jsonc"

var ErrNotRepository = errors.New("not a Git worktree")

type Repository struct {
	root string
}

func Open(ctx context.Context, dir string) (Repository, error) {
	probe := Repository{root: dir}
	out, err := probe.git(ctx, "rev-parse", "--show-toplevel")
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && bytes.Contains(exit.Stderr, []byte("not a git repository")) {
			return Repository{}, ErrNotRepository
		}
		return Repository{}, err
	}
	return Repository{root: strings.TrimRight(out, "\r\n")}, nil
}

func (r Repository) git(ctx context.Context, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = r.root
	cmd.Env = append(cmd.Environ(), "LC_ALL=C")
	out, err := cmd.Output()
	if err != nil {
		// Git diagnostic text can contain raw filenames or revision arguments.
		return "", fmt.Errorf("git %s: %w", args[0], errors.Join(err, ctx.Err()))
	}
	return string(out), nil
}

func (r Repository) resolve(ctx context.Context, ref string) (string, error) {
	out, err := r.git(ctx, "rev-parse", "--verify", "--quiet", "--end-of-options", ref+"^{commit}")
	var exit *exec.ExitError
	if ctx.Err() == nil && errors.As(err, &exit) && exit.ExitCode() == 1 {
		return "", nil
	}
	return strings.TrimSpace(out), err
}

func (r Repository) emptyTree(ctx context.Context) (string, error) {
	out, err := r.git(ctx, "hash-object", "-t", "tree", "--stdin")
	return strings.TrimSpace(out), err
}

func (r Repository) baseline(ctx context.Context) (string, error) {
	head, err := r.resolve(ctx, "HEAD")
	if err != nil || head != "" {
		return head, err
	}
	return r.emptyTree(ctx)
}

func (r Repository) readConfig() (string, error) {
	name := filepath.Join(r.root, configPath)
	info, err := os.Lstat(name)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("inspect %s: %w", configPath, err)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("%s must be a regular file", configPath)
	}
	data, err := os.ReadFile(name)
	if err != nil {
		return "", fmt.Errorf("read %s: %w", configPath, err)
	}
	return string(data), nil
}

func (r Repository) configAt(ctx context.Context, rev string) (string, error) {
	spec := rev + ":" + configPath
	// Listing distinguishes an absent path from a failed object read.
	entry, err := r.git(ctx, "ls-tree", rev, "--", configPath)
	if err != nil || entry == "" {
		return "", err
	}
	return r.git(ctx, "cat-file", "blob", spec)
}

func (r Repository) worktree(ctx context.Context, s *scanState) error {
	base, err := r.baseline(ctx)
	if err != nil {
		return err
	}
	if err := r.diff(ctx, s, "", base); err != nil {
		return err
	}
	files, err := r.git(ctx, "ls-files", "-z", "--others", "--exclude-standard", "--")
	if err != nil {
		return err
	}
	for _, file := range strings.Split(strings.TrimSuffix(files, "\x00"), "\x00") {
		if file == "" || s.ignored(file) {
			continue
		}
		if err := r.untracked(s, file); err != nil {
			return err
		}
	}
	return nil
}

func (r Repository) untracked(s *scanState, file string) error {
	// An embedded untracked Git repository is reported with a trailing slash.
	file = strings.TrimSuffix(file, "/")
	s.file(file, "")
	parent := filepath.Dir(filepath.FromSlash(file))
	if parent != "." {
		if err := fsx.ValidateWithinRoot(r.root, parent); err != nil {
			return errors.New("cannot safely inspect an untracked file")
		}
	}
	name := filepath.Join(r.root, filepath.FromSlash(file))
	info, err := os.Lstat(name)
	if err != nil {
		return fmt.Errorf("inspect untracked file: %w", redactPathError(err))
	}
	var contents string
	switch {
	case info.Mode().IsRegular():
		var raw []byte
		raw, err = os.ReadFile(name)
		if bytes.IndexByte(raw, 0) >= 0 || !utf8.Valid(raw) {
			return nil
		}
		contents = string(raw)
	case info.Mode()&os.ModeSymlink != 0:
		contents, err = os.Readlink(name)
	default:
		return nil
	}
	if err != nil {
		return fmt.Errorf("read untracked file: %w", redactPathError(err))
	}
	for i, line := range strings.Split(contents, "\n") {
		s.line(file, i+1, "", strings.TrimSuffix(line, "\r"))
	}
	return nil
}

func redactPathError(err error) error {
	var pathErr *os.PathError
	if errors.As(err, &pathErr) {
		return pathErr.Err
	}
	return err
}

// ignored reports paths that never reach a commit. Run logs are always skipped;
// a worktree scan also skips the runtime paths that `reifu run` never stages,
// even when the project's .gitignore does not list them.
func (s *scanState) ignored(file string) bool {
	lower := strings.ToLower(file)
	if strings.HasPrefix(lower, ".reifu/runs/") {
		return true
	}
	if s.result.Target != "worktree" {
		return false
	}
	first, _, _ := strings.Cut(lower, "/")
	for _, pattern := range model.RuntimePaths {
		if ok, _ := path.Match(strings.ToLower(pattern), first); ok {
			return true
		}
	}
	return false
}

func (r Repository) history(ctx context.Context, s *scanState, options Options) error {
	from, to, ok := strings.Cut(options.Range, "..")
	if options.Unpushed {
		s.result.Target = "unpushed"
		to = "HEAD"
		var err error
		from, err = r.unpushedBase(ctx)
		if err != nil {
			return err
		}
	} else {
		s.result.Target = "range"
		if !ok || from == "" || to == "" || strings.HasPrefix(to, ".") || strings.Contains(to, "..") {
			return errors.New("expected --range <rev>..<rev>")
		}
	}
	left, err := r.resolve(ctx, from)
	if err != nil {
		return err
	}
	right, err := r.resolve(ctx, to)
	if err != nil {
		return err
	}
	if left == "" || right == "" {
		return errors.New("cannot resolve scan range to two commits")
	}
	s.result.Range = s.detector.redact(from+".."+to, false)
	list, err := r.git(ctx, "rev-list", "--reverse", "--parents", left+".."+right, "--")
	if err != nil {
		return err
	}
	for _, line := range strings.Split(strings.TrimSpace(list), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		commit := fields[0]
		base := ""
		if len(fields) > 1 {
			base = fields[1]
		} else {
			base, err = r.emptyTree(ctx)
			if err != nil {
				return err
			}
		}
		meta, err := r.git(ctx, "show", "-s", "--format=%h%x00%ae%x00%ce", commit, "--")
		if err != nil {
			return err
		}
		values := strings.Split(strings.TrimRight(meta, "\r\n"), "\x00")
		if len(values) != 3 {
			return errors.New("invalid Git commit metadata")
		}
		s.result.Commits++
		if err := r.diff(ctx, s, values[0], base, commit); err != nil {
			return err
		}
		s.author(values[0], values[1])
		if !strings.EqualFold(values[1], values[2]) {
			s.author(values[0], values[2])
		}
	}
	return nil
}

func (r Repository) unpushedBase(ctx context.Context) (string, error) {
	for _, ref := range []string{"@{upstream}", "origin/HEAD", "main"} {
		sha, err := r.resolve(ctx, ref)
		if err != nil {
			return "", err
		}
		if sha == "" {
			continue
		}
		if ref == "main" {
			return ref, nil
		}
		name, err := r.git(ctx, "rev-parse", "--symbolic-full-name", ref)
		return strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(name), "refs/remotes/"), "refs/heads/"), err
	}
	return "", errors.New("上流ブランチ、origin/HEAD、main のいずれも見つかりません")
}

func (r Repository) diff(ctx context.Context, s *scanState, commit string, revisions ...string) error {
	args := []string{"diff", "--raw", "-z", "-p", "-U0", "--no-color", "--no-ext-diff", "--no-textconv", "--find-renames",
		"--submodule=short", "--ignore-submodules=dirty", "--src-prefix=a/", "--dst-prefix=b/"}
	args = append(args, revisions...)
	out, err := r.git(ctx, append(args, "--")...)
	if err != nil || out == "" {
		return err
	}
	raw, patch, ok := strings.Cut(out, "\x00\x00")
	if !ok {
		return errors.New("invalid Git diff metadata")
	}
	entries := strings.Split(raw, "\x00")
	for i := 0; i < len(entries); i++ {
		header := strings.Fields(entries[i])
		i++
		if len(header) != 5 || i >= len(entries) {
			return errors.New("invalid Git diff entry")
		}
		status := header[4][0]
		if status == 'R' || status == 'C' {
			i++
			if i >= len(entries) {
				return errors.New("invalid Git rename entry")
			}
		}
		if file := entries[i]; (status == 'A' || status == 'R' || status == 'C') && !s.ignored(file) {
			s.file(file, commit)
		}
	}
	return scanPatch(s, commit, patch)
}

var hunkHeader = regexp.MustCompile("^@@ -[0-9]+(?:,[0-9]+)? \\+([0-9]+)(?:,[0-9]+)? @@")

func scanPatch(s *scanState, commit, patch string) error {
	var file string
	var line int
	var hunk bool
	for _, text := range strings.Split(patch, "\n") {
		switch {
		case strings.HasPrefix(text, "diff --git "):
			file, hunk = "", false
		case !hunk && strings.HasPrefix(text, "+++ "):
			name := strings.TrimSuffix(strings.TrimPrefix(text, "+++ "), "\t")
			if strings.HasPrefix(name, "\"") {
				var err error
				name, err = strconv.Unquote(name)
				if err != nil {
					return errors.New("invalid quoted path in Git diff")
				}
			}
			if strings.HasPrefix(name, "b/") {
				file = name[2:]
			}
		case strings.HasPrefix(text, "@@ "):
			pos := hunkHeader.FindStringSubmatch(text)
			if pos == nil {
				return errors.New("invalid Git diff hunk")
			}
			var err error
			line, err = strconv.Atoi(pos[1])
			if err != nil {
				return errors.New("invalid Git diff line number")
			}
			hunk = true
		case hunk && strings.HasPrefix(text, "+"):
			if file != "" && !s.ignored(file) {
				s.line(file, line, commit, strings.TrimSuffix(text[1:], "\r"))
			}
			line++
		case hunk && strings.HasPrefix(text, " "):
			line++
		}
	}
	return nil
}
