package model

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode"
)

type NotifyMode string

const (
	NotifyOff   NotifyMode = "off"
	NotifyEnd   NotifyMode = "end"
	NotifyPhase NotifyMode = "phase"
)

func (m NotifyMode) Validate() error {
	switch m {
	case "", NotifyOff, NotifyEnd, NotifyPhase:
		return nil
	default:
		return invalid("runner.notify", fmt.Errorf("invalid notification mode %q (want off, end or phase)", m))
	}
}

const PromptPlaceholder = "{prompt}"

type RunnerConfig struct {
	Agent         string              `json:"agent,omitempty"`
	Review        bool                `json:"review,omitempty"`
	ReviewFix     bool                `json:"review_fix,omitempty"`
	ReviewRetries *int                `json:"review_retries,omitempty"`
	Implementer   string              `json:"implementer,omitempty"`
	Reviewer      string              `json:"reviewer,omitempty"`
	Agents        map[string][]string `json:"agents,omitempty"`
	Notify        NotifyMode          `json:"notify,omitempty"`
	// Tools scopes the built-in agents' tools and MCP servers (spec 041).
	Tools *RunnerTools       `json:"tools,omitempty"`
	Hooks *RunnerHooksConfig `json:"hooks,omitempty"`
}

func (c RunnerConfig) EffectiveAgent() string {
	if c.Agent != "" {
		return c.Agent
	}
	return c.Implementer
}

const DefaultReviewRetries = 3

func (c RunnerConfig) EffectiveReviewRetries() int {
	if c.ReviewRetries != nil {
		return *c.ReviewRetries
	}
	return DefaultReviewRetries
}

func ValidateReviewRetries(n int) error {
	if n < 0 || n > 9 {
		return invalid("runner.review_retries", fmt.Errorf("must be between 0 and 9 (got %d)", n))
	}
	return nil
}

func (c RunnerConfig) Validate() error {
	if c.Agent != "" && c.Implementer != "" {
		return invalid("runner.agent", fmt.Errorf("cannot be combined with runner.implementer"))
	}
	if err := ValidateReviewRetries(c.EffectiveReviewRetries()); err != nil {
		return err
	}
	for _, role := range []struct{ field, name string }{
		{"runner.agent", c.Agent}, {"runner.implementer", c.Implementer}, {"runner.reviewer", c.Reviewer},
	} {
		if role.name != "" && !presetPattern.MatchString(role.name) {
			return invalid(role.field, fmt.Errorf("invalid agent name %q", role.name))
		}
	}
	for name, argv := range c.Agents {
		field := fmt.Sprintf("runner.agents[%q]", name)
		if !presetPattern.MatchString(name) {
			return invalid(field, fmt.Errorf("invalid agent name %q", name))
		}
		if len(argv) == 0 || strings.TrimSpace(argv[0]) == "" {
			return invalid(field, fmt.Errorf("must start with a command"))
		}
		if strings.Contains(argv[0], PromptPlaceholder) {
			return invalid(fmt.Sprintf("%s[0]", field), fmt.Errorf("executable must not contain %s", PromptPlaceholder))
		}
		for i, arg := range argv {
			if strings.ContainsFunc(arg, unicode.IsControl) {
				return invalid(fmt.Sprintf("%s[%d]", field, i), fmt.Errorf("contains a control character"))
			}
		}
	}
	if err := c.Tools.validate(); err != nil {
		return err
	}
	if err := c.Hooks.Validate(); err != nil {
		return err
	}
	return c.Notify.Validate()
}

func ValidateRunID(id string) error {
	if !presetPattern.MatchString(id) {
		return invalid("run_id", fmt.Errorf("invalid run ID %q", id))
	}
	return nil
}

type PhaseStatus string

const (
	PhasePending      PhaseStatus = "pending"
	PhaseImplementing PhaseStatus = "implementing"
	PhaseImplemented  PhaseStatus = "implemented"
	PhaseReviewing    PhaseStatus = "reviewing"
	PhaseCompleted    PhaseStatus = "completed"
	PhaseFailed       PhaseStatus = "failed"
	PhaseBlocked      PhaseStatus = "blocked"
)

func (s PhaseStatus) Terminal() bool {
	return s == PhaseCompleted || s == PhaseFailed || s == PhaseBlocked
}

type RunState struct {
	FinalReview          bool             `json:"final_review,omitempty"`
	FinalReviewBase      string           `json:"final_review_base,omitempty"`
	FinalReviewVerdict   string           `json:"final_review_verdict,omitempty"`
	Version              int              `json:"version"`
	RunID                string           `json:"run_id"`
	StartedAt            time.Time        `json:"started_at"`
	UpdatedAt            time.Time        `json:"updated_at"`
	Agent                string           `json:"agent"`
	ReviewFix            bool             `json:"review_fix,omitempty"`
	ReviewRetries        int              `json:"review_retries,omitempty"`
	Reviewer             string           `json:"reviewer"`
	NoReview             bool             `json:"no_review"`
	NoCommit             bool             `json:"no_commit"`
	Notify               NotifyMode       `json:"notify,omitempty"`
	RunDir               string           `json:"run_dir"`
	Phases               []PhaseRunRecord `json:"phases"`
	legacyReviewSettings bool
}

type AgentCommand struct {
	Name     string   `json:"name"`
	Argv     []string `json:"argv"`
	IsCustom bool     `json:"is_custom"`
}

type RunPlan struct {
	CodexTrust string `json:"codex_trust,omitempty"`
	// Trust is each built-in agent's project trust for this run (spec 018).
	Trust         map[string]string `json:"trust,omitempty"`
	StepTimeout   string            `json:"step_timeout,omitempty"`
	Gate          *Gate             `json:"gate,omitempty"`
	Agent         AgentCommand      `json:"agent"`
	ReviewFix     bool              `json:"review_fix,omitempty"`
	ReviewRetries int               `json:"review_retries,omitempty"`
	Reviewer      *AgentCommand     `json:"reviewer,omitempty"`
	Hooks         *RunPlanHooks     `json:"hooks,omitempty"`
	State         RunState          `json:"state"`
}

type RunEventType string

const (
	EventRunPlan        RunEventType = "run_plan"
	EventRunStarted     RunEventType = "run_started"
	EventPhaseStarted   RunEventType = "phase_started"
	EventStepStarted    RunEventType = "step_started"
	EventLog            RunEventType = "log"
	EventHeartbeat      RunEventType = "heartbeat"
	EventCommit         RunEventType = "commit"
	EventStepCompleted  RunEventType = "step_completed"
	EventPhaseCompleted RunEventType = "phase_completed"
	EventPhaseFailed    RunEventType = "phase_failed"
	EventRunCompleted   RunEventType = "run_completed"
	EventRunFailed      RunEventType = "run_failed"

	EventSecretScanFailed RunEventType = "secret_scan_failed"
)

type CommandStatus string

const (
	CommandAllowed CommandStatus = "allowed"
	CommandDenied  CommandStatus = "denied"
	CommandError   CommandStatus = "error"
)

type CommandRecord struct {
	Step     string        `json:"step"`
	Agent    string        `json:"agent"`
	IsCustom bool          `json:"is_custom,omitempty"`
	Tool     string        `json:"tool"`
	Command  string        `json:"command,omitempty"`
	Status   CommandStatus `json:"status"`
	DeniedBy string        `json:"denied_by,omitempty"`
	Error    string        `json:"error,omitempty"`
}

type PhaseCommandsLog struct {
	Version  int             `json:"version"`
	Phase    string          `json:"phase"`
	Commands []CommandRecord `json:"commands"`
}

type RunEvent struct {
	SchemaVersion  int               `json:"schema_version"`
	Type           RunEventType      `json:"type"`
	Timestamp      time.Time         `json:"timestamp"`
	RunID          string            `json:"run_id,omitempty"`
	Phase          string            `json:"phase,omitempty"`
	PhaseIndex     int               `json:"phase_index,omitempty"`
	PhaseTotal     int               `json:"phase_total,omitempty"`
	Step           string            `json:"step,omitempty"`
	Agent          string            `json:"agent,omitempty"`
	Commit         string            `json:"commit,omitempty"`
	Path           string            `json:"path,omitempty"`
	Text           string            `json:"text,omitempty"`
	ElapsedMS      int64             `json:"elapsed_ms"`
	Status         PhaseStatus       `json:"status,omitempty"`
	Error          string            `json:"error,omitempty"`
	NetworkAccess  *bool             `json:"network_access,omitempty"`
	CodexTrust     string            `json:"codex_trust,omitempty"`
	Trust          map[string]string `json:"trust,omitempty"`
	Warning        string            `json:"warning,omitempty"`
	DeniedCommands []string          `json:"denied_commands,omitempty"`
	FailureKind    string            `json:"failure_kind,omitempty"`
	ReviewVerdict  string            `json:"review_verdict,omitempty"`
	LimitAgent     string            `json:"limit_agent,omitempty"`
	LimitUntil     *time.Time        `json:"limit_until,omitempty"`
	LimitMessage   string            `json:"limit_message,omitempty"`
	GateCommand    string            `json:"gate_command,omitempty"`
	Attempt        int               `json:"attempt,omitempty"`
	Timeout        string            `json:"timeout,omitempty"`
	StepTimeout    string            `json:"step_timeout,omitempty"`
	Gate           *Gate             `json:"gate,omitempty"`
	Plan           *RunPlan          `json:"plan,omitempty"`
	State          *RunState         `json:"state,omitempty"`

	Errors      int            `json:"errors,omitempty"`
	Warnings    *int           `json:"warnings,omitempty"`
	RuleCounts  map[string]int `json:"rule_counts,omitempty"`
	PromptBytes int64          `json:"prompt_bytes,omitempty"`
}

// TokenUsage aggregates structured token counts reported by agents such as
// Claude stream-json (spec 049).
type TokenUsage struct {
	InputTokens              int64 `json:"input_tokens,omitempty"`
	OutputTokens             int64 `json:"output_tokens,omitempty"`
	CacheReadInputTokens     int64 `json:"cache_read_input_tokens,omitempty"`
	CacheCreationInputTokens int64 `json:"cache_creation_input_tokens,omitempty"`
}

func (u *TokenUsage) Empty() bool {
	if u == nil {
		return true
	}
	return u.InputTokens <= 0 && u.OutputTokens <= 0 && u.CacheReadInputTokens <= 0 && u.CacheCreationInputTokens <= 0
}

func (u *TokenUsage) Add(other *TokenUsage) {
	if u == nil || other == nil {
		return
	}
	u.InputTokens += other.InputTokens
	u.OutputTokens += other.OutputTokens
	u.CacheReadInputTokens += other.CacheReadInputTokens
	u.CacheCreationInputTokens += other.CacheCreationInputTokens
}

type WorktreeSnapshot struct {
	Head  string            `json:"head"`
	Files map[string]string `json:"files"`
}

type PhaseRunRecord struct {
	ReviewMode string `json:"review_mode,omitempty"`
	// ReviewModeLocked forbids lowering the review mode (spec 037).
	ReviewModeLocked bool `json:"review_mode_locked,omitempty"`
	// ReviewModeDecision is set once the implementer's request is decided.
	ReviewModeDecision *ReviewModeDecision `json:"review_mode_decision,omitempty"`
	// TestSize is the phase's declared test size and TestSizeFinal marks the
	// last phase of the plan, which runs the full tests (spec 043 §2.3-§2.4).
	TestSize        string            `json:"test_size,omitempty"`
	TestSizeFinal   bool              `json:"test_size_final,omitempty"`
	FailureWorktree *WorktreeSnapshot `json:"failure_worktree,omitempty"`
	BaseCommit      string            `json:"base_commit,omitempty"`
	ReviewBase      string            `json:"review_base,omitempty"`
	CommitBase      *string           `json:"commit_base,omitempty"`
	Agent           string            `json:"agent,omitempty"`
	ReviewAttempts  int               `json:"review_attempts,omitempty"`
	File            string            `json:"file"`
	Name            string            `json:"name"`
	Status          PhaseStatus       `json:"status"`
	ImplementCommit string            `json:"implement_commit,omitempty"`
	ReviewCommit    string            `json:"review_commit,omitempty"`
	ImplementLog    string            `json:"implement_log"`
	ReviewReport    string            `json:"review_report"`
	// ReviewVerdict is pass, fail or none from the reviewer's REIFU_REVIEW line.
	ReviewVerdict  string     `json:"review_verdict,omitempty"`
	CommandsLog    string     `json:"commands_log,omitempty"`
	DeniedCommands []string   `json:"denied_commands,omitempty"`
	DurationMS     int64      `json:"duration_ms"`
	ImplementDiff  string     `json:"implement_diff,omitempty"`
	ResumeStep     string     `json:"resume_step,omitempty"`
	Error          string     `json:"error,omitempty"`
	FailureKind    string     `json:"failure_kind,omitempty"`
	LimitAgent     string     `json:"limit_agent,omitempty"`
	LimitUntil     *time.Time `json:"limit_until,omitempty"`
	LimitMessage   string     `json:"limit_message,omitempty"`
	// GateAttempts counts the fixes requested after gate failures in this phase.
	GateAttempts int    `json:"gate_attempts,omitempty"`
	GateCommand  string `json:"gate_command,omitempty"`
	// Timeout is the step timeout that stopped the phase (failure_kind timeout).
	Timeout string `json:"timeout,omitempty"`
	// PromptBytes, AgentCalls, and Usage track prompt size and token usage for
	// this phase (spec 049).
	PromptBytes int64       `json:"prompt_bytes,omitempty"`
	AgentCalls  int         `json:"agent_calls,omitempty"`
	Usage       *TokenUsage `json:"usage,omitempty"`
}

// HasSavedReviewSettings distinguishes old checkpoints from a saved zero retry limit.
func (r RunState) HasSavedReviewSettings() bool {
	return !r.legacyReviewSettings
}

func (r *RunState) UnmarshalJSON(data []byte) error {
	type state RunState
	wire := struct {
		*state
		Implementer *string `json:"implementer"`
		Retries     *int    `json:"review_retries"`
		Fix         *bool   `json:"review_fix"`
	}{state: (*state)(r)}
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	r.legacyReviewSettings = wire.Implementer != nil && wire.Retries == nil && wire.Fix == nil
	r.ReviewFix = wire.Fix != nil && *wire.Fix
	r.ReviewRetries = 0
	if wire.Retries != nil {
		r.ReviewRetries = *wire.Retries
	} else if r.legacyReviewSettings {
		r.ReviewRetries = DefaultReviewRetries
	}
	if r.Agent == "" && wire.Implementer != nil {
		r.Agent = *wire.Implementer
	}
	return nil
}

func (p *PhaseRunRecord) UnmarshalJSON(data []byte) error {
	type record PhaseRunRecord
	wire := struct {
		*record
		ImplementAgent string `json:"implement_agent"`
	}{record: (*record)(p)}
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	if p.Agent == "" {
		p.Agent = wire.ImplementAgent
	}
	return nil
}

type RunSummary struct {
	RunID     string      `json:"run_id"`
	StartedAt time.Time   `json:"started_at"`
	UpdatedAt time.Time   `json:"updated_at"`
	Status    PhaseStatus `json:"status"`
	Completed int         `json:"completed"`
	Total     int         `json:"total"`
}

func (r RunState) Summary() RunSummary {
	summary := RunSummary{RunID: r.RunID, StartedAt: r.StartedAt, UpdatedAt: r.UpdatedAt, Status: PhasePending, Total: len(r.Phases)}
	for _, phase := range r.Phases {
		if phase.Status == PhaseCompleted {
			summary.Completed++
		} else if summary.Status == PhasePending {
			summary.Status = phase.Status
		}
	}
	if r.Phases != nil && summary.Completed == summary.Total {
		summary.Status = PhaseCompleted
		if r.FinalReview && summary.Total > 0 {
			switch r.FinalReviewVerdict {
			case "":
				summary.Status = PhasePending
			case "pass":
			default:
				summary.Status = PhaseFailed
			}
		}
	}
	return summary
}
