package sysenv

import (
	"os"
	"path/filepath"
	"runtime"
)

// IsWindows reports whether reifu runs on Windows.
func IsWindows() bool { return runtime.GOOS == "windows" }

// CaseInsensitivePaths reports whether path comparisons ignore case on this
// OS (Windows and macOS file systems are case-insensitive by default).
func CaseInsensitivePaths() bool { return caseInsensitiveOS(runtime.GOOS) }

func caseInsensitiveOS(goos string) bool { return goos == "windows" || goos == "darwin" }

// SensitiveDir is a directory a sandboxed agent must never be allowed to
// write: writing there lets code run outside the sandbox later. Label is a
// fixed English phrase without the path, used in warnings (spec 042 §2.2).
type SensitiveDir struct {
	Path  string
	Label string
}

// AgentSensitiveDirs lists the directories an external writable directory
// must not overlap: the Codex home, the other agents' homes, SSH config, the
// user's config directories, the macOS login items, the Windows PowerShell
// profiles and every absolute PATH entry. getenv supplies CODEX_HOME and PATH.
func AgentSensitiveDirs(home string, getenv func(string) string) []SensitiveDir {
	return agentSensitiveDirs(runtime.GOOS, home, getenv, os.UserConfigDir)
}

func agentSensitiveDirs(goos, home string, getenv func(string) string, userConfigDir func() (string, error)) []SensitiveDir {
	var dirs []SensitiveDir
	add := func(path, label string) {
		if path == "" || !filepath.IsAbs(path) {
			return
		}
		dirs = append(dirs, SensitiveDir{Path: filepath.Clean(path), Label: label})
	}
	join := func(parts ...string) string {
		if home == "" {
			return ""
		}
		return filepath.Join(append([]string{home}, parts...)...)
	}
	// Same as codextrust.DefaultStore: CODEX_HOME, else <home>/.codex.
	if codexHome := getenv("CODEX_HOME"); codexHome != "" {
		if abs, err := filepath.Abs(codexHome); err == nil {
			add(abs, "Codex home")
		}
	} else {
		add(join(".codex"), "Codex home")
	}
	add(join(".claude"), "agent home")
	add(join(".gemini"), "agent home")
	add(join(".ssh"), "SSH config")
	add(join(".config"), "user config")
	if dir, err := userConfigDir(); err == nil {
		add(dir, "user config")
	}
	switch goos {
	case "darwin":
		add(join("Library", "LaunchAgents"), "login items")
	case "windows":
		add(join("Documents", "PowerShell"), "PowerShell profile")
		add(join("Documents", "WindowsPowerShell"), "PowerShell profile")
	}
	// Relative and empty entries are skipped: exec.LookPath refuses them
	// with exec.ErrDot, so they never supply an executable.
	for _, entry := range filepath.SplitList(getenv("PATH")) {
		add(entry, "PATH entry")
	}
	return dirs
}
