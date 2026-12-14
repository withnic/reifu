package agenttrust

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/withnic/reifu/internal/codextrust"
	"github.com/withnic/reifu/internal/fsx"
)

func testStore(t *testing.T) (Store, string, string) {
	t.Helper()
	home := t.TempDir()
	project := filepath.Join(t.TempDir(), "proj")
	if err := os.Mkdir(project, 0o755); err != nil {
		t.Fatal(err)
	}
	project, err := resolve(project)
	if err != nil {
		t.Fatal(err)
	}
	s := DefaultStore(home)
	s.Getenv = func(string) string { return "" }
	codex := codextrust.DefaultStore(home)
	codex.ConfigPath = func() (string, error) { return filepath.Join(home, ".codex", "config.toml"), nil }
	s.Codex = codex
	return s, home, project
}

func write(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func jsonKey(t *testing.T, s string) string {
	t.Helper()
	data, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestClaudeCheck(t *testing.T) {
	s, home, project := testStore(t)
	path := filepath.Join(home, ".claude.json")
	slash := filepath.ToSlash(project)
	if got := s.Check(Claude, project); got != Unknown {
		t.Fatalf("missing file: %s", got)
	}
	cases := []struct {
		name, data, want string
	}{
		{"trusted", `{"projects":{` + jsonKey(t, slash) + `:{"hasTrustDialogAccepted":true}}}`, Trusted},
		{"parent trusted is not enough", `{"projects":{` + jsonKey(t, filepath.ToSlash(filepath.Dir(project))) + `:{"hasTrustDialogAccepted":true}}}`, Unknown},
		{"other case and separators", `{"projects":{` + jsonKey(t, strings.ReplaceAll(strings.ToUpper(slash), "/", `\`)) + `:{"hasTrustDialogAccepted":true}}}`, map[bool]string{true: Trusted, false: Unknown}[foldCase]},
		{"not accepted", `{"projects":{` + jsonKey(t, slash) + `:{"hasTrustDialogAccepted":false}}}`, Unknown},
		{"prefix is not a parent", `{"projects":{` + jsonKey(t, slash[:len(slash)-1]) + `:{"hasTrustDialogAccepted":true}}}`, Unknown},
		{"unregistered", `{"projects":{}}`, Unknown},
		{"broken", `{"projects":`, Unknown},
	}
	for _, tc := range cases {
		write(t, path, tc.data)
		if got := s.Check(Claude, project); got != tc.want {
			t.Errorf("%s: got %s, want %s", tc.name, got, tc.want)
		}
	}
}

func TestClaudeTrustUsesCommonDirectoryForLinkedWorktrees(t *testing.T) {
	if testing.Short() {
		t.Skip("medium: starts processes")
	}
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is required")
	}
	s, _, project := testStore(t)
	common := filepath.Join(project, ".bare")
	first := filepath.Join(project, "first")
	second := filepath.Join(project, "second")
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = project
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("init", "--bare", common)
	git("--git-dir", common, "worktree", "add", "--orphan", "-b", "first", first)
	git("--git-dir", common, "worktree", "add", "--orphan", "-b", "second", second)
	dry, err := s.Trust(Claude, first, true)
	if err != nil || !strings.Contains(dry.Addition, "/.bare") || !strings.Contains(dry.Addition, "/first") {
		t.Fatalf("trust dry run = %+v, %v", dry, err)
	}
	if result, err := s.Trust(Claude, first, false); err != nil || !result.Changed {
		t.Fatalf("trust = %+v, %v", result, err)
	}
	for _, root := range []string{first, second} {
		if got := s.Check(Claude, root); got != Trusted {
			t.Errorf("Check(%q) = %q, want trusted", root, got)
		}
	}
}

func TestClaudeTrustKeepsOtherKeysAndOrder(t *testing.T) {
	s, home, project := testStore(t)
	path := filepath.Join(home, ".claude.json")
	original := "{\n  \"numStartups\": 3,\n  \"projects\": {\n    \"C:/other\": {\n      \"allowedTools\": [],\n      \"hasTrustDialogAccepted\": false\n    }\n  },\n  \"zLast\": \"<keep & html>\"\n}"
	write(t, path, original)

	dry, err := s.Trust(Claude, project, true)
	if err != nil || dry.Changed || !strings.Contains(dry.Addition, "hasTrustDialogAccepted = true") || read(t, path) != original {
		t.Fatalf("dry run: %+v %v", dry, err)
	}
	result, err := s.Trust(Claude, project, false)
	if err != nil || !result.Changed || result.Trust != Trusted || result.BackupPath != path+".reifu-backup" {
		t.Fatalf("trust: %+v %v", result, err)
	}
	if read(t, result.BackupPath) != original {
		t.Fatal("backup must hold the original")
	}
	got := read(t, path)
	want := "{\n  \"numStartups\": 3,\n  \"projects\": {\n    \"C:/other\": {\n      \"allowedTools\": [],\n      \"hasTrustDialogAccepted\": false\n    },\n    " +
		jsonKey(t, filepath.ToSlash(project)) + ": {\n      \"hasTrustDialogAccepted\": true\n    }\n  },\n  \"zLast\": \"<keep & html>\"\n}"
	if got != want {
		t.Fatalf("rewritten file:\n%s\nwant:\n%s", got, want)
	}
	again, err := s.Trust(Claude, project, false)
	if err != nil || again.Changed || again.Trust != Trusted {
		t.Fatalf("second trust: %+v %v", again, err)
	}
}

func TestClaudeTrustSetsFieldOnExistingEntry(t *testing.T) {
	s, home, project := testStore(t)
	path := filepath.Join(home, ".claude.json")
	write(t, path, `{"projects":{`+jsonKey(t, filepath.ToSlash(project))+`:{"hasTrustDialogAccepted":false,"x":1}}}`)
	if _, err := s.Trust(Claude, project, false); err != nil {
		t.Fatal(err)
	}
	var file struct {
		Projects map[string]map[string]any `json:"projects"`
	}
	if err := json.Unmarshal([]byte(read(t, path)), &file); err != nil {
		t.Fatal(err)
	}
	entry := file.Projects[filepath.ToSlash(project)]
	if len(file.Projects) != 1 || entry["hasTrustDialogAccepted"] != true || entry["x"] != float64(1) {
		t.Fatalf("entry: %v", file.Projects)
	}
}

func TestClaudeTrustRetriesWhenAnotherProcessRewrites(t *testing.T) {
	for _, lost := range []int{1, 2} {
		s, home, project := testStore(t)
		path := filepath.Join(home, ".claude.json")
		original := `{"projects":{}}`
		write(t, path, original)
		writes := 0
		s.WriteFile = func(dir, name string, data []byte) error {
			if err := fsx.WriteFileAtomicPreservingBytes(dir, name, data); err != nil {
				return err
			}
			if name == ".claude.json" {
				writes++
				if writes <= lost {
					// A running Claude Code writes its own copy back.
					return os.WriteFile(path, []byte(original), 0o600)
				}
			}
			return nil
		}
		result, err := s.Trust(Claude, project, false)
		if lost == 1 && (err != nil || !result.Changed || s.Check(Claude, project) != Trusted) {
			t.Fatalf("one lost write must be retried: %+v %v", result, err)
		}
		if lost == 2 && (err == nil || !strings.Contains(err.Error(), "閉じてから") || result.Changed) {
			t.Fatalf("two lost writes must fail: %+v %v", result, err)
		}
	}
}

func TestGeminiCheckAndTrust(t *testing.T) {
	s, home, project := testStore(t)
	folders := filepath.Join(home, ".gemini", "trustedFolders.json")
	settings := filepath.Join(home, ".gemini", "settings.json")
	if got := s.Check(Gemini, project); got != NotRequired {
		t.Fatalf("no settings: %s", got)
	}
	write(t, settings, `{"security":{"folderTrust":{"enabled":false}}}`)
	if result, err := s.Trust(Gemini, project, false); err != nil || result.Trust != NotRequired || result.Changed {
		t.Fatalf("disabled folder trust: %+v %v", result, err)
	}
	if _, err := os.Stat(folders); !os.IsNotExist(err) {
		t.Fatal("must not write when folder trust is disabled")
	}
	write(t, settings, "{\n  // comments are allowed\n  \"security\": {\"folderTrust\": {\"enabled\": true}}\n}")
	if got := s.Check(Gemini, project); got != Unknown {
		t.Fatalf("missing folders: %s", got)
	}
	slash := filepath.ToSlash(project)
	parent := filepath.ToSlash(filepath.Dir(project))
	sibling := parent + "/sibling"
	cases := []struct {
		name, data, want string
	}{
		{"folder", `{` + jsonKey(t, slash) + `:"TRUST_FOLDER"}`, Trusted},
		{"parent folder", `{` + jsonKey(t, parent) + `:"TRUST_FOLDER"}`, Trusted},
		{"trust parent of sibling", `{` + jsonKey(t, sibling) + `:"TRUST_PARENT"}`, Trusted},
		{"trust parent of self only covers the parent", `{` + jsonKey(t, slash+"/child") + `:"TRUST_PARENT"}`, Trusted},
		{"do not trust", `{` + jsonKey(t, slash) + `:"DO_NOT_TRUST"}`, Untrusted},
		{"closer distrust wins", `{` + jsonKey(t, parent) + `:"TRUST_FOLDER",` + jsonKey(t, slash) + `:"DO_NOT_TRUST"}`, Untrusted},
		{"closer trust wins", `{` + jsonKey(t, parent) + `:"DO_NOT_TRUST",` + jsonKey(t, slash) + `:"TRUST_FOLDER"}`, Trusted},
		{"unregistered", `{` + jsonKey(t, sibling) + `:"TRUST_FOLDER"}`, Unknown},
		{"broken", `{`, Unknown},
	}
	for _, tc := range cases {
		write(t, folders, tc.data)
		if got := s.Check(Gemini, project); got != tc.want {
			t.Errorf("%s: got %s, want %s", tc.name, got, tc.want)
		}
	}

	write(t, folders, `{`+jsonKey(t, slash)+`:"DO_NOT_TRUST"}`)
	if _, err := s.Trust(Gemini, project, false); err == nil || !strings.Contains(err.Error(), "信頼しない") {
		t.Fatalf("explicit distrust must fail: %v", err)
	}
	original := "{\n  \"z:/elsewhere/x\": \"TRUST_PARENT\"\n}"
	write(t, folders, original)
	result, err := s.Trust(Gemini, project, false)
	if err != nil || !result.Changed || read(t, result.BackupPath) != original {
		t.Fatalf("trust: %+v %v", result, err)
	}
	name := slash
	if foldCase {
		name = strings.ToLower(name)
	}
	want := "{\n  \"z:/elsewhere/x\": \"TRUST_PARENT\",\n  " + jsonKey(t, name) + ": \"TRUST_FOLDER\"\n}"
	if got := read(t, folders); got != want {
		t.Fatalf("folders:\n%s\nwant:\n%s", got, want)
	}
}

func TestAgyCheckAndTrust(t *testing.T) {
	s, home, project := testStore(t)
	path := filepath.Join(home, ".gemini", "antigravity-cli", "settings.json")
	if got := s.Check(Agy, project); got != Unknown {
		t.Fatalf("missing: %s", got)
	}
	write(t, path, `{"trustedWorkspaces":[`+jsonKey(t, filepath.Dir(project))+`]}`)
	if got := s.Check(Agy, project); got != Trusted {
		t.Fatalf("parent: %s", got)
	}
	write(t, path, `{"trustedWorkspaces":"oops"}`)
	if got := s.Check(Agy, project); got != Unknown {
		t.Fatalf("broken list: %s", got)
	}
	if _, err := s.Trust(Agy, project, false); err == nil {
		t.Fatal("a broken list must not be overwritten")
	}

	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	result, err := s.Trust(Agy, project, false)
	if err != nil || !result.Changed || result.BackupPath != "" {
		t.Fatalf("new file: %+v %v", result, err)
	}
	if got, want := read(t, path), "{\n  \"trustedWorkspaces\": [\n    "+jsonKey(t, project)+"\n  ]\n}\n"; got != want {
		t.Fatalf("settings:\n%s\nwant:\n%s", got, want)
	}
	if s.Check(Agy, project) != Trusted {
		t.Fatal("must be trusted after writing")
	}
}

func TestCodexAndTargets(t *testing.T) {
	s, home, project := testStore(t)
	if got := s.Check(Codex, project); got != Unknown {
		t.Fatalf("codex: %s", got)
	}
	result, err := s.Trust(Codex, project, false)
	if err != nil || result.Agent != Codex || !result.Changed || s.Check(Codex, project) != Trusted {
		t.Fatalf("codex trust: %+v %v", result, err)
	}
	if _, err := s.Trust("cursor", project, false); err == nil {
		t.Fatal("unknown agents must fail")
	}
	if got := strings.Join(s.Targets([]string{"gemini", "claude"}), ","); got != "claude,gemini" {
		t.Fatalf("targets: %s", got)
	}
	if err := os.MkdirAll(filepath.Join(home, ".gemini", "antigravity-cli"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(s.Targets([]string{"codex"}), ","); got != "codex,agy" {
		t.Fatalf("targets with agy: %s", got)
	}
}
