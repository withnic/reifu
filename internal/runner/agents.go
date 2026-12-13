package runner

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/withnic/reifu/internal/model"
	"github.com/withnic/reifu/internal/sysenv"
)

type AgentCommand = model.AgentCommand

// errEmptyToolScope reports that a built-in Claude would get no tools after the
// safety subtractions (spec 041 §2.1). The command is still returned so that
// `reifu status` can show the executable.
var errEmptyToolScope = errors.New("no Claude tools left for this run")

var (
	// ScopedClaudeTools are allowed only within their permission scope
	// (acceptEdits, .claude/settings.json, the fixed Read(...) and the
	// reviewer's Bash(...)); naming them bare in --allowedTools would lift
	// that scope, so they are never added there (spec 041 §2.1).
	ScopedClaudeTools = []string{"Bash", "Read", "Edit", "Write", "NotebookEdit"}
	// claudeWriteTools are removed for read-only sandboxes and reviews.
	claudeWriteTools = []string{"Edit", "Write", "NotebookEdit"}
	// claudeNetworkTools are removed when sandbox.network_access is false.
	claudeNetworkTools = []string{"WebSearch", "WebFetch"}
)

// ResolveAgent builds the implementer command. root is the project root,
// which is also the agent's working directory.
func ResolveAgent(root string, cfg model.ReifuConfig, name string) (AgentCommand, error) {
	return resolveAgent(root, cfg, name, false)
}

// ResolveReviewer builds the reviewer command; Claude uses runner.tools.claude.review.
func ResolveReviewer(root string, cfg model.ReifuConfig, name string, readOnly bool) (AgentCommand, error) {
	agent, err := resolveAgentRole(root, cfg, name, readOnly, model.ClaudeToolsReview)
	if err == nil && !agent.IsCustom && agent.Name == "claude" {
		// --allowedTools is last, so these extend its values.
		agent.Argv = append(agent.Argv,
			"Bash(git diff)", "Bash(git diff --stat)", "Bash(git status)", "Bash(git status --short)",
			"Bash(git ls-files)", "Bash(git ls-files --eol)", "Bash(git log)",
			"Bash(reifu link --check)", "Bash(reifu status)")
	}
	return agent, err
}

func resolveAgent(root string, cfg model.ReifuConfig, name string, readOnly bool) (AgentCommand, error) {
	return resolveAgentRole(root, cfg, name, readOnly, model.ClaudeToolsImplement)
}

func resolveAgentRole(root string, cfg model.ReifuConfig, name string, readOnly bool, role model.ClaudeToolRole) (AgentCommand, error) {
	cfg.ApplyDefaults()
	if err := cfg.Runner.Validate(); err != nil {
		return AgentCommand{}, err
	}
	normalized := name
	if name == "antigravity" {
		normalized = "agy"
	}
	for _, key := range []string{name, normalized} {
		if argv, ok := cfg.Runner.Agents[key]; ok {
			return AgentCommand{Name: normalized, Argv: slices.Clone(argv), IsCustom: true}, nil
		}
	}
	// Built-in commands use the shared settings with agents.overrides applied.
	cfg = cfg.ForAgent(model.AgentName(normalized))
	sandboxReadOnly := cfg.Sandbox.Mode == model.SandboxReadOnly
	if readOnly {
		cfg.Sandbox.Mode = model.SandboxReadOnly
	}
	var argv []string
	switch normalized {
	case "claude":
		// stream-json shows progress and denials (spec 023); acceptEdits lets
		// Claude edit files unless the sandbox is read-only (ADR-023).
		argv = []string{"claude", "-p", "--output-format", "stream-json", "--verbose"}
		if cfg.Sandbox.Mode != model.SandboxReadOnly {
			argv = append(argv, "--permission-mode", "acceptEdits")
		}
		tools, err := claudeToolScope(cfg, role, sandboxReadOnly, readOnly)
		if err != nil {
			return AgentCommand{Name: normalized, Argv: argv}, err
		}
		argv = append(argv, "--tools", strings.Join(tools, ","))
		if !cfg.Runner.EffectiveGlobalMCP() {
			argv = append(argv, "--strict-mcp-config")
			if cfg.Runner.EffectiveProjectMCP() && root != "" {
				if info, err := os.Lstat(filepath.Join(root, ".mcp.json")); err == nil && info.Mode().IsRegular() {
					argv = append(argv, "--mcp-config", ".mcp.json")
				}
			}
		}
		// --allowedTools stays last: ResolveReviewer appends Bash(...) values.
		argv = append(argv, "--allowedTools")
		for _, tool := range tools {
			if !slices.Contains(ScopedClaudeTools, tool) {
				argv = append(argv, tool)
			}
		}
		argv = append(argv, "Read(~/.cargo/registry/src/**)", "Read(~/go/pkg/mod/**)")
	case "codex":
		argv = []string{"codex", "exec", "-s", string(cfg.Sandbox.Mode),
			"-c", fmt.Sprintf("sandbox_workspace_write.network_access=%t", cfg.Sandbox.NetworkAccess),
			"-c", fmt.Sprintf("approval_policy=%q", cfg.Sandbox.ApprovalPolicy), "-"}
	case "gemini":
		argv = []string{"gemini", "-p", ""}
	case "agy":
		argv = []string{"agy"}
		if !readOnly {
			argv = append(argv, "--mode", "accept-edits")
		}
		argv = append(argv, "--output-format", "stream-json", "--print="+model.PromptPlaceholder)
	default:
		return AgentCommand{}, fmt.Errorf("unknown runner agent %q", name)
	}
	return AgentCommand{Name: normalized, Argv: argv}, nil
}

// claudeToolScope returns the role's tool list minus write tools (read-only)
// and network tools (no network access), keeping the configured order.
func claudeToolScope(cfg model.ReifuConfig, role model.ClaudeToolRole, sandboxReadOnly, readOnlyReview bool) ([]string, error) {
	tools := cfg.Runner.EffectiveClaudeTools(role)
	var reasons []string
	if sandboxReadOnly || readOnlyReview {
		tools = slices.DeleteFunc(tools, func(t string) bool { return slices.Contains(claudeWriteTools, t) })
		if sandboxReadOnly {
			reasons = append(reasons, "sandbox.mode=read-only")
		} else {
			reasons = append(reasons, "read-only review")
		}
	}
	if !cfg.Sandbox.NetworkAccess {
		tools = slices.DeleteFunc(tools, func(t string) bool { return slices.Contains(claudeNetworkTools, t) })
		reasons = append(reasons, "sandbox.network_access=false")
	}
	if len(tools) == 0 {
		removed := "nothing"
		if len(reasons) > 0 {
			removed = strings.Join(reasons, ", ")
		}
		return nil, fmt.Errorf("claude %s: %w: every tool in %s was removed by %s; add tools that remain allowed to %s",
			role, errEmptyToolScope, role.ConfigKey(), removed, role.ConfigKey())
	}
	return tools, nil
}

const (
	// maxInlineCommandUTF16Len is the threshold (in UTF-16 code units of the
	// Windows CreateProcessW command line) above which argument-mode prompts are
	// spilled to a file inside .reifu/runs/<run-id>/ instead of passed inline.
	// Keeping this well below Windows' 32,767-unit hard cap also stays safely
	// under Linux's 128 KiB MAX_ARG_STRLEN per argument.
	maxInlineCommandUTF16Len  = 24000
	maxWindowsCommandUTF16Len = 32767
)

func withAgySettings(a AgentCommand, settingsRel string) AgentCommand {
	if settingsRel == "" || len(a.Argv) == 0 {
		return a
	}
	argv := make([]string, 0, len(a.Argv)+2)
	if len(a.Argv) >= 2 && strings.Contains(a.Argv[len(a.Argv)-1], model.PromptPlaceholder) {
		argv = append(argv, a.Argv[:len(a.Argv)-1]...)
		argv = append(argv, "--settings", settingsRel, a.Argv[len(a.Argv)-1])
	} else {
		argv = append(argv, a.Argv...)
		argv = append(argv, "--settings", settingsRel)
	}
	a.Argv = argv
	return a
}

func usesPromptArg(argv []string) bool {
	for _, arg := range argv[1:] {
		if strings.Contains(arg, model.PromptPlaceholder) {
			return true
		}
	}
	return false
}

func expandPromptArgs(args []string, prompt string) []string {
	out := make([]string, len(args))
	for i, arg := range args {
		out[i] = strings.ReplaceAll(arg, model.PromptPlaceholder, prompt)
	}
	return out
}

// commandLineUTF16Len returns the UTF-16 code unit length of the Windows
// CreateProcessW command line (including escaping, spaces, and trailing NUL).
func commandLineUTF16Len(executable string, args []string) int {
	total := utf16Len(escapeWindowsArg(executable))
	for _, arg := range args {
		total += 1 + utf16Len(escapeWindowsArg(arg))
	}
	return total + 1 // trailing NUL terminator
}

func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		if r >= 0x10000 {
			n += 2
		} else {
			n++
		}
	}
	return n
}

func escapeWindowsArg(s string) string {
	if len(s) == 0 {
		return `""`
	}
	hasSpace := false
	for i := 0; i < len(s); i++ {
		if s[i] == ' ' || s[i] == '\t' || s[i] == '\n' || s[i] == '\v' {
			hasSpace = true
			break
		}
	}
	var b strings.Builder
	b.Grow(len(s) + 2)
	if hasSpace {
		b.WriteByte('"')
	}
	slashes := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\\':
			slashes++
		case '"':
			for range slashes*2 + 1 {
				b.WriteByte('\\')
			}
			slashes = 0
			b.WriteByte('"')
		default:
			for range slashes {
				b.WriteByte('\\')
			}
			slashes = 0
			b.WriteByte(s[i])
		}
	}
	if hasSpace {
		for range slashes * 2 {
			b.WriteByte('\\')
		}
		b.WriteByte('"')
	} else {
		for range slashes {
			b.WriteByte('\\')
		}
	}
	return b.String()
}

// lookPath resolves bare names via PATH and relative paths against the
// project root, which is also the agent's working directory.
func lookPath(root string, a AgentCommand) (string, error) {
	path, err := resolveExecutable(root, a.Argv[0])
	if err != nil {
		if !a.IsCustom {
			if fallback, ok := sysenv.FallbackAgentExecutable(a.Name); ok {
				return fallback, nil
			}
		}
		return "", fmt.Errorf("runner agent %q executable %q: %w", a.Name, a.Argv[0], err)
	}
	return path, nil
}

func resolveExecutable(dir, name string) (string, error) {
	if strings.ContainsAny(name, `/\`) && !filepath.IsAbs(name) {
		name = filepath.Join(dir, filepath.FromSlash(name))
	}
	path, err := exec.LookPath(name)
	if err != nil {
		return "", err
	}
	return filepath.Abs(path)
}

// agentEnvironment is the environment of every agent or probe reifu starts.
// It drops an inherited REIFU_TEST_SIZE so a value left in the user's shell
// never narrows verification; phase steps add their own (spec 043 §2.6).
func agentEnvironment(cmd *exec.Cmd) []string {
	env := cmd.Environ()
	return slices.DeleteFunc(env, func(entry string) bool {
		name, _, _ := strings.Cut(entry, "=")
		return sysenv.EnvNameEqual(name, onFinishEnv) || sysenv.EnvNameEqual(name, model.TestSizeEnv)
	})
}
