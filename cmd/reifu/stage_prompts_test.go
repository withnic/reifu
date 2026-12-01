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
		agentsBytes, err := os.ReadFile(filepath.Join(root, "AGENTS.md"))
		if err != nil {
			t.Fatalf("read AGENTS.md: %v", err)
		}
		agents := string(agentsBytes)
		for _, want := range []string{"起点探索（Start-From-Target）", "FAIL_REASON: <試した方針> | <失敗の直接原因>"} {
			if !strings.Contains(agents, want) {
				t.Errorf("AGENTS.md missing %q", want)
			}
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
