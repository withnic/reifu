package gate

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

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
