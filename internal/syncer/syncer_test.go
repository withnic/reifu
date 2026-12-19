package syncer

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/withnic/reifu/internal/fsx"
	"github.com/withnic/reifu/internal/jsonc"
	"github.com/withnic/reifu/internal/model"
)

func TestDetectTransitions(t *testing.T) {
	agent := model.AgentClaude
	original := []byte("original")
	state := &model.ReifuState{MasterSHA256: "master", Targets: map[model.AgentName]model.TargetState{
		agent: {Exists: true, FileSHA256: SHA256(original)},
	}}
	for _, tc := range []struct {
		want        model.TargetStatus
		state       *model.ReifuState
		master      string
		current     []byte
		dir, create bool
	}{
		{model.StatusSkipped, nil, "master", nil, false, false},
		{model.StatusStateMissing, nil, "master", nil, false, true},
		{model.StatusStateMissing, nil, "master", original, true, false},
		{model.StatusInSync, state, "master", original, true, false},
		{model.StatusMasterUpdated, state, "new", original, true, false},
		{model.StatusDrifted, state, "master", nil, true, false},
		{model.StatusDrifted, state, "master", []byte{}, true, false},
		{model.StatusConflict, state, "new", []byte("external"), true, false},
	} {
		if got := Detect(tc.state, agent, tc.master, tc.current, tc.dir, tc.create); got != tc.want {
			t.Errorf("got %s, want %s", got, tc.want)
		}
	}
}

const masterFixture = `{
  // top comment
  "version": 1,
  "project": {"preset":"minimal"},
  "permissions": {
    "allow_commands": [
      "go test *", // preserve inline
      /* preserve block */
    ],
    "deny_commands": ["git push *", "blocked *"]
  },
  "hooks": {"verify_command":"verify-common", "verify_command_windows":"verify-windows"},
}
`

func writeFixture(t *testing.T, root, name, data string) {
	t.Helper()
	p := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(data), 0644); err != nil {
		t.Fatal(err)
	}
}

func readFixture(t *testing.T, root, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestSyncBaselineConflictAndImport(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, MasterPath, masterFixture)
	claude := targetPaths[model.AgentClaude]
	gemini := targetPaths[model.AgentGemini]
	writeFixture(t, root, claude, `{"custom":true,"permissions":{"allow":["Bash(local only)"]},"hooks":{"Stop":[{"hooks":[{"type":"command","command":"manual"}]}]}}`)
	var warnings bytes.Buffer
	opts := Options{TargetOS: "windows", Warnings: &warnings}
	result, err := Sync(root, opts)
	if err != nil || !result.StateMissing || result.Targets[model.AgentGemini].Status != model.StatusSkipped ||
		!strings.Contains(warnings.String(), "verify-windows") {
		t.Fatalf("baseline: %+v, warnings %q, err %v", result, warnings.String(), err)
	}
	if data := readFixture(t, root, claude); !bytes.Contains(data, []byte("manual")) || !bytes.Contains(data, []byte("custom")) {
		t.Fatal(string(data))
	}
	opts.Create = true
	if _, err := Sync(root, opts); err != nil {
		t.Fatal(err)
	}
	master := strings.Replace(masterFixture, "go test *", "go vet *", 1)
	writeFixture(t, root, MasterPath, master)
	writeFixture(t, root, claude, `{"custom":true,"permissions":{"allow":["Bash(go test *)","Bash(go build *)","Bash(local only)","Read(local)"]}}`)
	writeFixture(t, root, gemini, `{"tools":{"allowed":["run_shell_command(go build *)","run_shell_command(go list *)"]}}`)
	before := readFixture(t, root, StatePath)
	report, err := Sync(root, opts)
	if model.ExitCodeOf(err) != model.ExitDrift || report.Targets[model.AgentClaude].Status != model.StatusConflict {
		t.Fatalf("expected conflict: %+v, %v", report, err)
	}
	if !bytes.Equal(before, readFixture(t, root, StatePath)) || string(readFixture(t, root, MasterPath)) != master {
		t.Fatal("conflict changed the master or state")
	}
	opts.Import = true
	opts.DryRun = true
	if plan, err := Sync(root, opts); err != nil || !slices.Contains(plan.ChangedPaths, MasterPath) ||
		string(readFixture(t, root, MasterPath)) != master {
		t.Fatalf("dry run: %+v, %v", plan, err)
	}
	opts.DryRun = false
	if _, err := Sync(root, opts); err != nil {
		t.Fatal(err)
	}
	data := readFixture(t, root, MasterPath)
	for _, comment := range []string{"// top comment", "// preserve inline", "/* preserve block */"} {
		if !bytes.Contains(data, []byte(comment)) {
			t.Fatalf("lost %q: %s", comment, data)
		}
	}
	var cfg model.ReifuConfig
	if err := jsonc.Unmarshal(data, &cfg); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(cfg.Permissions.AllowCommands, []string{"go vet *", "go build *", "go list *"}) {
		t.Fatalf("wrong imported commands: %v", cfg.Permissions.AllowCommands)
	}
	for _, agent := range []model.AgentName{model.AgentClaude, model.AgentGemini} {
		data := readFixture(t, root, targetPaths[agent])
		if !bytes.Contains(data, []byte("go list *")) || bytes.Contains(data, []byte("go test *")) {
			t.Fatalf("wrong target rules in %s: %s", agent, data)
		}
		if bytes.Contains(data, []byte("local only")) != (agent == model.AgentClaude) {
			t.Fatalf("local rule was lost or distributed in %s: %s", agent, data)
		}
	}
	result, err = Inspect(root)
	for _, target := range result.Targets {
		if target.Status != model.StatusInSync {
			t.Errorf("expected in sync: %+v", target)
		}
	}
	if err != nil || len(result.Targets) != 3 {
		t.Fatalf("inspect: %+v, %v", result, err)
	}
	result, err = Sync(root, opts)
	if err != nil || len(result.ChangedPaths) != 0 {
		t.Fatalf("expected no-op: %+v, %v", result, err)
	}
	opts.NoHooks = true
	warnings.Reset()
	if _, err := Sync(root, opts); err != nil || warnings.Len() != 0 || bytes.Contains(readFixture(t, root, gemini), []byte("verify-windows")) {
		t.Fatalf("no-hooks: warnings=%s err=%v", &warnings, err)
	}
	opts.NoHooks = false
	writeFixture(t, root, MasterPath, strings.Replace(string(data), "verify-windows", "verify-updated", 1))
	if _, err := Sync(root, opts); err != nil || !strings.Contains(warnings.String(), "verify-updated") ||
		!bytes.Contains(readFixture(t, root, claude), []byte("verify-updated")) {
		t.Fatalf("updated hook: warnings=%s err=%v", &warnings, err)
	}
}

func TestSyncPreflightsAllTargets(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, MasterPath, masterFixture)
	claude, gemini := targetPaths[model.AgentClaude], targetPaths[model.AgentGemini]
	writeFixture(t, root, claude, "{}")
	writeFixture(t, root, gemini, "{")
	if _, err := Sync(root, Options{}); model.ExitCodeOf(err) != model.ExitGeneral {
		t.Fatalf("expected compile error: %v", err)
	}
	if string(readFixture(t, root, claude)) != "{}" {
		t.Fatal("an earlier target was written before the compile error")
	}
	if _, err := os.Stat(filepath.Join(root, StatePath)); !os.IsNotExist(err) {
		t.Fatalf("unexpected state after failed compilation: %v", err)
	}
}

func TestImportRejectsDangerousCommandsWithoutWriting(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, MasterPath, masterFixture)
	claude := targetPaths[model.AgentClaude]
	writeFixture(t, root, claude, "{}")
	if _, err := Sync(root, Options{NoHooks: true}); err != nil {
		t.Fatal(err)
	}
	before := readFixture(t, root, StatePath)
	for _, command := range []string{"", `""`, "*", "sh", "bash *", "zsh *", "pwsh *", "powershell *", "cmd *",
		"rm -rf *", "rm -rf*", "git push *", "git push*", "git -C repo push", "git -c user.name=x reset --hard",
		"git reset --hard*", "curl *", "wget *", "sudo go test *", "env bash *", "iex *", "(go test)", "echo ${SECRET}",
		"blocked arg", "bad\ncommand"} {
		t.Run(command, func(t *testing.T) {
			wrapped, err := json.Marshal("Bash(" + command + ")")
			if err != nil {
				t.Fatal(err)
			}
			external := `{"permissions":{"allow":["Bash(go list *)",` + string(wrapped) + `]}}`
			writeFixture(t, root, claude, external)
			var warnings bytes.Buffer
			_, err = Sync(root, Options{Import: true, NoHooks: true, Warnings: &warnings})
			if model.ExitCodeOf(err) != model.ExitDrift ||
				warnings.Len() == 0 ||
				string(readFixture(t, root, MasterPath)) != masterFixture ||
				string(readFixture(t, root, claude)) != external ||
				!bytes.Equal(before, readFixture(t, root, StatePath)) {
				t.Fatalf("unsafe import was not blocked atomically: warnings=%q err=%v", warnings.String(), err)
			}
		})
	}
	// Control characters remain rejected even with --force.
	writeFixture(t, root, claude, `{"permissions":{"allow":["Bash(bad\ncommand)"]}}`)
	if _, err := Sync(root, Options{Import: true, Force: true, NoHooks: true}); model.ExitCodeOf(err) != model.ExitDrift {
		t.Fatalf("expected control char rejected even with --force: %v", err)
	}
	// Dangerous/conflicting rules can be explicitly allowed with --force.
	writeFixture(t, root, claude, `{"permissions":{"allow":["Bash(curl *)"]}}`)
	if _, err := Sync(root, Options{Import: true, Force: true, NoHooks: true}); err != nil {
		t.Fatalf("expected --force import to succeed: %v", err)
	}
	if !bytes.Contains(readFixture(t, root, MasterPath), []byte(`"curl *"`)) {
		t.Fatal("forced import did not update master")
	}
}

func TestSyncBaselineAfterCloneDoesNotDuplicateHook(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, MasterPath, masterFixture)
	claude := targetPaths[model.AgentClaude]
	writeFixture(t, root, claude, `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"verify-windows"}]}]}}`)
	var warnings bytes.Buffer
	if _, err := Sync(root, Options{TargetOS: "windows", Warnings: &warnings}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(warnings.String(), "verify-windows") {
		t.Fatalf("expected hook warning on baseline sync: %q", warnings.String())
	}
	if got := readFixture(t, root, claude); bytes.Count(got, []byte("verify-windows")) != 1 {
		t.Fatalf("baseline sync duplicated hook: %s", got)
	}
}

func TestSyncSkills(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, MasterPath, masterFixture)
	run := func(options Options) Result {
		t.Helper()
		result, err := Sync(root, options)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	absent := func(name string) {
		t.Helper()
		if _, err := os.Lstat(filepath.Join(root, name)); !os.IsNotExist(err) {
			t.Fatalf("%s should be absent: %v", name, err)
		}
	}
	run(Options{})
	if got := run(Options{}); len(got.ChangedPaths) != 0 || len(got.Warnings) != 0 {
		t.Fatalf("no skills: %+v", got)
	}
	absent(".agents/skills")
	absent(".claude")
	baseline := readFixture(t, root, StatePath)
	const source = ".agents/skills/my-skill"
	const dest = ".claude/skills/my-skill"
	const manual = ".claude/skills/claude-only/SKILL.md"
	writeFixture(t, root, source+"/SKILL.md", "# My skill\n")
	if got := run(Options{}); len(got.ChangedPaths) != 0 {
		t.Fatalf("missing agent directory: %+v", got)
	}
	// Status skips skills under a missing agent directory, like sync does.
	if got, err := Inspect(root); err != nil || got.Skills != nil || got.HasSkillIssues {
		t.Fatalf("inspect with missing agent directory: %+v, %v", got, err)
	}
	if got := run(Options{Create: true, DryRun: true}); !slices.Contains(got.ChangedPaths, dest) {
		t.Fatalf("missing skill in preview: %+v", got)
	}
	absent(".claude")
	if !bytes.Equal(baseline, readFixture(t, root, StatePath)) {
		t.Fatal("preview changed the state")
	}

	writeFixture(t, root, manual, "# Claude only\n")
	if got := run(Options{}); !slices.Contains(got.ChangedPaths, dest) {
		t.Fatalf("missing skill in changes: %+v", got)
	}
	if got := readFixture(t, root, dest+"/SKILL.md"); string(got) != "# My skill\n" {
		t.Fatal(string(got))
	}
	state, err := readState(root)
	if err != nil || !slices.Equal(state.ManagedSkills[".claude/skills"], []string{"my-skill"}) {
		t.Fatalf("managed skills: %+v, %v", state, err)
	}
	if got := run(Options{}); len(got.ChangedPaths) != 0 {
		t.Fatalf("second sync: %+v", got)
	}
	for _, file := range []string{source + "/SKILL.md", source, ".agents/skills"} {
		if err := os.Remove(filepath.Join(root, file)); err != nil {
			t.Fatal(err)
		}
	}
	if got := run(Options{DryRun: true}); !slices.Contains(got.ChangedPaths, dest) {
		t.Fatalf("missing cleanup in preview: %+v", got)
	}
	if _, err := os.Lstat(filepath.Join(root, dest)); err != nil {
		t.Fatal(err)
	}
	if got := run(Options{}); !slices.Contains(got.ChangedPaths, dest) {
		t.Fatalf("missing cleanup in changes: %+v", got)
	}
	absent(dest)
	if got := readFixture(t, root, manual); string(got) != "# Claude only\n" {
		t.Fatal(string(got))
	}
	state, err = readState(root)
	if err != nil || len(state.ManagedSkills) != 0 {
		t.Fatalf("managed skills after cleanup: %+v, %v", state, err)
	}
}

func TestSyncSkillsDisabledAndForceCleanup(t *testing.T) {
	root := t.TempDir()
	const config = `{"version":1,"project":{"preset":"minimal"},"links":{"mode":"copy"},"skills":{"enabled":%s,"source":"shared"}}`
	writeFixture(t, root, MasterPath, fmt.Sprintf(config, "false"))
	writeFixture(t, root, "shared/example/SKILL.md", "# Skill\n")
	run := func(options Options) Result {
		t.Helper()
		result, err := Sync(root, options)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	const dest = ".claude/skills/example"
	run(Options{Create: true})
	if _, err := os.Lstat(filepath.Join(root, dest)); !os.IsNotExist(err) {
		t.Fatalf("disabled skills created destination: %v", err)
	}
	writeFixture(t, root, MasterPath, fmt.Sprintf(config, "true"))
	run(Options{})
	if err := os.Remove(filepath.Join(root, "shared/example/SKILL.md")); err != nil {
		t.Fatal(err)
	}
	var warnings bytes.Buffer
	run(Options{Warnings: &warnings})
	if !strings.Contains(warnings.String(), dest) {
		t.Fatalf("missing retained skill warning: %s", &warnings)
	}
	readFixture(t, root, dest+"/SKILL.md")
	if got := run(Options{Force: true}); !slices.Contains(got.ChangedPaths, dest) {
		t.Fatalf("missing forced cleanup: %+v", got)
	}
	if _, err := os.Lstat(filepath.Join(root, dest)); !os.IsNotExist(err) {
		t.Fatalf("forced cleanup left destination: %v", err)
	}
}

func TestSyncSkillsProtectsCustomSourceFromAliasedTargets(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, MasterPath, `{"version":1,"project":{"preset":"minimal"},"skills":{"source":"shared","targets":["alias"]}}`)
	writeFixture(t, root, "shared/example/SKILL.md", "# Skill\n")
	if mode, err := fsx.EnsureDirLink(root, "shared", "alias", model.LinkModeAuto, false); err != nil || mode == model.LinkModeCopy {
		t.Fatalf("alias fixture: %s, %v", mode, err)
	}
	if _, err := Sync(root, Options{Force: true}); err == nil {
		t.Fatal("sync accepted a target alias of the custom source")
	}
	if got := readFixture(t, root, "shared/example/SKILL.md"); string(got) != "# Skill\n" {
		t.Fatal(string(got))
	}
}

func TestSyncCodexRulesLifecycleAndDrift(t *testing.T) {
	root := t.TempDir()
	const withDeny = `{"version":1,"project":{"preset":"minimal"},"agents":{"targets":["codex"]},"permissions":{"allow_commands":["*"],"deny_commands":["git push *","rm -rf *"]}}`
	writeFixture(t, root, MasterPath, withDeny+"\n")
	writeFixture(t, root, ".codex/rules/custom.rules", "# keep custom\n")

	res, err := Sync(root, Options{Create: true})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(res.ChangedPaths, CodexRulesPath) {
		t.Fatalf("expected %s in changed paths: %v", CodexRulesPath, res.ChangedPaths)
	}
	rules := string(readFixture(t, root, CodexRulesPath))
	if !strings.Contains(rules, `pattern = ["git", "push"]`) || !strings.Contains(rules, `decision = "forbidden"`) {
		t.Fatalf("unexpected codex rules:\n%s", rules)
	}
	if got := string(readFixture(t, root, ".codex/rules/custom.rules")); got != "# keep custom\n" {
		t.Fatalf("custom rules altered: %q", got)
	}

	// Second sync is a no-op.
	res, err = Sync(root, Options{})
	if err != nil || len(res.ChangedPaths) != 0 {
		t.Fatalf("second sync: %+v (%v)", res, err)
	}

	// External edit to reifu.rules is detected as DRIFTED and blocked without --force.
	writeFixture(t, root, CodexRulesPath, "# tampered\n")
	if res, err := Sync(root, Options{}); model.ExitCodeOf(err) != model.ExitDrift || res.Targets[model.AgentCodex].Status != model.StatusDrifted {
		t.Fatalf("expected DRIFTED on tampered rules: %+v (%v)", res, err)
	}
	if _, err := Sync(root, Options{Force: true}); err != nil {
		t.Fatal(err)
	}
	if got := string(readFixture(t, root, CodexRulesPath)); got != rules {
		t.Fatalf("force sync did not restore rules:\n%s", got)
	}

	// Emptying deny_commands cleans up reifu.rules while keeping custom.rules intact.
	const withoutDeny = `{"version":1,"project":{"preset":"minimal"},"agents":{"targets":["codex"]},"permissions":{"allow_commands":["*"],"deny_commands":[]}}`
	writeFixture(t, root, MasterPath, withoutDeny+"\n")
	res, err = Sync(root, Options{})
	if err != nil || !slices.Contains(res.ChangedPaths, CodexRulesPath) {
		t.Fatalf("cleanup sync: %+v (%v)", res, err)
	}
	if _, err := os.Lstat(filepath.Join(root, filepath.FromSlash(CodexRulesPath))); !os.IsNotExist(err) {
		t.Fatalf("expected %s removed, stat err = %v", CodexRulesPath, err)
	}
	if got := string(readFixture(t, root, ".codex/rules/custom.rules")); got != "# keep custom\n" {
		t.Fatalf("custom rules lost during cleanup: %q", got)
	}
}

// A project synced while reifu added the agy guard (spec 021, removed later)
// loses those deny rules on the next sync even though .reifu.jsonc did not change.
func TestSyncDropsTheRemovedAgyGuardWithoutAMasterChange(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, MasterPath, `{"version":1,"project":{"preset":"minimal"},"agents":{"targets":["gemini"]},"permissions":{"allow_commands":["*"],"deny_commands":["git push *"]}}`+"\n")
	opts := Options{TargetOS: "windows", Create: true}
	if _, err := Sync(root, opts); err != nil {
		t.Fatal(err)
	}
	gemini := targetPaths[model.AgentGemini]

	// Rewind the settings and the state to what the reifu with the guard wrote.
	var settings map[string]any
	if err := json.Unmarshal(readFixture(t, root, gemini), &settings); err != nil {
		t.Fatal(err)
	}
	settings["tools"].(map[string]any)["exclude"] = []string{"run_shell_command(git push *)", "run_shell_command(agy)", "run_shell_command(agy *)"}
	old, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	writeFixture(t, root, gemini, string(old)+"\n")
	var state model.ReifuState
	if err := json.Unmarshal(readFixture(t, root, StatePath), &state); err != nil {
		t.Fatal(err)
	}
	target := state.Targets[model.AgentGemini]
	target.AppliedDenyCommands = []string{"git push *", "agy", "agy *"}
	target.FileSHA256 = SHA256(readFixture(t, root, gemini))
	state.Targets[model.AgentGemini] = target
	data, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	writeFixture(t, root, StatePath, string(data))

	res, err := Sync(root, Options{TargetOS: "windows"})
	if err != nil || !slices.Contains(res.ChangedPaths, gemini) {
		t.Fatalf("sync did not update %s: %+v (%v)", gemini, res, err)
	}
	if got := string(readFixture(t, root, gemini)); strings.Contains(got, "agy") || !strings.Contains(got, "run_shell_command(git push *)") {
		t.Fatalf("agy guard left or deny rule lost:\n%s", got)
	}
	if res, err := Sync(root, Options{TargetOS: "windows"}); err != nil || len(res.ChangedPaths) != 0 {
		t.Fatalf("third sync is not a no-op: %+v (%v)", res, err)
	}
}

func TestSyncWarnsOnCodexSandboxWithoutApproval(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, sandbox, override string
		warn                    bool
	}{
		{"shared", `{"mode":"danger-full-access","approval_policy":"never"}`, "{}", true},
		{"override", "{}", `{"codex":{"sandbox":{"mode":"danger-full-access"}}}`, true},
		{"restricted override", `{"mode":"danger-full-access"}`, `{"codex":{"sandbox":{"mode":"read-only"}}}`, false},
		{"approval", `{"mode":"danger-full-access","approval_policy":"on-request"}`, "{}", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			writeFixture(t, root, MasterPath, `{"version":1,"project":{"preset":"minimal"},
				"agents":{"targets":["codex"],"create_missing":true,"overrides":`+tc.override+`},
				"sandbox":`+tc.sandbox+`}`)
			for _, dryRun := range []bool{true, false, false} {
				var warnings bytes.Buffer
				_, err := Sync(root, Options{TargetOS: "linux", DryRun: dryRun, Warnings: &warnings})
				if err != nil {
					t.Fatal(err)
				}
				if count := strings.Count(warnings.String(), "Codex uses danger-full-access with approval_policy=never"); count > 1 || (count == 1) != tc.warn {
					t.Fatalf("dry run=%t: unexpected warnings %q", dryRun, warnings.String())
				}
				if tc.warn && !strings.Contains(warnings.String(), "Running Codex in Docker is recommended.") {
					t.Fatalf("dry run=%t: missing Docker recommendation in %q", dryRun, warnings.String())
				}
			}
			if tc.warn {
				got := string(readFixture(t, root, ".codex/config.toml"))
				if !strings.Contains(got, `sandbox_mode = "danger-full-access"`) || !strings.Contains(got, `approval_policy = "never"`) {
					t.Fatalf("unexpected Codex config:\n%s", got)
				}
			}
		})
	}
}

func TestSyncWarnsOnTestSizesChange(t *testing.T) {
	master := func(command, verifySteps, testSizes string) string {
		workflow := `"verify_steps": ` + verifySteps
		if testSizes != "" {
			workflow += `, "test_sizes": ` + testSizes
		}
		return `{
  "version": 1,
  "project": {"preset": "go-cli"},
  "agents": {"targets": ["claude"], "create_missing": true},
  "permissions": {"allow_commands": [], "deny_commands": [], "deny_paths": []},
  "hooks": {"verify_command": "` + command + `"},
  "workflow": {` + workflow + `}
}
`
	}
	sync := func(t *testing.T, root, data string) string {
		t.Helper()
		writeFixture(t, root, MasterPath, data)
		var warnings bytes.Buffer
		if _, err := Sync(root, Options{TargetOS: "linux", Warnings: &warnings}); err != nil {
			t.Fatal(err)
		}
		return warnings.String()
	}
	const hookWarning = "applying verification hook"
	vet := `[["go", "vet", "./..."]]`
	sizes := `{"small": [["go", "test", "-short", "./..."]], "medium": [["go", "test", "./..."]]}`

	t.Run("changes warn", func(t *testing.T) {
		root := t.TempDir()
		got := sync(t, root, master("reifu hook verify", vet, sizes))
		if !strings.Contains(got, ": reifu hook verify [go vet ./...]; tests: small=go test -short ./..., medium=go test ./...\n") {
			t.Fatalf("first sync: %q", got)
		}
		if state := string(readFixture(t, root, StatePath)); !strings.Contains(state, `"applied_test_sizes"`) {
			t.Fatalf("state without applied_test_sizes: %s", state)
		}
		if got := sync(t, root, master("reifu hook verify", vet, sizes)); got != "" {
			t.Fatalf("unchanged sync warned: %q", got)
		}
		// Only the sizes change.
		got = sync(t, root, master("reifu hook verify", vet, `{"small": [["go", "test", "-short", "./..."]], "medium": [["go", "test", "./..."], ["npm", "test"]]}`))
		if !strings.Contains(got, "; tests: small=go test -short ./..., medium=go test ./... && npm test\n") {
			t.Fatalf("changed sizes: %q", got)
		}
		// Every configured size in order; no brackets without verify_steps.
		got = sync(t, root, master("reifu hook verify", `[]`, `{"large": [["go", "test", "-tags", "large", "./..."]], "small": [["go", "test", "-short", "./..."]]}`))
		if !strings.Contains(got, ": reifu hook verify; tests: small=go test -short ./..., large=go test -tags large ./...\n") {
			t.Fatalf("no verify steps: %q", got)
		}
		got = sync(t, root, master("reifu hook verify", `[]`, ""))
		if !strings.Contains(got, ": reifu hook verify\n") || strings.Contains(got, "tests:") {
			t.Fatalf("removed sizes: %q", got)
		}
		if state := string(readFixture(t, root, StatePath)); strings.Contains(state, "applied_test_sizes") {
			t.Fatalf("removed sizes kept in state: %s", state)
		}
	})
	t.Run("empty object equals no key", func(t *testing.T) {
		root := t.TempDir()
		if got := sync(t, root, master("reifu hook verify", vet, `{}`)); !strings.Contains(got, hookWarning) {
			t.Fatalf("first sync: %q", got)
		}
		if got := sync(t, root, master("reifu hook verify", vet, `{}`)); got != "" {
			t.Fatalf("second sync with {} warned: %q", got)
		}
		if state := string(readFixture(t, root, StatePath)); strings.Contains(state, "applied_test_sizes") {
			t.Fatalf("empty sizes saved: %s", state)
		}
	})
	t.Run("old state without the key", func(t *testing.T) {
		root := t.TempDir()
		sync(t, root, master("reifu hook verify", vet, ""))
		// Drop the key the way an older reifu would have written the state.
		var state map[string]any
		if err := json.Unmarshal(readFixture(t, root, StatePath), &state); err != nil {
			t.Fatal(err)
		}
		for _, target := range state["targets"].(map[string]any) {
			delete(target.(map[string]any), "applied_test_sizes")
		}
		data, err := json.Marshal(state)
		if err != nil {
			t.Fatal(err)
		}
		writeFixture(t, root, StatePath, string(data))
		for _, testSizes := range []string{"", `{}`} {
			if got := sync(t, root, master("reifu hook verify", vet, testSizes)); got != "" {
				t.Fatalf("test_sizes %q against the old state warned: %q", testSizes, got)
			}
		}
	})
	t.Run("other verify commands save nothing", func(t *testing.T) {
		root := t.TempDir()
		got := sync(t, root, master("make check", vet, sizes))
		if !strings.Contains(got, ": make check\n") || strings.Contains(got, "tests:") {
			t.Fatalf("other command: %q", got)
		}
		if state := string(readFixture(t, root, StatePath)); strings.Contains(state, "applied_test_sizes") {
			t.Fatalf("sizes saved for another command: %s", state)
		}
	})
}
