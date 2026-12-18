package model

import (
	"fmt"
	"strings"
)

type WorktreeConfig struct {
	CopyFiles         []string `json:"copy_files,omitempty"`
	Trust             bool     `json:"trust,omitempty"`
	PostCreate        []string `json:"post_create,omitempty"`
	OpenCommand       []string `json:"open_command,omitempty"`
	ProtectedBranches []string `json:"protected_branches,omitempty"`
}

func (c WorktreeConfig) empty() bool {
	return len(c.CopyFiles) == 0 && !c.Trust && len(c.PostCreate) == 0 && len(c.OpenCommand) == 0 && len(c.ProtectedBranches) == 0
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
	for _, command := range []struct {
		key  string
		argv []string
	}{{"post_create", c.PostCreate}, {"open_command", c.OpenCommand}} {
		if len(command.argv) != 0 && strings.TrimSpace(command.argv[0]) == "" {
			return invalid("worktree."+command.key+"[0]", fmt.Errorf("must start with a command"))
		}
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
	DryRun        bool     `json:"dry_run"`
	Name          string   `json:"name"`
	Path          string   `json:"path"`
	Branch        string   `json:"branch"`
	CreatedBranch bool     `json:"created_branch"`
	CopiedFiles   []string `json:"copied_files"`
	SkippedFiles  []string `json:"skipped_files"`
	Linked        bool     `json:"linked"`
	Synced        bool     `json:"synced"`
	Trusted       bool     `json:"trusted"`
	HookCommand   []string `json:"hook_command"`
	HookRan       bool     `json:"hook_ran"`
	Opened        bool     `json:"opened"`
	StatusUpdated bool     `json:"status_updated,omitempty"`
	TrustErrors   []string `json:"trust_errors,omitempty"`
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
