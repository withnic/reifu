package runner

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

var testGitTemplates = &gitTemplateCache{dirs: make(map[string]string)}

type gitTemplateCache struct {
	mu   sync.Mutex
	root string
	dirs map[string]string
}

func TestMain(m *testing.M) {
	code := m.Run()
	testGitTemplates.cleanup()
	os.Exit(code)
}

func makeWritable(root string) {
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			_ = os.Chmod(path, 0o600)
		}
		return nil
	})
}

func (c *gitTemplateCache) cleanup() {
	c.mu.Lock()
	root := c.root
	c.root = ""
	c.dirs = make(map[string]string)
	c.mu.Unlock()
	if root == "" {
		return
	}
	makeWritable(root)
	_ = os.RemoveAll(root)
}

func (c *gitTemplateCache) ensure(t *testing.T, key string, init func(dir string) error) string {
	t.Helper()
	skipMedium(t)
	c.mu.Lock()
	defer c.mu.Unlock()
	if dir, ok := c.dirs[key]; ok {
		return dir
	}
	if c.root == "" {
		root, err := os.MkdirTemp("", "reifu-runner-git-tpl-*")
		if err != nil {
			t.Fatalf("create git template root: %v", err)
		}
		c.root = root
	}
	sum := sha256.Sum256([]byte(key))
	dir := filepath.Join(c.root, hex.EncodeToString(sum[:8]))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("create git template dir: %v", err)
	}
	if err := init(dir); err != nil {
		_ = os.RemoveAll(dir)
		t.Fatalf("initialize git template %q: %v", key, err)
	}
	c.dirs[key] = dir
	return dir
}

func copyGitTemplate(t *testing.T, key string, dst string, init func(dir string) error) {
	t.Helper()
	src := testGitTemplates.ensure(t, key, init)
	if err := copyTemplateTree(src, dst); err != nil {
		t.Fatalf("copy git template %q: %v", key, err)
	}
}

func copyBaseDerivedGitTemplate(t *testing.T, key, dst string, derive func(dir string) error) {
	t.Helper()
	base := testGitTemplates.ensure(t, "fixture", initBaseFixtureTemplate)
	copyGitTemplate(t, key, dst, func(dir string) error {
		if err := copyTemplateTree(base, dir); err != nil {
			return err
		}
		return derive(dir)
	})
}

func copyTemplateTree(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		// Keep copied files writable so Windows t.TempDir cleanup never fails on read-only .git/objects files.
		mode := info.Mode().Perm() | 0o200
		return os.WriteFile(target, data, mode)
	})
}

func gitTemplateEnv(absentGlobal string) []string {
	var env []string
	for _, kv := range os.Environ() {
		key, _, _ := strings.Cut(kv, "=")
		if strings.EqualFold(key, "GIT_CONFIG_NOSYSTEM") || strings.EqualFold(key, "GIT_CONFIG_GLOBAL") {
			continue
		}
		env = append(env, kv)
	}
	return append(env, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+absentGlobal)
}

func runTemplateGit(dir string, args ...string) error {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = gitTemplateEnv(filepath.Join(filepath.Dir(dir), "absent-git-config"))
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("git %q in %q: %w %s", args, dir, err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

func writeTemplateFile(root, rel, content string) error {
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(content), 0o644)
}

func initEmptyGitTemplate(dir, userName, userEmail string) error {
	if err := runTemplateGit(dir, "init", "--template="); err != nil {
		return err
	}
	for _, cfg := range [][2]string{
		{"user.name", userName},
		{"user.email", userEmail},
		{"core.autocrlf", "false"},
	} {
		if err := runTemplateGit(dir, "config", cfg[0], cfg[1]); err != nil {
			return err
		}
	}
	return nil
}

func initBaseFixtureTemplate(dir string) error {
	if err := initEmptyGitTemplate(dir, "Runner Test", "runner@example.invalid"); err != nil {
		return err
	}
	for _, f := range []struct{ rel, body string }{
		{"prompts/phases/02_beta.md", "02_beta\n"},
		{"prompts/phases/01_alpha.md", "01_alpha\n"},
		{reviewPrompt, "review instructions\n"},
		{".gitignore", ""},
	} {
		if err := writeTemplateFile(dir, f.rel, f.body); err != nil {
			return err
		}
	}
	if err := runTemplateGit(dir, "add", "."); err != nil {
		return err
	}
	return runTemplateGit(dir, "commit", "-m", "initial")
}

func phasesTemplateKey(prefix string, phases map[string]string) string {
	names := make([]string, 0, len(phases))
	for name := range phases {
		names = append(names, name)
	}
	slices.Sort(names)
	h := sha256.New()
	for _, name := range names {
		fmt.Fprintf(h, "%d:%s=%d:%s\n", len(name), name, len(phases[name]), phases[name])
	}
	return prefix + ":" + hex.EncodeToString(h.Sum(nil))
}
