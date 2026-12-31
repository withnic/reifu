package main

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/withnic/reifu/internal/jsonc"
	"github.com/withnic/reifu/internal/model"
	"github.com/withnic/reifu/internal/template"
)

const (
	presetMasterPath = ".reifu.jsonc"
	presetBackupPath = ".reifu.jsonc.bak"
	presetOverview   = "docs/design/01_project_overview.md"
)

func newMinimalPresetProject(t *testing.T) cliTest {
	t.Helper()
	parent := t.TempDir()
	root := filepath.Join(parent, "project")
	s := cliTest{t: t, root: root, workDir: parent, homeDir: parent, presets: t.TempDir()}
	t.Setenv("CODEX_HOME", t.TempDir())
	s.run(0, "new", root, "--preset", "minimal", "--agents", "codex,claude")
	s.workDir = root
	return s
}

func presetSnapshot(t *testing.T, root string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		if err == nil {
			files[filepath.ToSlash(rel)] = string(data)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func presetConfig(t *testing.T, data string) model.ReifuConfig {
	t.Helper()
	var cfg model.ReifuConfig
	if err := jsonc.Unmarshal([]byte(data), &cfg); err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestPresetApply(t *testing.T) {
	s := newMinimalPresetProject(t)
	s.run(0, "sandbox", "network", "off", "--json")
	master := strings.Replace(s.read(presetMasterPath), `"allow_commands": ["*"]`, `"allow_commands": ["reifu status"]`, 1)
	master = strings.Replace(master, `"deny_commands": [`, `"deny_commands": ["custom-deny*",`, 1)
	master = strings.Replace(master, `"deny_paths": [`, `"future_permission": 9007199254740993, "deny_paths": ["private/",`, 1)
	const defaults = `"runner": {"agent":"codex","reviewer":"codex"},`
	contains(t, master, defaults)
	master = strings.Replace(master, defaults, `"runner": {"implementer":"gemini"},`, 1)
	master = strings.Replace(master, `"version": 1,`, `"version": 1, "scan":{"allow":[{"rule":"email","path":"docs/design/*.md"}]}, "extension":{"value":true},`, 1)
	s.write(presetMasterPath, master)
	s.run(0, "sync", "--json")
	master = s.read(presetMasterPath)
	current := presetConfig(t, master)
	if current.Sandbox.NetworkAccess || len(current.Scan.Allow) == 0 || current.Runner.Implementer != "gemini" ||
		!slices.Equal(current.Agents.Targets, []model.AgentName{model.AgentCodex, model.AgentClaude}) {
		t.Fatalf("unexpected test configuration: %+v", current)
	}

	// Spec 032: the section lives in CORE.md; the entry files are not touched.
	agents := s.read("CORE.md")
	prefix, _, found := strings.Cut(agents, "## Development commands")
	if !found {
		t.Fatal("starter CORE.md has no Development commands section")
	}
	const prefixNote = "// customized\r\n"
	commandsStart := len(prefix)
	prefix = prefixNote + prefix
	const suffix = "## Project notes\r\n\r\nKeep these bytes.\r\n"
	s.write("CORE.md", prefix+agents[commandsStart:]+suffix)
	ignore := strings.ReplaceAll(s.read(".gitignore"), presetBackupPath+"\n", "") +
		"dist/\nlocal-note\n# Preset-specific ignores (ts-electron)\n# keep this comment\n"
	s.write(".gitignore", ignore)
	s.write("prompts/README.md", "# My custom guide\n")
	before := presetSnapshot(t, s.root)
	out, _ := s.run(0, "help")
	contains(t, out, "apply <name> [dir]")
	out, _ = s.run(0, "preset", "apply", "ts-electron", s.root, "--dry-run")
	contains(t, out, "project.preset")
	contains(t, out, "hooks")
	contains(t, out, "Would write .reifu.jsonc")
	out, _ = s.run(0, "preset", "apply", "--dry-run", "ts-electron", "--json")
	var preview struct {
		Files   []string
		Keys    []string
		Changed bool
		Synced  bool
	}
	parseCLIJSON(t, out, &preview)
	if !preview.Changed || preview.Synced || !slices.Contains(preview.Files, presetBackupPath) ||
		!slices.Contains(preview.Files, "docs/agents/codex.md") || !slices.Contains(preview.Files, "CORE.md") ||
		slices.Contains(preview.Files, "AGENTS.md") || slices.Contains(preview.Files, "docs/agents/agy.md") ||
		!slices.Equal(preview.Keys, []string{"agents.overrides", "project.preset", "permissions.allow_commands", "permissions.strict_allow_commands", "hooks", "workflow"}) {
		t.Fatalf("dry-run report = %s", out)
	}
	if !reflect.DeepEqual(before, presetSnapshot(t, s.root)) {
		t.Fatal("dry-run changed project files")
	}

	out, stderr := s.run(0, "preset", "apply", "ts-electron", "--json")
	var report map[string]json.RawMessage
	parseCLIJSON(t, out, &report)
	for key, want := range map[string]string{
		"preset": `"ts-electron"`, "previous": `"minimal"`, "changed": "true", "synced": "true",
		"skipped": `["prompts/README.md"]`, "backup_path": `".reifu.jsonc.bak"`,
	} {
		if string(report[key]) != want {
			t.Fatalf("report[%q] = %s, want %s", key, report[key], want)
		}
	}
	var files []string
	if err := json.Unmarshal(report["files"], &files); err != nil {
		t.Fatal(err)
	}
	if stderr != "" || len(report) != 7 || !slices.Equal(files, preview.Files) {
		t.Fatalf("apply report = %s, preview = %+v, stderr = %q", out, preview, stderr)
	}
	if s.read(presetBackupPath) != master {
		t.Fatal("backup does not match original master byte for byte")
	}
	_, target, err := (template.Presets{Dir: s.presets}).Load("ts-electron")
	if err != nil {
		t.Fatal(err)
	}
	current.Project.Preset = target.Project.Preset
	current.Permissions.AllowCommands = target.Permissions.AllowCommands
	current.Permissions.StrictAllowCommands = target.Permissions.StrictAllowCommands
	for _, rule := range target.Permissions.DenyCommands {
		if !slices.Contains(current.Permissions.DenyCommands, rule) {
			current.Permissions.DenyCommands = append(current.Permissions.DenyCommands, rule)
		}
	}
	current.Hooks, current.Workflow = target.Hooks, target.Workflow
	// The preset's agent overrides are added for agents that have none.
	current.Agents.Overrides = target.Agents.Overrides
	updatedMaster := s.read(presetMasterPath)
	if got := presetConfig(t, updatedMaster); !reflect.DeepEqual(got, current) {
		t.Fatalf("updated config = %+v, want %+v", got, current)
	}
	contains(t, updatedMaster, `"future_permission": 9007199254740993`)
	contains(t, updatedMaster, `"extension": {`)
	contains(t, updatedMaster, `"value": true`)

	rendered, err := template.Render(current, true)
	if err != nil {
		t.Fatal(err)
	}
	_, commands, _ := strings.Cut(string(rendered["CORE.md"]), "## Development commands")
	if strings.Count(s.read("CORE.md"), "## 5. コードのコメント") != 1 {
		t.Fatal("expected one comment rules section after preset apply")
	}
	if got, want := s.read("CORE.md"), prefix+"## Development commands"+strings.TrimRight(commands, "\n")+"\n\n"+suffix; got != want {
		t.Fatalf("CORE.md = %q, want %q", got, want)
	}
	for _, entry := range []string{"CLAUDE.md", "AGENTS.md", "GEMINI.md", "docs/agents/agy.md"} {
		if s.read(entry) != before[entry] {
			t.Fatalf("preset apply changed %s", entry)
		}
	}
	wantIgnore := strings.Replace(ignore, "# Preset-specific ignores (ts-electron)\n",
		"# Preset-specific ignores (ts-electron)\nnode_modules/\nout/\nrelease/\ncoverage/\n", 1) + presetBackupPath + "\n"
	if got := s.read(".gitignore"); got != wantIgnore {
		t.Fatalf(".gitignore = %q, want %q", got, wantIgnore)
	}
	if s.read("prompts/add_feature.md") != string(rendered["prompts/add_feature.md"]) ||
		s.read("prompts/README.md") != before["prompts/README.md"] ||
		s.read("prompts/phase0.md") != before["prompts/phase0.md"] {
		t.Fatal("unexpected prompt changes")
	}
	contains(t, s.read(".codex/config.toml"), "network_access = false")
	contains(t, s.read(".claude/settings.json"), "reifu hook verify")
	if s.read(".reifu.state.json") == before[".reifu.state.json"] {
		t.Fatal("sync did not update baseline")
	}
	s.run(0, "status", "--quiet")
}

func TestPresetApplySpecReview(t *testing.T) {
	const review = "prompts/spec_review.md"
	t.Run("refresh generated prompt", func(t *testing.T) {
		s := newMinimalPresetProject(t)
		contains(t, s.read(review), "30m")
		s.run(0, "preset", "apply", "ts-electron")
		contains(t, s.read(review), "60m")
	})
	t.Run("preserve project additions", func(t *testing.T) {
		s := newMinimalPresetProject(t)
		custom := s.read(review) + "\n- Check deployment compatibility.\n"
		s.write(review, custom)
		out, _ := s.run(0, "preset", "apply", "ts-electron", "--json")
		contains(t, out, `"skipped":["prompts/spec_review.md"]`)
		if got := s.read(review); got != custom {
			t.Fatalf("preset apply replaced the customized prompt: %q", got)
		}
	})
}

func TestPresetApplyNeonSpecialist(t *testing.T) {
	const subagent = ".agents/agents/neon-specialist.md"
	t.Run("ignored when not opted in", func(t *testing.T) {
		s := newMinimalPresetProject(t)
		out, _ := s.run(0, "preset", "apply", "go-cli", "--json")
		if strings.Contains(out, subagent) {
			t.Fatalf("preset apply should ignore opt-in subagent when absent: %s", out)
		}
		if _, err := os.Stat(filepath.Join(s.root, filepath.FromSlash(subagent))); !os.IsNotExist(err) {
			t.Fatalf("preset apply should not create %s when not opted in", subagent)
		}
	})
	t.Run("refresh generated subagent language after opt-in", func(t *testing.T) {
		s := newMinimalPresetProject(t)
		s.run(0, "subagent", "init")
		contains(t, s.read(subagent), "対象プロジェクトの")
		s.run(0, "preset", "apply", "go-cli")
		got := s.read(subagent)
		contains(t, got, "model: pro")
		contains(t, got, "Go における")
		contains(t, got, "go test -race")
		contains(t, s.read("CORE.md"), "go test -race")
	})
	t.Run("preserve customized subagent", func(t *testing.T) {
		s := newMinimalPresetProject(t)
		s.run(0, "subagent", "init")
		custom := s.read(subagent) + "\n- Custom local rule.\n"
		s.write(subagent, custom)
		out, _ := s.run(0, "preset", "apply", "ts-electron", "--json")
		contains(t, out, `"skipped":[".agents/agents/neon-specialist.md"]`)
		if got := s.read(subagent); got != custom {
			t.Fatalf("preset apply replaced the customized subagent: %q", got)
		}
	})
}

func TestPresetApplyNoWrites(t *testing.T) {
	for _, tc := range []struct {
		name        string
		preset      string
		code        model.ExitCode
		breakMaster func(cliTest)
	}{
		{name: "same", preset: "minimal", code: 0},
		{name: "unknown", preset: "not-a-preset", code: 1},
		{name: "missing", preset: "ts-electron", code: 1, breakMaster: func(s cliTest) { s.remove(presetMasterPath) }},
		{name: "invalid syntax", preset: "ts-electron", code: 1, breakMaster: func(s cliTest) { s.write(presetMasterPath, "{") }},
		{name: "invalid schema", preset: "ts-electron", code: 1, breakMaster: func(s cliTest) { s.write(presetMasterPath, `{"version":2,"project":{"preset":"minimal"}}`) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newMinimalPresetProject(t)
			if tc.breakMaster != nil {
				tc.breakMaster(s)
			}
			before := presetSnapshot(t, s.root)
			out, _ := s.run(tc.code, "preset", "apply", tc.preset)
			if tc.code == 0 {
				contains(t, out, "すでに minimal です")
			}
			if !reflect.DeepEqual(before, presetSnapshot(t, s.root)) {
				t.Fatal("apply changed project files")
			}
		})
	}
}

func TestPresetApplySkippedFilesAndDrift(t *testing.T) {
	s := newMinimalPresetProject(t)
	const agents = "# Local instructions\n\nKeep this file.\n"
	const custom = "# Custom feature prompt\n"
	s.write("CORE.md", agents)
	s.write("prompts/add_feature.md", custom)
	s.write(presetBackupPath, "older backup\n")
	before := s.read(presetMasterPath)
	const codex = ".codex/config.toml"
	drifted := strings.Replace(s.read(codex), "network_access = true", "network_access = false", 1)
	s.write(codex, drifted)
	out, diagnostic := s.run(2, "preset", "apply", "ts-electron", "--json")
	contains(t, diagnostic, "CONFLICT")
	contains(t, out, `"changed":true`)
	contains(t, out, `"synced":false`)
	contains(t, out, `"skipped":["CORE.md","prompts/add_feature.md"]`)
	_, syncDiagnostic := s.run(2, "sync", "--json")
	if diagnostic != syncDiagnostic || s.read(codex) != drifted {
		t.Fatalf("apply stderr = %q, sync stderr = %q", diagnostic, syncDiagnostic)
	}
	if s.read("CORE.md") != agents || s.read("prompts/add_feature.md") != custom || s.read(presetBackupPath) != before {
		t.Fatal("skipped files changed or backup was not replaced")
	}
	contains(t, s.read(presetMasterPath), `"preset": "ts-electron"`)
	contains(t, s.read(".gitignore"), "# Preset-specific ignores (ts-electron)\nnode_modules/")
	_, warnings := s.run(0, "preset", "apply", "go-cli", "--dry-run")
	contains(t, warnings, "Development commands")
	contains(t, warnings, "prompts/add_feature.md")
}

func TestPresetApplyCustom(t *testing.T) {
	s := newMinimalPresetProject(t)
	s.run(0, "preset", "export", "ts-electron", "--out", s.presets)
	source := filepath.Join(s.presets, "ts-electron.jsonc")
	if err := os.Rename(source, filepath.Join(s.presets, "desktop-local.jsonc")); err != nil {
		t.Fatal(err)
	}
	s.run(0, "preset", "apply", "desktop-local")
	contains(t, s.read(presetMasterPath), `"preset": "desktop-local"`)
	contains(t, s.read("prompts/add_feature.md"), "desktop-local")
}

func TestStatusRecommendedPreset(t *testing.T) {
	s := newMinimalPresetProject(t)
	const recommendation = "Phase 0 で勧めたプリセット"
	for _, tc := range []struct{ marker, want string }{
		{marker: ""},
		{marker: "<!-- reifu:preset=ts-electron -->\n<!-- reifu:preset=go-cli -->", want: "ts-electron"},
		{marker: "<!-- reifu:preset=Go_CLI -->\n<!-- reifu:preset=go-cli -->"},
		{marker: "<!-- reifu:preset=../go-cli -->"},
		{marker: "<!-- reifu:preset= -->"},
		{marker: "<!-- reifu:preset=local-42 -->", want: "local-42"},
		{marker: "<!-- reifu:preset=minimal -->", want: "minimal"},
	} {
		s.write(presetOverview, "# Project overview\n"+tc.marker+"\n")
		out, _ := s.run(0, "status", "--json")
		var report map[string]json.RawMessage
		parseCLIJSON(t, out, &report)
		raw, exists := report["recommended_preset"]
		if tc.want == "" && exists || tc.want != "" && string(raw) != `"`+tc.want+`"` {
			t.Fatalf("status for %q = %s, want recommendation %q", tc.marker, out, tc.want)
		}
		out, _ = s.run(0, "status")
		if tc.want != "" && tc.want != "minimal" {
			contains(t, out, recommendation+": "+tc.want)
			contains(t, out, "reifu preset apply "+tc.want)
		} else if strings.Contains(out, recommendation) {
			t.Fatalf("unexpected recommendation for %q: %s", tc.marker, out)
		}
	}
}

// newLegacyPresetProject makes a minimal project in the AGENTS.md hard-link
// layout used before spec 032.
func newLegacyPresetProject(t *testing.T) cliTest {
	t.Helper()
	s := newMinimalPresetProject(t)
	s.legacyLayout()
	s.run(0, "link")
	s.run(0, "sync")
	return s
}

func TestPresetApplyLegacyLayout(t *testing.T) {
	s := newLegacyPresetProject(t)
	before := s.read("AGENTS.md")
	contains(t, before, "## Development commands")
	contains(t, before, "reifu sync --create")
	out, _ := s.run(0, "preset", "apply", "ts-electron", "--dry-run", "--json")
	var preview struct{ Files []string }
	parseCLIJSON(t, out, &preview)
	for _, file := range []string{"AGENTS.md", "CLAUDE.md", "GEMINI.md", "docs/agents/codex.md"} {
		if !slices.Contains(preview.Files, file) {
			t.Fatalf("dry-run files miss %s: %s", file, out)
		}
	}
	if slices.Contains(preview.Files, "CORE.md") || slices.Contains(preview.Files, "docs/agents/agy.md") {
		t.Fatalf("dry-run files = %s", out)
	}
	s.run(0, "preset", "apply", "ts-electron")
	agents := s.read("AGENTS.md")
	// The new section comes from the rendered CORE.md and is not dropped.
	contains(t, agents, "## Development commands")
	contains(t, agents, "- Package — `npm run package`")
	if strings.Contains(agents, "reifu sync --create") {
		t.Fatalf("AGENTS.md kept the old section:\n%s", agents)
	}
	for _, target := range []string{"CLAUDE.md", "GEMINI.md"} {
		if !sameFile(t, filepath.Join(s.root, target), filepath.Join(s.root, "AGENTS.md")) {
			t.Fatalf("%s is no longer linked to AGENTS.md", target)
		}
	}
	missing(t, filepath.Join(s.root, "CORE.md"))
	missing(t, filepath.Join(s.root, "docs", "agents", "agy.md"))
	contains(t, s.read("docs/agents/codex.md"), "npm run test:e2e")
	s.run(0, "link", "--check")
	s.run(0, "status", "--quiet")
}

func TestPresetApplyDevelopmentSectionTarget(t *testing.T) {
	t.Run("previous comment and ADR layout", func(t *testing.T) {
		s := newMinimalPresetProject(t)
		_, oldCore := markdownSection(s.read("CORE.md"), "5. コードのコメント")
		s.write("CORE.md", oldCore)
		s.remove(adrReadme)
		var oldPrompt []string
		for _, line := range strings.Split(s.read("prompts/add_feature.md"), "\n") {
			if !strings.HasPrefix(line, "3. 判断（") {
				oldPrompt = append(oldPrompt, line)
			}
		}
		previous := strings.Join(oldPrompt, "\n")
		s.write("prompts/add_feature.md", previous)
		s.run(0, "preset", "apply", "go-cli")
		if strings.Contains(s.read("CORE.md"), "## 5. コードのコメント") || s.read("prompts/add_feature.md") != previous {
			t.Fatal("preset apply overwrote the legacy rules or prompt")
		}
		contains(t, s.read("CORE.md"), "go test ./...")
		missing(t, filepath.Join(s.root, adrReadme))
	})
	t.Run("AGENTS.md when CORE.md has no section", func(t *testing.T) {
		s := newMinimalPresetProject(t)
		const core = "# CORE.md — project\n\nNo commands here.\n"
		agents := s.read("AGENTS.md") + "\n## Development commands\n\n- Old — `old`\n"
		s.write("CORE.md", core)
		s.write("AGENTS.md", agents)
		out, _ := s.run(0, "preset", "apply", "go-cli", "--json")
		contains(t, out, `"skipped":[]`)
		if s.read("CORE.md") != core {
			t.Fatal("CORE.md without the section changed")
		}
		got := s.read("AGENTS.md")
		contains(t, got, "go test ./...")
		if strings.Contains(got, "`old`") {
			t.Fatalf("AGENTS.md kept the old section:\n%s", got)
		}
	})
	t.Run("skip without a section", func(t *testing.T) {
		s := newMinimalPresetProject(t)
		const core = "# CORE.md — project\n"
		s.write("CORE.md", core)
		before := s.read("AGENTS.md")
		out, warnings := s.run(0, "preset", "apply", "go-cli", "--json")
		contains(t, out, `"skipped":["CORE.md"]`)
		if s.read("CORE.md") != core || s.read("AGENTS.md") != before {
			t.Fatal("skipped files changed")
		}
		if warnings != "" {
			t.Fatalf("json apply wrote diagnostics: %q", warnings)
		}
		_, warnings = s.run(0, "preset", "apply", "ts-web", "--dry-run")
		contains(t, warnings, "CORE.md をスキップしました（Development commands の見出しがありません）")
	})
	t.Run("legacy skip names AGENTS.md", func(t *testing.T) {
		s := newMinimalPresetProject(t)
		s.remove("CORE.md")
		out, _ := s.run(0, "preset", "apply", "go-cli", "--json")
		contains(t, out, `"skipped":["AGENTS.md"]`)
	})
}

// pythonUVRules are the python-uv rules that the Development commands section
// must carry after switching to python-uv and lose after switching away.
var pythonUVRules = []string{
	"- Setup — `uv lock --project .`",
	"**Phase 1 の初期セットアップ**",
	"`uv init --package --no-workspace --author-from none .`",
	"`uv add --project . --no-sync --group reifu-verify ruff pytest`",
	"既存ファイルがあれば再初期化せず",
	"`[tool.uv.workspace]`",
	"`src/<package>/__main__.py`",
	"`reifu preset apply` で切り替えたプロジェクトでは、この手順を Phase 1 のタスクに追記",
	"`UV_CACHE_DIR`",
	"D 節がない場合", "§3.4",
	"@pytest.mark.slow",
	"-m \"not slow\"",
	"`conftest.py` のトップレベル", "そのテストだけが明示的に使う fixture の本体",
}

// markdownSection returns the `## heading` section of text up to the next
// `## ` heading (or the end) and the text with that section removed.
func markdownSection(text, heading string) (section, rest string) {
	start := strings.Index(text, "## "+heading)
	if start < 0 {
		return "", text
	}
	end := len(text)
	if i := strings.Index(text[start+3:], "\n## "); i >= 0 {
		end = start + 3 + i + 1
	}
	return text[start:end], text[:start] + text[end:]
}

const (
	delegationHeading = "サブエージェント自動委譲ルール（Orchestrator 運用）"
	neonSubagentPath  = ".agents/agents/neon-specialist.md"
	pythonPhasePath   = "prompts/phases/01_python_setup.md"
	rulesDocPath      = "docs/design/04_architecture_rules.md"
)

// preparePythonUVSwitch limits allow_commands, adds a user deny_paths pattern,
// turns the network off and writes a Phase 1 plan and a 04 without section D,
// as a minimal project would have before switching to python-uv.
func preparePythonUVSwitch(t *testing.T, s cliTest) {
	t.Helper()
	s.run(0, "sandbox", "network", "off", "--json")
	master := s.read(presetMasterPath)
	for old, next := range map[string]string{
		`"allow_commands": ["*"]`: `"allow_commands": ["uv sync", "reifu hook verify"]`,
		`"deny_paths": [`:         `"deny_paths": ["/secrets/**", `,
	} {
		if !strings.Contains(master, old) {
			t.Fatalf("%q not in .reifu.jsonc:\n%s", old, master)
		}
		master = strings.Replace(master, old, next, 1)
	}
	s.write(presetMasterPath, master)
	s.write(pythonPhasePath, "# Phase 1: 初期セットアップ\n\n- [ ] 既存の CLI を整える\n")
	s.write(rulesDocPath, "# 共通アーキテクチャ規約（旧版）\n\n### A. Go\n\nD 節のない古い規約。\n")
	s.run(0, "sync", "--json")
}

func assertPythonUVSection(t *testing.T, label, text string, want bool) {
	t.Helper()
	section, _ := markdownSection(text, "Development commands")
	if section == "" {
		t.Fatalf("%s lost the Development commands section:\n%s", label, text)
	}
	for _, rule := range pythonUVRules {
		if strings.Contains(section, rule) != want {
			t.Errorf("%s Development commands has %q = %v, want %v:\n%s", label, rule, !want, want, section)
		}
	}
}

func TestPresetApplyPythonUVRoundTrip(t *testing.T) {
	s := newMinimalPresetProject(t)
	preparePythonUVSwitch(t, s)
	original := presetConfig(t, s.read(presetMasterPath))
	keep := map[string]string{}
	for _, file := range []string{"prompts/phase0.md", pythonPhasePath, rulesDocPath, "CLAUDE.md", "AGENTS.md", "GEMINI.md"} {
		keep[file] = s.read(file)
	}
	_, coreBody := markdownSection(s.read("CORE.md"), "Development commands")
	assertPythonUVSection(t, "minimal CORE.md", s.read("CORE.md"), false)

	for _, step := range []struct {
		preset string
		python bool
	}{{"python-uv", true}, {"go-cli", false}} {
		out, _ := s.run(0, "preset", "apply", step.preset, "--json")
		contains(t, out, `"synced":true`)
		core := s.read("CORE.md")
		assertPythonUVSection(t, step.preset+" CORE.md", core, step.python)
		if _, body := markdownSection(core, "Development commands"); body != coreBody {
			t.Fatalf("%s changed CORE.md outside Development commands:\n%s", step.preset, core)
		}
		for file, want := range keep {
			if got := s.read(file); got != want {
				t.Fatalf("preset apply %s changed %s:\n%s", step.preset, file, got)
			}
		}
		cfg := presetConfig(t, s.read(presetMasterPath))
		if cfg.Project.Preset != step.preset || !slices.Equal(cfg.Permissions.AllowCommands, []string{"*"}) ||
			!slices.Equal(cfg.Permissions.DenyPaths, original.Permissions.DenyPaths) || cfg.Sandbox != original.Sandbox {
			t.Fatalf("config after %s = %+v / %+v, want deny_paths %q and sandbox %+v",
				step.preset, cfg.Permissions, cfg.Sandbox, original.Permissions.DenyPaths, original.Sandbox)
		}
		if step.preset == "python-uv" {
			// The limited list from before the switch survives only in the backup.
			if bak := presetConfig(t, s.read(presetBackupPath)); !slices.Equal(bak.Permissions.AllowCommands, []string{"uv sync", "reifu hook verify"}) {
				t.Fatalf("backup allow_commands = %q", bak.Permissions.AllowCommands)
			}
			if !slices.Contains(cfg.Permissions.DenyPaths, "/secrets/**") {
				t.Fatalf("user deny_paths pattern lost: %q", cfg.Permissions.DenyPaths)
			}
		}
		contains(t, s.read(".codex/config.toml"), "network_access = false")
	}
}

func TestPresetApplyPythonUVSyncConflict(t *testing.T) {
	s := newMinimalPresetProject(t)
	preparePythonUVSwitch(t, s)
	limited := s.read(presetMasterPath)
	const codex = ".codex/config.toml"
	generated := s.read(codex)
	drifted := strings.Replace(generated, `sandbox_mode = "workspace-write"`, `sandbox_mode = "read-only"`, 1)
	if drifted == generated {
		t.Fatalf("cannot drift %s:\n%s", codex, generated)
	}
	s.write(codex, drifted)

	out, diagnostic := s.run(2, "preset", "apply", "python-uv", "--json")
	contains(t, diagnostic, "CONFLICT")
	contains(t, out, `"changed":true`)
	contains(t, out, `"synced":false`)
	contains(t, out, `"backup_path":".reifu.jsonc.bak"`)
	switched := s.read(presetMasterPath)
	if cfg := presetConfig(t, switched); cfg.Project.Preset != "python-uv" || !slices.Equal(cfg.Permissions.AllowCommands, []string{"*"}) {
		t.Fatalf("master after failed sync = %+v", cfg.Permissions)
	}
	if s.read(presetBackupPath) != limited || s.read(codex) != drifted {
		t.Fatal("backup or drifted file changed")
	}
	if settings := s.read(".claude/settings.json"); !strings.Contains(settings, "Bash(uv sync)") || strings.Contains(settings, `"Bash(*)"`) {
		t.Fatalf("generated settings were updated despite the conflict:\n%s", settings)
	}

	// Resolve the conflict, restore the limited list (spec 034 §3.7) and sync again.
	s.write(codex, generated)
	restored := regexp.MustCompile(`"allow_commands":\s*\[\s*"\*"\s*\]`).ReplaceAllLiteralString(switched, `"allow_commands": ["uv sync", "reifu hook verify"]`)
	if restored == switched {
		t.Fatalf("cannot restore allow_commands in:\n%s", switched)
	}
	s.write(presetMasterPath, restored)
	s.run(0, "sync", "--json")
	settings := s.read(".claude/settings.json")
	contains(t, settings, "Bash(uv sync)")
	contains(t, settings, "Bash(reifu hook verify)")
	if strings.Contains(settings, `"Bash(*)"`) || strings.Contains(settings, `"Bash"`) {
		t.Fatalf("generated settings still allow every command:\n%s", settings)
	}
	contains(t, s.read(codex), "network_access = false")
	s.run(0, "status", "--quiet")
}

func TestPresetApplyPythonUVSubagent(t *testing.T) {
	checkSwitch := func(t *testing.T, s cliTest, entry string) {
		t.Helper()
		_, body := markdownSection(s.read(entry), "Development commands")
		_, body = markdownSection(body, delegationHeading)
		for _, step := range []struct {
			preset         string
			subagent, rule string
			gone           string
		}{
			{"python-uv", "Python における", "`Protocol`", "対象プロジェクトの"},
			{"go-cli", "Go における", "go test -race", "asyncio"},
		} {
			s.run(0, "preset", "apply", step.preset)
			text := s.read(entry)
			assertPythonUVSection(t, entry, text, step.preset == "python-uv")
			rules, rest := markdownSection(text, delegationHeading)
			contains(t, rules, step.rule)
			_, rest = markdownSection(rest, "Development commands")
			if rest != body {
				t.Fatalf("%s changed %s outside the updated sections:\n%s", step.preset, entry, text)
			}
			def := s.read(neonSubagentPath)
			contains(t, def, step.subagent)
			if strings.Contains(def, step.gone) || strings.Contains(rules, "asyncio") != (step.preset == "python-uv") {
				t.Fatalf("%s subagent/rules not switched:\n%s\n%s", step.preset, def, rules)
			}
		}
	}
	t.Run("CORE.md layout", func(t *testing.T) {
		s := newMinimalPresetProject(t)
		s.run(0, "subagent", "init")
		agents := s.read("AGENTS.md")
		checkSwitch(t, s, "CORE.md")
		if s.read("AGENTS.md") != agents {
			t.Fatal("preset apply changed AGENTS.md")
		}
	})
	t.Run("legacy AGENTS.md layout", func(t *testing.T) {
		s := newLegacyPresetProject(t)
		s.run(0, "subagent", "init")
		checkSwitch(t, s, "AGENTS.md")
		missing(t, filepath.Join(s.root, "CORE.md"))
		for _, target := range []string{"CLAUDE.md", "GEMINI.md"} {
			if !sameFile(t, filepath.Join(s.root, target), filepath.Join(s.root, "AGENTS.md")) {
				t.Fatalf("%s is no longer linked to AGENTS.md", target)
			}
		}
		s.run(0, "link", "--check")
	})
	t.Run("customized definition and rules are kept", func(t *testing.T) {
		s := newMinimalPresetProject(t)
		s.run(0, "subagent", "init")
		def := s.read(neonSubagentPath) + "\n- Custom local rule.\n"
		s.write(neonSubagentPath, def)
		heading := "## " + delegationHeading
		core := strings.Replace(s.read("CORE.md"), heading+"\n", heading+"\n\n- My own rule.\n", 1)
		s.write("CORE.md", core)
		rulesBefore, _ := markdownSection(core, delegationHeading)
		out, _ := s.run(0, "preset", "apply", "python-uv", "--json")
		contains(t, out, neonSubagentPath)
		if s.read(neonSubagentPath) != def {
			t.Fatal("customized neon-specialist was replaced")
		}
		got := s.read("CORE.md")
		if rules, _ := markdownSection(got, delegationHeading); rules != rulesBefore {
			t.Fatalf("customized delegation rules were replaced:\n%s", rules)
		}
		assertPythonUVSection(t, "CORE.md", got, true)
	})
}

func TestPresetApplyDelegationRules(t *testing.T) {
	const heading = "## サブエージェント自動委譲ルール（Orchestrator 運用）"
	t.Run("CORE.md layout", func(t *testing.T) {
		s := newMinimalPresetProject(t)
		s.run(0, "subagent", "init")
		contains(t, s.read("CORE.md"), heading)
		agents := s.read("AGENTS.md")
		s.run(0, "preset", "apply", "go-cli")
		contains(t, s.read("CORE.md"), "go test -race")
		if s.read("AGENTS.md") != agents {
			t.Fatal("preset apply changed AGENTS.md")
		}
	})
	t.Run("customized rules are kept", func(t *testing.T) {
		s := newMinimalPresetProject(t)
		s.run(0, "subagent", "init")
		custom := strings.Replace(s.read("CORE.md"), heading+"\n", heading+"\n\n- My own rule.\n", 1)
		s.write("CORE.md", custom)
		s.run(0, "preset", "apply", "go-cli")
		got := s.read("CORE.md")
		contains(t, got, "- My own rule.")
		if strings.Contains(got[strings.Index(got, heading):], "go test -race") {
			t.Fatalf("customized delegation rules were replaced:\n%s", got)
		}
	})
	t.Run("legacy layout", func(t *testing.T) {
		s := newLegacyPresetProject(t)
		s.run(0, "subagent", "init")
		contains(t, s.read("AGENTS.md"), heading)
		s.run(0, "preset", "apply", "go-cli")
		contains(t, s.read("AGENTS.md"), "go test -race")
		missing(t, filepath.Join(s.root, "CORE.md"))
		if !sameFile(t, filepath.Join(s.root, "CLAUDE.md"), filepath.Join(s.root, "AGENTS.md")) {
			t.Fatal("CLAUDE.md is no longer linked to AGENTS.md")
		}
	})
}

func TestPresetApplyPreservesDenyPathsForKotlinAndroid(t *testing.T) {
	s := newMinimalPresetProject(t)
	master := strings.Replace(s.read(presetMasterPath), `"deny_paths": [`, `"deny_paths": ["private/secret.txt",`, 1)
	s.write(presetMasterPath, master)
	s.run(0, "sync", "--json")
	original := presetConfig(t, s.read(presetMasterPath))

	dryOut, _ := s.run(0, "preset", "apply", "kotlin-android", "--dry-run", "--json")
	if strings.Contains(dryOut, `"permissions.deny_paths"`) {
		t.Fatalf("dry-run should preserve permissions.deny_paths: %s", dryOut)
	}

	out, _ := s.run(0, "preset", "apply", "kotlin-android", "--json")
	contains(t, out, `"preset":"kotlin-android"`)

	updated := presetConfig(t, s.read(presetMasterPath))
	if !slices.Equal(updated.Permissions.DenyPaths, original.Permissions.DenyPaths) {
		t.Fatalf("deny_paths = %v, want preserved %v", updated.Permissions.DenyPaths, original.Permissions.DenyPaths)
	}
	contains(t, s.read(".gitignore"), "# Preset-specific ignores (kotlin-android)\nlocal.properties\n")
	contains(t, s.read("CORE.md"), "./gradlew testDebugUnitTest")
}

// TestPresetApplyTestSizes checks T13 of spec 043: preset apply records the
// gate with gate_test_sizes as approved and moves the tests to test_sizes.
func TestPresetApplyTestSizes(t *testing.T) {
	s := newMinimalPresetProject(t)
	s.cacheDir = filepath.Join(t.TempDir(), "reifu")
	t.Setenv(model.TestSizeEnv, "")
	s.write("prompts/phases/01_alpha.md", "01_alpha\n")

	s.run(0, "preset", "apply", "ts-electron")
	var report model.GateStatus
	out, _ := s.run(0, "gate", "--json")
	parseCLIJSON(t, out, &report)
	if !report.IsApproved || len(report.Gate.Steps) != 2 ||
		model.CommandLine(report.Gate.Steps[0]) != "npm run lint" ||
		model.CommandLine(report.Gate.Steps[1]) != "npm run typecheck" ||
		len(report.Gate.TestSizes["small"]) != 1 ||
		model.CommandLine(report.Gate.TestSizes["small"][0]) != "npm test" ||
		len(report.Gate.TestSizes["medium"]) != 2 ||
		model.CommandLine(report.Gate.TestSizes["medium"][0]) != "npm test" ||
		model.CommandLine(report.Gate.TestSizes["medium"][1]) != "npm run test:e2e" || report.Approved == nil {
		t.Fatalf("ts-electron gate = %s", out)
	}
	out, stderr := s.run(0, "run", "--dry-run", "--implementer", "codex", "--no-review")
	contains(t, out, "Gate: npm run lint\nGate: npm run typecheck\nGate (small): npm test\nGate (medium): npm test\nGate (medium): npm run test:e2e")
	if strings.Contains(stderr, "not approved") {
		t.Fatalf("dry run after preset apply: stdout=%s stderr=%s", out, stderr)
	}

	s.run(0, "preset", "apply", "go-cli")
	cfg := presetConfig(t, s.read(presetMasterPath))
	wantVerify := [][]string{{"gofmt", "-s", "-w", "."}, {"go", "vet", "./..."}}
	wantGateSteps := [][]string{{"go", "vet", "./..."}}
	wantGateSizes := model.TestSizes{
		"small":  {{"go", "test", "-short", "./..."}},
		"medium": {{"go", "test", "./..."}},
	}
	wantSizes := model.TestSizes{
		"small":  {{"go", "test", "-short", "./..."}},
		"medium": {{"go", "test", "./..."}},
		"large":  {{"go", "test", "-tags", "large", "./..."}},
	}
	if !slices.EqualFunc(cfg.Workflow.VerifySteps, wantVerify, slices.Equal) ||
		!slices.EqualFunc(cfg.Workflow.GateSteps, wantGateSteps, slices.Equal) ||
		!cfg.Workflow.TestSizes.Equal(wantSizes) || !cfg.Workflow.GateTestSizes.Equal(wantGateSizes) {
		t.Fatalf("go-cli workflow = verify %q / gate %q / sizes %q / gate sizes %q", cfg.Workflow.VerifySteps, cfg.Workflow.GateSteps, cfg.Workflow.TestSizes, cfg.Workflow.GateTestSizes)
	}
	report = model.GateStatus{}
	out, _ = s.run(0, "gate", "--json")
	parseCLIJSON(t, out, &report)
	if !report.IsApproved || len(report.Gate.Steps) != 1 || model.CommandLine(report.Gate.Steps[0]) != "go vet ./..." ||
		!report.Gate.TestSizes.Equal(wantGateSizes) {
		t.Fatalf("go-cli gate = %s", out)
	}
}

// TestPresetApplyLibraryAndGUI checks T8 of spec 051: switching replaces the
// CORE.md rules and keeps the user's deny_paths and existing Codex overrides.
func TestPresetApplyLibraryAndGUI(t *testing.T) {
	const codexPath = "docs/agents/codex.md"
	for _, tc := range []struct {
		from, to  string
		core      []string
		ignored   string
		codexDeny string // a deny in the target preset's override; empty when it has none
		codexRule string // the Codex rule for codexDeny
		keepCodex bool   // the source preset already has a Codex override
	}{
		{from: "go-cli", to: "go-library", ignored: "coverage.out",
			core: []string{"### Go ライブラリの決まり", "§3 の 3 層と `features/` は、このライブラリには求めない", "よりこの節を優先する"}},
		{from: "go-cli", to: "go-wails", ignored: "frontend/dist/", codexDeny: "wails3 dev*", codexRule: `pattern = ["wails3", "dev"]`,
			core: []string{"### Wails の決まり", "`wails3 task common:generate:bindings`"}},
		{from: "ts-electron", to: "go-wails", ignored: "frontend/dist/", codexDeny: "wails3 dev*", codexRule: `pattern = ["wails3", "dev"]`, keepCodex: true,
			core: []string{"### Wails の決まり"}},
		{from: "rust-cli", to: "rust-tauri", ignored: "src-tauri/gen/schemas/", codexDeny: "npm run tauri dev*", codexRule: `pattern = ["npm", "run", "tauri", "dev"]`,
			core: []string{"### Tauri の決まり", "コードを変えずに不足しているものを報告する"}},
		{from: "ts-electron", to: "rust-tauri", ignored: "src-tauri/gen/schemas/", codexDeny: "npm run tauri dev*", codexRule: `pattern = ["npm", "run", "tauri", "dev"]`, keepCodex: true,
			core: []string{"### Tauri の決まり"}},
		{from: "go-cli", to: "rust-rune", ignored: "*.pdb", codexDeny: "rune dev*", codexRule: `pattern = ["rune", "dev"]`,
			core: []string{"### Rune の決まり", "`cargo add rune` を使わない"}},
	} {
		t.Run(tc.from+" to "+tc.to, func(t *testing.T) {
			parent := t.TempDir()
			s := cliTest{t: t, root: filepath.Join(parent, "project"), workDir: parent, homeDir: parent, presets: t.TempDir()}
			t.Setenv("CODEX_HOME", t.TempDir())
			s.run(0, "new", s.root, "--preset", tc.from, "--agents", "codex,claude")
			s.workDir = s.root
			custom := presetConfig(t, s.read(presetMasterPath))
			master := strings.Replace(s.read(presetMasterPath), `"deny_paths": [`, `"deny_paths": ["private/secret.txt",`, 1)
			s.write(presetMasterPath, master)
			s.run(0, "sync", "--json")
			before := presetConfig(t, s.read(presetMasterPath))
			if len(before.Permissions.DenyPaths) != len(custom.Permissions.DenyPaths)+1 {
				t.Fatalf("custom deny_paths not written: %q", before.Permissions.DenyPaths)
			}
			var codex string
			if tc.keepCodex {
				codex = s.read(codexPath)
			}

			s.run(0, "preset", "apply", tc.to, "--json")

			after := presetConfig(t, s.read(presetMasterPath))
			if after.Project.Preset != tc.to || !slices.Equal(after.Permissions.DenyPaths, before.Permissions.DenyPaths) {
				t.Errorf("preset = %q, deny_paths = %q, want %q", after.Project.Preset, after.Permissions.DenyPaths, before.Permissions.DenyPaths)
			}
			core := s.read("CORE.md")
			for _, want := range tc.core {
				contains(t, core, want)
			}
			contains(t, s.read(".gitignore"), tc.ignored)

			override, ok := after.Agents.Overrides[model.AgentCodex]
			rules := s.read(".codex/rules/reifu.rules")
			switch {
			case tc.keepCodex:
				if !ok || !reflect.DeepEqual(after.Agents.Overrides, before.Agents.Overrides) {
					t.Errorf("overrides changed: %+v, want %+v", after.Agents.Overrides, before.Agents.Overrides)
				}
				if got := s.read(codexPath); got != codex {
					t.Errorf("%s changed: %q", codexPath, got)
				}
				if strings.Contains(rules, tc.codexRule) {
					t.Errorf("codex rules got %s despite the kept override:\n%s", tc.codexRule, rules)
				}
			case tc.codexDeny == "":
				if ok {
					t.Errorf("unexpected codex override: %+v", override)
				}
				missing(t, filepath.Join(s.root, filepath.FromSlash(codexPath)))
			default:
				if !ok || !slices.Contains(override.Permissions.AddDenyCommands, tc.codexDeny) {
					t.Errorf("codex override lacks %q: %+v", tc.codexDeny, override)
				}
				contains(t, s.read(codexPath), "GUI の起動はサンドボックスの中で確かめません")
				contains(t, rules, tc.codexRule)
			}
		})
	}
}

func TestPresetApplySandboxFiles(t *testing.T) {
	parent := t.TempDir()
	s := cliTest{t: t, root: filepath.Join(parent, "project"), workDir: parent, homeDir: parent, presets: t.TempDir()}
	s.run(0, "new", s.root, "--preset", "minimal", "--agents", "claude")
	s.workDir = s.root
	missing(t, filepath.Join(s.root, filepath.FromSlash(template.SandboxTemplatePath)))
	missing(t, filepath.Join(s.root, filepath.FromSlash(template.SandboxLauncherPath)))

	// Switching minimal -> go-cli creates both sandbox files.
	s.run(0, "preset", "apply", "go-cli", "--json")
	contains(t, s.read(template.SandboxTemplatePath), "<ReadOnly>true</ReadOnly>")
	contains(t, s.read(template.SandboxLauncherPath), "Enable-WindowsOptionalFeature")

	// User edits to launch.ps1 are preserved when switching to another target preset.
	const customLauncher = "# custom sandbox launcher\n"
	s.write(template.SandboxLauncherPath, customLauncher)
	s.run(0, "preset", "apply", "rust-cli", "--json")
	if got := s.read(template.SandboxLauncherPath); got != customLauncher {
		t.Fatalf("customized %s was overwritten: %q", template.SandboxLauncherPath, got)
	}
}
