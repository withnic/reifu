package model

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode"
)

// Test size names (spec 043 §2.1). TestSizeFull asks for the full tests,
// which resolve like TestSizeMedium (the full tests never include large).
const (
	TestSizeSmall  = "small"
	TestSizeMedium = "medium"
	TestSizeLarge  = "large"
	TestSizeFull   = "full"
)

// TestSizeEnv carries the requested test size to `reifu hook verify`
// (spec 043 §2.5).
const TestSizeEnv = "REIFU_TEST_SIZE"

// TestSizeOrder lists the configurable sizes from the smallest.
var TestSizeOrder = []string{TestSizeSmall, TestSizeMedium, TestSizeLarge}

// TestSizes maps a size to the commands that run every test of that size or
// smaller (workflow.test_sizes and workflow.gate_test_sizes).
type TestSizes map[string][][]string

// Clone copies the commands. An empty map becomes nil so that `{}` and an
// omitted key compare and encode the same way.
func (s TestSizes) Clone() TestSizes {
	if len(s) == 0 {
		return nil
	}
	out := make(TestSizes, len(s))
	for size, steps := range s {
		cloned := make([][]string, len(steps))
		for i, step := range steps {
			cloned[i] = slices.Clone(step)
		}
		out[size] = cloned
	}
	return out
}

// Equal compares the commands; nil and an empty map are equal.
func (s TestSizes) Equal(other TestSizes) bool {
	return maps.EqualFunc(s, other, func(a, b [][]string) bool {
		return slices.EqualFunc(a, b, slices.Equal[[]string])
	})
}

// Names returns the configured sizes from the smallest.
func (s TestSizes) Names() []string {
	var names []string
	for _, size := range TestSizeOrder {
		if _, ok := s[size]; ok {
			names = append(names, size)
		}
	}
	return names
}

func testSizeRank(size string) int {
	return slices.Index(TestSizeOrder, size)
}

// ResolveTestSize picks the commands for a requested size (spec 043 §2.2):
// the largest configured size not above the requested one. An empty request
// and full mean medium. Asking for large explicitly when large is not set is
// an error; nothing configured at or below the request resolves to nothing.
func ResolveTestSize(sizes TestSizes, requested string) (string, [][]string, error) {
	if requested == "" || requested == TestSizeFull {
		requested = TestSizeMedium
	}
	limit := testSizeRank(requested)
	if limit < 0 {
		return "", nil, fmt.Errorf("unknown test size %q (use small, medium, large, or full)", requested)
	}
	if len(sizes) == 0 {
		return "", nil, nil
	}
	if requested == TestSizeLarge {
		if _, ok := sizes[TestSizeLarge]; !ok {
			return "", nil, fmt.Errorf("workflow.test_sizes.large is not set")
		}
	}
	for i := limit; i >= 0; i-- {
		name := TestSizeOrder[i]
		if steps, ok := sizes[name]; ok {
			return name, steps, nil
		}
	}
	return "", nil, nil
}

// EffectiveTestSize is the size a phase runs (spec 043 §2.4): full for the
// last phase, an undeclared phase or old records; otherwise the declaration.
func (r PhaseRunRecord) EffectiveTestSize() string {
	if r.TestSizeFinal || r.TestSize == "" || r.TestSize == TestSizeFull {
		return TestSizeFull
	}
	return r.TestSize
}

// validateTestSizes checks workflow.test_sizes or workflow.gate_test_sizes.
func validateTestSizes(field string, sizes TestSizes, requireSmall bool) error {
	keys := slices.Sorted(maps.Keys(sizes))
	for _, key := range keys {
		if testSizeRank(key) < 0 {
			return invalid(fmt.Sprintf("%s.%s", field, key), fmt.Errorf("unknown test size (use small, medium, or large)"))
		}
	}
	for _, key := range TestSizeOrder {
		steps, ok := sizes[key]
		if !ok {
			continue
		}
		if len(steps) == 0 {
			return invalid(fmt.Sprintf("%s.%s", field, key), fmt.Errorf("must not be empty (omit the size instead)"))
		}
		for i, step := range steps {
			if len(step) == 0 || strings.TrimSpace(step[0]) == "" {
				return invalid(fmt.Sprintf("%s.%s[%d]", field, key, i), fmt.Errorf("test step must start with a command"))
			}
			for j, arg := range step {
				if strings.ContainsFunc(arg, unicode.IsControl) {
					return invalid(fmt.Sprintf("%s.%s[%d][%d]", field, key, i, j), fmt.Errorf("contains a control character"))
				}
			}
		}
	}
	if requireSmall && len(sizes) > 0 {
		if _, ok := sizes[TestSizeSmall]; !ok {
			return invalid(field, fmt.Errorf("small is required when test sizes are set"))
		}
	}
	return nil
}

func (w WorkflowModel) validateTestSizes() error {
	if err := validateTestSizes("workflow.test_sizes", w.TestSizes, true); err != nil {
		return err
	}
	return validateTestSizes("workflow.gate_test_sizes", w.GateTestSizes, false)
}
