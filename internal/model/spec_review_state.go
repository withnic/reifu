package model

import "time"

type SpecReviewStatus string

const (
	SpecReviewRunning   SpecReviewStatus = "running"
	SpecReviewCompleted SpecReviewStatus = "completed"
	SpecReviewFailed    SpecReviewStatus = "failed"
	SpecReviewBlocked   SpecReviewStatus = "blocked"
)

type SpecReviewPlan struct {
	Root          string     `json:"root"`
	Agent         string     `json:"agent"`
	Reviewer      string     `json:"reviewer"`
	ReviewFix     bool       `json:"review_fix"`
	ReviewRetries int        `json:"review_retries"`
	NoCommit      bool       `json:"no_commit"`
	Notify        NotifyMode `json:"notify"`
	Timeout       string     `json:"timeout"`
	Phases        []string   `json:"phases"`
	Specs         []string   `json:"specs"`
	DesignDocs    []string   `json:"design_docs"`
}

type SpecReviewRecord struct {
	Version        int              `json:"version"`
	ReviewID       string           `json:"review_id"`
	ReviewDir      string           `json:"review_dir"`
	StartedAt      time.Time        `json:"started_at"`
	UpdatedAt      time.Time        `json:"updated_at"`
	Status         SpecReviewStatus `json:"status"`
	Agent          string           `json:"agent"`
	Reviewer       string           `json:"reviewer"`
	ReviewFix      bool             `json:"review_fix"`
	ReviewRetries  int              `json:"review_retries"`
	NoCommit       bool             `json:"no_commit"`
	Notify         NotifyMode       `json:"notify"`
	Phases         []string         `json:"phases"`
	Specs          []string         `json:"specs"`
	DesignDocs     []string         `json:"design_docs"`
	ChangedFiles   []string         `json:"changed_files"`
	ReviewReport   string           `json:"review_report"`
	ReviewVerdict  string           `json:"review_verdict"`
	ReviewAttempts int              `json:"review_attempts"`
	Commit         string           `json:"commit"`
	Error          string           `json:"error,omitempty"`
	FailureKind    string           `json:"failure_kind,omitempty"`
	DeniedCommands []string         `json:"denied_commands,omitempty"`
	LimitAgent     string           `json:"limit_agent,omitempty"`
	LimitUntil     *time.Time       `json:"limit_until,omitempty"`
	LimitMessage   string           `json:"limit_message,omitempty"`
}

type SpecReviewEventType string

const (
	EventSpecReviewPlan             SpecReviewEventType = "spec_review_plan"
	EventSpecReviewStarted          SpecReviewEventType = "spec_review_started"
	EventSpecReviewStepStarted      SpecReviewEventType = "step_started"
	EventSpecReviewLog              SpecReviewEventType = "log"
	EventSpecReviewHeartbeat        SpecReviewEventType = "heartbeat"
	EventSpecReviewStepCompleted    SpecReviewEventType = "step_completed"
	EventSpecReviewSecretScanFailed SpecReviewEventType = "secret_scan_failed"
	EventSpecReviewCommit           SpecReviewEventType = "commit"
	EventSpecReviewCompleted        SpecReviewEventType = "spec_review_completed"
	EventSpecReviewFailed           SpecReviewEventType = "spec_review_failed"
)

type SpecReviewEvent struct {
	SchemaVersion  int                 `json:"schema_version"`
	Type           SpecReviewEventType `json:"type"`
	Timestamp      time.Time           `json:"timestamp"`
	ReviewID       string              `json:"review_id"`
	Step           string              `json:"step,omitempty"`
	Agent          string              `json:"agent,omitempty"`
	Attempt        int                 `json:"attempt,omitempty"`
	Status         SpecReviewStatus    `json:"status,omitempty"`
	Text           string              `json:"text,omitempty"`
	Path           string              `json:"path,omitempty"`
	Commit         string              `json:"commit,omitempty"`
	ElapsedMS      int64               `json:"elapsed_ms"`
	Error          string              `json:"error,omitempty"`
	FailureKind    string              `json:"failure_kind,omitempty"`
	DeniedCommands []string            `json:"denied_commands,omitempty"`
	Plan           *SpecReviewPlan     `json:"plan,omitempty"`
	Record         *SpecReviewRecord   `json:"record,omitempty"`
}
