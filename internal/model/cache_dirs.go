package model

import (
	"fmt"
	"slices"
	"strings"
)

// CacheDirProbe is the fixed command reifu runs outside the agent sandboxes to
// find one language cache directory, and the variables it adds to the
// command's environment (spec 042 §2.1).
type CacheDirProbe struct {
	Command []string
	Env     []string
}

// CacheDirProbes is the fixed table of the names workflow.cache_dirs may use.
// The commands live in code so that .reifu.jsonc, which a workspace-write
// agent can edit, never selects a command run outside the sandbox.
var CacheDirProbes = map[string]CacheDirProbe{
	"GOCACHE":    {Command: []string{"go", "env", "GOCACHE"}, Env: []string{"GOTOOLCHAIN=local"}},
	"GOMODCACHE": {Command: []string{"go", "env", "GOMODCACHE"}, Env: []string{"GOTOOLCHAIN=local"}},
	"GOTMPDIR":   {Command: []string{"go", "env", "GOTMPDIR"}, Env: []string{"GOTOOLCHAIN=local"}},
}

// CacheDirNames returns the names of CacheDirProbes in sorted order.
func CacheDirNames() []string {
	names := make([]string, 0, len(CacheDirProbes))
	for name := range CacheDirProbes {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// validateCacheDirs checks workflow.cache_dirs: every name is in the table
// (case-sensitive) and appears once.
func (w WorkflowModel) validateCacheDirs() error {
	seen := make(map[string]struct{}, len(w.CacheDirs))
	for i, name := range w.CacheDirs {
		field := fmt.Sprintf("workflow.cache_dirs[%d]", i)
		if _, ok := CacheDirProbes[name]; !ok {
			return invalid(field, fmt.Errorf("unknown cache %q (known: %s)", name, strings.Join(CacheDirNames(), ", ")))
		}
		if _, dup := seen[name]; dup {
			return invalid(field, fmt.Errorf("duplicate cache %q", name))
		}
		seen[name] = struct{}{}
	}
	return nil
}
