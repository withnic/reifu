package main

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/withnic/reifu/internal/model"
)

func TestGateCLI(t *testing.T) {
	parent := t.TempDir()
	root := filepath.Join(parent, "project")
	s := cliTest{t: t, root: root, workDir: parent, homeDir: parent, presets: t.TempDir(), cacheDir: filepath.Join(t.TempDir(), "reifu")}
	t.Setenv("CODEX_HOME", t.TempDir())
	s.run(0, "new", root, "--preset", "ts-electron", "--agents", "codex,claude")
	s.workDir = root

	// The preset's gate is approved by choosing the preset: non-destructive
	// linters run as gate_steps (spec 047), unit tests run as
	// gate_test_sizes.small (spec 048), and E2E runs as
	// gate_test_sizes.medium (spec 043 §2.10).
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
		model.CommandLine(report.Gate.TestSizes["medium"][1]) != "npm run test:e2e" ||
		report.Gate.Retries != 9 || report.Gate.Timeout != "15m0s" || report.Approved == nil || report.ApprovedAt == nil {
		t.Fatalf("gate = %s", out)
	}
	out, _ = s.run(0, "gate")
	contains(t, out, "gate: approved, retries 9, timeout 15m0s")
	contains(t, out, "  npm run lint\n  npm run typecheck\n  (small) npm test\n  (medium) npm test\n  (medium) npm run test:e2e")
	master := s.read(".reifu.jsonc")
	contains(t, master, `"reifu gate approve*"`)
	contains(t, master, `"step_timeout":"60m"`)

	// An edited gate needs a new approval before reifu runs it.
	s.write(".reifu.jsonc", strings.Replace(master, `"test:e2e"`, `"test:e2e","--headed"`, 1))
	out, _ = s.run(0, "gate")
	contains(t, out, `gate: not approved (run "reifu gate approve")`)
	contains(t, out, "  (medium) npm run test:e2e --headed")
	contains(t, out, "approved: retries 9, timeout 15m0s\n  npm run lint\n  npm run typecheck\n  (small) npm test\n  (medium) npm test\n  (medium) npm run test:e2e\n")
	out, _ = s.run(0, "status", "--json")
	var status model.StatusReport
	parseCLIJSON(t, out, &status)
	if status.Gate == nil || status.Gate.IsApproved || !status.HasIssues {
		t.Fatalf("status gate = %s", out)
	}
	s.write("prompts/phases/01_alpha.md", "01_alpha\n")
	out, stderr := s.run(0, "run", "--dry-run", "--implementer", "codex", "--no-review")
	contains(t, out, "Step timeout: 1h0m0s")
	contains(t, out, "Gate (medium): npm run test:e2e --headed")
	contains(t, stderr, "the gate commands are not approved")
	out, _ = s.run(0, "run", "--dry-run", "--implementer", "codex", "--no-review", "--timeout", "90m")
	contains(t, out, "Step timeout: 1h30m0s")
	out, _ = s.run(0, "run", "--dry-run", "--implementer", "codex", "--no-review", "--timeout", "0")
	contains(t, out, "Step timeout: unlimited")
	out, stderr = s.run(model.ExitGeneral, "run", "--implementer", "codex", "--no-review", "--stream-json")
	var event model.RunEvent
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &event); err != nil {
		t.Fatalf("event %q: %v (stderr %s)", out, err, stderr)
	}
	if event.Type != model.EventRunFailed || event.FailureKind != model.FailureGateUnapproved || !strings.Contains(event.Error, "reifu gate approve") {
		t.Fatalf("event = %+v", event)
	}

	out, _ = s.run(0, "gate", "approve", "--json")
	parseCLIJSON(t, out, &report)
	if !report.IsApproved || model.CommandLine(report.Gate.TestSizes["medium"][1]) != "npm run test:e2e --headed" {
		t.Fatalf("approve = %s", out)
	}
	out, _ = s.run(0, "status")
	contains(t, out, "gate: approved")

	// gate_test_sizes are part of the gate: shown, reported and approved.
	master = s.read(".reifu.jsonc")
	if !strings.Contains(master, `"gate_test_sizes":{"medium"`) {
		t.Fatalf("master lacks the preset's gate_test_sizes: %s", master)
	}
	s.write(".reifu.jsonc", strings.Replace(master, `"gate_test_sizes":{`, `"gate_test_sizes":{"large":[["npm","run","test:large"]],`, 1))
	out, _ = s.run(0, "gate", "--json")
	contains(t, out, `"gate_test_sizes"`)
	report = model.GateStatus{}
	parseCLIJSON(t, out, &report)
	if report.IsApproved || len(report.Gate.TestSizes["large"]) != 1 || model.CommandLine(report.Gate.TestSizes["large"][0]) != "npm run test:large" ||
		report.Approved == nil || report.Approved.TestSizes["large"] != nil {
		t.Fatalf("gate with sizes = %s", out)
	}
	out, _ = s.run(0, "gate")
	contains(t, out, `gate: not approved (run "reifu gate approve")`)
	contains(t, out, "  (medium) npm run test:e2e --headed\n  (large) npm run test:large\n")
	out, _ = s.run(0, "gate", "approve")
	contains(t, out, "gate: approved")
	contains(t, out, "  (large) npm run test:large")
}

func TestGateCLIPresetsWithoutGate(t *testing.T) {
	s := newMinimalPresetProject(t)
	s.cacheDir = filepath.Join(t.TempDir(), "reifu")
	out, _ := s.run(0, "gate")
	contains(t, out, "gate: none")
	out, _ = s.run(0, "gate", "approve", "--json")
	var report model.GateStatus
	parseCLIJSON(t, out, &report)
	if !report.IsApproved || report.Gate.Steps == nil || len(report.Gate.Steps) != 0 || report.Approved != nil {
		t.Fatalf("empty gate = %s", out)
	}
	s.write("prompts/phases/01_alpha.md", "01_alpha\n")
	out, _ = s.run(0, "run", "--dry-run", "--implementer", "codex", "--no-review")
	contains(t, out, "Step timeout: 30m0s")
	if strings.Contains(out, "Gate:") {
		t.Fatalf("dry run shows a gate: %s", out)
	}

	// Switching to a preset with a gate approves that gate.
	s.run(0, "preset", "apply", "ts-electron")
	out, _ = s.run(0, "gate")
	contains(t, out, "gate: approved")
	contains(t, out, "  npm run lint\n  npm run typecheck\n  (small) npm test\n  (medium) npm test\n  (medium) npm run test:e2e")
}
