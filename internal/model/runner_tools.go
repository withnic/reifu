package model

import (
	"fmt"
	"regexp"
	"slices"
)

// RunnerTools is runner.tools in .reifu.jsonc (spec 041 §2.0). Every key
// distinguishes "not written" (nil) from "empty" so omitted keys fall back to
// the defaults below independently.
type RunnerTools struct {
	Claude       *ClaudeTools `json:"claude,omitempty"`
	CodexDisable *[]string    `json:"codex_disable,omitempty"`
	GlobalMCP    *bool        `json:"global_mcp,omitempty"`
	ProjectMCP   *bool        `json:"project_mcp,omitempty"`
}

// ClaudeTools lists the built-in Claude Code tools each role may use.
type ClaudeTools struct {
	Implement *[]string `json:"implement,omitempty"`
	Review    *[]string `json:"review,omitempty"`
}

// ClaudeToolRole selects runner.tools.claude.implement or .review.
type ClaudeToolRole string

const (
	ClaudeToolsImplement ClaudeToolRole = "implement"
	ClaudeToolsReview    ClaudeToolRole = "review"
)

// ConfigKey is the .reifu.jsonc key holding the role's tool list.
func (r ClaudeToolRole) ConfigKey() string {
	return "runner.tools.claude." + string(r)
}

var (
	defaultClaudeTools  = []string{"Bash", "Read", "Glob", "Grep", "Skill", "ToolSearch", "TaskStop", "Edit", "Write", "NotebookEdit", "WebSearch"}
	defaultCodexDisable = []string{"computer_use", "browser_use", "browser_use_external", "browser_use_full_cdp_access",
		"in_app_browser", "image_generation", "apps", "plugins", "remote_plugin", "multi_agent", "sleep_tool"}

	claudeToolPattern   = regexp.MustCompile(`^[A-Z][A-Za-z0-9]*$`)
	codexFeaturePattern = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
)

// DefaultClaudeTools returns a copy of the default Claude tool list.
func DefaultClaudeTools() []string { return slices.Clone(defaultClaudeTools) }

// DefaultCodexDisable returns a copy of the default Codex features to disable.
func DefaultCodexDisable() []string { return slices.Clone(defaultCodexDisable) }

// EffectiveClaudeTools returns the role's configured list or the default.
func (c RunnerConfig) EffectiveClaudeTools(role ClaudeToolRole) []string {
	if t := c.Tools; t != nil && t.Claude != nil {
		list := t.Claude.Implement
		if role == ClaudeToolsReview {
			list = t.Claude.Review
		}
		if list != nil {
			return slices.Clone(*list)
		}
	}
	return DefaultClaudeTools()
}

// EffectiveCodexDisable returns runner.tools.codex_disable or the default.
// An explicitly empty list disables nothing.
func (c RunnerConfig) EffectiveCodexDisable() []string {
	if c.Tools != nil && c.Tools.CodexDisable != nil {
		return append([]string{}, *c.Tools.CodexDisable...)
	}
	return DefaultCodexDisable()
}

// EffectiveGlobalMCP reports whether global MCP servers stay available (default false).
func (c RunnerConfig) EffectiveGlobalMCP() bool {
	return c.Tools != nil && c.Tools.GlobalMCP != nil && *c.Tools.GlobalMCP
}

// EffectiveProjectMCP reports whether project-defined MCP servers are used (default false).
func (c RunnerConfig) EffectiveProjectMCP() bool {
	return c.Tools != nil && c.Tools.ProjectMCP != nil && *c.Tools.ProjectMCP
}

func (t *RunnerTools) validate() error {
	if t == nil {
		return nil
	}
	if t.Claude != nil {
		for _, role := range []ClaudeToolRole{ClaudeToolsImplement, ClaudeToolsReview} {
			list := t.Claude.Implement
			if role == ClaudeToolsReview {
				list = t.Claude.Review
			}
			if list == nil {
				continue
			}
			if len(*list) == 0 {
				return invalid(role.ConfigKey(), fmt.Errorf("must not be empty (remove the key to use the default)"))
			}
			if err := validateNameList(role.ConfigKey(), *list, claudeToolPattern, "tool name"); err != nil {
				return err
			}
		}
	}
	if t.CodexDisable != nil {
		if err := validateNameList("runner.tools.codex_disable", *t.CodexDisable, codexFeaturePattern, "feature name"); err != nil {
			return err
		}
	}
	return nil
}

func validateNameList(key string, list []string, pattern *regexp.Regexp, kind string) error {
	seen := make(map[string]bool, len(list))
	for i, name := range list {
		field := fmt.Sprintf("%s[%d]", key, i)
		if !pattern.MatchString(name) {
			return invalid(field, fmt.Errorf("invalid %s %q (want %s)", kind, name, pattern.String()))
		}
		if seen[name] {
			return invalid(field, fmt.Errorf("duplicate %s %q", kind, name))
		}
		seen[name] = true
	}
	return nil
}
