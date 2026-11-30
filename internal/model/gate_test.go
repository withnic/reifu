package model

import (
	"errors"
	"testing"
	"time"
)

func TestGateConfig(t *testing.T) {
	var empty ReifuConfig
	if g := empty.Gate(); !g.Empty() || g.Retries != DefaultGateRetries || g.Timeout != "15m0s" {
		t.Fatalf("defaults: %+v", g)
	}
	if _, ok := empty.StepTimeout(); ok {
		t.Fatal("unset step_timeout reported as set")
	}
	zero := 0
	c := ReifuConfig{Workflow: WorkflowModel{GateSteps: [][]string{{"npm", "run", "test:e2e"}}, GateRetries: &zero, GateTimeout: "90s", StepTimeout: "45m"}}
	g := c.Gate()
	if g.Empty() || g.Retries != 0 || g.Timeout != "1m30s" || g.TimeoutDuration() != 90*time.Second || CommandLine(g.Steps[0]) != "npm run test:e2e" {
		t.Fatalf("gate: %+v", g)
	}
	if d, ok := c.StepTimeout(); !ok || d != 45*time.Minute {
		t.Fatalf("step timeout: %v %v", d, ok)
	}
	// "1m30s" and "90s" are the same gate; another command or limit is not.
	same := ReifuConfig{Workflow: WorkflowModel{GateSteps: [][]string{{"npm", "run", "test:e2e"}}, GateRetries: &zero, GateTimeout: "1m30s"}}
	if !g.Equal(same.Gate()) {
		t.Fatal("normalized timeouts differ")
	}
	c.Workflow.GateSteps[0][2] = "test"
	if g.Equal(c.Gate()) {
		t.Fatal("the gate copied the config's slices")
	}
	if g.Equal(empty.Gate()) {
		t.Fatal("a gate equals the empty gate")
	}
}

func TestGateValidation(t *testing.T) {
	ten, minus := 10, -1
	base := ReifuConfig{Version: 1, Project: ProjectMeta{Name: "Example", Preset: "go-cli"}}
	for _, check := range []struct {
		field string
		w     WorkflowModel
	}{
		{"workflow.gate_steps[0]", WorkflowModel{GateSteps: [][]string{{}}}},
		{"workflow.gate_steps[1]", WorkflowModel{GateSteps: [][]string{{"go"}, {" "}}}},
		{"workflow.gate_steps[0][1]", WorkflowModel{GateSteps: [][]string{{"go", "te\nst"}}}},
		{"workflow.gate_retries", WorkflowModel{GateRetries: &ten}},
		{"workflow.gate_retries", WorkflowModel{GateRetries: &minus}},
		{"workflow.gate_timeout", WorkflowModel{GateTimeout: "3h"}},
		{"workflow.gate_timeout", WorkflowModel{GateTimeout: "soon"}},
		{"workflow.step_timeout", WorkflowModel{StepTimeout: "30s"}},
		{"workflow.step_timeout", WorkflowModel{StepTimeout: "25h"}},
	} {
		c := base
		c.Workflow = check.w
		var failure *ExitError
		if err := c.Validate(); !errors.As(err, &failure) || failure.Field != check.field {
			t.Errorf("%s: %v", check.field, err)
		}
	}
	nine := 9
	base.Workflow = WorkflowModel{GateSteps: [][]string{{"npm", "run", "test:e2e"}}, GateRetries: &nine, GateTimeout: "2h", StepTimeout: "24h"}
	if err := base.Validate(); err != nil {
		t.Fatal(err)
	}
}
