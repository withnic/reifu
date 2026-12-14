package runner

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/withnic/reifu/internal/model"
)

// The lines follow what Claude Code 2.1.332 printed with
// `claude -p --output-format stream-json --verbose` on 2026-11-30.
const (
	claudeInit       = `{"type":"system","subtype":"init","cwd":".","session_id":"s1","tools":["Bash","Edit","Write"]}`
	claudeBashUse    = `{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"go test ./...","description":"Run tests"}}]}}`
	claudeBashResult = `{"type":"user","message":{"role":"user","content":[{"type":"tool_result","content":"ok  \tpkg\t0.1s","is_error":false,"tool_use_id":"t1"}]}}`
	claudeWriteUse   = `{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","id":"t2","name":"Write","input":{"file_path":"src/a.ts","content":"x"}}]}}`
	claudeWriteDeny  = `{"type":"system","subtype":"permission_denied","tool_name":"Write","tool_use_id":"t2","decision_reason_type":"other","message":"Claude requested permissions to write to src/a.ts, but you haven't granted it yet."}`
	claudeWriteError = `{"type":"user","message":{"role":"user","content":[{"type":"tool_result","content":"Claude requested permissions to write to src/a.ts, but you haven't granted it yet.","is_error":true,"tool_use_id":"t2"}]}}`
	claudePushUse    = `{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","id":"t3","name":"Bash","input":{"command":"git push"}}]}}`
	claudePushDeny   = `{"type":"system","subtype":"permission_denied","tool_name":"Bash","tool_use_id":"t3","decision_reason_type":"subcommandResults","message":"Permission to use Bash with command git push has been denied."}`
	claudeText       = `{"type":"assistant","message":{"role":"assistant","content":[{"type":"thinking","thinking":""},{"type":"text","text":"Done.\nREIFU_REVIEW: pass"}]}}`
	claudeResultOK   = `{"type":"result","subtype":"success","is_error":false,"result":"Done.\nREIFU_REVIEW: pass","permission_denials":[]}`
)

func parseClaude(lines ...string) (string, agyOutputOutcome) {
	var out bytes.Buffer
	p := newClaudeOutputParser(implementStep, AgentCommand{Name: "claude"}, &out)
	data := strings.Join(lines, "\r\n")
	// Feed in small pieces to cover lines split across writes.
	for len(data) > 0 {
		n := min(7, len(data))
		_, _ = p.Write([]byte(data[:n]))
		data = data[n:]
	}
	return out.String(), p.finish()
}

func TestClaudeOutputParser(t *testing.T) {
	t.Run("success shows text and commands", func(t *testing.T) {
		out, got := parseClaude(claudeInit, claudeBashUse, claudeBashResult, claudeText, claudeResultOK)
		if got.Err != nil || len(got.DeniedCommands) != 0 || !got.HasStructuredResponse {
			t.Fatalf("outcome: %+v", got)
		}
		if out != "[tool] Bash: go test ./... (ok)\nDone.\nREIFU_REVIEW: pass\n" {
			t.Fatalf("output %q", out)
		}
		if len(got.Commands) != 1 || got.Commands[0].Command != "go test ./..." || got.Commands[0].Status != model.CommandAllowed {
			t.Fatalf("commands: %+v", got.Commands)
		}
	})
	t.Run("an edit that needed approval fails the step", func(t *testing.T) {
		out, got := parseClaude(claudeWriteUse, claudeWriteDeny, claudeWriteError, claudeText,
			`{"type":"result","subtype":"success","is_error":false,"result":"x","permission_denials":[{"tool_name":"Write","tool_use_id":"t2","tool_input":{"file_path":"src/a.ts"}}]}`)
		if got.Err == nil || !strings.Contains(got.Err.Error(), `"Write"`) || !strings.Contains(got.Err.Error(), "許可されません") || strings.Contains(got.Err.Error(), "allow_commands") {
			t.Fatalf("err = %v", got.Err)
		}
		if !strings.Contains(out, "[tool] Write: src/a.ts (denied: headless_auto_deny)\n") || len(got.Commands) != 1 {
			t.Fatalf("output %q commands %+v", out, got.Commands)
		}
		if !slices.Equal(got.DeniedCommands, []string{"Write"}) || got.Commands[0].DeniedBy != "headless_auto_deny" {
			t.Fatalf("outcome: %+v", got)
		}
	})
	t.Run("a deny rule is recorded but does not fail", func(t *testing.T) {
		out, got := parseClaude(claudePushUse, claudePushDeny, claudeText, claudeResultOK)
		if got.Err != nil || !slices.Equal(got.DeniedCommands, []string{"git push"}) || len(got.AllowCommandSuggests) != 0 {
			t.Fatalf("outcome: %+v", got)
		}
		if !strings.Contains(out, "[tool] Bash: git push (denied: deny_rule)") {
			t.Fatalf("output %q", out)
		}
	})
	t.Run("a denial only in the result counts", func(t *testing.T) {
		_, got := parseClaude(claudeText, `{"type":"result","subtype":"success","is_error":false,"result":"x","permission_denials":[{"tool_name":"Bash","tool_use_id":"t9","tool_input":{"command":"npm test"}}]}`)
		if got.Err == nil || !slices.Equal(got.DeniedCommands, []string{"npm test"}) {
			t.Fatalf("outcome: %+v", got)
		}
	})
	t.Run("error results and missing results fail", func(t *testing.T) {
		if _, got := parseClaude(claudeText, `{"type":"result","subtype":"error_max_turns","is_error":true,"result":""}`); got.Err == nil || !strings.Contains(got.Err.Error(), "error_max_turns") {
			t.Fatalf("error result: %v", got.Err)
		}
		if _, got := parseClaude(claudeText); got.Err == nil || !strings.Contains(got.Err.Error(), "without a result") {
			t.Fatalf("missing result: %v", got.Err)
		}
	})
	t.Run("result text is shown when nothing streamed and the last result wins", func(t *testing.T) {
		out, got := parseClaude(`{"type":"result","subtype":"error_during_execution","is_error":true,"result":"first"}`,
			"not json", `{"type":"result","subtype":"success","is_error":false,"result":"second"}`)
		if got.Err != nil || out != "first\nnot json\n" {
			t.Fatalf("output %q err %v", out, got.Err)
		}
	})
}

func TestDenialAdviceSplitsToolsAndCommands(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ step, tool, want string }{
		{implementStep, "Monitor", "runner.tools.claude.implement"},
		{reviewStep, "Monitor", "runner.tools.claude.review"},
		{reviewFixStep, "Monitor", "runner.tools.claude.implement"},
		{implementStep, "Read", "この操作"},
		{implementStep, "Edit", "この操作"},
		{implementStep, "Write", "この操作"},
		{implementStep, "NotebookEdit", "この操作"},
		{implementStep, "mcp__x__y", ".claude/settings.json の permissions.allow"},
		{implementStep, "Bash", "permissions.allow_commands"},
	} {
		p := newClaudeOutputParser(tc.step, AgentCommand{Name: "claude"}, &bytes.Buffer{})
		fmt.Fprintf(p, `{"type":"assistant","message":{"content":[{"type":"tool_use","name":%q,"id":"t1","input":{}}]}}`+"\n", tc.tool)
		fmt.Fprintln(p, `{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t1","is_error":true,"content":"permission required"}]}}`)
		fmt.Fprintf(p, `{"type":"result","subtype":"success","result":"done","permission_denials":[{"tool_name":%q,"tool_use_id":"t1","tool_input":{"command":"npm test"}}]}`, tc.tool)
		outcome := p.finish()
		if len(outcome.Commands) != 1 || outcome.Commands[0].Status != model.CommandDenied {
			t.Fatalf("%s/%s: records=%+v", tc.step, tc.tool, outcome.Commands)
		}
		err := outcome.Err
		if err == nil {
			t.Fatalf("%s: no denial", tc.tool)
		}
		msg := err.Error()
		if !strings.Contains(msg, tc.want) || strings.Contains(msg, "allow_commands") != (tc.tool == "Bash") || strings.Contains(msg, "runner.tools") != (tc.tool == "Monitor") {
			t.Errorf("%s/%s: %s", tc.step, tc.tool, msg)
		}
	}

	opts, _ := fixture(t, true)
	opts.Phase, opts.Implementer, opts.NoReview = "01_alpha", "claude", true
	opts.Config.Runner.Agents["claude"] = withArgEnv(append(slices.Clone(opts.Config.Runner.Agents["builder"]), "--output-format", "stream-json"), "REIFU_HELPER_MODE", "claude-stream", "REIFU_CLAUDE_SCENARIO", "mixed-denials")
	var last model.RunEvent
	opts.EventSink = func(ev model.RunEvent) { last = ev }
	res, err := Run(context.Background(), opts)
	want := []string{"Monitor", "npm test", "Read", "mcp__x__y"}
	if err == nil || res.State == nil || !slices.Equal(res.State.Phases[0].DeniedCommands, want) || !slices.Equal(last.DeniedCommands, want) {
		t.Fatalf("state=%+v event=%+v err=%v", res.State, last, err)
	}
	requireContains(t, err.Error(), "Monitor", "runner.agents.claude", "起動引数")
	if strings.Contains(err.Error(), "runner.tools") {
		t.Fatalf("custom agent error: %s", err)
	}
	summary, err := readText(opts.Root, res.State.RunDir+"/summary.md")
	if err != nil {
		t.Fatal(err)
	}
	commands, tools, ok := strings.Cut(string(summary), "## Denied tools")
	if !ok || strings.Contains(commands, "Monitor") || strings.Contains(tools, "allow_commands") || strings.Contains(tools, "npm test") {
		t.Fatalf("summary: %s", summary)
	}
	requireContains(t, commands, "## Denied commands", "permissions.allow_commands", "npm test")
	requireContains(t, tools, "Monitor", "runner.agents.claude", "起動引数", "Read", "この操作", "MCP のツール", "mcp__x__y")
	if strings.Contains(tools, "runner.tools") {
		t.Fatalf("custom agent summary: %s", tools)
	}
	saved, err := LoadRun(opts.Root, res.State.RunID)
	if err != nil {
		t.Fatal(err)
	}
	replayed, err := DenialSummary(opts.Root, saved)
	if err != nil || !strings.Contains(string(summary), replayed) || !strings.Contains(replayed, "runner.agents.claude") {
		t.Fatalf("saved denial summary = %q, err = %v", replayed, err)
	}

	// Replay built-in Claude history for each role using the same denied labels.
	phase := &saved.Phases[0]
	e := execution{Options: opts, run: saved}
	for _, tc := range []struct{ step, key string }{
		{implementStep, "runner.tools.claude.implement"},
		{reviewStep, "runner.tools.claude.review"},
	} {
		if err := os.Remove(filepath.Join(opts.Root, phase.CommandsLog)); err != nil {
			t.Fatal(err)
		}
		rec := model.CommandRecord{Agent: "claude", Step: tc.step, Status: model.CommandDenied, Tool: "Monitor", DeniedBy: "headless_auto_deny"}
		if err := e.recordPhaseCommands(phase, tc.step, []model.CommandRecord{rec}); err != nil {
			t.Fatal(err)
		}
		advice, err := DenialSummary(opts.Root, saved)
		if err != nil || strings.Contains(advice, "allow_commands") || strings.Contains(advice, "runner.agents") {
			t.Fatalf("built-in %s summary = %q, err = %v", tc.step, advice, err)
		}
		requireContains(t, advice, "## Denied tools", "Monitor", tc.key)
	}
}

func TestClaudeStreamRun(t *testing.T) {
	skipMedium(t)
	t.Parallel()
	exe, err := filepath.Abs(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		scenario string
		fails    bool
	}{{"success", false}, {"denied", true}} {
		t.Run(tc.scenario, func(t *testing.T) {
			t.Parallel()
			opts, progress := fixture(t, true)
			opts.Phase, opts.Implementer, opts.Reviewer = "01_alpha", "claude", "claude"
			opts.Config.Runner.Agents["claude"] = []string{exe, "-test.run=^TestHelperAgentProcess$", "--",
				"--env", "REIFU_HELPER_AGENT=1",
				"--env", "REIFU_HELPER_MODE=claude-stream",
				"--env", "REIFU_CLAUDE_SCENARIO=" + tc.scenario,
				"implement", "--output-format", "stream-json"}
			var events []model.RunEvent
			opts.EventSink = func(ev model.RunEvent) { events = append(events, ev) }
			res, err := Run(context.Background(), opts)
			if !tc.fails {
				if err != nil {
					t.Fatalf("run: %v\n%s", err, progress)
				}
				p := res.State.Phases[0]
				if p.Status != model.PhaseCompleted || p.CommandsLog == "" || p.ReviewVerdict != VerdictPass {
					t.Fatalf("phase: %+v", p)
				}
				var logged strings.Builder
				for _, ev := range events {
					if ev.Type == model.EventLog {
						logged.WriteString(ev.Text)
					}
				}
				if !strings.Contains(logged.String(), "[tool] Bash: go test ./... (ok)") {
					t.Fatalf("logs: %q", logged.String())
				}
				return
			}
			var exit *model.ExitError
			if !errors.As(err, &exit) || res.State == nil {
				t.Fatalf("run: %v", err)
			}
			p := res.State.Phases[0]
			if p.Status != model.PhaseFailed || p.ResumeStep != implementStep || !slices.Equal(p.DeniedCommands, []string{"Write"}) ||
				!strings.Contains(p.Error, "claude was denied permission") {
				t.Fatalf("phase: %+v", p)
			}
			i := slices.IndexFunc(events, func(ev model.RunEvent) bool { return ev.Type == model.EventPhaseFailed })
			if i < 0 || !slices.Equal(events[i].DeniedCommands, []string{"Write"}) {
				t.Fatalf("events: %+v", events)
			}
		})
	}
}

// TestClaudeOutputParserUsage checks T2 of spec 049: result.usage is extracted
// when present and omitted when absent.
func TestClaudeOutputParserUsage(t *testing.T) {
	t.Parallel()

	t.Run("with_usage", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		p := newClaudeOutputParser(implementStep, AgentCommand{Name: "claude"}, &out)
		_, _ = p.Write([]byte(`{"type":"result","subtype":"success","is_error":false,"result":"done","usage":{"input_tokens":120,"output_tokens":45,"cache_read_input_tokens":900,"cache_creation_input_tokens":30}}` + "\n"))
		outcome := p.finish()
		if outcome.Err != nil {
			t.Fatalf("unexpected err: %v", outcome.Err)
		}
		if outcome.Usage == nil || outcome.Usage.InputTokens != 120 || outcome.Usage.OutputTokens != 45 ||
			outcome.Usage.CacheReadInputTokens != 900 || outcome.Usage.CacheCreationInputTokens != 30 {
			t.Fatalf("usage = %+v", outcome.Usage)
		}
	})

	t.Run("without_usage", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		p := newClaudeOutputParser(implementStep, AgentCommand{Name: "claude"}, &out)
		_, _ = p.Write([]byte(`{"type":"result","subtype":"success","is_error":false,"result":"done"}` + "\n"))
		outcome := p.finish()
		if outcome.Err != nil || outcome.Usage != nil {
			t.Fatalf("outcome = %+v", outcome)
		}
	})
}
