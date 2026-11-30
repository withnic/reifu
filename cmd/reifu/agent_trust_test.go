package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/withnic/reifu/internal/agenttrust"
	"github.com/withnic/reifu/internal/model"
)

type trustCLIReport struct {
	Agents []agenttrust.Result `json:"agents"`
}

func TestAgentTrustCLI(t *testing.T) {
	root := t.TempDir()
	home := t.TempDir()
	t.Setenv("CODEX_HOME", filepath.Join(home, ".codex"))
	s := cliTest{t: t, root: root, workDir: root, homeDir: home}
	user := cliTest{t: t, root: home}
	s.write(".reifu.jsonc", `{"version":1,"project":{"preset":"minimal"},"agents":{"targets":["claude","codex","gemini"]}}`)
	if err := os.MkdirAll(filepath.Join(home, ".gemini", "antigravity-cli"), 0o755); err != nil {
		t.Fatal(err)
	}
	user.write(filepath.Join(".gemini", "settings.json"), `{"security":{"folderTrust":{"enabled":true}}}`)

	out, stderr := s.run(0, "trust", "--dry-run", "--json")
	var plan trustCLIReport
	parseCLIJSON(t, out, &plan)
	agents := []string{}
	for _, result := range plan.Agents {
		agents = append(agents, result.Agent)
		if result.Changed || result.Trust != "unknown" || result.Addition == "" || result.ConfigPath == "" || result.Error != "" {
			t.Errorf("dry run %s: %+v", result.Agent, result)
		}
	}
	if strings.Join(agents, ",") != "claude,codex,gemini,agy" || stderr != "" {
		t.Fatalf("dry run agents: %v stderr=%q", agents, stderr)
	}
	missing(t, filepath.Join(home, ".claude.json"))
	missing(t, filepath.Join(home, ".gemini", "trustedFolders.json"))

	out, _ = s.run(0, "trust", "--json")
	var created trustCLIReport
	parseCLIJSON(t, out, &created)
	for _, result := range created.Agents {
		if !result.Changed || result.Trust != "trusted" {
			t.Errorf("trust %s: %+v", result.Agent, result)
		}
	}
	out, _ = s.run(0, "status", "--json")
	var report model.StatusReport
	parseCLIJSON(t, out, &report)
	for _, agent := range []string{"claude", "codex", "gemini", "agy"} {
		if report.Trust[agent] != "trusted" {
			t.Fatalf("status trust: %s", out)
		}
	}
	out, _ = s.run(0, "status")
	contains(t, out, "Agent trust: claude=trusted, codex=trusted, gemini=trusted, agy=trusted")
	out, _ = s.run(0, "trust")
	if strings.Count(out, "信頼済みです") != 4 {
		t.Fatalf("second trust: %s", out)
	}

	folders := filepath.Join(".gemini", "trustedFolders.json")
	distrusted := strings.Replace(user.read(folders), "TRUST_FOLDER", "DO_NOT_TRUST", 1)
	user.write(folders, distrusted)
	user.remove(".claude.json")
	out, stderr = s.run(1, "trust", "--agent", "gemini,claude", "--json")
	var refused trustCLIReport
	parseCLIJSON(t, out, &refused)
	if len(refused.Agents) != 2 || refused.Agents[0].Trust != "untrusted" || !strings.Contains(refused.Agents[0].Error, "信頼しない") ||
		!refused.Agents[1].Changed || refused.Agents[1].Trust != "trusted" || user.read(folders) != distrusted {
		t.Fatalf("refusal: %s", out)
	}
	contains(t, stderr, "gemini:")
	s.run(1, "trust", "--agent", "cursor")

	user.write(filepath.Join(".gemini", "settings.json"), `{}`)
	out, _ = s.run(0, "trust", "--agent", "gemini")
	contains(t, out, "信頼の確認は要りません")
}

func TestAgentTrustRunCLI(t *testing.T) {
	s := phaseCLI(t)
	s.homeDir = t.TempDir()
	user := cliTest{t: t, root: s.homeDir}
	out, stderr := s.run(0, "run", "--stream-json", "--dry-run", "--implementer", "claude", "--reviewer", "checker")
	events := parseRunEvents(t, out)
	if len(events) != 2 || events[0].Type != model.EventRunStarted || events[0].Trust["claude"] != "unknown" ||
		events[1].Plan == nil || events[1].Plan.Trust["claude"] != "unknown" || events[1].Trust["claude"] != "unknown" {
		t.Fatalf("untrusted claude: %s", out)
	}
	contains(t, stderr, "claude がこのプロジェクトを信頼していません。`reifu trust` で登録できます")
	s.run(0, "trust", "--agent", "claude")
	if !strings.Contains(user.read(".claude.json"), "hasTrustDialogAccepted") {
		t.Fatal("claude trust was not written")
	}
	out, stderr = s.run(0, "run", "--stream-json", "--dry-run", "--implementer", "claude", "--reviewer", "checker")
	if parseRunEvents(t, out)[0].Trust["claude"] != "trusted" || strings.Contains(stderr, "信頼していません") {
		t.Fatalf("trusted claude: %s stderr=%q", out, stderr)
	}
	out, _ = s.run(0, "run", "--stream-json", "--dry-run")
	if strings.Contains(out, `"trust"`) {
		t.Fatalf("custom agents must not report trust: %s", out)
	}
}
