package model

import (
	"fmt"
	"path"
	"strings"
	"unicode"
)

// Limits of workflow.review_downgrade_max_lines (spec 037).
const (
	DefaultReviewDowngradeMaxLines = 200
	MaxReviewDowngradeMaxLines     = 100000
)

// Rejection reasons recorded in ReviewModeDecision.RejectedBy (spec 037).
const (
	ReviewRejectInvalidValue        = "invalid_value"
	ReviewRejectReviewPromptMissing = "review_prompt_missing"
	ReviewRejectLocked              = "locked"
	ReviewRejectTooManySteps        = "too_many_steps"
	ReviewRejectFactsUnavailable    = "facts_unavailable"
	ReviewRejectProtectedPath       = "protected_path"
	ReviewRejectBinaryChange        = "binary_change"
	ReviewRejectDiffTooLarge        = "diff_too_large"
)

// ReviewModeDecision records how reifu handled the implementer's
// REIFU_REVIEW_MODE request for a phase (spec 037).
type ReviewModeDecision struct {
	Design     string `json:"design"`
	Requested  string `json:"requested"`
	Adopted    string `json:"adopted"`
	Reason     string `json:"reason,omitempty"`
	RejectedBy string `json:"rejected_by,omitempty"`
	DiffLines  *int   `json:"diff_lines,omitempty"`
}

// EffectiveReviewDowngradeMaxLines returns workflow.review_downgrade_max_lines or its default.
func (w WorkflowModel) EffectiveReviewDowngradeMaxLines() int {
	if w.ReviewDowngradeMaxLines != nil {
		return *w.ReviewDowngradeMaxLines
	}
	return DefaultReviewDowngradeMaxLines
}

// protectedPathAll is the only "**" a protected path pattern may hold: at its end.
const protectedPathAll = "/**"

func (w WorkflowModel) validateReviewMode() error {
	if n := w.ReviewDowngradeMaxLines; n != nil && (*n < 0 || *n > MaxReviewDowngradeMaxLines) {
		return invalid("workflow.review_downgrade_max_lines", fmt.Errorf("must be between 0 and %d", MaxReviewDowngradeMaxLines))
	}
	for i, pattern := range w.ReviewProtectedPaths {
		if err := validateProtectedPath(pattern); err != nil {
			return invalid(fmt.Sprintf("workflow.review_protected_paths[%d]", i), err)
		}
	}
	return nil
}

func validateProtectedPath(pattern string) error {
	switch {
	case strings.TrimSpace(pattern) == "":
		return fmt.Errorf("must not be empty")
	case strings.ContainsFunc(pattern, unicode.IsControl):
		return fmt.Errorf("contains a control character")
	case strings.Contains(pattern, "\\"):
		return fmt.Errorf("must use / as the separator: %q", pattern)
	case strings.HasPrefix(pattern, "/") || (len(pattern) >= 2 && pattern[1] == ':'):
		return fmt.Errorf("must be a relative path: %q", pattern)
	}
	for _, part := range strings.Split(pattern, "/") {
		if part == ".." {
			return fmt.Errorf("must not contain ..: %q", pattern)
		}
	}
	body := strings.TrimSuffix(pattern, protectedPathAll)
	if strings.Contains(body, "**") || body == "" {
		return fmt.Errorf("** is allowed only as a trailing /**: %q", pattern)
	}
	if _, err := path.Match(body, ""); err != nil {
		return fmt.Errorf("invalid pattern %q: %w", pattern, err)
	}
	return nil
}
