package model

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
)

func strs(v ...string) *[]string { return &v }

// T0 (spec 041 §2.0).
func TestRunnerToolsDefaultsAndValidate(t *testing.T) {
	t.Run("defaults", func(t *testing.T) {
		for _, cfg := range []RunnerConfig{{}, {Tools: &RunnerTools{}}, {Tools: &RunnerTools{Claude: &ClaudeTools{}}}} {
			for _, role := range []ClaudeToolRole{ClaudeToolsImplement, ClaudeToolsReview} {
				if got := cfg.EffectiveClaudeTools(role); !slices.Equal(got, defaultClaudeTools) {
					t.Errorf("%+v %s = %q, want default", cfg.Tools, role, got)
				}
			}
			if got := cfg.EffectiveCodexDisable(); !slices.Equal(got, defaultCodexDisable) || !slices.Contains(got, "computer_use") {
				t.Errorf("codex_disable default = %q", got)
			}
			if cfg.EffectiveGlobalMCP() || cfg.EffectiveProjectMCP() {
				t.Errorf("MCP must default to false: %+v", cfg.Tools)
			}
		}
		// implement and review fall back independently.
		cfg := RunnerConfig{Tools: &RunnerTools{Claude: &ClaudeTools{Review: strs("Read", "Grep")}}}
		if got := cfg.EffectiveClaudeTools(ClaudeToolsImplement); !slices.Equal(got, defaultClaudeTools) {
			t.Errorf("implement = %q, want default", got)
		}
		if got := cfg.EffectiveClaudeTools(ClaudeToolsReview); !slices.Equal(got, []string{"Read", "Grep"}) {
			t.Errorf("review = %q", got)
		}
		cfg = RunnerConfig{Tools: &RunnerTools{Claude: &ClaudeTools{Implement: strs("Bash", "Monitor")}}}
		if got := cfg.EffectiveClaudeTools(ClaudeToolsReview); !slices.Equal(got, defaultClaudeTools) {
			t.Errorf("review = %q, want default", got)
		}
		if got := cfg.EffectiveClaudeTools(ClaudeToolsImplement); !slices.Equal(got, []string{"Bash", "Monitor"}) {
			t.Errorf("implement = %q", got)
		}
		// The returned list is a copy.
		got := cfg.EffectiveClaudeTools(ClaudeToolsImplement)
		got[0] = "X"
		if (*cfg.Tools.Claude.Implement)[0] != "Bash" {
			t.Error("EffectiveClaudeTools must not alias the configuration")
		}
		yes := true
		cfg = RunnerConfig{Tools: &RunnerTools{CodexDisable: strs(), GlobalMCP: &yes, ProjectMCP: &yes}}
		if got := cfg.EffectiveCodexDisable(); got == nil || len(got) != 0 {
			t.Errorf("empty codex_disable = %#v, want empty", got)
		}
		if !cfg.EffectiveGlobalMCP() || !cfg.EffectiveProjectMCP() {
			t.Error("explicit true MCP settings were ignored")
		}
	})

	t.Run("validate", func(t *testing.T) {
		for _, tc := range []struct {
			name  string
			tools *RunnerTools
			field string
		}{
			{"nil", nil, ""},
			{"empty object", &RunnerTools{}, ""},
			{"custom lists", &RunnerTools{Claude: &ClaudeTools{Implement: strs("Bash", "Monitor"), Review: strs("Read")}, CodexDisable: strs("apps", "sleep_tool")}, ""},
			{"empty codex_disable", &RunnerTools{CodexDisable: strs()}, ""},
			{"empty implement", &RunnerTools{Claude: &ClaudeTools{Implement: strs()}}, "runner.tools.claude.implement"},
			{"empty review", &RunnerTools{Claude: &ClaudeTools{Review: strs()}}, "runner.tools.claude.review"},
			{"permission form", &RunnerTools{Claude: &ClaudeTools{Review: strs("Read", "Grep", "Bash(git *)")}}, "runner.tools.claude.review[2]"},
			{"lower case", &RunnerTools{Claude: &ClaudeTools{Implement: strs("bash")}}, "runner.tools.claude.implement[0]"},
			{"comma", &RunnerTools{Claude: &ClaudeTools{Implement: strs("Read,Write")}}, "runner.tools.claude.implement[0]"},
			{"space", &RunnerTools{Claude: &ClaudeTools{Implement: strs("Read", "Web Search")}}, "runner.tools.claude.implement[1]"},
			{"control", &RunnerTools{Claude: &ClaudeTools{Implement: strs("Read\n")}}, "runner.tools.claude.implement[0]"},
			{"duplicate tool", &RunnerTools{Claude: &ClaudeTools{Implement: strs("Read", "Grep", "Read")}}, "runner.tools.claude.implement[2]"},
			{"bad feature", &RunnerTools{CodexDisable: strs("apps", "Computer-Use")}, "runner.tools.codex_disable[1]"},
			{"feature digit start", &RunnerTools{CodexDisable: strs("1apps")}, "runner.tools.codex_disable[0]"},
			{"duplicate feature", &RunnerTools{CodexDisable: strs("apps", "apps")}, "runner.tools.codex_disable[1]"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				err := RunnerConfig{Tools: tc.tools}.Validate()
				if tc.field == "" {
					if err != nil {
						t.Fatalf("unexpected error: %v", err)
					}
					return
				}
				var exit *ExitError
				if !errors.As(err, &exit) || exit.Field != tc.field {
					t.Fatalf("error = %v, want field %s", err, tc.field)
				}
			})
		}
		// The whole configuration validation path reaches runner.tools.
		cfg := ReifuConfig{Version: CurrentSchemaVersion, Runner: RunnerConfig{Tools: &RunnerTools{Claude: &ClaudeTools{Review: strs()}}}}
		if err := cfg.Validate(); err == nil || !strings.Contains(err.Error(), "runner.tools.claude.review") {
			t.Fatalf("ReifuConfig.Validate = %v", err)
		}
	})

	t.Run("json round trip", func(t *testing.T) {
		for _, tc := range []struct{ in, want string }{
			{`{"runner":{"agent":"claude"}}`, `"runner":{"agent":"claude"}`},
			{`{"runner":{"tools":{}}}`, `"runner":{"tools":{}}`},
			{`{"runner":{"tools":{"claude":{"review":["Read"]}}}}`, `"runner":{"tools":{"claude":{"review":["Read"]}}}`},
			{`{"runner":{"tools":{"codex_disable":[],"project_mcp":false}}}`, `"runner":{"tools":{"codex_disable":[],"project_mcp":false}}`},
			{`{"runner":{"tools":{"global_mcp":true}}}`, `"runner":{"tools":{"global_mcp":true}}`},
		} {
			var cfg ReifuConfig
			if err := json.Unmarshal([]byte(tc.in), &cfg); err != nil {
				t.Fatal(err)
			}
			out, err := json.Marshal(cfg)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(out), tc.want) {
				t.Errorf("%s marshaled to %s, want %s", tc.in, out, tc.want)
			}
			if !strings.Contains(tc.in, "tools") && strings.Contains(string(out), "tools") {
				t.Errorf("omitted runner.tools was written: %s", out)
			}
		}
		if out, _ := json.Marshal(ReifuConfig{}); strings.Contains(string(out), "runner") {
			t.Errorf("empty config wrote runner: %s", out)
		}
		var cfg ReifuConfig
		if err := json.Unmarshal([]byte(`{"runner":{"tools":{"global_mcp":"yes"}}}`), &cfg); err == nil {
			t.Error("non-boolean global_mcp must not decode")
		}
	})
}
