package runner

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/withnic/reifu/internal/model"
)

func TestSplitFinishCommand(t *testing.T) {
	command := "  \"path to tool\"\t" + `pre"one two"post "a\"b" "" C:\dir\tool $VAR %VAR% ~ *.md > | && 'plain'`
	want := []string{"path to tool", "preone twopost", `a"b`, "", `C:\dir\tool`, "$VAR", "%VAR%", "~", "*.md", ">", "|", "&&", "'plain'"}
	if got, err := splitFinishCommand(command); err != nil || !slices.Equal(got, want) {
		t.Fatalf("split got %q, %v, want %q", got, err, want)
	}
	for _, invalid := range []string{"", " \t ", `""`, `foo "bar`, "a\rb", "a\nb", "a\x00b"} {
		if got, err := splitFinishCommand(invalid); err == nil {
			t.Errorf("split accepted %q: %q", invalid, got)
		}
	}
	root := t.TempDir()
	for _, invalid := range []string{" \t ", `foo "bar`, "a\nb", "a\x00b"} {
		if _, err := ResolveOnFinish(root, invalid); model.ExitCodeOf(err) != 1 {
			t.Errorf("invalid command %q: %v", invalid, err)
		}
	}
}

func TestFinishTimeoutProcess(t *testing.T) {
	switch os.Getenv("REIFU_FINISH_TIMEOUT_PROCESS") {
	case "parent":
		cmd := exec.Command(os.Args[0], "-test.run=^TestFinishTimeoutProcess$")
		cmd.Env = append(os.Environ(), "REIFU_FINISH_TIMEOUT_PROCESS=child")
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Minute)
		os.Exit(0)
	case "child":
		put(t, ".", "finish-child-started", "started\n")
		time.Sleep(2 * time.Second)
		put(t, ".", "finish-child-survived", "alive\n")
		os.Exit(0)
	}
}

func TestFinishCommandWarnings(t *testing.T) {
	for _, tc := range []struct {
		name, warning string
	}{
		{"start failure", "warning: on-finish:"},
		{"timeout", "warning: on-finish: context deadline exceeded"},
		{"cancel", "warning: on-finish: context canceled"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opts, diagnostics := fixture(t, false)
			opts.Diagnostics = diagnostics
			opts.NoReview, opts.NoCommit = true, true
			exe, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			opts.OnFinish, err = ResolveOnFinish(opts.Root, fmt.Sprintf(`"%s" -test.run=^TestFinishTimeoutProcess$`, exe))
			if err != nil {
				t.Fatal(err)
			}
			opts.OnFinishTimeout = time.Second
			switch tc.name {
			case "start failure":
				// Simulate the command failing to start after successful validation.
				opts.OnFinish = func(ctx context.Context) *exec.Cmd {
					return exec.CommandContext(ctx, filepath.Join(opts.Root, filepath.Base(exe)))
				}
			case "cancel":
				opts.OnFinishTimeout = 10 * time.Second
			}
			t.Setenv("REIFU_FINISH_TIMEOUT_PROCESS", "parent")
			result, runErr := Run(context.Background(), opts)
			if runErr != nil || result.State.Summary().Status != model.PhaseCompleted {
				t.Fatalf("run failed: %v", runErr)
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if tc.name == "cancel" {
				timer := time.AfterFunc(time.Second, cancel)
				defer timer.Stop()
			}
			result.Finish(ctx, model.ExitCodeOf(runErr))
			result.Finish(ctx, model.ExitCodeOf(runErr))
			if lines := diagnostics.String(); !strings.Contains(lines, tc.warning) || strings.Count(lines, "warning: on-finish:") != 1 {
				t.Fatalf("expected one finish warning: %s", lines)
			}
			if tc.name != "start failure" {
				if _, err := os.Stat(filepath.Join(opts.Root, "finish-child-started")); err != nil {
					t.Fatalf("finish child never started: %v", err)
				}
				time.Sleep(2 * time.Second)
				if _, err := os.Stat(filepath.Join(opts.Root, "finish-child-survived")); !os.IsNotExist(err) {
					t.Fatalf("finish child survived cancellation: %v", err)
				}
			}
		})
	}
}
