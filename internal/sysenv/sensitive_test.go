package sysenv

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// T2 (spec 042): the sensitive directories, with getenv, the OS and the user
// config directory replaced (the test process environment is not changed).
func TestAgentSensitiveDirs(t *testing.T) {
	home := t.TempDir()
	codexHome := filepath.Join(t.TempDir(), "codex-home")
	userConfig := filepath.Join(home, "AppConfig")
	binA, binB := filepath.Join(t.TempDir(), "bin"), filepath.Join(t.TempDir(), "tools")
	path := strings.Join([]string{binA, "", "relative" + string(filepath.Separator) + "bin", ".", binB}, string(os.PathListSeparator))
	getenv := func(env map[string]string) func(string) string {
		return func(name string) string { return env[name] }
	}
	configDir := func() (string, error) { return userConfig, nil }

	type entry struct{ path, label string }
	has := func(dirs []SensitiveDir, want entry) bool {
		return slices.ContainsFunc(dirs, func(d SensitiveDir) bool { return d.Path == want.path && d.Label == want.label })
	}
	common := []entry{
		{filepath.Join(home, ".claude"), "agent home"},
		{filepath.Join(home, ".gemini"), "agent home"},
		{filepath.Join(home, ".ssh"), "SSH config"},
		{filepath.Join(home, ".config"), "user config"},
		{userConfig, "user config"},
		{binA, "PATH entry"},
		{binB, "PATH entry"},
	}
	launch := entry{filepath.Join(home, "Library", "LaunchAgents"), "login items"}
	pwsh := []entry{
		{filepath.Join(home, "Documents", "PowerShell"), "PowerShell profile"},
		{filepath.Join(home, "Documents", "WindowsPowerShell"), "PowerShell profile"},
	}
	for _, tc := range []struct {
		goos      string
		env       map[string]string
		codex     string
		macOS, ps bool
	}{
		{goos: "linux", env: map[string]string{"PATH": path}, codex: filepath.Join(home, ".codex")},
		{goos: "darwin", env: map[string]string{"PATH": path}, codex: filepath.Join(home, ".codex"), macOS: true},
		{goos: "windows", env: map[string]string{"PATH": path, "CODEX_HOME": codexHome}, codex: codexHome, ps: true},
	} {
		t.Run(tc.goos, func(t *testing.T) {
			dirs := agentSensitiveDirs(tc.goos, home, getenv(tc.env), configDir)
			for _, want := range append(common, entry{tc.codex, "Codex home"}) {
				if !has(dirs, want) {
					t.Fatalf("missing %+v in %+v", want, dirs)
				}
			}
			if tc.env["CODEX_HOME"] != "" && has(dirs, entry{filepath.Join(home, ".codex"), "Codex home"}) {
				t.Fatalf("<home>/.codex listed although CODEX_HOME is set: %+v", dirs)
			}
			if has(dirs, launch) != tc.macOS {
				t.Fatalf("login items listed = %t on %s", !tc.macOS, tc.goos)
			}
			for _, p := range pwsh {
				if has(dirs, p) != tc.ps {
					t.Fatalf("PowerShell profile listed = %t on %s", !tc.ps, tc.goos)
				}
			}
			var pathEntries int
			for _, d := range dirs {
				if !filepath.IsAbs(d.Path) {
					t.Fatalf("relative entry %+v", d)
				}
				if strings.ContainsAny(d.Label, `/\`) {
					t.Fatalf("label carries a path separator: %q", d.Label)
				}
				if d.Label == "PATH entry" {
					pathEntries++
				}
			}
			if pathEntries != 2 {
				t.Fatalf("PATH entries = %d, want the 2 absolute ones: %+v", pathEntries, dirs)
			}
		})
	}

	t.Run("user config directory unavailable", func(t *testing.T) {
		dirs := agentSensitiveDirs("linux", home, getenv(nil), func() (string, error) { return "", errors.New("no config dir") })
		if has(dirs, entry{userConfig, "user config"}) || !has(dirs, entry{filepath.Join(home, ".config"), "user config"}) {
			t.Fatalf("dirs = %+v", dirs)
		}
	})
}
