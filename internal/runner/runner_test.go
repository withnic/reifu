package runner

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/withnic/reifu/internal/model"
	"github.com/withnic/reifu/internal/sysenv"
)

func TestHelperAgentProcess(t *testing.T) {
	env, pos := parseHelperArgs()
	if helperEnv(env, "REIFU_HELPER_AGENT") != "1" {
		return
	}
	appendEnvLog(t, env, "agent")
	mode := helperEnv(env, "REIFU_HELPER_MODE")
	if mode == "grandchild" {
		put(t, ".", "grandchild-started.txt", "started\n")
		time.Sleep(1500 * time.Millisecond)
		put(t, ".", "orphan.txt", "survived the timeout\n")
		os.Exit(0)
	}
	if mode == "tree" {
		child := exec.Command(os.Args[0], "-test.run=^TestHelperAgentProcess$", "--", "--env", "REIFU_HELPER_AGENT=1", "--env", "REIFU_HELPER_MODE=grandchild", "grandchild")
		if err := child.Start(); err != nil {
			t.Fatal(err)
		}
		time.Sleep(10 * time.Second)
		os.Exit(0)
	}
	if mode == "silent-noop" {
		if text := helperEnv(env, "REIFU_NOOP_TEXT"); text != "" {
			fmt.Fprintln(os.Stdout, text)
		}
		os.Exit(0)
	}
	if mode == "agy-stream" {
		role := "implement"
		if len(pos) > 0 {
			role = pos[0]
		}
		scenario := helperEnv(env, "REIFU_AGY_SCENARIO")
		verdict := ""
		// One command serves both roles here; the review prompt carries the verdict instruction.
		if slices.ContainsFunc(pos, func(arg string) bool { return strings.Contains(arg, "REIFU_REVIEW: pass") }) {
			verdict = `\nREIFU_REVIEW: pass\n`
		}
		switch scenario {
		case "success":
			put(t, ".", "agy-"+role+".txt", "ok "+role+"\n")
			fmt.Fprintln(os.Stdout, `{"event":"init","conversation_id":"c1","init":{"cwd":".","permission_mode":"request-review"}}`)
			fmt.Fprintln(os.Stdout, `{"event":"step_update","step_update":{"step_index":1,"state":"ACTIVE","step_type":"tool","tool_name":"run_command","tool_info":{"name":"run_command","parameters":{"CommandLine":"go test ./..."}}}}`)
			fmt.Fprintln(os.Stdout, `{"event":"step_update","step_update":{"step_index":1,"state":"DONE","step_type":"tool","tool_name":"run_command","tool_info":{"name":"run_command","parameters":{"CommandLine":"go test ./..."},"output":"PASS\n"}}}`)
			fmt.Fprintln(os.Stdout, `{"event":"step_update","step_update":{"step_index":2,"state":"ACTIVE","step_type":"agent_response","text_delta":"Completed "}}`)
			fmt.Fprintln(os.Stdout, `{"event":"step_update","step_update":{"step_index":2,"state":"DONE","step_type":"agent_response","text_delta":"`+role+`.\n`+verdict+`"}}`)
			fmt.Fprintln(os.Stdout, `{"event":"result","result":{"conversation_id":"c1","status":"SUCCESS","response":"Completed `+role+`.\n`+verdict+`","num_turns":1}}`)
		case "denied":
			fmt.Fprintln(os.Stdout, `{"event":"init","conversation_id":"c2","init":{"cwd":".","permission_mode":"request-review"}}`)
			fmt.Fprintln(os.Stdout, `{"event":"step_update","step_update":{"step_index":1,"state":"ACTIVE","step_type":"tool","tool_name":"run_command","tool_info":{"name":"run_command","parameters":{"CommandLine":"cargo test --all"}}}}`)
			fmt.Fprintln(os.Stdout, `{"event":"step_update","step_update":{"step_index":1,"state":"ERROR","step_type":"tool","tool_name":"run_command","tool_info":{"name":"run_command","parameters":{"CommandLine":"cargo test --all"},"error":{"type":"TOOL_ERROR","message":"permission check failed for unsandboxed \"cargo test --all\": user denied permission to run command:\ncargo test --all"}}}}`)
			fmt.Fprintln(os.Stderr, `jetski: no output produced — a tool required the "command" permission that headless mode cannot prompt for, so it was auto-denied.`)
			fmt.Fprintln(os.Stdout, `{"event":"result","result":{"conversation_id":"c2","status":"SUCCESS","response":"","num_turns":1,"denied_actions":[{"action":"command","display_name":"Bash"}]}}`)
		case "denied-report":
			if role != "spec" {
				put(t, ".", "gate-ok", "ready\n")
			}
			report := helperEnv(env, "REIFU_TEST_REPORT")
			input, err := io.ReadAll(os.Stdin)
			if err != nil {
				t.Fatal(err)
			}
			if role != "spec" && strings.Contains(string(input), "REIFU_REVIEW: pass") {
				report = "REIFU_REVIEW: pass"
			}
			fmt.Fprintf(os.Stdout, `{"event":"result","result":{"status":%q,"response":%q,"denied_actions":[{"action":"command","display_name":"git status"}]}}`+"\n", helperEnv(env, "REIFU_TEST_STATUS"), report)
		case "empty-response":
			fmt.Fprintln(os.Stdout, `{"event":"init","conversation_id":"c3","init":{"cwd":"."}}`)
			fmt.Fprintln(os.Stdout, `{"event":"result","result":{"conversation_id":"c3","status":"SUCCESS","response":"   \n","num_turns":1}}`)
		case "error-status":
			fmt.Fprintln(os.Stdout, `{"event":"init","conversation_id":"c4","init":{"cwd":"."}}`)
			fmt.Fprintln(os.Stdout, `{"event":"result","result":{"conversation_id":"c4","status":"ERROR","response":"","error":"model quota exceeded","num_turns":0}}`)
		case "deny-rule-ok":
			put(t, ".", "agy-"+role+".txt", "safe "+role+"\n")
			fmt.Fprintln(os.Stdout, `{"event":"init","conversation_id":"c5","init":{"cwd":"."}}`)
			fmt.Fprintln(os.Stdout, `{"event":"step_update","step_update":{"step_index":1,"state":"DONE","step_type":"tool","tool_name":"run_command","tool_info":{"name":"run_command","parameters":{"CommandLine":"go version"},"output":"go1.27\n"}}}`)
			fmt.Fprintln(os.Stdout, `{"event":"step_update","step_update":{"step_index":2,"state":"ERROR","step_type":"tool","tool_name":"run_command","tool_info":{"name":"run_command","parameters":{"CommandLine":"git push --help"},"error":{"type":"TOOL_ERROR","message":"permission check failed for unsandboxed \"git push --help\": Permission denied for unsandboxed(git push --help). Matches user-configured deny rule."}}}}`)
			fmt.Fprintln(os.Stdout, `{"event":"result","result":{"conversation_id":"c5","status":"SUCCESS","response":"Done safely.\n`+verdict+`","num_turns":1}}`)
		case "json-denied":
			fmt.Fprintln(os.Stdout, `{"conversation_id":"c6","status":"SUCCESS","response":"","num_turns":1,"denied_actions":[{"action":"command","display_name":"Bash"}]}`)
		case "malformed":
			fmt.Fprintln(os.Stdout, `{not valid json`)
			fmt.Fprintln(os.Stdout, `plain text line`)
		case "truncated":
			fmt.Fprintln(os.Stdout, `{"event":"init","conversation_id":"c7","init":{"cwd":"."}}`)
			fmt.Fprintln(os.Stdout, `{"event":"step_update","step_update":{"step_index":1,"state":"ACTIVE","step_type":"tool","tool_name":"run_command","tool_info":{"name":"run_command","parameters":{"CommandLine":"go build ./..."}}}}`)
		case "unknown-event":
			put(t, ".", "agy-"+role+".txt", "ok "+role+"\n")
			fmt.Fprintln(os.Stdout, `{"event":"future_telemetry","future_telemetry":{"ok":true}}`)
			fmt.Fprintln(os.Stdout, `{"event":"result","result":{"conversation_id":"c8","status":"SUCCESS","response":"Handled future event.\n`+verdict+`","num_turns":1}}`)
		}
		os.Exit(0)
	}
	if mode == "claude-stream" {
		input, err := io.ReadAll(os.Stdin)
		if err != nil {
			t.Fatal(err)
		}
		role, text := "implement", "Implemented."
		if strings.Contains(string(input), "REIFU_REVIEW: pass") {
			role, text = "review", `Reviewed.\nREIFU_REVIEW: pass`
		}
		fmt.Fprintln(os.Stdout, claudeInit)
		switch helperEnv(env, "REIFU_CLAUDE_SCENARIO") {
		case "mixed-denials":
			fmt.Fprintln(os.Stdout, `{"type":"result","subtype":"success","result":"done","permission_denials":[{"tool_name":"Monitor"},{"tool_name":"Bash","tool_input":{"command":"npm test"}},{"tool_name":"Read"},{"tool_name":"mcp__x__y"}]}`)
			os.Exit(0)
		case "spec-denied":
			fmt.Fprintln(os.Stdout, `{"type":"result","subtype":"success","result":"REIFU_REVIEW: pass","permission_denials":[{"tool_name":"Bash","tool_input":{"command":"git status"}}]}`)
			os.Exit(0)
		case "success":
			put(t, ".", "claude-"+role+".txt", "ok "+role+"\n")
			fmt.Fprintln(os.Stdout, claudeBashUse)
			fmt.Fprintln(os.Stdout, claudeBashResult)
		case "denied":
			fmt.Fprintln(os.Stdout, claudeWriteUse)
			fmt.Fprintln(os.Stdout, claudeWriteDeny)
			fmt.Fprintln(os.Stdout, claudeWriteError)
		}
		fmt.Fprintln(os.Stdout, `{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"`+text+`"}]}}`)
		fmt.Fprintln(os.Stdout, `{"type":"result","subtype":"success","is_error":false,"result":"`+text+`","permission_denials":[]}`)
		os.Exit(0)
	}
	if mode == "prompt-arg" {
		input, err := io.ReadAll(os.Stdin)
		if err != nil {
			t.Fatal(err)
		}
		if len(input) != 0 {
			fmt.Fprintf(os.Stderr, "expected empty stdin in prompt-arg mode, got %d bytes\n", len(input))
			os.Exit(4)
		}
		var role, prompt string
		if len(pos) >= 2 {
			role = pos[0]
			raw := pos[1]
			if after, ok := strings.CutPrefix(raw, "--print="); ok {
				prompt = after
			} else {
				prompt = raw
			}
		}
		put(t, ".", "captured-"+role+".txt", prompt)
		fmt.Fprintf(os.Stdout, "arg-%s ok\n", role)
		if role == "review" {
			fmt.Fprintln(os.Stdout, "REIFU_REVIEW: pass")
		}
		os.Exit(0)
	}
	input, err := io.ReadAll(os.Stdin)
	if err != nil {
		t.Fatal(err)
	}
	role := ""
	if len(pos) > 0 {
		role = pos[len(pos)-1]
	} else {
		role = os.Args[len(os.Args)-1]
	}
	text := string(input)
	if path := helperEnv(env, "REIFU_HELPER_PROMPT_LOG"); path != "" {
		appendPromptLog(t, path, text)
	}
	if mode == "review-loop" {
		switch {
		case role == "review":
			if !strings.Contains(text, "ファイルの作成・編集・削除は一切行わず") {
				t.Fatal("missing read-only instructions")
			}
			_, err := os.Stat("review-fixed.txt")
			if err == nil && (!strings.Contains(text, "## Review fix diff stat") || !strings.Contains(text, "review-fixed.txt")) {
				t.Fatal("the next review does not show the uncommitted fixes")
			}
			if err != nil && helperEnv(env, "REIFU_HELPER_VERDICT") == "none" {
				fmt.Fprintln(os.Stdout, "fix the review issue")
				os.Exit(0)
			}
			if err == nil && helperEnv(env, "REIFU_HELPER_KEEP_FAILING") == "" {
				fmt.Fprintln(os.Stdout, "REIFU_REVIEW: pass")
			} else {
				fmt.Fprintln(os.Stdout, strings.Repeat("x", 17<<10))
				fmt.Fprintln(os.Stdout, "fix the review issue\nREIFU_REVIEW: fail")
			}
			os.Exit(0)
		case strings.Contains(text, "## レビュー差し戻し"):
			if !strings.Contains(text, "fix the review issue") ||
				!strings.Contains(text, "テストの削除・緩和・スキップは禁止") ||
				!strings.Contains(text, "REIFU_IMPLEMENT: incomplete") ||
				strings.Contains(text, strings.Repeat("x", 16<<10)) {
				t.Fatal("incorrect review fix prompt")
			}
			put(t, ".", "review-fixed.txt", "fixed\n")
			switch helperEnv(env, "REIFU_HELPER_FIX") {
			case "incomplete":
				fmt.Fprintln(os.Stdout, "half done\nREIFU_IMPLEMENT: incomplete")
			case "blocked":
				put(t, ".", blockedReport, "blocked\n")
			}
			fmt.Fprintln(os.Stdout, "review issue fixed")
			os.Exit(0)
		}
	}
	if strings.Contains(text, "reifu のゲートが失敗しました") {
		// A gate fix request (gate_test.go): keep the prompt and, unless the
		// mode says the agent cannot fix it, make the gate pass.
		prev, _ := os.ReadFile("gate-fix-prompts.txt")
		put(t, ".", "gate-fix-prompts.txt", string(prev)+role+"\n"+text+"\n")
		switch mode {
		case "gate-never":
		case "gate-escalate", "gate-escalate-stop":
			switch {
			case strings.Contains(text, "回目・Level 1"):
				fmt.Fprintln(os.Stdout, "FAIL_REASON: local patch in target | caller expects different type")
			case strings.Contains(text, "回目・Level 2"):
				fmt.Fprintln(os.Stdout, "FAIL_REASON: widened interface | shared state conflict")
			case strings.Contains(text, "回目・Level 3"):
				if mode == "gate-escalate-stop" {
					fmt.Fprintln(os.Stdout, "FAIL_REASON: simple pivot | missing external dependency")
				} else {
					put(t, ".", "gate-ok", "pivoted by "+role+"\n")
				}
			}
		default:
			put(t, ".", "gate-ok", "fixed by "+role+"\n")
		}
		os.Exit(0)
	}
	// The phase prompt starts with the phase name; reifu appends its report instructions.
	phase := strings.TrimSpace(strings.SplitN(strings.TrimSpace(text), "\n", 2)[0])
	if role == "review" {
		if strings.Contains(text, "Review the combined changes between Git commits ") {
			fmt.Fprintln(os.Stdout, helperEnv(env, "REIFU_HELPER_VERDICT"))
			os.Exit(0)
		}
		phase = strings.TrimPrefix(strings.SplitN(text, "\n", 2)[0], "# Phase ")
		if !strings.Contains(text, "Implementation commit:") || !strings.Contains(text, "review instructions") {
			t.Fatal("missing review prompt context")
		}
	}
	if mode == "timeout" {
		time.Sleep(10 * time.Second)
	}
	if mode == "block" {
		put(t, ".", blockedReport, "blocked\n")
		os.Exit(0)
	}
	fmt.Fprintf(os.Stdout, "%s %s\r\n", role, phase)
	if role == "review" {
		verdict := helperEnv(env, "REIFU_HELPER_VERDICT")
		if verdict == "" {
			verdict = "REIFU_REVIEW: pass"
		}
		fmt.Fprintf(os.Stdout, "%s\r\n", verdict)
	}
	if role == "implement" {
		if report := helperEnv(env, "REIFU_HELPER_IMPLEMENT_REPORT"); report != "" {
			fmt.Fprintln(os.Stdout, report)
		}
	}
	fmt.Fprint(os.Stderr, "stderr output\r\n")
	if mode == "heartbeat" {
		time.Sleep(100 * time.Millisecond)
		fmt.Fprintln(os.Stdout, "after heartbeat")
	}
	if mode == "follow" {
		limit := time.Now().Add(10 * time.Second)
		for {
			if _, err := os.Stat("proceed"); err == nil {
				break
			}
			if time.Now().After(limit) {
				t.Fatal("follower did not observe agent output")
			}
			time.Sleep(10 * time.Millisecond)
		}
		fmt.Fprintln(os.Stdout, "final output")
	}
	if role == "review" && mode == "fail-review" {
		os.Exit(3)
	}
	if role == "review" && mode == "review-noop" {
		os.Exit(0) // The review finds nothing to fix.
	}
	put(t, ".", phase+"-"+role+".txt", role+" "+phase+"\n")
	if mode == "self-commit" {
		gitOK(t, ".", "add", phase+"-"+role+".txt")
		gitOK(t, ".", "commit", "-m", "agent "+role+" "+phase)
	}
	os.Exit(0)
}

func put(t *testing.T, root, name, body string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
}

// skipMedium skips a Medium test (spec 043 §2.12): one that starts a child
// process (Git, the helper agent built from this test binary, a shell).
func skipMedium(t *testing.T) {
	t.Helper()
	if testing.Short() {
		t.Skip("medium: starts processes")
	}
}

// fixture prepares the helper agents (this test binary), so every test that
// uses it is Medium.
func fixture(t *testing.T, withGit bool) (Options, *bytes.Buffer) {
	t.Helper()
	if !withGit {
		skipMedium(t)
		root := t.TempDir()
		put(t, root, "prompts/phases/02_beta.md", "02_beta\n")
		put(t, root, "prompts/phases/01_alpha.md", "01_alpha\n")
		put(t, root, reviewPrompt, "review instructions\n")
		return fixtureOptions(t, root, false)
	}
	return fixtureFromTemplate(t, "fixture", nil)
}

func fixtureFromTemplate(t *testing.T, templateKey string, derive func(dir string) error) (Options, *bytes.Buffer) {
	t.Helper()
	skipMedium(t)
	root := t.TempDir()
	t.Cleanup(func() { makeWritable(filepath.Join(root, ".git")) })
	if derive == nil {
		copyGitTemplate(t, templateKey, root, initBaseFixtureTemplate)
	} else {
		copyBaseDerivedGitTemplate(t, templateKey, root, derive)
	}
	return fixtureOptions(t, root, true)
}

func fixtureOptions(t *testing.T, root string, withGit bool) (Options, *bytes.Buffer) {
	t.Helper()
	exe, err := filepath.Abs(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	var progress bytes.Buffer
	emptyAfterRun := model.CommandList{}
	return Options{Root: root, Timeout: 5 * time.Second, Progress: &progress, NoCommit: !withGit,
		Config: model.ReifuConfig{Runner: model.RunnerConfig{
			Implementer: "builder", Reviewer: "critic", Agents: map[string][]string{
				"builder": {exe, "-test.run=^TestHelperAgentProcess$", "--", "--env", "REIFU_HELPER_AGENT=1", "implement"},
				"critic":  {exe, "-test.run=^TestHelperAgentProcess$", "--", "--env", "REIFU_HELPER_AGENT=1", "review"},
			},
			Hooks: &model.RunnerHooksConfig{AfterRun: &emptyAfterRun},
		}},
	}, &progress
}

func gitOK(t *testing.T, root string, args ...string) string {
	t.Helper()
	skipMedium(t)
	out, err := git(context.Background(), root, args...)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func requireContains(t *testing.T, body string, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if !strings.Contains(body, part) {
			t.Errorf("%q does not contain %q", body, part)
		}
	}
}

func TestInspectStatusEmpty(t *testing.T) {
	t.Setenv("PATH", "")
	cfg := model.ReifuConfig{Runner: model.RunnerConfig{Agents: map[string][]string{
		"missing": {"./missing-executable"},
	}}}
	status := InspectStatus(context.Background(), t.TempDir(), cfg)
	if status.GitRepo || status.GitDirty || status.Blocked || status.Phases == nil ||
		len(status.Phases) != 0 || status.LatestRun != nil {
		t.Fatalf("unexpected empty status: %+v", status)
	}
	want := []model.AgentStatus{
		{Name: "agy"}, {Name: "claude"}, {Name: "codex"}, {Name: "gemini"}, {Name: "missing", IsCustom: true},
	}
	if !slices.Equal(status.Agents, want) {
		t.Fatalf("agents = %+v, want %+v", status.Agents, want)
	}
}

func TestInspectStatusProject(t *testing.T) {
	t.Parallel()
	options, _ := fixture(t, true)
	ctx := context.Background()
	result, err := Run(ctx, options)
	if err != nil {
		t.Fatal(err)
	}

	status := InspectStatus(ctx, options.Root, options.Config)
	if !status.GitRepo || status.GitDirty || status.Blocked {
		t.Fatalf("unexpected clean status: %+v", status)
	}
	put(t, options.Root, "untracked.txt", "dirty\n")
	put(t, options.Root, blockedReport, "blocked\n")
	put(t, options.Root, phasesDir+"/.md", "invalid phase name\n")
	put(t, options.Root, phasesDir+"/README.txt", "not a phase\n")
	if err := os.Mkdir(filepath.Join(options.Root, phasesDir, "directory.md"), 0755); err != nil {
		t.Fatal(err)
	}
	options.Config.Runner.Agents["missing"] = []string{"./missing-executable"}
	options.Config.Runner.Agents["codex"] = options.Config.Runner.Agents["builder"]
	status = InspectStatus(ctx, options.Root, options.Config)
	if !status.GitRepo || !status.GitDirty || !status.Blocked || !slices.Equal(status.Phases, []string{"01_alpha", "02_beta"}) {
		t.Fatalf("unexpected project status: %+v", status)
	}
	if status.LatestRun == nil || *status.LatestRun != result.State.Summary() {
		t.Fatalf("latest run = %+v, want %+v", status.LatestRun, result.State.Summary())
	}
	var names []string
	for _, agent := range status.Agents {
		names = append(names, agent.Name)
		switch agent.Name {
		case "builder", "critic", "codex":
			if !agent.Available || !agent.IsCustom || !filepath.IsAbs(agent.Executable) {
				t.Errorf("unexpected installed custom agent: %+v", agent)
			}
		case "missing":
			if agent.Available || !agent.IsCustom || agent.Executable != "" {
				t.Errorf("unexpected missing custom agent: %+v", agent)
			}
		}
	}
	if !slices.Equal(names, []string{"agy", "builder", "claude", "codex", "critic", "gemini", "missing"}) {
		t.Fatalf("unexpected agent order: %v", names)
	}
}

// fakeClaudeOnPath puts a claude script that records each call into calls.txt
// next to it and makes it the only claude on PATH.
func fakeClaudeOnPath(t *testing.T) (dir string) {
	t.Helper()
	dir = t.TempDir()
	name, body := "claude", "#!/bin/sh\necho called >> \"$(dirname \"$0\")/calls.txt\"\n"
	if runtime.GOOS == "windows" {
		name, body = "claude.cmd", "@echo called>>\"%~dp0calls.txt\"\r\n"
	}
	put(t, dir, name, body)
	if err := os.Chmod(filepath.Join(dir, name), 0755); err != nil {
		t.Fatal(err)
	}
	// Keep git and the rest of PATH; the fake claude comes first.
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return dir
}

// T1: status shows claude even when a run would stop on an empty tool scope.
func TestInspectStatusClaudeEmptyToolScope(t *testing.T) {
	dir := fakeClaudeOnPath(t)
	cfg := model.ReifuConfig{Runner: model.RunnerConfig{Tools: &model.RunnerTools{
		Claude: &model.ClaudeTools{Implement: &[]string{"Edit"}},
	}}}
	cfg.Sandbox.Mode = model.SandboxReadOnly
	root := t.TempDir()
	if _, err := ResolveAgent(root, cfg, "claude"); !errors.Is(err, errEmptyToolScope) {
		t.Fatalf("precondition: err = %v, want errEmptyToolScope", err)
	}
	status := InspectStatus(context.Background(), root, cfg)
	i := slices.IndexFunc(status.Agents, func(a model.AgentStatus) bool { return a.Name == "claude" })
	if i < 0 {
		t.Fatalf("agents = %+v", status.Agents)
	}
	claude := status.Agents[i]
	if !claude.Available || claude.IsCustom || !strings.HasPrefix(strings.ToLower(claude.Executable), strings.ToLower(dir)) {
		t.Fatalf("claude status = %+v, want the fake claude in %s", claude, dir)
	}
}

// T1: --fix with the final review resolves the read-only final reviewer in
// prepare, so an empty scope stops the run before any agent is started.
func TestRunFixFinalReviewEmptyToolScopeStopsBeforeStart(t *testing.T) {
	newOpts := func(t *testing.T, finalReview bool) (Options, string) {
		opts, _ := fixture(t, true)
		dir := fakeClaudeOnPath(t)
		opts.Implementer, opts.Reviewer = "claude", "claude"
		opts.ReviewFix, opts.ReviewFixSet = true, true
		opts.FinalReview = finalReview
		opts.Config.Runner.Tools = &model.RunnerTools{Claude: &model.ClaudeTools{Review: &[]string{"Edit"}}}
		return opts, filepath.Join(dir, "calls.txt")
	}
	opts, calls := newOpts(t, true)
	_, err := Run(context.Background(), opts)
	if !errors.Is(err, errEmptyToolScope) {
		t.Fatalf("err = %v, want errEmptyToolScope", err)
	}
	requireContains(t, err.Error(), "runner.tools.claude.review", "read-only review")
	if _, statErr := os.Stat(calls); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("fake claude was called (%v)", statErr)
	}
	if _, statErr := os.Lstat(filepath.Join(opts.Root, ".reifu", "runs")); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("the run started: %v", statErr)
	}

	// Control: without the final review the writable phase reviewer keeps Edit.
	opts, _ = newOpts(t, false)
	opts.DryRun = true
	res, err := Run(context.Background(), opts)
	if err != nil {
		t.Fatalf("--fix without the final review must pass prepare: %v", err)
	}
	if res.Plan == nil || res.Plan.Reviewer == nil || !slices.Contains(res.Plan.Reviewer.Argv, "Edit") {
		t.Fatalf("plan = %+v", res.Plan)
	}
}

func TestResolveAgent(t *testing.T) {
	cfg := model.ReifuConfig{}
	projectRoot := t.TempDir()
	for name, want := range map[string][]string{
		"claude": {"claude", "-p", "--output-format", "stream-json", "--verbose", "--permission-mode", "acceptEdits",
			"--tools", "Bash,Read,Glob,Grep,Skill,ToolSearch,TaskStop,Edit,Write,NotebookEdit", "--strict-mcp-config",
			"--allowedTools", "Glob", "Grep", "Skill", "ToolSearch", "TaskStop",
			"Read(~/.cargo/registry/src/**)", "Read(~/go/pkg/mod/**)"}, "codex": {"codex", "exec", "-s", "workspace-write", "-c",
			"sandbox_workspace_write.network_access=false", "-c", `approval_policy="never"`, "-"},
		"gemini": {"gemini", "-p", ""}, "agy": {"agy", "--mode", "accept-edits", "--output-format", "stream-json", "--print={prompt}"},
		"antigravity": {"agy", "--mode", "accept-edits", "--output-format", "stream-json", "--print={prompt}"},
	} {
		a, err := ResolveAgent(projectRoot, cfg, name)
		if err != nil || a.IsCustom || !reflect.DeepEqual(a.Argv, want) || a.Name != want[0] {
			t.Errorf("%s = %+v (%v)", name, a, err)
		}
	}
	readOnly := model.ReifuConfig{Sandbox: model.SandboxModel{Mode: model.SandboxReadOnly}}
	if a, err := ResolveAgent(projectRoot, readOnly, "claude"); err != nil || slices.Contains(a.Argv, "--permission-mode") {
		t.Errorf("read-only claude must not accept edits: %+v (%v)", a, err)
	}
	full := model.ReifuConfig{Sandbox: model.SandboxModel{Mode: model.SandboxDangerFullAccess, ApprovalPolicy: model.ApprovalOnRequest}}
	if a, err := ResolveAgent(projectRoot, full, "claude"); err != nil || !slices.Contains(a.Argv, "acceptEdits") || slices.Contains(a.Argv, "bypassPermissions") {
		t.Errorf("danger-full-access claude accepts edits only: %+v (%v)", a, err)
	}
	cfg.Runner.Agents = map[string][]string{"antigravity": {"alias"}, "agy": {"override"}, "claude": {"custom", "-p"}}
	cfg.Runner.Agents["codex"] = []string{"custom-codex", "--custom-flag"}
	cfg.Sandbox.NetworkAccess = true
	cfg.Sandbox.ApprovalPolicy = model.ApprovalOnRequest
	custom, err := ResolveAgent(projectRoot, cfg, "codex")
	if err != nil || !custom.IsCustom || !reflect.DeepEqual(custom.Argv, cfg.Runner.Agents["codex"]) {
		t.Fatalf("custom codex = %+v (%v)", custom, err)
	}
	for _, tc := range []struct{ name, exe string }{{"antigravity", "alias"}, {"agy", "override"}, {"claude", "custom"}} {
		a, err := ResolveAgent(projectRoot, cfg, tc.name)
		if err != nil || !a.IsCustom || a.Argv[0] != tc.exe {
			t.Errorf("%s = %+v (%v)", tc.name, a, err)
		}
	}
	root := t.TempDir()
	put(t, root, "bin/agent.exe", "")
	if err := os.Chmod(filepath.Join(root, "bin", "agent.exe"), 0755); err != nil {
		t.Fatal(err)
	}
	if got, err := lookPath(root, AgentCommand{Name: "local", Argv: []string{"bin/agent.exe"}}); err != nil || got != filepath.Join(root, "bin", "agent.exe") {
		t.Errorf("relative agent path resolved to %q (%v), want it under the project root", got, err)
	}
	delete(cfg.Runner.Agents, "antigravity")
	a, err := ResolveAgent(projectRoot, cfg, "antigravity")
	if err != nil || !a.IsCustom || a.Argv[0] != "override" || a.Name != "agy" {
		t.Fatalf("alias fallback: %+v (%v)", a, err)
	}
}

func TestResolveReviewer(t *testing.T) {
	cfg := model.ReifuConfig{Runner: model.RunnerConfig{Agents: map[string][]string{
		"custom": {"local-review", "--configured", "{prompt}"},
	}}}
	cfg.Sandbox.NetworkAccess = true
	cfg.Sandbox.ApprovalPolicy = model.ApprovalOnRequest
	projectRoot := t.TempDir()
	for _, tc := range []struct {
		name     string
		readOnly []string
	}{
		{"claude", []string{"claude", "-p", "--output-format", "stream-json", "--verbose",
			"--tools", "Bash,Read,Glob,Grep,Skill,ToolSearch,TaskStop,WebSearch", "--strict-mcp-config",
			"--allowedTools", "Glob", "Grep", "Skill", "ToolSearch", "TaskStop", "WebSearch",
			"Read(~/.cargo/registry/src/**)", "Read(~/go/pkg/mod/**)",
			"Bash(git diff)", "Bash(git diff --stat)", "Bash(git status)", "Bash(git status --short)",
			"Bash(git ls-files)", "Bash(git ls-files --eol)", "Bash(git log)", "Bash(reifu link --check)", "Bash(reifu status)"}},
		{"codex", []string{"codex", "exec", "-s", "read-only", "-c", "sandbox_workspace_write.network_access=true", "-c", "approval_policy=\"on-request\"", "-"}},
		{"agy", []string{"agy", "--output-format", "stream-json", "--print={prompt}"}},
		{"antigravity", []string{"agy", "--output-format", "stream-json", "--print={prompt}"}},
		{"gemini", []string{"gemini", "-p", ""}},
		{"custom", cfg.Runner.Agents["custom"]},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ResolveReviewer(projectRoot, cfg, tc.name, true)
			if err != nil || !slices.Equal(got.Argv, tc.readOnly) || got.IsCustom != (tc.name == "custom") {
				t.Fatalf("read-only reviewer = %+v (%v), want %q", got, err, tc.readOnly)
			}
			want, err := ResolveAgent(projectRoot, cfg, tc.name)
			if err != nil {
				t.Fatal(err)
			}
			if tc.name == "claude" {
				want.Argv = append(want.Argv, tc.readOnly[slices.Index(tc.readOnly, "Bash(git diff)"):]...)
			}
			got, err = ResolveReviewer(projectRoot, cfg, tc.name, false)
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("editable reviewer = %+v (%v), want %+v", got, err, want)
			}
		})
	}
}

func TestRunFullLoopAndHistory(t *testing.T) {
	t.Parallel()
	opts, progress := fixture(t, true)
	put(t, opts.Root, ".reifu.state.json", "{}\n")
	put(t, opts.Root, ".REIFU.TMP.spare", "temporary\n")
	result, err := Run(context.Background(), opts)
	if err != nil {
		t.Fatalf("run: %v\n%s", err, progress)
	}
	state := *result.State
	if summary := state.Summary(); summary.Status != model.PhaseCompleted || summary.Completed != 2 {
		t.Fatalf("summary: %+v", summary)
	}
	requireContains(t, progress.String(), "warning: executing custom agent", "starting 01_alpha", "completed 02_beta", "stderr output")
	if got := gitOK(t, opts.Root, "log", "-5", "--format=%s"); strings.ReplaceAll(got, "\r", "") != "fix(review): address review for 02_beta\nfeat(phase): complete 02_beta\nfix(review): address review for 01_alpha\nfeat(phase): complete 01_alpha\ninitial" {
		t.Fatalf("commit order: %s", got)
	}
	tracked := gitOK(t, opts.Root, "ls-files")
	if strings.Contains(strings.ToLower(tracked), ".reifu") || strings.Contains(tracked, blockedReport) {
		t.Fatalf("runtime files committed: %s", tracked)
	}
	for _, phase := range state.Phases {
		log, err := ReadPhaseLog(opts.Root, state, phase.Name+".md")
		if err != nil || bytes.ContainsRune(log, '\r') {
			t.Fatalf("log = %q (%v)", log, err)
		}
		requireContains(t, string(log), "implement "+phase.Name, "stderr output")
		report, err := ReadReviews(opts.Root, state, phase.Name)
		if err != nil || bytes.ContainsRune(report, '\r') || phase.ImplementCommit == "" || phase.ReviewCommit == "" {
			t.Fatalf("report = %q, phase = %+v (%v)", report, phase, err)
		}
		requireContains(t, string(report), phase.File, phase.ImplementCommit, phase.Name+"-implement.txt", phase.Name+"-review.txt", "review "+phase.Name)
	}
	reports, err := ReadReviews(opts.Root, state, "")
	if err != nil {
		t.Fatal(err)
	}
	requireContains(t, string(reports), "review 01_alpha", "review 02_beta")
	summary, err := readText(opts.Root, state.RunDir+"/summary.md")
	if err != nil {
		t.Fatal(err)
	}
	requireContains(t, string(summary), "01_alpha_implement.log", "02_beta_review.md", "completed")
	opts.Phase = "02_beta"
	second, err := Run(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	runs, err := ListRuns(opts.Root)
	if err != nil || len(runs) != 2 || runs[0].RunID != second.State.RunID || runs[1].RunID != state.RunID {
		t.Fatalf("history: %+v (%v)", runs, err)
	}
	if err := os.Remove(filepath.Join(opts.Root, checkpoint)); err != nil {
		t.Fatal(err)
	}
	latest, err := LoadRun(opts.Root, "")
	if err != nil || latest.RunID != second.State.RunID {
		t.Fatalf("latest: %+v (%v)", latest, err)
	}
	if sha, err := CommitAll(context.Background(), opts.Root, "empty"); err != nil || sha != "" {
		t.Fatalf("empty commit: %q (%v)", sha, err)
	}
	gitOK(t, opts.Root, "add", ".reifu.state.json")
	if _, err := CommitAll(context.Background(), opts.Root, "forbidden"); err == nil {
		t.Fatal("committed a prestaged runtime file")
	}
}

func TestRunEvents(t *testing.T) {
	t.Parallel()
	opts, progress := fixture(t, true)
	opts.HeartbeatInterval = 10 * time.Millisecond
	setAgentsEnv(&opts.Config, "REIFU_HELPER_MODE", "heartbeat")
	var events []model.RunEvent
	opts.EventSink = func(event model.RunEvent) { events = append(events, event) }
	result, err := Run(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	want := []model.RunEventType{model.EventRunStarted}
	for range 2 {
		want = append(want, model.EventPhaseStarted)
		for range 2 {
			want = append(want, model.EventStepStarted, model.EventCommit, model.EventStepCompleted)
		}
		want = append(want, model.EventPhaseCompleted)
	}
	want = append(want, model.EventRunCompleted)
	var got []model.RunEventType
	var logs strings.Builder
	var heartbeats, phaseIndex int
	var step string
	for _, event := range events {
		if event.SchemaVersion != 1 || event.Timestamp.IsZero() || event.Timestamp.Location() != time.UTC || event.RunID != result.State.RunID {
			t.Fatalf("event metadata: %+v", event)
		}
		if event.Type == model.EventPhaseStarted {
			phaseIndex++
		}
		if event.Phase != "" && (event.PhaseIndex != phaseIndex || event.PhaseTotal != 2 || event.Phase != result.State.Phases[phaseIndex-1].Name) {
			t.Fatalf("phase metadata: %+v", event)
		}
		switch event.Type {
		case model.EventStepStarted:
			step, heartbeats = event.Step, 0
			logs.Reset()
			if event.Warning == "" || event.Agent == "" || event.Path == "" {
				t.Fatalf("step metadata: %+v", event)
			}
		case model.EventLog:
			if event.Step != step || event.Agent == "" || event.Text == "" || strings.ContainsRune(event.Text, '\r') {
				t.Fatalf("log event: %+v", event)
			}
			logs.WriteString(event.Text)
			continue
		case model.EventHeartbeat:
			if event.Step != step || event.Agent == "" || event.ElapsedMS < 10 {
				t.Fatalf("heartbeat event: %+v", event)
			}
			heartbeats++
			continue
		case model.EventCommit:
			if event.Step != step || event.Commit == "" || heartbeats == 0 {
				t.Fatalf("commit after %d heartbeats: %+v", heartbeats, event)
			}
			out := step + " " + event.Phase + "\n"
			if step == reviewStep {
				out += "REIFU_REVIEW: pass\n"
			}
			if actual := logs.String(); actual != out+"stderr output\nafter heartbeat\n" &&
				actual != "stderr output\n"+out+"after heartbeat\n" {
				t.Fatalf("unexpected step output %q", actual)
			}
		case model.EventStepCompleted:
			if event.Step != step || event.Agent == "" || event.Path == "" || event.Commit == "" {
				t.Fatalf("step completion: %+v", event)
			}
			step = ""
		}
		got = append(got, event.Type)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("events: got %v, want %v", got, want)
	}
	first, last := events[0].State, events[len(events)-1].State
	if first == nil || last == nil || last.Summary().Completed != 2 {
		t.Fatalf("run snapshots: start=%+v end=%+v", first, last)
	}
	for _, phase := range first.Phases {
		if phase.Status != model.PhasePending || phase.ImplementCommit != "" || phase.ReviewCommit != "" {
			t.Fatalf("start snapshot was modified: %+v", phase)
		}
	}
	if strings.Contains(progress.String(), "stderr output") || strings.Contains(progress.String(), "... running") {
		t.Fatalf("duplicated progress: %s", progress)
	}
}

func TestRunFailureEvents(t *testing.T) {
	t.Parallel()
	for mode, status := range map[string]model.PhaseStatus{"fail-review": model.PhaseFailed, "block": model.PhaseBlocked, "timeout": model.PhaseFailed} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			opts, _ := fixture(t, false)
			setAgentsEnv(&opts.Config, "REIFU_HELPER_MODE", mode)
			if mode == "timeout" {
				opts.Timeout = 300 * time.Millisecond
			}
			var events []model.RunEvent
			opts.EventSink = func(event model.RunEvent) { events = append(events, event) }
			if _, err := Run(context.Background(), opts); err == nil {
				t.Fatal("expected run failure")
			}
			if len(events) < 2 {
				t.Fatalf("too few events: %v", events)
			}
			phase, run := events[len(events)-2], events[len(events)-1]
			if phase.Type != model.EventPhaseFailed || phase.Status != status || phase.Error == "" || phase.PhaseIndex != 1 || phase.PhaseTotal != 2 ||
				run.Type != model.EventRunFailed || run.Status != status || run.Error == "" || run.State == nil || run.State.Summary().Status != status {
				t.Fatalf("terminal events: phase=%+v run=%+v", phase, run)
			}
			if mode == "timeout" && !strings.Contains(run.Error, context.DeadlineExceeded.Error()) {
				t.Fatalf("timeout error not reported: %q", run.Error)
			}
		})
	}
}

func TestRunPlanEvent(t *testing.T) {
	t.Parallel()
	opts, _ := fixture(t, false)
	opts.DryRun = true
	var events []model.RunEvent
	opts.EventSink = func(event model.RunEvent) { events = append(events, event) }
	result, err := Run(context.Background(), opts)
	if err != nil || len(events) != 1 || events[0].Type != model.EventRunPlan || events[0].Plan == nil ||
		!reflect.DeepEqual(result.Plan, events[0].Plan) || events[0].SchemaVersion != 1 {
		t.Fatalf("plan=%+v events=%+v err=%v", result.Plan, events, err)
	}
	for _, name := range []string{".reifu", "01_alpha-implement.txt", "01_alpha-review.txt"} {
		if _, err := os.Lstat(filepath.Join(opts.Root, name)); !os.IsNotExist(err) {
			t.Fatalf("dry run created %s or stat failed: %v", name, err)
		}
	}
}

func TestResumeReview(t *testing.T) {
	t.Parallel()
	opts, progress := fixture(t, true)
	opts.Config.Runner.ReviewFix = true
	opts.Phase = "01_alpha"
	setAgentsEnv(&opts.Config, "REIFU_HELPER_MODE", "fail-review")
	first, err := Run(context.Background(), opts)
	if model.ExitCodeOf(err) != model.ExitDrift || first.State == nil || first.State.Phases[0].ResumeStep != reviewStep || first.State.Phases[0].Status != model.PhaseFailed {
		t.Fatalf("failed review: %+v (%v)", first.State, err)
	}
	put(t, opts.Root, "unfinished-review.txt", "left by review\n")
	setAgentsEnv(&opts.Config, "REIFU_HELPER_MODE", "")
	progress.Reset()
	opts.Phase, opts.Resume = "", true
	if _, err := Run(context.Background(), opts); model.ExitCodeOf(err) != model.ExitGeneral || !strings.Contains(err.Error(), "--resume --allow-dirty") {
		t.Fatalf("dirty resume: %v", err)
	}
	for _, flag := range []string{"no-review", "no-commit"} {
		bad := opts
		if flag == "no-review" {
			bad.NoReview = true
		} else {
			bad.NoCommit = true
		}
		if _, err := Run(context.Background(), bad); model.ExitCodeOf(err) != model.ExitGeneral || !strings.Contains(err.Error(), "resume cannot be combined") {
			t.Fatalf("resume with %s: %v", flag, err)
		}
	}
	opts.AllowDirty = true
	opts.Config.Runner.Agents["builder"] = []string{"missing-implementer-on-review-resume"}
	second, err := Run(context.Background(), opts)
	if err != nil || second.State.RunID != first.State.RunID || second.State.Summary().Status != model.PhaseCompleted ||
		second.State.Phases[0].ImplementCommit != first.State.Phases[0].ImplementCommit || strings.Contains(progress.String(), "starting 01_alpha (implement:") {
		t.Fatalf("resume: %+v (%v)\n%s", second.State, err, progress)
	}
}

func TestFinalReviewKeepsStartCommitAcrossResume(t *testing.T) {
	t.Parallel()
	opts, _ := fixture(t, true)
	opts.Phase, opts.NoReview, opts.FinalReview = "01_alpha", true, true
	base := gitOK(t, opts.Root, "rev-parse", "HEAD")
	setAgentsEnv(&opts.Config, "REIFU_HELPER_MODE", "review-noop", "REIFU_HELPER_VERDICT", "REIFU_REVIEW: fail")
	failed, err := Run(context.Background(), opts)
	if err == nil || failed.State == nil || failed.State.FinalReviewBase != base || failed.State.FinalReviewVerdict != VerdictFail ||
		failed.State.Phases[0].Status != model.PhaseCompleted {
		t.Fatalf("failed final review: %+v (%v)", failed.State, err)
	}
	head := gitOK(t, opts.Root, "rev-parse", "HEAD")
	setAgentsEnv(&opts.Config, "REIFU_HELPER_VERDICT", "REIFU_REVIEW: pass")
	opts.Phase, opts.NoReview, opts.FinalReview, opts.Resume = "", false, false, true
	resumed, err := Run(context.Background(), opts)
	if err != nil || resumed.State.FinalReviewBase != base || resumed.State.FinalReviewVerdict != VerdictPass ||
		gitOK(t, opts.Root, "rev-parse", "HEAD") != head {
		t.Fatalf("resumed final review: %+v (%v)", resumed.State, err)
	}
}

func TestPlanAndStops(t *testing.T) {
	t.Run("dry-run and filtering", func(t *testing.T) {
		opts, _ := fixture(t, false)
		opts.Config.Runner.Agents["builder"] = []string{"missing-phase-test-executable"}
		opts.DryRun, opts.NoReview, opts.From = true, true, "02_beta"
		res, err := Run(context.Background(), opts)
		if err != nil || len(res.Plan.State.Phases) != 1 || res.Plan.State.Phases[0].Name != "02_beta" ||
			res.Plan.Agent.Argv[0] != "missing-phase-test-executable" || res.Plan.Reviewer != nil {
			t.Fatalf("dry run: %+v (%v)", res, err)
		}
		if _, err := os.Stat(filepath.Join(opts.Root, ".reifu")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("dry-run wrote runtime directory: %v", err)
		}
		opts.Phase = "01_alpha"
		if _, err := Run(context.Background(), opts); err == nil {
			t.Fatal("accepted conflicting selectors")
		}
		opts.Phase, opts.DryRun = "", false
		if _, err := Run(context.Background(), opts); model.ExitCodeOf(err) != model.ExitGeneral {
			t.Fatalf("missing executable: %v", err)
		}
	})
	t.Run("no review and no commit", func(t *testing.T) {
		opts, progress := fixture(t, false)
		opts.NoReview, opts.From = true, "02_beta.md"
		if err := os.Remove(filepath.Join(opts.Root, reviewPrompt)); err != nil {
			t.Fatal(err)
		}
		res, err := Run(context.Background(), opts)
		if err != nil || len(res.State.Phases) != 1 || res.State.Phases[0].Name != "02_beta" ||
			res.State.Phases[0].ImplementCommit != "" || strings.Contains(progress.String(), "review:") {
			t.Fatalf("no review: %+v (%v)\n%s", res.State, err, progress)
		}
	})
	t.Run("blocked", func(t *testing.T) {
		opts, _ := fixture(t, false)
		t.Setenv("REIFU_HELPER_MODE", "block")
		res, err := Run(context.Background(), opts)
		if model.ExitCodeOf(err) != model.ExitDrift || res.State.Phases[0].Status != model.PhaseBlocked ||
			res.State.Phases[1].Status != model.PhasePending {
			t.Fatalf("blocked: %+v (%v)", res.State, err)
		}
		if next, err := Run(context.Background(), opts); model.ExitCodeOf(err) != model.ExitDrift || next.State != nil {
			t.Fatalf("existing report: %+v (%v)", next, err)
		}
	})
	t.Run("timeout and heartbeat", func(t *testing.T) {
		opts, progress := fixture(t, false)
		t.Setenv("REIFU_HELPER_MODE", "timeout")
		opts.Timeout, opts.HeartbeatInterval = 300*time.Millisecond, 20*time.Millisecond
		res, err := Run(context.Background(), opts)
		if model.ExitCodeOf(err) != model.ExitDrift || !errors.Is(err, context.DeadlineExceeded) || res.State.Phases[0].Status != model.PhaseFailed {
			t.Fatalf("timeout: %+v (%v)", res.State, err)
		}
		requireContains(t, progress.String(), "... running [1/2] 01_alpha", "elapsed")
	})
	t.Run("timeout kills the agent process tree", func(t *testing.T) {
		opts, _ := fixture(t, false)
		t.Setenv("REIFU_HELPER_MODE", "tree")
		opts.Timeout = 700 * time.Millisecond
		if _, err := Run(context.Background(), opts); model.ExitCodeOf(err) != model.ExitDrift || !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("timeout: %v", err)
		}
		if _, err := os.Stat(filepath.Join(opts.Root, "grandchild-started.txt")); err != nil {
			t.Fatalf("grandchild did not start before the timeout: %v", err)
		}
		time.Sleep(2 * time.Second)
		if _, err := os.Stat(filepath.Join(opts.Root, "orphan.txt")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("agent subprocess kept running after the timeout: %v", err)
		}
	})
	t.Run("missing implementer error", func(t *testing.T) {
		opts, _ := fixture(t, false)
		opts.Config.Runner.Implementer = ""
		opts.Implementer = ""
		opts.DryRun = true
		if _, err := Run(context.Background(), opts); model.ExitCodeOf(err) != model.ExitGeneral || !strings.Contains(err.Error(), "missing implementation agent") {
			t.Fatalf("missing implementer: %v", err)
		}
	})
	t.Run("agent self-commit preserves commit SHA and diff stat", func(t *testing.T) {
		opts, progress := fixture(t, true)
		opts.Phase = "01_alpha"
		t.Setenv("REIFU_HELPER_MODE", "self-commit")
		res, err := Run(context.Background(), opts)
		if err != nil {
			t.Fatalf("self-commit run: %v\n%s", err, progress)
		}
		p := res.State.Phases[0]
		if p.ImplementCommit == "" || p.ReviewCommit == "" || p.ImplementCommit == p.ReviewCommit {
			t.Fatalf("expected distinct agent commits recorded: %+v", p)
		}
		report, err := ReadReviews(opts.Root, *res.State, p.Name)
		if err != nil {
			t.Fatal(err)
		}
		requireContains(t, string(report), p.ImplementCommit, "01_alpha-implement.txt", "01_alpha-review.txt")
	})
	t.Run("commit succeeds when runtime files are listed in .gitignore", func(t *testing.T) {
		opts, progress := fixture(t, true)
		put(t, opts.Root, ".gitignore", ".reifu/\n.reifu.run.json\n.reifu.state.json\n.reifu.lock\n.reifu.tmp.*\nBLOCKED_REPORT.md\n")
		gitOK(t, opts.Root, "add", ".gitignore")
		gitOK(t, opts.Root, "commit", "-m", "ignore runtime files")
		put(t, opts.Root, ".reifu.state.json", "{}\n")
		opts.Phase = "01_alpha"
		res, err := Run(context.Background(), opts)
		if err != nil {
			t.Fatalf("run with .gitignore runtime entries: %v\n%s", err, progress)
		}
		if res.State.Summary().Status != model.PhaseCompleted || res.State.Phases[0].ImplementCommit == "" || res.State.Phases[0].ReviewCommit == "" {
			t.Fatalf("unexpected state: %+v", res.State)
		}
		tracked := gitOK(t, opts.Root, "ls-files")
		if strings.Contains(strings.ToLower(tracked), ".reifu") || strings.Contains(tracked, blockedReport) {
			t.Fatalf("runtime files committed: %s", tracked)
		}
	})
	t.Run("dirty worktree", func(t *testing.T) {
		opts, _ := fixture(t, true)
		opts.NoReview, opts.Phase = true, "01_alpha"
		put(t, opts.Root, "dirty.txt", "change")
		if _, err := Run(context.Background(), opts); model.ExitCodeOf(err) != model.ExitGeneral {
			t.Fatalf("dirty tree: %v", err)
		}
		opts.AllowDirty = true
		if _, err := Run(context.Background(), opts); err != nil {
			t.Fatal(err)
		}
	})
}

type followWriter struct {
	bytes.Buffer
	root string
}

func (w *followWriter) Write(data []byte) (int, error) {
	n, err := w.Buffer.Write(data)
	if err == nil && strings.Contains(w.String(), "stderr output") {
		err = os.WriteFile(filepath.Join(w.root, "proceed"), nil, 0644)
	}
	return n, err
}

func TestFollowLog(t *testing.T) {
	opts, _ := fixture(t, false)
	t.Setenv("REIFU_HELPER_MODE", "follow")
	opts.NoReview, opts.Phase, opts.Timeout = true, "01_alpha", 10*time.Second
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	finished := make(chan error, 1)
	go func() { _, err := Run(ctx, opts); finished <- err }()
	var state model.RunState
	for {
		run, err := LoadRun(opts.Root, "")
		if err == nil {
			state = run
			break
		}
		if !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
		select {
		case err := <-finished:
			t.Fatalf("run ended before follow: %v", err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(10 * time.Millisecond):
		}
	}
	out := &followWriter{root: opts.Root}
	if err := FollowLog(ctx, opts.Root, state, "01_alpha", 10*time.Millisecond, out); err != nil {
		t.Fatal(err)
	}
	if err := <-finished; err != nil {
		t.Fatal(err)
	}
	requireContains(t, out.String(), "implement 01_alpha", "stderr output", "final output")
	if strings.Count(out.String(), "final output") != 1 || strings.Count(out.String(), "stderr output") != 1 {
		t.Fatalf("duplicate output: %q", out)
	}
}

func directoryLink(t *testing.T, target, path string) {
	t.Helper()
	if err := os.Symlink(target, path); err != nil {
		if runtime.GOOS != "windows" || !errors.Is(err, syscall.Errno(1314)) {
			t.Fatal(err)
		}
		skipMedium(t) // a junction starts cmd.exe
		output, err := exec.Command("cmd.exe", "/d", "/c", "mklink", "/J", path, target).CombinedOutput()
		if err != nil {
			t.Fatalf("create junction: %v (%s)", err, output)
		}
	}
}

func TestReadAndRunPathBoundary(t *testing.T) {
	opts, _ := fixture(t, false)
	for _, id := range []string{"../escape", "..\\escape", "x/y", "x\x00"} {
		if _, err := LoadRun(opts.Root, id); err == nil {
			t.Fatalf("accepted run ID %q", id)
		}
	}
	outside := t.TempDir()
	put(t, outside, "outside.md", "outside")
	directoryLink(t, outside, filepath.Join(opts.Root, ".reifu"))
	opts.DryRun = true
	if _, err := Run(context.Background(), opts); err == nil {
		t.Fatal("accepted escaped output path")
	}
	if _, err := ListRuns(opts.Root); err == nil {
		t.Fatal("listed escaped history path")
	}
	if err := os.Remove(filepath.Join(opts.Root, ".reifu")); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(opts.Root, "prompts", "phases"), filepath.Join(opts.Root, "saved")); err != nil {
		t.Fatal(err)
	}
	directoryLink(t, outside, filepath.Join(opts.Root, "prompts", "phases"))
	if _, err := Run(context.Background(), opts); err == nil {
		t.Fatal("read phases outside the project")
	}
}

func TestResumeAfterCommitBeforeCheckpoint(t *testing.T) {
	opts, progress := fixture(t, true)
	opts.NoReview, opts.Phase = true, "01_alpha"
	e := execution{Options: opts}
	if err := e.prepare(); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	base := gitOK(t, opts.Root, "rev-parse", "HEAD")
	phase := &e.run.Phases[0]
	phase.Status, phase.ResumeStep, phase.CommitBase = model.PhaseImplementing, implementCommitStep, &base
	put(t, opts.Root, phase.ImplementLog, "completed agent\n")
	put(t, opts.Root, "generated.txt", "generated\n")
	if err := e.save(); err != nil {
		t.Fatal(err)
	}
	sha, err := CommitAll(ctx, opts.Root, "feat(phase): complete "+phase.Name)
	if err != nil || sha == "" {
		t.Fatalf("commit: %q (%v)", sha, err)
	}
	opts.Resume, opts.Phase, opts.NoReview = true, "", false
	opts.Config.Runner.Agents["builder"] = []string{"missing-implementer-after-commit"}
	result, err := Run(ctx, opts)
	if err != nil || result.State.Phases[0].ImplementCommit != sha || result.State.Phases[0].Status != model.PhaseCompleted {
		t.Fatalf("resume committed step: %+v (%v)\n%s", result.State, err, progress)
	}
	if head := gitOK(t, opts.Root, "rev-parse", "--short", "HEAD"); head != sha {
		t.Fatalf("resume changed HEAD to %q", head)
	}
}

func TestRunNotifications(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name         string
		mode         model.NotifyMode
		agentMode    string
		phase        string
		dryRun       bool
		wantMessages []string
		wantFailure  bool
	}{
		{name: "default"},
		{name: "end", mode: model.NotifyEnd, wantMessages: []string{"completed (2/2)"}},
		{name: "failure", mode: model.NotifyEnd, agentMode: "fail-review", wantMessages: []string{"failed at 01_alpha (0/2 completed)"}, wantFailure: true},
		{name: "blocked", mode: model.NotifyEnd, agentMode: "block", wantMessages: []string{"blocked at 01_alpha (0/2 completed)"}, wantFailure: true},
		{name: "timeout", mode: model.NotifyEnd, agentMode: "timeout", wantMessages: []string{"timed out at 01_alpha (0/2 completed)"}, wantFailure: true},
		{name: "phase", mode: model.NotifyPhase, wantMessages: []string{"completed 01_alpha (1/2)", "completed (2/2)"}},
		{name: "phase-single", mode: model.NotifyPhase, phase: "01_alpha", wantMessages: []string{"completed (1/1)"}},
		{name: "dry-run", mode: model.NotifyPhase, dryRun: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			opts, _ := fixture(t, false)
			setAgentsEnv(&opts.Config, "REIFU_HELPER_MODE", tc.agentMode)
			if tc.agentMode == "timeout" {
				opts.Timeout = 100 * time.Millisecond
			}
			opts.Config.Project.Name = "notification project"
			opts.Config.Runner.Notify = tc.mode
			opts.DryRun = tc.dryRun
			opts.Phase = tc.phase
			var got []sysenv.Notification
			opts.Notifier = func(n sysenv.Notification) { got = append(got, n) }
			_, err := Run(context.Background(), opts)
			if (err != nil) != tc.wantFailure {
				t.Fatalf("Run error = %v, want failure %t", err, tc.wantFailure)
			}
			var want []sysenv.Notification
			for _, message := range tc.wantMessages {
				want = append(want, sysenv.Notification{Title: "reifu run", Message: "notification project: " + message, Success: !tc.wantFailure})
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("notifications = %+v, want %+v", got, want)
			}
		})
	}
}

func TestResumeNotifications(t *testing.T) {
	t.Parallel()
	for _, override := range []model.NotifyMode{"", model.NotifyOff} {
		t.Run(string(override), func(t *testing.T) {
			t.Parallel()
			opts, _ := fixture(t, false)
			opts.Notify = model.NotifyPhase
			opts.Notifier = func(sysenv.Notification) {}
			setAgentsEnv(&opts.Config, "REIFU_HELPER_MODE", "fail-review")
			result, err := Run(context.Background(), opts)
			if err == nil || result.State == nil || result.State.Notify != model.NotifyPhase {
				t.Fatalf("initial run = %+v, %v", result, err)
			}

			setAgentsEnv(&opts.Config, "REIFU_HELPER_MODE", "")
			opts.Resume, opts.NoCommit = true, false
			opts.Notify = override
			opts.Config.Runner.Notify = model.NotifyEnd
			var got []sysenv.Notification
			opts.Notifier = func(n sysenv.Notification) { got = append(got, n) }
			result, err = Run(context.Background(), opts)
			if err != nil {
				t.Fatal(err)
			}
			mode, wantCount := model.NotifyPhase, 2
			if override == model.NotifyOff {
				mode, wantCount = model.NotifyOff, 0
			}
			if result.State.Notify != mode || len(got) != wantCount {
				t.Fatalf("resumed mode = %q, notifications = %+v, want %q and %d notices", result.State.Notify, got, mode, wantCount)
			}
			for _, n := range got {
				if !n.Success {
					t.Fatalf("unexpected failure notification: %+v", n)
				}
			}
		})
	}
}

func TestRunNotificationOnCancellation(t *testing.T) {
	t.Parallel()
	opts, _ := fixture(t, false)
	opts.Notify = model.NotifyPhase
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var got []sysenv.Notification
	opts.Notifier = func(n sysenv.Notification) {
		got = append(got, n)
		cancel()
	}
	if _, err := Run(ctx, opts); !errors.Is(err, context.Canceled) {
		t.Fatalf("Run error = %v, want cancellation", err)
	}
	if len(got) != 2 || !got[0].Success || got[1].Success ||
		!strings.Contains(got[1].Message, "canceled at 02_beta (1/2 completed)") {
		t.Fatalf("unexpected notifications: %+v", got)
	}
}

func TestPromptArgAndSpecialChars(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		arg  string
	}{
		{"flag-embedded", "--print={prompt}"},
		{"standalone", "{prompt}"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			opts, progress := fixture(t, false)
			exe, err := filepath.Abs(os.Args[0])
			if err != nil {
				t.Fatal(err)
			}
			opts.Phase = "01_alpha"
			opts.Config.Runner.Agents["builder"] = []string{exe, "-test.run=^TestHelperAgentProcess$", "--", "--env", "REIFU_HELPER_AGENT=1", "--env", "REIFU_HELPER_MODE=prompt-arg", "implement", tc.arg}
			opts.Config.Runner.Agents["critic"] = []string{exe, "-test.run=^TestHelperAgentProcess$", "--", "--env", "REIFU_HELPER_AGENT=1", "--env", "REIFU_HELPER_MODE=prompt-arg", "review", tc.arg}
			special := "\xef\xbb\xbf---\r\n# 日本語テスト\r\nline with \"quotes\" and 'single'; semi & \\back\\slash\\\r\nlast line\n"
			wantImpl := "---\n# 日本語テスト\nline with \"quotes\" and 'single'; semi & \\back\\slash\\\nlast line" +
				reviewModeInstruction("", false, true, model.DefaultReviewDowngradeMaxLines) + implementReportInstruction
			put(t, opts.Root, "prompts/phases/01_alpha.md", special)
			put(t, opts.Root, reviewPrompt, "レビュー手順: \"チェック\"; 完了\n")

			res, err := Run(context.Background(), opts)
			if err != nil {
				t.Fatalf("run: %v\n%s", err, progress)
			}
			if res.State.Summary().Status != model.PhaseCompleted {
				t.Fatalf("state: %+v", res.State)
			}
			gotImpl, err := os.ReadFile(filepath.Join(opts.Root, "captured-implement.txt"))
			if err != nil || string(gotImpl) != wantImpl {
				t.Fatalf("captured implement prompt = %q (%v), want %q", gotImpl, err, wantImpl)
			}
			gotRev, err := os.ReadFile(filepath.Join(opts.Root, "captured-review.txt"))
			if err != nil {
				t.Fatalf("read captured review: %v", err)
			}
			requireContains(t, string(gotRev), "# Phase 01_alpha", `レビュー手順: "チェック"; 完了`, "`REIFU_REVIEW: pass`", "`REIFU_REVIEW: fail`")
		})
	}
}

func TestPromptArgSpillLongPrompt(t *testing.T) {
	t.Parallel()
	opts, progress := fixture(t, true)
	exe, err := filepath.Abs(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	opts.Phase = "01_alpha"
	opts.Config.Runner.Agents["builder"] = []string{exe, "-test.run=^TestHelperAgentProcess$", "--", "--env", "REIFU_HELPER_AGENT=1", "--env", "REIFU_HELPER_MODE=prompt-arg", "implement", "--print={prompt}"}
	opts.Config.Runner.Agents["critic"] = []string{exe, "-test.run=^TestHelperAgentProcess$", "--", "--env", "REIFU_HELPER_AGENT=1", "--env", "REIFU_HELPER_MODE=prompt-arg", "review", "--print={prompt}"}

	// Exceeds Windows' 32,767-char command-line limit on both implement and review.
	longImpl := "# Long Phase\n" + strings.Repeat("日本語と\"引用\";テスト行\n", 2500)
	longReview := "# Long Review\n" + strings.Repeat("レビュー項目; チェック\n", 2500)
	put(t, opts.Root, "prompts/phases/01_alpha.md", longImpl)
	put(t, opts.Root, reviewPrompt, longReview)
	gitOK(t, opts.Root, "add", ".")
	gitOK(t, opts.Root, "commit", "-m", "add long prompts")

	res, err := Run(context.Background(), opts)
	if err != nil {
		t.Fatalf("run with long prompts: %v\n%s", err, progress)
	}
	implSpill := res.State.RunDir + "/01_alpha_implement_prompt.md"
	revSpill := res.State.RunDir + "/01_alpha_review_prompt.md"

	capturedImpl, err := os.ReadFile(filepath.Join(opts.Root, "captured-implement.txt"))
	if err != nil {
		t.Fatal(err)
	}
	requireContains(t, string(capturedImpl), implSpill)
	if len(capturedImpl) >= maxInlineCommandUTF16Len {
		t.Fatalf("expected short pointer prompt, got %d bytes", len(capturedImpl))
	}
	spilledImpl, err := readText(opts.Root, implSpill)
	if err != nil || string(spilledImpl) != strings.TrimRight(longImpl, "\n")+
		reviewModeInstruction("", false, false, model.DefaultReviewDowngradeMaxLines)+implementReportInstruction {
		t.Fatalf("spilled implement prompt mismatch (len=%d, want=%d, err=%v)", len(spilledImpl), len(longImpl), err)
	}

	capturedRev, err := os.ReadFile(filepath.Join(opts.Root, "captured-review.txt"))
	if err != nil {
		t.Fatal(err)
	}
	requireContains(t, string(capturedRev), revSpill)
	spilledRev, err := readText(opts.Root, revSpill)
	if err != nil {
		t.Fatal(err)
	}
	requireContains(t, string(spilledRev), "# Phase 01_alpha", "# Long Review")

	tracked := gitOK(t, opts.Root, "ls-files")
	if strings.Contains(strings.ToLower(tracked), ".reifu") {
		t.Fatalf("spilled prompt committed: %s", tracked)
	}
}

func TestAgySettingsAttachment(t *testing.T) {
	t.Run("dry-run attaches settings path without writing files", func(t *testing.T) {
		opts, _ := fixture(t, false)
		opts.DryRun = true
		opts.Implementer = "agy"
		opts.Reviewer = "antigravity"
		opts.Config.Permissions = model.PermissionsModel{
			AllowCommands: []string{"go test *", "go version"},
			DenyCommands:  []string{"git push *", "git reset --hard*", "rm -rf *"},
			DenyPaths:     []string{".env", ".env.*"},
		}
		res, err := Run(context.Background(), opts)
		if err != nil {
			t.Fatal(err)
		}
		wantSettings := res.Plan.State.RunDir + "/agy-settings.json"
		wantArgv := []string{"agy", "--mode", "accept-edits", "--output-format", "stream-json", "--settings", wantSettings, "--print={prompt}"}
		if !reflect.DeepEqual(res.Plan.Agent.Argv, wantArgv) {
			t.Fatalf("implementer argv = %q, want %q", res.Plan.Agent.Argv, wantArgv)
		}
		wantReviewArgv := []string{"agy", "--output-format", "stream-json", "--settings", wantSettings, "--print={prompt}"}
		if res.Plan.Reviewer == nil || !reflect.DeepEqual(res.Plan.Reviewer.Argv, wantReviewArgv) {
			t.Fatalf("reviewer = %+v, want %q", res.Plan.Reviewer, wantReviewArgv)
		}
		if _, err := os.Lstat(filepath.Join(opts.Root, ".reifu")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("dry-run created .reifu: %v", err)
		}
	})

	t.Run("empty permissions omits --settings", func(t *testing.T) {
		opts, _ := fixture(t, false)
		opts.DryRun = true
		opts.NoReview = true
		opts.Implementer = "agy"
		res, err := Run(context.Background(), opts)
		if err != nil {
			t.Fatal(err)
		}
		wantArgv := []string{"agy", "--mode", "accept-edits", "--output-format", "stream-json", "--print={prompt}"}
		if !reflect.DeepEqual(res.Plan.Agent.Argv, wantArgv) {
			t.Fatalf("implementer argv = %q, want %q", res.Plan.Agent.Argv, wantArgv)
		}
	})

	t.Run("custom agy override is not mutated", func(t *testing.T) {
		opts, _ := fixture(t, false)
		opts.DryRun = true
		opts.NoReview = true
		opts.Implementer = "agy"
		opts.Config.Runner.Agents["agy"] = []string{"agy", "--model", "custom", "--print={prompt}"}
		opts.Config.Permissions.AllowCommands = []string{"go test *"}
		res, err := Run(context.Background(), opts)
		if err != nil {
			t.Fatal(err)
		}
		wantArgv := []string{"agy", "--model", "custom", "--print={prompt}"}
		if !reflect.DeepEqual(res.Plan.Agent.Argv, wantArgv) {
			t.Fatalf("custom agy argv = %q, want %q", res.Plan.Agent.Argv, wantArgv)
		}
	})

	t.Run("execute writes agy-settings.json before invoking agent", func(t *testing.T) {
		opts, _ := fixture(t, true)
		opts.NoReview = true
		opts.Phase = "01_alpha"
		opts.Implementer = "agy"
		opts.Config.Permissions = model.PermissionsModel{
			AllowCommands: []string{"go version", "go test *"},
			DenyCommands:  []string{"git push *", "git reset --hard*", "rm -rf *"},
			DenyPaths:     []string{".env", ".env.*"},
		}
		e := execution{Options: opts}
		if err := e.prepare(); err != nil {
			t.Fatal(err)
		}
		if e.agySettingsRel == "" {
			t.Fatal("expected agySettingsRel to be set")
		}
		exe, err := filepath.Abs(os.Args[0])
		if err != nil {
			t.Fatal(err)
		}
		// Keep the generated --settings and --print={prompt} flags, redirecting only the executable to the test helper.
		e.implementPath = exe
		e.implementer.Argv = []string{exe, "-test.run=^TestHelperAgentProcess$", "--", "--env", "REIFU_HELPER_AGENT=1", "--env", "REIFU_HELPER_MODE=prompt-arg", "implement", "--print={prompt}"}
		e.gitRepo = true
		if err := e.execute(context.Background()); err != nil {
			t.Fatal(err)
		}
		settingsBytes, err := readText(opts.Root, e.agySettingsRel)
		if err != nil {
			t.Fatal(err)
		}
		requireContains(t, string(settingsBytes),
			`"command(go version)"`,
			`"command(go test)"`,
			`"command(regex:go test .*)"`,
			`"command(git push)"`,
			`"command(regex:git push .*)"`,
			`"command(regex:git reset --hard.*)"`,
			`"command(rm -rf)"`,
			`"command(regex:rm -rf .*)"`,
			`"read_file(.env)"`,
		)
		tracked := gitOK(t, opts.Root, "ls-files")
		if strings.Contains(strings.ToLower(tracked), ".reifu") {
			t.Fatalf("agy-settings.json committed: %s", tracked)
		}
	})
}

func TestCommandLineUTF16Len(t *testing.T) {
	// ASCII without spaces: `agy --print=hi` + NUL = 15
	if got := commandLineUTF16Len("agy", []string{"--print=hi"}); got != 15 {
		t.Fatalf("simple ascii = %d, want 15", got)
	}
	// Quotes + spaces trigger quoting and escaping.
	if got := escapeWindowsArg(`a "b" c\`); got != `"a \"b\" c\\"` {
		t.Fatalf("escapeWindowsArg = %q", got)
	}
	// BMP Japanese char = 1 UTF-16 unit, non-BMP emoji = 2 UTF-16 units.
	if got := utf16Len("あ😀"); got != 3 {
		t.Fatalf("utf16Len(あ😀) = %d, want 3", got)
	}
}

func TestAgyPermissionDenialWithGate(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, status, report string
		gate, fixReview      bool
		wantGates            int
	}{
		{"complete", "SUCCESS", "REIFU_IMPLEMENT: complete", true, false, 1},
		{"fix review pass", "SUCCESS", "REIFU_IMPLEMENT: complete", true, true, 2},
		{"empty gate", "SUCCESS", "REIFU_IMPLEMENT: complete", false, false, 0},
		{"incomplete", "SUCCESS", "REIFU_IMPLEMENT: incomplete", true, false, 0},
		{"missing report", "SUCCESS", "done", true, false, 0},
		{"failed status", "ERROR", "REIFU_IMPLEMENT: complete", true, false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			opts, _ := gateFixture(t, 0)
			opts.NoReview, opts.ReviewFix = !tc.fixReview, tc.fixReview
			opts.Implementer, opts.Reviewer = "agy", "agy"
			if !tc.gate {
				opts.Config.Workflow.GateSteps = nil
			}
			trace := filepath.Join(t.TempDir(), "gate.log")
			opts.Config.Runner.Agents["agy"] = withArgEnv(
				append(slices.Clone(opts.Config.Runner.Agents["builder"]), "--output-format", "stream-json"),
				"REIFU_HELPER_MODE", "agy-stream",
				"REIFU_AGY_SCENARIO", "denied-report",
				"REIFU_TEST_STATUS", tc.status,
				"REIFU_TEST_REPORT", tc.report,
				"REIFU_HELPER_ENV_LOG", trace,
			)
			setGateEnv(&opts.Config, "REIFU_HELPER_ENV_LOG", trace)
			g := opts.Config.Gate()
			opts.GateApproved = func() (model.Gate, bool, error) { return g, true, nil }
			var diag bytes.Buffer
			opts.Diagnostics = &diag
			_, err := Run(context.Background(), opts)
			if (err == nil) != (tc.wantGates > 0) {
				t.Fatalf("err=%v diagnostics=%q", err, diag.String())
			}
			data, readErr := os.ReadFile(trace)
			if readErr != nil {
				t.Fatal(readErr)
			}
			if strings.Count(string(data), "gate\t") != tc.wantGates || strings.Count(diag.String(), "continuing to the approved verification gate") != tc.wantGates {
				t.Fatalf("gate trace %q; diagnostics=%q", data, diag.String())
			}
			if tc.wantGates == 0 {
				want := "permissions.allow_commands"
				if tc.status != "SUCCESS" {
					want = "reported status"
				}
				requireContains(t, err.Error(), want)
			}
		})
	}
	for _, agent := range []string{"agy", "claude"} {
		t.Run("spec review "+agent, func(t *testing.T) {
			t.Parallel()
			opts := specReviewFixture(t)
			opts.Specs, opts.Reviewer = []string{specReviewAlpha}, agent
			opts.Config.Runner.Agents[agent] = []string{
				opts.Config.Runner.Agents["critic"][0], "-test.run=^TestHelperAgentProcess$", "--",
				"--env", "REIFU_HELPER_AGENT=1",
				"--env", "REIFU_HELPER_MODE=" + agent + "-stream",
				"--env", "REIFU_CLAUDE_SCENARIO=spec-denied",
				"--env", "REIFU_AGY_SCENARIO=denied-report",
				"--env", "REIFU_TEST_STATUS=SUCCESS",
				"--env", "REIFU_TEST_REPORT=REIFU_REVIEW: pass",
				"spec", "--output-format", "stream-json",
			}
			var diag bytes.Buffer
			opts.Diagnostics = &diag
			_, err := RunSpecReview(context.Background(), opts)
			if agent == "agy" {
				if err == nil {
					t.Fatal("agy permission denial was rescued")
				}
				requireContains(t, err.Error(), "git status", "permissions.allow_commands")
			} else if err != nil || !strings.Contains(diag.String(), "reifu ran the denied checks") {
				t.Fatalf("err=%v diagnostics=%s", err, &diag)
			}
		})
	}
}

func TestAgyToolDenialAdvice(t *testing.T) {
	p := newAgyOutputParser(agyOutputStreamJSON, implementStep, "agy", &bytes.Buffer{})
	fmt.Fprintln(p, `{"event":"result","result":{"status":"SUCCESS","denied_actions":[{"action":"read_file","display_name":"Read file"}]}}`)
	out := p.finish()
	if out.Err == nil || !slices.Equal(out.DeniedCommands, []string{"Read file"}) {
		t.Fatalf("outcome=%+v", out)
	}
	msg := out.Err.Error()
	requireContains(t, msg, "Read file", "ランでは使えません")
	if strings.Contains(msg, "allow_commands") || strings.Contains(msg, "runner.tools") {
		t.Fatalf("unexpected advice: %s", msg)
	}
}

func TestAgyStreamAndJSONOutcomes(t *testing.T) {
	t.Parallel()
	exe, err := filepath.Abs(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	setup := func(t *testing.T, format, scenario string, noReview bool) (Options, *[]model.RunEvent) {
		t.Helper()
		opts, _ := fixture(t, true)
		opts.Phase = "01_alpha"
		opts.NoReview = noReview
		opts.Implementer = "agy"
		opts.Reviewer = "agy"
		opts.Config.Runner.Agents["agy"] = []string{
			exe, "-test.run=^TestHelperAgentProcess$", "--",
			"--env", "REIFU_HELPER_AGENT=1",
			"--env", "REIFU_HELPER_MODE=agy-stream",
			"--env", "REIFU_AGY_SCENARIO=" + scenario,
			"implement", "--output-format", format, "--print={prompt}",
		}
		var events []model.RunEvent
		opts.EventSink = func(ev model.RunEvent) { events = append(events, ev) }
		return opts, &events
	}

	t.Run("stream-json success records readable logs and allowed commands", func(t *testing.T) {
		t.Parallel()
		opts, events := setup(t, "stream-json", "success", false)
		res, err := Run(context.Background(), opts)
		if err != nil {
			t.Fatalf("run: %v", err)
		}
		p := res.State.Phases[0]
		if p.Status != model.PhaseCompleted || p.CommandsLog == "" || len(p.DeniedCommands) != 0 {
			t.Fatalf("phase = %+v", p)
		}
		implLog, err := ReadPhaseLog(opts.Root, *res.State, p.Name)
		if err != nil {
			t.Fatal(err)
		}
		requireContains(t, string(implLog), "[tool] run_command: go test ./... (ok)", "Completed implement.")
		if strings.Contains(string(implLog), `"event":"step_update"`) {
			t.Fatalf("raw stream-json leaked into implement log:\n%s", implLog)
		}
		var streamedLogs strings.Builder
		for _, ev := range *events {
			if ev.Type == model.EventLog {
				streamedLogs.WriteString(ev.Text)
			}
		}
		requireContains(t, streamedLogs.String(), "[tool] run_command: go test ./... (ok)", "Completed implement.")
		if strings.Contains(streamedLogs.String(), `"event":"init"`) {
			t.Fatalf("raw JSON leaked into EventLog: %s", streamedLogs.String())
		}
		cmdLog, err := ReadPhaseCommands(opts.Root, *res.State, p.Name)
		if err != nil {
			t.Fatal(err)
		}
		if cmdLog.Version != 1 || cmdLog.Phase != p.Name || len(cmdLog.Commands) != 2 {
			t.Fatalf("commands log = %+v", cmdLog)
		}
		if cmdLog.Commands[0].Step != implementStep || cmdLog.Commands[0].Command != "go test ./..." || cmdLog.Commands[0].Status != model.CommandAllowed ||
			cmdLog.Commands[1].Step != reviewStep || cmdLog.Commands[1].Status != model.CommandAllowed {
			t.Fatalf("unexpected commands: %+v", cmdLog.Commands)
		}
		summary, err := readText(opts.Root, res.State.RunDir+"/summary.md")
		if err != nil {
			t.Fatal(err)
		}
		requireContains(t, string(summary), "01_alpha_commands.json")

		// A run can still write its summary when a referenced command log is
		// corrupt, but the operator must see the read failure.
		if err := os.WriteFile(filepath.Join(opts.Root, p.CommandsLog), []byte("{"), 0600); err != nil {
			t.Fatal(err)
		}
		var diagnostics strings.Builder
		opts.Diagnostics = &diagnostics
		e := execution{Options: opts, run: *res.State}
		// A phase without denials never reads its command log, so a corrupt
		// log must not produce a warning.
		e.summary()
		if strings.Contains(diagnostics.String(), "warning: build run summary") {
			t.Fatalf("summary read the command log of a phase without denials:\n%s", diagnostics.String())
		}
		// Once the phase has a denial, the corrupt log must be reported.
		diagnostics.Reset()
		e.run.Phases = append([]model.PhaseRunRecord(nil), e.run.Phases...)
		e.run.Phases[0].DeniedCommands = []string{"go test ./..."}
		e.summary()
		requireContains(t, diagnostics.String(), "warning: build run summary", "decode", p.CommandsLog)
	})

	t.Run("stream-json headless auto-deny fails phase, records command, and resumes cleanly", func(t *testing.T) {
		opts, events := setup(t, "stream-json", "denied", true)
		res, err := Run(context.Background(), opts)
		if model.ExitCodeOf(err) != model.ExitDrift {
			t.Fatalf("expected ExitDrift on denied command, got %v", err)
		}
		requireContains(t, err.Error(), "cargo test --all", "permissions.allow_commands")
		p := res.State.Phases[0]
		if p.Status != model.PhaseFailed || p.ResumeStep != implementStep ||
			!slices.Equal(p.DeniedCommands, []string{"cargo test --all"}) || p.CommandsLog == "" {
			t.Fatalf("failed phase = %+v", p)
		}
		cmdLog, err := ReadPhaseCommands(opts.Root, *res.State, p.Name)
		if err != nil {
			t.Fatal(err)
		}
		if len(cmdLog.Commands) != 1 || cmdLog.Commands[0].Command != "cargo test --all" ||
			cmdLog.Commands[0].Status != model.CommandDenied || cmdLog.Commands[0].DeniedBy != "headless_auto_deny" {
			t.Fatalf("denied commands log = %+v", cmdLog)
		}
		summary, err := readText(opts.Root, res.State.RunDir+"/summary.md")
		if err != nil {
			t.Fatal(err)
		}
		requireContains(t, string(summary), "## Denied commands", "cargo test --all", "01_alpha_commands.json")
		phaseFailed := (*events)[len(*events)-2]
		runFailed := (*events)[len(*events)-1]
		if phaseFailed.Type != model.EventPhaseFailed || !slices.Equal(phaseFailed.DeniedCommands, []string{"cargo test --all"}) ||
			runFailed.Type != model.EventRunFailed || !slices.Equal(runFailed.DeniedCommands, []string{"cargo test --all"}) {
			t.Fatalf("failed events missing denied_commands: phase=%+v run=%+v", phaseFailed, runFailed)
		}

		// After the user grants permission and resumes, implement succeeds and clears denied_commands.
		setAgentsEnv(&opts.Config, "REIFU_AGY_SCENARIO", "success")
		opts.Phase = ""
		opts.NoReview = false
		opts.Resume = true
		resumed, err := Run(context.Background(), opts)
		if err != nil {
			t.Fatalf("resume after granting permission: %v", err)
		}
		rp := resumed.State.Phases[0]
		if rp.Status != model.PhaseCompleted || len(rp.DeniedCommands) != 0 || rp.ImplementCommit == "" {
			t.Fatalf("resumed phase = %+v", rp)
		}
		cmdLog, err = ReadPhaseCommands(opts.Root, *resumed.State, rp.Name)
		if err != nil {
			t.Fatal(err)
		}
		if len(cmdLog.Commands) != 1 || cmdLog.Commands[0].Status != model.CommandAllowed {
			t.Fatalf("resumed commands log = %+v", cmdLog)
		}
	})

	t.Run("stream-json empty response fails", func(t *testing.T) {
		t.Parallel()
		opts, _ := setup(t, "stream-json", "empty-response", true)
		res, err := Run(context.Background(), opts)
		if model.ExitCodeOf(err) != model.ExitDrift || !strings.Contains(err.Error(), "empty response") || res.State.Phases[0].Status != model.PhaseFailed {
			t.Fatalf("empty response: res=%+v err=%v", res.State, err)
		}
	})

	t.Run("stream-json ERROR status fails", func(t *testing.T) {
		t.Parallel()
		opts, _ := setup(t, "stream-json", "error-status", true)
		res, err := Run(context.Background(), opts)
		if model.ExitCodeOf(err) != model.ExitDrift || !strings.Contains(err.Error(), "model quota exceeded") || res.State.Phases[0].Status != model.PhaseFailed {
			t.Fatalf("error status: res=%+v err=%v", res.State, err)
		}
	})

	t.Run("stream-json explicit deny_rule recorded without suggesting allow_commands", func(t *testing.T) {
		t.Parallel()
		opts, _ := setup(t, "stream-json", "deny-rule-ok", true)
		res, err := Run(context.Background(), opts)
		if err != nil {
			t.Fatalf("deny-rule-ok should succeed when agent recovers: %v", err)
		}
		p := res.State.Phases[0]
		if len(p.DeniedCommands) != 0 {
			t.Fatalf("explicit deny_rule should not appear in allow candidates: %v", p.DeniedCommands)
		}
		cmdLog, err := ReadPhaseCommands(opts.Root, *res.State, p.Name)
		if err != nil || len(cmdLog.Commands) != 2 {
			t.Fatalf("commands log = %+v (%v)", cmdLog, err)
		}
		if cmdLog.Commands[1].Command != "git push --help" || cmdLog.Commands[1].Status != model.CommandDenied || cmdLog.Commands[1].DeniedBy != "deny_rule" {
			t.Fatalf("unexpected deny_rule record: %+v", cmdLog.Commands[1])
		}
	})

	t.Run("json format denied_actions records fallback tool name and fails", func(t *testing.T) {
		t.Parallel()
		opts, _ := setup(t, "json", "json-denied", true)
		res, err := Run(context.Background(), opts)
		if model.ExitCodeOf(err) != model.ExitDrift || !strings.Contains(err.Error(), "Bash") {
			t.Fatalf("json denied: res=%+v err=%v", res.State, err)
		}
		cmdLog, err := ReadPhaseCommands(opts.Root, *res.State, res.State.Phases[0].Name)
		if err != nil || len(cmdLog.Commands) != 1 || cmdLog.Commands[0].Tool != "Bash" || cmdLog.Commands[0].Status != model.CommandDenied {
			t.Fatalf("json denied commands = %+v (%v)", cmdLog, err)
		}
	})

	t.Run("malformed, truncated, and unknown events handled safely", func(t *testing.T) {
		t.Parallel()
		for _, scenario := range []string{"malformed", "truncated"} {
			opts, _ := setup(t, "stream-json", scenario, true)
			if _, err := Run(context.Background(), opts); model.ExitCodeOf(err) != model.ExitDrift {
				t.Fatalf("%s: expected ExitDrift, got %v", scenario, err)
			}
		}
		opts, _ := setup(t, "stream-json", "unknown-event", true)
		if res, err := Run(context.Background(), opts); err != nil || res.State.Phases[0].Status != model.PhaseCompleted {
			t.Fatalf("unknown-event: res=%+v err=%v", res.State, err)
		}
	})
}

func TestAgentEmptyOutputNoDiffSafetyNet(t *testing.T) {
	t.Parallel()
	t.Run("fails when git repo has no diff and agent emits nothing", func(t *testing.T) {
		t.Parallel()
		opts, _ := fixture(t, true)
		setAgentsEnv(&opts.Config, "REIFU_HELPER_MODE", "silent-noop", "REIFU_NOOP_TEXT", "")
		opts.Phase = "01_alpha"
		opts.NoReview = true
		res, err := Run(context.Background(), opts)
		if model.ExitCodeOf(err) != model.ExitDrift || !strings.Contains(err.Error(), "no repository changes and no output") || res.State.Phases[0].Status != model.PhaseFailed {
			t.Fatalf("silent noop: res=%+v err=%v", res.State, err)
		}
	})

	t.Run("allows legitimate zero-diff phase when agent emits text", func(t *testing.T) {
		t.Parallel()
		opts, _ := fixture(t, true)
		setAgentsEnv(&opts.Config, "REIFU_HELPER_MODE", "silent-noop", "REIFU_NOOP_TEXT", "Already satisfied; no changes needed.")
		opts.Phase = "01_alpha"
		opts.NoReview = true
		res, err := Run(context.Background(), opts)
		if err != nil || res.State.Phases[0].Status != model.PhaseCompleted {
			t.Fatalf("explained zero-diff phase failed: res=%+v err=%v", res.State, err)
		}
	})
}

func TestPhaseReviewModeLocked(t *testing.T) {
	root := t.TempDir()
	for _, tc := range []struct {
		name, body string
		mode       string
		locked     bool
		invalid    bool
	}{
		{"absent", "# Phase\n\nno mode\n", "", false, false},
		{"after the first heading", "# Phase\n## Tasks\n* **レビュー**: none\n", "", false, false},
		{"plain", "* **レビュー**: light\n", "light", false, false},
		{"full-width", "* **レビュー**: full（固定）\n", "full", true, false},
		{"half-width", "* **レビュー**: none(固定)\n", "none", true, false},
		{"english", "  * **Review**: light (locked)  \n", "light", true, false},
		{"english with 固定", "* **Review**: full （固定）\n", "full", true, false},
		{"japanese with locked", "* **レビュー**: none(locked)\n", "none", true, false},
		{"unknown suffix", "* **レビュー**: full locked\n", "", false, true},
		{"unclosed", "* **レビュー**: full（固定\n", "", false, true},
		{"spaced suffix", "* **Review**: full ( locked )\n", "", false, true},
		{"glued value", "* **レビュー**: fullx\n", "", false, true},
		{"unknown mode", "* **レビュー**: heavy（固定）\n", "", false, true},
		{"empty", "* **レビュー**:\n", "", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			put(t, root, "phase.md", tc.body)
			mode, locked, err := phaseReviewMode(root, "phase.md")
			if tc.invalid {
				if err == nil || !strings.Contains(err.Error(), "invalid review mode") {
					t.Fatalf("err = %v", err)
				}
				return
			}
			if err != nil || mode != tc.mode || locked != tc.locked {
				t.Fatalf("got %q %v (%v), want %q %v", mode, locked, err, tc.mode, tc.locked)
			}
		})
	}
}

// TestHelperReviewModeAgent is the agent of the review mode tests. The phase
// file drives the implementer with lines starting with @:
//
//	@write <path> <lines>  write a file
//	@say <text>            write a line to stdout
//	@fixsay <text>         write a line to stdout when fixing a review
//	@echo                  echo the whole prompt to stderr, like codex
//
// Every call is appended to $REIFU_RM_LOG, outside the repository.
func TestHelperReviewModeAgent(t *testing.T) {
	env, pos := parseHelperArgs()
	if helperEnv(env, "REIFU_RM_HELPER") != "1" {
		return
	}
	input, err := io.ReadAll(os.Stdin)
	if err != nil {
		t.Fatal(err)
	}
	role := ""
	if len(pos) > 0 {
		role = pos[len(pos)-1]
	} else {
		role = os.Args[len(os.Args)-1]
	}
	text := string(input)
	first := strings.TrimSpace(strings.SplitN(strings.TrimSpace(text), "\n", 2)[0])
	if helperEnv(env, sizeLogEnv) != "" {
		// Spec 043 tests: record the step, its REIFU_TEST_SIZE and the
		// prompt's test size line. A gate fix makes the gate pass.
		kind, phase := "implement", first
		switch {
		case strings.Contains(text, "Review the combined changes between Git commits "):
			kind, phase = "final", "-"
		case role == "review":
			kind, phase = "review", strings.TrimPrefix(first, "# Phase ")
		case strings.Contains(text, "reifu のゲートが失敗しました"):
			kind, phase = "gate_fix", "-"
		case strings.Contains(text, "## レビュー差し戻し"):
			kind = "review_fix"
		}
		appendSizeLog(t, env, kind, phase, testSizeSection(text))
		if kind == "gate_fix" {
			put(t, ".", "gate-ok", "fixed\n")
			fmt.Fprintln(os.Stdout, "REIFU_IMPLEMENT: complete")
			os.Exit(0)
		}
	}
	record := func(line string) {
		f, err := os.OpenFile(helperEnv(env, "REIFU_RM_LOG"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintln(f, line)
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
	}
	directives := func(prefix string, each func(string)) {
		for _, line := range strings.Split(text, "\n") {
			if rest, ok := strings.CutPrefix(strings.TrimSpace(line), prefix); ok {
				each(rest)
			}
		}
	}
	switch {
	case role == "review":
		kind := "full"
		if strings.Contains(text, "Review the main changes in the diff") {
			kind = "light"
		}
		record("review " + strings.TrimPrefix(first, "# Phase ") + " " + kind)
		verdict := helperEnv(env, "REIFU_RM_VERDICT")
		if verdict == "fail-until-fixed" {
			verdict = "REIFU_REVIEW: fail"
			if _, err := os.Stat("fixed.txt"); err == nil {
				verdict = ""
			}
		}
		fmt.Fprintf(os.Stdout, "reviewed\n%s\n", firstSet(verdict, "REIFU_REVIEW: pass"))
	case strings.Contains(text, "## レビュー差し戻し"):
		record("review_fix " + first)
		put(t, ".", "fixed.txt", "fixed\n")
		directives("@fixsay ", func(rest string) { fmt.Fprintln(os.Stdout, rest) })
		fmt.Fprintln(os.Stdout, "REIFU_IMPLEMENT: complete")
	default:
		section := "nosection"
		if strings.Contains(text, "## レビューの重さの見直し") {
			section = "section"
			if strings.Contains(text, "固定のため下げられません") {
				section += " locked"
			}
			if strings.Contains(text, "このランでは下げられません") {
				section += " nocommit"
			}
		}
		record("implement " + first + " " + section)
		directives("@echo", func(string) { fmt.Fprint(os.Stderr, text) })
		directives("@write ", func(rest string) {
			name, count, _ := strings.Cut(rest, " ")
			n, err := strconv.Atoi(count)
			if err != nil {
				t.Fatal(err)
			}
			put(t, ".", name, strings.Repeat("line\n", n))
		})
		directives("@say ", func(rest string) { fmt.Fprintln(os.Stdout, rest) })
		if helperEnv(env, "REIFU_RM_INCOMPLETE") == "1" {
			fmt.Fprintln(os.Stdout, "not yet\nREIFU_IMPLEMENT: incomplete")
		} else {
			fmt.Fprintln(os.Stdout, "REIFU_IMPLEMENT: complete")
		}
	}
	os.Exit(0)
}

// reviewModeFixture is a committed repository with the given phases and the
// review mode helper as both agents. It returns the diagnostics and the call log.
func reviewModeFixture(t *testing.T, phases map[string]string) (Options, *bytes.Buffer, string) {
	t.Helper()
	opts, _ := fixtureFromTemplate(t, phasesTemplateKey("review-mode", phases), func(dir string) error {
		for _, name := range []string{"01_alpha.md", "02_beta.md"} {
			if err := os.Remove(filepath.Join(dir, phasesDir, name)); err != nil {
				return err
			}
		}
		for name, body := range phases {
			if err := writeTemplateFile(dir, phasesDir+"/"+name+".md", name+"\n"+body); err != nil {
				return err
			}
		}
		if err := runTemplateGit(dir, "add", "-A"); err != nil {
			return err
		}
		return runTemplateGit(dir, "commit", "-m", "phases")
	})
	log := filepath.Join(t.TempDir(), "calls.log")
	exe, err := filepath.Abs(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	opts.Config.Runner.Agents["builder"] = []string{exe, "-test.run=^TestHelperReviewModeAgent$", "--", "--env", "REIFU_RM_HELPER=1", "--env", "REIFU_RM_LOG=" + log, "implement"}
	opts.Config.Runner.Agents["critic"] = []string{exe, "-test.run=^TestHelperReviewModeAgent$", "--", "--env", "REIFU_RM_HELPER=1", "--env", "REIFU_RM_LOG=" + log, "review"}
	opts.HeartbeatInterval = 50 * time.Millisecond
	var diagnostics bytes.Buffer
	opts.Diagnostics = &diagnostics
	return opts, &diagnostics, log
}

// sizeLogEnv names the file (outside the project) where the spec 043 tests'
// helper agents and gate commands record what they saw.
const sizeLogEnv = "REIFU_HELPER_SIZE_LOG"

// appendSizeLog appends "who<TAB>name<TAB>REIFU_TEST_SIZE<TAB>section" to
// $REIFU_HELPER_SIZE_LOG; an unset REIFU_TEST_SIZE is "unset".
func appendSizeLog(t *testing.T, env map[string]string, who, name, section string) {
	size, set := os.LookupEnv(model.TestSizeEnv)
	if !set {
		size = "unset"
	}
	f, err := os.OpenFile(helperEnv(env, sizeLogEnv), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprintf(f, "%s\t%s\t%s\t%s\n", who, name, size, section)
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

// testSizeSection returns the prompt's "このフェーズの大きさは" line, or "-".
func testSizeSection(text string) string {
	if !strings.Contains(text, "## このフェーズのテストの大きさ（reifu）") {
		return "-"
	}
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(line, "このフェーズの大きさは") {
			return strings.TrimSpace(line)
		}
	}
	return "?"
}

// readSizeLog returns the recorded lines; a missing file is none.
func readSizeLog(t *testing.T, path string) []string {
	t.Helper()
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(strings.ReplaceAll(string(data), "\r\n", "\n")), "\n")
}

// testSizeFixture is reviewModeFixture with the spec 043 size log and the given
// phases. It returns the size log path.
func testSizeFixture(t *testing.T, phases map[string]string) (Options, *bytes.Buffer, string) {
	t.Helper()
	opts, diagnostics, _ := reviewModeFixture(t, phases)
	sizeLog := filepath.Join(t.TempDir(), "sizes.log")
	setAgentsEnv(&opts.Config, sizeLogEnv, sizeLog)
	return opts, diagnostics, sizeLog
}

// helperGate is a gate command that records tag in the size log and passes
// once gate-ok exists.
func helperGate(t *testing.T, tag string) []string {
	t.Helper()
	skipMedium(t)
	exe, err := filepath.Abs(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	return []string{exe, "-test.run=^TestHelperGateProcess$", "--", "--env", "REIFU_HELPER_GATE=1", tag}
}

func helperGateWithSizeLog(t *testing.T, tag, sizeLog string) []string {
	t.Helper()
	return withArgEnv(helperGate(t, tag), sizeLogEnv, sizeLog)
}

func agentCalls(t *testing.T, log string) []string {
	t.Helper()
	data, err := os.ReadFile(log)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(strings.ReplaceAll(string(data), "\r\n", "\n")), "\n")
}

func requireDecision(t *testing.T, p model.PhaseRunRecord, mode string, want *model.ReviewModeDecision) {
	t.Helper()
	if p.ReviewMode != mode {
		t.Errorf("%s: review mode = %q, want %q", p.Name, p.ReviewMode, mode)
	}
	if want == nil {
		if p.ReviewModeDecision != nil {
			t.Errorf("%s: unexpected decision %+v", p.Name, *p.ReviewModeDecision)
		}
		return
	}
	got := p.ReviewModeDecision
	if got == nil {
		t.Fatalf("%s: no decision, want %+v", p.Name, *want)
	}
	if got.Design != want.Design || got.Requested != want.Requested || got.Adopted != want.Adopted ||
		got.Reason != want.Reason || got.RejectedBy != want.RejectedBy ||
		(got.DiffLines == nil) != (want.DiffLines == nil) || (got.DiffLines != nil && *got.DiffLines != *want.DiffLines) {
		t.Errorf("%s: decision = %+v (lines %v), want %+v (lines %v)", p.Name, *got, got.DiffLines, *want, want.DiffLines)
	}
}

func intPtr(n int) *int { return &n }

func TestRunReviewModeLowered(t *testing.T) {
	t.Parallel()
	opts, diagnostics, log := reviewModeFixture(t, map[string]string{
		"01_alpha": "* **レビュー**: light\n\n@write small.txt 3\n@say a three line helper\n@say REIFU_REVIEW_MODE: none\n",
		"02_beta":  "* **Review**: full\n\n@write beta.txt 4\n@say only a constant\n@say **REIFU_REVIEW_MODE: light**\n",
	})
	result, err := Run(context.Background(), opts)
	if err != nil {
		t.Fatalf("run: %v\n%s", err, diagnostics)
	}
	alpha, beta := result.State.Phases[0], result.State.Phases[1]
	requireDecision(t, alpha, "none", &model.ReviewModeDecision{Design: "light", Requested: "none", Adopted: "none", Reason: "a three line helper", DiffLines: intPtr(3)})
	requireDecision(t, beta, "light", &model.ReviewModeDecision{Design: "full", Requested: "light", Adopted: "light", Reason: "only a constant", DiffLines: intPtr(4)})
	if want := []string{"implement 01_alpha section", "implement 02_beta section", "review 02_beta light"}; !slices.Equal(agentCalls(t, log), want) {
		t.Fatalf("calls = %q, want %q", agentCalls(t, log), want)
	}
	requireContains(t, diagnostics.String(), "review mode 01_alpha: light -> none\n", "review mode 02_beta: full -> light\n")
	// The ledger is in the implementation commit of the lowered phase.
	subjects := strings.ReplaceAll(gitOK(t, opts.Root, "log", "-4", "--format=%s"), "\r", "")
	if subjects != "fix(review): address review for 02_beta\nfeat(phase): complete 02_beta\nfeat(phase): complete 01_alpha\nphases" {
		t.Fatalf("commits: %s", subjects)
	}
	files := gitOK(t, opts.Root, "show", "--name-only", "--format=", "HEAD~2")
	requireContains(t, files, "small.txt", phasesDir+"/completed.json")
	if alpha.ReviewCommit != "" || alpha.ReviewVerdict != "" {
		t.Fatalf("the lowered phase was reviewed: %+v", alpha)
	}
	saved, err := loadState(opts.Root, checkpoint)
	if err != nil || saved.Phases[0].ReviewModeDecision == nil || saved.Phases[0].ReviewModeDecision.Adopted != "none" {
		t.Fatalf("saved decision: %+v (%v)", saved.Phases[0], err)
	}
}

func TestRunReviewModeRejected(t *testing.T) {
	t.Parallel()
	t.Run("diff too large, protected paths and locked", func(t *testing.T) {
		t.Parallel()
		opts, diagnostics, log := reviewModeFixture(t, map[string]string{
			"01_alpha": "* **レビュー**: light\n\n@write big.txt 10\n@say more than it looked\n@say REIFU_REVIEW_MODE: none\n",
			"02_beta":  "* **レビュー**: full\n\n@write prompts/review.md 1\n@say REIFU_REVIEW_MODE: light\n",
			"03_gamma": "* **レビュー**: full\n\n@write internal/fsx/a.go 1\n@say REIFU_REVIEW_MODE: light\n",
			"04_delta": "* **レビュー**: light（固定）\n\n@write d.txt 1\n@say REIFU_REVIEW_MODE: none\n",
		})
		five := 5
		opts.Config.Workflow.ReviewDowngradeMaxLines = &five
		opts.Config.Workflow.ReviewProtectedPaths = []string{"internal/fsx/**"}
		result, err := Run(context.Background(), opts)
		if err != nil {
			t.Fatalf("run: %v\n%s", err, diagnostics)
		}
		p := result.State.Phases
		requireDecision(t, p[0], "light", &model.ReviewModeDecision{Design: "light", Requested: "none", Adopted: "light", Reason: "more than it looked", RejectedBy: model.ReviewRejectDiffTooLarge, DiffLines: intPtr(6)})
		requireDecision(t, p[1], "full", &model.ReviewModeDecision{Design: "full", Requested: "light", Adopted: "full", RejectedBy: model.ReviewRejectProtectedPath, DiffLines: intPtr(2)})
		requireDecision(t, p[2], "full", &model.ReviewModeDecision{Design: "full", Requested: "light", Adopted: "full", RejectedBy: model.ReviewRejectProtectedPath, DiffLines: intPtr(1)})
		requireDecision(t, p[3], "light", &model.ReviewModeDecision{Design: "light", Requested: "none", Adopted: "light", RejectedBy: model.ReviewRejectLocked})
		if !p[3].ReviewModeLocked || p[0].ReviewModeLocked {
			t.Fatalf("locks: %v %v", p[0].ReviewModeLocked, p[3].ReviewModeLocked)
		}
		want := []string{
			"implement 01_alpha section", "review 01_alpha light",
			"implement 02_beta section", "review 02_beta full",
			"implement 03_gamma section", "review 03_gamma full",
			"implement 04_delta section locked", "review 04_delta light",
		}
		if got := agentCalls(t, log); !slices.Equal(got, want) {
			t.Fatalf("calls = %q, want %q", got, want)
		}
		requireContains(t, diagnostics.String(),
			"review mode 01_alpha: none requested, kept light (diff_too_large: 6 > 5 lines)\n",
			"review mode 02_beta: light requested, kept full (protected_path)\n",
			"review mode 03_gamma: light requested, kept full (protected_path)\n",
			"review mode 04_delta: none requested, kept light (locked)\n")
	})
	t.Run("no commit", func(t *testing.T) {
		t.Parallel()
		opts, diagnostics, log := reviewModeFixture(t, map[string]string{
			"01_alpha": "* **レビュー**: light\n\n@write a.txt 1\n@say REIFU_REVIEW_MODE: none\n",
			"02_beta":  "* **レビュー**: light\n\n@write b.txt 1\n@say REIFU_REVIEW_MODE: none\n",
		})
		opts.NoCommit = true
		result, err := Run(context.Background(), opts)
		if err != nil {
			t.Fatalf("run: %v\n%s", err, diagnostics)
		}
		for _, p := range result.State.Phases {
			requireDecision(t, p, "light", &model.ReviewModeDecision{Design: "light", Requested: "none", Adopted: "light", RejectedBy: model.ReviewRejectFactsUnavailable})
		}
		want := []string{"implement 01_alpha section nocommit", "review 01_alpha light", "implement 02_beta section nocommit", "review 02_beta light"}
		if got := agentCalls(t, log); !slices.Equal(got, want) {
			t.Fatalf("calls = %q, want %q", got, want)
		}
		requireContains(t, diagnostics.String(), "review mode 02_beta: none requested, kept light (facts_unavailable)\n")
	})
}

func TestRunReviewModeRaised(t *testing.T) {
	t.Parallel()
	t.Run("none to full", func(t *testing.T) {
		t.Parallel()
		opts, diagnostics, log := reviewModeFixture(t, map[string]string{
			"01_alpha": "* **レビュー**: none\n\n@write a.txt 1\n@say touches the lock file\n@say REIFU_REVIEW_MODE: full\n",
			"02_beta":  "* **レビュー**: none\n\n@write b.txt 1\n",
		})
		result, err := Run(context.Background(), opts)
		if err != nil {
			t.Fatalf("run: %v\n%s", err, diagnostics)
		}
		requireDecision(t, result.State.Phases[0], "full", &model.ReviewModeDecision{Design: "none", Requested: "full", Adopted: "full", Reason: "touches the lock file"})
		requireDecision(t, result.State.Phases[1], "none", nil)
		want := []string{"implement 01_alpha section", "review 01_alpha full", "implement 02_beta section"}
		if got := agentCalls(t, log); !slices.Equal(got, want) {
			t.Fatalf("calls = %q, want %q", got, want)
		}
		requireContains(t, diagnostics.String(), "review mode 01_alpha: none -> full\n")
		if result.State.Phases[0].ReviewVerdict != VerdictPass || result.State.Phases[1].ReviewVerdict != "" {
			t.Fatalf("the raised phase was not reviewed: %+v", result.State.Phases[0])
		}
	})
	t.Run("all none checks the reviewer before starting", func(t *testing.T) {
		t.Parallel()
		opts, _, log := reviewModeFixture(t, map[string]string{
			"01_alpha": "* **レビュー**: none\n\n@write a.txt 1\n",
		})
		opts.Config.Runner.Agents["critic"] = []string{filepath.Join(opts.Root, "missing-reviewer")}
		if _, err := Run(context.Background(), opts); err == nil || !strings.Contains(err.Error(), "missing-reviewer") {
			t.Fatalf("err = %v", err)
		}
		if calls := agentCalls(t, log); len(calls) != 0 {
			t.Fatalf("an agent ran: %q", calls)
		}
	})
	t.Run("resuming implement_commit needs no reviewer", func(t *testing.T) {
		t.Parallel()
		opts, diagnostics, log := reviewModeFixture(t, map[string]string{
			"01_alpha": "* **レビュー**: none\n\n@write a.txt 1\n@say REIFU_REVIEW_MODE: full\n",
		})
		zero := 0
		opts.Config.Workflow.GateSteps = [][]string{helperGate(t, "gate")}
		opts.Config.Workflow.GateRetries = &zero
		gate := opts.Config.Gate()
		opts.GateApproved = func() (model.Gate, bool, error) { return gate, true, nil }
		result, err := Run(context.Background(), opts)
		var gateErr *GateFailedError
		if !errors.As(err, &gateErr) || result.State.Phases[0].ResumeStep != implementCommitStep {
			t.Fatalf("first run: %v (%+v)", err, result.State)
		}
		put(t, opts.Root, "gate-ok", "ok\n")
		opts.Config.Runner.Agents["critic"] = []string{filepath.Join(opts.Root, "missing-reviewer")}
		opts.Resume, opts.AllowDirty = true, true
		result, err = Run(context.Background(), opts)
		if err != nil {
			t.Fatalf("resume: %v\n%s", err, diagnostics)
		}
		// The request was lost with the first run: the design mode stays.
		requireDecision(t, result.State.Phases[0], "none", nil)
		if got := agentCalls(t, log); !slices.Equal(got, []string{"implement 01_alpha section"}) {
			t.Fatalf("calls = %q", got)
		}
	})
	t.Run("missing review prompt keeps light", func(t *testing.T) {
		t.Parallel()
		opts, diagnostics, log := reviewModeFixture(t, map[string]string{
			"01_alpha": "* **レビュー**: none\n\n@write a.txt 1\n@say REIFU_REVIEW_MODE: full\n",
			"02_beta":  "* **レビュー**: light\n\n@write b.txt 1\n@say REIFU_REVIEW_MODE: full\n",
		})
		gitOK(t, opts.Root, "rm", "-q", reviewPrompt)
		gitOK(t, opts.Root, "commit", "-m", "no review prompt")
		opts.ReviewRetries, opts.ReviewRetriesSet = 0, true
		setAgentsEnv(&opts.Config, "REIFU_RM_VERDICT", "REIFU_REVIEW: fail")
		result, err := Run(context.Background(), opts)
		var failed *ReviewFailedError
		if !errors.As(err, &failed) {
			t.Fatalf("first run: %v\n%s", err, diagnostics)
		}
		requireDecision(t, result.State.Phases[0], "light", &model.ReviewModeDecision{Design: "none", Requested: "full", Adopted: "light", RejectedBy: model.ReviewRejectReviewPromptMissing})
		requireContains(t, diagnostics.String(), "review mode 01_alpha: full requested, none -> light (review_prompt_missing)\n")
		setAgentsEnv(&opts.Config, "REIFU_RM_VERDICT", "")
		opts.Resume, opts.ReviewRetriesSet = true, false
		result, err = Run(context.Background(), opts)
		if err != nil {
			t.Fatalf("resume: %v\n%s", err, diagnostics)
		}
		requireDecision(t, result.State.Phases[0], "light", &model.ReviewModeDecision{Design: "none", Requested: "full", Adopted: "light", RejectedBy: model.ReviewRejectReviewPromptMissing})
		requireDecision(t, result.State.Phases[1], "light", &model.ReviewModeDecision{Design: "light", Requested: "full", Adopted: "light", RejectedBy: model.ReviewRejectReviewPromptMissing})
		want := []string{"implement 01_alpha section", "review 01_alpha light", "review 01_alpha light", "implement 02_beta section", "review 02_beta light"}
		if got := agentCalls(t, log); !slices.Equal(got, want) {
			t.Fatalf("calls = %q, want %q", got, want)
		}
		if summary := result.State.Summary(); summary.Status != model.PhaseCompleted {
			t.Fatalf("summary: %+v", summary)
		}
	})
}

func TestRunReviewModeResumeAndIgnored(t *testing.T) {
	t.Parallel()
	t.Run("resume uses the recorded decision", func(t *testing.T) {
		t.Parallel()
		opts, diagnostics, log := reviewModeFixture(t, map[string]string{
			"01_alpha": "* **レビュー**: full\n\n@write a.txt 2\n@say REIFU_REVIEW_MODE: light\n",
		})
		opts.ReviewRetries, opts.ReviewRetriesSet = 0, true
		setAgentsEnv(&opts.Config, "REIFU_RM_VERDICT", "REIFU_REVIEW: fail")
		if _, err := Run(context.Background(), opts); err == nil {
			t.Fatal("the review did not fail")
		}
		// Neither the phase file nor the implementer is consulted again.
		put(t, opts.Root, phasesDir+"/01_alpha.md", "01_alpha\n* **レビュー**: none\n")
		setAgentsEnv(&opts.Config, "REIFU_RM_VERDICT", "")
		diagnostics.Reset()
		opts.Resume, opts.ReviewRetriesSet, opts.AllowDirty = true, false, true
		result, err := Run(context.Background(), opts)
		if err != nil {
			t.Fatalf("resume: %v\n%s", err, diagnostics)
		}
		requireDecision(t, result.State.Phases[0], "light", &model.ReviewModeDecision{Design: "full", Requested: "light", Adopted: "light", DiffLines: intPtr(2)})
		if want := []string{"implement 01_alpha section", "review 01_alpha light", "review 01_alpha light"}; !slices.Equal(agentCalls(t, log), want) {
			t.Fatalf("calls = %q, want %q", agentCalls(t, log), want)
		}
		if strings.Contains(diagnostics.String(), "review mode") {
			t.Fatalf("decided again: %s", diagnostics)
		}
	})
	t.Run("resume keeps the lock", func(t *testing.T) {
		t.Parallel()
		opts, diagnostics, log := reviewModeFixture(t, map[string]string{
			"01_alpha": "* **Review**: light (locked)\n\n@write a.txt 1\n@say REIFU_REVIEW_MODE: none\n",
		})
		setAgentsEnv(&opts.Config, "REIFU_RM_INCOMPLETE", "1")
		var incomplete *ImplementIncompleteError
		if _, err := Run(context.Background(), opts); !errors.As(err, &incomplete) {
			t.Fatalf("first run: %v", err)
		}
		put(t, opts.Root, phasesDir+"/01_alpha.md", "01_alpha\n* **Review**: light\n\n@write a.txt 1\n@say REIFU_REVIEW_MODE: none\n")
		setAgentsEnv(&opts.Config, "REIFU_RM_INCOMPLETE", "")
		opts.Resume, opts.AllowDirty = true, true
		result, err := Run(context.Background(), opts)
		if err != nil {
			t.Fatalf("resume: %v\n%s", err, diagnostics)
		}
		if !result.State.Phases[0].ReviewModeLocked {
			t.Fatal("the lock was not kept")
		}
		requireDecision(t, result.State.Phases[0], "light", &model.ReviewModeDecision{Design: "light", Requested: "none", Adopted: "light", RejectedBy: model.ReviewRejectLocked})
		if want := []string{"implement 01_alpha section locked", "implement 01_alpha section locked", "review 01_alpha light"}; !slices.Equal(agentCalls(t, log), want) {
			t.Fatalf("calls = %q, want %q", agentCalls(t, log), want)
		}
	})
	t.Run("no review", func(t *testing.T) {
		t.Parallel()
		opts, diagnostics, log := reviewModeFixture(t, map[string]string{
			"01_alpha": "* **レビュー**: none\n\n@write a.txt 1\n@say REIFU_REVIEW_MODE: full\n",
		})
		opts.NoReview = true
		result, err := Run(context.Background(), opts)
		if err != nil {
			t.Fatalf("run: %v\n%s", err, diagnostics)
		}
		requireDecision(t, result.State.Phases[0], "none", nil)
		if want := []string{"implement 01_alpha nosection"}; !slices.Equal(agentCalls(t, log), want) {
			t.Fatalf("calls = %q, want %q", agentCalls(t, log), want)
		}
	})
	t.Run("review fix output is not read", func(t *testing.T) {
		t.Parallel()
		opts, diagnostics, log := reviewModeFixture(t, map[string]string{
			"01_alpha": "* **レビュー**: full\n\n@write a.txt 1\n@fixsay REIFU_REVIEW_MODE: none\n",
		})
		setAgentsEnv(&opts.Config, "REIFU_RM_VERDICT", "fail-until-fixed")
		result, err := Run(context.Background(), opts)
		if err != nil {
			t.Fatalf("run: %v\n%s", err, diagnostics)
		}
		requireDecision(t, result.State.Phases[0], "full", nil)
		if want := []string{"implement 01_alpha section", "review 01_alpha full", "review_fix 01_alpha", "review 01_alpha full"}; !slices.Equal(agentCalls(t, log), want) {
			t.Fatalf("calls = %q, want %q", agentCalls(t, log), want)
		}
	})
	t.Run("an echoed prompt is not a request", func(t *testing.T) {
		t.Parallel()
		opts, diagnostics, log := reviewModeFixture(t, map[string]string{
			"01_alpha": "* **レビュー**: light\n\nExample of the report:\nREIFU_REVIEW_MODE: none\n\n@write a.txt 1\n@echo\n",
		})
		result, err := Run(context.Background(), opts)
		if err != nil {
			t.Fatalf("run: %v\n%s", err, diagnostics)
		}
		requireDecision(t, result.State.Phases[0], "light", nil)
		implementLog, err := readText(opts.Root, result.State.Phases[0].ImplementLog)
		if err != nil {
			t.Fatal(err)
		}
		requireContains(t, string(implementLog), "\nREIFU_REVIEW_MODE: none\n")
		if want := []string{"implement 01_alpha section", "review 01_alpha light"}; !slices.Equal(agentCalls(t, log), want) {
			t.Fatalf("calls = %q, want %q", agentCalls(t, log), want)
		}
	})
	t.Run("silent agent", func(t *testing.T) {
		t.Parallel()
		opts, diagnostics, log := reviewModeFixture(t, map[string]string{
			"01_alpha": "* **レビュー**: light\n\n@write a.txt 1\n",
			"02_beta":  "\n@write b.txt 1\n",
		})
		result, err := Run(context.Background(), opts)
		if err != nil {
			t.Fatalf("run: %v\n%s", err, diagnostics)
		}
		requireDecision(t, result.State.Phases[0], "light", nil)
		requireDecision(t, result.State.Phases[1], "", nil)
		if want := []string{"implement 01_alpha section", "review 01_alpha light", "implement 02_beta section", "review 02_beta full"}; !slices.Equal(agentCalls(t, log), want) {
			t.Fatalf("calls = %q, want %q", agentCalls(t, log), want)
		}
		if strings.Contains(diagnostics.String(), "review mode") {
			t.Fatalf("decided without a request: %s", diagnostics)
		}
	})
}

// T4: a run probes Codex once and applies the same scope to the implementer,
// the phase reviewer and the final reviewer.
func TestRunCodexScopeProbedOnce(t *testing.T) {
	opts, progress := fixture(t, true)
	dir := fakeCodexOnPath(t)
	t.Setenv("REIFU_FAKE_CODEX_DELEGATE", "1")
	t.Setenv("REIFU_HELPER_VERDICT", "REIFU_REVIEW: pass")
	opts.Implementer, opts.Reviewer = "codex", "codex"
	opts.Phase, opts.FinalReview = "01_alpha", true
	res, err := Run(context.Background(), opts)
	if err != nil || res.State == nil || res.State.FinalReviewVerdict != VerdictPass {
		t.Fatalf("run = %+v (%v)\n%s", res.State, err, progress)
	}
	probes, argv := fakeCodexCalls(t, dir)
	if !slices.Equal(probes, []string{"features", "mcp"}) {
		t.Fatalf("probes = %q, want one features and one mcp probe", probes)
	}
	if len(argv) != 3 {
		t.Fatalf("agent calls = %q, want implement, review and final review", argv)
	}
	for _, line := range argv {
		if !strings.HasSuffix(strings.TrimSpace(line), fakeCodexScope) {
			t.Errorf("agent args %q do not end with %q", line, fakeCodexScope)
		}
	}
	if !strings.Contains(argv[0], "workspace-write") || !strings.Contains(argv[1], "read-only") || !strings.Contains(argv[2], "read-only") {
		t.Fatalf("agent calls = %q", argv)
	}
	if strings.Contains(progress.String(), "could not inspect codex") {
		t.Fatalf("unexpected probe warning:\n%s", progress)
	}
}

// T4: resuming from the commit step needs no agent, so Codex is not probed.
func TestRunCodexScopeNotProbedWithoutCodexStep(t *testing.T) {
	opts, progress := fixture(t, true)
	dir := fakeCodexOnPath(t)
	opts.Implementer, opts.NoReview, opts.Phase = "codex", true, "01_alpha"
	e := execution{Options: opts}
	if err := e.prepare(); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	base := gitOK(t, opts.Root, "rev-parse", "HEAD")
	phase := &e.run.Phases[0]
	phase.Status, phase.ResumeStep, phase.CommitBase = model.PhaseImplementing, implementCommitStep, &base
	put(t, opts.Root, phase.ImplementLog, "completed agent\n")
	put(t, opts.Root, "generated.txt", "generated\n")
	if err := e.save(); err != nil {
		t.Fatal(err)
	}
	if sha, err := CommitAll(ctx, opts.Root, "feat(phase): complete "+phase.Name); err != nil || sha == "" {
		t.Fatalf("commit: %q (%v)", sha, err)
	}
	opts.Resume, opts.Phase, opts.NoReview = true, "", false
	res, err := Run(ctx, opts)
	if err != nil || res.State.Phases[0].Status != model.PhaseCompleted {
		t.Fatalf("resume = %+v (%v)\n%s", res.State, err, progress)
	}
	if probes, argv := fakeCodexCalls(t, dir); len(probes) != 0 || len(argv) != 0 {
		t.Fatalf("probes = %q, agent calls = %q", probes, argv)
	}
}

// T4: --dry-run never probes Codex and plans the unprobed Codex arguments.
func TestDryRunDoesNotProbeCodex(t *testing.T) {
	requireUnprobed := func(t *testing.T, dir string, argv ...[]string) {
		t.Helper()
		if probes, calls := fakeCodexCalls(t, dir); len(probes) != 0 || len(calls) != 0 {
			t.Fatalf("probes = %q, agent calls = %q", probes, calls)
		}
		for _, a := range argv {
			if len(a) == 0 || a[0] != "codex" || a[len(a)-1] != "-" {
				t.Fatalf("plan argv = %q", a)
			}
			for _, arg := range a {
				if arg == "--disable" || strings.HasPrefix(arg, "mcp_servers.") {
					t.Fatalf("plan argv has probed arguments: %q", a)
				}
			}
		}
	}
	t.Run("run", func(t *testing.T) {
		opts, progress := fixture(t, true)
		dir := fakeCodexOnPath(t)
		opts.Implementer, opts.Reviewer, opts.DryRun = "codex", "codex", true
		res, err := Run(context.Background(), opts)
		if err != nil || res.Plan == nil || res.Plan.Reviewer == nil {
			t.Fatalf("plan = %+v (%v)", res.Plan, err)
		}
		requireUnprobed(t, dir, res.Plan.Agent.Argv, res.Plan.Reviewer.Argv)
		if strings.Contains(progress.String(), "could not inspect codex") {
			t.Fatalf("dry run warned:\n%s", progress)
		}
	})
	t.Run("feature", func(t *testing.T) {
		opts := featureFixture(t, "")
		dir := fakeCodexOnPath(t)
		opts.Agent, opts.Reviewer, opts.DryRun = "codex", "codex", true
		res, err := RunFeature(context.Background(), opts)
		if err != nil || res.Plan == nil || res.Plan.Reviewer == nil {
			t.Fatalf("plan = %+v (%v)", res.Plan, err)
		}
		requireUnprobed(t, dir, res.Plan.Agent.Argv, res.Plan.Reviewer.Argv)
	})
	t.Run("spec review", func(t *testing.T) {
		opts := specReviewFixture(t)
		dir := fakeCodexOnPath(t)
		opts.Agent, opts.Reviewer, opts.DryRun = "codex", "codex", true
		res, err := RunSpecReview(context.Background(), opts)
		if err != nil || res.Plan == nil || res.Plan.Reviewer != "codex" {
			t.Fatalf("plan = %+v (%v)", res.Plan, err)
		}
		requireUnprobed(t, dir)
	})
}

// T4: feature, spec review and lessons extract probe once after resolving the
// Codex path and pass the scope to the agent.
func TestCodexScopeAppliedAtEntries(t *testing.T) {
	for _, entry := range []string{"feature", "spec review", "lessons extract"} {
		t.Run(entry, func(t *testing.T) {
			var dir string
			ctx := context.Background()
			switch entry {
			case "feature":
				opts := featureFixture(t, "")
				dir = fakeCodexOnPath(t)
				opts.Agent, opts.Reviewer, opts.NoCommit = "codex", "codex", true
				_, _ = RunFeature(ctx, opts) // The fake codex answers no marker; only its arguments matter.
			case "spec review":
				opts := specReviewFixture(t)
				dir = fakeCodexOnPath(t)
				opts.Agent, opts.Reviewer, opts.NoCommit = "codex", "codex", true
				_, _ = RunSpecReview(ctx, opts)
			case "lessons extract":
				base, _ := fixture(t, true)
				dir = fakeCodexOnPath(t)
				put(t, base.Root, ".reifu/runs/2026/01_review.md", "Historical finding\n")
				_, _ = ExtractLessons(ctx, LessonsExtractOptions{Root: base.Root, Config: base.Config, Agent: "codex",
					Kind: "code", NoCommit: true, Progress: io.Discard})
			}
			probes, argv := fakeCodexCalls(t, dir)
			if !slices.Equal(probes, []string{"features", "mcp"}) {
				t.Fatalf("probes = %q", probes)
			}
			if len(argv) == 0 {
				t.Fatal("the fake codex agent was not started")
			}
			for _, line := range argv {
				if !strings.HasSuffix(strings.TrimSpace(line), fakeCodexScope) {
					t.Errorf("agent args %q do not end with %q", line, fakeCodexScope)
				}
			}
		})
	}
}

// T5 (spec 042): each entry probes the caches once at its start and passes
// writable_roots to workspace-write Codex and the permission profile to
// read-only Codex (the OS check is replaced with the Windows treatment).
func TestRunCodexCacheDirsApplied(t *testing.T) {
	cacheDirs := []string{"GOCACHE", "GOMODCACHE"}
	for _, entry := range []string{"run", "run --fix", "feature", "spec review", "lessons extract"} {
		t.Run(entry, func(t *testing.T) {
			var codexDir, goDir, cacheBase string
			ctx := context.Background()
			switch entry {
			case "run", "run --fix":
				opts, progress := fixture(t, true)
				codexDir = fakeCodexOnPath(t)
				goDir, cacheBase = fakeGoOnPath(t)
				t.Setenv("REIFU_FAKE_CODEX_DELEGATE", "1")
				t.Setenv("REIFU_HELPER_VERDICT", "REIFU_REVIEW: pass")
				opts.Config.Workflow.CacheDirs = cacheDirs
				opts.Implementer, opts.Reviewer = "codex", "codex"
				opts.Phase, opts.FinalReview = "01_alpha", true
				if entry == "run --fix" {
					// The --fix reviewer runs workspace-write, so the fake codex
					// starts it as the implement helper; give it a verdict.
					t.Setenv("REIFU_HELPER_IMPLEMENT_REPORT", "REIFU_REVIEW: pass")
					opts.ReviewFix, opts.ReviewFixSet = true, true
				}
				res, err := Run(ctx, opts)
				if err != nil || res.State == nil || res.State.FinalReviewVerdict != VerdictPass {
					t.Fatalf("run = %+v (%v)\n%s", res.State, err, progress)
				}
				if strings.Contains(progress.String(), "cannot use cache") {
					t.Fatalf("unexpected cache warning:\n%s", progress)
				}
			case "feature":
				opts := featureFixture(t, "")
				codexDir = fakeCodexOnPath(t)
				goDir, cacheBase = fakeGoOnPath(t)
				opts.Config.Workflow.CacheDirs = cacheDirs
				opts.Agent, opts.Reviewer, opts.NoCommit = "codex", "codex", true
				_, _ = RunFeature(ctx, opts) // The fake codex answers no marker; only its arguments matter.
			case "spec review":
				opts := specReviewFixture(t)
				codexDir = fakeCodexOnPath(t)
				goDir, cacheBase = fakeGoOnPath(t)
				opts.Config.Workflow.CacheDirs = cacheDirs
				opts.Agent, opts.Reviewer, opts.NoCommit = "codex", "codex", true
				_, _ = RunSpecReview(ctx, opts)
			case "lessons extract":
				base, _ := fixture(t, true)
				codexDir = fakeCodexOnPath(t)
				goDir, cacheBase = fakeGoOnPath(t)
				base.Config.Workflow.CacheDirs = cacheDirs
				put(t, base.Root, ".reifu/runs/2026/01_review.md", "Historical finding\n")
				_, _ = ExtractLessons(ctx, LessonsExtractOptions{Root: base.Root, Config: base.Config, Agent: "codex",
					Kind: "code", NoCommit: true, Progress: io.Discard})
			}
			if calls := fakeGoCalls(t, goDir); !slices.Equal(calls, []string{"env GOCACHE", "env GOMODCACHE"}) {
				t.Fatalf("go calls = %q, want one per name", calls)
			}
			_, argv := fakeCodexCalls(t, codexDir)
			if len(argv) == 0 {
				t.Fatal("the fake codex agent was not started")
			}
			var writable, profiled int
			for _, line := range argv {
				if !strings.Contains(line, filepath.Base(cacheBase)) {
					t.Errorf("agent args %q do not carry the cache directories", line)
				}
				switch {
				case strings.Contains(line, "-s workspace-write"):
					if !strings.Contains(line, "sandbox_workspace_write.writable_roots=") || strings.Contains(line, "default_permissions") {
						t.Errorf("workspace-write args = %q", line)
					}
					writable++
				default:
					if strings.Contains(line, "-s read-only") || !strings.Contains(line, "sandbox_mode=") ||
						!strings.Contains(line, "default_permissions=") || !strings.Contains(line, "permissions.reifu_read_only.filesystem=") {
						t.Errorf("read-only args = %q", line)
					}
					profiled++
				}
			}
			switch entry {
			case "run":
				if writable != 1 || profiled != 2 {
					t.Fatalf("implement/review/final = %d writable, %d profiled: %q", writable, profiled, argv)
				}
			case "run --fix":
				if writable != 2 || profiled != 1 {
					t.Fatalf("implement/fix review/final = %d writable, %d profiled: %q", writable, profiled, argv)
				}
			case "lessons extract":
				if writable == 0 {
					t.Fatalf("argv = %q", argv)
				}
			}
		})
	}

	t.Run("resume without a Codex step does not probe", func(t *testing.T) {
		opts, progress := fixture(t, true)
		codexDir := fakeCodexOnPath(t)
		goDir, _ := fakeGoOnPath(t)
		opts.Config.Workflow.CacheDirs = cacheDirs
		opts.Implementer, opts.NoReview, opts.Phase = "codex", true, "01_alpha"
		e := execution{Options: opts}
		if err := e.prepare(); err != nil {
			t.Fatal(err)
		}
		base := gitOK(t, opts.Root, "rev-parse", "HEAD")
		phase := &e.run.Phases[0]
		phase.Status, phase.ResumeStep, phase.CommitBase = model.PhaseImplementing, implementCommitStep, &base
		put(t, opts.Root, phase.ImplementLog, "completed agent\n")
		put(t, opts.Root, "generated.txt", "generated\n")
		if err := e.save(); err != nil {
			t.Fatal(err)
		}
		if sha, err := CommitAll(context.Background(), opts.Root, "feat(phase): complete "+phase.Name); err != nil || sha == "" {
			t.Fatalf("commit: %q (%v)", sha, err)
		}
		opts.Resume, opts.Phase, opts.NoReview = true, "", false
		if res, err := Run(context.Background(), opts); err != nil || res.State.Phases[0].Status != model.PhaseCompleted {
			t.Fatalf("resume = %+v (%v)\n%s", res.State, err, progress)
		}
		if calls := fakeGoCalls(t, goDir); len(calls) != 0 {
			t.Fatalf("go calls = %q", calls)
		}
		if probes, argv := fakeCodexCalls(t, codexDir); len(probes) != 0 || len(argv) != 0 {
			t.Fatalf("probes = %q, agent calls = %q", probes, argv)
		}
	})
}

// T5 (spec 042): --dry-run never runs the cache commands and plans the
// unprobed Codex arguments (-s kept, no cache arguments).
func TestDryRunDoesNotProbeCacheDirs(t *testing.T) {
	cacheDirs := []string{"GOCACHE", "GOMODCACHE"}
	for _, entry := range []string{"run", "feature", "spec review", "lessons extract"} {
		t.Run(entry, func(t *testing.T) {
			var goDir string
			var plans [][]string
			ctx := context.Background()
			switch entry {
			case "run":
				opts, _ := fixture(t, true)
				fakeCodexOnPath(t)
				goDir, _ = fakeGoOnPath(t)
				opts.Config.Workflow.CacheDirs = cacheDirs
				opts.Implementer, opts.Reviewer, opts.DryRun, opts.FinalReview = "codex", "codex", true, true
				res, err := Run(ctx, opts)
				if err != nil || res.Plan == nil || res.Plan.Reviewer == nil {
					t.Fatalf("plan = %+v (%v)", res.Plan, err)
				}
				plans = [][]string{res.Plan.Agent.Argv, res.Plan.Reviewer.Argv}
			case "feature":
				opts := featureFixture(t, "")
				fakeCodexOnPath(t)
				goDir, _ = fakeGoOnPath(t)
				opts.Config.Workflow.CacheDirs = cacheDirs
				opts.Agent, opts.Reviewer, opts.DryRun = "codex", "codex", true
				res, err := RunFeature(ctx, opts)
				if err != nil || res.Plan == nil || res.Plan.Reviewer == nil {
					t.Fatalf("plan = %+v (%v)", res.Plan, err)
				}
				plans = [][]string{res.Plan.Agent.Argv, res.Plan.Reviewer.Argv}
			case "spec review":
				opts := specReviewFixture(t)
				fakeCodexOnPath(t)
				goDir, _ = fakeGoOnPath(t)
				opts.Config.Workflow.CacheDirs = cacheDirs
				opts.Agent, opts.Reviewer, opts.DryRun = "codex", "codex", true
				if res, err := RunSpecReview(ctx, opts); err != nil || res.Plan == nil {
					t.Fatalf("plan = %+v (%v)", res.Plan, err)
				}
			case "lessons extract":
				base, _ := fixture(t, true)
				fakeCodexOnPath(t)
				goDir, _ = fakeGoOnPath(t)
				base.Config.Workflow.CacheDirs = cacheDirs
				put(t, base.Root, ".reifu/runs/2026/01_review.md", "Historical finding\n")
				if _, err := ExtractLessons(ctx, LessonsExtractOptions{Root: base.Root, Config: base.Config,
					Agent: "codex", DryRun: true, Progress: io.Discard}); err != nil {
					t.Fatal(err)
				}
			}
			if calls := fakeGoCalls(t, goDir); len(calls) != 0 {
				t.Fatalf("go calls = %q", calls)
			}
			for _, argv := range plans {
				line := strings.Join(argv, " ")
				if !slices.Contains(argv, "-s") || strings.Contains(line, "writable_roots") || strings.Contains(line, "default_permissions") {
					t.Fatalf("plan argv = %q", argv)
				}
			}
		})
	}
}

const (
	cacheNoticeHeading = "## reifu からの注意（Codex の sandbox）"
	osCacheWarning     = "does not use cache dirs on this OS"
	promptLogEnd       = "\n===REIFU-PROMPT-END===\n"
)

// appendPromptLog appends one agent's standard input to path, outside the project.
func appendPromptLog(t *testing.T, path, text string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(text + promptLogEnd); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

// readPromptLog splits the recorded prompts into implementer, phase review and
// final review prompts.
func readPromptLog(t *testing.T, path string) (implement, review, final []string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		t.Fatal(err)
	}
	for _, prompt := range strings.Split(string(data), promptLogEnd) {
		switch {
		case strings.TrimSpace(prompt) == "":
		case strings.Contains(prompt, "Review the combined changes between Git commits "):
			final = append(final, prompt)
		case strings.Contains(prompt, "Implementation commit:"):
			review = append(review, prompt)
		default:
			implement = append(implement, prompt)
		}
	}
	return implement, review, final
}

// T6 (spec 042 §2.4): the run review prompts of the built-in codex reviewer
// carry the cache notice when it cannot write some caches, and the read-only
// warning on a non-Windows OS is written once per run that starts read-only Codex.
func TestCodexReviewerCacheNotice(t *testing.T) {
	both := []string{"GOCACHE", "GOMODCACHE"}
	for _, tc := range []struct {
		name      string
		cacheDirs []string
		empty     string // the cache the fake go reports unset
		windows   bool
		reviewer  string // "codex", "custom codex" or "claude"
		// Subtest names avoid "read-only": the fake codex picks its role from
		// its arguments, which carry the temporary directory names.
		fix   bool
		phase string // "" runs both phases
		// wantReview and wantFinal are the names in the notice; "" means no notice.
		wantReview, wantFinal string
		wantOSWarnings        int
		wantCacheWarning      string
	}{
		{name: "unusable cache", cacheDirs: []string{"GOCACHE", "GOTMPDIR"}, windows: true, reviewer: "codex", phase: "01_alpha",
			wantReview: "GOTMPDIR", wantFinal: "GOTMPDIR", wantCacheWarning: "warning: codex sandbox cannot use cache GOTMPDIR: directory does not exist"},
		{name: "non-Windows reviews", cacheDirs: both, reviewer: "codex",
			wantReview: "GOCACHE, GOMODCACHE", wantFinal: "GOCACHE, GOMODCACHE", wantOSWarnings: 1},
		{name: "non-Windows --fix", cacheDirs: both, reviewer: "codex", fix: true, phase: "01_alpha",
			wantFinal: "GOCACHE, GOMODCACHE", wantOSWarnings: 1},
		{name: "all usable on Windows", cacheDirs: both, windows: true, reviewer: "codex", phase: "01_alpha"},
		{name: "unset only", cacheDirs: []string{"GOTMPDIR"}, empty: "GOTMPDIR", reviewer: "codex", phase: "01_alpha"},
		{name: "no cache_dirs", reviewer: "codex", phase: "01_alpha"},
		{name: "custom codex", cacheDirs: both, reviewer: "custom codex", phase: "01_alpha"},
		{name: "claude reviewer", cacheDirs: both, reviewer: "claude", phase: "01_alpha"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opts, progress := fixture(t, true)
			fakeCodexOnPath(t)
			fakeGoOnPath(t)
			replace(t, &codexReadOnlyProfileOS, func() bool { return tc.windows })
			promptLog := filepath.Join(t.TempDir(), "prompts.log")
			t.Setenv("REIFU_HELPER_PROMPT_LOG", promptLog)
			t.Setenv("REIFU_FAKE_GO_EMPTY", tc.empty)
			t.Setenv("REIFU_FAKE_CODEX_DELEGATE", "1")
			t.Setenv("REIFU_HELPER_VERDICT", "REIFU_REVIEW: pass")
			opts.Config.Workflow.CacheDirs = tc.cacheDirs
			opts.Implementer, opts.Reviewer = "codex", "codex"
			opts.Phase, opts.FinalReview = tc.phase, true
			switch tc.reviewer {
			case "custom codex":
				// One custom argv serves both roles; the helper implementer also
				// writes the verdict line the review needs.
				opts.Config.Runner.Agents["codex"] = opts.Config.Runner.Agents["builder"]
				t.Setenv("REIFU_HELPER_IMPLEMENT_REPORT", "REIFU_REVIEW: pass")
				// The helper implementer writes files, which the final review rejects.
				opts.FinalReview = false
			case "claude":
				fakeClaudeOnPath(t)
				opts.Reviewer = "claude"
			}
			if tc.fix {
				// The --fix reviewer runs workspace-write, so the fake codex
				// starts it as the implement helper; give it a verdict.
				t.Setenv("REIFU_HELPER_IMPLEMENT_REPORT", "REIFU_REVIEW: pass")
				opts.ReviewFix, opts.ReviewFixSet = true, true
			}
			res, err := Run(context.Background(), opts)
			// The fake claude writes no verdict, so only that run stops at its review.
			if tc.reviewer != "claude" && (err != nil || res.State == nil ||
				(opts.FinalReview && res.State.FinalReviewVerdict != VerdictPass)) {
				t.Fatalf("run = %+v (%v)\n%s", res.State, err, progress)
			}
			implement, review, final := readPromptLog(t, promptLog)
			if len(implement) == 0 {
				t.Fatalf("no implementer prompt recorded\n%s", progress)
			}
			for _, prompt := range implement {
				if strings.Contains(prompt, cacheNoticeHeading) {
					t.Errorf("implementer prompt carries the notice:\n%s", prompt)
				}
			}
			check := func(kind string, prompts []string, want string) {
				t.Helper()
				if tc.reviewer == "claude" {
					return // The fake claude records no prompt.
				}
				if len(prompts) == 0 {
					t.Fatalf("no %s prompt recorded", kind)
				}
				for _, prompt := range prompts {
					has := strings.Contains(prompt, cacheNoticeHeading)
					if want == "" && has {
						t.Errorf("%s prompt carries the notice:\n%s", kind, prompt)
					}
					if want != "" && (!has || !strings.Contains(prompt, "キャッシュ（"+want+"）") ||
						!strings.HasSuffix(strings.TrimRight(prompt, "\n"), "実行できなかったコマンドと理由を報告に書いてください。")) {
						t.Errorf("%s prompt lacks the notice for %s at its end:\n%s", kind, want, prompt)
					}
				}
			}
			check("phase review", review, tc.wantReview)
			if opts.FinalReview {
				check("final review", final, tc.wantFinal)
			}
			if tc.phase == "" && len(review) != 2 {
				t.Errorf("phase reviews = %d, want 2", len(review))
			}
			if got := strings.Count(progress.String(), osCacheWarning); got != tc.wantOSWarnings {
				t.Errorf("%q warnings = %d, want %d\n%s", osCacheWarning, got, tc.wantOSWarnings, progress)
			}
			if tc.wantOSWarnings > 0 && !strings.Contains(progress.String(),
				"warning: codex read-only sandbox does not use cache dirs on this OS (unverified): GOCACHE, GOMODCACHE\n") {
				t.Errorf("unexpected warning text:\n%s", progress)
			}
			if tc.wantCacheWarning != "" && !strings.Contains(progress.String(), tc.wantCacheWarning) {
				t.Errorf("missing %q\n%s", tc.wantCacheWarning, progress)
			}
		})
	}
	// The fake claude records no prompt; its notice is decided by the agent alone.
	scope := codexScopeResult{WritableCaches: both, UnusableCaches: []string{"GOTMPDIR"}}
	for _, a := range []AgentCommand{{Name: "claude", Argv: []string{"claude", "-p"}}, {Name: "codex", IsCustom: true, Argv: []string{"codex", "-s", "read-only"}}} {
		if notice := scope.codexCacheNotice(a); notice != "" {
			t.Errorf("%+v notice = %q", a, notice)
		}
	}
}

// T7 (spec 043 §2.3): the phase file's test size line.
func TestPhaseTestSize(t *testing.T) {
	root := t.TempDir()
	for _, tc := range []struct {
		name, body string
		size       string
		err        string
	}{
		{"absent", "# Phase\n\nno size\n", "", ""},
		{"small", "* **テスト**: small\n", "small", ""},
		{"medium in english", "  * **Tests**: medium  \n", "medium", ""},
		{"full", "* **テスト**: full\n", "full", ""},
		{"first line wins", "* **テスト**: small\n* **テスト**: full\n", "small", ""},
		{"after the first heading", "# Phase\n## Tasks\n* **テスト**: small\n", "", ""},
		{"with the review line", "* **レビュー**: light（固定）\n* **テスト**: medium\n", "medium", ""},
		{"large", "* **テスト**: large\n", "", `phase.md: test size "large" is not run by reifu (use small, medium, or full; describe large tests as manual checks)`},
		{"locked suffix", "* **テスト**: small（固定）\n", "", `phase.md: invalid test size "small（固定）" (use small, medium, or full)`},
		{"capitalized", "* **Tests**: Small\n", "", `phase.md: invalid test size "Small" (use small, medium, or full)`},
		{"empty", "* **テスト**:\n", "", `phase.md: invalid test size "" (use small, medium, or full)`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			put(t, root, "phase.md", tc.body)
			size, err := phaseTestSize(root, "phase.md")
			if tc.err != "" {
				if err == nil || err.Error() != tc.err {
					t.Fatalf("err = %v, want %q", err, tc.err)
				}
				return
			}
			if err != nil || size != tc.size {
				t.Fatalf("got %q (%v), want %q", size, err, tc.size)
			}
			if tc.name == "with the review line" {
				if mode, locked, err := phaseReviewMode(root, "phase.md"); err != nil || mode != "light" || !locked {
					t.Fatalf("review mode = %q %v (%v)", mode, locked, err)
				}
			}
		})
	}
	// An invalid declaration stops a new run before any agent starts.
	opts, _, sizeLog := testSizeFixture(t, map[string]string{"01_alpha": "* **テスト**: large\n"})
	if _, err := Run(context.Background(), opts); err == nil || model.ExitCodeOf(err) != model.ExitGeneral || !strings.Contains(err.Error(), `test size "large"`) {
		t.Fatalf("run err = %v", err)
	}
	if lines := readSizeLog(t, sizeLog); len(lines) != 0 {
		t.Fatalf("agents ran: %q", lines)
	}
}

// T8 (spec 043 §2.4): only the last phase with nothing pending after it runs
// the full tests; a resumed run keeps the records.
func TestRunTestSizeFinalPhase(t *testing.T) {
	t.Parallel()
	phases := map[string]string{
		"01_alpha": "* **テスト**: small\n",
		"02_beta":  "* **Tests**: medium\n",
		"03_gamma": "* **テスト**: small\n",
	}
	type sized struct {
		name, size string
		final      bool
	}
	all := []sized{{"01_alpha", "small", false}, {"02_beta", "medium", false}, {"03_gamma", "small", true}}
	for _, tc := range []struct {
		name      string
		phase     string
		from      string
		force     bool
		completed []string // marked completed in the ledger
		want      []sized
	}{
		{"all pending", "", "", false, nil, all},
		{"middle phase with pending phases after it", "02_beta", "", false, nil, []sized{{"02_beta", "medium", false}}},
		{"middle phase with the later phase completed", "02_beta", "", false, []string{"03_gamma"}, []sized{{"02_beta", "medium", true}}},
		{"from the first phase with the last completed", "", "01_alpha", false, []string{"03_gamma"}, []sized{{"01_alpha", "small", false}, {"02_beta", "medium", true}}},
		{"force with everything completed", "", "", true, []string{"01_alpha", "02_beta", "03_gamma"}, all},
		{"force middle phase with a pending phase after it", "02_beta", "", true, []string{"02_beta"}, []sized{{"02_beta", "medium", false}}},
		{"force middle phase with the later phase completed", "02_beta", "", true, []string{"02_beta", "03_gamma"}, []sized{{"02_beta", "medium", true}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			opts, _, _ := testSizeFixture(t, phases)
			if len(tc.completed) > 0 {
				ledger := &model.PhaseLedger{Version: 1, Phases: map[string]model.PhaseLedgerEntry{}}
				for _, name := range tc.completed {
					setLedgerEntry(ledger, name, model.PhaseLedgerEntry{Status: model.LedgerCompleted, At: time.Now(), Source: model.LedgerSourceManual})
				}
				if err := writeLedger(opts.Root, ledger); err != nil {
					t.Fatal(err)
				}
			}
			opts.Phase, opts.From, opts.Force, opts.DryRun = tc.phase, tc.from, tc.force, true
			var plan *model.RunPlan
			opts.EventSink = func(ev model.RunEvent) {
				if ev.Type == model.EventRunPlan {
					plan = ev.Plan
				}
			}
			res, err := Run(context.Background(), opts)
			if err != nil || res.Plan == nil || plan == nil {
				t.Fatalf("dry run: %+v (%v)", res.Plan, err)
			}
			var got []sized
			for _, p := range res.Plan.State.Phases {
				got = append(got, sized{p.Name, p.TestSize, p.TestSizeFinal})
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("phases = %+v, want %+v", got, tc.want)
			}
			// The run_plan event carries the new keys in state.phases[].
			data, err := json.Marshal(plan.State.Phases)
			if err != nil {
				t.Fatal(err)
			}
			for _, w := range tc.want {
				requireContains(t, string(data), fmt.Sprintf(`"test_size":%q`, w.size))
			}
			if final := strings.Count(string(data), `"test_size_final":true`); final != 1 && tc.want[len(tc.want)-1].final {
				t.Fatalf("test_size_final count = %d: %s", final, data)
			}
		})
	}

	t.Run("resume keeps the records", func(t *testing.T) {
		t.Parallel()
		opts, _, _ := testSizeFixture(t, phases)
		setAgentsEnv(&opts.Config, "REIFU_RM_INCOMPLETE", "1")
		opts.Phase = "01_alpha"
		if _, err := Run(context.Background(), opts); err == nil {
			t.Fatal("the incomplete implementation did not stop the run")
		}
		saved, err := loadState(opts.Root, checkpoint)
		if err != nil {
			t.Fatal(err)
		}
		if p := saved.Phases[0]; p.TestSize != "small" || p.TestSizeFinal || p.EffectiveTestSize() != "small" {
			t.Fatalf("saved phase = %+v", p)
		}
		// Rewriting the phase file and dropping the later phases changes
		// nothing for the resumed run.
		put(t, opts.Root, phasesDir+"/01_alpha.md", "01_alpha\n* **テスト**: full\n")
		for _, name := range []string{"02_beta.md", "03_gamma.md"} {
			if err := os.Remove(filepath.Join(opts.Root, phasesDir, name)); err != nil {
				t.Fatal(err)
			}
		}
		opts.Phase, opts.Resume, opts.DryRun = "", true, true
		res, err := Run(context.Background(), opts)
		if err != nil {
			t.Fatalf("resume dry run: %v", err)
		}
		if p := res.Plan.State.Phases[0]; p.TestSize != "small" || p.TestSizeFinal {
			t.Fatalf("resumed phase = %+v", p)
		}
		// A run record without the keys (an older reifu) runs the full tests.
		path := filepath.Join(opts.Root, checkpoint)
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var raw map[string]any
		if err := json.Unmarshal(data, &raw); err != nil {
			t.Fatal(err)
		}
		for _, p := range raw["phases"].([]any) {
			delete(p.(map[string]any), "test_size")
			delete(p.(map[string]any), "test_size_final")
		}
		if data, err = json.Marshal(raw); err != nil {
			t.Fatal(err)
		}
		put(t, opts.Root, checkpoint, string(data))
		res, err = Run(context.Background(), opts)
		if err != nil {
			t.Fatalf("old record dry run: %v", err)
		}
		if p := res.Plan.State.Phases[0]; p.TestSize != "" || p.TestSizeFinal || p.EffectiveTestSize() != model.TestSizeFull {
			t.Fatalf("old record phase = %+v", p)
		}
	})
}

// T10 (spec 043 §2.6): the prompt section and the warnings.
func TestRunTestSizePromptAndWarnings(t *testing.T) {
	t.Parallel()
	sized := helperGate(t, "sized")
	sizedLine := model.CommandLine(sized)
	for _, tc := range []struct {
		name        string
		size        string // the declaration of 01_alpha; 02_beta stays pending after it
		testSizes   model.TestSizes
		gateSizes   model.TestSizes
		reviewFix   bool   // the first review fails until review_fix runs
		wantSection string // "-" means no section
		wantSteps   []string
		sizeWarning bool
		gateWarning bool
	}{
		{
			name: "small phase with a sized gate", size: "small",
			testSizes:   model.TestSizes{"small": {{"go", "test", "-short", "./..."}}, "medium": {{"go", "test", "./..."}}},
			gateSizes:   model.TestSizes{"small": {sized}},
			reviewFix:   true,
			wantSection: "このフェーズの大きさは `small` です。`reifu hook verify` は `workflow.verify_steps` と `workflow.test_sizes` の `small` のコマンドを回します。ゲートは `gate_steps` のあとに `" + sizedLine + "` を回します。",
			wantSteps:   []string{"implement", "gate_fix", "review", "review_fix", "review"},
		},
		{
			name: "medium phase with only small tests", size: "medium",
			testSizes:   model.TestSizes{"small": {{"go", "test", "-short", "./..."}}},
			wantSection: "このフェーズの大きさは `medium` です。`reifu hook verify` は `workflow.verify_steps` と `workflow.test_sizes` の `small` のコマンドを回します。",
			wantSteps:   []string{"implement", "review"},
			gateWarning: true,
		},
		{
			name: "only gate test sizes", size: "small",
			gateSizes:   model.TestSizes{"medium": {sized}},
			wantSection: "このフェーズの大きさは `small` です。`reifu hook verify` は `workflow.verify_steps` だけを回します。",
			wantSteps:   []string{"implement", "review"},
		},
		{
			name: "full phase", size: "full",
			testSizes:   model.TestSizes{"small": {{"go", "test", "-short", "./..."}}},
			wantSection: "-",
			wantSteps:   []string{"implement", "review"},
			gateWarning: true,
		},
		{
			name: "declared without test sizes", size: "small",
			wantSection: "-",
			wantSteps:   []string{"implement", "review"},
			sizeWarning: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			opts, diagnostics, sizeLog := testSizeFixture(t, map[string]string{
				"01_alpha": "* **テスト**: " + tc.size + "\n",
				"02_beta":  "* **テスト**: small\n",
			})
			opts.Phase = "01_alpha"
			opts.Config.Workflow.TestSizes = tc.testSizes
			opts.Config.Workflow.GateTestSizes = tc.gateSizes
			opts.Config.Workflow.GateRetries = intPtr(3)
			opts.Config.Workflow.GateTimeout = "30s"
			g := opts.Config.Gate()
			opts.GateApproved = func() (model.Gate, bool, error) { return g, true, nil }
			if tc.reviewFix {
				setAgentsEnv(&opts.Config, "REIFU_RM_VERDICT", "fail-until-fixed")
				opts.ReviewRetries, opts.ReviewRetriesSet = 1, true
			}
			if _, err := Run(context.Background(), opts); err != nil {
				t.Fatalf("run: %v\n%s", err, diagnostics)
			}
			var steps []string
			for _, line := range readSizeLog(t, sizeLog) {
				fields := strings.Split(line, "\t")
				if fields[0] == "gate" {
					continue
				}
				steps = append(steps, fields[0])
				if fields[3] != tc.wantSection {
					t.Errorf("%s section = %q, want %q", fields[0], fields[3], tc.wantSection)
				}
			}
			if !slices.Equal(steps, tc.wantSteps) {
				t.Fatalf("steps = %q, want %q", steps, tc.wantSteps)
			}
			if got := strings.Count(diagnostics.String(), testSizesWarning); got != btoi(tc.sizeWarning) {
				t.Errorf("test size warnings = %d: %s", got, diagnostics)
			}
			if got := strings.Count(diagnostics.String(), noGateWarning); got != btoi(tc.gateWarning) {
				t.Errorf("no gate warnings = %d: %s", got, diagnostics)
			}
		})
	}
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}
