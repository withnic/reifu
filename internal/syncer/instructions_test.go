package syncer

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/withnic/reifu/internal/model"
)

const instructionsMaster = `{"version":1,"project":{"preset":"minimal"},"agents":{"targets":["claude","codex"]},"permissions":{"allow_commands":["*"],"deny_commands":["git push *"]}}`

func TestSyncAgentInstructionsLifecycleAndDrift(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, MasterPath, instructionsMaster+"\n")
	writeFixture(t, root, "docs/agents/claude.md", "Claude only.\r\n")
	writeFixture(t, root, "docs/agents/agy.md", "Antigravity only.\n")
	writeFixture(t, root, "docs/agents/codex.md", "Codex only.\n")

	res, err := Sync(root, Options{Create: true})
	if err != nil {
		t.Fatal(err)
	}
	claude := string(readFixture(t, root, ".claude/rules/reifu-agent.md"))
	if !strings.HasPrefix(claude, "<!-- reifu: generated from docs/agents/claude.md.") || !strings.HasSuffix(claude, "\n\nClaude only.\n") {
		t.Fatalf("claude instructions = %q", claude)
	}
	agy := string(readFixture(t, root, ".agents/rules/reifu-agent.md"))
	if !strings.HasPrefix(agy, "---\ntrigger: always_on\n---\n<!-- reifu: generated from docs/agents/agy.md.") || !strings.HasSuffix(agy, "Antigravity only.\n") {
		t.Fatalf("agy instructions = %q", agy)
	}
	for _, path := range []string{".claude/rules/reifu-agent.md", ".agents/rules/reifu-agent.md"} {
		if !slices.Contains(res.ChangedPaths, path) {
			t.Fatalf("changed paths %v miss %s", res.ChangedPaths, path)
		}
	}
	// Codex reads its instructions from the run prompt, not from a project file.
	if config := string(readFixture(t, root, ".codex/config.toml")); strings.Contains(config, "Codex only") {
		t.Fatalf("codex config must not embed instructions:\n%s", config)
	}

	if res, err := Sync(root, Options{}); err != nil || len(res.ChangedPaths) != 0 {
		t.Fatalf("second sync: %+v (%v)", res, err)
	}
	inspected, err := Inspect(root)
	if err != nil || inspected.HasInstructionIssues || len(inspected.Instructions) != 2 {
		t.Fatalf("inspect = %+v (%v)", inspected, err)
	}

	// Editing the source rewrites the generated file.
	writeFixture(t, root, "docs/agents/claude.md", "Claude, revised.\n")
	if res, err := Sync(root, Options{}); err != nil || !slices.Contains(res.ChangedPaths, ".claude/rules/reifu-agent.md") {
		t.Fatalf("source update: %+v (%v)", res, err)
	}
	if got := string(readFixture(t, root, ".claude/rules/reifu-agent.md")); !strings.HasSuffix(got, "Claude, revised.\n") {
		t.Fatalf("revised instructions = %q", got)
	}

	// Editing the generated file is drift: status reports it and sync stops.
	writeFixture(t, root, ".claude/rules/reifu-agent.md", "hand edit\n")
	inspected, err = Inspect(root)
	if err != nil || !inspected.HasInstructionIssues || inspected.Instructions[0].Status != model.StatusDrifted {
		t.Fatalf("inspect after edit = %+v (%v)", inspected, err)
	}
	if _, err := Sync(root, Options{}); model.ExitCodeOf(err) != model.ExitDrift {
		t.Fatalf("expected drift, got %v", err)
	}
	if got := string(readFixture(t, root, ".claude/rules/reifu-agent.md")); got != "hand edit\n" {
		t.Fatalf("drifted file overwritten without --force: %q", got)
	}
	if _, err := Sync(root, Options{Force: true}); err != nil {
		t.Fatal(err)
	}
	if got := string(readFixture(t, root, ".claude/rules/reifu-agent.md")); !strings.HasSuffix(got, "Claude, revised.\n") {
		t.Fatalf("force did not restore: %q", got)
	}

	// Removing the source removes the generated file.
	if err := os.Remove(filepath.Join(root, "docs", "agents", "agy.md")); err != nil {
		t.Fatal(err)
	}
	if _, err := Sync(root, Options{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(root, ".agents", "rules", "reifu-agent.md")); !os.IsNotExist(err) {
		t.Fatalf("agy instructions not removed: %v", err)
	}
}

func TestSyncAgentInstructionsKeepsForeignFilesAndSkipsOtherAgents(t *testing.T) {
	root := t.TempDir()
	// Claude is not a target, so docs/agents/claude.md is not written.
	writeFixture(t, root, MasterPath, `{"version":1,"project":{"preset":"minimal"},"agents":{"targets":["codex"]},"permissions":{"allow_commands":["*"],"deny_commands":[]}}`+"\n")
	writeFixture(t, root, "docs/agents/claude.md", "Claude only.\n")
	if _, err := Sync(root, Options{Create: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(root, ".claude", "rules", "reifu-agent.md")); !os.IsNotExist(err) {
		t.Fatalf("instructions written for a non-target agent: %v", err)
	}

	// A file reifu did not write is never removed, and is drift when reifu
	// would write the path.
	writeFixture(t, root, ".agents/rules/reifu-agent.md", "mine\n")
	if _, err := Sync(root, Options{}); err != nil {
		t.Fatal(err)
	}
	if got := string(readFixture(t, root, ".agents/rules/reifu-agent.md")); got != "mine\n" {
		t.Fatalf("foreign file changed: %q", got)
	}
	writeFixture(t, root, "docs/agents/agy.md", "Antigravity only.\n")
	if _, err := Sync(root, Options{}); model.ExitCodeOf(err) != model.ExitDrift {
		t.Fatalf("expected drift for a foreign file, got %v", err)
	}
}

func TestReadInstructionsRejectsLargeAndInvalidFiles(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, MasterPath, instructionsMaster+"\n")
	writeFixture(t, root, "docs/agents/claude.md", strings.Repeat("a", MaxInstructionBytes+1))
	if _, err := Sync(root, Options{Create: true}); err == nil || !strings.Contains(err.Error(), "larger than") {
		t.Fatalf("expected size error, got %v", err)
	}
	writeFixture(t, root, "docs/agents/claude.md", "\xff\xfe")
	if _, err := Sync(root, Options{Create: true}); err == nil || !strings.Contains(err.Error(), "UTF-8") {
		t.Fatalf("expected UTF-8 error, got %v", err)
	}
}

func TestSyncAppliesAgentOverridesOnlyToThatAgent(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, MasterPath, `{"version":1,"project":{"preset":"minimal"},"agents":{"targets":["claude","codex"],
	"overrides":{"codex":{"permissions":{"add_deny_commands":["npm run dev"]},"sandbox":{"network_access":true}}}},
	"permissions":{"allow_commands":["*"],"deny_commands":["git push *"]}}`+"\n")
	res, err := Sync(root, Options{Create: true})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Targets[model.AgentCodex].Overrides || res.Targets[model.AgentClaude].Overrides {
		t.Fatalf("override flags = %+v", res.Targets)
	}
	rules := string(readFixture(t, root, CodexRulesPath))
	if !strings.Contains(rules, `pattern = ["npm", "run", "dev"]`) || !strings.Contains(rules, `pattern = ["git", "push"]`) {
		t.Fatalf("codex rules miss the override or the shared deny:\n%s", rules)
	}
	if config := string(readFixture(t, root, ".codex/config.toml")); !strings.Contains(config, "network_access = true") {
		t.Fatalf("codex network override not applied:\n%s", config)
	}
	claude := string(readFixture(t, root, ".claude/settings.json"))
	if strings.Contains(claude, "npm run dev") || !strings.Contains(claude, "git push") {
		t.Fatalf("claude settings got the codex override:\n%s", claude)
	}
}

func TestSyncDryRunUsesGivenInstructionSources(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, MasterPath, instructionsMaster+"\n")
	writeFixture(t, root, ".agents/rules/reifu-agent.md", "mine\n")
	given := map[model.AgentName][]byte{model.AgentAgy: []byte("Antigravity only.\r\n")}

	// The source is not on disk yet; the given one makes the foreign file drift.
	res, err := Sync(root, Options{Create: true, DryRun: true, Instructions: given})
	if model.ExitCodeOf(err) != model.ExitDrift || !res.HasInstructionIssues || len(res.Instructions) != 1 || res.Instructions[0].Status != model.StatusDrifted {
		t.Fatalf("dry run with a given source = %+v (%v)", res, err)
	}
	// Without it, the file is not reifu's and is ignored as before.
	if res, err := Sync(root, Options{Create: true, DryRun: true}); err != nil || res.HasInstructionIssues {
		t.Fatalf("dry run without a given source = %+v (%v)", res, err)
	}
	// The same content passes, and the given source is normalized like a file.
	writeFixture(t, root, ".agents/rules/reifu-agent.md", string(renderInstructions(model.AgentAgy, []byte("Antigravity only.\n"), "")))
	if res, err := Sync(root, Options{Create: true, DryRun: true, Instructions: given}); err != nil || res.HasInstructionIssues {
		t.Fatalf("dry run with matching content = %+v (%v)", res, err)
	}
	if _, err := Sync(root, Options{Create: true, DryRun: true, Instructions: map[model.AgentName][]byte{model.AgentAgy: []byte("\xff")}}); err == nil || !strings.Contains(err.Error(), "UTF-8") {
		t.Fatalf("expected UTF-8 error, got %v", err)
	}

	// A new project plans the given sources too.
	plan, err := PlanNewProject(model.ReifuConfig{Agents: model.AgentsConfig{Targets: []model.AgentName{model.AgentCodex}}}, Options{Instructions: given}, nil)
	if err != nil || !slices.Contains(plan.ChangedPaths, ".agents/rules/reifu-agent.md") {
		t.Fatalf("new project plan = %+v (%v)", plan, err)
	}
}
