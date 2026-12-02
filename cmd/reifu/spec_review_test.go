package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/withnic/reifu/internal/app"
	"github.com/withnic/reifu/internal/model"
)

const firstReviewSpec = "docs/specs/001_initial.md"
const secondReviewSpec = "docs/specs/002_cache.md"

func TestSpecReviewAgentProcess(t *testing.T) {
	if os.Getenv("REIFU_CLI_TEST_SPEC_REVIEW") != "1" {
		return
	}
	if _, err := io.Copy(io.Discard, os.Stdin); err != nil {
		t.Fatal(err)
	}
	switch os.Args[len(os.Args)-1] {
	case "fix":
		if err := os.WriteFile(firstReviewSpec, []byte("# Revised initial design\n"), 0644); err != nil {
			t.Fatal(err)
		}
	case "review":
		body, err := os.ReadFile(firstReviewSpec)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(body), "Revised") {
			fmt.Println("REIFU_REVIEW: pass")
		} else {
			fmt.Println("Clarify the initial design.\nREIFU_REVIEW: fail")
		}
	case "wait":
		interrupt := make(chan os.Signal, 1)
		signal.Notify(interrupt, os.Interrupt)
		<-interrupt
	}
	os.Exit(0)
}

func specReviewCLI(t *testing.T) cliTest {
	t.Helper()
	s := phaseCLI(t)
	s.cacheDir = t.TempDir()
	s.homeDir = t.TempDir()
	t.Setenv("REIFU_CLI_TEST_SPEC_REVIEW", "1")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	agents := make(map[string][]string)
	for _, role := range []string{"fix", "review", "wait"} {
		agents[role] = []string{exe, "-test.run=^TestSpecReviewAgentProcess$", "--", role}
	}
	config, err := json.Marshal(model.ReifuConfig{
		Version: 1, Project: model.ProjectMeta{Preset: "minimal"},
		Runner: model.RunnerConfig{Agent: "fix", Reviewer: "review", Agents: agents},
	})
	if err != nil {
		t.Fatal(err)
	}
	s.write(".reifu.jsonc", string(config)+"\n")
	s.write(".gitignore", ".reifu/\n")
	for _, dir := range []string{"docs/specs", "docs/design"} {
		if err := os.MkdirAll(filepath.Join(s.root, dir), 0755); err != nil {
			t.Fatal(err)
		}
	}
	s.write(firstReviewSpec, "# Initial design\n")
	s.write(secondReviewSpec, "# Cache\n")
	s.write("docs/design/01_overview.md", "# Overview\n")
	s.write("prompts/phases/01_first.md", "Implement "+firstReviewSpec+"\n")
	s.write("prompts/phases/02_second.md", "Implement "+secondReviewSpec+"\n")
	s.git("add", ".")
	s.git("commit", "-qm", "prepare specifications")
	return s
}

func runSpecReviewCLI(s cliTest, input io.Reader, want model.ExitCode, args ...string) (string, string) {
	s.t.Helper()
	var stdout, stderr bytes.Buffer
	cli := app.CLI{Stdin: input, Stdout: &stdout, Stderr: &stderr, WorkDir: s.root, HomeDir: s.homeDir, CacheDir: s.cacheDir}
	if got := cli.Run(args); got != want {
		s.t.Fatalf("%q exited %d, want %d\nstdout: %s\nstderr: %s", args, got, want, &stdout, &stderr)
	}
	return stdout.String(), stderr.String()
}

func specReviewEvents(t *testing.T, out string, terminal model.SpecReviewEventType) []model.SpecReviewEvent {
	t.Helper()
	if !strings.HasSuffix(out, "\n") {
		t.Fatalf("expected LF-terminated NDJSON, got %q", out)
	}
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	events := make([]model.SpecReviewEvent, len(lines))
	for i, line := range lines {
		event := &events[i]
		parseCLIJSON(t, line, event)
		if event.SchemaVersion != 1 || event.Timestamp.IsZero() || event.Type == "" || event.ElapsedMS < 0 {
			t.Fatalf("invalid event envelope: %+v", event)
		}
		switch event.Type {
		case model.EventSpecReviewPlan, model.EventSpecReviewCompleted, model.EventSpecReviewFailed:
			if i != len(lines)-1 {
				t.Fatalf("unexpected terminal event: %s in %s", event.Type, out)
			}
		}
	}
	if got := events[len(events)-1].Type; got != terminal {
		t.Fatalf("last event = %s, want %s", got, terminal)
	}
	return events
}

func TestSpecReviewInitialCLI(t *testing.T) {
	s := specReviewCLI(t)
	out, _ := runSpecReviewCLI(s, nil, model.ExitOK, "spec", "review", "--dry-run", "--json", s.root)
	var plan model.SpecReviewPlan
	parseCLIJSON(t, out, &plan)
	if !slices.Equal(plan.Phases, []string{"01_first", "02_second"}) ||
		!slices.Equal(plan.Specs, []string{firstReviewSpec, secondReviewSpec}) ||
		!slices.Equal(plan.DesignDocs, []string{"docs/design/01_overview.md"}) {
		t.Fatalf("unexpected plan: %+v", plan)
	}
	if _, err := os.Stat(filepath.Join(s.root, ".reifu")); !os.IsNotExist(err) {
		t.Fatalf("dry-run wrote runtime files: %v", err)
	}
	before := s.git("rev-parse", "HEAD")
	out, _ = runSpecReviewCLI(s, nil, model.ExitOK, "spec", "review", "--json")
	var record model.SpecReviewRecord
	parseCLIJSON(t, out, &record)
	if record.Status != model.SpecReviewCompleted || record.ReviewAttempts != 1 || record.ReviewVerdict != "pass" {
		t.Fatalf("unexpected record: %+v", record)
	}
	if head := s.git("rev-parse", "--short", "HEAD"); record.Commit != head || strings.HasPrefix(before, head) {
		t.Fatalf("commit = %q, HEAD = %q, initial = %q", record.Commit, head, before)
	}
	contains(t, s.git("show", "HEAD:"+firstReviewSpec), "Revised initial design")
	report, err := os.ReadFile(filepath.Join(s.root, filepath.FromSlash(record.ReviewReport)))
	if err != nil {
		t.Fatal(err)
	}
	contains(t, string(report), "Review 1 — fail")
	contains(t, string(report), "Review 2 — pass")
	out, _ = runSpecReviewCLI(s, nil, model.ExitOK, "spec", "review", "--stream-json")
	events := specReviewEvents(t, out, model.EventSpecReviewCompleted)
	last := events[len(events)-1]
	if events[0].Type != model.EventSpecReviewStarted || last.Record == nil ||
		last.Record.ReviewAttempts != 0 || last.Record.Commit != "" {
		t.Fatalf("unexpected start or completion: %+v, %+v", events[0], last)
	}
}

func TestSpecReviewPendingAndFiltersCLI(t *testing.T) {
	s := specReviewCLI(t)
	runSpecReviewCLI(s, nil, model.ExitOK, "phase", "mark", "01_first")
	out, _ := runSpecReviewCLI(s, nil, model.ExitOK, "spec", "review", "--dry-run", "--stream-json")
	events := specReviewEvents(t, out, model.EventSpecReviewPlan)
	plan := events[0].Plan
	if len(events) != 1 || plan == nil || !slices.Equal(plan.Phases, []string{"02_second"}) ||
		!slices.Equal(plan.Specs, []string{secondReviewSpec}) {
		t.Fatalf("unexpected plan: %+v", plan)
	}

	out, _ = runSpecReviewCLI(s, nil, model.ExitOK, "spec", "review", "--dry-run", "--json",
		"--phase", "01_first.md,02_second", "--phase", "01_first", "--spec", secondReviewSpec+","+secondReviewSpec,
		"--spec", secondReviewSpec, "--fix", "--no-commit", "--timeout", "0", "--review-retries", "0", "--notify",
		"--reviewer", "review")
	var filtered model.SpecReviewPlan
	parseCLIJSON(t, out, &filtered)
	if !slices.Equal(filtered.Phases, []string{"01_first", "02_second"}) ||
		!slices.Equal(filtered.Specs, []string{secondReviewSpec}) || !filtered.ReviewFix || !filtered.NoCommit ||
		filtered.Timeout != "0s" || filtered.ReviewRetries != 0 || filtered.Notify != model.NotifyEnd ||
		filtered.Reviewer != "review" {
		t.Fatalf("unexpected filtered plan: %+v", filtered)
	}
	runSpecReviewCLI(s, nil, model.ExitOK, "phase", "mark", "02_second")
	out, _ = runSpecReviewCLI(s, nil, model.ExitGeneral, "spec", "review", "--dry-run", "--stream-json")
	events = specReviewEvents(t, out, model.EventSpecReviewFailed)
	if len(events) != 1 {
		t.Fatalf("expected one preflight failure event: %s", out)
	}
	contains(t, events[0].Error, "未完了のフェーズがありません")
	out, _ = runSpecReviewCLI(s, nil, model.ExitOK, "spec", "review", "--dry-run", "--spec", secondReviewSpec)
	contains(t, out, secondReviewSpec)
}

func TestSpecReviewErrorsAndCancelCLI(t *testing.T) {
	s := specReviewCLI(t)
	for _, args := range [][]string{
		{"--json", "--stream-json"},
		{"--dry-run", "--phase", "../01_first"},
		{"--dry-run", "--spec", "docs/specs/../specs/001_initial.md"},
		{"--dry-run", s.homeDir},
	} {
		out, errOut := runSpecReviewCLI(s, nil, model.ExitGeneral, append([]string{"spec", "review"}, args...)...)
		if out != "" || errOut == "" {
			t.Fatalf("unexpected error output for %q: %q, %q", args, out, errOut)
		}
	}
	out, _ := runSpecReviewCLI(s, nil, model.ExitDrift, "spec", "review", "--json", "--review-retries", "0")
	var record model.SpecReviewRecord
	parseCLIJSON(t, out, &record)
	if record.ReviewAttempts != 0 || record.ReviewVerdict != "fail" || record.Commit != "" {
		t.Fatalf("unexpected rejected review: %+v", record)
	}
	s.write(secondReviewSpec, "# Updated cache design\n")
	runSpecReviewCLI(s, nil, model.ExitGeneral, "spec", "review", "--dry-run")
	out, _ = runSpecReviewCLI(s, nil, model.ExitOK, "spec", "review", "--dry-run", "--allow-dirty",
		"--agent", "fix", "--fix=false")
	contains(t, out, "Revision agent: fix")

	out, _ = runSpecReviewCLI(s, strings.NewReader(""), model.ExitDrift, "spec", "review", "--stream-json",
		"--cancel-on-stdin-eof", "--reviewer", "wait", "--review-retries", "0", "--allow-dirty")
	events := specReviewEvents(t, out, model.EventSpecReviewFailed)
	contains(t, events[len(events)-1].Error, "cancel")
}

func TestSpecReviewHelpCLI(t *testing.T) {
	s := cliTest{t: t}
	for _, args := range [][]string{{"help"}, {"help", "spec"}, {"help", "spec", "review"}, {"spec"}, {"spec", "--help"}} {
		out, _ := runSpecReviewCLI(s, nil, model.ExitOK, args...)
		contains(t, out, "spec review")
		if len(args) == 3 {
			for _, flag := range []string{"phase", "spec", "fix", "dry-run", "stream-json", "cancel-on-stdin-eof"} {
				contains(t, out, "-"+flag)
			}
		}
	}
}
