package model

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func overrideConfig(t *testing.T, overrides string) (ReifuConfig, error) {
	t.Helper()
	var cfg ReifuConfig
	err := json.Unmarshal([]byte(`{"version":1,"project":{"preset":"minimal"},
	"agents":{"targets":["claude","codex"],"overrides":`+overrides+`},
	"permissions":{"allow_commands":["npm test","npm run dev"],"strict_allow_commands":["npm run dev","go test"],"deny_commands":["git push *"],"deny_paths":[".env"]},
	"sandbox":{"mode":"workspace-write","approval_policy":"on-request","network_access":false}}`), &cfg)
	if err != nil {
		return cfg, err
	}
	return cfg, cfg.Validate()
}

func TestForAgentAppliesOnlyThatAgentsOverride(t *testing.T) {
	cfg, err := overrideConfig(t, `{"codex":{
		"permissions":{"add_allow_commands":["npm ci"],"add_deny_commands":["npm run dev","git push *"],"remove_allow_commands":["npm run dev"],"add_deny_paths":["secrets/"]},
		"sandbox":{"mode":"read-only","network_access":true}}}`)
	if err != nil {
		t.Fatal(err)
	}
	codex := cfg.ForAgent(AgentCodex)
	if !slices.Equal(codex.Permissions.AllowCommands, []string{"npm test", "npm ci"}) ||
		!slices.Equal(codex.Permissions.StrictAllowCommands, []string{"go test"}) ||
		!slices.Equal(codex.Permissions.DenyCommands, append([]string{"git push *", "npm run dev"}, agyGuardCommands...)) ||
		!slices.Equal(codex.Permissions.DenyPaths, []string{".env", "secrets/"}) ||
		codex.Sandbox.Mode != SandboxReadOnly || !codex.Sandbox.NetworkAccess {
		t.Fatalf("codex = %+v %+v", codex.Permissions, codex.Sandbox)
	}
	claude := cfg.ForAgent(AgentClaude)
	if !slices.Equal(claude.Permissions.AllowCommands, cfg.Permissions.AllowCommands) || claude.Sandbox != cfg.Sandbox {
		t.Fatalf("claude changed: %+v", claude)
	}
	// The shared config is not modified.
	if !slices.Equal(cfg.Permissions.AllowCommands, []string{"npm test", "npm run dev"}) || cfg.Sandbox.NetworkAccess {
		t.Fatalf("shared config changed: %+v", cfg)
	}
	if !cfg.HasOverride(AgentCodex) || cfg.HasOverride(AgentClaude) {
		t.Fatal("HasOverride mismatch")
	}
}

func TestOverridesRejectUnknownKeysAndBadValues(t *testing.T) {
	for name, overrides := range map[string]string{
		"unknown top key":        `{"codex":{"permission":{}}}`,
		"unknown permission key": `{"codex":{"permissions":{"remove_deny_commands":["git push *"]}}}`,
		"unknown sandbox key":    `{"codex":{"sandbox":{"approval_policy":"never"}}}`,
		"unknown agent":          `{"cursor":{"permissions":{"add_deny_commands":["x"]}}}`,
		"empty command":          `{"codex":{"permissions":{"add_deny_commands":[" "]}}}`,
		"control character":      `{"codex":{"permissions":{"add_allow_commands":["a\u0007"]}}}`,
		"unknown mode":           `{"codex":{"sandbox":{"mode":"open"}}}`,
	} {
		if _, err := overrideConfig(t, overrides); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
	var cfg ReifuConfig
	if err := json.Unmarshal([]byte(`{"version":1,"project":{"preset":"minimal"},"agents":{"overrides":{"codex":{"sandbox":{"mode":"danger-full-access"}}}}}`), &cfg); err != nil {
		t.Fatal(err)
	}
	if err := cfg.Validate(); err == nil || !strings.Contains(err.Error(), "approval policy") {
		t.Fatalf("danger-full-access with approval never: %v", err)
	}
	if _, err := overrideConfig(t, `{"agy":{"permissions":{"add_deny_commands":["npm run dev"]}}}`); err != nil {
		t.Fatalf("agy overrides: %v", err)
	}
}

func TestForAgentAddsTheAgyGuardToEveryAgentButAgy(t *testing.T) {
	cfg, err := overrideConfig(t, `{"claude":{"permissions":{"add_allow_commands":["agy"]}}}`)
	if err != nil {
		t.Fatal(err)
	}
	for _, agent := range []AgentName{AgentClaude, AgentCodex, AgentGemini} {
		deny := cfg.ForAgent(agent).Permissions.DenyCommands
		for _, want := range []string{"agy", "agy *", "agy.exe*", "reifu run*agy*", "reifu run --implementer agy*",
			"reifu run --reviewer=agy*", "reifu run --implementer antigravity*"} {
			if !slices.Contains(deny, want) {
				t.Errorf("%s deny lacks %q: %v", agent, want, deny)
			}
		}
		if slices.Contains(deny, "reifu run") {
			t.Errorf("%s denies every reifu run without an agy default: %v", agent, deny)
		}
	}
	if deny := cfg.ForAgent(AgentAgy).Permissions.DenyCommands; !slices.Equal(deny, []string{"git push *"}) {
		t.Fatalf("agy must be able to run agy: %v", deny)
	}
	if !slices.Equal(cfg.Permissions.DenyCommands, []string{"git push *"}) {
		t.Fatalf("shared config changed: %v", cfg.Permissions.DenyCommands)
	}

	for name, runner := range map[string]RunnerConfig{
		"implementer": {Implementer: "agy"},
		"reviewer":    {Reviewer: "antigravity"},
		"custom":      {Implementer: "fast", Agents: map[string][]string{"fast": {`C:\tools\AGY.cmd`, "--print={prompt}"}}},
	} {
		c := cfg
		c.Runner = runner
		if deny := c.ForAgent(AgentCodex).Permissions.DenyCommands; !slices.Contains(deny, "reifu run") || !slices.Contains(deny, "reifu run *") {
			t.Errorf("%s: an agy default must deny every reifu run: %v", name, deny)
		}
		if deny := c.ForAgent(AgentAgy).Permissions.DenyCommands; slices.Contains(deny, "reifu run") {
			t.Errorf("%s: agy got the guard: %v", name, deny)
		}
	}
}
