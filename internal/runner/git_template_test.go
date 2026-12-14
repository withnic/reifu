package runner

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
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

	"github.com/withnic/reifu/internal/model"
)

var testGitTemplates = &gitTemplateCache{dirs: make(map[string]string)}

type gitTemplateCache struct {
	mu   sync.Mutex
	root string
	dirs map[string]string
}

func TestMain(m *testing.M) {
	var isolatedDir string
	if os.Getenv("REIFU_TEST_ENV_READY") == "" && !isHelperSubprocess() {
		if dir, err := os.MkdirTemp("", "reifu-runner-env-*"); err == nil {
			isolatedDir = dir
			codexHome := filepath.Join(dir, "codex-home")
			_ = os.MkdirAll(codexHome, 0o755)
			_ = os.Setenv("REIFU_TEST_ENV_READY", "1")
			_ = os.Setenv("GIT_CONFIG_NOSYSTEM", "1")
			_ = os.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(dir, "absent-git-config"))
			_ = os.Setenv("CODEX_HOME", codexHome)
			_ = os.Unsetenv(model.TestSizeEnv)
		}
	}
	code := m.Run()
	testGitTemplates.cleanup()
	if isolatedDir != "" {
		makeWritable(isolatedDir)
		_ = os.RemoveAll(isolatedDir)
	}
	os.Exit(code)
}

func isHelperSubprocess() bool {
	for _, arg := range os.Args[1:] {
		if arg == "--" {
			return true
		}
		if strings.HasPrefix(arg, "-test.run=^TestHelper") || strings.HasPrefix(arg, "-test.run=^TestFinishTimeoutProcess") {
			return true
		}
	}
	return false
}

// parseHelperArgs splits os.Args after "--" into "--env KEY=VAL" overrides and
// the remaining positional arguments (preserving order).
func parseHelperArgs() (env map[string]string, positional []string) {
	env = make(map[string]string)
	idx := slices.Index(os.Args, "--")
	if idx < 0 {
		return env, nil
	}
	args := os.Args[idx+1:]
	for i := 0; i < len(args); i++ {
		if (args[i] == "--env" || args[i] == "--envb64") && i+1 < len(args) {
			k, v, ok := strings.Cut(args[i+1], "=")
			if ok {
				if args[i] == "--envb64" {
					if decoded, err := base64.RawURLEncoding.DecodeString(v); err == nil {
						v = string(decoded)
					}
				}
				env[k] = v
			}
			i++
			continue
		}
		positional = append(positional, args[i])
	}
	return env, positional
}

func hasControlChar(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}

func helperEnv(env map[string]string, key string) string {
	if v, ok := env[key]; ok {
		return v
	}
	return os.Getenv(key)
}

// withArgEnv inserts or updates "--env KEY=VAL" pairs right after "--" in argv
// so helper test binaries can receive per-test configuration without t.Setenv.
// Values containing control characters are passed with "--envb64" so config
// validation never rejects test helper arguments.
func withArgEnv(argv []string, kv ...string) []string {
	if len(kv)%2 != 0 {
		panic("withArgEnv requires key/value pairs")
	}
	out := slices.Clone(argv)
	idx := slices.Index(out, "--")
	if idx < 0 {
		out = append(out, "--")
		idx = len(out) - 1
	}
	prefix := slices.Clone(out[:idx+1])
	rest := out[idx+1:]

	var existingOrder []string
	existing := make(map[string]string)
	var positional []string
	for i := 0; i < len(rest); i++ {
		if (rest[i] == "--env" || rest[i] == "--envb64") && i+1 < len(rest) {
			if k, v, ok := strings.Cut(rest[i+1], "="); ok {
				if rest[i] == "--envb64" {
					if decoded, err := base64.RawURLEncoding.DecodeString(v); err == nil {
						v = string(decoded)
					}
				}
				if _, seen := existing[k]; !seen {
					existingOrder = append(existingOrder, k)
				}
				existing[k] = v
			}
			i++
			continue
		}
		positional = append(positional, rest[i])
	}
	for i := 0; i < len(kv); i += 2 {
		k, v := kv[i], kv[i+1]
		if _, seen := existing[k]; !seen {
			existingOrder = append(existingOrder, k)
		}
		existing[k] = v
	}
	for _, k := range existingOrder {
		v := existing[k]
		if hasControlChar(v) {
			prefix = append(prefix, "--envb64", k+"="+base64.RawURLEncoding.EncodeToString([]byte(v)))
		} else {
			prefix = append(prefix, "--env", k+"="+v)
		}
	}
	return append(prefix, positional...)
}

func isHelperCommand(argv []string) bool {
	return len(argv) >= 2 && strings.HasPrefix(argv[1], "-test.run=")
}

func setAgentsEnv(cfg *model.ReifuConfig, kv ...string) {
	for name, argv := range cfg.Runner.Agents {
		if isHelperCommand(argv) {
			cfg.Runner.Agents[name] = withArgEnv(argv, kv...)
		}
	}
}

func setGateEnv(cfg *model.ReifuConfig, kv ...string) {
	for i, step := range cfg.Workflow.GateSteps {
		if isHelperCommand(step) {
			cfg.Workflow.GateSteps[i] = withArgEnv(step, kv...)
		}
	}
	for size, steps := range cfg.Workflow.GateTestSizes {
		for i, step := range steps {
			if isHelperCommand(step) {
				steps[i] = withArgEnv(step, kv...)
			}
		}
		cfg.Workflow.GateTestSizes[size] = steps
	}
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
	fullArgs := append([]string{"-c", "gc.auto=0", "-c", "maintenance.auto=false"}, args...)
	cmd := exec.Command("git", fullArgs...)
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
		{"gc.auto", "0"},
		{"maintenance.auto", "false"},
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
