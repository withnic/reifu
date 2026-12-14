// Package verifycache computes and stores the fingerprint of a project state
// that passed `reifu hook verify`, so an unchanged state can skip the checks
// (spec 038).
package verifycache

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/withnic/reifu/internal/fsx"
	"github.com/withnic/reifu/internal/model"
	"github.com/withnic/reifu/internal/scan"
)

// ErrUnavailable marks a state whose fingerprint cannot be taken. The caller
// then verifies every time and saves nothing.
var ErrUnavailable = errors.New("verify fingerprint unavailable")

const (
	// DefaultTimeout bounds the whole fingerprint computation.
	DefaultTimeout = 10 * time.Second
	// DefaultUntrackedLimit bounds the bytes read from untracked files.
	DefaultUntrackedLimit int64 = 64 << 20

	formatName = "reifu-verify-state/2"
	readChunk  = 32 << 10
)

// gitPrefix keeps textconv drivers, external diffs, replace refs and an
// fsmonitor hook from changing what Git reports (spec 038 §2.2).
var gitPrefix = []string{"--no-optional-locks", "--no-replace-objects", "-c", "core.fsmonitor=false"}

// Inputs are the values the caller collects outside the worktree.
type Inputs struct {
	// Config is the raw bytes of .reifu.jsonc.
	Config []byte
	// Version describes the running reifu build.
	Version string
	// Executable is the path of the running reifu binary.
	Executable string
	// Identity is the user identity used by the secret scan.
	Identity scan.Identity
	// TestSize is the resolved test size name ("" when workflow.test_sizes
	// is empty or not resolved; spec 043 §2.5).
	TestSize string
}

// GitRunner runs git with args in dir and streams its standard output to
// stdout. A non-zero exit returns an error (an *exec.ExitError for real Git).
type GitRunner func(ctx context.Context, dir string, args []string, stdout io.Writer) error

// Options replace the external parts of the computation. Zero values use the
// defaults.
type Options struct {
	Git            GitRunner
	Timeout        time.Duration
	UntrackedLimit int64
}

// Fingerprint computes the fingerprint of root with the default options.
func Fingerprint(ctx context.Context, root string, in Inputs) (string, error) {
	return Options{}.Fingerprint(ctx, root, in)
}

// Fingerprint returns the lowercase hex SHA-256 of the elements of spec 038
// §2.2. Errors that mean "cannot be taken" wrap ErrUnavailable.
func (o Options) Fingerprint(ctx context.Context, root string, in Inputs) (string, error) {
	if o.Git == nil {
		o.Git = runGit
	}
	if o.Timeout <= 0 {
		o.Timeout = DefaultTimeout
	}
	if o.UntrackedLimit <= 0 {
		o.UntrackedLimit = DefaultUntrackedLimit
	}
	ctx, cancel := context.WithTimeout(ctx, o.Timeout)
	defer cancel()
	f := fingerprinter{opts: o, root: root, hash: sha256.New()}
	if err := f.run(ctx, in); err != nil {
		return "", fmt.Errorf("%w: %w", ErrUnavailable, errors.Join(err, ctx.Err()))
	}
	return hex.EncodeToString(f.hash.Sum(nil)), nil
}

type fingerprinter struct {
	opts Options
	root string
	hash hash.Hash
	read int64
}

func (f *fingerprinter) run(ctx context.Context, in Inputs) error {
	if err := f.checkTopLevel(ctx); err != nil {
		return err
	}
	if _, err := os.Lstat(filepath.Join(f.root, ".gitmodules")); err == nil {
		return errors.New("the project has submodules (.gitmodules)")
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("inspect %s: %w", filepath.Join(f.root, ".gitmodules"), err)
	}
	if err := f.bytesField("format", []byte(formatName)); err != nil {
		return err
	}
	if err := f.bytesField("version", []byte(in.Version)); err != nil {
		return err
	}
	if err := f.executableField(in.Executable); err != nil {
		return err
	}
	if err := f.bytesField("config", in.Config); err != nil {
		return err
	}
	if err := f.bytesField("identity", encodeIdentity(in.Identity)); err != nil {
		return err
	}
	if err := f.bytesField("test-size", []byte(in.TestSize)); err != nil {
		return err
	}
	head, err := f.head(ctx)
	if err != nil {
		return err
	}
	if err := f.bytesField("head", head); err != nil {
		return err
	}
	for _, step := range []struct {
		name string
		args []string
	}{
		{"status", []string{"status", "--porcelain=v1", "-z", "--untracked-files=all", "--ignore-submodules=none"}},
		{"index-diff", []string{"diff", "--cached", "--binary", "--full-index", "--no-color", "--no-renames", "--no-textconv", "--no-ext-diff"}},
		// Porcelain `git diff` refreshes and rewrites the index even with
		// --no-optional-locks (Git 2.50), so the worktree patch comes from
		// the plumbing diff-files, which prints the same patch read-only.
		{"worktree-diff", []string{"diff-files", "-p", "--binary", "--full-index", "--no-color", "--no-renames", "--no-textconv", "--no-ext-diff"}},
	} {
		err := f.streamField(step.name, func(w io.Writer) error {
			return f.git(ctx, w, append(step.args, sourcePaths()...)...)
		})
		if err != nil {
			return err
		}
	}
	return f.untracked(ctx)
}

// checkTopLevel requires root to be the top of the Git worktree, so the
// fingerprint covers what the secret scan covers.
func (f *fingerprinter) checkTopLevel(ctx context.Context) error {
	var out bytes.Buffer
	if err := f.git(ctx, &out, "rev-parse", "--show-toplevel"); err != nil {
		return err
	}
	top := strings.TrimRight(out.String(), "\r\n")
	if top == "" {
		return errors.New("git rev-parse --show-toplevel returned no path")
	}
	topInfo, err := os.Stat(top)
	if err != nil {
		return fmt.Errorf("stat Git top level %s: %w", top, err)
	}
	rootInfo, err := os.Stat(f.root)
	if err != nil {
		return fmt.Errorf("stat project root %s: %w", f.root, err)
	}
	if !os.SameFile(topInfo, rootInfo) {
		return fmt.Errorf("project root %s is not the Git top level %s", f.root, top)
	}
	return nil
}

// head returns HEAD, or nothing before the first commit.
func (f *fingerprinter) head(ctx context.Context) ([]byte, error) {
	var out bytes.Buffer
	err := f.git(ctx, &out, "rev-parse", "--verify", "--quiet", "HEAD")
	var exit *exec.ExitError
	if err != nil && ctx.Err() == nil && errors.As(err, &exit) && exit.ExitCode() == 1 && out.Len() == 0 {
		return nil, nil
	}
	return out.Bytes(), err
}

func (f *fingerprinter) untracked(ctx context.Context) error {
	var out bytes.Buffer
	if err := f.git(ctx, &out, append([]string{"ls-files", "--others", "--exclude-standard", "-z"}, sourcePaths()...)...); err != nil {
		return err
	}
	var files []string
	for _, name := range strings.Split(out.String(), "\x00") {
		if name != "" {
			files = append(files, name)
		}
	}
	sort.Strings(files)
	for _, name := range files {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := f.untrackedFile(name); err != nil {
			return err
		}
	}
	return nil
}

// untrackedFile hashes one untracked path the way the secret scan inspects
// it (spec 038 §2.3). Links are never followed.
func (f *fingerprinter) untrackedFile(name string) error {
	name = strings.TrimSuffix(name, "/")
	if err := f.bytesField("untracked-path", []byte(name)); err != nil {
		return err
	}
	parent := filepath.Dir(filepath.FromSlash(name))
	if parent != "." {
		if err := fsx.ValidateWithinRoot(f.root, parent); err != nil {
			return fmt.Errorf("untracked file %s: %w", name, err)
		}
	}
	location := filepath.Join(f.root, filepath.FromSlash(name))
	info, err := os.Lstat(location)
	if err != nil {
		return fmt.Errorf("inspect untracked file %s: %w", location, err)
	}
	switch {
	case info.Mode().IsRegular():
		kind := "regular"
		if info.Mode().Perm()&0o111 != 0 {
			kind = "regular-executable"
		}
		if err := f.bytesField("untracked-kind", []byte(kind)); err != nil {
			return err
		}
		return f.streamField("untracked-data", func(w io.Writer) error {
			return f.copyUntracked(w, location, info)
		})
	case info.Mode()&os.ModeSymlink != 0:
		target, err := os.Readlink(location)
		if err != nil {
			return fmt.Errorf("read untracked link %s: %w", location, err)
		}
		if err := f.bytesField("untracked-kind", []byte("symlink")); err != nil {
			return err
		}
		return f.bytesField("untracked-data", []byte(target))
	default:
		return f.bytesField("untracked-kind", []byte("other:"+info.Mode().Type().String()))
	}
}

func (f *fingerprinter) copyUntracked(w io.Writer, location string, info os.FileInfo) error {
	file, err := os.Open(location)
	if err != nil {
		return fmt.Errorf("open untracked file %s: %w", location, err)
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil {
		return fmt.Errorf("stat untracked file %s: %w", location, err)
	}
	if !os.SameFile(info, opened) {
		return fmt.Errorf("untracked file %s changed while reading", location)
	}
	remaining := f.opts.UntrackedLimit - f.read
	n, err := io.CopyBuffer(w, io.LimitReader(file, remaining+1), make([]byte, readChunk))
	f.read += n
	if err != nil {
		return fmt.Errorf("read untracked file %s: %w", location, err)
	}
	if f.read > f.opts.UntrackedLimit {
		return fmt.Errorf("untracked files exceed %d bytes", f.opts.UntrackedLimit)
	}
	return nil
}

func (f *fingerprinter) executableField(path string) error {
	if path == "" {
		return errors.New("reifu executable path is unknown")
	}
	file, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open reifu executable %s: %w", path, err)
	}
	defer file.Close()
	sum := sha256.New()
	if _, err := io.CopyBuffer(sum, file, make([]byte, readChunk)); err != nil {
		return fmt.Errorf("read reifu executable %s: %w", path, err)
	}
	return f.bytesField("executable", sum.Sum(nil))
}

func (f *fingerprinter) git(ctx context.Context, stdout io.Writer, args ...string) error {
	full := append(append([]string{}, gitPrefix...), args...)
	if err := f.opts.Git(ctx, f.root, full, stdout); err != nil {
		return fmt.Errorf("git %s in %s: %w", args[0], f.root, err)
	}
	return nil
}

// bytesField writes one element as its name, then its content.
func (f *fingerprinter) bytesField(name string, data []byte) error {
	return f.streamField(name, func(w io.Writer) error {
		_, err := w.Write(data)
		return err
	})
}

// streamField writes the element name as a length-prefixed frame, then the
// content as length-prefixed chunks ended by an empty chunk. Elements cannot
// run into each other, and the content is never held in memory.
func (f *fingerprinter) streamField(name string, write func(io.Writer) error) error {
	writeFrame(f.hash, []byte(name))
	if err := write(chunkWriter{f.hash}); err != nil {
		return err
	}
	writeFrame(f.hash, nil)
	return nil
}

type chunkWriter struct{ h hash.Hash }

func (c chunkWriter) Write(p []byte) (int, error) {
	if len(p) > 0 {
		writeFrame(c.h, p)
	}
	return len(p), nil
}

func writeFrame(w io.Writer, data []byte) {
	var size [8]byte
	binary.BigEndian.PutUint64(size[:], uint64(len(data)))
	w.Write(size[:]) // hash.Hash never returns an error.
	w.Write(data)
}

// encodeIdentity lays out the homes, then the users, each as a count and
// length-prefixed values in their original order.
func encodeIdentity(id scan.Identity) []byte {
	var buf bytes.Buffer
	for _, list := range [][]string{id.Homes, id.Users} {
		var count [8]byte
		binary.BigEndian.PutUint64(count[:], uint64(len(list)))
		buf.Write(count[:])
		for _, value := range list {
			writeFrame(&buf, []byte(value))
		}
	}
	return buf.Bytes()
}

// sourcePaths limits Git to the project and drops the runtime paths, as the
// runner does for commits.
func sourcePaths() []string {
	paths := []string{"--", "."}
	for _, p := range model.RuntimePaths {
		paths = append(paths, ":!"+p, ":(exclude,icase)"+p)
	}
	return paths
}

// runGit is the default GitRunner. GIT_OPTIONAL_LOCKS=0 keeps git status
// from rewriting the index while the fingerprint is taken.
func runGit(ctx context.Context, dir string, args []string, stdout io.Writer) error {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	cmd.Env = append(cmd.Environ(), "GIT_OPTIONAL_LOCKS=0")
	cmd.Stdout = stdout
	cmd.WaitDelay = time.Second
	return cmd.Run()
}
