package runner

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/withnic/reifu/internal/model"
)

func toolList(v ...string) *[]string { return &v }

// claudeFlag returns the values that follow flag up to the next "--" flag.
func claudeFlag(argv []string, flag string) []string {
	i := slices.Index(argv, flag)
	if i < 0 {
		return nil
	}
	end := i + 1
	for end < len(argv) && !strings.HasPrefix(argv[end], "--") {
		end++
	}
	return argv[i+1 : end]
}

var reviewerBash = []string{"Bash(git diff)", "Bash(git diff --stat)", "Bash(git status)", "Bash(git status --short)",
	"Bash(git ls-files)", "Bash(git ls-files --eol)", "Bash(git log)", "Bash(reifu link --check)", "Bash(reifu status)"}

var fixedReads = []string{"Read(~/.cargo/registry/src/**)", "Read(~/go/pkg/mod/**)"}

// T1 (spec 041 §2.1).
func TestResolveAgentClaudeToolScope(t *testing.T) {
	root := t.TempDir()
	withTools := func(network bool, mode model.SandboxMode, tools *model.RunnerTools) model.ReifuConfig {
		cfg := model.ReifuConfig{Runner: model.RunnerConfig{Tools: tools}}
		cfg.Sandbox.NetworkAccess = network
		cfg.Sandbox.Mode = mode
		return cfg
	}
	for _, tc := range []struct {
		name     string
		cfg      model.ReifuConfig
		reviewer bool
		readOnly bool
		tools    string
		allowed  []string // approved names before the fixed Read(...) entries
		mcp      []string // MCP flags between --tools and --allowedTools
	}{
		{name: "default implement with network", cfg: withTools(true, "", nil),
			tools:   "Bash,Read,Glob,Grep,Skill,ToolSearch,TaskStop,Edit,Write,NotebookEdit,WebSearch",
			allowed: []string{"Glob", "Grep", "Skill", "ToolSearch", "TaskStop", "WebSearch"}, mcp: []string{"--strict-mcp-config"}},
		{name: "default implement without network", cfg: withTools(false, "", nil),
			tools:   "Bash,Read,Glob,Grep,Skill,ToolSearch,TaskStop,Edit,Write,NotebookEdit",
			allowed: []string{"Glob", "Grep", "Skill", "ToolSearch", "TaskStop"}, mcp: []string{"--strict-mcp-config"}},
		{name: "sandbox read-only implement", cfg: withTools(true, model.SandboxReadOnly, nil),
			tools:   "Bash,Read,Glob,Grep,Skill,ToolSearch,TaskStop,WebSearch",
			allowed: []string{"Glob", "Grep", "Skill", "ToolSearch", "TaskStop", "WebSearch"}, mcp: []string{"--strict-mcp-config"}},
		{name: "configured implement adds Monitor", cfg: withTools(true, "", &model.RunnerTools{Claude: &model.ClaudeTools{
			Implement: toolList("Monitor", "Edit", "Bash", "WebFetch", "Skill"), Review: toolList("Read")}}),
			tools: "Monitor,Edit,Bash,WebFetch,Skill", allowed: []string{"Monitor", "WebFetch", "Skill"}, mcp: []string{"--strict-mcp-config"}},
		{name: "configured implement without network", cfg: withTools(false, "", &model.RunnerTools{Claude: &model.ClaudeTools{
			Implement: toolList("Monitor", "WebSearch", "Read", "WebFetch")}}),
			tools: "Monitor,Read", allowed: []string{"Monitor"}, mcp: []string{"--strict-mcp-config"}},
		{name: "reviewer uses review list (writable)", reviewer: true, cfg: withTools(true, "", &model.RunnerTools{Claude: &model.ClaudeTools{
			Implement: toolList("Monitor"), Review: toolList("Read", "Edit", "Write", "NotebookEdit", "Bash", "Grep")}}),
			tools: "Read,Edit,Write,NotebookEdit,Bash,Grep", allowed: []string{"Grep"}, mcp: []string{"--strict-mcp-config"}},
		{name: "read-only reviewer drops writes", reviewer: true, readOnly: true, cfg: withTools(true, "", &model.RunnerTools{Claude: &model.ClaudeTools{
			Review: toolList("Read", "Edit", "Skill", "WebSearch")}}),
			tools: "Read,Skill,WebSearch", allowed: []string{"Skill", "WebSearch"}, mcp: []string{"--strict-mcp-config"}},
		{name: "default read-only reviewer without network", reviewer: true, readOnly: true, cfg: withTools(false, "", nil),
			tools:   "Bash,Read,Glob,Grep,Skill,ToolSearch,TaskStop",
			allowed: []string{"Glob", "Grep", "Skill", "ToolSearch", "TaskStop"}, mcp: []string{"--strict-mcp-config"}},
		{name: "global MCP drops strict config", cfg: withTools(true, "", &model.RunnerTools{GlobalMCP: boolPtr(true)}),
			tools:   "Bash,Read,Glob,Grep,Skill,ToolSearch,TaskStop,Edit,Write,NotebookEdit,WebSearch",
			allowed: []string{"Glob", "Grep", "Skill", "ToolSearch", "TaskStop", "WebSearch"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got AgentCommand
			var err error
			if tc.reviewer {
				got, err = ResolveReviewer(root, tc.cfg, "claude", tc.readOnly)
			} else {
				got, err = ResolveAgent(root, tc.cfg, "claude")
			}
			if err != nil {
				t.Fatal(err)
			}
			if got.IsCustom || got.Name != "claude" {
				t.Fatalf("agent = %+v", got)
			}
			argv := got.Argv
			head := []string{"claude", "-p", "--output-format", "stream-json", "--verbose"}
			if tc.cfg.Sandbox.Mode != model.SandboxReadOnly && !tc.readOnly {
				head = append(head, "--permission-mode", "acceptEdits")
			}
			want := append(slices.Clone(head), "--tools", tc.tools)
			want = append(want, tc.mcp...)
			want = append(want, "--allowedTools")
			want = append(want, tc.allowed...)
			want = append(want, fixedReads...)
			if tc.reviewer {
				want = append(want, reviewerBash...)
			}
			if !slices.Equal(argv, want) {
				t.Fatalf("argv =\n%q\nwant\n%q", argv, want)
			}
			// --allowedTools comes last and never names a scoped tool bare.
			allowed := argv[slices.Index(argv, "--allowedTools")+1:]
			for _, scoped := range ScopedClaudeTools {
				if slices.Contains(allowed, scoped) {
					t.Errorf("--allowedTools contains bare %s: %q", scoped, allowed)
				}
			}
			// Anything subtracted from --tools is not approved either.
			listed := strings.Split(tc.tools, ",")
			for _, name := range []string{"WebSearch", "WebFetch", "Edit", "Monitor", "Skill"} {
				if slices.Contains(allowed, name) && !slices.Contains(listed, name) {
					t.Errorf("%s approved but not listed in --tools %q", name, tc.tools)
				}
			}
		})
	}

	t.Run("empty scope", func(t *testing.T) {
		for _, tc := range []struct {
			name, key, reason string
			resolve           func() (AgentCommand, error)
		}{
			{"read-only review", "runner.tools.claude.review", "read-only review", func() (AgentCommand, error) {
				return ResolveReviewer(root, withTools(true, "", &model.RunnerTools{Claude: &model.ClaudeTools{Review: toolList("Edit")}}), "claude", true)
			}},
			{"sandbox read-only", "runner.tools.claude.implement", "sandbox.mode=read-only", func() (AgentCommand, error) {
				return ResolveAgent(root, withTools(true, model.SandboxReadOnly, &model.RunnerTools{Claude: &model.ClaudeTools{Implement: toolList("Edit", "Write")}}), "claude")
			}},
			{"no network", "runner.tools.claude.implement", "sandbox.network_access=false", func() (AgentCommand, error) {
				return ResolveAgent(root, withTools(false, "", &model.RunnerTools{Claude: &model.ClaudeTools{Implement: toolList("WebSearch", "WebFetch")}}), "claude")
			}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				got, err := tc.resolve()
				if !errors.Is(err, errEmptyToolScope) {
					t.Fatalf("err = %v, want errEmptyToolScope", err)
				}
				requireContains(t, err.Error(), tc.key, tc.reason)
				if len(got.Argv) == 0 || got.Argv[0] != "claude" || got.Name != "claude" {
					t.Fatalf("empty scope must still return the executable: %+v", got)
				}
			})
		}
	})

	t.Run("custom agents are unchanged", func(t *testing.T) {
		cfg := withTools(false, model.SandboxReadOnly, &model.RunnerTools{Claude: &model.ClaudeTools{Implement: toolList("Edit"), Review: toolList("Edit")}})
		cfg.Runner.Agents = map[string][]string{"claude": {"my-claude", "-p", "{prompt}"}}
		for _, readOnly := range []bool{false, true} {
			got, err := ResolveReviewer(root, cfg, "claude", readOnly)
			if err != nil || !got.IsCustom || !slices.Equal(got.Argv, cfg.Runner.Agents["claude"]) {
				t.Fatalf("custom reviewer = %+v (%v)", got, err)
			}
		}
		got, err := ResolveAgent(root, cfg, "claude")
		if err != nil || !got.IsCustom || !slices.Equal(got.Argv, cfg.Runner.Agents["claude"]) {
			t.Fatalf("custom implementer = %+v (%v)", got, err)
		}
	})

	t.Run("codex arguments are unchanged", func(t *testing.T) {
		cfg := withTools(true, "", &model.RunnerTools{CodexDisable: toolList("apps")})
		got, err := ResolveAgent(root, cfg, "codex")
		want := []string{"codex", "exec", "-s", "workspace-write", "-c", "sandbox_workspace_write.network_access=true", "-c", `approval_policy="never"`, "-"}
		if err != nil || !slices.Equal(got.Argv, want) {
			t.Fatalf("codex = %q (%v)", got.Argv, err)
		}
	})

	t.Run("dry-run plan shows the scope", func(t *testing.T) {
		opts, _ := fixture(t, false)
		opts.DryRun = true
		opts.Implementer = "claude"
		opts.Reviewer = "claude"
		opts.Config.Sandbox.NetworkAccess = true
		opts.Config.Runner.Tools = &model.RunnerTools{ProjectMCP: boolPtr(true)}
		put(t, opts.Root, ".mcp.json", "{}\n")
		res, err := Run(context.Background(), opts)
		if err != nil {
			t.Fatal(err)
		}
		if res.Plan == nil || res.Plan.Reviewer == nil {
			t.Fatalf("plan = %+v", res.Plan)
		}
		implement, err := ResolveAgent(opts.Root, opts.Config, "claude")
		if err != nil {
			t.Fatal(err)
		}
		review, err := ResolveReviewer(opts.Root, opts.Config, "claude", true)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(res.Plan.Agent.Argv, implement.Argv) || !reflect.DeepEqual(res.Plan.Reviewer.Argv, review.Argv) {
			t.Fatalf("plan argv = %q / %q, want %q / %q", res.Plan.Agent.Argv, res.Plan.Reviewer.Argv, implement.Argv, review.Argv)
		}
		for _, argv := range [][]string{res.Plan.Agent.Argv, res.Plan.Reviewer.Argv} {
			if !slices.Contains(argv, "--strict-mcp-config") || !slices.Equal(claudeFlag(argv, "--mcp-config"), []string{".mcp.json"}) ||
				!slices.Contains(claudeFlag(argv, "--allowedTools"), "WebSearch") {
				t.Errorf("dry-run argv lacks the tool scope: %q", argv)
			}
		}
		data, err := json.Marshal(res.Plan)
		if err != nil {
			t.Fatal(err)
		}
		requireContains(t, string(data), `"--tools"`, `"--strict-mcp-config"`, `"--mcp-config",".mcp.json"`, `"--allowedTools","Glob"`)
	})
}

func boolPtr(v bool) *bool { return &v }

// T2 (spec 041 §2.1 --mcp-config).
func TestClaudeProjectMCPConfig(t *testing.T) {
	cfgFor := func(global, project *bool) model.ReifuConfig {
		return model.ReifuConfig{Runner: model.RunnerConfig{Tools: &model.RunnerTools{GlobalMCP: global, ProjectMCP: project}}}
	}
	mcpFlags := func(t *testing.T, root string, cfg model.ReifuConfig) []string {
		t.Helper()
		got, err := ResolveAgent(root, cfg, "claude")
		if err != nil {
			t.Fatal(err)
		}
		var flags []string
		for i, arg := range got.Argv {
			switch arg {
			case "--strict-mcp-config":
				flags = append(flags, arg)
			case "--mcp-config":
				flags = append(flags, arg, got.Argv[i+1])
			}
		}
		return flags
	}
	regular := func(t *testing.T) string {
		root := t.TempDir()
		put(t, root, ".mcp.json", `{"mcpServers":{}}`+"\n")
		return root
	}
	strictOnly := []string{"--strict-mcp-config"}
	withConfig := []string{"--strict-mcp-config", "--mcp-config", ".mcp.json"}

	t.Run("project MCP with a regular file", func(t *testing.T) {
		if got := mcpFlags(t, regular(t), cfgFor(nil, boolPtr(true))); !slices.Equal(got, withConfig) {
			t.Fatalf("flags = %q, want %q", got, withConfig)
		}
	})
	t.Run("project MCP false (default) ignores the file", func(t *testing.T) {
		root := regular(t)
		for _, cfg := range []model.ReifuConfig{{}, cfgFor(nil, nil), cfgFor(boolPtr(false), boolPtr(false))} {
			if got := mcpFlags(t, root, cfg); !slices.Equal(got, strictOnly) {
				t.Fatalf("flags = %q, want %q", got, strictOnly)
			}
		}
	})
	t.Run("global MCP adds neither flag", func(t *testing.T) {
		root := regular(t)
		for _, project := range []*bool{nil, boolPtr(true)} {
			if got := mcpFlags(t, root, cfgFor(boolPtr(true), project)); len(got) != 0 {
				t.Fatalf("flags = %q, want none", got)
			}
		}
	})
	t.Run("missing file", func(t *testing.T) {
		if got := mcpFlags(t, t.TempDir(), cfgFor(nil, boolPtr(true))); !slices.Equal(got, strictOnly) {
			t.Fatalf("flags = %q", got)
		}
	})
	t.Run("directory", func(t *testing.T) {
		root := t.TempDir()
		if err := os.Mkdir(filepath.Join(root, ".mcp.json"), 0755); err != nil {
			t.Fatal(err)
		}
		if got := mcpFlags(t, root, cfgFor(nil, boolPtr(true))); !slices.Equal(got, strictOnly) {
			t.Fatalf("flags = %q", got)
		}
	})
	t.Run("symlink", func(t *testing.T) {
		root := t.TempDir()
		target := filepath.Join(t.TempDir(), "servers.json")
		put(t, filepath.Dir(target), "servers.json", "{}\n")
		if err := os.Symlink(target, filepath.Join(root, ".mcp.json")); err != nil {
			// Windows without Developer Mode or admin rights cannot create
			// symlinks; the Lstat check is still covered on other platforms.
			t.Skipf("cannot create a symlink on %s: %v", runtime.GOOS, err)
		}
		if got := mcpFlags(t, root, cfgFor(nil, boolPtr(true))); !slices.Equal(got, strictOnly) {
			t.Fatalf("flags = %q", got)
		}
	})
	t.Run("only the working directory has the file", func(t *testing.T) {
		cwd := regular(t)
		previous, err := os.Getwd()
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Chdir(cwd); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chdir(previous) })
		if got := mcpFlags(t, t.TempDir(), cfgFor(nil, boolPtr(true))); !slices.Equal(got, strictOnly) {
			t.Fatalf("flags = %q, want the root argument to be used", got)
		}
	})
}
