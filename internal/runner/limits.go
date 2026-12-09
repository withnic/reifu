package runner

import (
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/withnic/reifu/internal/limits"
	"github.com/withnic/reifu/internal/model"
)

// UsageLimitError is a step that failed because a built-in agent hit its
// usage limit.
type UsageLimitError struct {
	Agent   string
	Until   *time.Time
	Message string
}

func (e *UsageLimitError) Error() string {
	if e.Until == nil {
		return fmt.Sprintf("%s hit its usage limit; the reset time is unknown", e.Agent)
	}
	return fmt.Sprintf("%s hit its usage limit; try again after %s", e.Agent, e.Until.Format(time.RFC3339))
}

// ActiveLimitError refuses a run whose agent is still at its usage limit.
type ActiveLimitError struct {
	Agent string
	Limit model.AgentLimit
}

func (e *ActiveLimitError) Error() string {
	when := "(reset time unknown, detected " + FormatLimitTime(e.Limit.DetectedAt) + ")"
	if e.Limit.Until != nil {
		when = "until " + FormatLimitTime(*e.Limit.Until)
	}
	return fmt.Sprintf("%s is at its usage limit %s; choose another agent or run \"reifu limits clear %s\"", e.Agent, when, e.Agent)
}

// FormatLimitTime shows a reset time in local time with its offset.
func FormatLimitTime(t time.Time) string {
	return t.Local().Format("2006-01-02 15:04 (-07:00)")
}

// LimitOf returns the usage limit behind err, if any.
func LimitOf(err error) (agent string, until *time.Time, ok bool) {
	var used *UsageLimitError
	if errors.As(err, &used) {
		return used.Agent, used.Until, true
	}
	var active *ActiveLimitError
	if errors.As(err, &active) {
		return active.Agent, active.Limit.Until, true
	}
	return "", nil, false
}

func (e *execution) limitStore() limits.Store { return limits.Store{Dir: e.LimitsDir} }

// checkLimits refuses agents that are still at their usage limit. A dry run
// only warns.
func (e *execution) checkLimits() error {
	if e.LimitsDir == "" {
		return nil
	}
	active, err := e.limitStore().Active(time.Now())
	if err != nil {
		fmt.Fprintf(e.Diagnostics, "warning: %v\n", err)
	}
	agents := []AgentCommand{e.implementer}
	if !e.run.NoReview || e.run.FinalReview {
		agents = append(agents, e.reviewer)
	}
	for _, a := range agents {
		if a.IsCustom || a.Name == "" {
			continue
		}
		limit, ok := active[a.Name]
		if !ok {
			continue
		}
		refused := &ActiveLimitError{Agent: a.Name, Limit: limit}
		if e.DryRun {
			fmt.Fprintf(e.Diagnostics, "warning: %v\n", refused)
			continue
		}
		return refused
	}
	return nil
}

// usageLimit turns a failed built-in agent step into a UsageLimitError when
// its output shows a usage limit, and records the limit for the user.
func (e *execution) usageLimit(a AgentCommand, output []byte) *UsageLimitError {
	if a.IsCustom {
		return nil
	}
	now := time.Now()
	d, ok := limits.Detect(a.Name, output, now)
	if !ok {
		return nil
	}
	record := model.AgentLimit{DetectedAt: now.UTC().Truncate(time.Second), Until: d.Until, Message: d.Message,
		Project: e.Root, RunID: e.run.RunID}
	if err := e.limitStore().Record(a.Name, record); err != nil {
		fmt.Fprintf(e.Diagnostics, "warning: record usage limit: %v\n", err)
	}
	return &UsageLimitError{Agent: a.Name, Until: d.Until, Message: d.Message}
}

// clearLimit drops a recorded limit after the agent finished a step.
func (e *execution) clearLimit(a AgentCommand) {
	if a.IsCustom {
		return
	}
	if _, err := e.limitStore().Clear(a.Name); err != nil {
		fmt.Fprintf(e.Diagnostics, "warning: clear usage limit: %v\n", err)
	}
}

// tailBuffer keeps the last limits.MaxScanBytes of an attempt's output.
type tailBuffer struct {
	mu   sync.Mutex
	data []byte
}

var _ io.Writer = (*tailBuffer)(nil)

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.data = append(t.data, p...)
	if over := len(t.data) - limits.MaxScanBytes; over > 0 {
		t.data = append(t.data[:0], t.data[over:]...)
	}
	return len(p), nil
}

func (t *tailBuffer) Bytes() []byte {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]byte(nil), t.data...)
}

// applyLimit records why the phase failed: a usage limit (ADR-016), a gate
// that kept failing or a step timeout (ADR-017). A nil err clears it.
func applyLimit(phase *model.PhaseRunRecord, err error) {
	phase.FailureKind, phase.LimitAgent, phase.LimitUntil, phase.LimitMessage = "", "", nil, ""
	phase.Timeout = ""
	if err == nil {
		phase.GateCommand = ""
	}
	var used *UsageLimitError
	if errors.As(err, &used) {
		phase.FailureKind, phase.LimitAgent, phase.LimitUntil, phase.LimitMessage = model.FailureUsageLimit, used.Agent, used.Until, used.Message
		return
	}
	if kind, command, timeout := FailureOf(err); kind != "" {
		phase.FailureKind, phase.Timeout = kind, timeout
		if command != "" {
			phase.GateCommand = command
		}
	}
}
