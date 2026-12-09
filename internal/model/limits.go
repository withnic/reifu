package model

import "time"

// FailureUsageLimit marks a phase that stopped because a built-in agent hit
// its usage limit.
const FailureUsageLimit = "usage_limit"

// AgentLimit is the latest usage limit recorded for one agent. Until is nil
// when the agent's message did not say when it resets.
type AgentLimit struct {
	DetectedAt time.Time  `json:"detected_at"`
	Until      *time.Time `json:"until,omitempty"`
	Message    string     `json:"message"`
	Project    string     `json:"project,omitempty"`
	RunID      string     `json:"run_id,omitempty"`
}

// Active reports whether the limit still applies at now.
func (l AgentLimit) Active(now time.Time) bool {
	if l.Until != nil {
		return now.Before(*l.Until)
	}
	return now.Before(l.DetectedAt.Add(5 * time.Hour))
}
