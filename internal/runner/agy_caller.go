package runner

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// agyCallers are environment variables an AI agent sets for the commands it
// runs, so reifu can tell that one of them started this run (spec 021).
var agyCallers = []struct{ name, env string }{
	{"Claude Code", "CLAUDECODE"},
	{"Codex", "CODEX_THREAD_ID"},
	{"Codex", "CODEX_SANDBOX"},
	{"Codex", "CODEX_SANDBOX_NETWORK_DISABLED"},
	{"Gemini CLI", "GEMINI_CLI"},
}

// agySelfEnv marks commands that agy itself runs. agy may run agy.
var agySelfEnv = []string{"ANTIGRAVITY_CONVERSATION_ID", "ANTIGRAVITY_AGENT"}

// isAgyCommand reports whether the agent starts agy, built in or custom.
func isAgyCommand(a AgentCommand) bool {
	if a.Name == "agy" {
		return true
	}
	if len(a.Argv) == 0 {
		return false
	}
	base := strings.ToLower(filepath.Base(strings.ReplaceAll(a.Argv[0], `\`, "/")))
	return base == "agy" || base == "agy.exe" || base == "agy.cmd"
}

// agyCallerMessage returns what to tell the person when another AI agent
// starts a run that uses agy. It does not stop the run: with GEMINI_API_KEY
// agy uses the Gemini API, and without it agy uses the personal sign-in that
// Antigravity's terms do not allow other AI tools to drive.
func agyCallerMessage(getenv func(string) string, agents ...AgentCommand) string {
	usesAgy := false
	for _, a := range agents {
		usesAgy = usesAgy || (a.Name != "" && isAgyCommand(a))
	}
	if !usesAgy {
		return ""
	}
	for _, env := range agySelfEnv {
		if getenv(env) != "" {
			return ""
		}
	}
	caller := ""
	for _, c := range agyCallers {
		if getenv(c.env) != "" {
			caller = c.name
			break
		}
	}
	if caller == "" {
		return ""
	}
	if getenv("GEMINI_API_KEY") != "" {
		return fmt.Sprintf("%s の中から agy を動かします。GEMINI_API_KEY があるので、agy は API キーで動きます。", caller)
	}
	return fmt.Sprintf("warning: %s の中から agy を動かそうとしています。GEMINI_API_KEY がないので、agy は個人の Google ログインで動きます。Antigravity の規約は、ほかの AI から個人のログインで agy を動かすことを禁じています。人がターミナルや shikiban から始めるか、GEMINI_API_KEY を設定してください。", caller)
}

func (e *execution) checkAgyCaller() {
	getenv := e.Getenv
	if getenv == nil {
		getenv = os.Getenv
	}
	if message := agyCallerMessage(getenv, e.implementer, e.reviewer); message != "" {
		fmt.Fprintln(e.Diagnostics, message)
	}
}
