package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/withnic/reifu/internal/compiler"
	"github.com/withnic/reifu/internal/jsonc"
	"github.com/withnic/reifu/internal/sysenv"
)

const (
	// fakeUVLogEnv makes the test binary act as `uv` when it is started under
	// that name: it records argv and cwd as JSON lines and exits at once.
	fakeUVLogEnv = "REIFU_TEST_FAKE_UV_LOG"
	// fakeUVFailEnv makes the fake uv exit 5 when its argv contains the value.
	fakeUVFailEnv = "REIFU_TEST_FAKE_UV_FAIL"
	fakeUVMarker  = "fake-uv-stdout-marker"
)

type fakeUVCall struct {
	Args []string `json:"args"`
	Dir  string   `json:"dir"`
}

func fakeUV(log string) int {
	dir, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 9
	}
	line, err := json.Marshal(fakeUVCall{Args: os.Args[1:], Dir: dir})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 9
	}
	f, err := os.OpenFile(log, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 9
	}
	if _, err := f.Write(append(line, '\n')); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 9
	}
	if err := f.Close(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 9
	}
	fmt.Println(fakeUVMarker)
	if fail := os.Getenv(fakeUVFailEnv); fail != "" && slices.Contains(os.Args[1:], fail) {
		return 5
	}
	return 0
}

// installFakeUV copies the test binary to a temporary PATH directory as uv
// (uv.exe on Windows) and returns the log file it writes to.
func installFakeUV(t *testing.T) string {
	t.Helper()
	skipMedium(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	name := "uv"
	if runtime.GOOS == "windows" {
		name = "uv.exe"
	}
	if err := os.WriteFile(filepath.Join(bin, name), data, 0755); err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(t.TempDir(), "uv-calls.jsonl")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv(fakeUVLogEnv, log)
	t.Setenv(fakeUVFailEnv, "")
	t.Setenv("UV_NO_SYNC", "")
	return log
}

// takeFakeUVCalls returns the recorded calls and clears the log.
func takeFakeUVCalls(t *testing.T, log string) []fakeUVCall {
	t.Helper()
	f, err := os.Open(log)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var calls []fakeUVCall
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		var call fakeUVCall
		if err := json.Unmarshal(scanner.Bytes(), &call); err != nil {
			t.Fatal(err)
		}
		calls = append(calls, call)
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(log); err != nil {
		t.Fatal(err)
	}
	return calls
}

// editMaster rewrites .reifu.jsonc through a generic JSON document.
func editMaster(s cliTest, edit func(doc map[string]any)) {
	s.t.Helper()
	var doc map[string]any
	if err := jsonc.Unmarshal([]byte(s.read(".reifu.jsonc")), &doc); err != nil {
		s.t.Fatal(err)
	}
	edit(doc)
	raw, err := json.Marshal(doc)
	if err != nil {
		s.t.Fatal(err)
	}
	s.write(".reifu.jsonc", string(raw)+"\n")
}

func setVerifySteps(steps [][]string) func(doc map[string]any) {
	return func(doc map[string]any) {
		doc["workflow"].(map[string]any)["verify_steps"] = steps
	}
}

var (
	pythonUVPrefix = []string{"run", "--project", ".", "--no-env-file", "--locked", "--isolated", "--no-default-groups", "--group", "reifu-verify"}
	// pythonUVSteps are the commands hook verify runs for the preset: verify_steps
	// (the first two) and then test_sizes.small (spec 043 §2.10).
	pythonUVSteps = [][]string{
		append(append([]string{"uv"}, pythonUVPrefix...), "ruff", "format", "--check", "."),
		append(append([]string{"uv"}, pythonUVPrefix...), "ruff", "check", "."),
		append(append([]string{"uv"}, pythonUVPrefix...), "pytest", "-m", "not slow"),
	}
	pythonUVStrict = []string{
		"uv --version",
		"uv init --package --no-workspace --author-from none .",
		"uv sync --project .*",
		"uv lock --project .*",
		"uv add --project . --no-sync *",
		"uv remove --project . --no-sync *",
		"uv run --project . --no-env-file --locked --isolated --no-default-groups --group reifu-verify ruff *",
		"uv run --project . --no-env-file --locked --isolated --no-default-groups --group reifu-verify pytest*",
		"uv run --project . --no-env-file --locked --isolated --no-default-groups --group reifu-verify python *",
		"reifu version",
		"reifu status*",
		"reifu link --check",
		"reifu hook verify",
	}
	pythonUVDenyPaths = []string{
		"/.env", "/.env.*", "/credentials.json", "/token.json",
		"/**/.env", "/**/.env.*", "/**/credentials.json", "/**/token.json",
		".env", "credentials.json", "token.json",
	}
)

func TestProjectWorkflowPythonUV(t *testing.T) {
	tmp := t.TempDir()
	presets := filepath.Join(tmp, "presets")

	// new / init --strict expand the curated list into allow_commands.
	for _, args := range [][]string{
		{"new", filepath.Join(tmp, "strict-new"), "--preset", "python-uv", "--strict", "--link-mode", "copy", "--no-hooks"},
		{"init", filepath.Join(tmp, "strict-init"), "--preset", "python-uv", "--strict", "--link-mode", "copy", "--no-hooks"},
	} {
		s := cliTest{t: t, root: args[1], presets: presets}
		s.run(0, args...)
		cfg := presetConfig(t, s.read(".reifu.jsonc"))
		if !slices.Equal(cfg.Permissions.AllowCommands, pythonUVStrict) {
			t.Fatalf("%s --strict allow_commands = %q", args[0], cfg.Permissions.AllowCommands)
		}
		for _, bad := range cfg.Permissions.AllowCommands {
			if strings.HasPrefix(bad, "pip") || strings.HasPrefix(bad, "uv pip") {
				t.Fatalf("%s --strict allows %q", args[0], bad)
			}
		}
		if strings.Contains(s.read(".claude/settings.json"), "Bash(*)") {
			t.Fatalf("--strict leaked the wildcard: %s", s.read(".claude/settings.json"))
		}
	}

	// Default init syncs every deny_paths pattern into Claude's Read and Edit rules.
	s := cliTest{t: t, root: filepath.Join(tmp, "default"), presets: presets}
	s.run(0, "init", s.root, "--preset", "python-uv", "--link-mode", "copy", "--no-hooks")
	cfg := presetConfig(t, s.read(".reifu.jsonc"))
	if !slices.Equal(cfg.Permissions.AllowCommands, []string{"*"}) || !slices.Equal(cfg.Permissions.DenyPaths, pythonUVDenyPaths) {
		t.Fatalf("default permissions = %+v", cfg.Permissions)
	}
	var settings struct {
		Permissions struct {
			Deny []string `json:"deny"`
		} `json:"permissions"`
	}
	if err := json.Unmarshal([]byte(s.read(".claude/settings.json")), &settings); err != nil {
		t.Fatal(err)
	}
	for _, path := range pythonUVDenyPaths {
		for _, tool := range []string{"Read", "Edit"} {
			if rule := tool + "(" + path + ")"; !slices.Contains(settings.Permissions.Deny, rule) {
				t.Errorf(".claude/settings.json deny lacks %q: %q", rule, settings.Permissions.Deny)
			}
		}
	}

	// The builtin agy conversion denies the root-relative literals and skips globs.
	out, ok, err := compiler.CompileAgySettings(cfg)
	if err != nil || !ok {
		t.Fatalf("CompileAgySettings: ok=%v err=%v", ok, err)
	}
	var agy struct {
		Permissions struct {
			Deny []string `json:"deny"`
		} `json:"permissions"`
	}
	if err := json.Unmarshal(out, &agy); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"read_file(.env)", "read_file(credentials.json)", "read_file(token.json)"} {
		if !slices.Contains(agy.Permissions.Deny, want) {
			t.Errorf("agy deny lacks %q: %q", want, agy.Permissions.Deny)
		}
	}
	for _, rule := range agy.Permissions.Deny {
		if strings.HasPrefix(rule, "read_file(") && strings.ContainsAny(rule, "*?") {
			t.Errorf("agy deny contains a glob path rule %q", rule)
		}
	}
}

func TestHookVerifyPythonUV(t *testing.T) {
	log := installFakeUV(t)
	tmp := t.TempDir()
	presets := filepath.Join(tmp, "presets")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)

	t.Run("skip and secret scan", func(t *testing.T) {
		s := cliTest{t: t, root: filepath.Join(tmp, "scan-app"), presets: presets}
		s.run(0, "new", s.root, "--preset", "python-uv", "--link-mode", "copy", "--no-hooks")
		s.git("init", "-q")
		s.git("config", "user.name", "Reifu Test")
		s.git("config", "user.email", "reifu@example.invalid")
		s.git("add", ".")
		s.git("commit", "-qm", "initial")
		s.write("personal.txt", testScanKey()+"\n")
		s.git("add", "personal.txt")

		out, stderr := s.run(0, "hook", "verify", s.root)
		if out != "" || stderr != "" {
			t.Fatalf("skip without pyproject.toml: stdout=%q stderr=%q", out, stderr)
		}
		if calls := takeFakeUVCalls(t, log); len(calls) != 0 {
			t.Fatalf("uv started without pyproject.toml: %+v", calls)
		}

		s.write("pyproject.toml", "[project]\nname = \"scan-app\"\n")
		out, _ = s.run(2, "hook", "verify", s.root)
		if out != "" {
			t.Fatalf("scan failure wrote stdout: %q", out)
		}
		if calls := takeFakeUVCalls(t, log); len(calls) != 0 {
			t.Fatalf("uv started despite the secret scan: %+v", calls)
		}

		s.remove("pyproject.toml")
		outside := filepath.Join(tmp, "outside-pyproject.toml")
		if err := os.WriteFile(outside, []byte("[project]\nname = \"outside\"\n"), 0644); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, filepath.Join(s.root, "pyproject.toml")); err != nil {
			t.Logf("symlinks unavailable, skipping the outside pyproject.toml case: %v", err)
			return
		}
		out, _ = s.run(1, "hook", "verify", s.root)
		if out != "" {
			t.Fatalf("outside pyproject.toml wrote stdout: %q", out)
		}
		if calls := takeFakeUVCalls(t, log); len(calls) != 0 {
			t.Fatalf("uv started with an outside pyproject.toml: %+v", calls)
		}
	})

	s := cliTest{t: t, root: filepath.Join(tmp, "hook-app"), presets: presets}
	s.run(0, "new", s.root, "--preset", "python-uv", "--link-mode", "copy", "--no-hooks")
	s.write("pyproject.toml", "[project]\nname = \"hook-app\"\n")
	generated := s.read(".reifu.jsonc")
	root, err := sysenv.ResolvePath(s.root)
	if err != nil {
		t.Fatal(err)
	}
	checkCalls := func(t *testing.T, want [][]string) {
		t.Helper()
		calls := takeFakeUVCalls(t, log)
		if len(calls) != len(want) {
			t.Fatalf("uv calls = %+v, want %q", calls, want)
		}
		for i, call := range calls {
			if !slices.Equal(call.Args, want[i][1:]) {
				t.Errorf("call %d args = %q, want %q", i, call.Args, want[i][1:])
			}
			dir, err := sysenv.ResolvePath(call.Dir)
			if err != nil || dir != root {
				t.Errorf("call %d cwd = %q (%v), want %q", i, call.Dir, err, root)
			}
		}
	}

	t.Run("generated steps succeed", func(t *testing.T) {
		s.write(".reifu.jsonc", generated)
		cfg := presetConfig(t, generated)
		if !slices.EqualFunc(cfg.Workflow.VerifySteps, pythonUVSteps[:2], slices.Equal) || cfg.Hooks.VerifyCommand != "reifu hook verify" ||
			!slices.EqualFunc(cfg.Workflow.TestSizes["small"], pythonUVSteps[2:], slices.Equal) {
			t.Fatalf("generated verify config = %q / %q / %q", cfg.Workflow.VerifySteps, cfg.Workflow.TestSizes, cfg.Hooks.VerifyCommand)
		}
		out, stderr := s.run(0, "hook", "verify", s.root)
		if out != "" || !strings.Contains(stderr, fakeUVMarker) {
			t.Fatalf("stdout=%q stderr=%q", out, stderr)
		}
		checkCalls(t, pythonUVSteps)
	})

	t.Run("uv cannot start", func(t *testing.T) {
		steps := slices.Clone(pythonUVSteps)
		steps[0] = append([]string{filepath.Join(".", "missing-bin", "uv")}, steps[0][1:]...)
		editMaster(s, setVerifySteps(steps))
		out, stderr := s.run(2, "hook", "verify", s.root)
		if out != "" || !strings.Contains(stderr, "verification step") {
			t.Fatalf("stdout=%q stderr=%q", out, stderr)
		}
		checkCalls(t, nil)
	})

	t.Run("pytest exits 5", func(t *testing.T) {
		t.Setenv(fakeUVFailEnv, "pytest")
		steps := append(slices.Clone(pythonUVSteps), []string{"uv", "run", "trailing-step"})
		editMaster(s, setVerifySteps(steps))
		out, stderr := s.run(2, "hook", "verify", s.root)
		if out != "" || !strings.Contains(stderr, "verification step") || !strings.Contains(stderr, fakeUVMarker) {
			t.Fatalf("stdout=%q stderr=%q", out, stderr)
		}
		checkCalls(t, pythonUVSteps)
	})

	const secretValue = "uv-no-sync-marker-value"
	t.Run("UV_NO_SYNC refuses locked steps", func(t *testing.T) {
		t.Setenv("UV_NO_SYNC", secretValue)
		s.write(".reifu.jsonc", generated)
		out, stderr := s.run(2, "hook", "verify", s.root)
		if out != "" || !strings.Contains(stderr, "UV_NO_SYNC") || !strings.Contains(stderr, "unset UV_NO_SYNC") || strings.Contains(stderr, secretValue) {
			t.Fatalf("stdout=%q stderr=%q", out, stderr)
		}
		checkCalls(t, nil)
	})

	t.Run("UV_NO_SYNC keeps other steps", func(t *testing.T) {
		t.Setenv("UV_NO_SYNC", secretValue)
		unlocked := [][]string{{"uv", "run", "--project", ".", "pytest", "-m", "not slow"}}
		editMaster(s, setVerifySteps(unlocked))
		// The preset's locked test moved to test_sizes; drop it so only the unlocked step remains.
		editMaster(s, func(doc map[string]any) { delete(doc["workflow"].(map[string]any), "test_sizes") })
		out, _ := s.run(0, "hook", "verify", s.root)
		if out != "" {
			t.Fatalf("stdout=%q", out)
		}
		checkCalls(t, unlocked)

		s.write(".reifu.jsonc", generated)
		editMaster(s, func(doc map[string]any) {
			doc["project"].(map[string]any)["preset"] = "minimal"
		})
		s.run(0, "hook", "verify", s.root)
		checkCalls(t, pythonUVSteps)
	})
}
