package runner

import (
	"bytes"
	"context"
	"errors"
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
	p := newClaudeOutputParser(implementStep, "claude", &out)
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
		if got.Err == nil || !strings.Contains(got.Err.Error(), `"Write"`) || !strings.Contains(got.Err.Error(), "allow_commands") {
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

func TestClaudeStreamRun(t *testing.T) {
	exe, err := filepath.Abs(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		scenario string
		fails    bool
	}{{"success", false}, {"denied", true}} {
		t.Run(tc.scenario, func(t *testing.T) {
			opts, progress := fixture(t, true)
			t.Setenv("REIFU_HELPER_MODE", "claude-stream")
			t.Setenv("REIFU_CLAUDE_SCENARIO", tc.scenario)
			opts.Phase, opts.Implementer, opts.Reviewer = "01_alpha", "claude", "claude"
			opts.Config.Runner.Agents["claude"] = []string{exe, "-test.run=^TestHelperAgentProcess$", "--", "implement", "--output-format", "stream-json"}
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
