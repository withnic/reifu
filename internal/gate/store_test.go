package gate

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/withnic/reifu/internal/jsonc"
	"github.com/withnic/reifu/internal/model"
)

func TestStoreApproveAndCheck(t *testing.T) {
	store := Store{Dir: filepath.Join(t.TempDir(), "cache")}
	root := t.TempDir()
	g := model.Gate{Steps: [][]string{{"npm", "run", "test:e2e"}}, Retries: 9, Timeout: "15m0s"}
	if ok, err := store.Check(root, g); ok || err != nil {
		t.Fatalf("unapproved: %v %v", ok, err)
	}
	if ok, err := store.Check(root, model.Gate{}); !ok || err != nil {
		t.Fatalf("empty gate: %v %v", ok, err)
	}
	if err := store.Approve(root, g); err != nil {
		t.Fatal(err)
	}
	if ok, err := store.Check(root, g); !ok || err != nil {
		t.Fatalf("approved: %v %v", ok, err)
	}
	alias := root + string(filepath.Separator) + "."
	if runtime.GOOS == "windows" {
		alias = strings.ToUpper(alias)
	}
	if ok, _ := store.Check(alias, g); !ok {
		t.Fatalf("%q is the same project", alias)
	}
	changed := g
	changed.Steps = [][]string{{"npm", "run", "test:e2e", "--", "--grep", "x"}}
	if ok, _ := store.Check(root, changed); ok {
		t.Fatal("a changed gate is approved")
	}
	if ok, _ := store.Check(t.TempDir(), g); ok {
		t.Fatal("another project is approved")
	}
	approval, ok, err := store.Approved(root)
	if !ok || err != nil || approval.Project != root || approval.ApprovedAt.IsZero() {
		t.Fatalf("approval: %+v %v %v", approval, ok, err)
	}
}

func TestStoreBrokenFile(t *testing.T) {
	store := Store{Dir: t.TempDir()}
	root := t.TempDir()
	g := model.Gate{Steps: [][]string{{"make", "e2e"}}, Retries: 3, Timeout: "1m0s"}
	for _, body := range []string{"{broken", `{"version":2,"projects":{}}`} {
		if err := os.WriteFile(store.Path(), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		if ok, err := store.Check(root, g); ok || err == nil {
			t.Fatalf("%s: %v %v", body, ok, err)
		}
	}
	if err := store.Approve(root, g); err != nil {
		t.Fatal(err)
	}
	if ok, err := store.Check(root, g); !ok || err != nil {
		t.Fatalf("replaced: %v %v", ok, err)
	}
	if _, _, err := (Store{}).Approved(root); err != nil {
		t.Fatal(err)
	}
	if err := (Store{}).Approve(root, g); err == nil {
		t.Fatal("approved without a location")
	}
}

func TestStoreCheckGateTestSizes(t *testing.T) {
	store := Store{Dir: t.TempDir()}
	root := t.TempDir()
	// An approval recorded before gate_test_sizes existed has no key.
	old, err := json.Marshal(map[string]any{
		"version": 1,
		"projects": map[string]any{Key(root): map[string]any{
			"gate_steps":   [][]string{{"go", "test", "./..."}},
			"gate_retries": 9,
			"gate_timeout": "15m0s",
			"approved_at":  "2026-01-02T03:04:05Z",
			"project":      root,
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store.Path(), old, 0o644); err != nil {
		t.Fatal(err)
	}
	plain := model.ReifuConfig{Workflow: model.WorkflowModel{GateSteps: [][]string{{"go", "test", "./..."}}}}
	if ok, err := store.Check(root, plain.Gate()); !ok || err != nil {
		t.Fatalf("old approval without sizes: %v %v", ok, err)
	}
	// "gate_test_sizes": {} in the configuration is the same gate.
	var braces model.ReifuConfig
	if err := jsonc.Unmarshal([]byte(`{"workflow": {"gate_steps": [["go", "test", "./..."]], "gate_test_sizes": {}}}`), &braces); err != nil {
		t.Fatal(err)
	}
	if ok, err := store.Check(root, braces.Gate()); !ok || err != nil {
		t.Fatalf("empty sizes against the old approval: %v %v", ok, err)
	}
	sized := plain
	sized.Workflow.GateTestSizes = model.TestSizes{"medium": {{"npm", "run", "test:e2e"}}}
	if ok, err := store.Check(root, sized.Gate()); ok || err != nil {
		t.Fatalf("added sizes approved: %v %v", ok, err)
	}
	// Sizes alone make a gate that needs approval.
	only := model.ReifuConfig{Workflow: model.WorkflowModel{GateTestSizes: sized.Workflow.GateTestSizes}}
	if ok, _ := store.Check(root, only.Gate()); ok {
		t.Fatal("a gate with sizes only needs no approval")
	}
	if err := store.Approve(root, sized.Gate()); err != nil {
		t.Fatal(err)
	}
	if ok, err := store.Check(root, sized.Gate()); !ok || err != nil {
		t.Fatalf("approved sizes: %v %v", ok, err)
	}
	data, err := os.ReadFile(store.Path())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"gate_test_sizes"`) {
		t.Fatalf("sizes not recorded: %s", data)
	}
	changed := sized
	changed.Workflow.GateTestSizes = model.TestSizes{"medium": {{"npm", "run", "test:e2e", "--headed"}}}
	if ok, _ := store.Check(root, changed.Gate()); ok {
		t.Fatal("changed sizes are approved")
	}
	if ok, _ := store.Check(root, plain.Gate()); ok {
		t.Fatal("removing the sizes keeps the approval")
	}
}
