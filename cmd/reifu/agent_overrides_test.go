package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/withnic/reifu/internal/model"
)

func TestTSElectronAddsCodexInstructionsAndOverrides(t *testing.T) {
	parent := t.TempDir()
	root := filepath.Join(parent, "project")
	s := cliTest{t: t, root: root, workDir: parent, homeDir: parent, presets: t.TempDir()}
	t.Setenv("CODEX_HOME", t.TempDir())
	s.run(0, "new", root, "--preset", "ts-electron", "--agents", "codex,claude")
	s.workDir = root

	contains(t, s.read("docs/agents/codex.md"), "npm run test:e2e")
	rules := s.read(".codex/rules/reifu.rules")
	if !strings.Contains(rules, `pattern = ["npm", "run", "dev"]`) || !strings.Contains(rules, `pattern = ["npm", "run", "test:e2e"]`) {
		t.Fatalf("codex rules miss the Electron denies:\n%s", rules)
	}
	if strings.Contains(s.read(".claude/settings.json"), "test:e2e") {
		t.Fatal("claude settings got the codex-only deny")
	}
	// Start runs Electron, so Codex is told not to and denied (019).
	contains(t, rules, `pattern = ["npm", "start"]`)
	contains(t, s.read("docs/agents/codex.md"), "`npm start`")
	if strings.Contains(s.read(".claude/settings.json"), "npm start") {
		t.Fatal("claude settings got the codex-only npm start deny")
	}
	contains(t, s.read("AGENTS.md"), "`npm start`")
	phase0 := s.read("prompts/phase0.md")
	for _, want := range []string{"`npm start` は `npm run build` のあと", "electron-builder の NSIS", "`release/`", "`build/icon.png`（256×256 以上の正方形の PNG）", "`BrowserWindow` の `icon`"} {
		contains(t, phase0, want)
	}

	out, _ := s.run(0, "status", "--json")
	var report model.StatusReport
	parseCLIJSON(t, out, &report)
	if !report.Targets[model.AgentCodex].Overrides || report.Targets[model.AgentClaude].Overrides ||
		report.AgentInstructions[model.AgentCodex] != "docs/agents/codex.md" || report.HasIssues {
		t.Fatalf("status = %s", out)
	}
	out, _ = s.run(0, "status")
	contains(t, out, "(agents.overrides)")

	// Claude instructions are written by sync and their drift is reported.
	s.write("docs/agents/claude.md", "Claude only.\n")
	s.run(0, "sync")
	contains(t, s.read(".claude/rules/reifu-agent.md"), "Claude only.")
	s.write(".claude/rules/reifu-agent.md", "edited\n")
	s.run(model.ExitDrift, "status", "--quiet")
	s.run(model.ExitDrift, "sync")
	s.run(0, "sync", "--force")

	// An existing docs/agents file is kept by init, even with --force.
	s.write("docs/agents/codex.md", "my codex notes\n")
	s.run(0, "init", root, "--preset", "ts-electron", "--agents", "codex,claude", "--force")
	if got := s.read("docs/agents/codex.md"); got != "my codex notes\n" {
		t.Fatalf("docs/agents/codex.md = %q", got)
	}
}

func TestSandboxNetworkWarnsAboutAgentOverride(t *testing.T) {
	s := newMinimalPresetProject(t)
	master := s.read(".reifu.jsonc")
	master = strings.Replace(master, `"agents": {`, `"agents": {
    "overrides": {"codex": {"sandbox": {"network_access": false}}},`, 1)
	s.write(".reifu.jsonc", master)
	s.run(0, "sync")
	_, stderr := s.run(0, "sandbox", "network", "on", s.root)
	contains(t, stderr, "agents.overrides sets sandbox.network_access for codex")
	if config := s.read(".codex/config.toml"); !strings.Contains(config, "network_access = false") {
		t.Fatalf("codex override lost after network on:\n%s", config)
	}
}
