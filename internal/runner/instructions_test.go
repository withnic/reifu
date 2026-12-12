package runner

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/withnic/reifu/internal/model"
)

func TestWithPromptAdditionAppendsAgentInstructions(t *testing.T) {
	got := string(withPromptAddition([]byte("phase prompt\n\n"), "codex", []byte("Do not start Electron.\n")))
	want := "phase prompt\n\n## codex だけへの追加の指示（docs/agents/codex.md）\n\nDo not start Electron.\n"
	if got != want {
		t.Fatalf("prompt = %q, want %q", got, want)
	}
	if got := string(withPromptAddition([]byte("p"), "codex", nil)); got != "p" {
		t.Fatalf("empty addition changed the prompt: %q", got)
	}
}

func TestLoadPromptAdditionsOnlyForBuiltInCodexAndGemini(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "docs", "agents"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, agent := range []string{"codex", "gemini", "claude"} {
		if err := os.WriteFile(filepath.Join(root, "docs", "agents", agent+".md"), []byte(agent+" only\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	e := &execution{Options: Options{Root: root}}
	e.implementer = AgentCommand{Name: "codex"}
	e.reviewer = AgentCommand{Name: "claude"}
	if err := e.loadPromptAdditions(); err != nil {
		t.Fatal(err)
	}
	if string(e.promptAdditions["codex"]) != "codex only\n" || e.promptAdditions["claude"] != nil || e.promptAdditions["gemini"] != nil {
		t.Fatalf("additions = %q", e.promptAdditions)
	}
	custom := &execution{Options: Options{Root: root}}
	custom.implementer = AgentCommand{Name: "gemini", IsCustom: true}
	custom.run.NoReview = true
	if err := custom.loadPromptAdditions(); err != nil || len(custom.promptAdditions) != 0 {
		t.Fatalf("custom agent got additions: %q (%v)", custom.promptAdditions, err)
	}
}

func TestResolveAgentUsesCodexOverrides(t *testing.T) {
	network := true
	mode := model.SandboxReadOnly
	cfg := model.ReifuConfig{
		Sandbox: model.SandboxModel{Mode: model.SandboxWorkspaceWrite, ApprovalPolicy: model.ApprovalNever},
		Agents: model.AgentsConfig{Overrides: map[model.AgentName]model.AgentOverride{
			model.AgentCodex: {Sandbox: &model.OverrideSandbox{Mode: &mode, NetworkAccess: &network}},
		}},
	}
	codex, err := ResolveAgent(t.TempDir(), cfg, "codex")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(codex.Argv, "read-only") || !slices.Contains(codex.Argv, "sandbox_workspace_write.network_access=true") {
		t.Fatalf("codex argv = %q", codex.Argv)
	}
}
