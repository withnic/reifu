package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/withnic/reifu/internal/codextrust"
	"github.com/withnic/reifu/internal/model"
	"github.com/withnic/reifu/internal/template"
)

func TestMain(m *testing.M) {
	if log := os.Getenv(fakeUVLogEnv); log != "" && strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe") == "uv" {
		os.Exit(fakeUV(log))
	}
	if home := os.Getenv("REIFU_TEST_FAKE_CODEX_HOME"); home != "" && strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe") == "codex" {
		want := []string{"exec", "-s", "workspace-write", "-c", "sandbox_workspace_write.network_access=true", "-c", `approval_policy="on-request"`, "-"}
		if !slices.Equal(os.Args[1:], want) || os.Getenv("CODEX_HOME") != home {
			fmt.Fprintf(os.Stderr, "fake Codex got args %q and CODEX_HOME %q\n", os.Args[1:], os.Getenv("CODEX_HOME"))
			os.Exit(2)
		}
		os.Args = []string{os.Args[0], "-test.run=^TestPhaseAgentProcess$", "--", "implement", "agent"}
		os.Exit(m.Run())
	}
	if (os.Getenv("REIFU_CLI_TEST_AGENT") == "1" || os.Getenv("REIFU_TEST_FINISH_MODE") != "") && os.Getenv("CODEX_HOME") != "" {
		os.Exit(m.Run())
	}
	home, err := os.MkdirTemp("", "reifu-test-codex-")
	if err != nil {
		panic(err)
	}
	if err := os.Setenv("CODEX_HOME", home); err != nil {
		panic(err)
	}
	cache, err := os.MkdirTemp("", "reifu-test-cache-")
	if err != nil {
		panic(err)
	}
	testCacheDir = cache
	testHomeDir, err = os.MkdirTemp("", "reifu-test-home-")
	if err != nil {
		panic(err)
	}
	for _, name := range []string{"CLAUDE_CONFIG_DIR", "GEMINI_CLI_TRUSTED_FOLDERS_PATH"} {
		if err := os.Unsetenv(name); err != nil {
			panic(err)
		}
	}
	if err := os.Setenv("REIFU_TEST_CACHE_DIR", cache); err != nil {
		panic(err)
	}
	code := m.Run()
	for _, dir := range []string{cache, testHomeDir} {
		if err := os.RemoveAll(dir); err != nil {
			fmt.Fprintln(os.Stderr, err)
		}
	}
	if err := os.Remove(home); err != nil {
		fmt.Fprintln(os.Stderr, err)
		code = 1
	}
	os.Exit(code)
}

func TestCodexTrustCLI(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(t.TempDir(), "codex")
	t.Setenv("CODEX_HOME", home)
	s := cliTest{t: t, root: root, workDir: root}
	config := cliTest{t: t, root: home}
	path := filepath.Join(home, "config.toml")
	out, stderr := s.run(0, "codex", "trust", "--dry-run", "--json")
	var plan codextrust.Result
	parseCLIJSON(t, out, &plan)
	if plan.Trust != "unknown" || plan.Changed || plan.ConfigPath != path || plan.BackupPath != "" || stderr != "" {
		t.Fatalf("dry run: %+v, stderr=%q", plan, stderr)
	}
	contains(t, plan.Addition, "trust_level = \"trusted\"\n")
	missing(t, home)
	out, _ = s.run(0, "codex", "trust", root, "--json")
	var created codextrust.Result
	parseCLIJSON(t, out, &created)
	if created.Trust != "trusted" || !created.Changed || created.ConfigPath != path || created.BackupPath != "" || created.Addition != "" {
		t.Fatalf("create: %+v", created)
	}
	if config.read("config.toml") != plan.Addition {
		t.Fatal("new config differs from dry run")
	}
	const original = "# keep comment\r\n[ui]\r\ncolor = true"
	config.write("config.toml", original)
	config.write("config.toml.reifu-backup", "# obsolete")
	out, _ = s.run(0, "codex", "trust", "--dry-run")
	contains(t, out, path)
	if config.read("config.toml") != original || config.read("config.toml.reifu-backup") != "# obsolete" {
		t.Fatal("dry run changed the existing files")
	}
	out, stderr = s.run(0, "codex", "trust", "--json")
	var updated codextrust.Result
	parseCLIJSON(t, out, &updated)
	want := original + "\n" + plan.Addition
	if !updated.Changed || updated.Trust != "trusted" || updated.ConfigPath != path || updated.BackupPath != path+".reifu-backup" ||
		updated.Addition != "" || config.read("config.toml") != want || config.read("config.toml.reifu-backup") != original || stderr != "" {
		t.Fatalf("update: %+v, stderr=%q, config=%q", updated, stderr, config.read("config.toml"))
	}
	config.remove("config.toml.reifu-backup")
	out, _ = s.run(0, "codex", "trust")
	contains(t, out, "信頼済みです")
	missing(t, path+".reifu-backup")
	if config.read("config.toml") != want {
		t.Fatal("trusted config changed")
	}
	untrusted := strings.Replace(want, `"trusted"`, `"untrusted"`, 1)
	config.write("config.toml", untrusted)
	out, stderr = s.run(1, "codex", "trust", "--json")
	var refused codextrust.Result
	parseCLIJSON(t, out, &refused)
	if refused.Trust != "untrusted" || refused.Changed || refused.ConfigPath != path || config.read("config.toml") != untrusted {
		t.Fatalf("refusal: %+v, config=%q", refused, config.read("config.toml"))
	}
	contains(t, stderr, path)
	missing(t, path+".reifu-backup")
	s.write(".reifu.jsonc", `{"version":1,"project":{"preset":"minimal"},"agents":{"targets":["codex"]}}`)
	out, _ = s.run(0, "status", "--json")
	var report model.StatusReport
	parseCLIJSON(t, out, &report)
	if report.Codex == nil || report.Codex.Trust != "untrusted" {
		t.Fatalf("status: %s", out)
	}
	out, _ = s.run(0, "status")
	contains(t, out, "Codex trust: untrusted")
	s.write(".reifu.jsonc", `{"version":1,"project":{"preset":"minimal"},"agents":{"targets":["claude"]}}`)
	out, _ = s.run(0, "status", "--json")
	var fields map[string]any
	parseCLIJSON(t, out, &fields)
	if _, ok := fields["codex"]; ok {
		t.Fatalf("unexpected Codex status: %s", out)
	}
}

func TestCodexTrustRunCLI(t *testing.T) {
	s := phaseCLI(t)
	home := os.Getenv("CODEX_HOME")
	t.Setenv("REIFU_TEST_FAKE_CODEX_HOME", home)
	bin := t.TempDir()
	name := "codex"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, name), data, 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	var cfg model.ReifuConfig
	parseCLIJSON(t, s.read(".reifu.jsonc"), &cfg)
	cfg.Runner.Implementer = "codex"
	cfg.Sandbox.NetworkAccess = true
	cfg.Sandbox.ApprovalPolicy = model.ApprovalOnRequest
	encoded, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	s.write(".reifu.jsonc", string(encoded))
	const warning = "Codex はこのプロジェクトを信頼していないので"
	out, stderr := s.run(0, "run", "--stream-json", "--dry-run")
	events := parseRunEvents(t, out)
	if len(events) != 2 || events[0].Type != model.EventRunStarted || events[0].CodexTrust != "unknown" ||
		events[1].Type != model.EventRunPlan || events[1].CodexTrust != "unknown" || !strings.HasPrefix(stderr, warning) {
		t.Fatalf("dry run: %s stderr=%q", out, stderr)
	}
	out, stderr = s.run(0, "run", "--stream-json", "--phase", "01_first", "--no-review", "--no-commit", "--allow-dirty")
	events = parseRunEvents(t, out)
	if events[0].Type != model.EventRunStarted || events[0].CodexTrust != "unknown" ||
		events[len(events)-1].Type != model.EventRunCompleted || !strings.HasPrefix(stderr, warning) {
		t.Fatalf("Codex run: %s stderr=%q", out, stderr)
	}
	missing(t, filepath.Join(home, "config.toml"))
	out, stderr = s.run(0, "run", "--stream-json", "--dry-run", "--force", "--implementer", "builder")
	events = parseRunEvents(t, out)
	if len(events) != 1 || strings.Contains(out, "codex_trust") || stderr != "" {
		t.Fatalf("non-Codex run: %s stderr=%q", out, stderr)
	}
	s.run(0, "codex", "trust")
	out, stderr = s.run(0, "run", "--stream-json", "--dry-run", "--force", "--review", "--reviewer", "codex", "--implementer", "builder")
	events = parseRunEvents(t, out)
	if events[0].CodexTrust != "trusted" || stderr != "" {
		t.Fatalf("trusted reviewer: %s stderr=%q", out, stderr)
	}
	config := cliTest{t: t, root: home}
	config.write("config.toml", strings.Replace(config.read("config.toml"), strconv.Quote("trusted"), strconv.Quote("untrusted"), 1))
	out, stderr = s.run(0, "run", "--stream-json", "--dry-run")
	if parseRunEvents(t, out)[0].CodexTrust != "untrusted" {
		t.Fatalf("untrusted run: %s", out)
	}
	contains(t, stderr, "Codex の設定で直してください")
}

func TestBuiltinPresetsDenyCodexTrust(t *testing.T) {
	presets := template.Presets{Dir: t.TempDir()}
	list, err := presets.List()
	if err != nil {
		t.Fatal(err)
	}
	for _, preset := range list {
		_, cfg, err := presets.Load(preset.Name)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Contains(cfg.Permissions.DenyCommands, "reifu codex trust*") {
			t.Errorf("%s does not deny Codex trust", preset.Name)
		}
		if !slices.Contains(cfg.Permissions.DenyCommands, "reifu trust*") {
			t.Errorf("%s does not deny agent trust", preset.Name)
		}
	}
}
