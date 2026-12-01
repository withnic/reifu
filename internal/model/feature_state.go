package model

import "time"

type FeatureStatus string

const (
	FeaturePlanning     FeatureStatus = "planning"
	FeatureWaitingInput FeatureStatus = "waiting_input"
	FeatureReviewing    FeatureStatus = "reviewing"
	FeatureCommitting   FeatureStatus = "committing"
	FeatureCompleted    FeatureStatus = "completed"
	FeatureFailed       FeatureStatus = "failed"
	FeatureBlocked      FeatureStatus = "blocked"
)

type FeatureTurn struct {
	Number    int       `json:"number"`
	Role      string    `json:"role"`
	At        time.Time `json:"at"`
	Questions []string  `json:"questions,omitempty"`
	Message   string    `json:"message,omitempty"`
	Log       string    `json:"log,omitempty"`
}

type FeatureSession struct {
	Version          int           `json:"version"`
	SessionID        string        `json:"session_id"`
	SessionDir       string        `json:"session_dir"`
	StartedAt        time.Time     `json:"started_at"`
	UpdatedAt        time.Time     `json:"updated_at"`
	Status           FeatureStatus `json:"status"`
	Agent            string        `json:"agent"`
	Reviewer         string        `json:"reviewer"`
	NoReview         bool          `json:"no_review"`
	NoCommit         bool          `json:"no_commit"`
	ReviewFix        bool          `json:"review_fix"`
	ReviewRetries    int           `json:"review_retries"`
	Notify           NotifyMode    `json:"notify"`
	Request          string        `json:"request"`
	RequestFile      string        `json:"request_file"`
	BaseCommit       string        `json:"base_commit"`
	Turns            []FeatureTurn `json:"turns,omitempty"`
	PendingQuestions []string      `json:"pending_questions,omitempty"`
	PendingMessage   string        `json:"pending_message,omitempty"`
	SpecFiles        []string      `json:"spec_files,omitempty"`
	PhaseFiles       []string      `json:"phase_files,omitempty"`
	ChangedFiles     []string      `json:"changed_files,omitempty"`
	ReviewReport     string        `json:"review_report,omitempty"`
	ReviewVerdict    string        `json:"review_verdict,omitempty"`
	ReviewAttempts   int           `json:"review_attempts,omitempty"`
	Commit           string        `json:"commit,omitempty"`
	Error            string        `json:"error,omitempty"`
	FailureKind      string        `json:"failure_kind,omitempty"`
	DeniedCommands   []string      `json:"denied_commands,omitempty"`
	LimitAgent       string        `json:"limit_agent,omitempty"`
	LimitUntil       *time.Time    `json:"limit_until,omitempty"`
	LimitMessage     string        `json:"limit_message,omitempty"`
	Timeout          string        `json:"timeout,omitempty"`
}

type FeaturePlan struct {
	Agent         AgentCommand      `json:"agent"`
	Reviewer      *AgentCommand     `json:"reviewer"`
	NoReview      bool              `json:"no_review"`
	NoCommit      bool              `json:"no_commit"`
	ReviewFix     bool              `json:"review_fix"`
	ReviewRetries int               `json:"review_retries"`
	StepTimeout   string            `json:"step_timeout,omitempty"`
	CodexTrust    string            `json:"codex_trust,omitempty"`
	Trust         map[string]string `json:"trust,omitempty"`
	Session       FeatureSession    `json:"session,omitempty"`
}

type FeatureEventType string

const (
	EventFeaturePlan             FeatureEventType = "feature_plan"
	EventFeatureStarted          FeatureEventType = "feature_started"
	EventFeatureStepStarted      FeatureEventType = "step_started"
	EventFeatureLog              FeatureEventType = "log"
	EventFeatureHeartbeat        FeatureEventType = "heartbeat"
	EventFeatureStepCompleted    FeatureEventType = "step_completed"
	EventFeatureSecretScanFailed FeatureEventType = "secret_scan_failed"
	EventFeatureCommit           FeatureEventType = "commit"
	EventFeatureWaitingInput     FeatureEventType = "feature_waiting_input"
	EventFeatureCompleted        FeatureEventType = "feature_completed"
	EventFeatureFailed           FeatureEventType = "feature_failed"
)

type FeatureEvent struct {
	SchemaVersion  int               `json:"schema_version"`
	Type           FeatureEventType  `json:"type"`
	Timestamp      time.Time         `json:"timestamp"`
	SessionID      string            `json:"session_id"`
	ElapsedMS      int64             `json:"elapsed_ms"`
	Session        *FeatureSession   `json:"session,omitempty"`
	Plan           *FeaturePlan      `json:"plan,omitempty"`
	NetworkAccess  *bool             `json:"network_access,omitempty"`
	CodexTrust     string            `json:"codex_trust,omitempty"`
	Trust          map[string]string `json:"trust,omitempty"`
	StepTimeout    string            `json:"step_timeout,omitempty"`
	Step           string            `json:"step,omitempty"`
	Agent          string            `json:"agent,omitempty"`
	Attempt        int               `json:"attempt,omitempty"`
	Path           string            `json:"path,omitempty"`
	Warning        string            `json:"warning,omitempty"`
	Text           string            `json:"text,omitempty"`
	Errors         int               `json:"errors,omitempty"`
	Warnings       *int              `json:"warnings,omitempty"`
	RuleCounts     map[string]int    `json:"rule_counts,omitempty"`
	Commit         string            `json:"commit,omitempty"`
	Questions      []string          `json:"questions,omitempty"`
	Message        string            `json:"message,omitempty"`
	Status         FeatureStatus     `json:"status,omitempty"`
	Error          string            `json:"error,omitempty"`
	FailureKind    string            `json:"failure_kind,omitempty"`
	DeniedCommands []string          `json:"denied_commands,omitempty"`
	LimitAgent     string            `json:"limit_agent,omitempty"`
	LimitUntil     *time.Time        `json:"limit_until,omitempty"`
	LimitMessage   string            `json:"limit_message,omitempty"`
	Timeout        string            `json:"timeout,omitempty"`
}
