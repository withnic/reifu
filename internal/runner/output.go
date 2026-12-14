package runner

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/withnic/reifu/internal/model"
)

// agentResultError records a non-success terminal result parsed from Claude or
// agy structured output. Error keeps the first line of child output for disk
// logs and verbose runs; ShortError omits child output for concise CLI display.
type agentResultError struct {
	Agent  string
	Status string
	Detail string
}

func (e *agentResultError) Error() string {
	if e.Agent == "agy" {
		return fmt.Sprintf("agy reported status %q: %s", e.Status, e.Detail)
	}
	return fmt.Sprintf("%s reported %q: %s", e.Agent, e.Status, e.Detail)
}

func (e *agentResultError) ShortError() string {
	if e.Agent == "agy" {
		return fmt.Sprintf("agy reported status %q", e.Status)
	}
	return fmt.Sprintf("%s reported %q", e.Agent, e.Status)
}

// ShortError returns a display-safe copy of err that omits child process
// output, reviewer body text, and failure tails while preserving its ExitCode.
func ShortError(err error) error {
	if err == nil {
		return nil
	}
	var exitErr *model.ExitError
	if errors.As(err, &exitErr) {
		if err == exitErr {
			return &model.ExitError{
				Code:  exitErr.Code,
				Field: exitErr.Field,
				Err:   errors.New(shortErrorMessage(exitErr.Err)),
			}
		}
		return &model.ExitError{Code: exitErr.Code, Err: errors.New(shortErrorMessage(err))}
	}
	return errors.New(shortErrorMessage(err))
}

func shortErrorMessage(err error) string {
	if err == nil {
		return ""
	}
	if exitErr, ok := err.(*model.ExitError); ok {
		inner := shortErrorMessage(exitErr.Err)
		if exitErr.Field != "" {
			if inner == "" {
				return exitErr.Field
			}
			return exitErr.Field + ": " + inner
		}
		return inner
	}
	if joined, ok := err.(interface{ Unwrap() []error }); ok {
		parts := make([]string, 0, len(joined.Unwrap()))
		for _, sub := range joined.Unwrap() {
			if text := shortErrorMessage(sub); text != "" {
				parts = append(parts, text)
			}
		}
		return strings.Join(parts, "\n")
	}
	if se, ok := err.(interface{ ShortError() string }); ok {
		return se.ShortError()
	}
	var reviewErr *ReviewFailedError
	if errors.As(err, &reviewErr) {
		return strings.ReplaceAll(err.Error(), reviewErr.Error(), reviewErr.ShortError())
	}
	var incompleteErr *ImplementIncompleteError
	if errors.As(err, &incompleteErr) {
		return strings.ReplaceAll(err.Error(), incompleteErr.Error(), incompleteErr.ShortError())
	}
	var resErr *agentResultError
	if errors.As(err, &resErr) {
		return strings.ReplaceAll(err.Error(), resErr.Error(), resErr.ShortError())
	}
	return err.Error()
}

// SanitizeStateForDisplay returns a copy of state whose phase failure fields
// replace child-process output with short reasons, leaving the persisted state
// on disk untouched (spec 044).
func SanitizeStateForDisplay(state model.RunState, runErr error) model.RunState {
	state.Phases = slices.Clone(state.Phases)
	var exitErr *model.ExitError
	hasExitErr := runErr != nil && errors.As(runErr, &exitErr)
	for i := range state.Phases {
		p := &state.Phases[i]
		if p.LimitMessage != "" {
			p.LimitMessage = ""
		}
		if p.Error == "" {
			continue
		}
		if hasExitErr && exitErr.Field == p.Name {
			p.Error = shortErrorMessage(exitErr.Err)
			continue
		}
		switch p.FailureKind {
		case model.FailureReviewFailed:
			verdict := firstSet(p.ReviewVerdict, VerdictFail)
			p.Error = (&ReviewFailedError{Verdict: verdict, Report: p.ReviewReport}).ShortError()
			continue
		case model.FailureImplementIncomplete:
			p.Error = (&ImplementIncompleteError{Log: p.ImplementLog}).ShortError()
			continue
		}
		p.Error = sanitizeAgentResultErrorText(p.Error)
	}
	return state
}

// sanitizeAgentResultErrorText strips the trailing child output detail from
// persisted agentResultError strings (e.g. from an earlier resumed run).
func sanitizeAgentResultErrorText(msg string) string {
	for _, marker := range []string{`claude reported "`, `agy reported status "`} {
		at := strings.Index(msg, marker)
		if at < 0 {
			continue
		}
		rest := msg[at+len(marker):]
		closeQuote := strings.IndexByte(rest, '"')
		if closeQuote < 0 {
			continue
		}
		end := at + len(marker) + closeQuote + 1
		if strings.HasPrefix(msg[end:], ": ") {
			return msg[:end]
		}
	}
	return msg
}
