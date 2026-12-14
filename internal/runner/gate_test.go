package runner

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/withnic/reifu/internal/model"
)

// TestHelperGateProcess is the gate command in gate_test.go: it passes once
// the agent wrote gate-ok.
func TestHelperGateProcess(t *testing.T) {
	env, pos := parseHelperArgs()
	if helperEnv(env, "REIFU_HELPER_GATE") != "1" {
		return
	}
	appendEnvLog(t, env, "gate")
	if helperEnv(env, sizeLogEnv) != "" {
		tag := ""
		if len(pos) > 0 {
			tag = pos[len(pos)-1]
		} else {
			tag = os.Args[len(os.Args)-1]
		}
		appendSizeLog(t, env, "gate", tag, "-")
	}
	if helperEnv(env, "REIFU_HELPER_GATE_SLEEP") == "1" {
		time.Sleep(10 * time.Second)
	}
	if _, err := os.Stat("gate-ok"); err != nil {
		if helperEnv(env, "REIFU_HELPER_GATE_NOISY") == "1" {
			fmt.Fprintln(os.Stdout, strings.Repeat("g", 12<<10))
		}
		fmt.Fprintln(os.Stdout, "e2e: window did not open")
		os.Exit(1)
	}
	fmt.Fprintln(os.Stdout, "e2e: passed")
	os.Exit(0)
}

// appendEnvLog appends what a helper process sees in its environment to the
// file named by REIFU_HELPER_ENV_LOG (outside the project root).
func appendEnvLog(t *testing.T, env map[string]string, who string) {
	path := helperEnv(env, "REIFU_HELPER_ENV_LOG")
	if path == "" {
		return
	}
	force, set := os.LookupEnv("REIFU_VERIFY_FORCE")
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	fmt.Fprintf(f, "%s\t%t\t%s\t%s\n", who, set, force, os.Getenv("PWD"))
}

// TestGateSetsVerifyForce checks that gate commands always verify (spec 038
// T12): they see REIFU_VERIFY_FORCE=1 while reifu itself and the agents do
// not, and on non-Windows systems PWD stays the project root.
func TestGateSetsVerifyForce(t *testing.T) {
	t.Parallel()
	opts, _ := gateFixture(t, 9)
	logPath := filepath.Join(t.TempDir(), "env.log")
	setAgentsEnv(&opts.Config, "REIFU_HELPER_ENV_LOG", logPath)
	setGateEnv(&opts.Config, "REIFU_HELPER_ENV_LOG", logPath)
	g := opts.Config.Gate()
	opts.GateApproved = func() (model.Gate, bool, error) { return g, true, nil }
	if _, set := os.LookupEnv("REIFU_VERIFY_FORCE"); set {
		t.Skip("REIFU_VERIFY_FORCE is set in the test environment")
	}
	if _, err := Run(context.Background(), opts); err != nil {
		t.Fatalf("run: %v", err)
	}
	if _, set := os.LookupEnv("REIFU_VERIFY_FORCE"); set {
		t.Fatal("reifu set REIFU_VERIFY_FORCE in its own environment")
	}
	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	rootInfo, err := os.Stat(opts.Root)
	if err != nil {
		t.Fatal(err)
	}
	gates, agents := 0, 0
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		fields := strings.Split(line, "\t")
		if len(fields) != 4 {
			t.Fatalf("bad log line %q", line)
		}
		switch fields[0] {
		case "gate":
			gates++
			if fields[1] != "true" || fields[2] != "1" {
				t.Errorf("gate saw REIFU_VERIFY_FORCE set=%s value=%q", fields[1], fields[2])
			}
			if runtime.GOOS != "windows" {
				info, err := os.Stat(fields[3])
				if err != nil || !os.SameFile(info, rootInfo) {
					t.Errorf("gate saw PWD=%q (%v), want the project root %q", fields[3], err, opts.Root)
				}
			}
		case "agent":
			agents++
			if fields[1] != "false" {
				t.Errorf("agent saw REIFU_VERIFY_FORCE=%q", fields[2])
			}
		}
	}
	// The gate fails once, the agent fixes it, then the implement and review
	// gates pass.
	if gates < 3 || agents == 0 {
		t.Fatalf("gate runs = %d, agent runs = %d:\n%s", gates, agents, data)
	}
}

func gateFixture(t *testing.T, retries int) (Options, model.Gate) {
	t.Helper()
	opts, _ := fixture(t, true)
	exe, err := filepath.Abs(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	opts.Phase = "01_alpha"
	opts.Config.Workflow.GateSteps = [][]string{{exe, "-test.run=^TestHelperGateProcess$", "--", "--env", "REIFU_HELPER_GATE=1"}}
	opts.Config.Workflow.GateRetries = &retries
	opts.Config.Workflow.GateTimeout = "30s"
	g := opts.Config.Gate()
	opts.GateApproved = func() (model.Gate, bool, error) { return g, true, nil }
	return opts, g
}

func TestGateRefusesUnapproved(t *testing.T) {
	t.Parallel()
	opts, g := gateFixture(t, 1)
	for name, approved := range map[string]func() (model.Gate, bool, error){
		"none":    nil,
		"missing": func() (model.Gate, bool, error) { return model.Gate{}, false, nil },
		"changed": func() (model.Gate, bool, error) {
			old := g
			old.Steps = [][]string{{"npm", "test"}}
			return old, true, nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			opts.GateApproved = approved
			_, err := Run(context.Background(), opts)
			var refused *GateUnapprovedError
			if !errors.As(err, &refused) || model.ExitCodeOf(err) != model.ExitGeneral {
				t.Fatalf("err = %v", err)
			}
			if kind, _, _ := FailureOf(err); kind != model.FailureGateUnapproved {
				t.Fatalf("kind = %q", kind)
			}
			if name == "changed" && (refused.Approved == nil || !strings.Contains(err.Error(), "npm test")) {
				t.Fatalf("approved gate not shown: %v", err)
			}
			if _, statErr := os.Stat(filepath.Join(opts.Root, "01_alpha-implement.txt")); statErr == nil {
				t.Fatal("the implementer ran before the gate was approved")
			}
		})
	}
	opts.GateApproved, opts.DryRun = nil, true
	res, err := Run(context.Background(), opts)
	if err != nil || res.Plan == nil || res.Plan.Gate == nil || !res.Plan.Gate.Equal(g) || res.Plan.StepTimeout != "5s" {
		t.Fatalf("dry run: %+v (%v)", res.Plan, err)
	}
}

func TestGateFixedByTheAgent(t *testing.T) {
	t.Parallel()
	opts, _ := gateFixture(t, 9)
	res, err := Run(context.Background(), opts)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	phase := res.State.Phases[0]
	if phase.Status != model.PhaseCompleted || phase.GateAttempts != 1 || phase.GateCommand != "" || phase.FailureKind != "" {
		t.Fatalf("phase: %+v", phase)
	}
	prompts, err := os.ReadFile(filepath.Join(opts.Root, "gate-fix-prompts.txt"))
	if err != nil {
		t.Fatal(err)
	}
	requireContains(t, string(prompts), "implement\n# Level 1: 局所修正フェーズ（Start-From-Target）", "## タスク仕様\n01_alpha", "01_alpha-implement.txt", "直し 1 / 9 回目・Level 1", "e2e: window did not open", "exit code 1")
	if strings.Count(string(prompts), "reifu のゲートが失敗しました") != 1 {
		t.Fatalf("the review gate should pass without a fix:\n%s", prompts)
	}
	files := gitOK(t, opts.Root, "show", "--name-only", "--format=", phase.ImplementCommit)
	if !strings.Contains(files, "gate-ok") || !strings.Contains(files, "01_alpha-implement.txt") {
		t.Fatalf("implement commit lacks the fix: %s", files)
	}
	log, err := ReadPhaseLog(opts.Root, *res.State, "01_alpha.md")
	if err != nil {
		t.Fatal(err)
	}
	requireContains(t, string(log), "gate (implement_gate)", "[gate failed: exit code 1]", "gate fix 1/9 (builder)", "gate (review_gate)", "e2e: passed")
}

func TestGateFailsAfterRetriesAndResumes(t *testing.T) {
	t.Parallel()
	opts, _ := gateFixture(t, 2)
	setAgentsEnv(&opts.Config, "REIFU_HELPER_MODE", "gate-never")
	first, err := Run(context.Background(), opts)
	var failed *GateFailedError
	if !errors.As(err, &failed) || failed.Attempts != 2 || model.ExitCodeOf(err) != model.ExitDrift {
		t.Fatalf("err = %v", err)
	}
	phase := first.State.Phases[0]
	if phase.Status != model.PhaseFailed || phase.FailureKind != model.FailureGateFailed || phase.GateAttempts != 2 ||
		!strings.Contains(phase.GateCommand, "TestHelperGateProcess") || phase.ResumeStep != implementCommitStep {
		t.Fatalf("phase: %+v", phase)
	}
	prompts, _ := os.ReadFile(filepath.Join(opts.Root, "gate-fix-prompts.txt"))
	requireContains(t, string(prompts), "直し 1 / 2 回目", "直し 2 / 2 回目")
	// The user fixes it and resumes: the gate runs again before the commit.
	put(t, opts.Root, "gate-ok", "fixed by hand\n")
	setAgentsEnv(&opts.Config, "REIFU_HELPER_MODE", "")
	opts.Phase, opts.Resume, opts.AllowDirty = "", true, true
	second, err := Run(context.Background(), opts)
	if err != nil || second.State.Summary().Status != model.PhaseCompleted {
		t.Fatalf("resume: %+v (%v)", second.State, err)
	}
	if p := second.State.Phases[0]; p.FailureKind != "" || p.GateCommand != "" || p.ImplementCommit == "" {
		t.Fatalf("resumed phase: %+v", p)
	}
}

func TestGateCommandTimeout(t *testing.T) {
	t.Parallel()
	opts, _ := gateFixture(t, 0)
	opts.Config.Workflow.GateTimeout = "1s"
	setGateEnv(&opts.Config, "REIFU_HELPER_GATE_SLEEP", "1")
	g := opts.Config.Gate()
	opts.GateApproved = func() (model.Gate, bool, error) { return g, true, nil }
	start := time.Now()
	_, err := Run(context.Background(), opts)
	var failed *GateFailedError
	if !errors.As(err, &failed) || !strings.Contains(failed.Detail, "timed out after 1s") || time.Since(start) > 8*time.Second {
		t.Fatalf("err = %v after %s", err, time.Since(start))
	}
}

func TestGatePromptLevels(t *testing.T) {
	for attempt, level := range map[int]string{1: "Level 1", 3: "Level 1", 4: "Level 2", 6: "Level 2", 7: "Level 3", 9: "Level 3"} {
		prompt := GatePrompt("npm run test:e2e", "exit code 1", []byte("boom ```x```"), attempt, 9)
		requireContains(t, prompt, fmt.Sprintf("直し %d / 9 回目・%s", attempt, level), "`npm run test:e2e`", "boom `​``x`​``", "BLOCKED_REPORT.md")
	}
	if got := lastBytes([]byte("あいう"), 4); string(got) != "う" {
		t.Fatalf("lastBytes = %q", got)
	}
}

func TestParseFailReason(t *testing.T) {
	out := "some log\n> `FAIL_REASON: first attempt | old err`\nmore text\n- **FAIL_REASON: second attempt | root cause**\n"
	got, ok := parseFailReason(out)
	if !ok || got != "second attempt | root cause" {
		t.Fatalf("parseFailReason = %q, %v", got, ok)
	}
	if _, ok := parseFailReason("no marker here\nFAIL_REASON:   \n"); ok {
		t.Fatal("expected no fail reason for empty marker")
	}
}

func TestGateStageEscalationAndFailReason(t *testing.T) {
	t.Parallel()
	t.Run("escalates L1 to L3 and passes on pivot", func(t *testing.T) {
		t.Parallel()
		opts, _ := gateFixture(t, 9)
		setAgentsEnv(&opts.Config, "REIFU_HELPER_MODE", "gate-escalate")
		// Verify project-local docs/prompts override is picked up.
		put(t, opts.Root, "docs/prompts/stage2_expand.md", "# Level 2 Custom\n## Spec\n{{TASK_SPEC}}\n## Files\n{{TARGET_FILES}}\n## History\n{{NG_HISTORY}}\n## Log\n{{ERROR_LOG}}\n")
		gitOK(t, opts.Root, "add", "docs/prompts/stage2_expand.md")
		gitOK(t, opts.Root, "commit", "-m", "add custom stage2 prompt")

		res, err := Run(context.Background(), opts)
		if err != nil {
			t.Fatalf("run: %v", err)
		}
		phase := res.State.Phases[0]
		if phase.Status != model.PhaseCompleted || phase.GateAttempts != 3 {
			t.Fatalf("phase = %+v, want completed after 3 escalated attempts", phase)
		}
		prompts, err := os.ReadFile(filepath.Join(opts.Root, "gate-fix-prompts.txt"))
		if err != nil {
			t.Fatal(err)
		}
		text := string(prompts)
		requireContains(t, text,
			"# Level 1: 局所修正フェーズ（Start-From-Target）",
			"直し 1 / 9 回目・Level 1",
			"# Level 2 Custom",
			"直し 2 / 9 回目・Level 2",
			"Level 1 (試行 1): local patch in target | caller expects different type",
			"# Level 3: 代替設計ピボットフェーズ（最終段階）",
			"直し 3 / 9 回目・Level 3",
			"Level 2 (試行 2): widened interface | shared state conflict",
			"01_alpha-implement.txt",
		)
		for _, raw := range []string{"{{TASK_SPEC}}", "{{TARGET_FILES}}", "{{NG_HISTORY}}", "{{ERROR_LOG}}"} {
			if strings.Contains(text, raw) {
				t.Errorf("unreplaced placeholder %s in gate prompt:\n%s", raw, text)
			}
		}
	})

	t.Run("stops early when Level 3 reports FAIL_REASON", func(t *testing.T) {
		t.Parallel()
		opts, _ := gateFixture(t, 9)
		setAgentsEnv(&opts.Config, "REIFU_HELPER_MODE", "gate-escalate-stop")
		first, err := Run(context.Background(), opts)
		var failed *GateFailedError
		if !errors.As(err, &failed) || failed.Attempts != 3 || model.ExitCodeOf(err) != model.ExitDrift {
			t.Fatalf("err = %v (want early stop after 3 escalated attempts)", err)
		}
		if p := first.State.Phases[0]; p.GateAttempts != 3 || p.FailureKind != model.FailureGateFailed {
			t.Fatalf("phase = %+v", p)
		}
	})

	t.Run("same gate error auto-escalates from Level 1 to Level 2", func(t *testing.T) {
		t.Parallel()
		opts, _ := gateFixture(t, 2)
		setAgentsEnv(&opts.Config, "REIFU_HELPER_MODE", "gate-never")
		_, err := Run(context.Background(), opts)
		var failed *GateFailedError
		if !errors.As(err, &failed) || failed.Attempts != 2 {
			t.Fatalf("err = %v", err)
		}
		prompts, err := os.ReadFile(filepath.Join(opts.Root, "gate-fix-prompts.txt"))
		if err != nil {
			t.Fatal(err)
		}
		requireContains(t, string(prompts),
			"直し 1 / 2 回目・Level 1",
			"直し 2 / 2 回目・Level 2",
			"# Level 2: 周辺・構造修正フェーズ",
			"同一エラー継続",
		)
	})
}

func TestStepTimeoutFailure(t *testing.T) {
	t.Parallel()
	opts, _ := fixture(t, false)
	setAgentsEnv(&opts.Config, "REIFU_HELPER_MODE", "timeout")
	opts.Timeout = 300 * time.Millisecond
	res, err := Run(context.Background(), opts)
	var timedOut *StepTimeoutError
	if !errors.As(err, &timedOut) || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v", err)
	}
	if kind, _, timeout := FailureOf(err); kind != model.FailureTimeout || timeout != "300ms" {
		t.Fatalf("FailureOf = %q %q", kind, timeout)
	}
	if p := res.State.Phases[0]; p.FailureKind != model.FailureTimeout || p.Timeout != "300ms" || p.ResumeStep != implementStep {
		t.Fatalf("phase: %+v", p)
	}
}

func TestWarnsWhenVerifyStepsHaveNoGate(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		verify   bool
		gate     bool
		dryRun   bool
		wantWarn bool
	}{
		{"verify without gate", true, false, false, true},
		{"verify without gate in a dry run", true, false, true, true},
		{"verify with gate", true, true, false, false},
		{"neither", false, false, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			opts, _ := gateFixture(t, 1)
			if !tc.gate {
				opts.Config.Workflow.GateSteps = nil
			}
			if tc.verify {
				opts.Config.Workflow.VerifySteps = [][]string{{"go", "test", "./..."}}
			}
			opts.DryRun = tc.dryRun
			var diag bytes.Buffer
			opts.Diagnostics = &diag
			var started *model.RunEvent
			opts.EventSink = func(ev model.RunEvent) {
				if ev.Type == model.EventRunStarted {
					started = &ev
				}
			}
			if _, err := Run(context.Background(), opts); err != nil {
				t.Fatalf("run: %v", err)
			}
			warned := strings.Contains(diag.String(), "workflow.gate_steps が空です")
			if warned != tc.wantWarn {
				t.Fatalf("warned = %v, diagnostics: %q", warned, diag.String())
			}
			if tc.wantWarn && (started == nil || started.Warning != noGateWarning) {
				t.Fatalf("run_started: %+v", started)
			}
			if !tc.wantWarn && started != nil && started.Warning != "" {
				t.Fatalf("unexpected warning: %q", started.Warning)
			}
		})
	}
}

// T9 (spec 043 §2.6): the phase steps' agents and the gate see the phase's
// effective test size, the gate adds the resolved gate_test_sizes commands,
// and other agents never inherit REIFU_TEST_SIZE.
func TestRunTestSizeEnvAndGate(t *testing.T) {
	phases := map[string]string{"01_alpha": "* **テスト**: small\n", "02_beta": "* **テスト**: small\n"}
	// 01_alpha: the implement gate, a failed review, the review fix and its
	// gate, the passing review and the check-only gate after it. 02_beta is
	// the last phase: full, with the medium gate command, then the final review.
	withSteps := []string{
		"implement\t01_alpha\tsmall", "gate\tsteps\tsmall", "review\t01_alpha\tsmall", "review_fix\t01_alpha\tsmall",
		"gate\tsteps\tsmall", "review\t01_alpha\tsmall", "gate\tsteps\tsmall",
		"implement\t02_beta\tfull", "gate\tsteps\tfull", "gate\tmedium\tfull", "review\t02_beta\tfull",
		"final\t-\tunset",
	}
	for _, tc := range []struct {
		name      string
		inherited string // REIFU_TEST_SIZE of the test process ("" clears it)
		gateSteps bool
		want      []string
	}{
		{name: "small phase then the last phase", gateSteps: true, want: withSteps},
		{name: "inherited size never reaches the final review", inherited: "small", gateSteps: true, want: withSteps},
		{
			name: "a phase whose whole gate is empty runs no gate", inherited: "medium",
			want: []string{
				"implement\t01_alpha\tsmall", "review\t01_alpha\tsmall", "review_fix\t01_alpha\tsmall", "review\t01_alpha\tsmall",
				"implement\t02_beta\tfull", "gate\tmedium\tfull", "review\t02_beta\tfull",
				"final\t-\tunset",
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opts, diagnostics, sizeLog := testSizeFixture(t, phases)
			put(t, opts.Root, "gate-ok", "ready\n")
			gitOK(t, opts.Root, "add", "gate-ok")
			gitOK(t, opts.Root, "commit", "-m", "gate passes")
			t.Setenv(model.TestSizeEnv, tc.inherited)
			setAgentsEnv(&opts.Config, "REIFU_RM_VERDICT", "fail-until-fixed")
			opts.ReviewRetries, opts.ReviewRetriesSet = 1, true
			opts.FinalReview = true
			opts.Config.Workflow.TestSizes = model.TestSizes{"small": {{"go", "test", "-short", "./..."}}}
			if tc.gateSteps {
				opts.Config.Workflow.GateSteps = [][]string{helperGateWithSizeLog(t, "steps", sizeLog)}
			}
			opts.Config.Workflow.GateTestSizes = model.TestSizes{"medium": {helperGateWithSizeLog(t, "medium", sizeLog)}}
			opts.Config.Workflow.GateRetries = intPtr(1)
			opts.Config.Workflow.GateTimeout = "30s"
			g := opts.Config.Gate()
			opts.GateApproved = func() (model.Gate, bool, error) { return g, true, nil }
			res, err := Run(context.Background(), opts)
			if err != nil {
				t.Fatalf("run: %v\n%s", err, diagnostics)
			}
			if got := os.Getenv(model.TestSizeEnv); got != tc.inherited {
				t.Fatalf("reifu changed its own REIFU_TEST_SIZE to %q", got)
			}
			if p := res.State.Phases; p[0].TestSizeFinal || !p[1].TestSizeFinal {
				t.Fatalf("phases: %+v", p)
			}
			var got []string
			for _, line := range readSizeLog(t, sizeLog) {
				fields := strings.Split(line, "\t")
				got = append(got, strings.Join(fields[:3], "\t"))
			}
			if !slices.Equal(got, tc.want) {
				t.Fatalf("seen:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(tc.want, "\n"))
			}
		})
	}

	t.Run("feature agents never inherit the size", func(t *testing.T) {
		t.Setenv(model.TestSizeEnv, "")
		sizeLog := filepath.Join(t.TempDir(), "sizes.log")
		opts := featureFixture(t, "complete")
		t.Setenv(sizeLogEnv, sizeLog)
		t.Setenv(model.TestSizeEnv, "small")
		opts.NoCommit = true
		runTestFeature(t, opts, model.FeatureCompleted, model.ExitOK)
		lines := readSizeLog(t, sizeLog)
		if len(lines) == 0 {
			t.Fatal("the feature agent did not run")
		}
		for _, line := range lines {
			if line != "feature\t-\tunset\t-" {
				t.Fatalf("feature agent saw %q", line)
			}
		}
	})

	t.Run("changed gate test sizes are not approved", func(t *testing.T) {
		opts, _, sizeLog := testSizeFixture(t, phases)
		opts.Config.Workflow.GateTestSizes = model.TestSizes{"medium": {helperGate(t, "medium")}}
		approved := opts.Config.Gate()
		approved.TestSizes = model.TestSizes{"medium": {{"npm", "run", "test:e2e"}}}
		opts.GateApproved = func() (model.Gate, bool, error) { return approved, true, nil }
		_, err := Run(context.Background(), opts)
		var refused *GateUnapprovedError
		if !errors.As(err, &refused) {
			t.Fatalf("err = %v", err)
		}
		if kind, _, _ := FailureOf(err); kind != model.FailureGateUnapproved {
			t.Fatalf("kind = %q", kind)
		}
		// The refusal lists the commands by size, for the gate and the approval.
		requireContains(t, err.Error(), "  gate: (medium) ["+model.CommandLine(helperGate(t, "medium"))+"]", "  approved: (medium) [npm run test:e2e]")
		if lines := readSizeLog(t, sizeLog); len(lines) != 0 {
			t.Fatalf("something ran before the approval: %q", lines)
		}
	})
}

// TestResolveGateCommand checks the Small half of T4 of spec 047: bare commands
// and absolute paths pass through, escaping relative paths are rejected, and
// Windows resolves extensionless ./gradlew to gradlew.bat.
func TestResolveGateCommand(t *testing.T) {
	t.Parallel()

	t.Run("bare_command", func(t *testing.T) {
		t.Parallel()
		got, local, err := resolveGateCommand(t.TempDir(), "go", "windows")
		if err != nil || local || got != "go" {
			t.Fatalf("got (%q, %v, %v), want (go, false, nil)", got, local, err)
		}
	})

	t.Run("absolute_path", func(t *testing.T) {
		t.Parallel()
		abs := filepath.Join(t.TempDir(), "tool")
		got, local, err := resolveGateCommand(t.TempDir(), abs, "windows")
		if err != nil || local || got != abs {
			t.Fatalf("got (%q, %v, %v), want (%q, false, nil)", got, local, err, abs)
		}
	})

	t.Run("escaping_relative_rejected", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		for _, bad := range []string{"../gradlew", "sub/../../gradlew", "C:gradlew"} {
			if got, local, err := resolveGateCommand(root, bad, "windows"); err == nil {
				t.Errorf("resolveGateCommand(%q) = (%q, %v, nil), want error", bad, got, local)
			}
		}
	})

	t.Run("windows_resolves_bat_wrapper", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		put(t, root, "gradlew.bat", "@echo off\r\n")
		got, local, err := resolveGateCommand(root, "./gradlew", "windows")
		want := filepath.Join(root, "gradlew.bat")
		if err != nil || !local || got != want {
			t.Fatalf("got (%q, %v, %v), want (%q, true, nil)", got, local, err, want)
		}
	})

	t.Run("unix_keeps_relative_script", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		put(t, root, "gradlew", "#!/bin/sh\n")
		got, local, err := resolveGateCommand(root, "./gradlew", "linux")
		want := filepath.Join(root, "gradlew")
		if err != nil || !local || got != want {
			t.Fatalf("got (%q, %v, %v), want (%q, true, nil)", got, local, err, want)
		}
	})
}

// TestRunGateResolvesLocalCommand checks the Medium half of T4 of spec 047:
// a gate step using ./gradlew-style relative path executes the local wrapper
// (.bat on Windows, executable script on Unix).
func TestRunGateResolvesLocalCommand(t *testing.T) {
	t.Parallel()
	opts, progress := fixture(t, true)
	if runtime.GOOS == "windows" {
		put(t, opts.Root, "fake-gradlew.bat", "@echo off\r\necho GATE_WRAPPER_%~1\r\n")
	} else {
		put(t, opts.Root, "fake-gradlew", "#!/bin/sh\necho GATE_WRAPPER_$1\n")
		if err := os.Chmod(filepath.Join(opts.Root, "fake-gradlew"), 0755); err != nil {
			t.Fatal(err)
		}
	}
	opts.Phase = "01_alpha"
	opts.AllowDirty = true
	opts.NoReview = true
	opts.Config.Workflow.GateSteps = [][]string{{"./fake-gradlew", "lintDebug"}}
	opts.GateApproved = func() (model.Gate, bool, error) { return opts.Config.Gate(), true, nil }
	res, err := Run(context.Background(), opts)
	if err != nil {
		t.Fatalf("Run failed: %v\n%s", err, progress)
	}
	if len(res.State.Phases) != 1 || res.State.Phases[0].Status != model.PhaseCompleted {
		t.Fatalf("phases = %+v, want completed", res.State.Phases)
	}
	if !strings.Contains(progress.String(), "GATE_WRAPPER_lintDebug") {
		t.Fatalf("gate output missing wrapper marker:\n%s", progress.String())
	}
}

// TestReviewGatePassedNotice checks T3 of spec 048: gatePassedHeader and
// gateVerifiedReviewNotice accurately distinguish no gate, linter-only gate,
// and linter+tests gate.
func TestReviewGatePassedNotice(t *testing.T) {
	t.Parallel()

	p := &model.PhaseRunRecord{Name: "01_alpha", TestSize: model.TestSizeSmall}

	t.Run("no_gate", func(t *testing.T) {
		t.Parallel()
		e := execution{}
		if got := e.gatePassedHeader(p); got != "" {
			t.Fatalf("gatePassedHeader = %q, want empty", got)
		}
		if got := e.gateVerifiedReviewNotice(p); got != "" {
			t.Fatalf("gateVerifiedReviewNotice = %q, want empty", got)
		}
	})

	t.Run("gate_steps_only", func(t *testing.T) {
		t.Parallel()
		e := execution{gate: model.Gate{Steps: [][]string{{"go", "vet", "./..."}}}}
		header := e.gatePassedHeader(p)
		requireContains(t, header, "## Gate verification already passed", "(test size: small)", "- `go vet ./...`")
		notice := e.gateVerifiedReviewNotice(p)
		requireContains(t, notice, "通過済みのコマンドを再実行しないでください", "テストがゲート対象外の場合は")
		if strings.Contains(notice, "リンターおよびこのフェーズの大きさのテスト") {
			t.Fatalf("linter-only notice falsely claimed tests ran: %q", notice)
		}
	})

	t.Run("gate_with_test_sizes", func(t *testing.T) {
		t.Parallel()
		e := execution{gate: model.Gate{
			Steps:     [][]string{{"go", "vet", "./..."}},
			TestSizes: model.TestSizes{"small": {{"go", "test", "-short", "./..."}}},
		}}
		header := e.gatePassedHeader(p)
		requireContains(t, header, "## Gate verification already passed", "- `go vet ./...`", "- `go test -short ./...`")
		notice := e.gateVerifiedReviewNotice(p)
		requireContains(t, notice, "リンターおよびこのフェーズの大きさのテスト", "これらを再実行せず")
	})
}

// TestRunReviewReceivesPassedGateNotice checks T4 of spec 048: read-only review
// receives the passed gate summary and no-rerun notice, whereas direct-fix
// review omits the read-only no-rerun notice.
func TestRunReviewReceivesPassedGateNotice(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name      string
		reviewFix bool
	}{
		{name: "read_only_review", reviewFix: false},
		{name: "direct_fix_review", reviewFix: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			opts, progress := fixture(t, true)
			promptLog := filepath.Join(t.TempDir(), "prompts.log")
			setAgentsEnv(&opts.Config, "REIFU_HELPER_PROMPT_LOG", promptLog)
			opts.Phase = "01_alpha"
			opts.ReviewFix = tc.reviewFix
			opts.ReviewFixSet = true
			opts.Config.Workflow.GateSteps = [][]string{helperGate(t, "lint")}
			opts.Config.Workflow.GateTestSizes = model.TestSizes{"small": {helperGate(t, "tests")}}
			opts.GateApproved = func() (model.Gate, bool, error) { return opts.Config.Gate(), true, nil }
			if _, err := Run(context.Background(), opts); err != nil {
				t.Fatalf("Run failed: %v\n%s", err, progress)
			}
			_, review, _ := readPromptLog(t, promptLog)
			if len(review) != 1 {
				t.Fatalf("review prompts = %d, want 1", len(review))
			}
			requireContains(t, review[0], "## Gate verification already passed", model.CommandLine(helperGate(t, "lint")), model.CommandLine(helperGate(t, "tests")))
			hasReadOnlyNotice := strings.Contains(review[0], "リンターおよびこのフェーズの大きさのテスト")
			if hasReadOnlyNotice != !tc.reviewFix {
				t.Fatalf("read-only notice = %v, want %v\n%s", hasReadOnlyNotice, !tc.reviewFix, review[0])
			}
		})
	}
}

// TestRunRecordsPromptMetrics checks T3 of spec 049: phase records and
// step_started events track AgentCalls and PromptBytes across implement and
// review steps.
func TestRunRecordsPromptMetrics(t *testing.T) {
	t.Parallel()
	opts, progress := fixture(t, true)
	opts.Phase = "01_alpha"
	var stepPromptSum int64
	var stepEvents int
	opts.EventSink = func(ev model.RunEvent) {
		if ev.Type == model.EventStepStarted && (ev.Step == implementStep || ev.Step == reviewStep) {
			stepEvents++
			stepPromptSum += ev.PromptBytes
		}
	}
	res, err := Run(context.Background(), opts)
	if err != nil {
		t.Fatalf("Run failed: %v\n%s", err, progress)
	}
	if len(res.State.Phases) != 1 {
		t.Fatalf("phases = %d, want 1", len(res.State.Phases))
	}
	p := res.State.Phases[0]
	if p.AgentCalls != 2 || stepEvents != 2 || p.PromptBytes <= 0 || p.PromptBytes != stepPromptSum {
		t.Fatalf("metrics: calls=%d stepEvents=%d bytes=%d sum=%d", p.AgentCalls, stepEvents, p.PromptBytes, stepPromptSum)
	}
}

// TestSlimRetryPrompts checks T4 of spec 049: gate_fix omits review lessons and
// bounds attached gate failure output to gateOutputBytes (8 KiB).
func TestSlimRetryPrompts(t *testing.T) {
	t.Parallel()
	opts, progress := fixture(t, true)
	const lessonMarker = "UNIQUE_SPEC049_LESSON_MARKER"
	put(t, opts.Root, CodeLessonsPath, "- "+lessonMarker+"\n")
	promptLog := filepath.Join(t.TempDir(), "prompts.log")
	setAgentsEnv(&opts.Config, "REIFU_HELPER_PROMPT_LOG", promptLog)
	opts.Phase = "01_alpha"
	opts.AllowDirty = true
	opts.NoReview = true
	exe, err := filepath.Abs(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	opts.Config.Workflow.GateSteps = [][]string{{
		exe, "-test.run=^TestHelperGateProcess$", "--",
		"--env", "REIFU_HELPER_GATE=1",
		"--env", "REIFU_HELPER_GATE_NOISY=1",
	}}
	opts.GateApproved = func() (model.Gate, bool, error) { return opts.Config.Gate(), true, nil }
	res, err := Run(context.Background(), opts)
	if err != nil {
		t.Fatalf("Run failed: %v\n%s", err, progress)
	}
	if p := res.State.Phases[0]; p.GateAttempts != 1 || p.AgentCalls != 2 {
		t.Fatalf("phase = %+v, want 1 gate attempt and 2 agent calls", p)
	}
	implPrompts, _, _ := readPromptLog(t, promptLog)
	if len(implPrompts) != 2 {
		t.Fatalf("implement prompts = %d, want 2 (initial + gate fix)", len(implPrompts))
	}
	if !strings.Contains(implPrompts[0], lessonMarker) {
		t.Fatal("initial implement prompt missing lessons")
	}
	if strings.Contains(implPrompts[1], lessonMarker) {
		t.Fatal("gate_fix prompt should omit review lessons")
	}
	if !strings.Contains(implPrompts[1], "e2e: window did not open") {
		t.Fatal("gate_fix prompt missing tail error line")
	}
	if strings.Contains(implPrompts[1], strings.Repeat("g", gateOutputBytes+1)) {
		t.Fatalf("gate_fix prompt exceeded %d-byte output bound", gateOutputBytes)
	}
}
