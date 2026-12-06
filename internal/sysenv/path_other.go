//go:build !windows

package sysenv

// SanitizeProcessPath is a no-op outside Windows.
func SanitizeProcessPath() {}

// FallbackAgentExecutable is a no-op outside Windows.
func FallbackAgentExecutable(string) (string, bool) {
	return "", false
}
