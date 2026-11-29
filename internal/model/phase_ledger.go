package model

import "time"

// PhaseLedgerPath is the project-relative path of the Git-tracked phase ledger.
const PhaseLedgerPath = "prompts/phases/completed.json"

// LedgerStatus is the status recorded for one phase in the phase ledger.
type LedgerStatus string

const (
	LedgerCompleted LedgerStatus = "completed"
	LedgerPending   LedgerStatus = "pending"
)

// LedgerSource records why a ledger entry was written.
type LedgerSource string

const (
	LedgerSourceRun     LedgerSource = "run"
	LedgerSourceManual  LedgerSource = "manual"
	LedgerSourceHistory LedgerSource = "history"
)

// PhaseLedger is prompts/phases/completed.json.
type PhaseLedger struct {
	Version int                         `json:"version"`
	Phases  map[string]PhaseLedgerEntry `json:"phases"`
}

// PhaseLedgerEntry is one phase in the phase ledger. At is UTC with second precision.
type PhaseLedgerEntry struct {
	Status LedgerStatus `json:"status"`
	At     time.Time    `json:"at"`
	Source LedgerSource `json:"source"`
	RunID  string       `json:"run_id,omitempty"`
}

// PhaseDecisionSource names what decided a phase's completion status.
type PhaseDecisionSource string

const (
	DecidedByLedger PhaseDecisionSource = "ledger"
	DecidedByRun    PhaseDecisionSource = "run"
	DecidedByNone   PhaseDecisionSource = "none"
)

// PhaseListEntry is one phase in `reifu phase list --json`.
type PhaseListEntry struct {
	Name            string              `json:"name"`
	Status          LedgerStatus        `json:"status"`
	DecidedBy       PhaseDecisionSource `json:"decided_by"`
	At              *time.Time          `json:"at,omitempty"`
	RunID           string              `json:"run_id,omitempty"`
	ImplementCommit string              `json:"implement_commit,omitempty"`
	ReviewCommit    string              `json:"review_commit,omitempty"`
}

// PhaseListReport is the output of `reifu phase list --json`.
type PhaseListReport struct {
	Root    string           `json:"root"`
	Phases  []PhaseListEntry `json:"phases"`
	Orphans []string         `json:"orphans"`
}

// PhaseMarkReport is the output of `reifu phase mark|unmark --json`.
type PhaseMarkReport struct {
	Root      string   `json:"root"`
	Changed   []string `json:"changed"`
	Unchanged []string `json:"unchanged"`
	Commit    string   `json:"commit"`
	DryRun    bool     `json:"dry_run"`
}
