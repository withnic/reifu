package model

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"unicode"
)

// CommandList holds one or more commands (each represented as argv).
// In JSON, it accepts null, [], a single command ["cmd", "arg"], or a list of
// commands [["cmd1"], ["cmd2", "arg"]].
type CommandList [][]string

func (l *CommandList) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*l = nil
		return nil
	}
	if trimmed[0] != '[' {
		return fmt.Errorf("expected command array, got %s", string(trimmed))
	}
	var raw []json.RawMessage
	if err := json.Unmarshal(trimmed, &raw); err != nil {
		return err
	}
	if len(raw) == 0 {
		*l = CommandList{}
		return nil
	}
	first := bytes.TrimSpace(raw[0])
	if len(first) > 0 && first[0] == '"' {
		var single []string
		if err := json.Unmarshal(trimmed, &single); err != nil {
			return err
		}
		*l = CommandList{single}
		return nil
	}
	var multi [][]string
	if err := json.Unmarshal(trimmed, &multi); err != nil {
		return err
	}
	*l = CommandList(multi)
	return nil
}

func (l CommandList) MarshalJSON() ([]byte, error) {
	if l == nil {
		return []byte("null"), nil
	}
	if len(l) == 1 {
		return json.Marshal(l[0])
	}
	return json.Marshal([][]string(l))
}

func (l CommandList) Validate(field string) error {
	for i, cmd := range l {
		if len(cmd) == 0 || strings.TrimSpace(cmd[0]) == "" {
			return invalid(fmt.Sprintf("%s[%d]", field, i), fmt.Errorf("must start with a command"))
		}
		for j, arg := range cmd {
			if strings.ContainsFunc(arg, unicode.IsControl) {
				return invalid(fmt.Sprintf("%s[%d][%d]", field, i, j), fmt.Errorf("contains a control character"))
			}
		}
	}
	return nil
}

type WorktreeConfig struct {
	CopyFiles         []string    `json:"copy_files,omitempty"`
	Trust             bool        `json:"trust,omitempty"`
	ApproveGate       bool        `json:"approve_gate,omitempty"`
	PostCreate        CommandList `json:"post_create,omitempty"`
	OpenCommand       []string    `json:"open_command,omitempty"`
	ProtectedBranches []string    `json:"protected_branches,omitempty"`
}

func (c WorktreeConfig) empty() bool {
	return len(c.CopyFiles) == 0 && !c.Trust && !c.ApproveGate && len(c.PostCreate) == 0 && len(c.OpenCommand) == 0 && len(c.ProtectedBranches) == 0
}

// EffectiveProtectedBranches returns configured protected branches, or the
// default set ("main", "master") when worktree.protected_branches is unset.
func (c WorktreeConfig) EffectiveProtectedBranches() []string {
	if len(c.ProtectedBranches) > 0 {
		return c.ProtectedBranches
	}
	return []string{"main", "master"}
}

func (c WorktreeConfig) Validate() error {
	for i, name := range c.CopyFiles {
		valid := validRelativePath(name)
		for _, component := range strings.Split(normalizeLinkTargetKey(name), "/") {
			if component == ".git" || component == ".bare" {
				valid = false
			}
		}
		if !valid {
			return invalid(fmt.Sprintf("worktree.copy_files[%d]", i), fmt.Errorf("invalid relative file path %q", name))
		}
	}
	if err := c.PostCreate.Validate("worktree.post_create"); err != nil {
		return err
	}
	if len(c.OpenCommand) != 0 && strings.TrimSpace(c.OpenCommand[0]) == "" {
		return invalid("worktree.open_command[0]", fmt.Errorf("must start with a command"))
	}
	for i, branch := range c.ProtectedBranches {
		if strings.TrimSpace(branch) == "" {
			return invalid(fmt.Sprintf("worktree.protected_branches[%d]", i), fmt.Errorf("branch name must not be empty"))
		}
	}
	return nil
}

type WorktreeEntry struct {
	Name     string `json:"name"`
	Path     string `json:"path"`
	Head     string `json:"head"`
	Branch   string `json:"branch"`
	Bare     bool   `json:"bare"`
	Detached bool   `json:"detached"`
	Locked   bool   `json:"locked"`
	Prunable bool   `json:"prunable"`
}

type WorktreeAddResult struct {
	DryRun           bool       `json:"dry_run"`
	Name             string     `json:"name"`
	Path             string     `json:"path"`
	Branch           string     `json:"branch"`
	CreatedBranch    bool       `json:"created_branch"`
	CopiedFiles      []string   `json:"copied_files"`
	SkippedFiles     []string   `json:"skipped_files"`
	Linked           bool       `json:"linked"`
	Synced           bool       `json:"synced"`
	Trusted          bool       `json:"trusted"`
	GateApproved     bool       `json:"gate_approved,omitempty"`
	GateApproveError string     `json:"gate_approve_error,omitempty"`
	HookCommand      []string   `json:"hook_command"`
	HookCommands     [][]string `json:"hook_commands,omitempty"`
	HookRan          bool       `json:"hook_ran"`
	Opened           bool       `json:"opened"`
	StatusUpdated    bool       `json:"status_updated,omitempty"`
	TrustErrors      []string   `json:"trust_errors,omitempty"`
}

type WorktreeRemoveResult struct {
	DryRun        bool   `json:"dry_run"`
	Name          string `json:"name"`
	Path          string `json:"path"`
	Branch        string `json:"branch"`
	BranchDeleted bool   `json:"branch_deleted"`
	StatusUpdated bool   `json:"status_updated,omitempty"`
}

type WorktreeOpenResult struct {
	DryRun  bool     `json:"dry_run"`
	Name    string   `json:"name"`
	Path    string   `json:"path"`
	Command []string `json:"command"`
}

type WorktreeSyncRootResult struct {
	DryRun         bool     `json:"dry_run"`
	BareRoot       string   `json:"bare_root"`
	SourceWorktree string   `json:"source_worktree"`
	WrittenFiles   []string `json:"written_files"`
	CreatedDirs    []string `json:"created_dirs,omitempty"`
	LinkedSkills   []string `json:"linked_skills"`
}
