package runner

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/withnic/reifu/internal/model"
	"github.com/withnic/reifu/internal/sysenv"
)

const (
	testCodexFeatures = "computer_use      stable   true\nbrowser_use  experimental false\nsleep_tool removed false\nundo stable true\n\n"
	testCodexMCP      = `[{"name":"global_srv","enabled":true,"transport":{"command":"secret-cmd"}},{"name":"project_srv","enabled":true},{"name":"off_srv","enabled":false}]`
)

// fakeCodexProbe answers the two fixed probes and records every request.
type fakeCodexProbe struct {
	features, mcp       string
	featuresErr, mcpErr error
	requests            []codexProbeRequest
}

func (f *fakeCodexProbe) run(ctx context.Context, req codexProbeRequest) ([]byte, error) {
	f.requests = append(f.requests, req)
	if _, ok := ctx.Deadline(); !ok {
		return nil, errors.New("probe without a deadline")
	}
	switch strings.Join(req.Args, " ") {
	case "features list":
		return []byte(f.features), f.featuresErr
	case "mcp list --json":
		return []byte(f.mcp), f.mcpErr
	}
	return nil, errors.New("unexpected probe " + strings.Join(req.Args, " "))
}

func codexTools(disable *[]string, global, project *bool) model.RunnerConfig {
	return model.RunnerConfig{Tools: &model.RunnerTools{CodexDisable: disable, GlobalMCP: global, ProjectMCP: project}}
}

// T3: the arguments built from the probe outputs and .codex/config.toml.
func TestCodexScopeArgs(t *testing.T) {
	mcpOff := func(names ...string) []string {
		var out []string
		for _, n := range names {
			out = append(out, "-c", "mcp_servers."+n+".enabled=false")
		}
		return out
	}
	projectTOML := "model = \"x\"\n  [mcp_servers.project_srv]  \ncommand = \"p\"\n[mcp_servers.\"quoted\"]\n[mcp_servers.other.env]\n"
	for _, tc := range []struct {
		name         string
		cfg          model.RunnerConfig
		toml         string
		mcp          string
		want         []string
		wantProbes   []string
		wantWarnings []string
	}{
		{name: "defaults", cfg: model.RunnerConfig{}, toml: projectTOML,
			want:       append([]string{"--disable", "computer_use", "--disable", "browser_use", "--disable", "sleep_tool"}, mcpOff("global_srv", "project_srv")...),
			wantProbes: []string{"features list", "mcp list --json"}},
		{name: "configured list keeps its order and skips unknown names", cfg: codexTools(&[]string{"undo", "not_a_feature", "sleep_tool"}, nil, nil),
			want: append([]string{"--disable", "undo", "--disable", "sleep_tool"}, mcpOff("global_srv", "project_srv")...), wantProbes: []string{"features list", "mcp list --json"}},
		{name: "empty list disables nothing", cfg: codexTools(&[]string{}, nil, nil),
			want: mcpOff("global_srv", "project_srv"), wantProbes: []string{"mcp list --json"}},
		{name: "project_mcp false stops project servers", cfg: codexTools(&[]string{}, nil, boolPtr(false)), toml: projectTOML,
			want: mcpOff("global_srv", "project_srv"), wantProbes: []string{"mcp list --json"}},
		{name: "project_mcp true keeps project servers", cfg: codexTools(&[]string{}, nil, boolPtr(true)), toml: projectTOML,
			want: mcpOff("global_srv"), wantProbes: []string{"mcp list --json"}},
		{name: "project_mcp true without a config stops all", cfg: codexTools(&[]string{}, nil, boolPtr(true)),
			want: mcpOff("global_srv", "project_srv"), wantProbes: []string{"mcp list --json"}},
		{name: "global_mcp true does not inspect MCP", cfg: codexTools(nil, boolPtr(true), boolPtr(false)),
			want: []string{"--disable", "computer_use", "--disable", "browser_use", "--disable", "sleep_tool"}, wantProbes: []string{"features list"}},
		{name: "missing enabled is stopped", cfg: codexTools(&[]string{}, nil, nil), mcp: `[{"name":"implicit"}]`,
			want: mcpOff("implicit"), wantProbes: []string{"mcp list --json"}},
		{name: "invalid names are not passed", cfg: codexTools(&[]string{}, nil, nil),
			mcp:  `[{"name":"bad.name","enabled":true},{"name":"a=b\nc","enabled":true},{"name":"","enabled":true},{"name":"ok-1_x","enabled":true}]`,
			want: mcpOff("ok-1_x"), wantProbes: []string{"mcp list --json"},
			wantWarnings: []string{`warning: codex MCP server "bad.name" has an unsupported name`, `"a=b ..."`, `warning: codex MCP server "" has`}},
		{name: "malformed MCP JSON", cfg: codexTools(&[]string{}, nil, nil), mcp: `{"name":"x"}`,
			wantProbes: []string{"mcp list --json"}, wantWarnings: []string{"warning: could not inspect codex mcp servers: parse JSON"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			if tc.toml != "" {
				put(t, root, ".codex/config.toml", tc.toml)
			}
			probe := &fakeCodexProbe{features: testCodexFeatures, mcp: firstSet(tc.mcp, testCodexMCP)}
			var diag bytes.Buffer
			got := codexScopeArgs(context.Background(), codexScope{Root: root, Executable: "codex-exe", Config: tc.cfg, Run: probe.run, Diagnostics: &diag})
			if !slices.Equal(got, tc.want) {
				t.Fatalf("args = %q, want %q", got, tc.want)
			}
			var probes []string
			for _, r := range probe.requests {
				probes = append(probes, strings.Join(r.Args, " "))
			}
			if !slices.Equal(probes, tc.wantProbes) {
				t.Fatalf("probes = %q, want %q", probes, tc.wantProbes)
			}
			requireContains(t, diag.String(), tc.wantWarnings...)
			if len(tc.wantWarnings) == 0 && diag.Len() != 0 {
				t.Fatalf("unexpected warnings: %s", diag.String())
			}
			if strings.Contains(diag.String(), "secret-cmd") {
				t.Fatalf("server details leaked: %s", diag.String())
			}
		})
	}
}

// T3: probe bounds and failures add nothing for the failed part and warn once.
func TestCodexScopeProbeBounds(t *testing.T) {
	defaultMCP := []string{"-c", "mcp_servers.global_srv.enabled=false", "-c", "mcp_servers.project_srv.enabled=false"}
	defaultDisable := []string{"--disable", "computer_use", "--disable", "browser_use", "--disable", "sleep_tool"}
	big := strings.Repeat("x", codexProbeOutputLimit+1)
	for _, tc := range []struct {
		name        string
		probe       fakeCodexProbe
		want        []string
		wantWarning string
	}{
		{"start error", fakeCodexProbe{featuresErr: exec.ErrNotFound, mcp: testCodexMCP}, defaultMCP,
			"warning: could not inspect codex features: " + exec.ErrNotFound.Error()},
		{"non-zero exit", fakeCodexProbe{features: testCodexFeatures, mcpErr: errors.New("exit status 2: line one\nline two")}, defaultDisable,
			"warning: could not inspect codex mcp servers: exit status 2: line one ...\n"},
		{"timeout", fakeCodexProbe{featuresErr: context.DeadlineExceeded, mcpErr: context.DeadlineExceeded}, nil,
			"warning: could not inspect codex features: timed out after 10s\nwarning: could not inspect codex mcp servers: timed out after 10s\n"},
		{"features output over the limit", fakeCodexProbe{features: big, mcp: testCodexMCP}, defaultMCP,
			"warning: could not inspect codex features: output exceeds 1048576 bytes\n"},
		{"mcp output over the limit", fakeCodexProbe{features: testCodexFeatures, mcp: "[" + big + "]"}, defaultDisable,
			"warning: could not inspect codex mcp servers: output exceeds 1048576 bytes\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			probe := tc.probe
			var diag bytes.Buffer
			got := codexScopeArgs(context.Background(), codexScope{Root: t.TempDir(), Executable: "codex-exe", Run: probe.run, Diagnostics: &diag})
			if !slices.Equal(got, tc.want) {
				t.Fatalf("args = %q, want %q", got, tc.want)
			}
			requireContains(t, diag.String(), tc.wantWarning)
			if n := strings.Count(diag.String(), "warning:"); n != strings.Count(tc.wantWarning, "warning:") {
				t.Fatalf("warnings = %q", diag.String())
			}
		})
	}

	t.Run("fixed arguments and the agent environment", func(t *testing.T) {
		t.Setenv(onFinishEnv, "notify")
		// A REIFU_TEST_SIZE left in the user's shell is dropped too (spec 043 §2.6).
		t.Setenv(model.TestSizeEnv, "small")
		root := t.TempDir()
		probe := &fakeCodexProbe{features: testCodexFeatures, mcp: "[]"}
		codexScopeArgs(context.Background(), codexScope{Root: root, Executable: "/opt/codex", Run: probe.run})
		cmd := exec.Command("/opt/codex")
		cmd.Dir = root
		wantEnv := agentEnvironment(cmd)
		if len(probe.requests) != 2 {
			t.Fatalf("requests = %+v", probe.requests)
		}
		for i, wantArgs := range [][]string{{"features", "list"}, {"mcp", "list", "--json"}} {
			req := probe.requests[i]
			if req.Executable != "/opt/codex" || req.Dir != root || !slices.Equal(req.Args, wantArgs) || !slices.Equal(req.Env, wantEnv) {
				t.Fatalf("request %d = %+v", i, req)
			}
			if slices.ContainsFunc(req.Env, func(e string) bool { return strings.HasPrefix(e, onFinishEnv+"=") }) {
				t.Fatalf("probe env keeps %s", onFinishEnv)
			}
			if slices.ContainsFunc(req.Env, func(e string) bool { return strings.HasPrefix(e, model.TestSizeEnv+"=") }) {
				t.Fatalf("probe env keeps %s", model.TestSizeEnv)
			}
		}
	})

	projectArgs := func(t *testing.T, root string) ([]string, string) {
		t.Helper()
		probe := &fakeCodexProbe{mcp: testCodexMCP}
		var diag bytes.Buffer
		got := codexScopeArgs(context.Background(), codexScope{Root: root, Executable: "codex",
			Config: codexTools(&[]string{}, nil, boolPtr(true)), Run: probe.run, Diagnostics: &diag})
		return got, diag.String()
	}
	stopsAll := []string{"-c", "mcp_servers.global_srv.enabled=false", "-c", "mcp_servers.project_srv.enabled=false"}
	t.Run("config.toml over the limit", func(t *testing.T) {
		root := t.TempDir()
		put(t, root, ".codex/config.toml", "[mcp_servers.project_srv]\n"+strings.Repeat("#", codexConfigLimit))
		got, diag := projectArgs(t, root)
		if !slices.Equal(got, stopsAll) {
			t.Fatalf("args = %q", got)
		}
		requireContains(t, diag, "warning: could not inspect codex mcp servers: .codex/config.toml exceeds 1048576 bytes")
	})
	t.Run("config.toml at the limit", func(t *testing.T) {
		root := t.TempDir()
		head := "[mcp_servers.project_srv]\n"
		put(t, root, ".codex/config.toml", head+strings.Repeat("#", codexConfigLimit-len(head)))
		if got, diag := projectArgs(t, root); !slices.Equal(got, stopsAll[:2]) || diag != "" {
			t.Fatalf("args = %q, warnings = %q", got, diag)
		}
	})
	t.Run("config.toml is a directory", func(t *testing.T) {
		root := t.TempDir()
		if err := os.MkdirAll(filepath.Join(root, ".codex", "config.toml"), 0o755); err != nil {
			t.Fatal(err)
		}
		if got, diag := projectArgs(t, root); !slices.Equal(got, stopsAll) || diag != "" {
			t.Fatalf("args = %q, warnings = %q", got, diag)
		}
	})
	t.Run("config.toml is a link", func(t *testing.T) {
		root := t.TempDir()
		put(t, root, "elsewhere.toml", "[mcp_servers.project_srv]\n")
		if err := os.MkdirAll(filepath.Join(root, ".codex"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(root, "elsewhere.toml"), filepath.Join(root, ".codex", "config.toml")); err != nil {
			// Windows without Developer Mode or admin rights cannot create
			// symlinks; the Lstat check is still covered on other platforms.
			t.Skipf("cannot create a symlink on %s: %v", runtime.GOOS, err)
		}
		if got, diag := projectArgs(t, root); !slices.Equal(got, stopsAll) || diag != "" {
			t.Fatalf("args = %q, warnings = %q", got, diag)
		}
	})
	t.Run(".codex links outside the root", func(t *testing.T) {
		root, outside := t.TempDir(), t.TempDir()
		put(t, outside, "config.toml", "[mcp_servers.project_srv]\n")
		if err := os.Symlink(outside, filepath.Join(root, ".codex")); err != nil {
			// Windows without Developer Mode or admin rights cannot create
			// symlinks; the root check is still covered on other platforms.
			t.Skipf("cannot create a symlink on %s: %v", runtime.GOOS, err)
		}
		if got, diag := projectArgs(t, root); !slices.Equal(got, stopsAll) || diag != "" {
			t.Fatalf("args = %q, warnings = %q", got, diag)
		}
	})
}

func TestWithCodexScope(t *testing.T) {
	args := []string{"--disable", "x", "-c", "mcp_servers.s.enabled=false"}
	builtin, err := ResolveAgent(t.TempDir(), model.ReifuConfig{}, "codex")
	if err != nil {
		t.Fatal(err)
	}
	got := withCodexScope(builtin, codexScopeResult{Args: args})
	want := append(slices.Clone(builtin.Argv[:len(builtin.Argv)-1]), append(slices.Clone(args), "-")...)
	if !slices.Equal(got.Argv, want) {
		t.Fatalf("argv = %q, want %q", got.Argv, want)
	}
	if builtin.Argv[len(builtin.Argv)-1] != "-" || slices.Contains(builtin.Argv, "--disable") {
		t.Fatalf("the original argv changed: %q", builtin.Argv)
	}
	for _, a := range []AgentCommand{
		{Name: "codex", Argv: []string{"codex", "exec", "-"}, IsCustom: true},
		{Name: "claude", Argv: []string{"claude", "-p"}},
	} {
		if got := withCodexScope(a, codexScopeResult{Args: args}); !slices.Equal(got.Argv, a.Argv) {
			t.Fatalf("%+v changed to %q", a, got.Argv)
		}
	}
	if got := withCodexScope(builtin, codexScopeResult{}); !slices.Equal(got.Argv, builtin.Argv) {
		t.Fatalf("no args changed argv: %q", got.Argv)
	}
}

func TestLimitedBuffer(t *testing.T) {
	b := &limitedBuffer{limit: 4}
	for _, chunk := range []string{"ab", "cde", "f"} {
		if n, err := b.Write([]byte(chunk)); n != len(chunk) || err != nil {
			t.Fatalf("write = %d, %v", n, err)
		}
	}
	if b.buf.String() != "abcd" || !b.overflow {
		t.Fatalf("buffer = %q, overflow %t", b.buf.String(), b.overflow)
	}
}

// fakeCodexOnPath puts a fake built-in codex first on PATH. It answers the
// probes (recorded one line each in probes.txt), records the agent arguments
// in argv.txt and, with REIFU_FAKE_CODEX_DELEGATE set, runs the helper agent
// as "review" for read-only (-s read-only or the spec 042 sandbox_mode
// replacement) and as "implement" otherwise.
func fakeCodexOnPath(t *testing.T) (dir string) {
	t.Helper()
	skipMedium(t)
	dir = t.TempDir()
	exe, err := filepath.Abs(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("REIFU_FAKE_CODEX_EXE", exe)
	t.Setenv("REIFU_FAKE_CODEX_DELEGATE", "")
	t.Setenv("REIFU_FAKE_CODEX_PROBE_FAIL", "")
	name, body := "codex", `#!/bin/sh
d="$(dirname "$0")"
case "$1" in
features)
  echo features >> "$d/probes.txt"
  if [ -n "$REIFU_FAKE_CODEX_PROBE_FAIL" ]; then echo "boom" >&2; exit 1; fi
  printf 'computer_use  stable  true\nsleep_tool  removed  false\nother_thing  stable  true\n'
  exit 0;;
mcp)
  echo mcp >> "$d/probes.txt"
  echo '[{"name":"global_srv","enabled":true},{"name":"off_srv","enabled":false}]'
  exit 0;;
esac
echo "$*" >> "$d/argv.txt"
if [ -z "$REIFU_FAKE_CODEX_DELEGATE" ]; then cat > /dev/null; echo "fake codex"; exit 0; fi
role=implement
case " $* " in *read-only*) role=review;; esac
exec "$REIFU_FAKE_CODEX_EXE" "-test.run=^TestHelperAgentProcess$" -- --env REIFU_HELPER_AGENT=1 "$role"
`
	if runtime.GOOS == "windows" {
		name, body = "codex.cmd", strings.ReplaceAll(`@echo off
setlocal
if "%~1"=="features" goto features
if "%~1"=="mcp" goto mcp
echo %*>>"%~dp0argv.txt"
if "%REIFU_FAKE_CODEX_DELEGATE%"=="" goto plain
set ROLE=implement
echo %* | findstr /C:"read-only" >nul && set ROLE=review
"%REIFU_FAKE_CODEX_EXE%" "-test.run=^TestHelperAgentProcess$" -- --env REIFU_HELPER_AGENT=1 %ROLE%
exit /b %ERRORLEVEL%
:plain
findstr "^" >nul
echo fake codex
exit /b 0
:features
echo features>>"%~dp0probes.txt"
if not "%REIFU_FAKE_CODEX_PROBE_FAIL%"=="" goto fail
echo computer_use  stable  true
echo sleep_tool  removed  false
echo other_thing  stable  true
exit /b 0
:fail
echo boom 1>&2
exit /b 1
:mcp
echo mcp>>"%~dp0probes.txt"
echo [{"name":"global_srv","enabled":true},{"name":"off_srv","enabled":false}]
exit /b 0
`, "\n", "\r\n")
	}
	put(t, dir, name, body)
	if err := os.Chmod(filepath.Join(dir, name), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return dir
}

// fakeCodexCalls returns the probe lines and the recorded agent argument lines.
func fakeCodexCalls(t *testing.T, dir string) (probes, argv []string) {
	t.Helper()
	lines := func(name string) []string {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			t.Fatal(err)
		}
		text := strings.TrimSpace(strings.ReplaceAll(string(data), "\r\n", "\n"))
		if text == "" {
			return nil
		}
		return strings.Split(text, "\n")
	}
	return lines("probes.txt"), lines("argv.txt")
}

// fakeCodexScope is the scope the fake codex's probe outputs yield by default.
const fakeCodexScope = "--disable computer_use --disable sleep_tool -c mcp_servers.global_srv.enabled=false -"

// fakeCacheProbe answers `go env <name>` from a table and records requests.
type fakeCacheProbe struct {
	out      map[string]string
	err      map[string]error
	requests []codexProbeRequest
}

func (f *fakeCacheProbe) run(ctx context.Context, req codexProbeRequest) ([]byte, error) {
	f.requests = append(f.requests, req)
	if _, ok := ctx.Deadline(); !ok {
		return nil, errors.New("probe without a deadline")
	}
	name := req.Args[len(req.Args)-1]
	return []byte(f.out[name]), f.err[name]
}

// T3 (spec 042): finding the cache directories outside the sandbox.
func TestCodexCacheDirsProbe(t *testing.T) {
	t.Setenv("GOTOOLCHAIN", "auto")
	resolve := func(p string) string {
		t.Helper()
		r, err := sysenv.ResolvePath(p)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	mkdir := func(parts ...string) string {
		t.Helper()
		dir := filepath.Join(parts...)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	home := resolve(t.TempDir())
	root := resolve(t.TempDir())
	binDir := resolve(t.TempDir())
	goExe := filepath.Join(binDir, "go")
	gocache := mkdir(home, "gocache")
	modcache := mkdir(home, "modcache")
	pathEntry := filepath.Join(home, "pathy", "bin")
	mkdir(pathEntry)
	getenv := func(name string) string {
		if name == "PATH" {
			return binDir + string(os.PathListSeparator) + pathEntry
		}
		return ""
	}
	lookGo := func(file string) (string, error) {
		if file != "go" {
			return "", errors.New("unexpected executable " + file)
		}
		return goExe, nil
	}
	probe := func(names []string, fake *fakeCacheProbe, look func(string) (string, error)) ([]string, []string, string) {
		var diag bytes.Buffer
		dirs, unusable, _ := probeCacheDirs(context.Background(), cacheDirProbe{Root: root, Names: names,
			Home: func() (string, error) { return home, nil }, Getenv: getenv, LookPath: look, Run: fake.run, Diagnostics: &diag})
		for _, p := range []string{home, root, binDir} {
			if strings.Contains(diag.String(), p) {
				t.Fatalf("warning carries a path: %s", diag.String())
			}
		}
		return dirs, unusable, diag.String()
	}

	t.Run("request, first line, empty and duplicates", func(t *testing.T) {
		fake := &fakeCacheProbe{out: map[string]string{
			"GOCACHE":    gocache + "\r\nsecond line\n",
			"GOMODCACHE": "  " + gocache + string(filepath.Separator) + "\n",
			"GOTMPDIR":   "\n",
		}}
		dirs, unusable, diag := probe([]string{"GOCACHE", "GOMODCACHE", "GOTMPDIR"}, fake, lookGo)
		if !slices.Equal(dirs, []string{gocache}) || len(unusable) != 0 || diag != "" {
			t.Fatalf("dirs = %q, unusable = %q, diag = %q", dirs, unusable, diag)
		}
		cmd := exec.Command(goExe)
		cmd.Dir = home
		var wantEnv []string
		for _, e := range agentEnvironment(cmd) {
			if name, _, _ := strings.Cut(e, "="); !sysenv.EnvNameEqual(name, "GOTOOLCHAIN") {
				wantEnv = append(wantEnv, e)
			}
		}
		wantEnv = append(wantEnv, "GOTOOLCHAIN=local")
		if len(fake.requests) != 3 {
			t.Fatalf("requests = %+v", fake.requests)
		}
		for i, name := range []string{"GOCACHE", "GOMODCACHE", "GOTMPDIR"} {
			req := fake.requests[i]
			if req.Executable != goExe || !slices.Equal(req.Args, []string{"env", name}) || req.Dir != home || !slices.Equal(req.Env, wantEnv) {
				t.Fatalf("request %d = %+v", i, req)
			}
			if slices.Contains(req.Env, "GOTOOLCHAIN=auto") {
				t.Fatalf("GOTOOLCHAIN=auto kept: %q", req.Env)
			}
		}
	})

	t.Run("no names starts nothing", func(t *testing.T) {
		fake := &fakeCacheProbe{}
		if dirs, unusable, diag := probe(nil, fake, lookGo); dirs != nil || unusable != nil || diag != "" || len(fake.requests) != 0 {
			t.Fatalf("dirs = %q, unusable = %q, diag = %q, requests = %d", dirs, unusable, diag, len(fake.requests))
		}
	})

	for _, tc := range []struct {
		name string
		look func(string) (string, error)
		want string
	}{
		{"executable not found", func(string) (string, error) { return "", exec.ErrNotFound }, "executable not found"},
		{"relative PATH entry", func(string) (string, error) { return "go", exec.ErrDot }, "executable found in a relative PATH entry"},
		{"executable inside the root", func(string) (string, error) { return filepath.Join(root, "bin", "go"), nil }, "executable is inside the project root"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeCacheProbe{out: map[string]string{"GOCACHE": gocache}}
			dirs, unusable, diag := probe([]string{"GOCACHE", "GOMODCACHE"}, fake, tc.look)
			if len(dirs) != 0 || !slices.Equal(unusable, []string{"GOCACHE", "GOMODCACHE"}) || len(fake.requests) != 0 {
				t.Fatalf("dirs = %q, unusable = %q, requests = %d", dirs, unusable, len(fake.requests))
			}
			want := "warning: codex sandbox cannot use cache GOCACHE: " + tc.want + "\nwarning: codex sandbox cannot use cache GOMODCACHE: " + tc.want + "\n"
			if diag != want {
				t.Fatalf("diag = %q, want %q", diag, want)
			}
		})
	}

	for _, tc := range []struct {
		name string
		out  string
		err  error
		want string
	}{
		{"start error", "", exec.ErrNotFound, exec.ErrNotFound.Error()},
		{"non-zero exit", "", errors.New("exit status 1: go: bad " + home + "\nmore"), "exit status 1: go: bad <path> ..."},
		{"timeout", "", context.DeadlineExceeded, "timed out after 10s"},
		{"output over the limit", strings.Repeat("x", cacheDirOutputLimit+1), nil, "output exceeds 65536 bytes"},
		{"home is unsafe", home, nil, "is the home directory"},
		{"missing directory", filepath.Join(home, "missing"), nil, "directory does not exist"},
		{"ancestor of a PATH entry", filepath.Join(home, "pathy"), nil, "overlaps a sensitive directory (PATH entry)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeCacheProbe{out: map[string]string{"GOCACHE": gocache, "GOMODCACHE": tc.out}, err: map[string]error{"GOMODCACHE": tc.err}}
			dirs, unusable, diag := probe([]string{"GOMODCACHE", "GOCACHE"}, fake, lookGo)
			if !slices.Equal(dirs, []string{gocache}) || !slices.Equal(unusable, []string{"GOMODCACHE"}) {
				t.Fatalf("dirs = %q, unusable = %q", dirs, unusable)
			}
			if want := "warning: codex sandbox cannot use cache GOMODCACHE: " + tc.want + "\n"; diag != want {
				t.Fatalf("diag = %q, want %q", diag, want)
			}
		})
	}

	t.Run("both used in order", func(t *testing.T) {
		fake := &fakeCacheProbe{out: map[string]string{"GOCACHE": gocache, "GOMODCACHE": modcache}}
		if dirs, _, diag := probe([]string{"GOMODCACHE", "GOCACHE"}, fake, lookGo); !slices.Equal(dirs, []string{modcache, gocache}) || diag != "" {
			t.Fatalf("dirs = %q, diag = %q", dirs, diag)
		}
	})

	for _, windows := range []bool{true, false} {
		t.Run(fmt.Sprintf("read-only profile from the OS check %t", windows), func(t *testing.T) {
			fake := &fakeCacheProbe{out: map[string]string{"GOCACHE": gocache}}
			replace(t, &cacheDirRunner, fake.run)
			replace(t, &cacheDirLookPath, lookGo)
			replace(t, &cacheDirHome, func() (string, error) { return home, nil })
			replace(t, &cacheDirGetenv, getenv)
			replace(t, &codexReadOnlyProfileOS, func() bool { return windows })
			replace(t, &codexProbeRunner, (&fakeCodexProbe{features: testCodexFeatures, mcp: "[]"}).run)
			var diag bytes.Buffer
			e := &execution{Options: Options{Root: root, Diagnostics: &diag,
				Config: model.ReifuConfig{Workflow: model.WorkflowModel{CacheDirs: []string{"GOCACHE"}}}}}
			e.probeCodexScope(context.Background(), "codex-exe")
			got := e.codexScope
			if got.ReadOnlyProfile != windows || !slices.Equal(got.WritableDirs, []string{gocache}) || len(got.UnusableCaches) != 0 || len(got.Args) == 0 {
				t.Fatalf("scope = %+v", got)
			}
			if strings.Contains(diag.String(), "does not use cache dirs on this OS") {
				t.Fatalf("probe warned about the OS: %s", diag.String())
			}
		})
	}
}

// replace sets *p to v for the test.
func replace[T any](t *testing.T, p *T, v T) {
	t.Helper()
	old := *p
	*p = v
	t.Cleanup(func() { *p = old })
}

// T4 (spec 042): the cache arguments per role.
func TestWithCodexScopeCacheDirs(t *testing.T) {
	root := t.TempDir()
	scopeArgs := []string{"--disable", "computer_use", "-c", "mcp_servers.s.enabled=false"}
	dirs := []string{`C:\Users\me\AppData\Local\go-build`, `/tmp/a"b`}
	roots := `-c sandbox_workspace_write.writable_roots=["C:\\Users\\me\\AppData\\Local\\go-build","/tmp/a\"b"] -`
	profile := `-c default_permissions="reifu_read_only" -c permissions.reifu_read_only.filesystem={":root"="read",":tmpdir"="write","C:\\Users\\me\\AppData\\Local\\go-build"="write","/tmp/a\"b"="write"} -`
	cfg := func(mode model.SandboxMode, policy model.ApprovalPolicy) model.ReifuConfig {
		return model.ReifuConfig{Sandbox: model.SandboxModel{Mode: mode, ApprovalPolicy: policy}}
	}
	implementer, err := ResolveAgent(root, cfg(model.SandboxWorkspaceWrite, model.ApprovalNever), "codex")
	if err != nil {
		t.Fatal(err)
	}
	reviewer, err := ResolveReviewer(root, cfg(model.SandboxWorkspaceWrite, model.ApprovalNever), "codex", true)
	if err != nil {
		t.Fatal(err)
	}
	readOnly, err := ResolveAgent(root, cfg(model.SandboxReadOnly, model.ApprovalNever), "codex")
	if err != nil {
		t.Fatal(err)
	}
	full, err := ResolveAgent(root, cfg(model.SandboxDangerFullAccess, model.ApprovalOnRequest), "codex")
	if err != nil {
		t.Fatal(err)
	}
	joined := func(a AgentCommand) string { return strings.Join(a.Argv, " ") }
	plain := func(a AgentCommand) string { // the spec 041 form: scope args before "-"
		return strings.TrimSuffix(joined(a), " -") + " " + strings.Join(scopeArgs, " ") + " -"
	}
	profiled := func(a AgentCommand) string {
		s := strings.Replace(plain(a), "-s read-only", `-c sandbox_mode="read-only"`, 1)
		return strings.TrimSuffix(s, " -") + " " + profile
	}
	if !strings.Contains(joined(reviewer), "-s read-only") || !strings.Contains(joined(implementer), "-s workspace-write") {
		t.Fatalf("unexpected base argv: %q / %q", reviewer.Argv, implementer.Argv)
	}
	for _, tc := range []struct {
		name  string
		agent AgentCommand
		scope codexScopeResult
		want  string
	}{
		{"workspace-write", implementer, codexScopeResult{Args: scopeArgs, WritableDirs: dirs, ReadOnlyProfile: true},
			strings.TrimSuffix(plain(implementer), " -") + " " + roots},
		{"workspace-write without profile", implementer, codexScopeResult{Args: scopeArgs, WritableDirs: dirs},
			strings.TrimSuffix(plain(implementer), " -") + " " + roots},
		{"workspace-write without scope args", implementer, codexScopeResult{WritableDirs: dirs},
			strings.TrimSuffix(joined(implementer), " -") + " " + roots},
		{"reviewer with profile", reviewer, codexScopeResult{Args: scopeArgs, WritableDirs: dirs, ReadOnlyProfile: true}, profiled(reviewer)},
		{"sandbox read-only with profile", readOnly, codexScopeResult{Args: scopeArgs, WritableDirs: dirs, ReadOnlyProfile: true}, profiled(readOnly)},
		{"reviewer without profile", reviewer, codexScopeResult{Args: scopeArgs, WritableDirs: dirs}, plain(reviewer)},
		{"danger-full-access", full, codexScopeResult{Args: scopeArgs, WritableDirs: dirs, ReadOnlyProfile: true}, plain(full)},
		{"no writable caches, workspace-write", implementer, codexScopeResult{Args: scopeArgs, UnusableCaches: []string{"GOCACHE"}, ReadOnlyProfile: true}, plain(implementer)},
		{"no writable caches, read-only", reviewer, codexScopeResult{Args: scopeArgs, ReadOnlyProfile: true}, plain(reviewer)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := joined(withCodexScope(tc.agent, tc.scope))
			if got != tc.want {
				t.Fatalf("argv = %s\nwant   %s", got, tc.want)
			}
			if !tc.scope.ReadOnlyProfile && (strings.Contains(got, "default_permissions") || strings.Contains(got, "permissions.")) {
				t.Fatalf("profile without ReadOnlyProfile: %s", got)
			}
		})
	}
	// The exact element for one path, as Codex receives it.
	got := withCodexScope(implementer, codexScopeResult{WritableDirs: dirs[:1]})
	if want := `sandbox_workspace_write.writable_roots=["C:\\Users\\me\\AppData\\Local\\go-build"]`; !slices.Contains(got.Argv, want) {
		t.Fatalf("argv = %q, want element %q", got.Argv, want)
	}
	if strings.Contains(joined(reviewer), "sandbox_mode") {
		t.Fatalf("the original argv changed: %q", reviewer.Argv)
	}
	for _, a := range []AgentCommand{
		{Name: "codex", Argv: []string{"codex", "exec", "-s", "read-only", "-"}, IsCustom: true},
		{Name: "claude", Argv: []string{"claude", "-p"}},
	} {
		if got := withCodexScope(a, codexScopeResult{Args: scopeArgs, WritableDirs: dirs, ReadOnlyProfile: true}); !slices.Equal(got.Argv, a.Argv) {
			t.Fatalf("%+v changed to %q", a, got.Argv)
		}
	}
}

// fakeGoOnPath puts a fake go first on PATH for the cache probes (spec 042).
// Each call is recorded in go-calls.txt and `go env <NAME>` prints
// <cacheBase>/<NAME>; cacheBase holds GOCACHE and GOMODCACHE directories and
// is a separate temporary directory, so it overlaps no PATH entry.
func fakeGoOnPath(t *testing.T) (dir, cacheBase string) {
	t.Helper()
	dir, cacheBase = t.TempDir(), t.TempDir()
	for _, name := range []string{"GOCACHE", "GOMODCACHE"} {
		if err := os.MkdirAll(filepath.Join(cacheBase, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("REIFU_FAKE_GO_CACHE", cacheBase)
	// REIFU_FAKE_GO_EMPTY names one cache whose value is unset (empty output).
	t.Setenv("REIFU_FAKE_GO_EMPTY", "")
	name, body := "go", `#!/bin/sh
echo "$*" >> "$(dirname "$0")/go-calls.txt"
if [ -n "$REIFU_FAKE_GO_EMPTY" ] && [ "$2" = "$REIFU_FAKE_GO_EMPTY" ]; then echo; exit 0; fi
echo "$REIFU_FAKE_GO_CACHE/$2"
`
	if runtime.GOOS == "windows" {
		name, body = "go.cmd", strings.ReplaceAll(`@echo off
echo %*>>"%~dp0go-calls.txt"
if "%~2"=="%REIFU_FAKE_GO_EMPTY%" goto empty
echo %REIFU_FAKE_GO_CACHE%\%~2
exit /b 0
:empty
echo.
exit /b 0
`, "\n", "\r\n")
	}
	put(t, dir, name, body)
	if err := os.Chmod(filepath.Join(dir, name), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	// The probes run in a temporary home; read-only agents get the profile.
	home, err := sysenv.ResolvePath(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	replace(t, &cacheDirHome, func() (string, error) { return home, nil })
	replace(t, &codexReadOnlyProfileOS, func() bool { return true })
	return dir, cacheBase
}

// fakeGoCalls returns the recorded fake go arguments, quotes removed.
func fakeGoCalls(t *testing.T, dir string) []string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "go-calls.txt"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var calls []string
	for _, line := range strings.Split(string(data), "\n") {
		if line = strings.TrimSpace(strings.ReplaceAll(line, `"`, "")); line != "" {
			calls = append(calls, line)
		}
	}
	return calls
}
