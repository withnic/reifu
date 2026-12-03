package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNewAndInitGenerateEscalationStagePrompts(t *testing.T) {
	stages := map[string][]string{
		"docs/prompts/stage1_local.md": {
			"{{TASK_SPEC}}",
			"{{TARGET_FILES}}",
			"FAIL_REASON: <試した方針> | <失敗の直接原因>",
		},
		"docs/prompts/stage2_expand.md": {
			"{{TASK_SPEC}}",
			"{{TARGET_FILES}}",
			"{{NG_HISTORY}}",
			"{{ERROR_LOG}}",
			"FAIL_REASON: <今回変えた構造修正方針> | <失敗の直接原因>",
		},
		"docs/prompts/stage3_pivot.md": {
			"{{TASK_SPEC}}",
			"{{TARGET_FILES}}",
			"{{NG_HISTORY}}",
			"{{ERROR_LOG}}",
			"BLOCKED_REPORT.md",
			"FAIL_REASON: <Level 3 で試した代替設計> | <失敗の直接原因>",
		},
	}

	verify := func(t *testing.T, root string) {
		t.Helper()
		agentsBytes, err := os.ReadFile(filepath.Join(root, "CORE.md"))
		if err != nil {
			t.Fatalf("read CORE.md: %v", err)
		}
		agents := string(agentsBytes)
		for _, want := range []string{
			"起点探索（Start-From-Target）",
			"FAIL_REASON: <試した方針> | <失敗の直接原因>",
		} {
			if !strings.Contains(agents, want) {
				t.Errorf("CORE.md missing %q", want)
			}
		}
		if _, err := os.Stat(filepath.Join(root, ".agents", "agents", "neon-specialist.md")); !os.IsNotExist(err) {
			t.Errorf(".agents/agents/neon-specialist.md should be opt-in and absent by default (err=%v)", err)
		}
		for rel, wants := range stages {
			data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
			if err != nil {
				t.Fatalf("read %s: %v", rel, err)
			}
			text := string(data)
			if strings.Contains(text, "\r\n") {
				t.Errorf("%s should use LF line endings", rel)
			}
			for _, want := range wants {
				if !strings.Contains(text, want) {
					t.Errorf("%s missing placeholder/rule %q", rel, want)
				}
			}
		}
	}

	t.Run("new", func(t *testing.T) {
		base := t.TempDir()
		target := filepath.Join(base, "my-app")
		s := cliTest{t: t, root: target, presets: filepath.Join(base, "presets"), workDir: base}
		s.run(0, "new", "my-app", "--preset", "go-cli")
		verify(t, target)
	})

	t.Run("init", func(t *testing.T) {
		base := t.TempDir()
		target := filepath.Join(base, "existing-app")
		if err := os.MkdirAll(target, 0755); err != nil {
			t.Fatal(err)
		}
		s := cliTest{t: t, root: target, presets: filepath.Join(base, "presets"), workDir: target}
		s.run(0, "init", "--preset", "go-cli")
		verify(t, target)
	})
}

func TestSubagentInitCommand(t *testing.T) {
	base := t.TempDir()
	target := filepath.Join(base, "my-go-app")
	s := cliTest{t: t, root: target, presets: filepath.Join(base, "presets"), workDir: base}
	s.run(0, "new", "my-go-app", "--preset", "go-cli")
	s.workDir = target

	// Dry-run previews without creating the file.
	out, _ := s.run(0, "subagent", "init", "--dry-run", "--json")
	contains(t, out, `"dry_run":true`)
	contains(t, out, `"changed":true`)
	contains(t, out, `".agents/agents/neon-specialist.md"`)
	contains(t, out, `"CORE.md"`)
	if strings.Contains(out, `"AGENTS.md"`) {
		t.Fatalf("subagent init would change AGENTS.md: %s", out)
	}
	entry := s.read("AGENTS.md")
	if _, err := os.Stat(filepath.Join(target, ".agents", "agents", "neon-specialist.md")); !os.IsNotExist(err) {
		t.Fatalf("dry-run should not create subagent file: %v", err)
	}

	// Real init creates subagent with model: pro and appends delegation rules to CORE.md.
	out, _ = s.run(0, "subagent", "init", "--json")
	contains(t, out, `"changed":true`)
	contains(t, out, `"model":"pro"`)
	contains(t, out, `"effort":"medium"`)
	subagent := s.read(".agents/agents/neon-specialist.md")
	contains(t, subagent, "model: pro")
	contains(t, subagent, "effort: medium")
	contains(t, subagent, "Go における")
	agents := s.read("CORE.md")
	contains(t, agents, "## サブエージェント自動委譲ルール（Orchestrator 運用）")
	contains(t, agents, "go test -race")
	contains(t, agents, "利用枠・レート制限・モデル未対応等でサブエージェントを起動できない場合")
	if s.read("AGENTS.md") != entry {
		t.Fatal("subagent init changed AGENTS.md")
	}
	s.run(0, "link", "--check")

	// --force replaces an edited section in CORE.md.
	const heading = "## サブエージェント自動委譲ルール（Orchestrator 運用）"
	s.write("CORE.md", strings.Replace(agents, heading+"\n", heading+"\n\n- edited rule\n", 1))
	s.run(0, "subagent", "init", "--json")
	contains(t, s.read("CORE.md"), "- edited rule")
	s.run(0, "subagent", "init", "--force")
	if got := s.read("CORE.md"); got != agents || s.read("AGENTS.md") != entry {
		t.Fatalf("subagent init --force did not restore CORE.md:\n%s", got)
	}

	// Second run is idempotent.
	out, _ = s.run(0, "subagent", "init", "--json")
	contains(t, out, `"changed":false`)

	// Changing model without --force fails; with --force updates cleanly.
	s.run(1, "subagent", "init", "--model", "gemini-4-neon")
	s.run(0, "subagent", "init", "--model", "gemini-4-neon", "--effort", "high", "--force")
	contains(t, s.read(".agents/agents/neon-specialist.md"), "model: gemini-4-neon")
	contains(t, s.read(".agents/agents/neon-specialist.md"), "effort: high")

	// Reject invalid model / effort values.
	s.run(1, "subagent", "init", "--model", "bad\nmodel")
	s.run(1, "subagent", "init", "--effort", "extreme")
}

func TestSubagentInitLegacyLayout(t *testing.T) {
	base := t.TempDir()
	target := filepath.Join(base, "legacy-app")
	s := cliTest{t: t, root: target, presets: filepath.Join(base, "presets"), workDir: base}
	s.run(0, "new", "legacy-app", "--preset", "go-cli")
	s.workDir = target
	s.legacyLayout()
	s.run(0, "link")
	s.run(0, "sync")

	out, _ := s.run(0, "subagent", "init", "--dry-run", "--json")
	for _, file := range []string{`"AGENTS.md"`, `"CLAUDE.md"`, `"GEMINI.md"`} {
		contains(t, out, file)
	}
	s.run(0, "subagent", "init")
	contains(t, s.read("AGENTS.md"), "## サブエージェント自動委譲ルール（Orchestrator 運用）")
	missing(t, filepath.Join(target, "CORE.md"))
	for _, link := range []string{"CLAUDE.md", "GEMINI.md"} {
		if !sameFile(t, filepath.Join(target, link), filepath.Join(target, "AGENTS.md")) {
			t.Fatalf("%s is no longer linked to AGENTS.md", link)
		}
	}
	s.run(0, "link", "--check")
}
