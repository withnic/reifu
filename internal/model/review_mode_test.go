package model

import (
	"errors"
	"testing"
)

func TestReviewModeConfig(t *testing.T) {
	var empty WorkflowModel
	if got := empty.EffectiveReviewDowngradeMaxLines(); got != 200 {
		t.Fatalf("default max lines = %d", got)
	}
	zero, max, over, minus := 0, MaxReviewDowngradeMaxLines, MaxReviewDowngradeMaxLines+1, -1
	if got := (WorkflowModel{ReviewDowngradeMaxLines: &zero}).EffectiveReviewDowngradeMaxLines(); got != 0 {
		t.Fatalf("explicit zero = %d", got)
	}
	base := ReifuConfig{Version: 1, Project: ProjectMeta{Name: "Example", Preset: "go-cli"}}
	for _, check := range []struct {
		name, field string
		w           WorkflowModel
	}{
		{"negative", "workflow.review_downgrade_max_lines", WorkflowModel{ReviewDowngradeMaxLines: &minus}},
		{"too large", "workflow.review_downgrade_max_lines", WorkflowModel{ReviewDowngradeMaxLines: &over}},
		{"empty", "workflow.review_protected_paths[0]", WorkflowModel{ReviewProtectedPaths: []string{""}}},
		{"blank", "workflow.review_protected_paths[1]", WorkflowModel{ReviewProtectedPaths: []string{"ok", "  "}}},
		{"control", "workflow.review_protected_paths[0]", WorkflowModel{ReviewProtectedPaths: []string{"a\tb"}}},
		{"backslash", "workflow.review_protected_paths[0]", WorkflowModel{ReviewProtectedPaths: []string{`internal\fsx`}}},
		{"absolute", "workflow.review_protected_paths[0]", WorkflowModel{ReviewProtectedPaths: []string{"/etc/passwd"}}},
		{"drive", "workflow.review_protected_paths[0]", WorkflowModel{ReviewProtectedPaths: []string{"C:/Windows"}}},
		{"parent", "workflow.review_protected_paths[0]", WorkflowModel{ReviewProtectedPaths: []string{"../other/**"}}},
		{"inner parent", "workflow.review_protected_paths[0]", WorkflowModel{ReviewProtectedPaths: []string{"a/../b"}}},
		{"inner globstar", "workflow.review_protected_paths[0]", WorkflowModel{ReviewProtectedPaths: []string{"a/**/b"}}},
		{"bare globstar", "workflow.review_protected_paths[0]", WorkflowModel{ReviewProtectedPaths: []string{"**"}}},
		{"partial globstar", "workflow.review_protected_paths[0]", WorkflowModel{ReviewProtectedPaths: []string{"a**"}}},
		{"bad syntax", "workflow.review_protected_paths[0]", WorkflowModel{ReviewProtectedPaths: []string{"a/[b"}}},
	} {
		c := base
		c.Workflow = check.w
		var failure *ExitError
		if err := c.Validate(); !errors.As(err, &failure) || failure.Field != check.field {
			t.Errorf("%s: %v", check.name, err)
		}
	}
	base.Workflow = WorkflowModel{ReviewDowngradeMaxLines: &max, ReviewProtectedPaths: []string{
		"internal/fsx/**", "internal/model/run_state.go", "*.sql", "docs/[a-c]?.md", "..hidden/x",
	}}
	if err := base.Validate(); err != nil {
		t.Fatal(err)
	}
	base.Workflow.ReviewDowngradeMaxLines = &zero
	if err := base.Validate(); err != nil {
		t.Fatal(err)
	}
}
