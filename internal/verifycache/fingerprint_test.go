package verifycache

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/withnic/reifu/internal/scan"
)

// skipMedium skips a Medium test (spec 043 §2.12): one that starts a child
// process (Git, a shell, a built binary).
func skipMedium(t *testing.T) {
	t.Helper()
	if testing.Short() {
		t.Skip("medium: starts processes")
	}
}

func runCmd(t *testing.T, dir string, name string, args ...string) string {
	t.Helper()
	skipMedium(t)
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s %v: %v\n%s", name, args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func gitCmd(t *testing.T, dir string, args ...string) string {
	t.Helper()
	return runCmd(t, dir, "git", args...)
}

// newRepo creates an empty repository with local settings only.
func newRepo(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	gitCmd(t, root, "init", "-q")
	for _, kv := range [][2]string{
		{"user.name", "Test"}, {"user.email", "test@example.com"}, {"commit.gpgsign", "false"},
		{"core.autocrlf", "false"}, {"core.safecrlf", "false"},
	} {
		gitCmd(t, root, "config", kv[0], kv[1])
	}
	return root
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func commitAll(t *testing.T, root, message string) {
	t.Helper()
	gitCmd(t, root, "add", "-A")
	gitCmd(t, root, "commit", "-q", "--allow-empty", "-m", message)
}

func testInputs(t *testing.T) Inputs {
	t.Helper()
	exe := filepath.Join(t.TempDir(), "reifu-test-binary")
	writeFile(t, exe, "binary v1")
	return Inputs{
		Config:     []byte(`{"workflow":{}}`),
		Version:    "v1.0.0 commit=abc",
		Executable: exe,
		Identity:   scan.Identity{Homes: []string{"/home/a", "/home/b"}, Users: []string{"alice"}},
	}
}

func mustFingerprint(t *testing.T, o Options, root string, in Inputs) string {
	t.Helper()
	fp, err := o.Fingerprint(context.Background(), root, in)
	if err != nil {
		t.Fatalf("Fingerprint: %v", err)
	}
	if !validFingerprint(fp) {
		t.Fatalf("Fingerprint = %q, want 64 lowercase hex characters", fp)
	}
	return fp
}

func assertUnavailable(t *testing.T, o Options, root string, in Inputs) error {
	t.Helper()
	fp, err := o.Fingerprint(context.Background(), root, in)
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("Fingerprint = %q, %v; want ErrUnavailable", fp, err)
	}
	if fp != "" {
		t.Fatalf("Fingerprint returned %q with an error", fp)
	}
	return err
}

// dirLink links link to the directory target: a symlink, or a junction on
// Windows without symlink rights.
func dirLink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err == nil {
		return
	}
	if runtime.GOOS == "windows" {
		skipMedium(t) // a junction starts cmd.exe
		if out, err := exec.Command("cmd.exe", "/d", "/c", "mklink", "/J", link, target).CombinedOutput(); err == nil {
			return
		} else {
			t.Skipf("cannot create a junction: %v %s", err, out)
		}
	}
	t.Skip("cannot create a directory link")
}

func TestFingerprintDetectsChanges(t *testing.T) {
	if formatName != "reifu-verify-state/2" {
		t.Fatalf("format = %q", formatName)
	}
	root := newRepo(t)
	in := testInputs(t)
	var o Options

	// Before the first commit there is no HEAD.
	writeFile(t, filepath.Join(root, "a.txt"), "one\n")
	unborn := mustFingerprint(t, o, root, in)
	if again := mustFingerprint(t, o, root, in); again != unborn {
		t.Fatalf("same unborn state gave %s then %s", unborn, again)
	}
	gitCmd(t, root, "add", "a.txt")
	unbornStaged := mustFingerprint(t, o, root, in)
	if unbornStaged == unborn {
		t.Fatal("staging before the first commit did not change the fingerprint")
	}
	commitAll(t, root, "first")

	prev := mustFingerprint(t, o, root, in)
	if again := mustFingerprint(t, o, root, in); again != prev {
		t.Fatalf("same state gave %s then %s", prev, again)
	}
	steps := []struct {
		name   string
		change func(t *testing.T, in *Inputs)
		unix   bool
	}{
		{name: "HEAD moves", change: func(t *testing.T, _ *Inputs) { commitAll(t, root, "empty") }},
		{name: "staged change", change: func(t *testing.T, _ *Inputs) {
			writeFile(t, filepath.Join(root, "a.txt"), "two\n")
			gitCmd(t, root, "add", "a.txt")
		}},
		{name: "unstaged change", change: func(t *testing.T, _ *Inputs) { writeFile(t, filepath.Join(root, "a.txt"), "three\n") }},
		{name: "untracked added", change: func(t *testing.T, _ *Inputs) { writeFile(t, filepath.Join(root, "dir", "u.txt"), "u1") }},
		{name: "untracked changed", change: func(t *testing.T, _ *Inputs) { writeFile(t, filepath.Join(root, "dir", "u.txt"), "u2") }},
		{name: "untracked removed", change: func(t *testing.T, _ *Inputs) {
			if err := os.Remove(filepath.Join(root, "dir", "u.txt")); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "executable bit", unix: true, change: func(t *testing.T, _ *Inputs) {
			if err := os.Chmod(filepath.Join(root, "a.txt"), 0o755); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "config bytes", change: func(t *testing.T, in *Inputs) { in.Config = []byte(`{"workflow":{} }`) }},
		{name: "version", change: func(t *testing.T, in *Inputs) { in.Version = "v1.0.1 commit=abc" }},
		{name: "executable contents", change: func(t *testing.T, in *Inputs) { writeFile(t, in.Executable, "binary v2") }},
		{name: "identity home added", change: func(t *testing.T, in *Inputs) {
			in.Identity = scan.Identity{Homes: []string{"/home/a", "/home/b", ""}, Users: []string{"alice"}}
		}},
		{name: "identity user changed", change: func(t *testing.T, in *Inputs) {
			in.Identity = scan.Identity{Homes: []string{"/home/a", "/home/b", ""}, Users: []string{"bob"}}
		}},
		{name: "identity moved from homes to users", change: func(t *testing.T, in *Inputs) {
			in.Identity = scan.Identity{Homes: []string{"/home/a", "/home/b"}, Users: []string{"", "bob"}}
		}},
		// The resolved test size (spec 043 §2.5): a small pass must not
		// skip a medium (full) verification.
		{name: "test size small", change: func(t *testing.T, in *Inputs) { in.TestSize = "small" }},
		{name: "test size medium", change: func(t *testing.T, in *Inputs) { in.TestSize = "medium" }},
		{name: "test size cleared", change: func(t *testing.T, in *Inputs) { in.TestSize = "" }},
	}
	for _, step := range steps {
		t.Run(step.name, func(t *testing.T) {
			if step.unix && runtime.GOOS == "windows" {
				t.Skip("the executable bit is not tracked on Windows")
			}
			step.change(t, &in)
			got := mustFingerprint(t, o, root, in)
			if got == prev {
				t.Fatalf("fingerprint did not change after %s", step.name)
			}
			prev = got
		})
	}
}

func TestFingerprintIgnoresRuntimeAndIgnoredFiles(t *testing.T) {
	root := newRepo(t)
	in := testInputs(t)
	var o Options
	writeFile(t, filepath.Join(root, ".gitignore"), "ignored/\n*.log\n")
	writeFile(t, filepath.Join(root, "a.txt"), "one\n")
	commitAll(t, root, "first")

	base := mustFingerprint(t, o, root, in)
	for _, name := range []string{
		".reifu/runs/x/log.txt", ".reifu.run.json", ".reifu.state.json", ".reifu.lock", ".reifu.tmp.123",
		"BLOCKED_REPORT.md", "ignored/cache.bin", "debug.log",
	} {
		writeFile(t, filepath.Join(root, filepath.FromSlash(name)), "changed "+name)
		if got := mustFingerprint(t, o, root, in); got != base {
			t.Fatalf("writing %s changed the fingerprint", name)
		}
	}
	if err := Save(root, base); err != nil {
		t.Fatal(err)
	}
	if got := mustFingerprint(t, o, root, in); got != base {
		t.Fatal("saving the verify state changed the fingerprint")
	}

	// A newer mtime would make a plain git status refresh the index.
	index := filepath.Join(root, ".git", "index")
	writeFile(t, filepath.Join(root, "a.txt"), "one\n")
	statusBefore := gitCmd(t, root, "--no-optional-locks", "status", "--porcelain")
	before, err := os.ReadFile(index)
	if err != nil {
		t.Fatal(err)
	}
	mustFingerprint(t, o, root, in)
	after, err := os.ReadFile(index)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("computing the fingerprint rewrote .git/index")
	}
	if statusAfter := gitCmd(t, root, "--no-optional-locks", "status", "--porcelain"); statusAfter != statusBefore {
		t.Fatalf("worktree status changed: %q -> %q", statusBefore, statusAfter)
	}
}

func TestFingerprintIgnoresDiffDrivers(t *testing.T) {
	root := newRepo(t)
	in := testInputs(t)
	var o Options
	writeFile(t, filepath.Join(root, ".gitattributes"), "*.txt diff=hide\n")
	writeFile(t, filepath.Join(root, "a.txt"), "one\n")
	commitAll(t, root, "first")
	gitCmd(t, root, "config", "diff.hide.textconv", "true")
	gitCmd(t, root, "config", "diff.hide.command", "true")
	gitCmd(t, root, "config", "diff.external", "true")

	// The status line stays " M" / "M "; only the diff tells the edits apart.
	writeFile(t, filepath.Join(root, "a.txt"), "two\n")
	unstaged1 := mustFingerprint(t, o, root, in)
	writeFile(t, filepath.Join(root, "a.txt"), "six\n")
	if mustFingerprint(t, o, root, in) == unstaged1 {
		t.Fatal("textconv or external diff hid an unstaged change")
	}
	gitCmd(t, root, "add", "a.txt")
	staged1 := mustFingerprint(t, o, root, in)
	writeFile(t, filepath.Join(root, "a.txt"), "ten\n")
	gitCmd(t, root, "add", "a.txt")
	if mustFingerprint(t, o, root, in) == staged1 {
		t.Fatal("textconv or external diff hid a staged change")
	}

	t.Run("replace refs", func(t *testing.T) {
		root := newRepo(t)
		writeFile(t, filepath.Join(root, "a.txt"), "one\n")
		commitAll(t, root, "first")
		head := gitCmd(t, root, "rev-parse", "HEAD")
		// Build a commit whose tree holds the new contents, then restore the index.
		writeFile(t, filepath.Join(root, "a.txt"), "two\n")
		gitCmd(t, root, "add", "a.txt")
		tree := gitCmd(t, root, "write-tree")
		other := gitCmd(t, root, "commit-tree", tree, "-p", head, "-m", "other")
		writeFile(t, filepath.Join(root, "a.txt"), "one\n")
		gitCmd(t, root, "add", "a.txt")
		clean := mustFingerprint(t, o, root, in)
		gitCmd(t, root, "replace", head, other)
		if got := mustFingerprint(t, o, root, in); got != clean {
			t.Fatal("a replace ref changed the fingerprint of an unchanged state")
		}
		writeFile(t, filepath.Join(root, "a.txt"), "two\n")
		gitCmd(t, root, "add", "a.txt")
		if gitCmd(t, root, "status", "--porcelain") != "" {
			t.Fatal("test setup: the replace ref should hide the change from a plain git status")
		}
		if mustFingerprint(t, o, root, in) == clean {
			t.Fatal("a replace ref hid a change")
		}
	})

	t.Run("fsmonitor", func(t *testing.T) {
		root := newRepo(t)
		writeFile(t, filepath.Join(root, "a.txt"), "one\n")
		commitAll(t, root, "first")
		hook := filepath.Join(t.TempDir(), "fsmonitor.sh")
		writeFile(t, hook, "#!/bin/sh\nprintf 'token\\0'\n")
		if err := os.Chmod(hook, 0o755); err != nil {
			t.Fatal(err)
		}
		gitCmd(t, root, "config", "core.fsmonitor", filepath.ToSlash(hook))
		clean := mustFingerprint(t, o, root, in)
		writeFile(t, filepath.Join(root, "a.txt"), "two\n")
		if mustFingerprint(t, o, root, in) == clean {
			t.Fatal("core.fsmonitor hid a change")
		}
	})
}

// wrapGit runs real Git, letting edit rewrite the arguments or answer instead.
func wrapGit(edit func(args []string, stdout io.Writer) (handled bool, newArgs []string, err error)) GitRunner {
	return func(ctx context.Context, dir string, args []string, stdout io.Writer) error {
		handled, newArgs, err := edit(args, stdout)
		if handled {
			return err
		}
		return runGit(ctx, dir, newArgs, stdout)
	}
}

func hasArg(args []string, arg string) bool { return slices.Contains(args, arg) }

func TestFingerprintUnavailable(t *testing.T) {
	in := testInputs(t)

	t.Run("not a repository", func(t *testing.T) {
		dir := t.TempDir()
		t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(dir))
		assertUnavailable(t, Options{}, dir, in)
	})

	t.Run("root below the top level", func(t *testing.T) {
		top := newRepo(t)
		project := filepath.Join(top, "project")
		writeFile(t, filepath.Join(project, "a.txt"), "one\n")
		commitAll(t, top, "first")
		assertUnavailable(t, Options{}, project, in)
		writeFile(t, filepath.Join(top, "sibling", "secret.txt"), "added outside the project")
		assertUnavailable(t, Options{}, project, in)
	})

	t.Run("submodules", func(t *testing.T) {
		root := newRepo(t)
		writeFile(t, filepath.Join(root, ".gitmodules"), "")
		assertUnavailable(t, Options{}, root, in)
	})

	t.Run("missing executable", func(t *testing.T) {
		root := newRepo(t)
		bad := in
		bad.Executable = filepath.Join(t.TempDir(), "missing")
		assertUnavailable(t, Options{}, root, bad)
		bad.Executable = ""
		assertUnavailable(t, Options{}, root, bad)
	})

	root := newRepo(t)
	writeFile(t, filepath.Join(root, "a.txt"), "one\n")
	commitAll(t, root, "first")
	mustFingerprint(t, Options{}, root, in)

	t.Run("git fails to start", func(t *testing.T) {
		o := Options{Git: func(context.Context, string, []string, io.Writer) error { return errors.New("exec: git not found") }}
		assertUnavailable(t, o, root, in)
	})

	t.Run("git exits non-zero", func(t *testing.T) {
		for _, sub := range []string{"status", "diff", "diff-files", "ls-files", "--show-toplevel", "--verify"} {
			o := Options{Git: wrapGit(func(args []string, _ io.Writer) (bool, []string, error) {
				if hasArg(args, sub) {
					// An unknown global option makes real Git exit with 129.
					return false, append([]string{"--no-such-option"}, args...), nil
				}
				return false, args, nil
			})}
			err := assertUnavailable(t, o, root, in)
			var exit *exec.ExitError
			if !errors.As(err, &exit) {
				t.Fatalf("%s: error %v is not a Git exit", sub, err)
			}
		}
	})

	t.Run("deadline", func(t *testing.T) {
		o := Options{Git: wrapGit(func(args []string, _ io.Writer) (bool, []string, error) {
			if hasArg(args, "diff") {
				return true, nil, context.DeadlineExceeded
			}
			return false, args, nil
		})}
		err := assertUnavailable(t, o, root, in)
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("error %v does not report the deadline", err)
		}
	})

	t.Run("untracked limit", func(t *testing.T) {
		root := newRepo(t)
		writeFile(t, filepath.Join(root, "a.txt"), "1234")
		writeFile(t, filepath.Join(root, "b.txt"), "567890")
		o := Options{UntrackedLimit: 10}
		mustFingerprint(t, o, root, in)
		writeFile(t, filepath.Join(root, "b.txt"), "5678901")
		assertUnavailable(t, o, root, in)
	})

	t.Run("untracked parent outside the root", func(t *testing.T) {
		root := newRepo(t)
		outside := t.TempDir()
		writeFile(t, filepath.Join(outside, "f.txt"), "outside")
		dirLink(t, outside, filepath.Join(root, "linked"))
		// Git may list the link itself; report the file below it as a
		// junction-aware Git would.
		o := Options{Git: wrapGit(func(args []string, stdout io.Writer) (bool, []string, error) {
			if hasArg(args, "ls-files") {
				_, err := io.WriteString(stdout, "linked/f.txt\x00")
				return true, nil, err
			}
			return false, args, nil
		})}
		assertUnavailable(t, o, root, in)
	})

	t.Run("untracked symlink outside is not followed", func(t *testing.T) {
		root := newRepo(t)
		outside := t.TempDir()
		first, second := filepath.Join(outside, "first.txt"), filepath.Join(outside, "second.txt")
		writeFile(t, first, "outside one")
		writeFile(t, second, "outside two")
		link := filepath.Join(root, "out.txt")
		if err := os.Symlink(first, link); err != nil {
			t.Skipf("cannot create a symlink: %v", err)
		}
		before := mustFingerprint(t, Options{}, root, in)
		writeFile(t, first, "outside one, changed")
		if got := mustFingerprint(t, Options{}, root, in); got != before {
			t.Fatal("the contents behind an untracked link changed the fingerprint")
		}
		if err := os.Remove(link); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(second, link); err != nil {
			t.Fatal(err)
		}
		if got := mustFingerprint(t, Options{}, root, in); got == before {
			t.Fatal("changing the link destination did not change the fingerprint")
		}
	})
}
