package app

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/withnic/reifu/internal/model"
)

func TestWatchRunSignals(t *testing.T) {
	signals := make(chan os.Signal)
	done := make(chan struct{})
	stopped := make(chan struct{})
	var finishing atomic.Bool
	var runCancels, finishCancels atomic.Int32
	go func() {
		defer close(stopped)
		watchRunSignals(signals, &finishing, func() { runCancels.Add(1) }, func() { finishCancels.Add(1) }, done)
	}()
	send := func() {
		t.Helper()
		select {
		case signals <- os.Interrupt:
		case <-time.After(5 * time.Second):
			t.Fatal("signal watcher stopped receiving")
		}
	}

	// The first interrupt cancels the run; repeats while the run is stopping
	// must not cancel the on-finish command before it starts.
	send()
	send()
	send()
	// Unbuffered sends are received, but the handling may still be in flight.
	send()
	if got := runCancels.Load(); got != 1 {
		t.Fatalf("run canceled %d times, want 1", got)
	}
	if got := finishCancels.Load(); got != 0 {
		t.Fatalf("on-finish canceled %d times before it started", got)
	}

	// While the on-finish command runs, an interrupt stops it.
	finishing.Store(true)
	send()
	send()
	if got := finishCancels.Load(); got < 1 {
		t.Fatal("interrupt while finishing did not cancel the on-finish command")
	}
	if got := runCancels.Load(); got != 1 {
		t.Fatalf("run canceled %d times, want 1", got)
	}

	close(done)
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("signal watcher did not stop")
	}
}

// T15 (spec 043 §2.6): the human --dry-run output shows each phase's test
// size and the gate commands by size, only when sizes are configured or declared.
func TestRunDryRunTestSize(t *testing.T) {
	t.Setenv(model.TestSizeEnv, "")
	t.Setenv("REIFU_NO_UPDATE_CHECK", "1")
	for _, tc := range []struct {
		name     string
		workflow string
		alpha    string // the test size line of 01_alpha
		want     []string
		absent   []string
	}{
		{
			name:     "sizes with a sized gate only",
			workflow: `"test_sizes": {"small": [["go", "test", "-short", "./..."]]}, "gate_test_sizes": {"medium": [["npm", "run", "test:e2e"]], "small": [["npm", "test"], ["npm", "run", "lint"]]}`,
			alpha:    "* **テスト**: small\n",
			want: []string{
				"Gate (small): npm test\nGate (small): npm run lint\nGate (medium): npm run test:e2e\n",
				"Test size: 01_alpha: small\nTest size: 02_beta: full (last phase)\n",
			},
			absent: []string{"Gate: "},
		},
		{
			name:     "gate steps and sizes",
			workflow: `"test_sizes": {"small": [["go", "test", "-short", "./..."]]}, "gate_steps": [["npm", "run", "build"]], "gate_test_sizes": {"medium": [["npm", "run", "test:e2e"]]}`,
			alpha:    "* **テスト**: medium\n",
			want:     []string{"Gate: npm run build\nGate (medium): npm run test:e2e\n", "Test size: 01_alpha: medium\nTest size: 02_beta: full (last phase)\n"},
		},
		{
			name:   "declared without configured sizes",
			alpha:  "* **テスト**: small\n",
			want:   []string{"Test size: 01_alpha: small\nTest size: 02_beta: full (last phase)\n"},
			absent: []string{"Gate"},
		},
		{
			name:   "neither configured nor declared",
			absent: []string{"Test size:", "Gate"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			write := func(rel, body string) {
				t.Helper()
				path := filepath.Join(root, filepath.FromSlash(rel))
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			write(".reifu.jsonc", `{"version": 1, "project": {"preset": "minimal"}, "runner": {"agent": "builder", "agents": {"builder": ["builder"]}}, "workflow": {`+tc.workflow+`}}`)
			write("prompts/phases/01_alpha.md", "01_alpha\n"+tc.alpha)
			write("prompts/phases/02_beta.md", "02_beta\n")
			var stdout, stderr bytes.Buffer
			cli := CLI{Stdout: &stdout, Stderr: &stderr, WorkDir: root, HomeDir: t.TempDir(), CacheDir: t.TempDir()}
			if code := cli.Run([]string{"run", "--dry-run", "--no-review", root}); code != model.ExitOK {
				t.Fatalf("exit %d\nstdout: %s\nstderr: %s", code, stdout.String(), stderr.String())
			}
			out := strings.ReplaceAll(stdout.String(), "\r\n", "\n")
			for _, want := range tc.want {
				if !strings.Contains(out, want) {
					t.Errorf("stdout lacks %q:\n%s", want, out)
				}
			}
			for _, absent := range tc.absent {
				if strings.Contains(out, absent) {
					t.Errorf("stdout has %q:\n%s", absent, out)
				}
			}
		})
	}
}

// TestFormatRunMetrics checks T1 of spec 049: TokenUsage aggregation and the
// one-line run metrics summary.
func TestFormatRunMetrics(t *testing.T) {
	t.Parallel()

	if got := formatRunMetrics(nil); got != "" {
		t.Fatalf("empty phases = %q, want empty", got)
	}
	if got := formatRunMetrics([]model.PhaseRunRecord{{Name: "01_a"}}); got != "" {
		t.Fatalf("zero calls = %q, want empty", got)
	}

	got := formatRunMetrics([]model.PhaseRunRecord{
		{Name: "01_a", AgentCalls: 2, PromptBytes: 512, ReviewAttempts: 1},
		{Name: "02_b", AgentCalls: 1, PromptBytes: 256, GateAttempts: 2},
	})
	want := "Metrics: 3 agent calls, 768 B prompts (retries: review 1, gate 2)"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}

	got = formatRunMetrics([]model.PhaseRunRecord{
		{
			Name:        "01_a",
			AgentCalls:  2,
			PromptBytes: 10 << 10,
			Usage:       &model.TokenUsage{InputTokens: 1000, OutputTokens: 250, CacheReadInputTokens: 4000},
		},
		{
			Name:        "02_b",
			AgentCalls:  1,
			PromptBytes: 2 << 10,
			Usage:       &model.TokenUsage{InputTokens: 200, OutputTokens: 50, CacheCreationInputTokens: 300},
		},
	})
	want = "Metrics: 3 agent calls, 12.0 KiB prompts, tokens in 1200 / out 300 / cache_read 4000 / cache_write 300 (retries: review 0, gate 0)"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestRunDefaultNoReviewAndFlags(t *testing.T) {
	t.Setenv("REIFU_NO_UPDATE_CHECK", "1")
	setup := func(t *testing.T, runnerJSON string) string {
		t.Helper()
		root := t.TempDir()
		write := func(rel, body string) {
			t.Helper()
			path := filepath.Join(root, filepath.FromSlash(rel))
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		write(".reifu.jsonc", `{"version":1,"project":{"preset":"minimal"},"runner":{`+runnerJSON+`}}`)
		write("prompts/phases/01_alpha.md", "# Alpha\n")
		write("prompts/review.md", "# Review\n")
		return root
	}
	runDry := func(t *testing.T, root string, extra ...string) (model.ExitCode, string, string) {
		t.Helper()
		var stdout, stderr bytes.Buffer
		cli := CLI{Stdout: &stdout, Stderr: &stderr, WorkDir: root, HomeDir: t.TempDir(), CacheDir: t.TempDir()}
		args := append([]string{"run", "--dry-run"}, extra...)
		args = append(args, root)
		code := cli.Run(args)
		return code, stdout.String(), stderr.String()
	}

	root := setup(t, `"agent":"builder","agents":{"builder":["builder"]}`)
	code, out, stderr := runDry(t, root, "--json")
	if code != model.ExitOK {
		t.Fatalf("default dry-run failed (%d): %s\n%s", code, out, stderr)
	}
	if !strings.Contains(out, `"no_review":true`) {
		t.Fatalf("expected default no_review:true, got:\n%s", out)
	}
	if !strings.Contains(out, `"default_lessons":true`) {
		t.Fatalf("expected default_lessons:true in plan hooks, got:\n%s", out)
	}

	code, out, stderr = runDry(t, root, "--review", "--json")
	if code != model.ExitOK || !strings.Contains(out, `"no_review":false`) {
		t.Fatalf("--review failed (%d): %s\n%s", code, out, stderr)
	}

	code, out, stderr = runDry(t, root, "--no-hooks", "--json")
	if code != model.ExitOK || strings.Contains(out, `"default_lessons":true`) {
		t.Fatalf("--no-hooks should omit plan hooks (%d): %s\n%s", code, out, stderr)
	}

	code, _, stderr = runDry(t, root, "--review", "--no-review")
	if code == model.ExitOK || !strings.Contains(stderr, "mutually exclusive") {
		t.Fatalf("expected mutually exclusive error, got (%d): %s", code, stderr)
	}

	for _, flagName := range []string{"--review", "--no-review"} {
		code, _, stderr = runDry(t, root, "--resume", flagName)
		if code == model.ExitOK || !strings.Contains(stderr, "resume cannot be combined") {
			t.Fatalf("expected resume conflict for %s, got (%d): %s", flagName, code, stderr)
		}
	}

	// runner.review: true enables review by default, and --no-review overrides it.
	rootReview := setup(t, `"agent":"builder","review":true,"agents":{"builder":["builder"]}`)
	code, out, stderr = runDry(t, rootReview, "--json")
	if code != model.ExitOK || !strings.Contains(out, `"no_review":false`) {
		t.Fatalf("runner.review:true failed (%d): %s\n%s", code, out, stderr)
	}
	code, out, stderr = runDry(t, rootReview, "--no-review", "--json")
	if code != model.ExitOK || !strings.Contains(out, `"no_review":true`) {
		t.Fatalf("--no-review override failed (%d): %s\n%s", code, out, stderr)
	}

	// Human dry-run shows default lessons hook.
	code, out, stderr = runDry(t, root)
	if code != model.ExitOK || !strings.Contains(out, "Hook (after_run): reifu lessons extract (default)") {
		t.Fatalf("expected default after_run hook in dry-run output (%d): %s\n%s", code, out, stderr)
	}
}
