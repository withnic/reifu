package verifycache

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/withnic/reifu/internal/scan"
)

const sampleFingerprint = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func statePath(root string) string { return filepath.Join(root, filepath.FromSlash(StatePath)) }

func writeState(t *testing.T, root, content string) {
	t.Helper()
	writeFile(t, statePath(root), content)
}

func validState(fp string) string { return `{"version":1,"fingerprint":"` + fp + `"}` }

func TestStoreRoundTripAndCorrupt(t *testing.T) {
	t.Run("round trip", func(t *testing.T) {
		root := t.TempDir()
		if fp, ok := Load(root); ok {
			t.Fatalf("Load without a file = %q, true", fp)
		}
		if err := Save(root, sampleFingerprint); err != nil {
			t.Fatal(err)
		}
		if fp, ok := Load(root); !ok || fp != sampleFingerprint {
			t.Fatalf("Load = %q, %v", fp, ok)
		}
		entries, err := os.ReadDir(filepath.Join(root, ".reifu"))
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) != 1 || entries[0].Name() != "verify-state.json" {
			t.Fatalf(".reifu holds %v, want only verify-state.json", entries)
		}
		if err := Save(root, strings.ToUpper(sampleFingerprint)); err == nil {
			t.Fatal("Save accepted an invalid fingerprint")
		}
	})

	t.Run("corrupt", func(t *testing.T) {
		padded := func(size int) string {
			s := validState(sampleFingerprint)
			return s + strings.Repeat(" ", size-len(s))
		}
		cases := map[string]string{
			"not json":       "not json",
			"version 2":      `{"version":2,"fingerprint":"` + sampleFingerprint + `"}`,
			"no version":     `{"fingerprint":"` + sampleFingerprint + `"}`,
			"short":          validState(sampleFingerprint[1:]),
			"long":           validState(sampleFingerprint + "0"),
			"uppercase":      validState(strings.ToUpper(sampleFingerprint)),
			"not hex":        validState("g" + sampleFingerprint[1:]),
			"over 4 KiB":     padded(maxStateSize + 1),
			"trailing value": validState(sampleFingerprint) + "{}",
		}
		for name, content := range cases {
			root := t.TempDir()
			writeState(t, root, content)
			if fp, ok := Load(root); ok {
				t.Errorf("%s: Load = %q, true", name, fp)
			}
		}
		root := t.TempDir()
		writeState(t, root, padded(maxStateSize))
		if fp, ok := Load(root); !ok || fp != sampleFingerprint {
			t.Fatalf("exactly 4 KiB: Load = %q, %v", fp, ok)
		}
	})

	t.Run("directory", func(t *testing.T) {
		root := t.TempDir()
		if err := os.MkdirAll(statePath(root), 0o755); err != nil {
			t.Fatal(err)
		}
		if _, ok := Load(root); ok {
			t.Fatal("Load read a directory")
		}
		if err := Clear(root); err == nil {
			t.Fatal("Clear accepted a directory")
		}
		if _, err := os.Stat(statePath(root)); err != nil {
			t.Fatalf("Clear removed the directory: %v", err)
		}
	})

	t.Run("clear", func(t *testing.T) {
		root := t.TempDir()
		if err := Clear(root); err != nil {
			t.Fatalf("Clear without a file: %v", err)
		}
		if err := Save(root, sampleFingerprint); err != nil {
			t.Fatal(err)
		}
		if err := Clear(root); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Lstat(statePath(root)); !os.IsNotExist(err) {
			t.Fatalf("state file still present: %v", err)
		}
	})

	t.Run("state file is a symlink", func(t *testing.T) {
		root := t.TempDir()
		target := filepath.Join(t.TempDir(), "target.json")
		writeFile(t, target, validState(sampleFingerprint))
		if err := os.MkdirAll(filepath.Join(root, ".reifu"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, statePath(root)); err != nil {
			t.Skipf("cannot create a symlink: %v", err)
		}
		if _, ok := Load(root); ok {
			t.Fatal("Load followed a symlink")
		}
		if err := Clear(root); err == nil {
			t.Fatal("Clear accepted a symlink")
		}
		if err := Save(root, sampleFingerprint); err == nil {
			t.Fatal("Save wrote through a symlink")
		}
		if _, err := os.Stat(target); err != nil {
			t.Fatalf("link target removed: %v", err)
		}
	})

	t.Run(".reifu links outside the root", func(t *testing.T) {
		root := t.TempDir()
		outside := t.TempDir()
		outsideState := filepath.Join(outside, "verify-state.json")
		writeFile(t, outsideState, validState(sampleFingerprint))
		dirLink(t, outside, filepath.Join(root, ".reifu"))
		if _, ok := Load(root); ok {
			t.Fatal("Load read a state file outside the root")
		}
		if err := Clear(root); err == nil {
			t.Fatal("Clear accepted .reifu outside the root")
		}
		other := strings.Repeat("f", 64)
		if err := Save(root, other); err == nil {
			t.Fatal("Save accepted .reifu outside the root")
		}
		data, err := os.ReadFile(outsideState)
		if err != nil {
			t.Fatalf("outside state removed: %v", err)
		}
		if string(data) != validState(sampleFingerprint) {
			t.Fatalf("outside state rewritten: %q", data)
		}
		entries, err := os.ReadDir(outside)
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) != 1 {
			t.Fatalf("outside directory holds %d entries, want 1", len(entries))
		}
	})

	t.Run("saved state holds only the fingerprint", func(t *testing.T) {
		root := newRepo(t)
		in := testInputs(t)
		in.Identity = scan.Identity{Homes: []string{"/home/identity-marker-home"}, Users: []string{"identity-marker-user"}}
		writeFile(t, filepath.Join(root, "marker-path-name.txt"), "content-marker-string")
		fp := mustFingerprint(t, Options{}, root, in)
		if err := Save(root, fp); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(statePath(root))
		if err != nil {
			t.Fatal(err)
		}
		for _, marker := range []string{"content-marker-string", "marker-path-name", "identity-marker-home", "identity-marker-user"} {
			if strings.Contains(string(data), marker) {
				t.Fatalf("saved state contains %q", marker)
			}
		}
		var fields map[string]any
		if err := json.Unmarshal(data, &fields); err != nil {
			t.Fatal(err)
		}
		if len(fields) != 2 || fields["version"] != float64(1) || fields["fingerprint"] != fp {
			t.Fatalf("saved state = %v", fields)
		}
	})
}
