package runner

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/withnic/reifu/internal/fsx"
	"github.com/withnic/reifu/internal/model"
	"github.com/withnic/reifu/internal/sysenv"
)

// cacheDirOutputLimit caps the stdout read from each cache probe (spec 042 §2.2).
const cacheDirOutputLimit = 64 << 10

var (
	// cacheDirRunner starts the cache probes; tests replace it.
	cacheDirRunner codexProbeFunc = runCacheDirProbe
	// cacheDirLookPath finds the probe's executable on PATH; tests replace it.
	cacheDirLookPath = exec.LookPath
	// cacheDirHome returns the resolved home directory the probes run in.
	cacheDirHome = resolvedUserHome
	// cacheDirGetenv supplies CODEX_HOME and PATH for the sensitive directories.
	cacheDirGetenv = os.Getenv
	// codexReadOnlyProfileOS decides once per probe whether read-only Codex
	// agents get the permission profile (verified on Windows only, spec 042 §2.3).
	codexReadOnlyProfileOS = sysenv.IsWindows
)

func resolvedUserHome() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return sysenv.ResolvePath(home)
}

// cacheDirProbe holds what is needed to find the writable cache directories.
type cacheDirProbe struct {
	Root        string
	Names       []string
	Home        func() (string, error)
	Getenv      func(string) string
	LookPath    func(string) (string, error)
	Run         codexProbeFunc
	Timeout     time.Duration
	Diagnostics io.Writer
}

// probeCacheDirs runs the fixed command of each workflow.cache_dirs name
// outside the sandbox and returns the resolved directories that passed
// fsx.ValidateExternalWritableDir, deduplicated in configuration order, and the
// names that could not be used, and the names whose directory is writable. An
// empty value is skipped silently. Each failure writes one warning line naming
// the cache and a reason without paths.
func probeCacheDirs(ctx context.Context, p cacheDirProbe) (dirs, unusable, usable []string) {
	if len(p.Names) == 0 {
		return nil, nil, nil
	}
	if p.Home == nil {
		p.Home = resolvedUserHome
	}
	if p.Getenv == nil {
		p.Getenv = os.Getenv
	}
	if p.LookPath == nil {
		p.LookPath = exec.LookPath
	}
	if p.Run == nil {
		p.Run = runCacheDirProbe
	}
	if p.Timeout <= 0 {
		p.Timeout = codexProbeTimeout
	}
	if p.Diagnostics == nil {
		p.Diagnostics = io.Discard
	}
	home, homeErr := p.Home()
	var sensitive []sysenv.SensitiveDir
	if homeErr == nil {
		sensitive = sysenv.AgentSensitiveDirs(home, p.Getenv)
	}
	for _, name := range p.Names {
		dir, err := p.one(ctx, name, home, homeErr, sensitive)
		switch {
		case err != nil:
			reason := redactPaths(err.Error(), home, p.Root)
			fmt.Fprintf(p.Diagnostics, "warning: codex sandbox cannot use cache %s: %s\n", name, truncateReason(reason))
			unusable = append(unusable, name)
		case dir == "":
		default:
			usable = append(usable, name)
			if !slices.ContainsFunc(dirs, func(d string) bool { return fsx.SamePath(d, dir) }) {
				dirs = append(dirs, dir)
			}
		}
	}
	return dirs, unusable, usable
}

// one probes a single name; an empty directory without error means unset.
func (p cacheDirProbe) one(ctx context.Context, name, home string, homeErr error, sensitive []sysenv.SensitiveDir) (string, error) {
	entry, ok := model.CacheDirProbes[name]
	if !ok || len(entry.Command) == 0 {
		return "", errors.New("unknown cache")
	}
	if homeErr != nil {
		return "", errors.New("cannot locate the home directory")
	}
	executable, err := p.LookPath(entry.Command[0])
	if errors.Is(err, exec.ErrDot) {
		return "", errors.New("executable found in a relative PATH entry")
	}
	if err != nil {
		return "", errors.New("executable not found")
	}
	if abs, err := filepath.Abs(executable); err == nil {
		executable = abs
	}
	if fsx.IsWithinDir(p.Root, executable) {
		return "", errors.New("executable is inside the project root")
	}
	cmd := exec.Command(executable)
	cmd.Dir = home
	env := withEnvOverrides(agentEnvironment(cmd), entry.Env)
	probeCtx, cancel := context.WithTimeout(ctx, p.Timeout)
	defer cancel()
	out, err := p.Run(probeCtx, codexProbeRequest{Executable: executable, Args: slices.Clone(entry.Command[1:]), Dir: home, Env: env})
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return "", fmt.Errorf("timed out after %s", p.Timeout)
		}
		return "", err
	}
	if len(out) > cacheDirOutputLimit {
		return "", fmt.Errorf("output exceeds %d bytes", cacheDirOutputLimit)
	}
	line, _, _ := strings.Cut(string(out), "\n")
	value := strings.TrimSpace(line)
	if value == "" {
		return "", nil
	}
	return fsx.ValidateExternalWritableDir(value, p.Root, home, sensitive)
}

// withEnvOverrides replaces or appends each NAME=value of overrides in env,
// comparing names the way the OS does.
func withEnvOverrides(env, overrides []string) []string {
	out := slices.Clone(env)
	for _, o := range overrides {
		name, _, _ := strings.Cut(o, "=")
		out = slices.DeleteFunc(out, func(entry string) bool {
			n, _, _ := strings.Cut(entry, "=")
			return sysenv.EnvNameEqual(n, name)
		})
		out = append(out, o)
	}
	return out
}

// redactPaths removes the home and root paths from a probe's error output so
// warnings and logs never carry them.
func redactPaths(s string, paths ...string) string {
	for _, p := range paths {
		if p != "" {
			s = strings.ReplaceAll(s, p, "<path>")
		}
	}
	return s
}

// runCacheDirProbe starts the probe through sysenv.PrepareCommand without a
// shell, with empty stdin, reading at most cacheDirOutputLimit+1 bytes.
func runCacheDirProbe(ctx context.Context, req codexProbeRequest) ([]byte, error) {
	factory, err := sysenv.PrepareCommand(req.Executable, req.Args)
	if err != nil {
		return nil, err
	}
	return runLimitedProbe(ctx, factory(ctx), req, cacheDirOutputLimit)
}
