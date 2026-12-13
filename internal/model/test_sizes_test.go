package model

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/withnic/reifu/internal/jsonc"
)

func TestTestSizesValidate(t *testing.T) {
	base := ReifuConfig{Version: 1, Project: ProjectMeta{Name: "Example", Preset: "go-cli"}}
	small := [][]string{{"go", "test", "-short", "./..."}}
	for _, check := range []struct {
		name  string
		w     WorkflowModel
		field string // "" means valid
		msg   string
	}{
		{name: "omitted", w: WorkflowModel{}},
		{name: "empty objects", w: WorkflowModel{TestSizes: TestSizes{}, GateTestSizes: TestSizes{}}},
		{name: "all sizes", w: WorkflowModel{TestSizes: TestSizes{"small": small, "medium": {{"go", "test", "./..."}}, "large": {{"go", "test", "-tags", "large", "./..."}}}}},
		{name: "gate medium only", w: WorkflowModel{GateTestSizes: TestSizes{"medium": {{"npm", "run", "test:e2e"}}}}},
		{name: "capitalized key", w: WorkflowModel{TestSizes: TestSizes{"small": small, "Small": small}}, field: "workflow.test_sizes.Small", msg: "unknown test size (use small, medium, or large)"},
		{name: "unknown key", w: WorkflowModel{TestSizes: TestSizes{"small": small, "huge": small}}, field: "workflow.test_sizes.huge", msg: "unknown test size"},
		{name: "gate unknown key", w: WorkflowModel{GateTestSizes: TestSizes{"full": small}}, field: "workflow.gate_test_sizes.full", msg: "unknown test size"},
		{name: "empty array", w: WorkflowModel{TestSizes: TestSizes{"small": {}}}, field: "workflow.test_sizes.small", msg: "must not be empty (omit the size instead)"},
		{name: "empty command", w: WorkflowModel{TestSizes: TestSizes{"small": {{}}}}, field: "workflow.test_sizes.small[0]", msg: "test step must start with a command"},
		{name: "blank command", w: WorkflowModel{TestSizes: TestSizes{"small": {{"go"}, {" ", "x"}}}}, field: "workflow.test_sizes.small[1]", msg: "test step must start with a command"},
		{name: "control character", w: WorkflowModel{TestSizes: TestSizes{"small": {{"go", "te\nst"}}}}, field: "workflow.test_sizes.small[0][1]", msg: "contains a control character"},
		{name: "gate control character", w: WorkflowModel{GateTestSizes: TestSizes{"large": {{"a\x00"}}}}, field: "workflow.gate_test_sizes.large[0][0]", msg: "contains a control character"},
		{name: "small required", w: WorkflowModel{TestSizes: TestSizes{"medium": {{"go", "test", "./..."}}}}, field: "workflow.test_sizes", msg: "small is required when test sizes are set"},
	} {
		c := base
		c.Workflow = check.w
		err := c.Validate()
		if check.field == "" {
			if err != nil {
				t.Errorf("%s: %v", check.name, err)
			}
			continue
		}
		var failure *ExitError
		if !errors.As(err, &failure) || failure.Field != check.field || failure.Code != ExitGeneral || !strings.Contains(err.Error(), check.msg) {
			t.Errorf("%s: %v", check.name, err)
		}
	}

	// Values of the wrong type stop at decoding.
	for _, raw := range []string{
		`{"workflow": {"test_sizes": {"small": [{"run": "go test"}]}}}`,
		`{"workflow": {"test_sizes": {"small": "go test ./..."}}}`,
		`{"workflow": {"gate_test_sizes": {"medium": 3}}}`,
	} {
		var c ReifuConfig
		if err := jsonc.Unmarshal([]byte(raw), &c); err == nil {
			t.Errorf("%s decoded", raw)
		}
	}

	// Omitted sizes stay omitted when written back; set ones round-trip.
	data, err := json.Marshal(WorkflowModel{})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "test_sizes") {
		t.Fatalf("omitted sizes written: %s", data)
	}
	in := WorkflowModel{TestSizes: TestSizes{"small": small}, GateTestSizes: TestSizes{"medium": {{"npm", "run", "test:e2e"}}}}
	data, err = json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	var out WorkflowModel
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	if !out.TestSizes.Equal(in.TestSizes) || !out.GateTestSizes.Equal(in.GateTestSizes) {
		t.Fatalf("round trip: %s", data)
	}
}

func TestResolveTestSize(t *testing.T) {
	s := [][]string{{"s"}}
	m := [][]string{{"m"}}
	l := [][]string{{"l"}}
	configs := map[string]TestSizes{
		"all":         {"small": s, "medium": m, "large": l},
		"small":       {"small": s},
		"medium":      {"medium": m},
		"small+large": {"small": s, "large": l},
		"empty":       nil,
	}
	errLarge := "workflow.test_sizes.large is not set"
	for _, check := range []struct {
		config, requested, want, err string
	}{
		{"all", "small", "small", ""},
		{"all", "medium", "medium", ""},
		{"all", "large", "large", ""},
		{"all", "full", "medium", ""},
		{"all", "", "medium", ""},
		{"small", "small", "small", ""},
		{"small", "medium", "small", ""},
		{"small", "large", "", errLarge},
		{"small", "full", "small", ""},
		{"small", "", "small", ""},
		{"medium", "small", "", ""},
		{"medium", "medium", "medium", ""},
		{"medium", "large", "", errLarge},
		{"medium", "full", "medium", ""},
		{"medium", "", "medium", ""},
		// full stops at medium and never rises to large.
		{"small+large", "small", "small", ""},
		{"small+large", "medium", "small", ""},
		{"small+large", "large", "large", ""},
		{"small+large", "full", "small", ""},
		{"small+large", "", "small", ""},
		{"empty", "small", "", ""},
		{"empty", "medium", "", ""},
		{"empty", "large", "", ""},
		{"empty", "full", "", ""},
		{"empty", "", "", ""},
	} {
		name, steps, err := ResolveTestSize(configs[check.config], check.requested)
		label := check.config + "/" + check.requested
		if check.err != "" {
			if err == nil || err.Error() != check.err || name != "" || steps != nil {
				t.Errorf("%s: %q %v %v", label, name, steps, err)
			}
			continue
		}
		if err != nil || name != check.want {
			t.Errorf("%s: got %q %v, want %q", label, name, err, check.want)
			continue
		}
		var want [][]string
		if name != "" {
			want = configs[check.config][name]
		}
		if !slices.EqualFunc(steps, want, slices.Equal[[]string]) {
			t.Errorf("%s: steps %v", label, steps)
		}
	}
	if _, _, err := ResolveTestSize(configs["all"], "huge"); err == nil {
		t.Error("unknown request resolved")
	}
}

func TestEffectiveTestSize(t *testing.T) {
	for _, check := range []struct {
		record PhaseRunRecord
		want   string
	}{
		{PhaseRunRecord{}, "full"},
		{PhaseRunRecord{TestSize: "full"}, "full"},
		{PhaseRunRecord{TestSize: "small"}, "small"},
		{PhaseRunRecord{TestSize: "medium"}, "medium"},
		{PhaseRunRecord{TestSize: "small", TestSizeFinal: true}, "full"},
		{PhaseRunRecord{TestSizeFinal: true}, "full"},
	} {
		if got := check.record.EffectiveTestSize(); got != check.want {
			t.Errorf("%+v: %q, want %q", check.record, got, check.want)
		}
	}
	// Old records without the keys run the full tests.
	var old PhaseRunRecord
	if err := json.Unmarshal([]byte(`{"file":"01.md","name":"01","status":"completed"}`), &old); err != nil {
		t.Fatal(err)
	}
	if old.EffectiveTestSize() != "full" {
		t.Fatalf("old record: %q", old.EffectiveTestSize())
	}
	data, err := json.Marshal(PhaseRunRecord{File: "01.md"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "test_size") {
		t.Fatalf("empty size written: %s", data)
	}
}
