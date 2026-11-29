package codextrust

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/withnic/reifu/internal/fsx"
	"github.com/withnic/reifu/internal/model"
)

func TestCheck(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	fallback := t.TempDir()
	store := DefaultStore(fallback)
	parent := t.TempDir()
	root := filepath.Join(parent, "ProJect")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	key, err := projectKey(root)
	if err != nil {
		t.Fatal(err)
	}
	parentKey := filepath.Dir(key)
	entry := func(key, value string) string {
		return "[projects." + key + "] # comment\ntrust_level = " + strconv.Quote(value) + " # comment\n"
	}
	literal := entry("'"+key+"'", Trusted)
	path := filepath.Join(home, configName)
	if gotPath, err := store.ConfigPath(); err != nil || gotPath != path {
		t.Fatalf("CODEX_HOME config path = %q, %v", gotPath, err)
	}
	if got := store.Check(root); got != Unknown {
		t.Errorf("absent config = %s", got)
	}
	cases := []struct{ name, data, want string }{
		{"literal", literal, Trusted},
		{"basic", entry(strconv.Quote(key), Trusted), Trusted},
		{"parent", entry(quoteKey(parentKey), Trusted), Trusted},
		{"nearest", entry(quoteKey(parentKey), Trusted) + entry(quoteKey(key), Untrusted), Untrusted},
		{"escaped refusal", strings.Replace(literal, `"trusted"`, `"untr\u0075sted"`, 1), Untrusted},
		{"nearest trusted", entry(quoteKey(parentKey), Untrusted) + literal, Trusted},
		{"unrelated", entry(quoteKey(key+"-other"), Trusted), Unknown},
		{"other table", "# comment\n[other]\ntrust_level = \"trusted\"\n", Unknown},
		{"multiline", "instructions = \"\"\"\n" + literal + "\"\"\"\n", Unknown},
	}
	if runtime.GOOS == "windows" {
		cases = append(cases, struct{ name, data, want string }{"case and separators", entry(quoteKey(strings.ToUpper(filepath.ToSlash(key))), Trusted), Trusted})
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(path, []byte(tc.data), 0600); err != nil {
				t.Fatal(err)
			}
			if got := store.Check(root); got != tc.want {
				t.Errorf("trust = %s, want %s", got, tc.want)
			}
		})
	}
	if _, err := fsx.EnsureDirLink(parent, "ProJect", "alias", model.LinkModeAuto, false); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(literal), 0600); err != nil {
		t.Fatal(err)
	}
	if got := store.Check(filepath.Join(parent, "alias")); got != Trusted {
		t.Errorf("directory link trust = %s", got)
	}
	t.Setenv("CODEX_HOME", "")
	if got, err := store.ConfigPath(); err != nil || got != filepath.Join(fallback, ".codex", configName) {
		t.Fatalf("fallback config path = %q, %v", got, err)
	}
}

func TestTrustIOFailures(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	root := t.TempDir()
	store := DefaultStore("")
	store.ReadFile = func(string) ([]byte, error) { return nil, os.ErrPermission }
	store.WriteFile = func(string, string, []byte) error {
		t.Fatal("attempted a write after a read failure")
		return nil
	}
	if got := store.Check(root); got != Unknown {
		t.Errorf("unreadable trust = %s", got)
	}
	if result, err := store.Trust(root, false); !errors.Is(err, os.ErrPermission) || result.Changed {
		t.Fatalf("unreadable update = %+v, %v", result, err)
	}
	store.ReadFile = func(string) ([]byte, error) { return nil, os.ErrNotExist }
	store.WriteFile = func(string, string, []byte) error { return os.ErrPermission }
	if result, err := store.Trust(root, false); !errors.Is(err, os.ErrPermission) || result.Changed {
		t.Fatalf("unwritable update = %+v, %v", result, err)
	}
	entries, err := os.ReadDir(home)
	if err != nil || len(entries) != 0 {
		t.Fatalf("files left after failure: %v, %v", entries, err)
	}
}

func TestTrustRestoresBackupOnConfigWriteFailure(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	config := filepath.Join(home, configName)
	backup := filepath.Join(home, backupName)
	const original = "# current config\n"
	const previous = "# old backup\n"
	for path, contents := range map[string]string{config: original, backup: previous} {
		if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	store := DefaultStore("")
	write := store.WriteFile
	store.WriteFile = func(dir, name string, data []byte) error {
		if name == configName {
			return os.ErrPermission
		}
		return write(dir, name, data)
	}
	result, err := store.Trust(t.TempDir(), false)
	if result.Changed || result.BackupPath != "" || !errors.Is(err, os.ErrPermission) {
		t.Fatalf("failed update = %+v, %v", result, err)
	}
	for path, want := range map[string]string{config: original, backup: previous} {
		got, err := os.ReadFile(path)
		if err != nil || string(got) != want {
			t.Errorf("%s = %q, want %q, err = %v", path, got, want, err)
		}
	}
}

func TestTrustQuotedPathAndExistingTable(t *testing.T) {
	t.Setenv("CODEX_HOME", t.TempDir())
	store := DefaultStore("")
	root := filepath.Join(t.TempDir(), "it's a project")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	result, err := store.Trust(root, false)
	if err != nil || !result.Changed || store.Check(root) != Trusted {
		t.Fatalf("quoted key: %+v, %v", result, err)
	}
	config, err := os.ReadFile(result.ConfigPath)
	if err != nil || !strings.HasPrefix(string(config), "\n[projects.\"") {
		t.Fatalf("expected a basic string key: %q, %v", config, err)
	}
	original := strings.Replace(string(config), "trust_level = \"trusted\"\n", "# existing project\n\n[other]\nvalue = true\n", 1)
	if err := os.WriteFile(result.ConfigPath, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	result, err = store.Trust(root, false)
	if err != nil || !result.Changed || store.Check(root) != Trusted {
		t.Fatalf("existing table: %+v, %v", result, err)
	}
	updated, err := os.ReadFile(result.ConfigPath)
	want := strings.Replace(original, "# existing project", "trust_level = \"trusted\"\n# existing project", 1)
	if err != nil || string(updated) != want {
		t.Fatalf("existing table = %q, want %q, err = %v", updated, want, err)
	}
}
