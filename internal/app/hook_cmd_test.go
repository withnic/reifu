package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"

	"github.com/withnic/reifu/internal/model"
	"github.com/withnic/reifu/internal/verifycache"
)

func writeVerifyFile(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
}

// skipMedium skips a Medium test (spec 043 §2.12): one that starts a child
// process (Git, a shell, a built binary).
func skipMedium(t *testing.T) {
	t.Helper()
	if testing.Short() {
		t.Skip("medium: starts processes")
	}
}

func makeOutsideRedirect(t *testing.T, targetDir, targetFile, linkPath string) {
	t.Helper()
	err := os.Symlink(targetFile, linkPath)
	if err == nil {
		return
	}
	if runtime.GOOS != "windows" || !errors.Is(err, syscall.Errno(1314)) {
		t.Fatal(err)
	}
	skipMedium(t) // a junction starts cmd.exe
	cmd := exec.Command("cmd.exe", "/d", "/c", "mklink", "/J", linkPath, targetDir)
	if out, jerr := cmd.CombinedOutput(); jerr != nil {
		t.Fatalf("create junction: %v (%s)", jerr, out)
	}
}

func writeHookConfig(t *testing.T, root string, verifySteps [][]string) {
	t.Helper()
	raw, err := json.Marshal(model.ReifuConfig{
		Version: 1,
		Project: model.ProjectMeta{Preset: "kotlin-android"},
		Workflow: model.WorkflowModel{
			VerifySteps: verifySteps,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	writeVerifyFile(t, filepath.Join(root, ".reifu.jsonc"), string(raw)+"\n", 0644)
}

func TestResolveVerifyCommand(t *testing.T) {
	t.Run("unix keeps relative path even when bat exists", func(t *testing.T) {
		root := t.TempDir()
		writeVerifyFile(t, filepath.Join(root, "gradlew"), "#!/bin/sh\n", 0755)
		writeVerifyFile(t, filepath.Join(root, "gradlew.bat"), "@echo off\r\n", 0644)

		got, err := resolveVerifyCommand(root, "./gradlew", "linux")
		if err != nil {
			t.Fatalf("resolveVerifyCommand error: %v", err)
		}
		want := filepath.Join(root, "gradlew")
		if !sameResolvedPath(t, got, want) {
			t.Fatalf("got %q, want %q", got, want)
		}
	})

	t.Run("windows resolves bat cmd exe in priority order", func(t *testing.T) {
		root := t.TempDir()
		writeVerifyFile(t, filepath.Join(root, "gradlew"), "#!/bin/sh\n", 0755)
		writeVerifyFile(t, filepath.Join(root, "gradlew.exe"), "exe", 0755)
		got, err := resolveVerifyCommand(root, "./gradlew", "windows")
		if err != nil {
			t.Fatal(err)
		}
		if !sameResolvedPath(t, got, filepath.Join(root, "gradlew.exe")) {
			t.Fatalf("expected .exe, got %q", got)
		}

		writeVerifyFile(t, filepath.Join(root, "gradlew.cmd"), "@echo off\r\n", 0644)
		got, err = resolveVerifyCommand(root, "./gradlew", "windows")
		if err != nil {
			t.Fatal(err)
		}
		if !sameResolvedPath(t, got, filepath.Join(root, "gradlew.cmd")) {
			t.Fatalf("expected .cmd over .exe, got %q", got)
		}

		writeVerifyFile(t, filepath.Join(root, "gradlew.bat"), "@echo off\r\n", 0644)
		got, err = resolveVerifyCommand(root, `.\gradlew`, "windows")
		if err != nil {
			t.Fatal(err)
		}
		if !sameResolvedPath(t, got, filepath.Join(root, "gradlew.bat")) {
			t.Fatalf("expected .bat over .cmd, got %q", got)
		}

		// Explicit extension skips suffix search.
		got, err = resolveVerifyCommand(root, "./gradlew.cmd", "windows")
		if err != nil {
			t.Fatal(err)
		}
		if !sameResolvedPath(t, got, filepath.Join(root, "gradlew.cmd")) {
			t.Fatalf("expected explicit .cmd, got %q", got)
		}
	})

	t.Run("windows ignores directory with candidate extension and falls back when absent", func(t *testing.T) {
		root := t.TempDir()
		if err := os.MkdirAll(filepath.Join(root, "gradlew.bat"), 0755); err != nil {
			t.Fatal(err)
		}
		got, err := resolveVerifyCommand(root, "./gradlew", "windows")
		if err != nil {
			t.Fatal(err)
		}
		if !sameResolvedPath(t, got, filepath.Join(root, "gradlew")) {
			t.Fatalf("expected fallback to gradlew when .bat is a dir, got %q", got)
		}
	})

	t.Run("rejects path escape, absolute, and drive-relative paths", func(t *testing.T) {
		root := t.TempDir()
		for _, goos := range []string{"linux", "windows"} {
			for _, bad := range []string{
				"../gradlew",
				`..\gradlew`,
				"/usr/bin/gradlew",
				`C:\gradlew.bat`,
				"C:gradlew",
			} {
				if _, err := resolveVerifyCommand(root, bad, goos); err == nil {
					t.Errorf("goos=%s accepted unsafe command path %q", goos, bad)
				}
			}
		}
	})

	t.Run("rejects symlink outside root without falling back", func(t *testing.T) {
		outside := t.TempDir()
		outsideBat := filepath.Join(outside, "evil.bat")
		writeVerifyFile(t, outsideBat, "@echo off\r\n", 0644)

		root := t.TempDir()
		writeVerifyFile(t, filepath.Join(root, "gradlew.cmd"), "@echo off\r\n", 0644)
		writeVerifyFile(t, filepath.Join(root, "gradlew"), "#!/bin/sh\n", 0755)
		makeOutsideRedirect(t, outside, outsideBat, filepath.Join(root, "gradlew.bat"))

		if _, err := resolveVerifyCommand(root, "./gradlew", "windows"); err == nil {
			t.Fatal("expected fail-closed error when ./gradlew.bat escapes root, even with valid ./gradlew.cmd")
		}

		// Also verify direct target escape on unix/windows.
		root2 := t.TempDir()
		makeOutsideRedirect(t, outside, outsideBat, filepath.Join(root2, "gradlew"))
		if _, err := resolveVerifyCommand(root2, "./gradlew", "linux"); err == nil {
			t.Fatal("expected error when ./gradlew escapes root")
		}
	})
}

func TestHookVerifyRelativeWrapperExecution(t *testing.T) {
	skipMedium(t)
	t.Run("executes project wrapper from another working directory", func(t *testing.T) {
		root := t.TempDir()
		otherDir := t.TempDir()

		if runtime.GOOS == "windows" {
			writeVerifyFile(t, filepath.Join(root, "gradlew.bat"), "@echo off\r\necho wrapper:%~1\r\n", 0644)
		} else {
			writeVerifyFile(t, filepath.Join(root, "gradlew"), "#!/bin/sh\necho \"wrapper:$1\"\n", 0755)
		}
		writeHookConfig(t, root, [][]string{{"./gradlew", "testDebugUnitTest"}})

		var stdout, stderr bytes.Buffer
		cli := CLI{Stdout: &stdout, Stderr: &stderr, WorkDir: otherDir, HomeDir: otherDir}
		code := cli.Run([]string{"hook", "verify", root})
		if code != model.ExitOK {
			t.Fatalf("hook verify exited %d, want 0; stderr=%s", code, stderr.String())
		}
		if stdout.Len() != 0 {
			t.Fatalf("hook verify polluted stdout: %q", stdout.String())
		}
		if !strings.Contains(stderr.String(), "wrapper:testDebugUnitTest") {
			t.Fatalf("expected wrapper output on stderr, got %q", stderr.String())
		}
	})

	t.Run("returns ExitDrift when wrapper fails", func(t *testing.T) {
		root := t.TempDir()
		if runtime.GOOS == "windows" {
			writeVerifyFile(t, filepath.Join(root, "gradlew.bat"), "@echo off\r\necho fail-msg\r\nexit /b 1\r\n", 0644)
		} else {
			writeVerifyFile(t, filepath.Join(root, "gradlew"), "#!/bin/sh\necho fail-msg\nexit 1\n", 0755)
		}
		writeHookConfig(t, root, [][]string{{"./gradlew", "lintDebug"}})

		var stdout, stderr bytes.Buffer
		cli := CLI{Stdout: &stdout, Stderr: &stderr, WorkDir: root, HomeDir: root}
		code := cli.Run([]string{"hook", "verify"})
		if code != model.ExitDrift {
			t.Fatalf("hook verify exited %d, want %d; stderr=%s", code, model.ExitDrift, stderr.String())
		}
		if stdout.Len() != 0 {
			t.Fatalf("stdout polluted: %q", stdout.String())
		}
		if !strings.Contains(stderr.String(), "fail-msg") {
			t.Fatalf("expected wrapper failure output on stderr, got %q", stderr.String())
		}
	})

	t.Run("returns ExitGeneral for unsafe paths and symlink escape", func(t *testing.T) {
		cases := []struct {
			name string
			step []string
		}{
			{name: "parent traversal", step: []string{"../gradlew"}},
			{name: "drive relative", step: []string{"C:gradlew"}},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				root := t.TempDir()
				writeHookConfig(t, root, [][]string{tc.step})
				var stdout, stderr bytes.Buffer
				cli := CLI{Stdout: &stdout, Stderr: &stderr, WorkDir: root, HomeDir: root}
				if code := cli.Run([]string{"hook", "verify"}); code != model.ExitGeneral {
					t.Fatalf("got exit %d, want %d; stderr=%s", code, model.ExitGeneral, stderr.String())
				}
			})
		}

		t.Run("bat symlink escape fails closed with ExitGeneral", func(t *testing.T) {
			outside := t.TempDir()
			outsideBat := filepath.Join(outside, "evil.bat")
			writeVerifyFile(t, outsideBat, "@echo off\r\n", 0644)

			root := t.TempDir()
			writeVerifyFile(t, filepath.Join(root, "gradlew.cmd"), "@echo off\r\n", 0644)
			makeOutsideRedirect(t, outside, outsideBat, filepath.Join(root, "gradlew.bat"))
			writeHookConfig(t, root, [][]string{{"./gradlew", "testDebugUnitTest"}})

			var stdout, stderr bytes.Buffer
			cli := CLI{Stdout: &stdout, Stderr: &stderr, WorkDir: root, HomeDir: root}
			want := model.ExitGeneral
			if runtime.GOOS != "windows" {
				// On Unix, ./gradlew does not look up .bat; test ./gradlew escaping directly.
				rootUnix := t.TempDir()
				makeOutsideRedirect(t, outside, outsideBat, filepath.Join(rootUnix, "gradlew"))
				writeHookConfig(t, rootUnix, [][]string{{"./gradlew", "testDebugUnitTest"}})
				cli.WorkDir = rootUnix
			}
			if code := cli.Run([]string{"hook", "verify"}); code != want {
				t.Fatalf("got exit %d, want %d; stderr=%s", code, want, stderr.String())
			}
		})

		if runtime.GOOS == "windows" {
			t.Run("unsafe batch token returns ExitGeneral", func(t *testing.T) {
				root := t.TempDir()
				writeVerifyFile(t, filepath.Join(root, "gradlew.bat"), "@echo off\r\n", 0644)
				writeHookConfig(t, root, [][]string{{"./gradlew", "test&calc"}})

				var stdout, stderr bytes.Buffer
				cli := CLI{Stdout: &stdout, Stderr: &stderr, WorkDir: root, HomeDir: root}
				if code := cli.Run([]string{"hook", "verify"}); code != model.ExitGeneral {
					t.Fatalf("got exit %d, want %d; stderr=%s", code, model.ExitGeneral, stderr.String())
				}
			})
		}
	})
}

func sameResolvedPath(t *testing.T, a, b string) bool {
	t.Helper()
	ar, err := filepath.EvalSymlinks(a)
	if err != nil {
		ar = filepath.Clean(a)
	}
	br, err := filepath.EvalSymlinks(b)
	if err != nil {
		br = filepath.Clean(b)
	}
	return strings.EqualFold(ar, br)
}

// The tests in this file cover spec 038 T6–T11: `reifu hook verify` skips a
// state that already passed. The verify step is a script that appends a line
// to .reifu/count (outside the fingerprint), so the number of lines is the
// number of verifications.

const (
	skipCountPath = ".reifu/count"
	skipFailEnv   = "REIFU_TEST_VERIFY_FAIL"
)

type skipProject struct {
	t    *testing.T
	root string
	cli  CLI
	ver  string
}

// newSkipProject creates a project with the counting step. With git it is a
// committed repository whose tracked.txt says "orig".
func newSkipProject(t *testing.T, git bool, config func(*model.ReifuConfig)) *skipProject {
	t.Helper()
	skipMedium(t)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv(verifyForceEnv, "")
	t.Setenv(model.TestSizeEnv, "")
	t.Setenv(skipFailEnv, "")
	root := t.TempDir()
	if runtime.GOOS == "windows" {
		writeVerifyFile(t, filepath.Join(root, "count.bat"), "@echo off\r\n"+
			"if not exist .reifu mkdir .reifu\r\n"+
			"echo x>> .reifu\\count\r\n"+
			"if exist rewrite echo rewritten> tracked.txt\r\n"+
			"if defined "+skipFailEnv+" exit /b 1\r\n", 0644)
	} else {
		writeVerifyFile(t, filepath.Join(root, "count"), "#!/bin/sh\n"+
			"mkdir -p .reifu\n"+
			"echo x >> .reifu/count\n"+
			"if [ -e rewrite ]; then echo rewritten > tracked.txt; fi\n"+
			"if [ -n \"$"+skipFailEnv+"\" ]; then exit 1; fi\n", 0755)
	}
	cfg := model.ReifuConfig{
		Version:  1,
		Project:  model.ProjectMeta{Preset: "kotlin-android"},
		Workflow: model.WorkflowModel{VerifySteps: [][]string{{"./count"}}},
	}
	if config != nil {
		config(&cfg)
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	writeVerifyFile(t, filepath.Join(root, ".reifu.jsonc"), string(raw)+"\n", 0644)
	writeVerifyFile(t, filepath.Join(root, "tracked.txt"), "orig\n", 0644)
	exe := filepath.Join(t.TempDir(), "reifu-test-binary")
	writeVerifyFile(t, exe, "binary v1\n", 0644)
	p := &skipProject{t: t, root: root, ver: "v1"}
	p.cli = CLI{WorkDir: root, HomeDir: t.TempDir(), verify: &verifyOptions{
		version:    func() string { return p.ver },
		executable: func() (string, error) { return exe, nil },
	}}
	if git {
		p.git("init", "-q")
		p.git("config", "user.name", "Reifu Test")
		p.git("config", "user.email", "reifu@example.invalid")
		p.git("config", "core.autocrlf", "false")
		p.git("add", ".")
		p.git("commit", "-qm", "initial")
	}
	return p
}

func (p *skipProject) git(args ...string) {
	p.t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = p.root
	if out, err := cmd.CombinedOutput(); err != nil {
		p.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func (p *skipProject) write(name, content string) {
	p.t.Helper()
	writeVerifyFile(p.t, filepath.Join(p.root, filepath.FromSlash(name)), content, 0644)
}

// run runs `reifu hook verify` and returns the exit code and stderr. stdout
// must always stay empty.
func (p *skipProject) run(stdin io.Reader, args ...string) (model.ExitCode, string) {
	p.t.Helper()
	var stdout, stderr bytes.Buffer
	cli := p.cli
	cli.Stdin, cli.Stdout, cli.Stderr = stdin, &stdout, &stderr
	code := cli.Run(append([]string{"hook", "verify"}, args...))
	if stdout.Len() != 0 {
		p.t.Fatalf("hook verify wrote stdout: %q", stdout.String())
	}
	return code, stderr.String()
}

// expect runs hook verify and checks the exit code, whether the step ran and
// whether the skip line was printed.
func (p *skipProject) expect(wantCode model.ExitCode, wantVerified bool, args ...string) string {
	p.t.Helper()
	before := p.count()
	code, stderr := p.run(nil, args...)
	if code != wantCode {
		p.t.Fatalf("hook verify %v exited %d, want %d; stderr=%s", args, code, wantCode, stderr)
	}
	verified := p.count() > before
	if verified != wantVerified {
		p.t.Fatalf("hook verify %v verified=%t, want %t; stderr=%s", args, verified, wantVerified, stderr)
	}
	skipped := strings.Contains(stderr, verifySkippedLine)
	if skipped == wantVerified {
		p.t.Fatalf("hook verify %v skip line=%t; stderr=%s", args, skipped, stderr)
	}
	if skipped && stderr != verifySkippedLine+"\n" {
		p.t.Fatalf("a skip printed more than one line: %q", stderr)
	}
	return stderr
}

func (p *skipProject) count() int {
	p.t.Helper()
	data, err := os.ReadFile(filepath.Join(p.root, filepath.FromSlash(skipCountPath)))
	if os.IsNotExist(err) {
		return 0
	}
	if err != nil {
		p.t.Fatal(err)
	}
	return strings.Count(string(data), "x")
}

func (p *skipProject) saved() bool {
	p.t.Helper()
	_, err := os.Lstat(filepath.Join(p.root, filepath.FromSlash(verifycache.StatePath)))
	if err != nil && !os.IsNotExist(err) {
		p.t.Fatal(err)
	}
	return err == nil
}

func (p *skipProject) requireSaved(want bool) {
	p.t.Helper()
	if got := p.saved(); got != want {
		p.t.Fatalf("verify state saved=%t, want %t", got, want)
	}
}

func TestHookVerifySkipsUnchanged(t *testing.T) {
	p := newSkipProject(t, true, nil)
	p.expect(model.ExitOK, true)
	p.requireSaved(true)
	p.expect(model.ExitOK, false)

	p.write("tracked.txt", "changed\n")
	p.expect(model.ExitOK, true)
	p.expect(model.ExitOK, false)

	p.write("new.txt", "untracked\n")
	p.expect(model.ExitOK, true)
	p.expect(model.ExitOK, false)
	p.write("new.txt", "untracked, edited\n")
	p.expect(model.ExitOK, true)
	p.expect(model.ExitOK, false)
}

func TestHookVerifyFailureNotSaved(t *testing.T) {
	p := newSkipProject(t, true, nil)
	t.Setenv(skipFailEnv, "1")
	p.expect(model.ExitDrift, true)
	p.requireSaved(false)
	p.expect(model.ExitDrift, true)

	t.Setenv(skipFailEnv, "")
	p.expect(model.ExitOK, true)
	p.requireSaved(true)
	// A forced verification of the same state that fails removes the state.
	t.Setenv(skipFailEnv, "1")
	p.expect(model.ExitDrift, true, "--force")
	p.requireSaved(false)
	p.expect(model.ExitDrift, true)
	t.Setenv(skipFailEnv, "")
	p.expect(model.ExitOK, true)
	p.requireSaved(true)

	// A secret scan error fails before the step and saves nothing.
	p.write("secret.txt", "gh"+"p_"+strings.Repeat("a", 32)+"3f9a\n")
	code, stderr := p.run(nil)
	if code != model.ExitDrift || !strings.Contains(stderr, model.RuleAPIKey) {
		t.Fatalf("secret scan: exit %d, stderr=%s", code, stderr)
	}
	p.requireSaved(false)
	if p.count() != 6 {
		t.Fatalf("the step ran despite the secret: count=%d", p.count())
	}
}

func TestHookVerifyRerunsWhenKeyChanges(t *testing.T) {
	for _, ignored := range []bool{false, true} {
		name := map[bool]string{false: "tracked config", true: "ignored config"}[ignored]
		t.Run(name, func(t *testing.T) {
			p := newSkipProject(t, false, nil)
			if ignored {
				p.write(".gitignore", ".reifu.jsonc\n")
			}
			p.git("init", "-q")
			p.git("config", "user.name", "Reifu Test")
			p.git("config", "user.email", "reifu@example.invalid")
			p.git("config", "core.autocrlf", "false")
			p.git("add", ".")
			p.git("commit", "-qm", "initial")
			p.expect(model.ExitOK, true)
			p.expect(model.ExitOK, false)
			config, err := os.ReadFile(filepath.Join(p.root, ".reifu.jsonc"))
			if err != nil {
				t.Fatal(err)
			}
			p.write(".reifu.jsonc", "// comment\n"+string(config))
			p.expect(model.ExitOK, true)
			p.expect(model.ExitOK, false)
		})
	}

	p := newSkipProject(t, true, nil)
	p.expect(model.ExitOK, true)
	p.ver = "v2"
	p.expect(model.ExitOK, true)
	p.expect(model.ExitOK, false)

	state := filepath.Join(p.root, filepath.FromSlash(verifycache.StatePath))
	for _, corrupt := range []string{
		"not json\n",
		`{"version":1,"fingerprint":"` + strings.Repeat("a", 63) + `"}` + "\n",
	} {
		if err := os.WriteFile(state, []byte(corrupt), 0644); err != nil {
			t.Fatal(err)
		}
		p.expect(model.ExitOK, true)
		p.expect(model.ExitOK, false)
	}
}

func TestHookVerifyForce(t *testing.T) {
	p := newSkipProject(t, true, nil)
	p.expect(model.ExitOK, true)
	p.expect(model.ExitOK, true, "--force")
	p.requireSaved(true)
	p.expect(model.ExitOK, false)

	t.Setenv(verifyForceEnv, "1")
	p.expect(model.ExitOK, true)
	p.requireSaved(true)
	t.Setenv(verifyForceEnv, "")
	p.expect(model.ExitOK, false)

	// --force comes before [dir].
	p.cli.WorkDir = t.TempDir()
	p.expect(model.ExitOK, true, "--force", p.root)

	var stdout, stderr bytes.Buffer
	if code := (CLI{Stdout: &stdout, Stderr: &stderr}).Run([]string{"hook", "--help"}); code != model.ExitOK ||
		!strings.Contains(stdout.String(), "Usage: reifu hook <verify> [--force] [--size <small|medium|large|full>] [dir]") {
		t.Fatalf("hook --help: exit %d, stdout=%q", code, stdout.String())
	}
}

func TestHookVerifyNonGitAndSelfModifying(t *testing.T) {
	t.Run("not a Git repository", func(t *testing.T) {
		p := newSkipProject(t, false, nil)
		p.expect(model.ExitOK, true)
		p.expect(model.ExitOK, true)
		p.requireSaved(false)
	})
	t.Run("step rewrites a tracked file", func(t *testing.T) {
		p := newSkipProject(t, true, nil)
		p.write("rewrite", "on\n")
		p.expect(model.ExitOK, true)
		p.requireSaved(false)
		// The rewritten state passes unchanged, so it is saved now.
		p.expect(model.ExitOK, true)
		p.requireSaved(true)
		p.expect(model.ExitOK, false)
	})
}

func TestHookVerifyExistingSkipsFirst(t *testing.T) {
	calls := 0
	fakeGit := func(context.Context, string, []string, io.Writer) error {
		calls++
		return errors.New("fake git")
	}
	setup := func(t *testing.T, config func(*model.ReifuConfig)) *skipProject {
		p := newSkipProject(t, true, config)
		p.cli.verify.fingerprint.Git = fakeGit
		calls = 0
		return p
	}
	quiet := func(p *skipProject, stdin io.Reader) {
		p.t.Helper()
		code, stderr := p.run(stdin)
		if code != model.ExitOK || stderr != "" || calls != 0 || p.count() != 0 || p.saved() {
			p.t.Fatalf("exit %d, stderr=%q, git calls=%d, count=%d, saved=%t", code, stderr, calls, p.count(), p.saved())
		}
	}

	t.Run("stop_hook_active", func(t *testing.T) {
		quiet(setup(t, nil), strings.NewReader(`{"stop_hook_active":true}`))
	})
	t.Run("BLOCKED_REPORT.md", func(t *testing.T) {
		p := setup(t, nil)
		p.write("BLOCKED_REPORT.md", "blocked\n")
		quiet(p, nil)
	})
	t.Run("missing require_files", func(t *testing.T) {
		quiet(setup(t, func(cfg *model.ReifuConfig) {
			cfg.Workflow.RequireFiles = []string{"missing.txt"}
		}), nil)
	})
	t.Run("control", func(t *testing.T) {
		p := setup(t, nil)
		p.expect(model.ExitOK, true)
		if calls == 0 {
			t.Fatal("the fingerprint did not start Git")
		}
		// A fingerprint that cannot be taken saves nothing.
		p.requireSaved(false)
	})
	t.Run("no .reifu.jsonc", func(t *testing.T) {
		p := newSkipProject(t, true, nil)
		p.git("rm", "-q", ".reifu.jsonc")
		p.git("commit", "-qm", "drop config")
		for range 2 {
			code, stderr := p.run(nil)
			if code != model.ExitOK || p.saved() {
				t.Fatalf("exit %d, saved=%t, stderr=%s", code, p.saved(), stderr)
			}
		}
	})
}

// The tests below cover spec 043 T4-T5: hook verify runs the resolved
// workflow.test_sizes commands after verify_steps.

const sizeOrderPath = ".reifu/order"

type sizeProject struct {
	t    *testing.T
	root string
}

// newSizeProject writes ./step, which appends its argument to .reifu/order,
// and a configuration whose steps call it.
func newSizeProject(t *testing.T, config func(*model.ReifuConfig)) *sizeProject {
	t.Helper()
	skipMedium(t)
	t.Setenv(model.TestSizeEnv, "")
	t.Setenv(verifyForceEnv, "")
	t.Setenv("UV_NO_SYNC", "")
	root := t.TempDir()
	if runtime.GOOS == "windows" {
		writeVerifyFile(t, filepath.Join(root, "step.bat"), "@echo off\r\n"+
			"if not exist .reifu mkdir .reifu\r\n"+
			"echo %~1>> .reifu\\order\r\n", 0644)
	} else {
		writeVerifyFile(t, filepath.Join(root, "step"), "#!/bin/sh\n"+
			"mkdir -p .reifu\n"+
			"echo \"$1\" >> .reifu/order\n", 0755)
	}
	cfg := model.ReifuConfig{
		Version: 1,
		Project: model.ProjectMeta{Preset: "kotlin-android"},
		Workflow: model.WorkflowModel{
			VerifySteps: [][]string{{"./step", "verify"}},
			TestSizes: model.TestSizes{
				"small":  {{"./step", "small"}},
				"medium": {{"./step", "medium"}},
			},
		},
	}
	if config != nil {
		config(&cfg)
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	writeVerifyFile(t, filepath.Join(root, ".reifu.jsonc"), string(raw)+"\n", 0644)
	return &sizeProject{t: t, root: root}
}

// run runs hook verify and returns the exit code, stderr and the steps that
// ran (the order file is removed first). stdout must stay empty.
func (p *sizeProject) run(args ...string) (model.ExitCode, string, string) {
	p.t.Helper()
	order := filepath.Join(p.root, filepath.FromSlash(sizeOrderPath))
	if err := os.Remove(order); err != nil && !os.IsNotExist(err) {
		p.t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	cli := CLI{Stdout: &stdout, Stderr: &stderr, WorkDir: p.root, HomeDir: p.root, verify: &verifyOptions{
		fingerprint: verifycache.Options{Git: func(context.Context, string, []string, io.Writer) error {
			return errors.New("no fingerprint in this test")
		}},
	}}
	code := cli.Run(append([]string{"hook", "verify"}, args...))
	if stdout.Len() != 0 {
		p.t.Fatalf("hook verify wrote stdout: %q", stdout.String())
	}
	data, err := os.ReadFile(order)
	if err != nil && !os.IsNotExist(err) {
		p.t.Fatal(err)
	}
	return code, stderr.String(), strings.Join(strings.Fields(string(data)), ",")
}

func (p *sizeProject) expect(wantCode model.ExitCode, wantSteps string, args ...string) string {
	p.t.Helper()
	code, stderr, steps := p.run(args...)
	if code != wantCode || steps != wantSteps {
		p.t.Fatalf("hook verify %v: exit %d steps %q, want %d %q; stderr=%s", args, code, steps, wantCode, wantSteps, stderr)
	}
	return stderr
}

func TestHookVerifyTestSizes(t *testing.T) {
	sizeLine := "reifu hook verify: test size small (run with --size full for the full tests)"
	t.Run("full by default", func(t *testing.T) {
		p := newSizeProject(t, nil)
		if stderr := p.expect(model.ExitOK, "verify,medium"); strings.Contains(stderr, "test size") || strings.Contains(stderr, "warning") {
			t.Fatalf("stderr=%q", stderr)
		}
		p.expect(model.ExitOK, "verify,medium", "--size", "full")
		p.expect(model.ExitOK, "verify,medium", "--size", "medium")
	})
	t.Run("REIFU_TEST_SIZE small", func(t *testing.T) {
		p := newSizeProject(t, nil)
		t.Setenv(model.TestSizeEnv, "small")
		stderr := p.expect(model.ExitOK, "verify,small")
		if strings.Count(stderr, sizeLine) != 1 {
			t.Fatalf("size line missing: %q", stderr)
		}
		// --size wins over the environment.
		if stderr := p.expect(model.ExitOK, "verify,medium", "--size", "full"); strings.Contains(stderr, "test size") {
			t.Fatalf("size line for full: %q", stderr)
		}
		t.Setenv(model.TestSizeEnv, "medium")
		p.expect(model.ExitOK, "verify,small", "--size", "small")
		p.expect(model.ExitOK, "verify,medium")
	})
	t.Run("invalid REIFU_TEST_SIZE falls back to full", func(t *testing.T) {
		p := newSizeProject(t, nil)
		for _, value := range []string{"large", " small", " ", "Secret-Value-42"} {
			t.Setenv(model.TestSizeEnv, value)
			stderr := p.expect(model.ExitOK, "verify,medium")
			// The warning is the only output and never shows the value.
			if stderr != invalidTestSizeEnvLine+"\n" || strings.Contains(stderr, "Secret") {
				t.Fatalf("%q: stderr=%q", value, stderr)
			}
		}
		t.Setenv(model.TestSizeEnv, "")
		if stderr := p.expect(model.ExitOK, "verify,medium"); strings.Contains(stderr, "warning") {
			t.Fatalf("empty value warned: %q", stderr)
		}
	})
	t.Run("invalid --size", func(t *testing.T) {
		p := newSizeProject(t, nil)
		for _, value := range []string{"huge", "", "Small"} {
			stderr := p.expect(model.ExitGeneral, "", "--size", value)
			if !strings.Contains(stderr, "--size") {
				t.Fatalf("%q: stderr=%q", value, stderr)
			}
		}
	})
	t.Run("large", func(t *testing.T) {
		p := newSizeProject(t, nil)
		if stderr := p.expect(model.ExitGeneral, "", "--size", "large"); !strings.Contains(stderr, "workflow.test_sizes.large is not set") {
			t.Fatalf("stderr=%q", stderr)
		}
		// The environment never asks for large.
		p = newSizeProject(t, func(cfg *model.ReifuConfig) {
			cfg.Workflow.TestSizes["large"] = [][]string{{"./step", "large"}}
		})
		p.expect(model.ExitOK, "verify,large", "--size", "large")
		t.Setenv(model.TestSizeEnv, "large")
		p.expect(model.ExitOK, "verify,medium")
	})
	t.Run("a load error wins over the size", func(t *testing.T) {
		p := newSizeProject(t, nil)
		writeVerifyFile(t, filepath.Join(p.root, ".reifu.jsonc"), `{"version": 1, "workflow": {"test_sizes": {"small": "go test"}}}`+"\n", 0644)
		stderr := p.expect(model.ExitGeneral, "", "--size", "large")
		if strings.Contains(stderr, "is not set") || !strings.Contains(stderr, "parse .reifu.jsonc") {
			t.Fatalf("stderr=%q", stderr)
		}
		writeVerifyFile(t, filepath.Join(p.root, ".reifu.jsonc"), "{broken\n", 0644)
		stderr = p.expect(model.ExitGeneral, "", "--size", "large")
		if strings.Contains(stderr, "is not set") || !strings.Contains(stderr, "parse .reifu.jsonc") {
			t.Fatalf("stderr=%q", stderr)
		}
	})
	t.Run("no test sizes", func(t *testing.T) {
		for _, sizes := range []model.TestSizes{nil, {}} {
			p := newSizeProject(t, func(cfg *model.ReifuConfig) { cfg.Workflow.TestSizes = sizes })
			t.Setenv(model.TestSizeEnv, "small")
			if stderr := p.expect(model.ExitOK, "verify"); strings.Contains(stderr, "test size") {
				t.Fatalf("size line without sizes: %q", stderr)
			}
			p.expect(model.ExitOK, "verify", "--size", "medium")
		}
	})
	t.Run("undefined npm scripts are skipped", func(t *testing.T) {
		p := newSizeProject(t, func(cfg *model.ReifuConfig) {
			cfg.Workflow.TestSizes["small"] = [][]string{{"npm", "run", "test:small"}, {"./step", "small"}}
		})
		writeVerifyFile(t, filepath.Join(p.root, "package.json"), `{"scripts": {"build": "tsc"}}`+"\n", 0644)
		p.expect(model.ExitOK, "verify,small", "--size", "small")
	})
	t.Run("UV_NO_SYNC checks only the resolved size", func(t *testing.T) {
		p := newSizeProject(t, func(cfg *model.ReifuConfig) {
			cfg.Project.Preset = "python-uv"
			cfg.Workflow.TestSizes["medium"] = [][]string{{"uv", "run", "--locked", "pytest"}}
		})
		t.Setenv("UV_NO_SYNC", "1")
		p.expect(model.ExitOK, "verify,small", "--size", "small")
		if stderr := p.expect(model.ExitDrift, ""); !strings.Contains(stderr, "UV_NO_SYNC is set") {
			t.Fatalf("stderr=%q", stderr)
		}
	})
}

func TestHookVerifySkipPerTestSize(t *testing.T) {
	p := newSkipProject(t, true, func(cfg *model.ReifuConfig) {
		cfg.Workflow.TestSizes = model.TestSizes{"small": {{"./count"}}, "medium": {{"./count"}}}
	})
	t.Setenv(model.TestSizeEnv, "small")
	p.expect(model.ExitOK, true)
	p.requireSaved(true)
	p.expect(model.ExitOK, false)
	// A small pass does not skip the full verification of the same state.
	t.Setenv(model.TestSizeEnv, "")
	p.expect(model.ExitOK, true)
	p.expect(model.ExitOK, false)
	p.expect(model.ExitOK, false, "--size", "full")
	p.expect(model.ExitOK, true, "--size", "small")
	p.expect(model.ExitOK, false, "--size", "small")
}

// TestSkipNodeScriptWithPrefix checks T6 of spec 051: a step with --prefix is
// never skipped, so a missing frontend script fails instead of passing silently.
func TestSkipNodeScriptWithPrefix(t *testing.T) {
	t.Parallel()
	build := []string{"npm", "--prefix", "frontend", "run", "build"}
	test := []string{"npm", "--prefix", "frontend", "test"}
	for _, tc := range []struct {
		name    string
		step    []string
		scripts map[string]string
		want    bool
	}{
		{"no root package.json", build, nil, false},
		{"root without scripts", build, map[string]string{}, false},
		{"root without the script", build, map[string]string{"lint": "eslint ."}, false},
		{"root with the script", build, map[string]string{"build": "vite build"}, false},
		{"test without the root script", test, map[string]string{}, false},
		{"test with the npm placeholder", test, map[string]string{"test": "echo \"Error: no test specified\" && exit 1"}, false},
		{"undefined script without --prefix", []string{"npm", "run", "build"}, map[string]string{}, true},
		{"undefined test without --prefix", []string{"npm", "test"}, map[string]string{}, true},
		{"defined script without --prefix", []string{"npm", "run", "build"}, map[string]string{"build": "vite build"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := shouldSkipNodeScript(tc.step, tc.scripts); got != tc.want {
				t.Errorf("shouldSkipNodeScript(%q, %q) = %v, want %v", tc.step, tc.scripts, got, tc.want)
			}
		})
	}
}
