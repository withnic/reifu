package main

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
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
	master = strings.Replace(master, `"version": 1,`, `"version": 1, "scan":{"allow":[{"rule":"email","path":"docs/design/*.md"}]}, "runner":{"implementer":"gemini"}, "extension":{"value":true},`, 1)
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

func TestPresetApplyPythonUVDevelopmentSection(t *testing.T) {
	s := newMinimalPresetProject(t)
	before := s.read("CORE.md")
	if strings.Contains(before, "uv init --package") {
		t.Fatalf("minimal CORE.md already has the python-uv setup:\n%s", before)
	}
	s.run(0, "preset", "apply", "python-uv", "--json")
	got := s.read("CORE.md")
	_, section, found := strings.Cut(got, "## Development commands")
	if !found {
		t.Fatalf("CORE.md lost the Development commands section:\n%s", got)
	}
	for _, want := range []string{
		"`pyproject.toml`",
		"- Setup — `uv lock --project .`",
		"**Phase 1 の初期セットアップ**",
		"`uv init --package --no-workspace --author-from none .`",
		"`uv add --project . --no-sync --group reifu-verify ruff pytest`",
		"`[tool.uv.workspace]`",
		"`src/<package>/__main__.py`",
		"`reifu preset apply` で切り替えたプロジェクトでは、この手順を Phase 1 のタスクに追記",
		"`UV_CACHE_DIR`",
		"@pytest.mark.slow",
		"-m \"not slow\"",
	} {
		if !strings.Contains(section, want) {
			t.Errorf("Development commands after apply lacks %q:\n%s", want, section)
		}
	}
	if !strings.HasPrefix(got, before[:strings.Index(before, "## Development commands")]) {
		t.Fatal("preset apply changed CORE.md outside the Development commands section")
	}
	cfg := presetConfig(t, s.read(presetMasterPath))
	if cfg.Project.Preset != "python-uv" || !slices.Equal(cfg.Permissions.AllowCommands, []string{"*"}) {
		t.Fatalf("unexpected config after apply: %+v", cfg)
	}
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
