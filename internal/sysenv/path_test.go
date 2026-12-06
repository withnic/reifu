package sysenv

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
)

func TestSanitizeWindowsPath(t *testing.T) {
	cases := []struct {
		name        string
		input       string
		want        string
		wantChanged bool
	}{
		{
			name:        "unmatched-quote",
			input:       `C:\Windows\system32;C:\Program Files\GitHub CLI";C:\Users\me\bin`,
			want:        `C:\Windows\system32;C:\Program Files\GitHub CLI;C:\Users\me\bin`,
			wantChanged: true,
		},
		{
			name:        "balanced-quotes",
			input:       `C:\Windows\system32;"C:\Program Files\GitHub CLI";C:\Users\me\bin`,
			want:        `C:\Windows\system32;"C:\Program Files\GitHub CLI";C:\Users\me\bin`,
			wantChanged: false,
		},
		{
			name:        "no-quotes",
			input:       `C:\Windows\system32;C:\Users\me\bin`,
			want:        `C:\Windows\system32;C:\Users\me\bin`,
			wantChanged: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, changed := SanitizeWindowsPath(tc.input)
			if got != tc.want || changed != tc.wantChanged {
				t.Fatalf("SanitizeWindowsPath(%q) = (%q, %v), want (%q, %v)", tc.input, got, changed, tc.want, tc.wantChanged)
			}
		})
	}
}

func TestWindowsAgentFallbackCandidates(t *testing.T) {
	localAppData := filepath.Join("root", "Local")
	appData := filepath.Join("root", "Roaming")
	userProfile := filepath.Join("root", "User")

	if got, want := windowsAgentFallbackCandidates("agy", localAppData, appData, userProfile), []string{
		filepath.Join(localAppData, "agy", "bin", "agy.exe"),
	}; !slices.Equal(got, want) {
		t.Fatalf("agy candidates = %v, want %v", got, want)
	}
	if got, want := windowsAgentFallbackCandidates("claude", localAppData, appData, userProfile), []string{
		filepath.Join(userProfile, ".local", "bin", "claude.exe"),
		filepath.Join(appData, "npm", "claude.cmd"),
		filepath.Join(appData, "npm", "claude.exe"),
	}; !slices.Equal(got, want) {
		t.Fatalf("claude candidates = %v, want %v", got, want)
	}
	if got, want := windowsAgentFallbackCandidates("codex", localAppData, appData, userProfile), []string{
		filepath.Join(appData, "npm", "codex.cmd"),
		filepath.Join(appData, "npm", "codex.exe"),
	}; !slices.Equal(got, want) {
		t.Fatalf("codex candidates = %v, want %v", got, want)
	}
	if got, want := windowsAgentFallbackCandidates("gemini", localAppData, appData, userProfile), []string{
		filepath.Join(appData, "npm", "gemini.cmd"),
		filepath.Join(appData, "npm", "gemini.exe"),
	}; !slices.Equal(got, want) {
		t.Fatalf("gemini candidates = %v, want %v", got, want)
	}
	if got := windowsAgentFallbackCandidates("custom", localAppData, appData, userProfile); len(got) != 0 {
		t.Fatalf("custom candidates = %v, want empty", got)
	}
}

func TestFallbackAgentExecutable(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows-only fallback probe")
	}
	tmp := t.TempDir()
	localAppData := filepath.Join(tmp, "Local")
	appData := filepath.Join(tmp, "Roaming")
	userProfile := filepath.Join(tmp, "User")
	t.Setenv("LOCALAPPDATA", localAppData)
	t.Setenv("APPDATA", appData)
	t.Setenv("USERPROFILE", userProfile)

	agyPath := filepath.Join(localAppData, "agy", "bin", "agy.exe")
	if err := os.MkdirAll(filepath.Dir(agyPath), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(agyPath, []byte{}, 0644); err != nil {
		t.Fatal(err)
	}
	codexPath := filepath.Join(appData, "npm", "codex.cmd")
	if err := os.MkdirAll(filepath.Dir(codexPath), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(codexPath, []byte{}, 0644); err != nil {
		t.Fatal(err)
	}

	t.Setenv("PATH", "")
	if got, ok := FallbackAgentExecutable("agy"); ok || got != "" {
		t.Fatalf("empty PATH should suppress fallback, got (%q, %v)", got, ok)
	}

	t.Setenv("PATH", t.TempDir())
	if got, ok := FallbackAgentExecutable("agy"); !ok || got != agyPath {
		t.Fatalf("agy fallback = (%q, %v), want (%q, true)", got, ok, agyPath)
	}
	if got, ok := FallbackAgentExecutable("codex"); !ok || got != codexPath {
		t.Fatalf("codex fallback = (%q, %v), want (%q, true)", got, ok, codexPath)
	}
	if got, ok := FallbackAgentExecutable("gemini"); ok || got != "" {
		t.Fatalf("missing gemini fallback = (%q, %v), want (\"\", false)", got, ok)
	}
}
