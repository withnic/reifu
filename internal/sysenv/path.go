package sysenv

import (
	"path/filepath"
	"strings"
)

// SanitizeWindowsPath strips stray double quotes from a Windows PATH string
// when an unmatched quote would make filepath.SplitList swallow trailing entries.
func SanitizeWindowsPath(raw string) (string, bool) {
	if strings.Count(raw, "\"")%2 == 0 {
		return raw, false
	}
	parts := strings.Split(raw, ";")
	for i, part := range parts {
		parts[i] = strings.ReplaceAll(part, "\"", "")
	}
	return strings.Join(parts, ";"), true
}

func windowsAgentFallbackCandidates(name, localAppData, appData, userProfile string) []string {
	switch name {
	case "agy":
		if localAppData == "" {
			return nil
		}
		return []string{filepath.Join(localAppData, "agy", "bin", "agy.exe")}
	case "claude":
		var candidates []string
		if userProfile != "" {
			candidates = append(candidates, filepath.Join(userProfile, ".local", "bin", "claude.exe"))
		}
		if appData != "" {
			candidates = append(candidates,
				filepath.Join(appData, "npm", "claude.cmd"),
				filepath.Join(appData, "npm", "claude.exe"),
			)
		}
		return candidates
	case "codex":
		if appData == "" {
			return nil
		}
		return []string{
			filepath.Join(appData, "npm", "codex.cmd"),
			filepath.Join(appData, "npm", "codex.exe"),
		}
	case "gemini":
		if appData == "" {
			return nil
		}
		return []string{
			filepath.Join(appData, "npm", "gemini.cmd"),
			filepath.Join(appData, "npm", "gemini.exe"),
		}
	default:
		return nil
	}
}
