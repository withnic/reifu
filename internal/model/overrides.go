package model

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
)

// AgentAgy is the Antigravity CLI. It is not a sync target, but it can have
// overrides and instructions because the runner starts it.
const AgentAgy AgentName = "agy"

// OverrideAgents lists the agents that accept agents.overrides and
// docs/agents/<agent>.md, in a stable order.
var OverrideAgents = []AgentName{AgentClaude, AgentCodex, AgentGemini, AgentAgy}

// AgentOverride adds to or narrows the shared settings for one agent.
type AgentOverride struct {
	Permissions *OverridePermissions `json:"permissions,omitempty"`
	Sandbox     *OverrideSandbox     `json:"sandbox,omitempty"`
}

// OverridePermissions only adds rules, except for allow rules it removes.
// Shared deny rules cannot be removed.
type OverridePermissions struct {
	AddAllowCommands    []string `json:"add_allow_commands,omitempty"`
	AddDenyCommands     []string `json:"add_deny_commands,omitempty"`
	RemoveAllowCommands []string `json:"remove_allow_commands,omitempty"`
	AddDenyPaths        []string `json:"add_deny_paths,omitempty"`
}

// OverrideSandbox replaces the shared sandbox values that are set.
type OverrideSandbox struct {
	Mode          *SandboxMode `json:"mode,omitempty"`
	NetworkAccess *bool        `json:"network_access,omitempty"`
}

// UnmarshalJSON rejects unknown keys so a typo cannot silently drop a
// restriction.
func (o *AgentOverride) UnmarshalJSON(data []byte) error {
	type plain AgentOverride
	return strictUnmarshal(data, (*plain)(o))
}

func (p *OverridePermissions) UnmarshalJSON(data []byte) error {
	type plain OverridePermissions
	return strictUnmarshal(data, (*plain)(p))
}

func (s *OverrideSandbox) UnmarshalJSON(data []byte) error {
	type plain OverrideSandbox
	return strictUnmarshal(data, (*plain)(s))
}

func strictUnmarshal(data []byte, dst any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	return dec.Decode(dst)
}

// HasOverride reports whether agents.overrides changes anything for agent.
func (c ReifuConfig) HasOverride(agent AgentName) bool {
	o, ok := c.Agents.Overrides[agent]
	return ok && (o.Permissions != nil || o.Sandbox != nil)
}

// ForAgent returns the shared configuration with agents.overrides.<agent>
// applied. The receiver is not modified.
func (c ReifuConfig) ForAgent(agent AgentName) ReifuConfig {
	out := c.withOverride(agent)
	if agent != AgentAgy {
		out.Permissions.DenyCommands = appendMissing(out.Permissions.DenyCommands, c.agyGuardDenyCommands())
	}
	return out
}

func (c ReifuConfig) withOverride(agent AgentName) ReifuConfig {
	out := c
	out.Permissions = PermissionsModel{
		AllowCommands:       slices.Clone(c.Permissions.AllowCommands),
		StrictAllowCommands: slices.Clone(c.Permissions.StrictAllowCommands),
		DenyCommands:        slices.Clone(c.Permissions.DenyCommands),
		DenyPaths:           slices.Clone(c.Permissions.DenyPaths),
	}
	o, ok := c.Agents.Overrides[agent]
	if !ok {
		return out
	}
	if p := o.Permissions; p != nil {
		removed := func(command string) bool { return slices.Contains(p.RemoveAllowCommands, command) }
		out.Permissions.AllowCommands = slices.DeleteFunc(out.Permissions.AllowCommands, removed)
		out.Permissions.StrictAllowCommands = slices.DeleteFunc(out.Permissions.StrictAllowCommands, removed)
		out.Permissions.AllowCommands = appendMissing(out.Permissions.AllowCommands, p.AddAllowCommands)
		out.Permissions.DenyCommands = appendMissing(out.Permissions.DenyCommands, p.AddDenyCommands)
		out.Permissions.DenyPaths = appendMissing(out.Permissions.DenyPaths, p.AddDenyPaths)
	}
	if s := o.Sandbox; s != nil {
		if s.Mode != nil {
			out.Sandbox.Mode = *s.Mode
		}
		if s.NetworkAccess != nil {
			out.Sandbox.NetworkAccess = *s.NetworkAccess
		}
	}
	return out
}

// agyGuardCommands stops agents other than agy from running agy, directly or
// as a reifu run agent: Antigravity's terms forbid driving it from other AI
// tools on a personal sign-in (spec 021). Claude matches the inner "*", while
// Codex and Gemini match from the start, so the common flag forms are listed.
var agyGuardCommands = func() []string {
	commands := []string{"agy", "agy *", "agy.exe*", "agy.cmd*", "reifu run*agy*", "reifu run*antigravity*"}
	for _, name := range []string{"agy", "antigravity"} {
		for _, flag := range []string{"--implementer", "--reviewer"} {
			commands = append(commands, "reifu run "+flag+" "+name+"*", "reifu run "+flag+"="+name+"*")
		}
	}
	return commands
}()

// agyGuardDenyCommands also stops every reifu run when the default runner
// agents start agy.
func (c ReifuConfig) agyGuardDenyCommands() []string {
	commands := slices.Clone(agyGuardCommands)
	if c.runnerDefaultsToAgy() {
		commands = append(commands, "reifu run", "reifu run *")
	}
	return commands
}

func (c ReifuConfig) runnerDefaultsToAgy() bool {
	isAgy := func(name string) bool { return name == "agy" || name == "antigravity" }
	if isAgy(c.Runner.Implementer) || isAgy(c.Runner.Reviewer) {
		return true
	}
	for _, argv := range c.Runner.Agents {
		if len(argv) == 0 {
			continue
		}
		base := strings.ToLower(filepath.Base(strings.ReplaceAll(argv[0], "\\", "/")))
		if base == "agy" || base == "agy.exe" || base == "agy.cmd" {
			return true
		}
	}
	return false
}

func appendMissing(dst, items []string) []string {
	for _, item := range items {
		if !slices.Contains(dst, item) {
			dst = append(dst, item)
		}
	}
	return dst
}

func (c ReifuConfig) validateOverrides() error {
	for agent, o := range c.Agents.Overrides {
		field := "agents.overrides." + string(agent)
		if !slices.Contains(OverrideAgents, agent) {
			return invalid(field, fmt.Errorf("unknown agent %q", agent))
		}
		if p := o.Permissions; p != nil {
			lists := []struct {
				name   string
				values []string
			}{
				{"add_allow_commands", p.AddAllowCommands},
				{"add_deny_commands", p.AddDenyCommands},
				{"remove_allow_commands", p.RemoveAllowCommands},
				{"add_deny_paths", p.AddDenyPaths},
			}
			for _, list := range lists {
				for i, value := range list.values {
					name := fmt.Sprintf("%s.permissions.%s[%d]", field, list.name, i)
					if strings.TrimSpace(value) == "" {
						return invalid(name, fmt.Errorf("must not be empty"))
					}
					if strings.ContainsFunc(value, unicode.IsControl) {
						return invalid(name, fmt.Errorf("contains a control character"))
					}
				}
			}
		}
		if s := o.Sandbox; s != nil && s.Mode != nil {
			switch *s.Mode {
			case SandboxWorkspaceWrite, SandboxReadOnly, SandboxDangerFullAccess:
			default:
				return invalid(field+".sandbox.mode", fmt.Errorf("unknown mode %q", *s.Mode))
			}
		}
		effective := c.ForAgent(agent)
		if effective.Sandbox.Mode == SandboxDangerFullAccess && effective.Sandbox.ApprovalPolicy == ApprovalNever {
			return invalid(field+".sandbox.mode", fmt.Errorf("%q requires an approval policy other than %q", effective.Sandbox.Mode, ApprovalNever))
		}
	}
	return nil
}
