//go:build windows

package sysenv

import (
	"os"
	"path/filepath"
)

// SanitizeProcessPath fixes unmatched quotes in the current process PATH on Windows
// so exec.LookPath does not stop at malformed entries.
func SanitizeProcessPath() {
	if cleaned, changed := SanitizeWindowsPath(os.Getenv("PATH")); changed {
		_ = os.Setenv("PATH", cleaned)
	}
}

// FallbackAgentExecutable probes standard Windows install directories for a
// built-in agent when PATH lookup fails. It preserves empty-PATH test isolation.
func FallbackAgentExecutable(name string) (string, bool) {
	if os.Getenv("PATH") == "" {
		return "", false
	}
	candidates := windowsAgentFallbackCandidates(
		name,
		os.Getenv("LOCALAPPDATA"),
		os.Getenv("APPDATA"),
		os.Getenv("USERPROFILE"),
	)
	for _, candidate := range candidates {
		info, err := os.Stat(candidate)
		if err != nil || info.IsDir() {
			continue
		}
		abs, err := filepath.Abs(candidate)
		if err != nil {
			continue
		}
		return abs, true
	}
	return "", false
}
