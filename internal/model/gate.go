package model

import (
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
)

// Failure kinds recorded on phases and run_failed events (ADR-017).
const (
	FailureGateFailed     = "gate_failed"
	FailureGateUnapproved = "gate_unapproved"
	FailureTimeout        = "timeout"
	// FailureReviewFailed and FailureImplementIncomplete come from the
	// agents' report lines (spec 022).
	FailureReviewFailed        = "review_failed"
	FailureImplementIncomplete = "implement_incomplete"
)

const (
	DefaultGateRetries = 9
	MaxGateRetries     = 9
	DefaultGateTimeout = 15 * time.Minute
	MaxGateTimeout     = 2 * time.Hour
	MinStepTimeout     = time.Minute
	MaxStepTimeout     = 24 * time.Hour
)

// Gate is the effective gate configuration: the commands reifu runs outside
// the agent sandboxes before committing a step, and how it asks for fixes.
type Gate struct {
	Steps   [][]string `json:"gate_steps"`
	Retries int        `json:"gate_retries"`
	Timeout string     `json:"gate_timeout"`
	// TestSizes are workflow.gate_test_sizes (spec 043 §2.7). An approval
	// recorded before they existed has none.
	TestSizes TestSizes `json:"gate_test_sizes,omitempty"`
}

// Empty reports whether no gate command is configured.
func (g Gate) Empty() bool { return len(g.Steps) == 0 && len(g.TestSizes) == 0 }

// Equal compares the commands and limits exactly; nil and empty test sizes
// are equal.
func (g Gate) Equal(other Gate) bool {
	return g.Retries == other.Retries && g.Timeout == other.Timeout &&
		slices.EqualFunc(g.Steps, other.Steps, func(a, b []string) bool { return slices.Equal(a, b) }) &&
		g.TestSizes.Equal(other.TestSizes)
}

// TimeoutDuration parses the normalized timeout.
func (g Gate) TimeoutDuration() time.Duration {
	d, err := time.ParseDuration(g.Timeout)
	if err != nil {
		return DefaultGateTimeout
	}
	return d
}

// GateStatus is a project's gate and its approval (reifu gate --json and
// status --json).
type GateStatus struct {
	Gate       Gate       `json:"gate"`
	Approved   *Gate      `json:"approved,omitempty"`
	ApprovedAt *time.Time `json:"approved_at,omitempty"`
	// IsApproved is true when the gate may run: it is empty or equals the
	// approval.
	IsApproved bool `json:"is_approved"`
}

// CommandLine joins a gate step for display.
func CommandLine(step []string) string { return strings.Join(step, " ") }

// Gate returns the effective gate configuration with defaults applied.
func (c ReifuConfig) Gate() Gate {
	gate := Gate{Retries: DefaultGateRetries, Timeout: DefaultGateTimeout.String()}
	for _, step := range c.Workflow.GateSteps {
		gate.Steps = append(gate.Steps, slices.Clone(step))
	}
	gate.TestSizes = c.Workflow.GateTestSizes.Clone()
	if c.Workflow.GateRetries != nil {
		gate.Retries = *c.Workflow.GateRetries
	}
	if d, err := time.ParseDuration(c.Workflow.GateTimeout); err == nil && c.Workflow.GateTimeout != "" {
		gate.Timeout = d.String()
	}
	return gate
}

// StepTimeout returns workflow.step_timeout, or false when it is not set.
func (c ReifuConfig) StepTimeout() (time.Duration, bool) {
	if c.Workflow.StepTimeout == "" {
		return 0, false
	}
	d, err := time.ParseDuration(c.Workflow.StepTimeout)
	return d, err == nil
}

func (w WorkflowModel) validateGate() error {
	for i, step := range w.GateSteps {
		if len(step) == 0 || strings.TrimSpace(step[0]) == "" {
			return invalid(fmt.Sprintf("workflow.gate_steps[%d]", i), fmt.Errorf("gate step must start with a command"))
		}
		for j, arg := range step {
			if strings.ContainsFunc(arg, unicode.IsControl) {
				return invalid(fmt.Sprintf("workflow.gate_steps[%d][%d]", i, j), fmt.Errorf("contains a control character"))
			}
		}
	}
	if w.GateRetries != nil && (*w.GateRetries < 0 || *w.GateRetries > MaxGateRetries) {
		return invalid("workflow.gate_retries", fmt.Errorf("must be between 0 and %d", MaxGateRetries))
	}
	if w.GateTimeout != "" {
		d, err := time.ParseDuration(w.GateTimeout)
		if err != nil || d < time.Second || d > MaxGateTimeout {
			return invalid("workflow.gate_timeout", fmt.Errorf("must be a duration between 1s and %s", MaxGateTimeout))
		}
	}
	if w.StepTimeout != "" {
		d, err := time.ParseDuration(w.StepTimeout)
		if err != nil || d < MinStepTimeout || d > MaxStepTimeout {
			return invalid("workflow.step_timeout", fmt.Errorf("must be a duration between %s and %s", MinStepTimeout, MaxStepTimeout))
		}
	}
	return nil
}
