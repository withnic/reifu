package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/withnic/reifu/internal/app"
	"github.com/withnic/reifu/internal/fsx"
	"github.com/withnic/reifu/internal/jsonc"
	"github.com/withnic/reifu/internal/model"
	"github.com/withnic/reifu/internal/runner"
	"github.com/withnic/reifu/internal/template"
)

type cliTest struct {
	t                               *testing.T
	root, presets, workDir, homeDir string
	// cacheDir holds agent-limits.json; empty uses the shared test folder.
	cacheDir string
}

// testCacheDir keeps CLI tests away from the user's agent-limits.json.
var testCacheDir string

// testHomeDir keeps CLI tests away from the user's agent trust records (spec 018).
var testHomeDir string

func (s cliTest) run(want model.ExitCode, args ...string) (string, string) {
	s.t.Helper()
	var stdout, stderr bytes.Buffer
	cacheDir := s.cacheDir
	if cacheDir == "" {
		cacheDir = testCacheDir
	}
	homeDir := s.homeDir
	if homeDir == "" {
		homeDir = testHomeDir
	}
	cli := app.CLI{Stdout: &stdout, Stderr: &stderr, Presets: template.Presets{Dir: s.presets}, WorkDir: s.workDir, HomeDir: homeDir, CacheDir: cacheDir}
	if got := cli.Run(args); got != want {
		s.t.Fatalf("reifu %q exited %d, want %d\nstdout: %s\nstderr: %s", args, got, want, &stdout, &stderr)
	}
	return stdout.String(), stderr.String()
}

func (s cliTest) read(name string) string {
	s.t.Helper()
	data, err := os.ReadFile(filepath.Join(s.root, name))
	if err != nil {
		s.t.Fatal(err)
	}
	return string(data)
}

func (s cliTest) write(name, contents string) {
	s.t.Helper()
	if err := os.WriteFile(filepath.Join(s.root, name), []byte(contents), 0644); err != nil {
		s.t.Fatal(err)
	}
}

func (s cliTest) remove(name string) {
	s.t.Helper()
	if err := os.Remove(filepath.Join(s.root, name)); err != nil {
		s.t.Fatal(err)
	}
}

// legacyLayout turns a project made by reifu new into the layout used before
// spec 032: AGENTS.md holds the shared rules and links.targets links
// CLAUDE.md and GEMINI.md to it. Callers run reifu link (and sync) afterwards.
func (s cliTest) legacyLayout() {
	s.t.Helper()
	s.write("AGENTS.md", strings.Replace(s.read("CORE.md"), "# CORE.md — ", "# AGENTS.md — ", 1))
	for _, name := range []string{"CORE.md", "CLAUDE.md", "GEMINI.md", "docs/agents/agy.md"} {
		s.remove(name)
	}
	master := s.read(".reifu.jsonc")
	for old, next := range map[string]string{
		`,"gemini_context_file":"GEMINI.md"`: "",
		`"targets":[]}`:                      `"targets":["CLAUDE.md","GEMINI.md"]}`,
	} {
		if !strings.Contains(master, old) {
			s.t.Fatalf("legacy layout: %q not in .reifu.jsonc:\n%s", old, master)
		}
		master = strings.Replace(master, old, next, 1)
	}
	s.write(".reifu.jsonc", master)
}

func contains(t *testing.T, got, want string) {
	t.Helper()
	if !strings.Contains(got, want) {
		t.Fatalf("missing %q in %q", want, got)
	}
}

func sameFile(t *testing.T, a, b string) bool {
	t.Helper()
	ai, err := os.Stat(a)
	if err != nil {
		t.Fatal(err)
	}
	bi, err := os.Stat(b)
	if err != nil {
		t.Fatal(err)
	}
	return os.SameFile(ai, bi)
}

func missing(t *testing.T, file string) {
	t.Helper()
	if _, err := os.Lstat(file); !os.IsNotExist(err) {
		t.Fatalf("%s should be absent, stat error: %v", file, err)
	}
}

func TestPhaseAgentProcess(t *testing.T) {
	if os.Getenv("REIFU_CLI_TEST_AGENT") != "1" {
		return
	}
	if os.Getenv("REIFU_CLI_TEST_CHECK_FINISH_ENV") == "1" {
		if _, exists := os.LookupEnv("REIFU_ON_FINISH"); exists {
			t.Fatal("REIFU_ON_FINISH leaked to agent")
		}
	}
	if os.Getenv("REIFU_CLI_TEST_BLOCK") == "1" {
		if err := os.WriteFile("BLOCKED_REPORT.md", []byte("blocked by fake agent\n"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	if os.Getenv("REIFU_CLI_TEST_AGY_DENIED") == "1" {
		fmt.Fprintln(os.Stdout, `{"event":"init","conversation_id":"cli-1","init":{"cwd":"."}}`)
		fmt.Fprintln(os.Stdout, `{"event":"step_update","step_update":{"step_index":1,"state":"ERROR","step_type":"tool","tool_name":"run_command","tool_info":{"name":"run_command","parameters":{"CommandLine":"go test ./..."},"error":{"type":"TOOL_ERROR","message":"permission check failed for unsandboxed \"go test ./...\": user denied permission to run command:\ngo test ./..."}}}}`)
		fmt.Fprintln(os.Stdout, `{"event":"result","result":{"conversation_id":"cli-1","status":"SUCCESS","response":"","num_turns":1,"denied_actions":[{"action":"command","display_name":"Bash"},{"action":"read_file","display_name":"Read file"}]}}`)
		os.Exit(0)
	}
	prompt, err := io.ReadAll(os.Stdin)
	if err != nil {
		t.Fatal(err)
	}
	role := os.Args[len(os.Args)-2]
	phase := "01_first"
	for _, name := range []string{
		"02_second", "03_third", "04_fourth", "05_fifth", "05_failed_then_marked",
		"01_p1", "02_p2", "03_p3", "04_p4", "05_p5",
		"06_p6", "07_p7", "08_p8", "09_p9", "10_p10",
	} {
		if strings.Contains(string(prompt), name) {
			phase = name
			break
		}
	}
	if os.Getenv("REIFU_CLI_TEST_WAIT") == "1" {
		fmt.Fprintln(os.Stdout, "<agent-ready>")
		time.Sleep(20 * time.Second)
	}
	if err := os.WriteFile(role+"-"+phase+".txt", []byte("agent change\n"), 0644); err != nil {
		t.Fatal(err)
	}
	switch scenario := os.Getenv("REIFU_CLI_TEST_SCAN_WRITE"); {
	case scenario == role, scenario == "no-commit" && role == "implement":
		if err := os.WriteFile("personal.txt", []byte(testScanKey()+"\n"), 0644); err != nil {
			t.Fatal(err)
		}
	case scenario == "warning" && role == "implement":
		if err := os.WriteFile("personal.txt", []byte("name"+"@mail.project.dev\n"), 0644); err != nil {
			t.Fatal(err)
		}
	case scenario == "config" && role == "implement":
		cfg, err := os.ReadFile(".reifu.jsonc")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(".reifu.jsonc", []byte(scanAllowConfig(t, string(cfg))), 0644); err != nil {
			t.Fatal(err)
		}
	}
	fmt.Printf("mock %s %s\n", role, phase)
	if role == "review" {
		verdict := os.Getenv("REIFU_CLI_TEST_VERDICT")
		if verdict == "" {
			verdict = "REIFU_REVIEW: pass"
		}
		fmt.Println(verdict)
	}
	if fail := os.Getenv("REIFU_CLI_TEST_FAIL_REVIEW"); role == "review" && (fail == "1" || fail == phase) {
		os.Exit(7)
	}
	if os.Getenv("REIFU_CLI_TEST_SELF_COMMIT") == "1" {
		cmd := exec.Command("git", "add", "--", role+"-"+phase+".txt")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git add: %s: %v", out, err)
		}
		cmd = exec.Command("git", "commit", "-m", role+" "+phase)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git commit: %s: %v", out, err)
		}
	}
	os.Exit(0)
}

// skipMedium skips a Medium test (spec 043 §2.12): one that starts a child
// process (Git, the agents built from this test binary, a shell).
func skipMedium(t *testing.T) {
	t.Helper()
	if testing.Short() {
		t.Skip("medium: starts processes")
	}
}

// phaseCLI prepares a Git repository and helper agents, so every test that
// uses it is Medium.
func phaseCLI(t *testing.T) cliTest {
	t.Helper()
	skipMedium(t)
	t.Setenv("CODEX_HOME", t.TempDir())
	t.Setenv("REIFU_CLI_TEST_AGENT", "1")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root := t.TempDir()
	s := cliTest{t: t, root: root, workDir: root}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	emptyAfterRun := model.CommandList{}
	cfg, err := json.Marshal(model.ReifuConfig{Version: 1, Project: model.ProjectMeta{Preset: "minimal"}, Runner: model.RunnerConfig{
		Implementer: "builder", Reviewer: "checker", Review: true,
		Agents: map[string][]string{
			"builder": {exe, "-test.run=^TestPhaseAgentProcess$", "--", "implement", "agent"},
			"checker": {exe, "-test.run=^TestPhaseAgentProcess$", "--", "review", "agent"},
		},
		Hooks: &model.RunnerHooksConfig{AfterRun: &emptyAfterRun},
	}})
	if err != nil {
		t.Fatal(err)
	}
	s.write(".reifu.jsonc", string(cfg)+"\n")
	if err := os.MkdirAll(filepath.Join(root, "prompts", "phases"), 0755); err != nil {
		t.Fatal(err)
	}
	s.write("prompts/phases/02_second.md", "Implement 02_second\n")
	s.write("prompts/phases/01_first.md", "Implement 01_first\n")
	s.write("prompts/review.md", "Review this phase\n")
	s.git("init", "-q")
	s.git("config", "user.name", "Reifu Test")
	s.git("config", "user.email", "reifu@example.invalid")
	s.git("add", ".")
	s.git("commit", "-qm", "initial")
	return s
}

func (s cliTest) git(args ...string) string {
	s.t.Helper()
	skipMedium(s.t)
	cmd := exec.Command("git", args...)
	cmd.Dir = s.root
	out, err := cmd.CombinedOutput()
	if err != nil {
		s.t.Fatalf("git %q: %s: %v", args, out, err)
	}
	return strings.TrimSpace(string(out))
}

func parseCLIJSON(t *testing.T, out string, value any) {
	t.Helper()
	decoder := json.NewDecoder(strings.NewReader(out))
	if err := decoder.Decode(value); err != nil {
		t.Fatalf("invalid JSON %q: %v", out, err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		t.Fatalf("extra output after JSON in %q: %v", out, err)
	}
}

func parseRunEvents(t *testing.T, stdout string) []model.RunEvent {
	t.Helper()
	if !strings.HasSuffix(stdout, "\n") || strings.ContainsRune(stdout, '\r') {
		t.Fatalf("expected LF-terminated NDJSON, got %q", stdout)
	}
	var events []model.RunEvent
	for _, line := range strings.Split(strings.TrimSuffix(stdout, "\n"), "\n") {
		var event model.RunEvent
		if err := json.Unmarshal([]byte(line), &event); err != nil || event.Type == "" || event.SchemaVersion != 1 || event.Timestamp.IsZero() {
			t.Fatalf("invalid NDJSON event %q: %v", line, err)
		}
		events = append(events, event)
	}
	return events
}

func TestRunStreamJSONCLI(t *testing.T) {
	t.Run("exclusive", func(t *testing.T) {
		s := phaseCLI(t)
		stdout, stderr := s.run(model.ExitGeneral, "run", "--stream-json", "--json")
		if stdout != "" {
			t.Fatalf("unexpected stdout: %q", stdout)
		}
		contains(t, stderr, "mutually exclusive")
	})
	t.Run("plan", func(t *testing.T) {
		s := phaseCLI(t)
		stdout, stderr := s.run(model.ExitOK, "run", "--stream-json", "--dry-run")
		events := parseRunEvents(t, stdout)
		if len(events) != 1 || events[0].Type != model.EventRunPlan || events[0].Plan == nil || stderr != "" {
			t.Fatalf("stdout=%q stderr=%q", stdout, stderr)
		}
		missing(t, filepath.Join(s.root, ".reifu"))
	})
	t.Run("immediate EOF without opt-in", func(t *testing.T) {
		s := phaseCLI(t)
		var stdout, stderr bytes.Buffer
		cli := app.CLI{WorkDir: s.root, Stdin: strings.NewReader(""), Stdout: &stdout, Stderr: &stderr, CacheDir: testCacheDir}
		if code := cli.Run([]string{"run", "--stream-json", "--no-review", "--no-commit"}); code != model.ExitOK || stderr.Len() != 0 {
			t.Fatalf("exit=%d stderr=%q", code, &stderr)
		}
		events := parseRunEvents(t, stdout.String())
		if events[0].Type != model.EventRunStarted || events[len(events)-1].Type != model.EventRunCompleted {
			t.Fatalf("unexpected event boundaries: %s", &stdout)
		}
		var logs strings.Builder
		for _, event := range events {
			if event.Type == model.EventLog {
				logs.WriteString(event.Text)
			}
		}
		contains(t, logs.String(), "mock implement 01_first\n")
		contains(t, logs.String(), "mock implement 02_second\n")
	})
	t.Run("preflight", func(t *testing.T) {
		s := phaseCLI(t)
		s.remove(".reifu.jsonc")
		stdout, _ := s.run(model.ExitGeneral, "run", "--stream-json")
		events := parseRunEvents(t, stdout)
		if len(events) != 1 || events[0].Type != model.EventRunFailed || events[0].Status != model.PhaseFailed || events[0].Error == "" {
			t.Fatalf("stdout=%q", stdout)
		}
		s.write("BLOCKED_REPORT.md", "blocked\n")
		stdout, _ = s.run(model.ExitDrift, "run", "--stream-json")
		events = parseRunEvents(t, stdout)
		if len(events) != 1 || events[0].Type != model.EventRunFailed || events[0].Status != model.PhaseBlocked {
			t.Fatalf("stdout=%q", stdout)
		}
	})
}

func TestRunCancelOnStdinEOFCLI(t *testing.T) {
	s := phaseCLI(t)
	t.Setenv("REIFU_CLI_TEST_WAIT", "1")
	stdin, input := io.Pipe()
	defer stdin.Close()
	defer input.Close()
	output, stdout := io.Pipe()
	defer output.Close()
	var stderr bytes.Buffer
	cli := app.CLI{WorkDir: s.root, Stdin: stdin, Stdout: stdout, Stderr: &stderr}
	done := make(chan model.ExitCode, 1)
	go func() {
		done <- cli.Run([]string{"run", "--stream-json", "--cancel-on-stdin-eof", "--no-review", "--no-commit", "--timeout=10s"})
		stdout.Close()
	}()
	var all strings.Builder
	var ready bool
	scanner := bufio.NewScanner(output)
	for scanner.Scan() {
		line := scanner.Text()
		all.WriteString(line + "\n")
		if strings.Contains(line, "<agent-ready>") {
			ready = true
			if err := input.Close(); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	if code := <-done; code != model.ExitDrift || !ready {
		t.Fatalf("exit=%d ready=%v stderr=%q", code, ready, &stderr)
	}
	events := parseRunEvents(t, all.String())
	if len(events) < 2 || events[len(events)-2].Type != model.EventPhaseFailed {
		t.Fatalf("missing phase failure: %s", all.String())
	}
	var terminals int
	for _, event := range events {
		if event.Type == model.EventRunFailed || event.Type == model.EventRunCompleted {
			terminals++
		}
	}
	if terminals != 1 {
		t.Fatalf("expected exactly one terminal event, got %d: %s", terminals, all.String())
	}
	last := events[len(events)-1]
	if last.Type != model.EventRunFailed || last.Status != model.PhaseFailed || last.State == nil {
		t.Fatalf("terminal event: %+v", last)
	}
	contains(t, last.Error, "context canceled")
	saved, err := runner.LoadRun(s.root, "")
	if err != nil || saved.RunID != last.RunID || saved.Phases[0].Status != model.PhaseFailed || saved.Phases[0].ResumeStep != "implement" {
		t.Fatalf("checkpoint=%+v err=%v", saved, err)
	}
	missing(t, filepath.Join(s.root, "implement-01_first.txt"))
}

func TestPhaseRunAndLogsCLI(t *testing.T) {
	s := phaseCLI(t)
	head := s.git("rev-parse", "HEAD")
	out, stderr := s.run(0, "run", "--dry-run", "--json")
	var plan runner.Plan
	parseCLIJSON(t, out, &plan)
	if len(plan.State.Phases) != 2 || plan.State.Phases[0].Name != "01_first" ||
		plan.Agent.Name != "builder" || plan.Reviewer == nil || plan.Reviewer.Name != "checker" || stderr != "" {
		t.Fatalf("unexpected plan: %+v, stderr: %q", plan, stderr)
	}
	if gotHead, status := s.git("rev-parse", "HEAD"), s.git("status", "--porcelain"); gotHead != head || status != "" {
		t.Fatalf("dry run changed the Git worktree or HEAD: head %q (want %q), status %q", gotHead, head, status)
	}
	missing(t, filepath.Join(s.root, ".reifu"))
	missing(t, filepath.Join(s.root, ".reifu.run.json"))
	out, _ = s.run(0, "run", "--dry-run", "--json", "--from", "02_second", "--no-review", "--no-commit", "--timeout", "0")
	plan = runner.Plan{}
	parseCLIJSON(t, out, &plan)
	if len(plan.State.Phases) != 1 || plan.State.Phases[0].Name != "02_second" || plan.Reviewer != nil || !plan.State.NoCommit {
		t.Fatalf("unexpected selected plan: %+v", plan)
	}

	s.write("dirty.txt", "preexisting change\n")
	_, stderr = s.run(1, "run")
	contains(t, stderr, "uncommitted changes")
	missing(t, filepath.Join(s.root, ".reifu.run.json"))
	out, stderr = s.run(0, "run", "--allow-dirty", "--json", "--verbose", "--implementer", "builder", "--reviewer", "checker", s.root)
	var state model.RunState
	parseCLIJSON(t, out, &state)
	if state.Summary().Completed != 2 {
		t.Fatalf("unexpected state: %+v", state)
	}
	for _, phase := range state.Phases {
		if phase.ImplementCommit == "" || phase.ReviewCommit == "" {
			t.Fatalf("missing commits: %+v", phase)
		}
		contains(t, stderr, "mock implement "+phase.Name)
		contains(t, stderr, "mock review "+phase.Name)
	}
	contains(t, stderr, "warning: executing custom agent")
	contains(t, stderr, "[2/2]")
	want := "feat(phase): complete 01_first\nfix(review): address review for 01_first\nfeat(phase): complete 02_second\nfix(review): address review for 02_second"
	if got := s.git("log", "--reverse", "--format=%s", head+"..HEAD"); got != want {
		t.Fatalf("unexpected commits: %q", got)
	}
	if got := s.git("log", "--all", "--format=%H", "--", ".reifu", ".reifu.run.json"); got != "" {
		t.Fatalf("runtime files committed: %s", got)
	}
	out, _ = s.run(model.ExitOK, "status", "--json")
	var status model.StatusReport
	parseCLIJSON(t, out, &status)
	if status.Runner == nil || status.Runner.LatestRun == nil || *status.Runner.LatestRun != state.Summary() {
		t.Fatalf("status did not report latest run: %+v", status.Runner)
	}
	checkpoint := s.read(".reifu.run.json")
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{}, "completed (2/2 completed)"},
		{[]string{"--list"}, "COMPLETED"},
		{[]string{"--review"}, "mock review 02_second"},
		{[]string{"--run", state.RunID, "--review", "--phase", "01_first"}, "mock review 01_first"},
		{[]string{"--phase", "01_first"}, "mock implement 01_first"},
		{[]string{"-f"}, "mock implement 02_second"},
		{[]string{"--follow", "--phase", "01_first"}, "mock implement 01_first"},
	} {
		out, stderr = s.run(0, append([]string{"logs"}, tc.args...)...)
		contains(t, out, tc.want)
		if stderr != "" {
			t.Fatalf("logs %v wrote stderr: %q", tc.args, stderr)
		}
	}
	var summaries []model.RunSummary
	out, _ = s.run(0, "logs", "--list", "--json")
	parseCLIJSON(t, out, &summaries)
	if len(summaries) != 1 || summaries[0] != state.Summary() {
		t.Fatalf("unexpected history: %+v", summaries)
	}
	out, _ = s.run(0, "logs", "--json")
	var saved model.RunState
	parseCLIJSON(t, out, &saved)
	if saved.RunID != state.RunID || saved.Summary() != state.Summary() {
		t.Fatalf("unexpected logs state: %+v", saved)
	}
	if s.read(".reifu.run.json") != checkpoint {
		t.Fatal("logs changed checkpoint")
	}
	missing(t, filepath.Join(s.root, ".reifu", "run.lock"))

	// Non-JSON run prints a final summary to stdout without streaming child output; logs --review explains --no-review runs.
	out, stderr = s.run(0, "run", "--phase", "01_first", "--force", "--no-review", "--no-commit")
	contains(t, out, "completed (1/1 completed)")
	contains(t, out, "Run dir: ")
	contains(t, out, "01_first")
	if strings.Contains(stderr, "mock implement 01_first") {
		t.Fatalf("default run leaked child output to stderr: %q", stderr)
	}
	out, stderr = s.run(0, "logs", "--review")
	contains(t, out, "No review reports (run was executed with --no-review).")
	if stderr != "" {
		t.Fatalf("logs --review wrote stderr: %q", stderr)
	}
}

func TestPhaseResumeCLI(t *testing.T) {
	s := phaseCLI(t)
	t.Setenv("REIFU_CLI_TEST_FAIL_REVIEW", "1")
	out, _ := s.run(2, "run", "--json")
	var failed model.RunState
	parseCLIJSON(t, out, &failed)
	if failed.Phases[0].Status != model.PhaseFailed || failed.Phases[0].ResumeStep != "review" ||
		failed.Phases[1].Status != model.PhasePending {
		t.Fatalf("unexpected stopped state: %+v", failed)
	}
	for _, flag := range []string{"--no-review", "--no-commit"} {
		_, stderr := s.run(1, "run", "--resume", flag)
		contains(t, stderr, "resume cannot be combined")
	}
	s.write("user-changed.txt", "changed after the failure\n")
	_, stderr := s.run(1, "run", "--resume")
	contains(t, stderr, "--resume --allow-dirty")
	contains(t, stderr, "user-changed.txt")
	if err := os.Remove(filepath.Join(s.root, "user-changed.txt")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("REIFU_CLI_TEST_FAIL_REVIEW", "0")
	t.Setenv("REIFU_CLI_TEST_SELF_COMMIT", "1")
	out, _ = s.run(0, "run", "--resume", "--json")
	var resumed model.RunState
	parseCLIJSON(t, out, &resumed)
	if resumed.RunID != failed.RunID || resumed.Summary().Completed != 2 ||
		resumed.Phases[0].ImplementCommit != failed.Phases[0].ImplementCommit ||
		resumed.Phases[1].BaseCommit == "" || resumed.Phases[1].ReviewBase == "" ||
		resumed.Phases[1].ImplementCommit == "" || resumed.Phases[1].ReviewCommit == "" {
		t.Fatalf("unexpected resumed state: %+v", resumed)
	}
	contains(t, resumed.Phases[1].ImplementDiff, "implement-02_second.txt")
	contains(t, s.read(resumed.Phases[1].ReviewReport), "review-02_second.txt")
	// The agents commit their own changes, but each phase still gets a review
	// commit because it carries the phase ledger update (spec 007 §3.3):
	// initial, feat 01 (first run), agent review 01, fix 01, agent implement 02,
	// agent review 02, fix 02.
	if got := s.git("rev-list", "--count", "HEAD"); got != "7" {
		t.Fatalf("unexpected commit count: %s", got)
	}
	for _, name := range []string{"01_first", "02_second"} {
		sha := s.git("log", "-1", "--format=%H", "--grep", "^fix(review): address review for "+name+"$")
		if files := s.git("show", "--name-only", "--format=", sha); files != model.PhaseLedgerPath {
			t.Fatalf("review commit for %s should contain only the ledger, got %q", name, files)
		}
	}
}

func checkPendingPhases(t *testing.T, s cliTest, want ...string) {
	t.Helper()
	out, _ := s.run(model.ExitOK, "status", "--json")
	var status model.StatusReport
	parseCLIJSON(t, out, &status)
	if status.Runner == nil || status.Runner.PendingPhases == nil || !slices.Equal(status.Runner.PendingPhases, want) {
		t.Fatalf("want pending phases %v, got %s", want, out)
	}
}

func TestRunSkipCompletedCLI(t *testing.T) {
	s := phaseCLI(t)
	for _, name := range []string{"03_third", "04_fourth"} {
		s.write("prompts/phases/"+name+".md", "Implement "+name+"\n")
	}
	s.git("add", "prompts")
	s.git("commit", "-qm", "add phases")
	checkPendingPhases(t, s, "01_first", "02_second", "03_third", "04_fourth")

	out, stderr := s.run(model.ExitOK, "run", "--stream-json")
	if strings.Contains(stderr, "warning: could not read .reifu.run.json") {
		t.Fatalf("unexpected missing-checkpoint warning on initial run: %q", stderr)
	}
	events := parseRunEvents(t, out)
	var started []string
	for _, event := range events {
		if event.Type == model.EventPhaseStarted {
			started = append(started, event.Phase)
		}
	}
	if !slices.Equal(started, []string{"01_first", "02_second", "03_third", "04_fourth"}) {
		t.Fatalf("fallback executed %v", started)
	}
	prior := events[len(events)-1].State
	if prior == nil || prior.Summary().Completed != 4 {
		t.Fatalf("unexpected initial state: %+v", prior)
	}
	for _, phase := range prior.Phases {
		if phase.ImplementCommit == "" || phase.ReviewCommit == "" {
			t.Fatalf("missing initial commits: %+v", phase)
		}
	}
	// Seed command history using the same on-disk format as the agy runner.
	prior.Phases[0].CommandsLog = prior.RunDir + "/01_first_commands.json"
	s.write(prior.Phases[0].CommandsLog, `{"version":1,"phase":"01_first","commands":[]}`+"\n")
	data, err := json.Marshal(prior)
	if err != nil {
		t.Fatal(err)
	}
	checkpoint := string(data) + "\n"
	s.write(".reifu.run.json", checkpoint)
	checkPendingPhases(t, s)

	s.write("prompts/phases/05_fifth.md", "Implement 05_fifth\n")
	s.git("add", "prompts")
	s.git("commit", "-qm", "add fifth phase")
	checkPendingPhases(t, s, "05_fifth")
	out, _ = s.run(model.ExitOK, "run", "--dry-run", "--json")
	var plan model.RunPlan
	parseCLIJSON(t, out, &plan)
	if plan.State.Summary().Completed != 0 || plan.State.Summary().Total != 1 ||
		plan.State.Phases[0].Name != "05_fifth" || plan.State.Phases[0].Status != model.PhasePending || s.read(".reifu.run.json") != checkpoint {
		t.Fatalf("unexpected dry run: %s", out)
	}
	missing(t, filepath.Join(s.root, plan.State.RunDir))
	missing(t, filepath.Join(s.root, "implement-05_fifth.txt"))

	out, _ = s.run(model.ExitOK, "run", "--stream-json")
	events = parseRunEvents(t, out)
	begin, end := events[0], events[len(events)-1]
	if begin.Type != model.EventRunStarted || end.Type != model.EventRunCompleted || begin.State == nil || end.State == nil ||
		begin.State.Summary().Completed != 0 || begin.State.Summary().Total != 1 || begin.RunID == prior.RunID ||
		end.State.Summary().Completed != 1 || end.State.Summary().Total != 1 || end.RunID != begin.RunID {
		t.Fatalf("unexpected events: %s", out)
	}
	started = nil
	for _, event := range events {
		if event.Phase != "" && event.Phase != "05_fifth" {
			t.Fatalf("inherited phase emitted an event: %+v", event)
		}
		if event.Type == model.EventPhaseStarted {
			started = append(started, event.Phase)
		}
	}
	if !slices.Equal(started, []string{"05_fifth"}) {
		t.Fatalf("executed %v, want 05_fifth", started)
	}
	checkPendingPhases(t, s)
	out, _ = s.run(model.ExitOK, "logs", "--run", end.RunID)
	contains(t, out, "completed (1/1 completed)")
	contains(t, out, "05_fifth")
	if strings.Contains(out, "01_first") {
		t.Fatalf("skipped phase in run table: %s", out)
	}
	_, stderr = s.run(model.ExitGeneral, "logs", "--run", end.RunID, "--phase", "01_first")
	contains(t, stderr, "unknown phase")
	out, _ = s.run(model.ExitOK, "logs", "--run", prior.RunID, "--phase", "01_first")
	contains(t, out, "mock implement 01_first")
	out, _ = s.run(model.ExitOK, "logs", "--run", prior.RunID, "--review", "--phase", "01_first")
	contains(t, out, "mock review 01_first")
	commands, err := runner.ReadPhaseCommands(s.root, *prior, "01_first")
	if err != nil || commands.Phase != "01_first" {
		t.Fatalf("unexpected original commands: %+v, %v", commands, err)
	}
	summary := s.read(end.State.RunDir + "/summary.md")
	contains(t, summary, "05_fifth")
	if strings.Contains(summary, "01_first") {
		t.Fatalf("skipped phase in summary: %s", summary)
	}
	out, _ = s.run(model.ExitOK, "logs", "--list")
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, end.RunID) {
			contains(t, line, "1/1")
			break
		}
		if line == "" {
			t.Fatalf("missing run in logs --list: %s", out)
		}
	}
	out, _ = s.run(model.ExitOK, "status", "--json")
	var latest model.StatusReport
	parseCLIJSON(t, out, &latest)
	if latest.Runner == nil || latest.Runner.LatestRun == nil || latest.Runner.LatestRun.RunID != end.RunID ||
		latest.Runner.LatestRun.Completed != 1 || latest.Runner.LatestRun.Total != 1 {
		t.Fatalf("unexpected latest_run: %s", out)
	}

	// Verify an empty run after a case-only rename and without agent configuration.
	s.remove("prompts/phases/01_first.md")
	s.write("prompts/phases/01_FIRST.md", "Implement 01_FIRST\n")
	s.remove("prompts/review.md")
	s.remove(".reifu.jsonc")
	checkPendingPhases(t, s)
	out, stderr = s.run(model.ExitOK, "run", "--stream-json")
	contains(t, stderr, "実行するフェーズがない")
	events = parseRunEvents(t, out)
	if len(events) != 2 || events[0].Type != model.EventRunStarted || events[1].Type != model.EventRunCompleted ||
		events[1].State == nil || events[1].RunID == end.RunID || events[1].State.Summary().Status != model.PhaseCompleted {
		t.Fatalf("unexpected all-complete run: %s", out)
	}
	out, _ = s.run(model.ExitOK, "logs", "--json")
	var saved model.RunState
	parseCLIJSON(t, out, &saved)
	if saved.RunID != events[1].RunID || saved.Phases == nil || saved.Summary().Total != 0 || saved.Summary().Completed != 0 {
		t.Fatalf("unexpected saved run: %s", out)
	}
	s.run(model.ExitOK, "logs", "-f")
	checkPendingPhases(t, s)

	// With run history still in .reifu/runs/, removing or corrupting .reifu.run.json
	// still resolves completed phases from earlier snapshots.
	s.remove(".reifu.run.json")
	checkPendingPhases(t, s)
	s.write(".reifu.run.json", "{broken\n")
	out, stderr = s.run(model.ExitOK, "status", "--json")
	if stderr != "" {
		t.Fatalf("status wrote unexpected stderr on corrupt checkpoint: %q", stderr)
	}
	var status model.StatusReport
	parseCLIJSON(t, out, &status)
	if status.Runner == nil || len(status.Runner.PendingPhases) != 0 {
		t.Fatalf("corrupt checkpoint with valid history should keep all phases completed: %s", out)
	}
	out, stderr = s.run(model.ExitOK, "run", "--dry-run", "--json", "--implementer", "codex", "--no-review")
	contains(t, stderr, "warning: could not read .reifu.run.json")
	parseCLIJSON(t, out, &plan)
	if plan.State.Summary().Completed != 0 || plan.State.Summary().Total != 0 {
		t.Fatalf("corrupt checkpoint with valid history did not skip completed phases: %s", out)
	}

	// Without any run history the Git-tracked phase ledger still knows the
	// completed phases (spec 007 §3.2, e.g. after a fresh clone).
	if err := os.RemoveAll(filepath.Join(s.root, ".reifu", "runs")); err != nil {
		t.Fatal(err)
	}
	s.remove(".reifu.run.json")
	checkPendingPhases(t, s)

	// With no readable run history and no ledger, missing or corrupt checkpoint falls back to all phases.
	s.remove(model.PhaseLedgerPath)
	checkPendingPhases(t, s, "01_FIRST", "02_second", "03_third", "04_fourth", "05_fifth")
	s.write(".reifu.run.json", "{broken\n")
	checkPendingPhases(t, s, "01_FIRST", "02_second", "03_third", "04_fourth", "05_fifth")
	out, stderr = s.run(model.ExitOK, "run", "--dry-run", "--json", "--implementer", "codex", "--no-review")
	contains(t, stderr, "warning: could not read .reifu.run.json")
	parseCLIJSON(t, out, &plan)
	if plan.State.Summary().Completed != 0 || plan.State.Summary().Total != 5 {
		t.Fatalf("corrupt checkpoint did not fall back to all phases: %s", out)
	}
}

func TestRunSkipCompletedAcrossHistoryCLI(t *testing.T) {
	s := phaseCLI(t)
	s.remove("prompts/phases/01_first.md")
	s.remove("prompts/phases/02_second.md")
	for _, name := range []string{"01_p1", "02_p2", "03_p3", "04_p4", "05_p5"} {
		s.write("prompts/phases/"+name+".md", "Implement "+name+"\n")
	}
	s.git("add", "-A", "prompts")
	s.git("commit", "-qm", "add phases 01-05")

	// Run 1: complete 01..05.
	out, _ := s.run(model.ExitOK, "run", "--stream-json")
	events := parseRunEvents(t, out)
	run1 := events[len(events)-1].State
	if run1 == nil || run1.Summary().Completed != 5 || run1.Summary().Total != 5 {
		t.Fatalf("unexpected run 1 state: %+v", run1)
	}

	// Add 06..08 and run with --from 06_p6 so latest checkpoint only contains 06..08.
	for _, name := range []string{"06_p6", "07_p7", "08_p8"} {
		s.write("prompts/phases/"+name+".md", "Implement "+name+"\n")
	}
	s.git("add", "prompts")
	s.git("commit", "-qm", "add phases 06-08")
	out, _ = s.run(model.ExitOK, "run", "--from", "06_p6", "--stream-json")
	events = parseRunEvents(t, out)
	run2 := events[len(events)-1].State
	if run2 == nil || run2.Summary().Completed != 3 || run2.Summary().Total != 3 {
		t.Fatalf("unexpected run 2 state: %+v", run2)
	}

	// Add 09..10; pending_phases must be only [09_p9, 10_p10].
	for _, name := range []string{"09_p9", "10_p10"} {
		s.write("prompts/phases/"+name+".md", "Implement "+name+"\n")
	}
	s.git("add", "prompts")
	s.git("commit", "-qm", "add phases 09-10")
	out, stderr := s.run(model.ExitOK, "status", "--json")
	if stderr != "" {
		t.Fatalf("unexpected status stderr: %q", stderr)
	}
	var status model.StatusReport
	parseCLIJSON(t, out, &status)
	if status.Runner == nil || !slices.Equal(status.Runner.PendingPhases, []string{"09_p9", "10_p10"}) {
		t.Fatalf("want pending [09_p9 10_p10], got %s", out)
	}
	if status.Runner.LatestRun == nil || status.Runner.LatestRun.RunID != run2.RunID {
		t.Fatalf("want latest_run %s, got %s", run2.RunID, out)
	}

	// Default run must record and run only 09 and 10.
	out, _ = s.run(model.ExitOK, "run", "--stream-json")
	events = parseRunEvents(t, out)
	begin, end := events[0], events[len(events)-1]
	if begin.State == nil || end.State == nil ||
		begin.State.Summary().Completed != 0 || begin.State.Summary().Total != 2 ||
		end.State.Summary().Completed != 2 || end.State.Summary().Total != 2 {
		t.Fatalf("unexpected run 3 events: %s", out)
	}
	var started []string
	for _, ev := range events {
		if ev.Phase != "" && (ev.PhaseTotal != 2 || ev.PhaseIndex != slices.Index([]string{"09_p9", "10_p10"}, ev.Phase)+1 || ev.PhaseIndex == 0) {
			t.Fatalf("unexpected phase event counts: %+v", ev)
		}
		if ev.Type == model.EventPhaseStarted {
			started = append(started, ev.Phase)
		}
	}
	if !slices.Equal(started, []string{"09_p9", "10_p10"}) {
		t.Fatalf("executed %v, want [09_p9 10_p10]", started)
	}
	for i, name := range started {
		if begin.State.Phases[i].Name != name || end.State.Phases[i].Name != name {
			t.Fatalf("unexpected phase order: %s", out)
		}
	}
	checkPendingPhases(t, s)
	out, _ = s.run(model.ExitOK, "logs", "--run", run1.RunID, "--phase", "01_p1")
	contains(t, out, "mock implement 01_p1")
	out, _ = s.run(model.ExitOK, "logs", "--run", run2.RunID, "--phase", "06_p6")
	contains(t, out, "mock implement 06_p6")
}

func TestRunSkipCompletedHistoryOverridesAndCorruptCLI(t *testing.T) {
	s := phaseCLI(t)

	// Run 1: complete 01_first and 02_second.
	out, _ := s.run(model.ExitOK, "run", "--json")
	var run1 model.RunState
	parseCLIJSON(t, out, &run1)
	if run1.Summary().Completed != 2 {
		t.Fatalf("unexpected run 1: %s", out)
	}
	checkPendingPhases(t, s)

	// Run 2: --phase 02_second --force fails -> 02_second becomes pending again (newer run wins).
	t.Setenv("REIFU_CLI_TEST_FAIL_REVIEW", "02_second")
	s.run(model.ExitDrift, "run", "--phase", "02_second", "--force", "--json")
	checkPendingPhases(t, s, "02_second")

	// Run 3: --phase 02_second succeeds -> 02_second becomes completed again.
	t.Setenv("REIFU_CLI_TEST_FAIL_REVIEW", "")
	out, _ = s.run(model.ExitOK, "run", "--phase", "02_second", "--allow-dirty", "--json")
	var run3 model.RunState
	parseCLIJSON(t, out, &run3)
	if run3.Summary().Completed != 1 || run3.Phases[0].Name != "02_second" {
		t.Fatalf("unexpected run 3: %s", out)
	}
	checkPendingPhases(t, s)

	// Inject a corrupt run.json in history and add a new phase 03_third.
	if err := os.MkdirAll(filepath.Join(s.root, ".reifu", "runs", "20261129T000000Z-0000000000000bad"), 0o755); err != nil {
		t.Fatal(err)
	}
	s.write(".reifu/runs/20261129T000000Z-0000000000000bad/run.json", "{corrupt\n")
	s.write("prompts/phases/03_third.md", "Implement 03_third\n")
	s.git("add", "prompts")
	s.git("commit", "-qm", "add third phase")

	// status must skip the corrupt run silently and report only 03_third as pending.
	out, stderr := s.run(model.ExitOK, "status", "--json")
	if stderr != "" {
		t.Fatalf("status wrote unexpected stderr on corrupt run.json: %q", stderr)
	}
	var status model.StatusReport
	parseCLIJSON(t, out, &status)
	if status.Runner == nil || !slices.Equal(status.Runner.PendingPhases, []string{"03_third"}) {
		t.Fatalf("want pending [03_third], got %s", out)
	}

	// Default run must warn about the corrupt run.json and still skip 01_first and 02_second.
	out, stderr = s.run(model.ExitOK, "run", "--dry-run", "--json")
	contains(t, stderr, "20261129T000000Z-0000000000000bad/run.json")
	var plan model.RunPlan
	parseCLIJSON(t, out, &plan)
	if plan.State.Summary().Completed != 0 || plan.State.Summary().Total != 1 ||
		plan.State.Phases[0].Name != "03_third" || plan.State.Phases[0].Status != model.PhasePending {
		t.Fatalf("unexpected dry-run plan with corrupt history: %s", out)
	}
}

func TestRunSkipCompletedRestartsFailedPhaseCLI(t *testing.T) {
	s := phaseCLI(t)
	t.Setenv("REIFU_CLI_TEST_FAIL_REVIEW", "02_second")
	out, _ := s.run(model.ExitDrift, "run", "--json")
	var stopped model.RunState
	parseCLIJSON(t, out, &stopped)
	if stopped.Phases[0].Status != model.PhaseCompleted || stopped.Phases[1].Status != model.PhaseFailed ||
		stopped.Phases[1].ResumeStep != "review" {
		t.Fatalf("unexpected stopped run: %s", out)
	}
	checkPendingPhases(t, s, "02_second")

	t.Setenv("REIFU_CLI_TEST_FAIL_REVIEW", "")
	out, _ = s.run(model.ExitOK, "run", "--allow-dirty", "--stream-json")
	events := parseRunEvents(t, out)
	var started []model.RunEvent
	for _, event := range events {
		if event.Type == model.EventPhaseStarted {
			started = append(started, event)
		}
	}
	if len(started) != 1 || started[0].Phase != "02_second" || started[0].Step != "implement" {
		t.Fatalf("unexpected phase restart: %+v", started)
	}
	begin := events[0].State
	if begin == nil || len(begin.Phases) != 1 || begin.Phases[0].Name != "02_second" || begin.Phases[0].Status != model.PhasePending || begin.Phases[0].ImplementCommit != "" ||
		begin.Phases[0].ImplementLog == stopped.Phases[1].ImplementLog {
		t.Fatalf("failed phase was not reset: %s", out)
	}
	checkPendingPhases(t, s)
}

func TestRunSkipCompletedSelectionsCLI(t *testing.T) {
	s := phaseCLI(t)
	s.run(model.ExitOK, "run", "--phase", "01_first")
	s.write("prompts/phases/03_third.md", "Implement third\n")
	s.run(model.ExitOK, "phase", "mark", "03_third")
	for _, tc := range []struct {
		flag, name string
		want       []string
	}{
		{"--phase", "01_first", nil},
		{"--phase", "03_third", nil},
		{"--phase", "02_second", []string{"02_second"}},
		{"--from", "01_first", []string{"02_second"}},
		{"--from", "03_third", nil},
	} {
		out, _ := s.run(model.ExitOK, "run", tc.flag, tc.name, "--dry-run", "--json")
		var plan model.RunPlan
		parseCLIJSON(t, out, &plan)
		var names []string
		for _, phase := range plan.State.Phases {
			names = append(names, phase.Name)
		}
		if !slices.Equal(names, tc.want) || plan.State.Summary().Completed != 0 {
			t.Fatalf("%s %s: want %v, got %s", tc.flag, tc.name, tc.want, out)
		}
	}
	// --force re-runs completed phases in the selected range.
	for _, tc := range []struct {
		args []string
		want []string
	}{
		{[]string{"--force"}, []string{"01_first", "02_second", "03_third"}},
		{[]string{"--force", "--phase", "01_first"}, []string{"01_first"}},
		{[]string{"--force", "--from", "02_second"}, []string{"02_second", "03_third"}},
	} {
		args := append([]string{"run", "--dry-run", "--json"}, tc.args...)
		out, _ := s.run(model.ExitOK, args...)
		var plan model.RunPlan
		parseCLIJSON(t, out, &plan)
		var names []string
		for _, phase := range plan.State.Phases {
			names = append(names, phase.Name)
		}
		if !slices.Equal(names, tc.want) || plan.State.Summary().Completed != 0 {
			t.Fatalf("%v: want %v, got %s", tc.args, tc.want, out)
		}
	}
	// Human-readable output reports skipped phases on stderr and in the summary.
	out, stderr := s.run(model.ExitOK, "run", "--dry-run")
	contains(t, stderr, "完了済みフェーズ 2 件をスキップしました: 01_first, 03_third（再実行するには --force）")
	contains(t, out, "スキップ: 完了済み 2 件（01_first, 03_third。再実行するには --force）")
}

func TestRunSkipCompletedImportsOriginalRunsCLI(t *testing.T) {
	s := phaseCLI(t)
	implement := func(flags ...string) model.RunState {
		t.Helper()
		out, _ := s.run(model.ExitOK, append([]string{"run", "--json", "--allow-dirty"}, flags...)...)
		var run model.RunState
		parseCLIJSON(t, out, &run)
		return run
	}
	first := implement()
	if first.Summary().Completed != 2 || first.Summary().Total != 2 {
		t.Fatalf("unexpected first run: %+v", first)
	}
	s.remove(model.PhaseLedgerPath)
	s.write("prompts/phases/03_third.md", "Implement third\n")
	second := implement()
	if second.Summary().Completed != 1 || len(second.Phases) != 1 || second.Phases[0].Name != "03_third" {
		t.Fatalf("unexpected second run: %+v", second)
	}
	s.remove(model.PhaseLedgerPath)
	s.write("prompts/phases/04_fourth.md", "Implement fourth\n")
	third := implement()
	if third.Summary().Completed != 1 || len(third.Phases) != 1 || third.Phases[0].Name != "04_fourth" {
		t.Fatalf("unexpected third run: %+v", third)
	}
	ledger := readLedgerCLI(t, s)
	for name, run := range map[string]model.RunState{"01_first": first, "02_second": first, "03_third": second} {
		entry := ledger.Phases[name]
		if entry.Status != model.LedgerCompleted || entry.Source != model.LedgerSourceHistory ||
			entry.RunID != run.RunID || !entry.At.Equal(run.StartedAt.Truncate(time.Second)) {
			t.Errorf("%s: want history from %s at %s, got %+v", name, run.RunID, run.StartedAt, entry)
		}
	}
}

func TestPhaseListCommitsCLI(t *testing.T) {
	s := phaseCLI(t)
	out, _ := s.run(model.ExitOK, "run", "--json")
	var initial model.RunState
	parseCLIJSON(t, out, &initial)
	s.write("prompts/phases/03_manual.md", "Manual phase\n")
	s.write("prompts/phases/04_pending.md", "Pending phase\n")
	s.write("prompts/phases/05_failed_then_marked.md", "Failed phase\n")
	s.git("add", "prompts")
	s.git("commit", "-qm", "add phases")

	t.Setenv("REIFU_CLI_TEST_FAIL_REVIEW", "02_second")
	s.run(model.ExitDrift, "run", "--phase", "02_second", "--force")
	t.Setenv("REIFU_CLI_TEST_FAIL_REVIEW", "05_failed_then_marked")
	out, _ = s.run(model.ExitDrift, "run", "--phase", "05_failed_then_marked", "--allow-dirty", "--json")
	var failed model.RunState
	parseCLIJSON(t, out, &failed)
	if failed.Phases[0].Status != model.PhaseFailed {
		t.Fatalf("fixture must have a failed phase: %s", out)
	}
	// Exercise a failed latest record that still has an implementation commit.
	failed.Phases[0].ImplementCommit = s.git("rev-parse", "HEAD")
	fixture, err := json.Marshal(failed)
	if err != nil {
		t.Fatal(err)
	}
	s.write(".reifu.run.json", string(fixture)+"\n")
	s.write(failed.RunDir+"/run.json", string(fixture)+"\n")
	s.run(model.ExitOK, "phase", "mark", "03_manual", "05_failed_then_marked")

	out, _ = s.run(model.ExitOK, "phase", "list", "--json")
	var report model.PhaseListReport
	var raw struct{ Phases []map[string]json.RawMessage }
	parseCLIJSON(t, out, &report)
	parseCLIJSON(t, out, &raw)
	prior := initial.Phases[0]
	if len(report.Phases) != 5 || prior.ImplementCommit == "" || prior.ReviewCommit == "" {
		t.Fatalf("unexpected fixture or phase list: %s", out)
	}
	for i, want := range []struct {
		name   string
		status model.LedgerStatus
		source model.PhaseDecisionSource
	}{
		{"01_first", model.LedgerCompleted, model.DecidedByLedger},
		{"02_second", model.LedgerPending, model.DecidedByRun},
		{"03_manual", model.LedgerCompleted, model.DecidedByLedger},
		{"04_pending", model.LedgerPending, model.DecidedByNone},
		{"05_failed_then_marked", model.LedgerCompleted, model.DecidedByLedger},
	} {
		p := report.Phases[i]
		if p.Name != want.name || p.Status != want.status || p.DecidedBy != want.source {
			t.Fatalf("unexpected phase: %+v", p)
		}
		if i == 0 {
			if p.ImplementCommit != prior.ImplementCommit || p.ReviewCommit != prior.ReviewCommit || p.RunID != initial.RunID {
				t.Fatalf("unexpected phase commits: %+v", p)
			}
		} else if raw.Phases[i]["implement_commit"] != nil || raw.Phases[i]["review_commit"] != nil {
			t.Fatalf("unexpected commit keys for %s: %s", p.Name, out)
		}
	}

	out, _ = s.run(model.ExitOK, "phase", "list")
	rows := strings.Split(strings.TrimSpace(out), "\n")
	if len(rows) != 6 {
		t.Fatalf("unexpected table: %s", out)
	}
	contains(t, rows[0], "IMPLEMENT COMMIT")
	contains(t, rows[0], "REVIEW COMMIT")
	for i, row := range rows[1:] {
		fields := strings.Fields(row)
		want := []string{"-", "-"}
		if i == 0 {
			want = []string{prior.ImplementCommit, prior.ReviewCommit}
		}
		if len(fields) != 7 || fields[0] != report.Phases[i].Name || !slices.Equal(fields[5:], want) {
			t.Fatalf("unexpected phase row: %s", row)
		}
	}
}

func TestPhaseCLIGuards(t *testing.T) {
	s := phaseCLI(t)
	s.write(".reifu.jsonc", "{\"version\":1,\"project\":{\"preset\":\"minimal\"}}\n")
	_, stderr := s.run(1, "run", "--dry-run")
	contains(t, stderr, "missing implementation agent")
	out, _ := s.run(0, "run", "--dry-run", "--phase", "01_first.md", "--implementer", "agy")
	contains(t, out, "pending [1/1: 01_first] (0/1 completed)")
	contains(t, out, "01_first")
	if strings.Contains(out, "02_second") {
		t.Fatalf("dry run selected an extra phase: %s", out)
	}
	for _, args := range [][]string{
		{"--phase", "01_first", "--from", "02_second"},
		{"--resume", "--phase", "01_first"},
		{"--resume", "--from", "01_first"},
		{"--force", "--resume"},
	} {
		_, stderr := s.run(1, append([]string{"run", "--dry-run", "--implementer", "agy"}, args...)...)
		contains(t, stderr, "mutually exclusive")
	}
	_, stderr = s.run(1, "run", "--dry-run", "--implementer", "agy", "--phase", "03_missing")
	contains(t, stderr, "unknown phase")
	s.write("BLOCKED_REPORT.md", "blocked\n")
	out, stderr = s.run(2, "run", "--json", "--implementer", "agy")
	contains(t, stderr, "BLOCKED_REPORT.md")
	if out != "" {
		t.Fatalf("blocked run wrote stdout: %q", out)
	}
	missing(t, filepath.Join(s.root, ".reifu"))
	if err := os.Remove(filepath.Join(s.root, "BLOCKED_REPORT.md")); err != nil {
		t.Fatal(err)
	}
	_, stderr = s.run(1, "logs", "--run", "../escape")
	contains(t, stderr, "invalid run ID")
	for _, alias := range []string{"-f", "--follow"} {
		_, stderr := s.run(1, "logs", alias, "--json")
		contains(t, stderr, "--follow cannot be combined with --json")
		_, stderr = s.run(1, "logs", alias, "--review")
		contains(t, stderr, "--follow cannot be combined with --review or --list")
	}
	for _, args := range [][]string{{"--phase", "01_first"}, {"--phase", "99_missing"}, {"--review"}} {
		out, stderr := s.run(1, append([]string{"logs", "--json"}, args...)...)
		contains(t, stderr, "--json cannot be combined with --phase or --review")
		if out != "" {
			t.Fatalf("logs --json %v wrote stdout: %q", args, out)
		}
	}
	for _, args := range [][]string{{"--run", "20261128T120000Z"}, {"--phase", "01_first"}, {"--review"}} {
		out, stderr := s.run(1, append([]string{"logs", "--list"}, args...)...)
		contains(t, stderr, "--list cannot be combined")
		if out != "" {
			t.Fatalf("logs --list %v wrote stdout: %q", args, out)
		}
	}
	_, stderr = s.run(1, "logs")
	contains(t, stderr, "no run history")
	contains(t, stderr, "start a run with reifu run")
	out, _ = s.run(0, "logs", "--list", "--json")
	if out != "[]\n" {
		t.Fatalf("unexpected empty history: %q", out)
	}
	s.homeDir = s.root
	for _, name := range []string{"run", "logs"} {
		_, stderr := s.run(1, name)
		contains(t, stderr, "user home directory")
		out, _ := s.run(0, "help", name)
		contains(t, out, "Usage: reifu "+name+" [options] [dir]")
	}
}

const adrReadme = "docs/adr/README.md"

func TestInitADRReadme(t *testing.T) {
	base := t.TempDir()
	s := cliTest{t: t, root: filepath.Join(base, "project"), presets: filepath.Join(base, "presets")}
	args := []string{"init", s.root, "--no-settings", "--json"}
	s.run(0, args...)
	initial := s.read(adrReadme)
	s.remove(adrReadme)

	for _, dry := range []bool{true, false} {
		call := slices.Clone(args)
		if dry {
			call = append(call, "--dry-run")
		}
		out, _ := s.run(0, call...)
		var report model.SetupReport
		parseCLIJSON(t, out, &report)
		if !slices.Equal(report.Files, []string{adrReadme}) {
			t.Fatalf("missing README plan = %v", report.Files)
		}
		if dry {
			missing(t, filepath.Join(s.root, adrReadme))
		}
	}
	out, _ := s.run(0, args...)
	var report model.SetupReport
	parseCLIJSON(t, out, &report)
	if slices.Contains(report.Files, adrReadme) || s.read(adrReadme) != initial {
		t.Fatal("identical ADR guide should be retained")
	}

	const other = "AGENTS.md"
	s.remove(other)
	s.write(adrReadme, "edited guide\n")
	_, stderr := s.run(1, "init", s.root, "--no-settings")
	contains(t, stderr, "initialize "+adrReadme+": file exists")
	missing(t, filepath.Join(s.root, other))
	if s.read(adrReadme) != "edited guide\n" {
		t.Fatal("conflicting guide was overwritten")
	}
	s.run(0, append(args, "--force")...)
	if s.read(adrReadme) != initial {
		t.Fatal("--force failed to restore the ADR guide")
	}
	contains(t, s.read(other), "CORE.md")

	t.Run("external ADR directory", func(t *testing.T) {
		external := filepath.Join(base, "external")
		if err := os.Mkdir(external, 0755); err != nil {
			t.Fatal(err)
		}
		s.remove(adrReadme)
		s.remove("docs/adr")
		s.remove(other)
		outside := filepath.Join(external, "README.md")
		if err := os.WriteFile(outside, []byte("outside"), 0644); err != nil {
			t.Fatal(err)
		}
		mode, err := fsx.EnsureDirLink(base, "external", "project/docs/adr", model.LinkModeAuto, false)
		if runtime.GOOS == "windows" && err == nil && mode == model.LinkModeCopy {
			t.Skip("directory symlinks and junctions are unavailable")
		}
		if err != nil || (mode != model.LinkModeSymlink && mode != model.LinkModeJunction) {
			t.Fatalf("create external directory link: mode %q, err %v", mode, err)
		}
		s.run(1, append(args, "--force")...)
		missing(t, filepath.Join(s.root, other))
		if got, err := os.ReadFile(outside); err != nil || string(got) != "outside" {
			t.Fatalf("external README = %q, err = %v", got, err)
		}
	})
}

func TestCompanionSetupJSON(t *testing.T) {
	for _, command := range []string{"new", "init"} {
		t.Run(command, func(t *testing.T) {
			tmp := t.TempDir()
			root := filepath.Join(tmp, "project")
			s := cliTest{t: t, root: root, presets: filepath.Join(tmp, "presets")}
			if command == "init" {
				if err := os.Mkdir(root, 0755); err != nil {
					t.Fatal(err)
				}
			}
			args := []string{command, root, "--preset", "go-cli", "--link-mode", "hard", "--json"}
			var reports [2]model.SetupReport
			for i, dryRun := range []bool{true, false} {
				call := slices.Clone(args)
				if dryRun {
					call = append(call, "--dry-run")
				}
				out, stderr := s.run(model.ExitOK, call...)
				if stderr != "" {
					t.Fatalf("unexpected setup stderr: %q", stderr)
				}
				report := &reports[i]
				parseCLIJSON(t, out, report)
				if report.Command != command || report.Root != root || report.Preset != "go-cli" || report.DryRun != dryRun ||
					!slices.Contains(report.ChangedPaths, ".reifu.state.json") || !slices.Contains(report.ChangedPaths, ".agents/rules/reifu-agent.md") ||
					len(report.Warnings) == 0 || report.Links == nil || len(report.Links) != 0 {
					t.Fatalf("unexpected setup report: %+v", report)
				}
				for _, file := range []string{adrReadme, "CORE.md", "CLAUDE.md", "AGENTS.md", "GEMINI.md", "docs/agents/agy.md"} {
					if !slices.Contains(report.Files, file) {
						t.Fatalf("setup report files miss %s: %+v", file, report.Files)
					}
				}
				if dryRun {
					missing(t, filepath.Join(root, adrReadme))
					missing(t, filepath.Join(root, ".reifu.jsonc"))
					missing(t, filepath.Join(root, ".reifu.lock"))
					if command == "new" {
						missing(t, root)
					}
				}
			}
			contains(t, s.read(adrReadme), "## Decision")
			if !slices.Equal(reports[0].Files, reports[1].Files) || !slices.Equal(reports[0].ChangedPaths, reports[1].ChangedPaths) {
				t.Fatalf("dry-run plan differs from applied setup: %+v / %+v", reports[0], reports[1])
			}
		})
	}
}

func TestCompanionCommandsJSON(t *testing.T) {
	t.Setenv("PATH", "")
	tmp := t.TempDir()
	root := filepath.Join(tmp, "project")
	s := cliTest{t: t, root: root, presets: filepath.Join(tmp, "presets")}

	out, _ := s.run(model.ExitOK, "preset", "list", "--json")
	var presets []template.Preset
	parseCLIJSON(t, out, &presets)
	if !slices.Contains(presets, template.Preset{Name: "go-cli", Source: "builtin"}) {
		t.Fatalf("missing builtin preset: %+v", presets)
	}

	out, _ = s.run(model.ExitOK, "status", "--json", tmp)
	var uninitialized model.StatusReport
	parseCLIJSON(t, out, &uninitialized)
	if !uninitialized.StateMissing || uninitialized.Runner == nil {
		t.Fatalf("unexpected uninitialized status: %+v", uninitialized)
	}

	s.run(model.ExitOK, "new", root, "--preset", "go-cli", "--link-mode", "hard", "--no-settings")
	// links.targets is legacy since spec 032; set it explicitly.
	s.legacyLayout()
	s.run(model.ExitOK, "link", root)
	skillDir := filepath.Join(root, ".agents", "skills", "example")
	if err := os.MkdirAll(skillDir, 0755); err != nil {
		t.Fatal(err)
	}
	s.write(".agents/skills/example/SKILL.md", "# Example\n")
	for _, dryRun := range []bool{true, false} {
		args := []string{"sync", root, "--create", "--json"}
		if dryRun {
			args = append(args, "--dry-run")
		}
		out, stderr := s.run(model.ExitOK, args...)
		var report model.SyncReport
		parseCLIJSON(t, out, &report)
		if stderr != "" || report.Root != root || report.DryRun != dryRun || !report.StateMissing ||
			!slices.Contains(report.ChangedPaths, ".reifu.state.json") || len(report.Warnings) == 0 ||
			len(report.Targets) != 3 || len(report.Skills) != 1 {
			t.Fatalf("unexpected sync report: %+v, stderr %q", report, stderr)
		}
		if dryRun {
			missing(t, filepath.Join(root, ".reifu.state.json"))
			missing(t, filepath.Join(root, ".claude", "skills", "example"))
		}
	}
	out, _ = s.run(model.ExitOK, "sync", root, "--json")
	var unchanged model.SyncReport
	parseCLIJSON(t, out, &unchanged)
	if unchanged.ChangedPaths == nil || len(unchanged.ChangedPaths) != 0 || unchanged.Warnings == nil {
		t.Fatalf("unexpected no-op sync: %+v", unchanged)
	}

	s.remove("CLAUDE.md")
	out, _ = s.run(model.ExitLinkIntegrity, "link", root, "--check", "--json")
	var damaged model.LinkCommandReport
	parseCLIJSON(t, out, &damaged)
	if !damaged.HasIssues || !damaged.Check || len(damaged.Links) != 2 || damaged.Links[0].Status != model.LinkStatusMissing {
		t.Fatalf("unexpected damaged link report: %+v", damaged)
	}
	for _, check := range []bool{false, true} {
		args := []string{"link", root, "--json"}
		if check {
			args = append(args, "--check")
		}
		out, _ := s.run(model.ExitOK, args...)
		var report model.LinkCommandReport
		parseCLIJSON(t, out, &report)
		if report.Root != root || report.Check != check || report.HasIssues || report.Mode != model.LinkModeHard ||
			len(report.Links) != 2 || report.Links[0].Status != model.LinkStatusOK ||
			len(report.Skills) != 1 || report.Skills[0].Status != model.LinkStatusOK {
			t.Fatalf("unexpected link report: %+v", report)
		}
	}

	s.write("BLOCKED_REPORT.md", "test runner block\n")
	out, _ = s.run(model.ExitOK, "status", root, "--json")
	var status model.StatusReport
	parseCLIJSON(t, out, &status)
	runnerStatus := status.Runner
	if status.HasIssues || status.StateMissing || status.Env == "" || status.Root != root || len(status.Links) != 2 ||
		len(status.Targets) != 3 || len(status.Skills) != 1 || runnerStatus == nil || !runnerStatus.Blocked ||
		runnerStatus.GitRepo || runnerStatus.GitDirty || runnerStatus.Phases == nil || len(runnerStatus.Phases) != 0 ||
		len(runnerStatus.Agents) != 4 || runnerStatus.LatestRun != nil {
		t.Fatalf("unexpected status: %+v, runner %+v", status, runnerStatus)
	}
	for _, agent := range runnerStatus.Agents {
		if agent.Available || agent.Executable != "" {
			t.Fatalf("unexpected agent with empty PATH: %+v", agent)
		}
	}
	quietOut, quietErr := s.run(model.ExitOK, "status", root, "--quiet")
	if quietOut != "" || quietErr != "" {
		t.Fatalf("quiet status wrote output: %q / %q", quietOut, quietErr)
	}
	s.write(".claude/settings.json", "{}\n")
	s.run(model.ExitDrift, "status", root, "--quiet")
}

func TestProjectWorkflow(t *testing.T) {
	tmp := t.TempDir()
	s := cliTest{t: t, root: filepath.Join(tmp, "project"), presets: filepath.Join(tmp, "presets")}
	_, warnings := s.run(0, "init", s.root, "--name", "phase-3", "--preset", "go-cli", "--link-mode", "hard")
	contains(t, warnings, "applying verification hook")
	contains(t, s.read("CORE.md"), "go test ./...")
	// The links below need the legacy AGENTS.md layout (spec 032).
	s.legacyLayout()
	s.run(0, "link", s.root)
	s.run(0, "sync", s.root)
	contains(t, s.read("AGENTS.md"), "go test ./...")
	contains(t, s.read(".gitattributes"), "* text=auto eol=lf")
	contains(t, s.read("prompts/phase0.md"), "{{ .Name }}")
	for _, entry := range []string{".reifu.state.json", ".reifu.lock", ".reifu.tmp.*"} {
		contains(t, s.read(".gitignore"), entry)
	}

	out, _ := s.run(0, "status", s.root)
	contains(t, out, "IN_SYNC")
	out, stderr := s.run(0, "status", "--json", s.root)
	if stderr != "" {
		t.Fatalf("unexpected status stderr: %s", stderr)
	}
	decoder := json.NewDecoder(strings.NewReader(out))
	var report model.StatusReport
	if err := decoder.Decode(&report); err != nil {
		t.Fatal(err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		t.Fatalf("status produced extra data: %v", err)
	}
	if report.Root != s.root || report.Env == "" || report.StateMissing || report.HasIssues ||
		len(report.Links) != 2 || len(report.Targets) != 3 {
		t.Fatalf("unexpected initial status: %+v", report)
	}
	for _, link := range report.Links {
		if link.Status != model.LinkStatusOK || link.Mode != model.LinkModeHard {
			t.Errorf("unexpected link report: %+v", link)
		}
	}
	for _, target := range report.Targets {
		if target.Path == "" || target.Status != model.StatusInSync {
			t.Errorf("unexpected target report: %+v", target)
		}
	}
	out, stderr = s.run(0, "status", s.root, "--quiet")
	if out != "" || stderr != "" {
		t.Fatalf("quiet status wrote output: %q / %q", out, stderr)
	}

	addAllow := func(rule string) {
		t.Helper()
		raw := s.read(".claude/settings.json")
		var settings map[string]json.RawMessage
		if err := json.Unmarshal([]byte(raw), &settings); err != nil {
			t.Fatal(err)
		}
		var permissions map[string]json.RawMessage
		if err := json.Unmarshal(settings["permissions"], &permissions); err != nil {
			t.Fatal(err)
		}
		var allow []string
		if err := json.Unmarshal(permissions["allow"], &allow); err != nil {
			t.Fatal(err)
		}
		permissions["allow"], _ = json.Marshal(append(allow, rule))
		settings["permissions"], _ = json.Marshal(permissions)
		data, err := json.MarshalIndent(settings, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		s.write(".claude/settings.json", string(data)+"\n")
	}

	const master = ".reifu.jsonc"
	addAllow("Bash(go get *)")
	originalMaster := s.read(master)
	s.run(2, "status", s.root, "--quiet")
	_, stderr = s.run(2, "sync", s.root)
	contains(t, stderr, "DRIFTED")
	if s.read(master) != originalMaster {
		t.Fatal("drift guard changed the master")
	}

	codex := s.read(".codex/config.toml") + "\n# local Codex preference\n"
	s.write(".codex/config.toml", codex)
	editedMaster := strings.Replace(originalMaster, "\"workspace-write\"", "\"read-only\"", 1)
	s.write(master, editedMaster)
	s.run(0, "sync", s.root, "--import", "--dry-run")
	if s.read(master) != editedMaster {
		t.Fatal("dry run rewrote the master")
	}
	s.run(0, "sync", "--import", s.root)
	contains(t, s.read(master), "// Add project commands here")
	contains(t, s.read(master), "\"go get *\"")
	contains(t, s.read(".gemini/settings.json"), "run_shell_command(go get *)")
	contains(t, s.read(".codex/config.toml"), "sandbox_mode = \"read-only\"")
	contains(t, s.read(".codex/config.toml"), "# local Codex preference")

	s.remove(".reifu.state.json")
	out, _ = s.run(0, "status", s.root)
	contains(t, out, "STATE_MISSING")
	s.run(2, "status", s.root, "--quiet")
	s.run(0, "sync", s.root)
	contains(t, s.read(".reifu.state.json"), "go get *")
	s.run(0, "status", s.root, "--quiet")

	s.remove("CLAUDE.md")
	s.write("CLAUDE.md", s.read("AGENTS.md"))
	s.run(3, "link", "--check", s.root)
	s.run(2, "status", "--quiet", s.root)
	s.run(1, "link", s.root)
	s.run(0, "link", s.root, "--force")
	s.run(0, "link", s.root, "--check")
	s.run(0, "status", s.root, "--quiet")

	addAllow("Bash(git push *)")
	before := s.read(master)
	_, stderr = s.run(2, "sync", s.root, "--import")
	contains(t, stderr, "git push")
	if s.read(master) != before {
		t.Fatal("guarded rule changed the master")
	}

	out, _ = s.run(0, "preset", "list")
	for _, name := range []string{"go-cli", "go-library", "go-wails", "kotlin-android", "minimal", "python-uv", "rust-cli", "rust-rune", "rust-tauri", "ts-electron", "ts-web"} {
		contains(t, out, name+"\tbuiltin")
	}
	s.run(0, "preset", "export", "go-cli")
	s.run(1, "preset", "export", "go-cli")
	override, err := os.ReadFile(filepath.Join(s.presets, "go-cli.jsonc"))
	if err != nil {
		t.Fatal(err)
	}
	contains(t, string(override), `"network_access": true`)
	override = bytes.Replace(override, []byte("go run *"), []byte("go list *"), 1)
	if err := os.WriteFile(filepath.Join(s.presets, "go-cli.jsonc"), override, 0644); err != nil {
		t.Fatal(err)
	}
	out, _ = s.run(0, "preset", "list")
	contains(t, out, "go-cli\tcustom (overrides builtin)")
	exported := filepath.Join(tmp, "export")
	s.run(0, "preset", "export", "--out", exported, "go-cli", "--force")
	got, err := os.ReadFile(filepath.Join(exported, "go-cli.jsonc"))
	if err != nil || !bytes.Equal(got, override) {
		t.Fatalf("exported override mismatch: %v\n%s", err, got)
	}
	s.root = filepath.Join(tmp, "override-project")
	s.run(0, "init", s.root, "--preset", "go-cli", "--strict", "--name", `Name with "quotes"`, "--no-hooks")
	var config model.ReifuConfig
	if err := jsonc.Unmarshal([]byte(s.read(master)), &config); err != nil {
		t.Fatal(err)
	}
	if config.Project.Name != `Name with "quotes"` {
		t.Fatalf("project name changed: %q", config.Project.Name)
	}
	contains(t, s.read(".claude/settings.json"), "Bash(go list *)")
	if strings.Contains(s.read(".claude/settings.json"), "Bash(*)") {
		t.Fatalf("--strict should not allow Bash(*): %s", s.read(".claude/settings.json"))
	}
	s.run(0, "status", "--quiet", s.root)
}

func TestInitOptions(t *testing.T) {
	tmp := t.TempDir()
	s := cliTest{t: t, root: filepath.Join(tmp, "nested", "project"), presets: filepath.Join(tmp, "presets")}
	s.run(0, "init", s.root, "--dry-run")
	missing(t, filepath.Dir(s.root))
	s.run(1, "init", s.root, "--agents", "unknown")
	s.run(1, "init", s.root, "--preset", "../go-cli")
	missing(t, s.root)
	s.run(0, "init", s.root, "--preset", "ts-web", "--agents", "claude", "--no-docs", "--no-settings", "--link-mode", "copy")
	for _, filename := range []string{"prompts", "docs/design", "docs/specs", "docs/prompts", ".claude", ".codex", ".gemini", ".agents", ".reifu.state.json", ".reifu.lock"} {
		missing(t, filepath.Join(s.root, filename))
	}
	// The agent entry files are not design docs: --no-docs keeps them.
	contains(t, s.read("CORE.md"), "npm run build")
	for _, file := range []string{"CLAUDE.md", "AGENTS.md", "GEMINI.md", "docs/agents/agy.md"} {
		contains(t, s.read(file), "CORE.md")
	}
	contains(t, s.read(".gitattributes"), "* text=auto eol=lf")

	// Existing .gitattributes is preserved on init without --force, and replaced with --force.
	preserveRoot := filepath.Join(tmp, "preserve-attrs")
	if err := os.MkdirAll(filepath.Join(preserveRoot, ".git"), 0755); err != nil {
		t.Fatal(err)
	}
	p := cliTest{t: t, root: preserveRoot, presets: filepath.Join(tmp, "presets")}
	p.write(".gitattributes", "* text=auto\n")
	p.run(0, "init", preserveRoot, "--preset", "minimal", "--no-docs", "--no-settings", "--link-mode", "copy")
	if got := p.read(".gitattributes"); got != "* text=auto\n" {
		t.Fatalf("existing .gitattributes was overwritten: %q", got)
	}
	p.run(0, "init", preserveRoot, "--preset", "minimal", "--no-docs", "--no-settings", "--link-mode", "copy", "--force")
	contains(t, p.read(".gitattributes"), "* text=auto eol=lf")

	// Default uses allow_commands: ["*"] + strengthened deny_commands; --strict uses curated allowlist.
	defaultRoot := filepath.Join(tmp, "default-perms")
	d := cliTest{t: t, root: defaultRoot, presets: filepath.Join(tmp, "presets")}
	d.run(0, "new", defaultRoot, "--preset", "go-cli", "--link-mode", "copy", "--no-hooks")
	contains(t, d.read(".claude/settings.json"), "Bash(*)")
	contains(t, d.read(".claude/settings.json"), "Bash(Remove-Item*-Recurse*)")
	contains(t, d.read(".gemini/settings.json"), "run_shell_command(*)")
	contains(t, d.read(".gemini/settings.json"), "run_shell_command(rd /s*)")
	contains(t, d.read(".codex/rules/reifu.rules"), `pattern = ["git", "push"]`)
	contains(t, d.read(".codex/rules/reifu.rules"), `decision = "forbidden"`)

	strictRoot := filepath.Join(tmp, "strict-perms")
	st := cliTest{t: t, root: strictRoot, presets: filepath.Join(tmp, "presets")}
	st.run(0, "new", strictRoot, "--preset", "go-cli", "--strict", "--link-mode", "copy", "--no-hooks")
	contains(t, st.read(".claude/settings.json"), "Bash(go test *)")
	contains(t, st.read(".claude/settings.json"), "Bash(Remove-Item*-Recurse*)")
	if strings.Contains(st.read(".claude/settings.json"), "Bash(*)") || strings.Contains(st.read(".gemini/settings.json"), "run_shell_command(*)") {
		t.Fatalf("--strict leaked wildcard allow rule:\nclaude=%s\ngemini=%s", st.read(".claude/settings.json"), st.read(".gemini/settings.json"))
	}
	var cfg model.ReifuConfig
	if err := jsonc.Unmarshal([]byte(s.read(".reifu.jsonc")), &cfg); err != nil {
		t.Fatal(err)
	}
	if len(cfg.Agents.Targets) != 1 || cfg.Agents.Targets[0] != model.AgentClaude {
		t.Fatalf("unexpected agents: %v", cfg.Agents.Targets)
	}
	s.run(0, "link", s.root, "--check")
	s.run(0, "sync", s.root, "--create", "--no-hooks")
	if strings.Contains(s.read(".claude/settings.json"), "\"hooks\"") {
		t.Fatal("verification hook was generated")
	}
	s.run(0, "status", "--quiet", s.root)
}

func TestAutoLinkCloneAndCLIGuards(t *testing.T) {
	tmp := t.TempDir()
	s := cliTest{t: t, root: filepath.Join(tmp, "auto-project"), presets: filepath.Join(tmp, "presets")}

	// Help outputs to stdout and exits 0.
	out, stderr := s.run(0, "--help")
	contains(t, out, "Usage: reifu")
	if stderr != "" {
		t.Fatalf("unexpected help stderr: %q", stderr)
	}
	out, stderr = s.run(0, "status", "--help")
	contains(t, out, "Usage: reifu status")
	if stderr != "" {
		t.Fatalf("unexpected subcommand help stderr: %q", stderr)
	}

	// Parse errors must never pollute stdout (critical for --json callers).
	out, stderr = s.run(1, "status", "--json", "--unknown-flag")
	if out != "" || stderr == "" {
		t.Fatalf("expected clean stdout on flag error, got stdout=%q stderr=%q", out, stderr)
	}

	// Preset export rejects path traversal.
	s.run(1, "preset", "export", "../../evil")

	// Default auto link mode: detached copy (git clone simulation) must fail link --check (Exit 3) and status --quiet (Exit 2).
	s.run(0, "init", s.root, "--preset", "go-cli", "--no-hooks")
	// links.targets is legacy since spec 032; set it explicitly.
	s.legacyLayout()
	s.run(0, "link", s.root)
	s.run(0, "sync", s.root, "--no-hooks")
	s.remove("CLAUDE.md")
	s.write("CLAUDE.md", s.read("AGENTS.md"))
	s.run(3, "link", "--check", s.root)
	s.run(2, "status", "--quiet", s.root)
	s.run(1, "link", s.root)
	s.run(0, "link", "--force", s.root)
	s.run(0, "link", "--check", s.root)
	s.run(0, "status", "--quiet", s.root)

	// Re-running init protects existing boilerplate unless --force is given.
	s.write("AGENTS.md", "custom agents\n")
	s.run(1, "init", s.root, "--preset", "go-cli", "--no-hooks")
	// CLAUDE.md is still a hard link to AGENTS.md: --force replaces both
	// with separate entry files (spec 032 §2.10).
	s.write("AGENTS.md", s.read("CLAUDE.md"))
	if !sameFile(t, filepath.Join(s.root, "CLAUDE.md"), filepath.Join(s.root, "AGENTS.md")) {
		t.Fatal("CLAUDE.md should still be linked to AGENTS.md before init --force")
	}
	s.run(0, "init", s.root, "--preset", "go-cli", "--no-hooks", "--force")
	if sameFile(t, filepath.Join(s.root, "CLAUDE.md"), filepath.Join(s.root, "AGENTS.md")) {
		t.Fatal("init --force kept CLAUDE.md linked to AGENTS.md")
	}
	contains(t, s.read("CLAUDE.md"), "# CLAUDE.md — auto-project")
	contains(t, s.read("CLAUDE.md"), "@CORE.md")
	contains(t, s.read("AGENTS.md"), "# Codex CLI だけへの指示")
	contains(t, s.read("CORE.md"), "# CORE.md — auto-project")

	// sync --force overwrites external drift with the master config.
	s.write(".claude/settings.json", `{"permissions":{"allow":["Bash(untracked *)"]}}`)
	s.run(2, "sync", s.root, "--no-hooks")
	s.run(0, "sync", s.root, "--force", "--no-hooks")
	s.run(0, "status", "--quiet", s.root)
}

func TestInitImplicitDirGuard(t *testing.T) {
	tmp := t.TempDir()
	parent := filepath.Join(tmp, "projects")
	if err := os.MkdirAll(filepath.Join(parent, "other-repo"), 0755); err != nil {
		t.Fatal(err)
	}

	s := cliTest{t: t, root: parent, presets: filepath.Join(tmp, "presets"), workDir: parent}
	// Non-empty directory without .git or .reifu.jsonc is refused when [dir] is omitted.
	_, stderr := s.run(1, "init", "--name", "sample-app", "--preset", "go-cli", "--link-mode", "copy", "--no-hooks")
	contains(t, stderr, `reifu new sample-app`)
	missing(t, filepath.Join(parent, ".reifu.jsonc"))

	// reifu new requires a directory argument and refuses existing directories.
	s.run(1, "new", "--preset", "go-cli")
	s.run(0, "new", "sample-app", "--preset", "go-cli", "--link-mode", "copy", "--no-hooks")
	contains(t, s.read(filepath.Join("sample-app", "CORE.md")), "# CORE.md — sample-app")
	_, stderr = s.run(1, "new", "sample-app", "--preset", "go-cli", "--link-mode", "copy", "--no-hooks")
	contains(t, stderr, "already exists")

	// Home directory is unconditionally blocked even with --force.
	fakeHome := filepath.Join(tmp, "home")
	if err := os.MkdirAll(fakeHome, 0755); err != nil {
		t.Fatal(err)
	}
	homeTest := cliTest{t: t, root: fakeHome, presets: filepath.Join(tmp, "presets"), workDir: fakeHome, homeDir: fakeHome}
	for _, cmdArgs := range [][]string{
		{"init", "--force", "--link-mode", "copy", "--no-hooks"},
		{"init", fakeHome, "--force", "--link-mode", "copy", "--no-hooks"},
		{"new", fakeHome},
		{"sync", fakeHome},
		{"link", fakeHome, "--force"},
	} {
		_, stderr = homeTest.run(1, cmdArgs...)
		contains(t, stderr, "home directory")
	}
	missing(t, filepath.Join(fakeHome, ".reifu.jsonc"))

	// Empty directory allows implicit init without [dir].
	empty := filepath.Join(tmp, "empty-app")
	if err := os.MkdirAll(empty, 0755); err != nil {
		t.Fatal(err)
	}
	s.root, s.workDir = empty, empty
	s.run(0, "init", "--preset", "minimal", "--link-mode", "copy", "--no-hooks")
	contains(t, s.read("CORE.md"), "# CORE.md — empty-app")

	// Non-empty directory with .git allows implicit init without [dir].
	gitRepo := filepath.Join(tmp, "git-app")
	if err := os.MkdirAll(filepath.Join(gitRepo, ".git"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(gitRepo, "src"), 0755); err != nil {
		t.Fatal(err)
	}
	s.root, s.workDir = gitRepo, gitRepo
	s.run(0, "init", "--preset", "minimal", "--link-mode", "copy", "--no-hooks")
	contains(t, s.read("CORE.md"), "# CORE.md — git-app")
}

func TestHookVerify(t *testing.T) {
	skipMedium(t) // hook verify starts Git and go
	tmp := t.TempDir()
	root := filepath.Join(tmp, "hook-app")
	presets := filepath.Join(tmp, "presets")
	s := cliTest{t: t, root: root, presets: presets}
	s.run(0, "new", root, "--preset", "go-cli", "--link-mode", "copy")

	// Missing go.mod -> skips cleanly with exit 0 and empty stdout.
	out, stderr := s.run(0, "hook", "verify", root)
	if out != "" || stderr != "" {
		t.Fatalf("expected silent skip without go.mod, got stdout=%q stderr=%q", out, stderr)
	}

	// Custom verify_steps using `go version` succeeds with empty stdout.
	s.write("go.mod", "module example.com/hookapp\n\ngo 1.23\n")
	masterPass := `{
  "version": 1,
  "project": {"name": "hook-app", "preset": "go-cli"},
  "workflow": {
    "require_files": ["go.mod"],
    "verify_steps": [["go", "version"]]
  }
}
`
	s.write(".reifu.jsonc", masterPass)
	out, stderr = s.run(0, "hook", "verify", root)
	if out != "" || !strings.Contains(stderr, "go version") {
		t.Fatalf("expected stdout empty and stderr containing go version, got stdout=%q stderr=%q", out, stderr)
	}

	// Failing step exits 2 with empty stdout.
	masterFail := strings.Replace(masterPass, `["go", "version"]`, `["go", "vet", "./does-not-exist"]`, 1)
	s.write(".reifu.jsonc", masterFail)
	out, stderr = s.run(2, "hook", "verify", root)
	if out != "" || stderr == "" {
		t.Fatalf("expected exit 2 with empty stdout, got stdout=%q stderr=%q", out, stderr)
	}

	// stop_hook_active: true skips failing step to prevent infinite loops.
	var stdoutBuf, stderrBuf bytes.Buffer
	cli := app.CLI{
		Stdin:   strings.NewReader(`{"stop_hook_active":true}`),
		Stdout:  &stdoutBuf,
		Stderr:  &stderrBuf,
		Presets: template.Presets{Dir: presets},
	}
	if code := cli.Run([]string{"hook", "verify", root}); code != model.ExitOK {
		t.Fatalf("expected exit 0 when stop_hook_active=true, got %d (%s)", code, stderrBuf.String())
	}

	// Open, idle stdin pipe must not hang hook verify.
	pr, pw := io.Pipe()
	defer pw.Close()
	cliIdle := app.CLI{
		Stdin:   pr,
		Stdout:  &stdoutBuf,
		Stderr:  &stderrBuf,
		Presets: template.Presets{Dir: presets},
	}
	if code := cliIdle.Run([]string{"hook", "verify", root}); code != model.ExitDrift {
		t.Fatalf("expected exit 2 on failing step with idle stdin pipe, got %d", code)
	}

	// BLOCKED_REPORT.md also skips failing step.
	s.write("BLOCKED_REPORT.md", "blocked\n")
	s.run(0, "hook", "verify", root)
	s.remove("BLOCKED_REPORT.md")

	// Node preset skips undefined npm scripts in package.json.
	tsRoot := filepath.Join(tmp, "ts-app")
	s.root = tsRoot
	s.run(0, "new", tsRoot, "--preset", "ts-web", "--link-mode", "copy")
	s.write("package.json", `{"name":"ts-app","scripts":{"test":"echo \"Error: no test specified\" && exit 1"}}`)
	out, _ = s.run(0, "hook", "verify", tsRoot)
	if out != "" {
		t.Fatalf("expected clean stdout on ts-web skip, got %q", out)
	}
}

func TestHelpAndSpecImport(t *testing.T) {
	tmp := t.TempDir()
	presets := filepath.Join(tmp, "presets")
	s := cliTest{t: t, root: tmp, presets: presets, workDir: tmp}

	// Global help lists all subcommands; `help <cmd>` prints subcommand options.
	out, stderr := s.run(0, "help")
	if stderr != "" {
		t.Fatalf("unexpected help stderr: %q", stderr)
	}
	for _, cmd := range []string{"new <dir>", "init [dir]", "link [dir]", "sync [dir]", "status [dir]", "preset", "hook", "version", "update"} {
		contains(t, out, cmd)
	}
	out, stderr = s.run(0, "help", "new")
	if stderr != "" {
		t.Fatalf("unexpected subcommand help stderr: %q", stderr)
	}
	contains(t, out, "-spec")
	s.run(1, "help", "nonexistent")
	out, _ = s.run(0, "help")
	contains(t, out, "Verify or rebuild skill links and links.targets (legacy AGENTS.md links)")
	contains(t, out, "delegation rules in CORE.md (AGENTS.md in older projects)")

	// Import existing spec file via --spec.
	specFile := filepath.Join(tmp, "my-spec.md")
	if err := os.WriteFile(specFile, []byte("# My Spec\r\nRequirements here.\r\n"), 0644); err != nil {
		t.Fatal(err)
	}
	// --spec cannot be combined with --no-docs, and missing/dir spec paths are rejected.
	s.run(1, "new", "bad-combo", "--spec", specFile, "--no-docs", "--link-mode", "copy", "--no-hooks")
	s.run(1, "new", "bad-missing", "--spec", filepath.Join(tmp, "missing.md"), "--link-mode", "copy", "--no-hooks")
	s.run(1, "new", "bad-dir", "--spec", tmp, "--link-mode", "copy", "--no-hooks")

	s.root = filepath.Join(tmp, "spec-app")
	s.run(0, "new", "spec-app", "--preset", "go-cli", "--spec", "my-spec.md", "--link-mode", "copy", "--no-hooks")
	if got := s.read("docs/specs/000_source_spec.md"); got != "# My Spec\nRequirements here.\n" {
		t.Fatalf("unexpected imported spec content: %q", got)
	}
	contains(t, s.read("prompts/phase0.md"), "docs/specs/000_source_spec.md")
	contains(t, s.read("prompts/phase0.md"), "prompts/phases/")
	contains(t, s.read("prompts/README.md"), "prompts/phases/*.md")
	contains(t, s.read("prompts/add_feature.md"), "docs/specs/NNN_")
	contains(t, s.read("prompts/review.md"), "docs/design/")
	contains(t, s.read("docs/design/02_data_modeling.md"), "データベース")

	// Omitting --preset defaults to minimal (language-neutral).
	s.root = filepath.Join(tmp, "default-app")
	s.run(0, "new", "default-app", "--link-mode", "copy")
	var defaultCfg model.ReifuConfig
	if err := jsonc.Unmarshal([]byte(s.read(".reifu.jsonc")), &defaultCfg); err != nil {
		t.Fatal(err)
	}
	if defaultCfg.Project.Preset != "minimal" {
		t.Fatalf("expected default preset minimal, got %q", defaultCfg.Project.Preset)
	}
}

func TestVersionCommand(t *testing.T) {
	s := cliTest{t: t}
	for _, args := range [][]string{{"version"}, {"--version"}, {"-v"}} {
		out, stderr := s.run(0, args...)
		if stderr != "" {
			t.Fatalf("unexpected stderr for %v: %q", args, stderr)
		}
		contains(t, out, "reifu ")
	}

	out, stderr := s.run(0, "version", "--json")
	if stderr != "" {
		t.Fatalf("unexpected json stderr: %q", stderr)
	}
	var info app.VersionInfo
	if err := json.Unmarshal([]byte(out), &info); err != nil {
		t.Fatalf("invalid version json %q: %v", out, err)
	}
	if info.Version == "" || info.Commit == "" || info.GoVersion == "" || info.OS == "" || info.Arch == "" {
		t.Fatalf("incomplete version info: %+v", info)
	}

	out, stderr = s.run(0, "help", "version")
	if stderr != "" {
		t.Fatalf("unexpected help version stderr: %q", stderr)
	}
	contains(t, out, "-json")

	s.run(1, "version", "extra")
}

func TestSkillsCLI(t *testing.T) {
	root := t.TempDir()
	s := cliTest{t: t, root: root, workDir: root, homeDir: t.TempDir(), presets: t.TempDir()}
	s.run(model.ExitOK, "init", root)
	missing(t, filepath.Join(root, ".agents/skills"))
	missing(t, filepath.Join(root, ".claude/skills"))
	out, _ := s.run(model.ExitOK, "status", "--json")
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(out), &fields); err != nil {
		t.Fatal(err)
	}
	if _, exists := fields["skills"]; exists {
		t.Fatalf("unexpected skills field: %s", out)
	}

	const source = ".agents/skills/deploy-check"
	const target = ".claude/skills/deploy-check"
	const manual = ".claude/skills/local-only/SKILL.md"
	put := func(name, data string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(filepath.Join(root, name)), 0755); err != nil {
			t.Fatal(err)
		}
		s.write(name, data)
	}
	put(source+"/SKILL.md", "# Deploy check\n")
	put(source+"/scripts/check.sh", "#!/bin/sh\n")
	put(manual, "# Claude only\n")
	baseline := s.read(".reifu.state.json")
	out, _ = s.run(model.ExitOK, "sync", "--dry-run")
	contains(t, out, "Would update "+target)
	missing(t, filepath.Join(root, target))
	if got := s.read(".reifu.state.json"); got != baseline {
		t.Fatalf("dry run changed state: %s", got)
	}
	out, _ = s.run(model.ExitOK, "sync")
	contains(t, out, "Updated "+target)
	if got := s.read(target + "/SKILL.md"); got != "# Deploy check\n" {
		t.Fatal(got)
	}
	if got := s.read(target + "/scripts/check.sh"); got != "#!/bin/sh\n" {
		t.Fatal(got)
	}
	out, _ = s.run(model.ExitOK, "status", "--json")
	var report model.StatusReport
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatal(err)
	}
	if len(report.Skills) != 1 || report.Skills[0].Target != target || report.Skills[0].Status != model.LinkStatusOK ||
		(report.Skills[0].Mode != model.LinkModeSymlink && report.Skills[0].Mode != model.LinkModeJunction) {
		t.Fatalf("unexpected skill reports: %+v", report.Skills)
	}
	out, _ = s.run(model.ExitOK, "status")
	contains(t, out, target+"  OK (")
	s.run(model.ExitOK, "status", "--quiet")
	s.run(model.ExitOK, "link", "--check")

	s.remove(target)
	put(target+"/SKILL.md", "# Deploy check\n")
	put(target+"/scripts/check.sh", "#!/bin/sh\n")
	out, _ = s.run(model.ExitLinkIntegrity, "link", "--check")
	contains(t, out, target+"  COPY (copy)")
	s.run(model.ExitDrift, "status", "--quiet")
	s.run(model.ExitGeneral, "link")
	if got := s.read(target + "/scripts/check.sh"); got != "#!/bin/sh\n" {
		t.Fatal(got)
	}
	s.run(model.ExitOK, "link", "--force")
	s.run(model.ExitOK, "link", "--check")
	s.run(model.ExitOK, "status", "--quiet")

	s.remove(source + "/scripts/check.sh")
	s.remove(source + "/scripts")
	s.remove(source + "/SKILL.md")
	s.remove(source)
	out, _ = s.run(model.ExitOK, "sync")
	contains(t, out, "Updated "+target)
	missing(t, filepath.Join(root, target))
	if got := s.read(manual); got != "# Claude only\n" {
		t.Fatal(got)
	}
}

func TestInitAndLinkSkills(t *testing.T) {
	root := t.TempDir()
	s := cliTest{t: t, root: root, workDir: root, homeDir: t.TempDir(), presets: t.TempDir()}
	const source = ".agents/skills/example"
	const target = ".claude/skills/example"
	if err := os.MkdirAll(filepath.Join(root, source), 0755); err != nil {
		t.Fatal(err)
	}
	s.write(source+"/SKILL.md", "# Example\n")
	s.run(model.ExitOK, "init", root, "--dry-run")
	missing(t, filepath.Join(root, target))
	s.run(model.ExitOK, "init", root)
	if got := s.read(target + "/SKILL.md"); got != "# Example\n" {
		t.Fatal(got)
	}

	s.remove(target)
	s.remove(".claude/skills")
	s.remove(".claude/settings.json")
	s.remove(".claude")
	s.run(model.ExitOK, "link")
	if got := s.read(target + "/SKILL.md"); got != "# Example\n" {
		t.Fatal(got)
	}
	s.remove(source + "/SKILL.md")
	s.remove(source)
	s.run(model.ExitOK, "link")
	missing(t, filepath.Join(root, target))
}

func TestSkillsExternalDestination(t *testing.T) {
	outer := t.TempDir()
	root := filepath.Join(outer, "project")
	s := cliTest{t: t, root: root, workDir: outer, homeDir: t.TempDir(), presets: t.TempDir()}
	const source = ".agents/skills/example"
	const target = ".claude/skills/example"
	for _, dir := range []string{filepath.Join(root, source), filepath.Join(outer, "outside")} {
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
	}
	s.write(source+"/SKILL.md", "# Example\n")
	s.write("../outside/SKILL.md", "# Outside\n")
	s.run(model.ExitOK, "init", root)
	s.remove(target)
	if mode, err := fsx.EnsureDirLink(outer, "outside", "project/"+target, model.LinkModeAuto, false); err != nil || mode == model.LinkModeCopy {
		t.Fatalf("external link fixture: %s, %v", mode, err)
	}
	out, _ := s.run(model.ExitLinkIntegrity, "link", root, "--check")
	contains(t, out, target+"  DIFFERENT")
	out, _ = s.run(model.ExitDrift, "status", root, "--quiet", "--json")
	contains(t, out, `"status":"DIFFERENT"`)
	s.run(model.ExitOK, "link", root, "--force")
	s.run(model.ExitOK, "link", root, "--check")
	if got := s.read("../outside/SKILL.md"); got != "# Outside\n" {
		t.Fatal(got)
	}
}

func TestRunNotifyCLI(t *testing.T) {
	t.Setenv("REIFU_NO_NOTIFY", "1")
	s := phaseCLI(t)
	for _, tc := range []struct {
		flag string
		mode model.NotifyMode
	}{
		{"--notify", model.NotifyEnd},
		{"--notify=end", model.NotifyEnd},
		{"--notify=true", model.NotifyEnd},
		{"--notify=off", model.NotifyOff},
		{"--notify=false", model.NotifyOff},
	} {
		out, stderr := s.run(0, "run", tc.flag, "--dry-run", "--json")
		var plan runner.Plan
		parseCLIJSON(t, out, &plan)
		if plan.State.Notify != tc.mode || stderr != "" {
			t.Fatalf("%s: notify = %q, want %q, stderr = %q", tc.flag, plan.State.Notify, tc.mode, stderr)
		}
	}
	out, _ := s.run(0, "run", "--notify=phase", "--phase", "01_first", "--no-review", "--no-commit", "--json")
	var state model.RunState
	parseCLIJSON(t, out, &state)
	if state.Notify != model.NotifyPhase || state.Summary().Status != model.PhaseCompleted {
		t.Fatalf("unexpected state: %+v", state)
	}
	_, stderr := s.run(1, "run", "--notify=invalid")
	contains(t, stderr, "invalid notification mode")
}

func TestAgyDeniedCommandsCLI(t *testing.T) {
	s := phaseCLI(t)
	t.Setenv("REIFU_CLI_TEST_AGY_DENIED", "1")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := json.Marshal(model.ReifuConfig{
		Version: 1,
		Project: model.ProjectMeta{Preset: "minimal"},
		Runner: model.RunnerConfig{
			Implementer: "agy",
			Agents: map[string][]string{
				"agy": {exe, "-test.run=^TestPhaseAgentProcess$", "--", "implement", "--output-format", "stream-json", "--print={prompt}"},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	s.write(".reifu.jsonc", string(cfg)+"\n")
	s.git("add", ".reifu.jsonc")
	s.git("commit", "-qm", "configure agy mock")

	stdout, stderr := s.run(model.ExitDrift, "run", "--phase", "01_first", "--no-review", "--stream-json")
	contains(t, stderr, "go test ./...")
	contains(t, stderr, "permissions.allow_commands")
	events := parseRunEvents(t, stdout)
	last := events[len(events)-1]
	if last.Type != model.EventRunFailed || !slices.Equal(last.DeniedCommands, []string{"go test ./...", "Read file"}) {
		t.Fatalf("run_failed event = %+v", last)
	}

	logsOut, _ := s.run(model.ExitOK, "logs")
	contains(t, logsOut, "Denied commands")
	contains(t, logsOut, `"go test ./..."`)
	commands, tools, ok := strings.Cut(logsOut, "## Denied tools")
	if !ok || strings.Contains(commands, "Read file") || strings.Contains(tools, "allow_commands") || strings.Contains(tools, "runner.tools") {
		t.Fatalf("denial lists: %s", logsOut)
	}
	contains(t, commands, "permissions.allow_commands")
	contains(t, tools, `"Read file" は reifu のランでは使えません`)

	logsJSON, _ := s.run(model.ExitOK, "logs", "--json")
	var state model.RunState
	parseCLIJSON(t, logsJSON, &state)
	if len(state.Phases) != 1 || state.Phases[0].CommandsLog == "" || !slices.Equal(state.Phases[0].DeniedCommands, []string{"go test ./...", "Read file"}) {
		t.Fatalf("logs --json state = %+v", state)
	}

	rel := state.Phases[0].CommandsLog
	s.write(rel, "{")
	out, diagnostic := s.run(1, "logs")
	contains(t, diagnostic, rel)
	if strings.Contains(out, "Denied actions") {
		t.Fatalf("corrupt command history was rendered as legacy history: %s", out)
	}
	s.remove(rel)
	_, diagnostic = s.run(1, "logs")
	contains(t, diagnostic, "read command history")

	state.Phases[0].CommandsLog = ""
	checkpoint, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	s.write(".reifu.run.json", string(checkpoint))
	out, _ = s.run(model.ExitOK, "logs")
	contains(t, out, "## Denied actions")
	contains(t, out, `"go test ./..."`)
	contains(t, out, `"Read file"`)

	// A phase without denials has nothing to show, so a broken command log
	// for it must not make logs fail.
	state.Phases[0].CommandsLog = rel
	state.Phases[0].DeniedCommands = nil
	checkpoint, err = json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	s.write(".reifu.run.json", string(checkpoint))
	s.write(rel, "{")
	out, diagnostic = s.run(model.ExitOK, "logs")
	if strings.Contains(out, "## Denied") || strings.Contains(diagnostic, "read command history") {
		t.Fatalf("phase without denials read its command log: stdout=%s stderr=%s", out, diagnostic)
	}
	s.remove(rel)
	s.run(model.ExitOK, "logs")
}

func readLedgerCLI(t *testing.T, s cliTest) model.PhaseLedger {
	t.Helper()
	var ledger model.PhaseLedger
	if err := json.Unmarshal([]byte(s.read(model.PhaseLedgerPath)), &ledger); err != nil {
		t.Fatal(err)
	}
	return ledger
}

func TestPhaseLedgerCLI(t *testing.T) {
	s := phaseCLI(t)
	s.write("prompts/phases/03_third.md", "Implement 03_third\n")
	s.git("add", "prompts")
	s.git("commit", "-qm", "add third phase")

	// Run 01_first so that one phase is decided by a run without a ledger.
	out, _ := s.run(model.ExitOK, "run", "--phase", "01_first", "--json")
	var run1 model.RunState
	parseCLIJSON(t, out, &run1)
	s.remove(model.PhaseLedgerPath) // As in a project whose runs predate the ledger.
	s.git("add", "-A", "prompts")
	s.git("commit", "-qm", "drop ledger")

	out, _ = s.run(model.ExitOK, "phase", "list", "--json")
	var list model.PhaseListReport
	parseCLIJSON(t, out, &list)
	if list.Root != s.root || len(list.Phases) != 3 || list.Orphans == nil || len(list.Orphans) != 0 {
		t.Fatalf("unexpected list: %s", out)
	}
	if p := list.Phases[0]; p.Name != "01_first" || p.Status != model.LedgerCompleted || p.DecidedBy != model.DecidedByRun ||
		p.RunID != run1.RunID || p.At == nil || !p.At.Equal(run1.StartedAt) {
		t.Fatalf("unexpected run decision: %+v", p)
	}
	if p := list.Phases[1]; p.Name != "02_second" || p.Status != model.LedgerPending || p.DecidedBy != model.DecidedByNone || p.At != nil || p.RunID != "" {
		t.Fatalf("unexpected none decision: %+v", p)
	}
	for _, key := range []string{`"name"`, `"status"`, `"decided_by"`, `"at"`, `"run_id"`, `"orphans"`, `"root"`} {
		contains(t, out, key)
	}

	// Unknown names fail without writing, with a suggestion.
	head := s.git("rev-parse", "HEAD")
	out, stderr := s.run(model.ExitGeneral, "phase", "mark", "02_second", "02_secnd")
	contains(t, stderr, `unknown phase "02_secnd"`)
	contains(t, stderr, `"02_second"`)
	if out != "" {
		t.Fatalf("unexpected stdout: %q", out)
	}
	missing(t, filepath.Join(s.root, filepath.FromSlash(model.PhaseLedgerPath)))

	// --dry-run writes nothing and shows the planned ledger.
	out, _ = s.run(model.ExitOK, "phase", "mark", "02_SECOND", "--dry-run")
	contains(t, out, "would mark completed: 02_second")
	contains(t, out, `"source": "history"`)
	missing(t, filepath.Join(s.root, filepath.FromSlash(model.PhaseLedgerPath)))
	out, _ = s.run(model.ExitOK, "phase", "mark", "02_second", "--dry-run", "--json")
	var report model.PhaseMarkReport
	parseCLIJSON(t, out, &report)
	if !report.DryRun || !slices.Equal(report.Changed, []string{"02_second"}) || report.Commit != "" {
		t.Fatalf("unexpected dry run: %s", out)
	}
	missing(t, filepath.Join(s.root, filepath.FromSlash(model.PhaseLedgerPath)))

	// mark commits only the ledger, leaving other staged and unstaged changes alone.
	s.write("staged.txt", "staged\n")
	s.git("add", "staged.txt")
	s.write("unstaged.txt", "unstaged\n")
	s.write("prompts/review.md", "Review this phase (edited)\n")
	out, _ = s.run(model.ExitOK, "phase", "mark", "03_third", "02_SECOND", "02_second", "--dir", s.root, "--json")
	report = model.PhaseMarkReport{}
	parseCLIJSON(t, out, &report)
	if report.DryRun || !slices.Equal(report.Changed, []string{"02_second", "03_third"}) || len(report.Unchanged) != 0 || report.Commit == "" {
		t.Fatalf("unexpected mark: %s", out)
	}
	if got := s.git("log", "-1", "--format=%s"); got != "chore(phase): mark completed 02_second, 03_third" {
		t.Fatalf("unexpected commit message %q", got)
	}
	if got := s.git("rev-parse", "--short", "HEAD"); got != report.Commit {
		t.Fatalf("report commit %q, HEAD %q", report.Commit, got)
	}
	if got := s.git("rev-parse", "HEAD~1"); got != head {
		t.Fatal("mark made more than one commit")
	}
	if files := s.git("show", "--name-only", "--format=", "HEAD"); files != model.PhaseLedgerPath {
		t.Fatalf("mark committed %q", files)
	}
	if got := s.git("diff", "--cached", "--name-only"); got != "staged.txt" {
		t.Fatalf("staged files changed: %q", got)
	}
	if got := s.git("diff", "--name-only"); got != "prompts/review.md" {
		t.Fatalf("unstaged files changed: %q", got)
	}
	if got := s.git("ls-files", "--others", "--exclude-standard", "--", "unstaged.txt"); got != "unstaged.txt" {
		t.Fatalf("untracked file missing: %q", got)
	}
	// The import from run history went into the same commit.
	ledger := readLedgerCLI(t, s)
	if e := ledger.Phases["01_first"]; e.Source != model.LedgerSourceHistory || e.RunID != run1.RunID || e.Status != model.LedgerCompleted {
		t.Fatalf("missing history import: %+v", ledger)
	}
	for _, name := range []string{"02_second", "03_third"} {
		if e := ledger.Phases[name]; e.Source != model.LedgerSourceManual || e.Status != model.LedgerCompleted || e.RunID != "" {
			t.Fatalf("unexpected manual entry %s: %+v", name, e)
		}
	}
	contains(t, s.git("show", "HEAD:"+model.PhaseLedgerPath), `"source": "history"`)
	checkPendingPhases(t, s)

	// All unchanged: no write and no commit.
	before, head := s.read(model.PhaseLedgerPath), s.git("rev-parse", "HEAD")
	out, _ = s.run(model.ExitOK, "phase", "mark", "01_first", "02_second", "--json")
	report = model.PhaseMarkReport{}
	parseCLIJSON(t, out, &report)
	if len(report.Changed) != 0 || !slices.Equal(report.Unchanged, []string{"01_first", "02_second"}) || report.Commit != "" {
		t.Fatalf("unexpected unchanged mark: %s", out)
	}
	if s.read(model.PhaseLedgerPath) != before || s.git("rev-parse", "HEAD") != head {
		t.Fatal("unchanged mark wrote or committed")
	}

	// unmark fixes a mistaken mark, even over the older completed run.
	out, _ = s.run(model.ExitOK, "phase", "unmark", "01_first", "03_third")
	contains(t, out, "marked pending: 01_first, 03_third")
	if got := s.git("log", "-1", "--format=%s"); got != "chore(phase): mark pending 01_first, 03_third" {
		t.Fatalf("unexpected commit message %q", got)
	}
	checkPendingPhases(t, s, "01_first", "03_third")
	out, _ = s.run(model.ExitOK, "phase", "list")
	contains(t, out, "DECIDED BY")
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "01_first") && (!strings.Contains(line, "pending") || !strings.Contains(line, "ledger")) {
			t.Fatalf("unexpected list line %q", line)
		}
	}

	// --no-commit writes without committing.
	head = s.git("rev-parse", "HEAD")
	s.run(model.ExitOK, "phase", "mark", "03_third", "--no-commit")
	if s.git("rev-parse", "HEAD") != head || readLedgerCLI(t, s).Phases["03_third"].Status != model.LedgerCompleted {
		t.Fatal("--no-commit should write without committing")
	}
	contains(t, s.git("status", "--porcelain", "--", model.PhaseLedgerPath), "M")

	// Orphans: ledger names without phase files.
	s.remove("prompts/phases/03_third.md")
	out, _ = s.run(model.ExitOK, "phase", "list", s.root, "--json")
	list = model.PhaseListReport{}
	parseCLIJSON(t, out, &list)
	if len(list.Phases) != 2 || !slices.Equal(list.Orphans, []string{"03_third"}) {
		t.Fatalf("unexpected orphans: %s", out)
	}
	out, _ = s.run(model.ExitOK, "phase", "list")
	contains(t, out, "without a phase file: 03_third")
	_, stderr = s.run(model.ExitGeneral, "phase", "mark", "03_third")
	contains(t, stderr, `unknown phase "03_third"`)

	// A corrupt ledger is an error for phase, but status skips it.
	s.write(model.PhaseLedgerPath, "{broken\n")
	_, stderr = s.run(model.ExitGeneral, "phase", "list")
	contains(t, stderr, model.PhaseLedgerPath)
	_, stderr = s.run(model.ExitGeneral, "phase", "unmark", "01_first")
	contains(t, stderr, model.PhaseLedgerPath)
	if s.read(model.PhaseLedgerPath) != "{broken\n" {
		t.Fatal("corrupt ledger was overwritten")
	}
	_, stderr = s.run(model.ExitGeneral, "run", "--dry-run")
	contains(t, stderr, model.PhaseLedgerPath)
	checkPendingPhases(t, s, "02_second")
	s.remove(model.PhaseLedgerPath)

	// mark/unmark fail while a run holds the lock; list still works.
	locked := make(chan struct{})
	release := make(chan struct{})
	done := make(chan error)
	go func() {
		done <- fsx.WithNamedFileLock(s.root, ".reifu/run.lock", func() error {
			close(locked)
			<-release
			return nil
		})
	}()
	<-locked
	_, stderr = s.run(model.ExitGeneral, "phase", "mark", "01_first")
	contains(t, stderr, "run is in progress")
	s.run(model.ExitOK, "phase", "list")
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	missing(t, filepath.Join(s.root, filepath.FromSlash(model.PhaseLedgerPath)))

	// Help, usage errors and the home directory guard.
	out, _ = s.run(model.ExitOK, "help")
	contains(t, out, "phase")
	out, _ = s.run(model.ExitOK, "help", "phase")
	contains(t, out, "unmark <name>...")
	out, _ = s.run(model.ExitOK, "help", "phase", "mark")
	contains(t, out, "Usage: reifu phase mark [options] <name>...")
	contains(t, out, "-no-commit")
	_, stderr = s.run(model.ExitGeneral, "phase", "mark")
	contains(t, stderr, "at least one phase name")
	s.run(model.ExitGeneral, "phase", "bogus")
	s.homeDir = s.root
	_, stderr = s.run(model.ExitGeneral, "phase", "list")
	contains(t, stderr, "user home directory")
	_, stderr = s.run(model.ExitGeneral, "phase", "mark", "01_first")
	contains(t, stderr, "user home directory")
}

func TestPhaseLedgerOutsideGitCLI(t *testing.T) {
	root := t.TempDir()
	s := cliTest{t: t, root: root, workDir: root}
	if err := os.MkdirAll(filepath.Join(root, "prompts", "phases"), 0755); err != nil {
		t.Fatal(err)
	}
	s.write("prompts/phases/01_first.md", "Implement 01_first\n")
	out, stderr := s.run(model.ExitOK, "phase", "mark", "01_first", "--json")
	contains(t, stderr, "did not commit")
	var report model.PhaseMarkReport
	parseCLIJSON(t, out, &report)
	if report.Commit != "" || !slices.Equal(report.Changed, []string{"01_first"}) {
		t.Fatalf("unexpected report: %s", out)
	}
	if e := readLedgerCLI(t, s).Phases["01_first"]; e.Status != model.LedgerCompleted || e.Source != model.LedgerSourceManual {
		t.Fatalf("unexpected ledger entry %+v", e)
	}
	data := s.read(model.PhaseLedgerPath)
	if strings.ContainsRune(data, '\r') || !strings.HasSuffix(data, "}\n") || !strings.Contains(data, "\n  \"phases\": {\n    \"01_first\": {\n      \"status\"") {
		t.Fatalf("unexpected ledger format %q", data)
	}
}

func TestRunSkipCompletedFromLedgerCLI(t *testing.T) {
	s := phaseCLI(t)
	// Fresh clone: no run history, but the committed ledger marks 01_first.
	s.run(model.ExitOK, "phase", "mark", "01_first")
	checkPendingPhases(t, s, "02_second")
	out, stderr := s.run(model.ExitOK, "run", "--stream-json")
	contains(t, stderr, "完了済みフェーズ 1 件をスキップしました: 01_first（再実行するには --force）")
	if strings.Contains(stderr, "starting all phases") {
		t.Fatalf("unexpected fallback warning when ledger exists: %q", stderr)
	}
	events := parseRunEvents(t, out)
	var started []string
	for _, event := range events {
		if event.Type == model.EventPhaseStarted {
			started = append(started, event.Phase)
		}
	}
	if !slices.Equal(started, []string{"02_second"}) {
		t.Fatalf("executed %v, want [02_second]", started)
	}
	end := events[len(events)-1].State
	if end == nil || end.Summary().Completed != 1 || end.Summary().Total != 1 || end.Phases[0].Name != "02_second" {
		t.Fatalf("unexpected final state: %s", out)
	}
	missing(t, filepath.Join(s.root, "implement-01_first.txt"))
	out, _ = s.run(model.ExitOK, "logs")
	contains(t, out, "completed (1/1 completed)")
	out, _ = s.run(model.ExitOK, "logs", "--review")
	contains(t, out, "mock review 02_second")
	checkPendingPhases(t, s)

	// Ensure the ledger timestamp is strictly older than the next run even on fast hosts.
	ledger := readLedgerCLI(t, s)
	e := ledger.Phases["01_first"]
	e.At = time.Now().UTC().Add(-time.Minute).Truncate(time.Second)
	ledger.Phases["01_first"] = e
	raw, err := json.MarshalIndent(ledger, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	s.write(model.PhaseLedgerPath, string(raw)+"\n")
	s.git("add", "--", model.PhaseLedgerPath)
	s.git("commit", "-qm", "backdate ledger")

	// A later --phase --force run that fails makes the ledger-completed phase pending again.
	t.Setenv("REIFU_CLI_TEST_FAIL_REVIEW", "01_first")
	s.run(model.ExitDrift, "run", "--phase", "01_first", "--force", "--json")
	checkPendingPhases(t, s, "01_first")
	out, _ = s.run(model.ExitOK, "phase", "list", "--json")
	var list model.PhaseListReport
	parseCLIJSON(t, out, &list)
	if p := list.Phases[0]; p.Status != model.LedgerPending || p.DecidedBy != model.DecidedByRun {
		t.Fatalf("unexpected decision after failed run: %+v", p)
	}
}

func TestRunAgentAndReviewFlags(t *testing.T) {
	s := phaseCLI(t)
	for _, name := range []string{"--agent", "--implementer"} {
		out, _ := s.run(0, "run", "--dry-run", "--json", name, "builder", "--review-retries", "9")
		var plan runner.Plan
		parseCLIJSON(t, out, &plan)
		if plan.Agent.Name != "builder" || plan.State.Agent != "builder" ||
			plan.ReviewRetries != 9 || plan.State.ReviewRetries != 9 || strings.Contains(out, "\"implementer\"") {
			t.Fatalf("%s generated incorrect JSON: %s", name, out)
		}
	}
	for _, tc := range []struct {
		flags []string
		want  string
	}{
		{[]string{"--agent=", "--implementer=builder"}, "--agent and --implementer"},
		{[]string{"--resume", "--fix"}, "--fix and --resume"},
		{[]string{"--review-retries", "-1"}, "between 0 and 9"},
		{[]string{"--review-retries", "10"}, "between 0 and 9"},
	} {
		_, stderr := s.run(1, append([]string{"run", "--dry-run"}, tc.flags...)...)
		contains(t, stderr, tc.want)
	}
	out, _ := s.run(0, "run", "--dry-run", "--json", "--fix", "--reviewer", "codex")
	var plan runner.Plan
	parseCLIJSON(t, out, &plan)
	if !plan.ReviewFix || !plan.State.ReviewFix || plan.Reviewer == nil ||
		!slices.Contains(plan.Reviewer.Argv, "workspace-write") {
		t.Fatalf("incorrect editable review plan: %s", out)
	}
}

func TestLinkCoreLayout(t *testing.T) {
	root := t.TempDir()
	s := cliTest{t: t, root: root, workDir: root, homeDir: t.TempDir(), presets: t.TempDir()}
	s.run(model.ExitOK, "init", root)
	cfg := s.read(".reifu.jsonc")
	const emptyTargets = `"links": {"mode":"auto","targets":[]}`
	contains(t, cfg, emptyTargets)
	withTargets := func(target string) string {
		return strings.Replace(cfg, emptyTargets, `"links": {"mode":"auto","targets":["`+target+`"]}`, 1)
	}

	// CORE.md layout: --check inspects only skill links, so no skills means Exit 0.
	out, _ := s.run(model.ExitOK, "link", root, "--check", "--json")
	contains(t, out, `"links":[]`)

	// links.targets: [] rebuilds skill links without AGENTS.md.
	const source = ".agents/skills/example"
	const target = ".claude/skills/example"
	if err := os.MkdirAll(filepath.Join(root, source), 0755); err != nil {
		t.Fatal(err)
	}
	s.write(source+"/SKILL.md", "# Example\n")
	s.remove("AGENTS.md")
	s.run(model.ExitLinkIntegrity, "link", root, "--check")
	s.run(model.ExitOK, "link", root)
	if got := s.read(target + "/SKILL.md"); got != "# Example\n" {
		t.Fatal(got)
	}
	s.run(model.ExitOK, "link", root, "--check")

	// Legacy links.targets still require AGENTS.md.
	s.write(".reifu.jsonc", withTargets("CLAUDE.md"))
	_, stderr := s.run(model.ExitGeneral, "link", root)
	contains(t, stderr, "AGENTS.md")

	// CORE.md is a protected entry file and cannot be a link target.
	s.write("AGENTS.md", "# Agents\n")
	core := s.read("CORE.md")
	s.write(".reifu.jsonc", withTargets("CORE.md"))
	s.run(model.ExitGeneral, "link", root)
	s.run(model.ExitGeneral, "link", root, "--check")
	if got := s.read("CORE.md"); got != core {
		t.Fatalf("CORE.md changed:\n%s", got)
	}
}
