package runner

import (
	"strings"
	"testing"
)

func TestAgyCallerMessageWarnsOnlyWhenAnotherAIStartsAgyWithoutAnAPIKey(t *testing.T) {
	agy := AgentCommand{Name: "agy", Argv: []string{"agy", "--print={prompt}"}}
	customAgy := AgentCommand{Name: "fast", Argv: []string{`C:\tools\AGY.cmd`, "-p"}, IsCustom: true}
	claude := AgentCommand{Name: "claude", Argv: []string{"claude", "-p"}}
	env := func(vars map[string]string) func(string) string {
		return func(name string) string { return vars[name] }
	}

	cases := []struct {
		name   string
		vars   map[string]string
		agents []AgentCommand
		want   string // "" means no message
	}{
		{"claude code without a key", map[string]string{"CLAUDECODE": "1"}, []AgentCommand{agy}, "warning: Claude Code の中から agy"},
		{"codex as reviewer", map[string]string{"CODEX_THREAD_ID": "t"}, []AgentCommand{claude, agy}, "warning: Codex の中から agy"},
		{"gemini with a custom agy", map[string]string{"GEMINI_CLI": "1"}, []AgentCommand{customAgy}, "warning: Gemini CLI の中から agy"},
		{"api key", map[string]string{"CLAUDECODE": "1", "GEMINI_API_KEY": "k"}, []AgentCommand{agy}, "GEMINI_API_KEY があるので、agy は API キーで動きます"},
		{"agy runs agy", map[string]string{"CLAUDECODE": "1", "ANTIGRAVITY_CONVERSATION_ID": "c"}, []AgentCommand{agy}, ""},
		{"a person runs agy", map[string]string{}, []AgentCommand{agy}, ""},
		{"no agy", map[string]string{"CLAUDECODE": "1"}, []AgentCommand{claude, {}}, ""},
	}
	for _, tc := range cases {
		got := agyCallerMessage(env(tc.vars), tc.agents...)
		if tc.want == "" {
			if got != "" {
				t.Errorf("%s: unexpected message %q", tc.name, got)
			}
			continue
		}
		if !strings.Contains(got, tc.want) {
			t.Errorf("%s: %q lacks %q", tc.name, got, tc.want)
		}
		if strings.HasPrefix(tc.want, "warning:") && !strings.Contains(got, "規約") {
			t.Errorf("%s: warning lacks the reason: %q", tc.name, got)
		}
	}
}
