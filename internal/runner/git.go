package runner

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"

	"github.com/withnic/reifu/internal/fsx"
	"github.com/withnic/reifu/internal/model"
)

var runtimePaths = model.RuntimePaths

func sourcePaths() []string {
	paths := []string{"--", "."}
	for _, path := range runtimePaths {
		paths = append(paths, ":!"+path, ":(exclude,icase)"+path)
	}
	return paths
}

func git(ctx context.Context, root string, args ...string) (string, error) {
	return gitWithStdin(ctx, root, nil, args...)
}

func gitWithStdin(ctx context.Context, root string, stdin []byte, args ...string) (string, error) {
	out, err := gitOutput(ctx, root, stdin, args...)
	return strings.TrimSpace(out), err
}

func gitOutput(ctx context.Context, root string, stdin []byte, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = root
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git %q in %q: %w %s", args, root, errors.Join(err, ctx.Err()), strings.TrimSpace(stderr.String()))
	}
	return string(out), nil
}

// stageChanges stages unstaged modifications, deletions, and untracked files
// outside .gitignore and runtimePaths without passing negative pathspecs to
// `git add`, which fails when excluded paths are also matched by .gitignore.
func stageChanges(ctx context.Context, root string) error {
	args := append([]string{"status", "--porcelain", "-z", "--untracked-files=all"}, sourcePaths()...)
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = root
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("git %q in %q: %w %s", args, root, errors.Join(err, ctx.Err()), strings.TrimSpace(stderr.String()))
	}
	paths := parseUnstagedPorcelainZ(out)
	if len(paths) == 0 {
		return nil
	}
	var spec bytes.Buffer
	for _, p := range paths {
		spec.WriteString(p)
		spec.WriteByte(0)
	}
	_, err = gitWithStdin(ctx, root, spec.Bytes(), "add", "-A", "--pathspec-from-file=-", "--pathspec-file-nul")
	return err
}

func parseUnstagedPorcelainZ(out []byte) []string {
	var paths []string
	for len(out) > 0 {
		nul := bytes.IndexByte(out, 0)
		if nul < 0 {
			break
		}
		entry := out[:nul]
		out = out[nul+1:]
		if len(entry) < 4 {
			continue
		}
		x, y := entry[0], entry[1]
		path1 := string(entry[3:])
		var path2 string
		if x == 'R' || x == 'C' || y == 'R' || y == 'C' {
			if nextNul := bytes.IndexByte(out, 0); nextNul >= 0 {
				path2 = string(out[:nextNul])
				out = out[nextNul+1:]
			}
		}
		if y == ' ' {
			continue
		}
		paths = append(paths, path1)
		if path2 != "" {
			paths = append(paths, path2)
		}
	}
	return paths
}

func IsGitRepo(ctx context.Context, root string) (bool, error) {
	out, err := git(ctx, root, "rev-parse", "--is-inside-work-tree")
	return out == "true", err
}

func StatusPorcelain(ctx context.Context, root string) (string, error) {
	return git(ctx, root, append([]string{"status", "--porcelain", "--untracked-files=all"}, sourcePaths()...)...)
}

// snapshotWorktree records both the index and working file for each changed path.
func snapshotWorktree(ctx context.Context, root string) (*model.WorktreeSnapshot, error) {
	head, err := currentHead(ctx, root)
	if err != nil {
		return nil, err
	}
	status, err := gitOutput(ctx, root, nil, append([]string{"status", "--porcelain", "-z", "--no-renames", "--untracked-files=all", "--ignore-submodules=none"}, sourcePaths()...)...)
	if err != nil {
		return nil, err
	}
	snapshot := &model.WorktreeSnapshot{Head: head, Files: make(map[string]string)}
	if status == "" {
		return snapshot, nil
	}
	index, err := gitOutput(ctx, root, nil, append([]string{"ls-files", "--stage", "-z"}, sourcePaths()...)...)
	if err != nil {
		return nil, err
	}
	indexEntries := make(map[string]string)
	for _, entry := range strings.Split(index, "\x00") {
		if metadata, name, ok := strings.Cut(entry, "\t"); ok {
			indexEntries[name] += metadata + "\n"
		}
	}
	for _, entry := range strings.Split(strings.TrimSuffix(status, "\x00"), "\x00") {
		if len(entry) < 4 || entry[2] != ' ' {
			return nil, errors.New("unexpected Git status entry when recording worktree")
		}
		name := entry[3:]
		path, err := fsx.PathWithoutLinks(root, name)
		if err != nil {
			return nil, err
		}
		content := sha256.New()
		fmt.Fprintf(content, "%s\n%s", entry[:2], indexEntries[name])
		f, err := fsx.OpenRegular(path)
		if err == nil {
			info, statErr := f.Stat()
			if statErr == nil {
				fmt.Fprintf(content, "%o\n", info.Mode())
			}
			_, readErr := io.Copy(content, f)
			if err := errors.Join(statErr, readErr, f.Close()); err != nil {
				return nil, err
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		snapshot.Files[name] = fmt.Sprintf("%x", content.Sum(nil))
	}
	return snapshot, nil
}

func snapshotChanges(before, after *model.WorktreeSnapshot) []string {
	var changed []string
	for name, hash := range before.Files {
		if after.Files[name] != hash {
			changed = append(changed, name)
		}
	}
	for name := range after.Files {
		if _, found := before.Files[name]; !found {
			changed = append(changed, name)
		}
	}
	slices.Sort(changed)
	return changed
}

// currentHead returns an empty commit for an unborn worktree.
func currentHead(ctx context.Context, root string) (string, error) {
	head, err := git(ctx, root, "rev-parse", "--verify", "--quiet", "HEAD")
	var exit *exec.ExitError
	if ctx.Err() == nil && errors.As(err, &exit) && exit.ExitCode() == 1 {
		return "", nil
	}
	return head, err
}

func HeadShortSHA(ctx context.Context, root string) (string, error) {
	return git(ctx, root, "rev-parse", "--short", "HEAD")
}

func DiffStat(ctx context.Context, root, baseCommit string) (string, error) {
	args := []string{"diff", "--stat"}
	if baseCommit != "" {
		args = append(args, "--end-of-options", baseCommit)
	}
	return git(ctx, root, append(args, sourcePaths()...)...)
}

func worktreeStat(ctx context.Context, root, base string) (string, error) {
	stat, err := DiffStat(ctx, root, base)
	if err != nil {
		return "", err
	}
	if base == "" {
		staged, err := git(ctx, root, append([]string{"diff", "--cached", "--stat"}, sourcePaths()...)...)
		if err != nil {
			return "", err
		}
		stat = strings.TrimSpace(staged + "\n" + stat)
	}
	untracked, err := git(ctx, root, append([]string{"ls-files", "--others", "--exclude-standard"}, sourcePaths()...)...)
	if untracked != "" {
		stat = strings.TrimSpace(stat + "\nUntracked files:\n" + untracked)
	}
	return stat, err
}

func hasDiff(ctx context.Context, root string, args ...string) (bool, error) {
	_, err := git(ctx, root, args...)
	var exit *exec.ExitError
	if ctx.Err() == nil && errors.As(err, &exit) && exit.ExitCode() == 1 {
		return true, nil
	}
	return false, err
}

func requireWorktreeRoot(ctx context.Context, root string) error {
	prefix, err := git(ctx, root, "rev-parse", "--show-prefix")
	if err != nil {
		return err
	}
	if prefix != "" {
		return fmt.Errorf("%q must be the root of the Git worktree for automatic commits", root)
	}
	return nil
}

func CommitAll(ctx context.Context, root, message string) (string, error) {
	if err := requireWorktreeRoot(ctx, root); err != nil {
		return "", err
	}
	// Refuse pre-staged runtime files instead of modifying the caller's index.
	args := []string{"diff", "--cached", "--quiet", "--"}
	for _, path := range runtimePaths {
		args = append(args, ":(icase)"+path)
	}
	dirty, err := hasDiff(ctx, root, args...)
	if err != nil {
		return "", err
	}
	if dirty {
		return "", fmt.Errorf("runtime files are already staged in %q; unstage them before committing", root)
	}
	if err := stageChanges(ctx, root); err != nil {
		return "", err
	}
	dirty, err = hasDiff(ctx, root, "diff", "--cached", "--quiet")
	if err != nil || !dirty {
		return "", err
	}
	if _, err := git(ctx, root, "commit", "-m", message); err != nil {
		return "", err
	}
	return HeadShortSHA(ctx, root)
}
