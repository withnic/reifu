package app

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/withnic/reifu/internal/fsx"
	"github.com/withnic/reifu/internal/jsonc"
	"github.com/withnic/reifu/internal/model"
	"github.com/withnic/reifu/internal/scan"
	"github.com/withnic/reifu/internal/syncer"
	"github.com/withnic/reifu/internal/sysenv"
	"github.com/withnic/reifu/internal/verifycache"
)

type hookStdinPayload struct {
	StopHookActive bool `json:"stop_hook_active"`
}

func (c CLI) hook(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: " + hookUsage)
	}
	switch args[0] {
	case "verify":
		return c.hookVerify(args[1:])
	case "--help", "-h", "help":
		_, err := fmt.Fprintln(c.Stdout, "Usage: "+hookUsage)
		return err
	default:
		return fmt.Errorf("unknown hook command %q", args[0])
	}
}

// hookVerify executes workflow.verify_steps defined in .reifu.jsonc in a
// cross-platform way without shell syntax differences or stdout pollution.
// It exits 0 when stop_hook_active is true, BLOCKED_REPORT.md exists, or any
// require_files entry is not yet present; it exits 2 when a verification step fails.
// When the fingerprint of the project matches the last passing verification it
// exits 0 without scanning or running steps, unless --force or
// REIFU_VERIFY_FORCE asks to verify anyway (spec 038 §2.1).
func (c CLI) hookVerify(args []string) error {
	f := c.flags("hook verify", "[--force] [--size <small|medium|large|full>] [dir]")
	force := f.Bool("force", false, "verify even when nothing changed since the last passing verification")
	sizeFlag := f.String("size", "", "test size to run: small, medium, large, or full (default: $REIFU_TEST_SIZE, then full)")
	root, err := c.projectRoot(f, "hook verify", args)
	if err != nil {
		return err
	}
	sizeSet := false
	f.Visit(func(fl *flag.Flag) { sizeSet = sizeSet || fl.Name == "size" })
	if sizeSet && !validHookTestSize(*sizeFlag) {
		return fmt.Errorf("invalid --size %q (use small, medium, large, or full)\nusage: %s", *sizeFlag, hookUsage)
	}
	if c.isStopHookActive() {
		return nil
	}
	if _, err := os.Stat(filepath.Join(root, "BLOCKED_REPORT.md")); err == nil {
		return nil
	}
	master, err := readRegular(root, syncer.MasterPath)
	if err != nil {
		return err
	}
	var cfg model.ReifuConfig
	var parseErr error
	if master != nil {
		parseErr = jsonc.Unmarshal(master, &cfg)
		cfg.ApplyDefaults()
	}
	for _, req := range cfg.Workflow.RequireFiles {
		if err := fsx.ValidateWithinRoot(root, req); err != nil {
			return err
		}
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(req))); os.IsNotExist(err) {
			return nil
		}
	}
	requested := *sizeFlag
	if !sizeSet {
		requested = c.envTestSize()
	}
	// A configuration that fails to load or validate is reported by the
	// steps below; resolving sizes from it could hide the real cause.
	var tests resolvedTests
	if master != nil && parseErr == nil && cfg.Validate() == nil {
		if tests, err = resolveHookTests(cfg.Workflow.TestSizes, requested); err != nil {
			return err
		}
	}
	ctx := context.Background()
	var before string
	if master != nil && parseErr == nil {
		before = c.verifyFingerprint(ctx, root, master, tests.name)
	}
	forced := *force || os.Getenv(verifyForceEnv) != ""
	if before != "" && !forced {
		if saved, ok := verifycache.Load(root); ok && saved == before {
			_, err := fmt.Fprintln(c.Stderr, verifySkippedLine)
			return err
		}
	}
	if err := verifycache.Clear(root); err != nil {
		fmt.Fprintf(c.Stderr, "warning: could not remove verify state %s: %v\n", verifycache.StatePath, verifyStateCause(err))
	}
	if err := c.runHookVerify(ctx, root, master, cfg, parseErr, tests); err != nil {
		return err
	}
	if before == "" {
		return nil
	}
	// A step that rewrote the worktree (gofmt -w) did not verify the new
	// state, so only an unchanged fingerprint is saved.
	if after := c.verifyFingerprint(ctx, root, master, tests.name); after == before {
		if err := verifycache.Save(root, before); err != nil {
			fmt.Fprintf(c.Stderr, "warning: could not save verify state %s: %v\n", verifycache.StatePath, verifyStateCause(err))
		}
	}
	return nil
}

const (
	hookUsage = "reifu hook <verify> [--force] [--size <small|medium|large|full>] [dir]"
	// verifyForceEnv set to any nonempty value works like --force. reifu run
	// sets it for gate commands.
	verifyForceEnv         = "REIFU_VERIFY_FORCE"
	verifySkippedLine      = "reifu hook verify: skipped (no changes since the last passing verification; use --force to verify anyway)"
	invalidTestSizeEnvLine = "warning: ignoring invalid " + model.TestSizeEnv + " (use small, medium, or full)"
)

// resolvedTests are the workflow.test_sizes commands hook verify runs after
// verify_steps (spec 043 §2.5).
type resolvedTests struct {
	// name is the resolved size ("" when test_sizes is empty).
	name  string
	steps [][]string
	// full is the size full resolves to, for the size line.
	full string
}

func resolveHookTests(sizes model.TestSizes, requested string) (resolvedTests, error) {
	name, steps, err := model.ResolveTestSize(sizes, requested)
	if err != nil {
		return resolvedTests{}, err
	}
	full, _, err := model.ResolveTestSize(sizes, model.TestSizeFull)
	if err != nil {
		return resolvedTests{}, err
	}
	return resolvedTests{name: name, steps: steps, full: full}, nil
}

func validHookTestSize(size string) bool {
	switch size {
	case model.TestSizeSmall, model.TestSizeMedium, model.TestSizeLarge, model.TestSizeFull:
		return true
	}
	return false
}

// envTestSize reads REIFU_TEST_SIZE: unset or empty means full; values other
// than small, medium and full (large included) warn without printing the
// value and mean full.
func (c CLI) envTestSize() string {
	value := os.Getenv(model.TestSizeEnv)
	switch value {
	case "":
		return model.TestSizeFull
	case model.TestSizeSmall, model.TestSizeMedium, model.TestSizeFull:
		return value
	}
	fmt.Fprintln(c.Stderr, invalidTestSizeEnvLine)
	return model.TestSizeFull
}

// verifyOptions replace the reifu build and executable that enter the verify
// fingerprint (used in tests).
type verifyOptions struct {
	version     func() string
	executable  func() (string, error)
	fingerprint verifycache.Options
}

// verifyFingerprint returns the fingerprint of root, or "" when it cannot be
// taken (the caller then verifies and saves nothing; nothing is printed).
func (c CLI) verifyFingerprint(ctx context.Context, root string, master []byte, testSize string) string {
	version, executable := verifyVersion, os.Executable
	var options verifycache.Options
	if v := c.verify; v != nil {
		if v.version != nil {
			version = v.version
		}
		if v.executable != nil {
			executable = v.executable
		}
		options = v.fingerprint
	}
	exe, err := executable()
	if err != nil {
		return ""
	}
	fingerprint, err := options.Fingerprint(ctx, root, verifycache.Inputs{
		Config:     master,
		Version:    version(),
		Executable: exe,
		Identity:   c.scanIdentity(),
		TestSize:   testSize,
	})
	if err != nil {
		return ""
	}
	return fingerprint
}

// verifyVersion encodes the parts of the running build that enter the
// fingerprint (spec 038 §2.2).
func verifyVersion() string {
	info := CurrentVersionInfo()
	data, _ := json.Marshal(struct {
		Version   string `json:"version"`
		Commit    string `json:"commit"`
		Dirty     bool   `json:"dirty"`
		GoVersion string `json:"go_version"`
		OS        string `json:"os"`
		Arch      string `json:"arch"`
	}{info.Version, info.Commit, info.Dirty, info.GoVersion, info.OS, info.Arch})
	return string(data)
}

func verifyStateCause(err error) error {
	if cause := errors.Unwrap(err); cause != nil {
		return cause
	}
	return err
}

// runHookVerify runs the secret scan, the configuration checks,
// workflow.verify_steps and the resolved workflow.test_sizes commands.
func (c CLI) runHookVerify(ctx context.Context, root string, master []byte, cfg model.ReifuConfig, parseErr error, tests resolvedTests) error {
	repo, err := scan.Open(ctx, root)
	if err == nil {
		result, err := repo.Scan(ctx, scan.Options{GuardConfig: true, Identity: c.scanIdentity()})
		if err != nil {
			return err
		}
		if len(result.Findings) != 0 {
			if err := result.Write(c.Stderr); err != nil {
				return err
			}
		}
		if result.Errors > 0 {
			return &model.ExitError{Code: model.ExitDrift}
		}
	} else if !errors.Is(err, scan.ErrNotRepository) {
		return err
	}
	if parseErr != nil {
		return fmt.Errorf("parse %s: %w", syncer.MasterPath, parseErr)
	}
	if master == nil {
		return nil
	}
	if err := cfg.Validate(); err != nil {
		return fmt.Errorf("validate %s: %w", syncer.MasterPath, err)
	}
	steps := append(slices.Clone(cfg.Workflow.VerifySteps), tests.steps...)
	if err := checkUVNoSync(cfg, steps); err != nil {
		return err
	}
	if tests.name != tests.full {
		if _, err := fmt.Fprintf(c.Stderr, "reifu hook verify: test size %s (run with --size full for the full tests)\n", tests.name); err != nil {
			return err
		}
	}
	return c.runVerifySteps(ctx, root, steps)
}

// runVerifySteps runs each step without a shell from root, skipping npm
// scripts the project does not define. A failing step exits 2.
func (c CLI) runVerifySteps(ctx context.Context, root string, steps [][]string) error {
	pkgScripts := readPackageScripts(root)
	for _, step := range steps {
		if shouldSkipNodeScript(step, pkgScripts) {
			continue
		}
		var cmd *exec.Cmd
		if strings.ContainsAny(step[0], `/\:`) {
			resolved, err := resolveVerifyCommand(root, step[0], runtime.GOOS)
			if err != nil {
				return err
			}
			factory, err := sysenv.PrepareCommand(resolved, step[1:])
			if err != nil {
				return err
			}
			cmd = factory(ctx)
		} else {
			cmd = exec.Command(step[0], step[1:]...)
		}
		cmd.Dir = root
		// Keep stdout completely clean for agent hook JSON protocols.
		cmd.Stdout = c.Stderr
		cmd.Stderr = c.Stderr
		if err := cmd.Run(); err != nil {
			return &model.ExitError{
				Code: model.ExitDrift,
				Err:  fmt.Errorf("verification step %q failed: %w", strings.Join(step, " "), err),
			}
		}
	}
	return nil
}

func resolveVerifyCommand(root, raw, goos string) (string, error) {
	if err := fsx.ValidateWithinRoot(root, raw); err != nil {
		return "", err
	}
	normalized := strings.ReplaceAll(raw, "\\", "/")
	resolved := filepath.Join(root, filepath.FromSlash(normalized))
	if goos == "windows" && filepath.Ext(resolved) == "" {
		for _, ext := range []string{".bat", ".cmd", ".exe"} {
			candidateRel := raw + ext
			if err := fsx.ValidateWithinRoot(root, candidateRel); err != nil {
				return "", err
			}
			candidateAbs := filepath.Join(root, filepath.FromSlash(normalized+ext))
			info, err := os.Stat(candidateAbs)
			if err == nil && info.Mode().IsRegular() {
				return candidateAbs, nil
			}
		}
	}
	return resolved, nil
}

// checkUVNoSync refuses python-uv verification before any step starts when a
// `uv run --locked` step would inherit a non-empty UV_NO_SYNC, which makes uv
// skip syncing the isolated environment (spec 034 §3.8). The value is never
// printed.
func checkUVNoSync(cfg model.ReifuConfig, steps [][]string) error {
	if cfg.Project.Preset != "python-uv" || os.Getenv("UV_NO_SYNC") == "" {
		return nil
	}
	for _, step := range steps {
		if isLockedUVRun(step) {
			return &model.ExitError{
				Code: model.ExitDrift,
				Err:  errors.New("UV_NO_SYNC is set, so `uv run --locked` verification would skip syncing; unset UV_NO_SYNC (POSIX: `unset UV_NO_SYNC`, PowerShell: `Remove-Item Env:UV_NO_SYNC`) and run again"),
			}
		}
	}
	return nil
}

func isLockedUVRun(step []string) bool {
	if len(step) < 2 || strings.TrimSuffix(strings.ToLower(filepath.Base(step[0])), ".exe") != "uv" {
		return false
	}
	for i, arg := range step[1:] {
		if arg == "run" {
			for _, rest := range step[i+2:] {
				if rest == "--locked" {
					return true
				}
			}
			return false
		}
	}
	return false
}

const hookStdinTimeout = 100 * time.Millisecond

func (c CLI) isStopHookActive() bool {
	if c.Stdin == nil {
		return false
	}
	if f, ok := c.Stdin.(*os.File); ok {
		fi, err := f.Stat()
		if err != nil || (fi.Mode()&os.ModeCharDevice) != 0 {
			return false
		}
	}
	ch := make(chan []byte, 1)
	go func() {
		data, err := io.ReadAll(io.LimitReader(c.Stdin, 1<<20))
		if err == nil && len(data) > 0 {
			ch <- data
			return
		}
		ch <- nil
	}()
	var data []byte
	select {
	case data = <-ch:
	case <-time.After(hookStdinTimeout):
		return false
	}
	if len(data) == 0 {
		return false
	}
	var payload hookStdinPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return false
	}
	return payload.StopHookActive
}

func readPackageScripts(root string) map[string]string {
	raw, err := readRegular(root, "package.json")
	if err != nil || raw == nil {
		return nil
	}
	var pkg struct {
		Scripts map[string]string `json:"scripts"`
	}
	if err := json.Unmarshal(raw, &pkg); err != nil {
		return nil
	}
	return pkg.Scripts
}

func shouldSkipNodeScript(step []string, scripts map[string]string) bool {
	if scripts == nil || len(step) < 2 {
		return false
	}
	bin := strings.ToLower(strings.TrimSuffix(filepath.Base(step[0]), ".exe"))
	var scriptName string
	switch bin {
	case "npm", "pnpm", "bun":
		if step[1] == "run" && len(step) >= 3 {
			scriptName = step[2]
		} else if step[1] == "test" {
			scriptName = "test"
		}
	case "yarn":
		if step[1] == "run" && len(step) >= 3 {
			scriptName = step[2]
		} else {
			scriptName = step[1]
		}
	default:
		return false
	}
	if scriptName == "" {
		return false
	}
	body, ok := scripts[scriptName]
	if !ok {
		return true
	}
	if scriptName == "test" && strings.Contains(body, "no test specified") {
		return true
	}
	return false
}
