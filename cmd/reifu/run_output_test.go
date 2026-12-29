package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/withnic/reifu/internal/model"
	"github.com/withnic/reifu/internal/runner"
)

const (
	markerImplStdout   = "REIFU_SPEC044_IMPL_STDOUT_MARKER"
	markerImplStderr   = "REIFU_SPEC044_IMPL_STDERR_MARKER"
	markerReviewStdout = "REIFU_SPEC044_REVIEW_STDOUT_MARKER"
	markerReviewStderr = "REIFU_SPEC044_REVIEW_STDERR_MARKER"
	markerReviewBody   = "REIFU_SPEC044_REVIEW_BODY_MARKER"
	markerGateStdout   = "REIFU_SPEC044_GATE_STDOUT_MARKER"
	markerGateStderr   = "REIFU_SPEC044_GATE_STDERR_MARKER"
	markerHookStdout   = "REIFU_SPEC044_HOOK_STDOUT_MARKER"
	markerHookStderr   = "REIFU_SPEC044_HOOK_STDERR_MARKER"
)

func TestRunOutputHelperProcess(t *testing.T) {
	if os.Getenv("REIFU_OUTPUT_HELPER") != "1" {
		return
	}
	role := os.Args[len(os.Args)-1]
	switch role {
	case "implement":
		prompt, _ := io.ReadAll(os.Stdin)
		phase := "01_first"
		if strings.Contains(string(prompt), "02_second") {
			phase = "02_second"
		}
		if err := os.WriteFile("impl-"+phase+".txt", []byte("implemented "+phase+"\n"), 0644); err != nil {
			t.Fatal(err)
		}
		fmt.Fprintln(os.Stdout, markerImplStdout, phase)
		fmt.Fprintln(os.Stderr, markerImplStderr, phase)
		fmt.Fprintln(os.Stdout, "REIFU_IMPLEMENT: complete")
		os.Exit(0)
	case "review":
		prompt, _ := io.ReadAll(os.Stdin)
		phase := "01_first"
		if strings.Contains(string(prompt), "02_second") {
			phase = "02_second"
		}
		fmt.Fprintln(os.Stdout, markerReviewStdout, phase)
		fmt.Fprintln(os.Stderr, markerReviewStderr, phase)
		if os.Getenv("REIFU_OUTPUT_REVIEW_FAIL") == "1" {
			fmt.Fprintln(os.Stdout, markerReviewBody+": reviewer detail for "+phase)
			fmt.Fprintln(os.Stdout, "REIFU_REVIEW: fail")
		} else {
			fmt.Fprintln(os.Stdout, "REIFU_REVIEW: pass")
		}
		os.Exit(0)
	case "gate":
		fmt.Fprintln(os.Stdout, markerGateStdout)
		fmt.Fprintln(os.Stderr, markerGateStderr)
		if os.Getenv("REIFU_OUTPUT_GATE_FAIL") == "1" {
			os.Exit(1)
		}
		os.Exit(0)
	case "on_finish":
		_, _ = io.ReadAll(os.Stdin)
		fmt.Fprintln(os.Stdout, markerHookStdout)
		fmt.Fprintln(os.Stderr, markerHookStderr)
		if os.Getenv("REIFU_OUTPUT_HOOK_FAIL") == "1" {
			os.Exit(5)
		}
		os.Exit(0)
	}
}

func runOutputCLI(t *testing.T, withGate bool) (cliTest, string) {
	t.Helper()
	skipMedium(t)
	t.Setenv("CODEX_HOME", t.TempDir())
	t.Setenv("REIFU_OUTPUT_HELPER", "1")
	t.Setenv("REIFU_NO_UPDATE_CHECK", "1")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root := t.TempDir()
	cacheDir := filepath.Join(t.TempDir(), "reifu")
	s := cliTest{t: t, root: root, workDir: root, cacheDir: cacheDir}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	retries := 0
	emptyAfterRun := model.CommandList{}
	cfg := model.ReifuConfig{
		Version: 1,
		Project: model.ProjectMeta{Preset: "minimal"},
		Runner: model.RunnerConfig{
			Agent:         "builder",
			Reviewer:      "checker",
			Review:        true,
			ReviewRetries: &retries,
			Agents: map[string][]string{
				"builder": {exe, "-test.run=^TestRunOutputHelperProcess$", "--", "implement"},
				"checker": {exe, "-test.run=^TestRunOutputHelperProcess$", "--", "review"},
			},
			Hooks: &model.RunnerHooksConfig{AfterRun: &emptyAfterRun},
		},
	}
	if withGate {
		gateRetries := 0
		cfg.Workflow.GateSteps = [][]string{{exe, "-test.run=^TestRunOutputHelperProcess$", "--", "gate"}}
		cfg.Workflow.GateRetries = &gateRetries
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	s.write(".reifu.jsonc", string(raw)+"\n")
	if err := os.MkdirAll(filepath.Join(root, "prompts", "phases"), 0755); err != nil {
		t.Fatal(err)
	}
	s.write("prompts/phases/01_first.md", "Implement 01_first\n")
	s.write("prompts/phases/02_second.md", "Implement 02_second\n")
	s.write("prompts/review.md", "Review this phase\n")
	s.git("init", "-q")
	s.git("config", "user.name", "Reifu Test")
	s.git("config", "user.email", "reifu@example.invalid")
	s.git("add", ".")
	s.git("commit", "-qm", "initial")
	if withGate {
		s.run(model.ExitOK, "gate", "approve")
	}
	onFinish := fmt.Sprintf(`"%s" -test.run=^TestRunOutputHelperProcess$ -- on_finish`, exe)
	return s, onFinish
}

func assertAbsent(t *testing.T, label, text string, forbidden ...string) {
	t.Helper()
	for _, needle := range forbidden {
		if strings.Contains(text, needle) {
			t.Fatalf("%s unexpectedly contained %q:\n%s", label, needle, text)
		}
	}
}

var runIDPattern = regexp.MustCompile(`(?m)^Run ([^:\s]+):`)

func extractRunID(t *testing.T, stdout string) string {
	t.Helper()
	m := runIDPattern.FindStringSubmatch(stdout)
	if m == nil {
		t.Fatalf("could not find Run ID in stdout:\n%s", stdout)
	}
	return m[1]
}

// T1 (spec 044): normal, resumed, and unchanged runs report their final state
// concisely without leaking child stdout/stderr markers, while preserving logs.
func TestRunSummaryOutput(t *testing.T) {
	t.Run("normal and unchanged", func(t *testing.T) {
		s, _ := runOutputCLI(t, false)
		out, stderr := s.run(model.ExitOK, "run")
		runID := extractRunID(t, out)
		contains(t, out, fmt.Sprintf("Run %s: completed (2/2 completed)", runID))
		contains(t, out, "Run dir: .reifu/runs/"+runID)
		contains(t, out, "01_first")
		contains(t, out, "02_second")
		contains(t, out, "Metrics: 4 agent calls,")
		assertAbsent(t, "normal run output", out+"\n"+stderr,
			markerImplStdout, markerImplStderr, markerReviewStdout, markerReviewStderr,
			"warning: executing custom agent", "starting 01_first", "... running")

		// Logs on disk and via `reifu logs` retain full child output.
		implLog, _ := s.run(model.ExitOK, "logs", "--run", runID, "--phase", "01_first")
		contains(t, implLog, markerImplStdout)
		contains(t, implLog, markerImplStderr)
		reviewLog, _ := s.run(model.ExitOK, "logs", "--run", runID, "--phase", "01_first", "--review")
		contains(t, reviewLog, markerReviewStdout)
		contains(t, reviewLog, markerReviewStderr)

		// Unchanged (all completed): reports 0/0 completed and save directory cleanly.
		out, stderr = s.run(model.ExitOK, "run")
		noopID := extractRunID(t, out)
		contains(t, out, fmt.Sprintf("Run %s: completed (0/0 completed)", noopID))
		contains(t, out, "Run dir: .reifu/runs/"+noopID)
		contains(t, out, "スキップ: 完了済み 2 件")
		assertAbsent(t, "unchanged run output", out+"\n"+stderr,
			"Metrics:", markerImplStdout, markerImplStderr, markerReviewStdout, markerReviewStderr)
	})

	t.Run("resume", func(t *testing.T) {
		s, _ := runOutputCLI(t, false)
		t.Setenv("REIFU_OUTPUT_REVIEW_FAIL", "1")
		failedOut, _ := s.run(model.ExitDrift, "run")
		runID := extractRunID(t, failedOut)

		t.Setenv("REIFU_OUTPUT_REVIEW_FAIL", "0")
		out, stderr := s.run(model.ExitOK, "run", "--resume")
		if got := extractRunID(t, out); got != runID {
			t.Fatalf("resumed run ID = %q, want %q", got, runID)
		}
		contains(t, out, fmt.Sprintf("Run %s: completed (2/2 completed)", runID))
		contains(t, out, "Run dir: .reifu/runs/"+runID)
		assertAbsent(t, "resumed run output", out+"\n"+stderr,
			markerImplStdout, markerImplStderr, markerReviewStdout, markerReviewStderr,
			"warning: executing custom agent", "starting 02_second")

		implLog, _ := s.run(model.ExitOK, "logs", "--run", runID, "--phase", "02_second")
		contains(t, implLog, markerImplStdout)
		contains(t, implLog, markerImplStderr)
		reviewLog, _ := s.run(model.ExitOK, "logs", "--run", runID, "--phase", "02_second", "--review")
		contains(t, reviewLog, markerReviewStdout)
		contains(t, reviewLog, markerReviewStderr)
	})
}

// T2 (spec 044): review/gate stops and on-finish hooks never leak child markers
// to parent output while keeping details on disk; pre-run argument errors do not
// show a fabricated run ID or save path.
func TestRunFailureOutput(t *testing.T) {
	t.Run("review stop default and json", func(t *testing.T) {
		s, onFinish := runOutputCLI(t, false)
		t.Setenv("REIFU_OUTPUT_REVIEW_FAIL", "1")

		out, stderr := s.run(model.ExitDrift, "run", "--on-finish", onFinish)
		runID := extractRunID(t, out)
		contains(t, out, fmt.Sprintf("Run %s: failed [1/2: 01_first] (0/2 completed)", runID))
		contains(t, out, "Run dir: .reifu/runs/"+runID)
		contains(t, out, "Stopped at: 01_first (step: review)")
		contains(t, out, fmt.Sprintf("Details: .reifu/runs/%s/01_first_review.md (reifu logs --run %s --phase 01_first --review)", runID, runID))
		contains(t, stderr, "01_first: the review did not pass (verdict: fail); see .reifu/runs/"+runID+"/01_first_review.md")
		assertAbsent(t, "review failure default output", out+"\n"+stderr,
			markerImplStdout, markerImplStderr, markerReviewStdout, markerReviewStderr,
			markerReviewBody, markerHookStdout, markerHookStderr, "warning: executing custom agent")

		// Persisted logs, review report, run.json, and on_finish.log keep full details.
		reviewLog, _ := s.run(model.ExitOK, "logs", "--run", runID, "--phase", "01_first", "--review")
		contains(t, reviewLog, markerReviewStdout)
		contains(t, reviewLog, markerReviewStderr)
		contains(t, reviewLog, markerReviewBody)
		hookLog := s.read(".reifu/runs/" + runID + "/on_finish.log")
		contains(t, hookLog, markerHookStdout)
		contains(t, hookLog, markerHookStderr)
		contains(t, s.read(".reifu/runs/"+runID+"/run.json"), markerReviewBody)

		// --json display copy sanitizes phase.error while disk run.json preserves details.
		jsonOut, jsonErr := s.run(model.ExitDrift, "run", "--force", "--json", "--on-finish", onFinish)
		var state model.RunState
		parseCLIJSON(t, jsonOut, &state)
		if state.Phases[0].Status != model.PhaseFailed || state.Phases[0].FailureKind != model.FailureReviewFailed {
			t.Fatalf("unexpected --json failed state: %+v", state.Phases[0])
		}
		assertAbsent(t, "review failure json output", jsonOut+"\n"+jsonErr,
			markerImplStdout, markerImplStderr, markerReviewStdout, markerReviewStderr,
			markerReviewBody, markerHookStdout, markerHookStderr)
		contains(t, state.Phases[0].Error, "the review did not pass (verdict: fail); see "+state.Phases[0].ReviewReport)
		contains(t, s.read(state.RunDir+"/run.json"), markerReviewBody)
		contains(t, s.read(state.RunDir+"/on_finish.log"), markerHookStdout)
	})

	t.Run("gate stop and failing hook", func(t *testing.T) {
		s, onFinish := runOutputCLI(t, true)
		t.Setenv("REIFU_OUTPUT_GATE_FAIL", "1")
		t.Setenv("REIFU_OUTPUT_HOOK_FAIL", "1")

		out, stderr := s.run(model.ExitDrift, "run", "--on-finish", onFinish)
		runID := extractRunID(t, out)
		contains(t, out, fmt.Sprintf("Run %s: failed [1/2: 01_first] (0/2 completed)", runID))
		contains(t, out, "Run dir: .reifu/runs/"+runID)
		contains(t, out, "Stopped at: 01_first (step: implement_commit / gate)")
		contains(t, out, fmt.Sprintf("Details: .reifu/runs/%s/01_first_implement.log (reifu logs --run %s --phase 01_first)", runID, runID))
		contains(t, stderr, "failed (exit code 1) after 0 fix attempts")
		contains(t, stderr, "warning: on-finish: exit status 5 (see .reifu/runs/"+runID+"/on_finish.log)")
		assertAbsent(t, "gate failure default output", out+"\n"+stderr,
			markerImplStdout, markerImplStderr, markerGateStdout, markerGateStderr,
			markerHookStdout, markerHookStderr, "warning: executing custom agent")

		// Full gate and hook outputs are preserved in the run directory and readable via `reifu logs`.
		implLog, _ := s.run(model.ExitOK, "logs", "--run", runID, "--phase", "01_first")
		contains(t, implLog, markerImplStdout)
		contains(t, implLog, markerGateStdout)
		contains(t, implLog, markerGateStderr)
		hookLog := s.read(".reifu/runs/" + runID + "/on_finish.log")
		contains(t, hookLog, markerHookStdout)
		contains(t, hookLog, markerHookStderr)
	})

	t.Run("pre-run errors omit run ID and save path", func(t *testing.T) {
		s, _ := runOutputCLI(t, false)
		for _, tc := range []struct {
			name string
			args []string
			want string
		}{
			{"unknown flag", []string{"run", "--unknown-output-flag"}, "flag provided but not defined"},
			{"verbose with stream-json", []string{"run", "--verbose", "--stream-json"}, "mutually exclusive"},
			{"missing phase", []string{"run", "--phase", "99_missing"}, "99_missing"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				out, stderr := s.run(model.ExitGeneral, tc.args...)
				if out != "" {
					t.Fatalf("expected empty stdout on pre-run error, got:\n%s", out)
				}
				contains(t, stderr, tc.want)
				assertAbsent(t, "pre-run stderr", stderr, "Run dir:", ".reifu/runs/", "reifu logs")
				missing(t, filepath.Join(s.root, ".reifu.run.json"))
			})
		}
	})
}

// T3 (spec 044): verifies every flag combination in the output table, including
// single-value JSON, NDJSON with logs and terminal event, --verbose, and --dry-run.
func TestRunOutputModes(t *testing.T) {
	t.Run("json default stderr", func(t *testing.T) {
		s, onFinish := runOutputCLI(t, false)
		out, stderr := s.run(model.ExitOK, "run", "--phase", "01_first", "--json", "--on-finish", onFinish)
		var state model.RunState
		parseCLIJSON(t, out, &state)
		if state.Summary().Status != model.PhaseCompleted || state.Summary().Completed != 1 {
			t.Fatalf("unexpected json state: %+v", state)
		}
		assertAbsent(t, "--json stderr", stderr,
			markerImplStdout, markerImplStderr, markerReviewStdout, markerReviewStderr,
			markerHookStdout, markerHookStderr, "warning: executing custom agent", "[1/1]")
		contains(t, s.read(state.RunDir+"/on_finish.log"), markerHookStdout)
	})

	t.Run("verbose", func(t *testing.T) {
		s, onFinish := runOutputCLI(t, false)
		out, stderr := s.run(model.ExitOK, "run", "--phase", "01_first", "--verbose", "--on-finish", onFinish)
		runID := extractRunID(t, out)
		contains(t, out, fmt.Sprintf("Run %s: completed (1/1 completed)", runID))
		contains(t, out, "Run dir: .reifu/runs/"+runID)
		assertAbsent(t, "--verbose stdout", out, markerImplStdout, markerReviewStdout, markerHookStdout)
		for _, want := range []string{
			"warning: executing custom agent",
			"[1/1]",
			markerImplStdout, markerImplStderr,
			markerReviewStdout, markerReviewStderr,
			markerHookStdout, markerHookStderr,
		} {
			contains(t, stderr, want)
		}
	})

	t.Run("verbose with json", func(t *testing.T) {
		s, onFinish := runOutputCLI(t, false)
		out, stderr := s.run(model.ExitOK, "run", "--phase", "01_first", "--verbose", "--json", "--on-finish", onFinish)
		var state model.RunState
		parseCLIJSON(t, out, &state)
		if state.Summary().Status != model.PhaseCompleted || state.Summary().Completed != 1 {
			t.Fatalf("unexpected --verbose --json state: %+v", state)
		}
		assertAbsent(t, "--verbose --json stdout", out, markerImplStdout, markerReviewStdout, markerHookStdout)
		for _, want := range []string{
			"warning: executing custom agent",
			markerImplStdout, markerImplStderr,
			markerReviewStdout, markerReviewStderr,
			markerHookStdout, markerHookStderr,
		} {
			contains(t, stderr, want)
		}
	})

	t.Run("stream-json keeps log and terminal events", func(t *testing.T) {
		s, onFinish := runOutputCLI(t, false)
		out, stderr := s.run(model.ExitOK, "run", "--phase", "01_first", "--stream-json", "--on-finish", onFinish)
		events := parseRunEvents(t, out)
		if len(events) == 0 {
			t.Fatal("expected NDJSON events")
		}
		var sawImplLog, sawReviewLog bool
		for _, ev := range events {
			if ev.Type == model.EventLog {
				if strings.Contains(ev.Text, markerImplStdout) {
					sawImplLog = true
				}
				if strings.Contains(ev.Text, markerReviewStdout) {
					sawReviewLog = true
				}
			}
		}
		if !sawImplLog || !sawReviewLog {
			t.Fatalf("stream-json missing log events (impl=%v review=%v):\n%s", sawImplLog, sawReviewLog, out)
		}
		last := events[len(events)-1]
		if last.Type != model.EventRunCompleted || last.Status != model.PhaseCompleted {
			t.Fatalf("unexpected terminal event: %+v", last)
		}
		contains(t, stderr, markerHookStdout)
		contains(t, stderr, markerHookStderr)
	})

	t.Run("verbose with stream-json rejected", func(t *testing.T) {
		s, _ := runOutputCLI(t, false)
		out, stderr := s.run(model.ExitGeneral, "run", "--verbose", "--stream-json")
		if out != "" {
			t.Fatalf("expected empty stdout, got %q", out)
		}
		contains(t, stderr, "--verbose and --stream-json are mutually exclusive")
	})

	t.Run("dry-run plans preserved", func(t *testing.T) {
		s, _ := runOutputCLI(t, true)
		out, stderr := s.run(model.ExitOK, "run", "--dry-run")
		contains(t, out, "Agent builder:")
		contains(t, out, "Reviewer checker:")
		contains(t, out, "Step timeout:")
		contains(t, out, "Gate:")
		contains(t, out, "01_first")
		if stderr != "" {
			t.Fatalf("unexpected dry-run stderr: %q", stderr)
		}

		jsonOut, _ := s.run(model.ExitOK, "run", "--dry-run", "--json")
		var plan runner.Plan
		parseCLIJSON(t, jsonOut, &plan)
		if plan.Agent.Name != "builder" || plan.Reviewer == nil || plan.Reviewer.Name != "checker" || len(plan.State.Phases) != 2 {
			t.Fatalf("unexpected dry-run json plan: %+v", plan)
		}

		streamOut, _ := s.run(model.ExitOK, "run", "--dry-run", "--stream-json")
		events := parseRunEvents(t, streamOut)
		if len(events) == 0 || events[len(events)-1].Type != model.EventRunPlan {
			t.Fatalf("unexpected dry-run stream-json events: %+v", events)
		}
		missing(t, filepath.Join(s.root, ".reifu.run.json"))
	})

	t.Run("help documents output modes and logs", func(t *testing.T) {
		s, _ := runOutputCLI(t, false)
		out, stderr := s.run(model.ExitOK, "run", "--help")
		if stderr != "" {
			t.Fatalf("unexpected help stderr: %q", stderr)
		}
		for _, want := range []string{"-verbose", "Default output", "reifu logs --run <id> --phase <name>"} {
			contains(t, out, want)
		}
	})
}
