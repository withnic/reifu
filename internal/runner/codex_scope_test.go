package runner

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/withnic/reifu/internal/model"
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
	got := withCodexScope(builtin, args)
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
		if got := withCodexScope(a, args); !slices.Equal(got.Argv, a.Argv) {
			t.Fatalf("%+v changed to %q", a, got.Argv)
		}
	}
	if got := withCodexScope(builtin, nil); !slices.Equal(got.Argv, builtin.Argv) {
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
// as "review" for -s read-only and as "implement" otherwise.
func fakeCodexOnPath(t *testing.T) (dir string) {
	t.Helper()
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
case " $* " in *" read-only "*) role=review;; esac
exec "$REIFU_FAKE_CODEX_EXE" "-test.run=^TestHelperAgentProcess$" -- "$role"
`
	if runtime.GOOS == "windows" {
		name, body = "codex.cmd", strings.ReplaceAll(`@echo off
setlocal
if "%~1"=="features" goto features
if "%~1"=="mcp" goto mcp
echo %*>>"%~dp0argv.txt"
if "%REIFU_FAKE_CODEX_DELEGATE%"=="" goto plain
set ROLE=implement
echo %* | findstr /C:" read-only " >nul && set ROLE=review
"%REIFU_FAKE_CODEX_EXE%" "-test.run=^TestHelperAgentProcess$" -- %ROLE%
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
