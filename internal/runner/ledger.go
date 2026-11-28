package runner

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/withnic/reifu/internal/fsx"
	"github.com/withnic/reifu/internal/model"
)

const ledgerPath = model.PhaseLedgerPath

// loadLedger reads prompts/phases/completed.json. A missing ledger returns
// (nil, nil); a malformed one returns an error so callers can decide whether
// to skip it (status) or refuse to overwrite it (run, phase).
func loadLedger(root string) (*model.PhaseLedger, error) {
	data, err := readText(root, ledgerPath)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read phase ledger %q: %w", ledgerPath, err)
	}
	ledger, err := decodeLedger(data)
	if err != nil {
		return nil, fmt.Errorf("invalid phase ledger %q: %w", ledgerPath, err)
	}
	return ledger, nil
}

func decodeLedger(data []byte) (*model.PhaseLedger, error) {
	var raw struct {
		Version int             `json:"version"`
		Phases  json.RawMessage `json:"phases"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	if raw.Version != 1 {
		return nil, fmt.Errorf("unsupported version %d", raw.Version)
	}
	ledger := &model.PhaseLedger{Version: 1, Phases: map[string]model.PhaseLedgerEntry{}}
	if len(raw.Phases) == 0 {
		return nil, fmt.Errorf("missing phases")
	}
	// Walk the object token by token so exact duplicate keys are detected too.
	dec := json.NewDecoder(bytes.NewReader(raw.Phases))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil, fmt.Errorf("phases must be an object")
	}
	seen := make(map[string]string)
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		name, _ := tok.(string)
		var entry model.PhaseLedgerEntry
		if err := dec.Decode(&entry); err != nil {
			return nil, fmt.Errorf("phase %q: %w", name, err)
		}
		if _, err := phaseRecord("", name+".md"); err != nil {
			return nil, fmt.Errorf("invalid phase name %q", name)
		}
		key := strings.ToLower(name)
		if prior, ok := seen[key]; ok {
			return nil, fmt.Errorf("duplicate phase %q (also %q)", name, prior)
		}
		seen[key] = name
		if err := validateLedgerEntry(entry); err != nil {
			return nil, fmt.Errorf("phase %q: %w", name, err)
		}
		ledger.Phases[name] = entry
	}
	if _, err := dec.Token(); err != nil {
		return nil, err
	}
	return ledger, nil
}

func validateLedgerEntry(entry model.PhaseLedgerEntry) error {
	switch entry.Status {
	case model.LedgerCompleted, model.LedgerPending:
	default:
		return fmt.Errorf("invalid status %q", entry.Status)
	}
	if entry.At.IsZero() {
		return fmt.Errorf("missing at")
	}
	switch entry.Source {
	case model.LedgerSourceRun, model.LedgerSourceHistory:
		if err := model.ValidateRunID(entry.RunID); err != nil {
			return fmt.Errorf("source %q: %w", entry.Source, err)
		}
	case model.LedgerSourceManual:
		if entry.RunID != "" {
			return fmt.Errorf("source %q must not have run_id", entry.Source)
		}
	default:
		return fmt.Errorf("invalid source %q", entry.Source)
	}
	return nil
}

func encodeLedger(ledger *model.PhaseLedger) ([]byte, error) {
	out := model.PhaseLedger{Version: 1, Phases: make(map[string]model.PhaseLedgerEntry, len(ledger.Phases))}
	for name, entry := range ledger.Phases {
		entry.At = entry.At.UTC().Truncate(time.Second)
		out.Phases[name] = entry
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	// encoding/json writes map keys in ascending byte order.
	if err := enc.Encode(out); err != nil {
		return nil, fmt.Errorf("encode phase ledger: %w", err)
	}
	return buf.Bytes(), nil
}

func writeLedger(root string, ledger *model.PhaseLedger) error {
	data, err := encodeLedger(ledger)
	if err != nil {
		return err
	}
	if err := fsx.WriteFileAtomic(root, ledgerPath, data); err != nil {
		return fmt.Errorf("write phase ledger %q: %w", ledgerPath, err)
	}
	return nil
}

// ledgerEntry returns the entry whose name matches case-insensitively.
func ledgerEntry(ledger *model.PhaseLedger, name string) (string, model.PhaseLedgerEntry, bool) {
	if ledger == nil {
		return "", model.PhaseLedgerEntry{}, false
	}
	if entry, ok := ledger.Phases[name]; ok {
		return name, entry, true
	}
	for stored, entry := range ledger.Phases {
		if strings.EqualFold(stored, name) {
			return stored, entry, true
		}
	}
	return "", model.PhaseLedgerEntry{}, false
}

// setLedgerEntry stores entry under the phase file's spelling of name.
func setLedgerEntry(ledger *model.PhaseLedger, name string, entry model.PhaseLedgerEntry) {
	for stored := range ledger.Phases {
		if strings.EqualFold(stored, name) {
			delete(ledger.Phases, stored)
		}
	}
	entry.At = entry.At.UTC().Truncate(time.Second)
	ledger.Phases[name] = entry
}

// ledgerForWrite loads the ledger for modification and reports whether the
// ledger file already existed on disk. When it does not exist yet, completed
// phases are first imported from run history (spec 007 §3.5).
func ledgerForWrite(root string, warn io.Writer) (*model.PhaseLedger, bool, error) {
	ledger, err := loadLedger(root)
	if err != nil {
		return nil, false, err
	}
	if ledger != nil {
		return ledger, true, nil
	}
	ledger = &model.PhaseLedger{Version: 1, Phases: map[string]model.PhaseLedgerEntry{}}
	phases, err := discoverOptional(root, "", false)
	if err != nil {
		return nil, false, err
	}
	names := make([]string, len(phases))
	for i, phase := range phases {
		names[i] = phase.Name
	}
	latest, _ := latestPhaseRuns(loadRunHistory(root, warn, false), names)
	for _, name := range names {
		if hist, ok := latest[strings.ToLower(name)]; ok && hist.phase.Status == model.PhaseCompleted {
			setLedgerEntry(ledger, name, model.PhaseLedgerEntry{
				Status: model.LedgerCompleted, At: hist.startedAt, Source: model.LedgerSourceHistory, RunID: hist.runID,
			})
		}
	}
	return ledger, false, nil
}

type historyPhase struct {
	runID     string
	startedAt time.Time
	phase     model.PhaseRunRecord
}

// latestPhaseRuns returns, per lowercased phase name, the phase record from
// the newest run that includes it (spec 006 §3.1), plus each run's start time.
func latestPhaseRuns(runs []model.RunState, phaseNames []string) (map[string]historyPhase, map[string]time.Time) {
	latest := make(map[string]historyPhase)
	starts := make(map[string]time.Time, len(runs))
	remaining := make(map[string]struct{}, len(phaseNames))
	for _, name := range phaseNames {
		remaining[strings.ToLower(name)] = struct{}{}
	}
	for _, run := range runs {
		starts[run.RunID] = run.StartedAt
		for _, phase := range run.Phases {
			key := strings.ToLower(phase.Name)
			if _, ok := remaining[key]; !ok {
				continue
			}
			delete(remaining, key)
			latest[key] = historyPhase{runID: run.RunID, startedAt: run.StartedAt, phase: phase}
		}
	}
	return latest, starts
}

type phaseDecision struct {
	completed bool
	decidedBy model.PhaseDecisionSource
	at        time.Time
	runID     string
	history   *historyPhase
}

// decidePhase combines the ledger entry and the newest run (spec 007 §3.2).
func decidePhase(entry *model.PhaseLedgerEntry, hist *historyPhase, starts map[string]time.Time) phaseDecision {
	d := phaseDecision{decidedBy: model.DecidedByNone, history: hist}
	useLedger := entry != nil && (hist == nil || ledgerIsNewer(*entry, *hist, starts))
	switch {
	case useLedger:
		d.completed, d.decidedBy, d.at, d.runID = entry.Status == model.LedgerCompleted, model.DecidedByLedger, entry.At, entry.RunID
	case hist != nil:
		d.completed, d.decidedBy, d.at, d.runID = hist.phase.Status == model.PhaseCompleted, model.DecidedByRun, hist.startedAt, hist.runID
	}
	return d
}

func ledgerIsNewer(entry model.PhaseLedgerEntry, hist historyPhase, starts map[string]time.Time) bool {
	if entry.RunID != "" && entry.RunID == hist.runID {
		// The entry was written by this run. They only disagree when the run
		// stopped after writing the ledger but before completing the phase.
		return (entry.Status == model.LedgerCompleted) == (hist.phase.Status == model.PhaseCompleted)
	}
	// The ledger stores seconds, so compare both timestamps at second precision.
	switch entry.At.UTC().Truncate(time.Second).Compare(hist.startedAt.UTC().Truncate(time.Second)) {
	case 1:
		return true
	case -1:
		return false
	}
	// Within the same second, a run that started after the run which wrote the
	// entry is newer. Otherwise the ledger wins the tie.
	if start, ok := starts[entry.RunID]; ok && entry.RunID != "" && hist.startedAt.After(start) {
		return false
	}
	return true
}

// decidePhases evaluates every name; keys are lowercased phase names.
func decidePhases(root string, names []string, ledger *model.PhaseLedger, warn io.Writer) map[string]phaseDecision {
	decisions := make(map[string]phaseDecision, len(names))
	if len(names) == 0 {
		return decisions
	}
	latest, starts := latestPhaseRuns(loadRunHistory(root, warn, ledger == nil), names)
	for _, name := range names {
		key := strings.ToLower(name)
		var entry *model.PhaseLedgerEntry
		if _, value, ok := ledgerEntry(ledger, name); ok {
			entry = &value
		}
		var hist *historyPhase
		if value, ok := latest[key]; ok {
			hist = &value
		}
		decisions[key] = decidePhase(entry, hist, starts)
	}
	return decisions
}
