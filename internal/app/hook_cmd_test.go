package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"

	"github.com/withnic/reifu/internal/model"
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

func makeOutsideRedirect(t *testing.T, targetDir, targetFile, linkPath string) {
	t.Helper()
	err := os.Symlink(targetFile, linkPath)
	if err == nil {
		return
	}
	if runtime.GOOS != "windows" || !errors.Is(err, syscall.Errno(1314)) {
		t.Fatal(err)
	}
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
