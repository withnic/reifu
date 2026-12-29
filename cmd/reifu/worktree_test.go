package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/withnic/reifu/internal/agenttrust"
	"github.com/withnic/reifu/internal/model"
	"github.com/withnic/reifu/internal/sysenv"
)

func TestWorktreeCLIHookProcess(t *testing.T) {
	if os.Args[len(os.Args)-1] != "worktree-cli-hook" {
		return
	}
	values := make(map[string]string)
	for _, name := range []string{"PATH", "NAME", "BRANCH", "SOURCE", "BARE_ROOT"} {
		values[name] = os.Getenv("REIFU_WORKTREE_" + name)
	}
	data, err := json.Marshal(values)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("hook-result.json", data, 0600); err != nil {
		t.Fatal(err)
	}
	fmt.Println("worktree hook stdout")
	fmt.Fprintln(os.Stderr, "worktree hook stderr")
}

func TestWorktreeCLI(t *testing.T) {
	skipMedium(t)
	for _, layout := range []string{"normal", "bare"} {
		t.Run(layout, func(t *testing.T) {
			t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
			t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
			t.Setenv("GIT_CONFIG_COUNT", "0")
			t.Setenv("GIT_TEMPLATE_DIR", "")
			t.Setenv("REIFU_EDITOR", "")
			t.Setenv("CODEX_HOME", "")
			t.Setenv("CLAUDE_CONFIG_DIR", "")
			base, err := sysenv.ResolvePath(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			exe, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			repo := filepath.Join(base, "repo")
			s := cliTest{t: t, root: repo, workDir: repo, homeDir: t.TempDir(), cacheDir: t.TempDir()}
			if err := os.MkdirAll(filepath.Join(repo, ".agents", "skills", "example"), 0755); err != nil {
				t.Fatal(err)
			}
			cfg := model.ReifuConfig{
				Version: 1, Project: model.ProjectMeta{Preset: "minimal"},
				Agents: model.AgentsConfig{Targets: []model.AgentName{model.AgentClaude, model.AgentCodex}},
				Links:  model.LinksConfig{Targets: []string{}},
				Worktree: model.WorktreeConfig{
					CopyFiles:   []string{".env", ".env.local"},
					PostCreate:  model.CommandList{{exe, "-test.run=^TestWorktreeCLIHookProcess$", "--", "worktree-cli-hook"}},
					OpenCommand: []string{"test-editor", "-n"},
				},
				Workflow: model.WorkflowModel{
					GateSteps: [][]string{{"echo", "gate"}},
				},
			}
			data, err := json.Marshal(cfg)
			if err != nil {
				t.Fatal(err)
			}
			s.write(".reifu.jsonc", string(data))
			s.write(".gitignore", ".env\n.reifu.state.json\n.claude/\n.codex/\nhook-result.json\n")
			s.write(".agents/skills/example/SKILL.md", "example skill\n")
			s.git("init", "-q", "-b", "main")
			s.git("config", "user.name", "Reifu Test")
			s.git("config", "user.email", "reifu@example.invalid")
			s.git("add", ".")
			s.git("commit", "-qm", "initial")

			source, dest, hub := repo, filepath.Join(base, "repo-topic"), ""
			if layout == "bare" {
				hub = filepath.Join(base, "hub")
				if err := os.Mkdir(hub, 0755); err != nil {
					t.Fatal(err)
				}
				s.git("clone", "-q", "--bare", repo, filepath.Join(hub, ".bare"))
				source, dest = filepath.Join(hub, "main"), filepath.Join(hub, "topic")
				s.root, s.workDir = hub, hub
				s.write(".git", "gitdir: .bare\n")
				s.git("worktree", "add", source, "main")
			}
			s.write(".env", "EXAMPLE=local\n")

			out, _ := s.run(0, "worktree", "list", "--json")
			initialList := out
			out, _ = s.run(0, "worktree", "add", "topic", "--branch", "feat/topic", "--from", "main", "--trust", "--open", "--dry-run", "--json")
			var plan model.WorktreeAddResult
			parseCLIJSON(t, out, &plan)
			if !plan.DryRun || !plan.CreatedBranch || !plan.Trusted || plan.HookRan || plan.Opened || plan.Path != dest ||
				!slices.Equal(plan.CopiedFiles, []string{".env"}) {
				t.Fatalf("unexpected add plan: %+v", plan)
			}
			missing(t, dest)
			if got := s.git("branch", "--list", "feat/topic"); got != "" {
				t.Fatalf("dry-run created a branch: %s", got)
			}
			out, _ = s.run(0, "worktree", "list", "--json")
			if out != initialList || agenttrust.DefaultStore(s.homeDir).Check("codex", dest) == agenttrust.Trusted {
				t.Fatal("dry-run changed worktrees or trust")
			}
			_, stderr := s.run(1, "worktree", "add", "topic", "--trust", "--no-trust")
			contains(t, stderr, "mutually exclusive")
			_, stderr = s.run(1, "worktree", "add", "topic", "--approve-gate", "--no-approve-gate")
			contains(t, stderr, "mutually exclusive")
			missing(t, dest)

			out, stderr = s.run(0, "worktree", "add", "topic", "-b", "feat/topic", "--trust", "--approve-gate", "--json")
			var added model.WorktreeAddResult
			parseCLIJSON(t, out, &added)
			contains(t, stderr, "worktree hook stdout")
			contains(t, stderr, "worktree hook stderr")
			if added.Path != dest || added.Branch != "feat/topic" || !added.CreatedBranch ||
				!added.Linked || !added.Synced || !added.Trusted || !added.GateApproved || !added.HookRan ||
				!slices.Equal(added.CopiedFiles, []string{".env"}) || !slices.Equal(added.SkippedFiles, []string{".env.local"}) {
				t.Fatalf("unexpected add result: %+v", added)
			}
			child := cliTest{t: t, root: dest, workDir: dest, homeDir: s.homeDir, cacheDir: s.cacheDir}
			contains(t, child.read(".env"), "EXAMPLE=local")
			contains(t, child.read(".reifu.state.json"), "version")
			contains(t, child.read(".claude/skills/example/SKILL.md"), "example skill")
			if agenttrust.DefaultStore(s.homeDir).Check("codex", dest) != agenttrust.Trusted {
				t.Fatal("Codex trust was not registered in the test home")
			}
			if hub != "" {
				bareDir := filepath.Join(hub, ".bare")
				if agenttrust.DefaultStore(s.homeDir).Check("claude", bareDir) != agenttrust.Trusted {
					t.Fatal("Claude trust for .bare was not registered in the test home")
				}
			}
			var hookEnv map[string]string
			parseCLIJSON(t, child.read("hook-result.json"), &hookEnv)
			for key, want := range map[string]string{"PATH": dest, "NAME": "topic", "BRANCH": "feat/topic", "SOURCE": source, "BARE_ROOT": hub} {
				if hookEnv[key] != want {
					t.Errorf("hook %s = %q, want %q", key, hookEnv[key], want)
				}
			}

			out, _ = s.run(0, "worktree", "list", "--json")
			var list struct{ Worktrees []model.WorktreeEntry }
			parseCLIJSON(t, out, &list)
			if !slices.ContainsFunc(list.Worktrees, func(entry model.WorktreeEntry) bool {
				return entry.Path == dest && entry.Branch == "feat/topic" && entry.Head != ""
			}) {
				t.Fatalf("worktree missing from list: %+v", list)
			}
			out, _ = s.run(0, "worktree", "list")
			for _, label := range []string{"NAME", "BRANCH", "HEAD", "PATH", "STATUS", "active"} {
				contains(t, out, label)
			}
			out, _ = s.run(0, "worktree", "open", "feat/topic", "--dry-run", "--json")
			var opened model.WorktreeOpenResult
			parseCLIJSON(t, out, &opened)
			if !opened.DryRun || !slices.Equal(opened.Command, []string{"test-editor", "-n", dest}) {
				t.Fatalf("unexpected editor plan: %+v", opened)
			}
			if hub != "" {
				out, _ = s.run(0, "worktree", "sync-root", "--dry-run", "--json")
				var planned model.WorktreeSyncRootResult
				parseCLIJSON(t, out, &planned)
				missing(t, filepath.Join(hub, ".reifu.state.json"))
				out, _ = s.run(0, "worktree", "sync-root", "--json")
				var synced model.WorktreeSyncRootResult
				parseCLIJSON(t, out, &synced)
				if !planned.DryRun || synced.DryRun || synced.BareRoot != hub || synced.SourceWorktree != source ||
					!slices.Equal(synced.WrittenFiles, planned.WrittenFiles) ||
					!slices.Equal(synced.CreatedDirs, []string{"knowledge"}) ||
					!slices.Equal(synced.CreatedDirs, planned.CreatedDirs) ||
					!slices.Equal(synced.LinkedSkills, []string{"example"}) {
					t.Fatalf("unexpected root sync: plan=%+v result=%+v", planned, synced)
				}
				contains(t, s.read("AGENTS.md"), "CORE.md")
				contains(t, s.read("AGENTS.md"), "STATUS.md")
				contains(t, s.read("AGENTS.md"), "HANDOFF.md")
				contains(t, s.read("STATUS.md"), "| `topic` | `feat/topic` | 作業中 |")
				contains(t, s.read("HANDOFF.md"), "## 直近の進捗")
				contains(t, s.read("INDEX.md"), "knowledge/")
				contains(t, s.read(".reifu.state.json"), "version")
			} else {
				_, stderr = s.run(1, "worktree", "sync-root")
				contains(t, stderr, "requires a bare worktree layout")
			}

			_, stderr = child.run(1, "worktree", "remove", "feat/topic", "--force")
			contains(t, stderr, "current directory")
			out, _ = s.run(0, "worktree", "remove", "feat/topic", "--delete-branch", "--dry-run", "--json")
			var removed model.WorktreeRemoveResult
			parseCLIJSON(t, out, &removed)
			if !removed.DryRun || !removed.BranchDeleted {
				t.Fatalf("unexpected remove plan: %+v", removed)
			}
			contains(t, child.read(".env"), "EXAMPLE=local")
			out, _ = s.run(0, "worktree", "remove", "feat/topic", "--delete-branch", "--json")
			parseCLIJSON(t, out, &removed)
			if removed.DryRun || !removed.BranchDeleted || removed.Path != dest || (hub != "" && !removed.StatusUpdated) {
				t.Fatalf("unexpected remove result: %+v", removed)
			}
			if hub != "" {
				contains(t, s.read("STATUS.md"), "| `topic` | `feat/topic` | 完了 |")
			}
			if entries, err := os.ReadDir(dest); err == nil {
				t.Fatalf("worktree directory remains after removal: %v", entries)
			}
			missing(t, dest)
			if got := s.git("branch", "--list", "feat/topic"); got != "" {
				t.Fatalf("branch remains after removal: %s", got)
			}
		})
	}
}

func TestWorktreeCLIHelp(t *testing.T) {
	s := cliTest{t: t}
	out, _ := s.run(0, "--help")
	contains(t, out, "worktree")
	out, _ = s.run(0, "help", "worktree")
	contains(t, out, "sync-root")
	for _, sub := range []string{"add", "list", "remove", "open", "sync-root"} {
		out, _ = s.run(0, "worktree", sub, "--help")
		contains(t, out, "Usage: reifu worktree "+sub)
		contains(t, out, "-json")
	}
	_, stderr := s.run(1, "worktree")
	contains(t, stderr, "Usage: reifu worktree")
	_, stderr = s.run(1, "worktree", "unknown")
	contains(t, stderr, "Usage: reifu worktree")
}
