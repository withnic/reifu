package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/withnic/reifu/internal/fsx"
	"github.com/withnic/reifu/internal/jsonc"
	"github.com/withnic/reifu/internal/model"
	"github.com/withnic/reifu/internal/scan"
	"github.com/withnic/reifu/internal/syncer"
	"github.com/withnic/reifu/internal/sysenv"
)

type hookStdinPayload struct {
	StopHookActive bool `json:"stop_hook_active"`
}

func (c CLI) hook(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: reifu hook <verify> [dir]")
	}
	switch args[0] {
	case "verify":
		return c.hookVerify(args[1:])
	case "--help", "-h", "help":
		_, err := fmt.Fprintln(c.Stdout, "Usage: reifu hook <verify> [dir]")
		return err
	default:
		return fmt.Errorf("unknown hook command %q", args[0])
	}
}

// hookVerify executes workflow.verify_steps defined in .reifu.jsonc in a
// cross-platform way without shell syntax differences or stdout pollution.
// It exits 0 when stop_hook_active is true, BLOCKED_REPORT.md exists, or any
// require_files entry is not yet present; it exits 2 when a verification step fails.
func (c CLI) hookVerify(args []string) error {
	f := c.flags("hook verify", "[dir]")
	root, err := c.projectRoot(f, "hook verify", args)
	if err != nil {
		return err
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
	ctx := context.Background()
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
	if err := checkUVNoSync(cfg); err != nil {
		return err
	}
	pkgScripts := readPackageScripts(root)
	for _, step := range cfg.Workflow.VerifySteps {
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
func checkUVNoSync(cfg model.ReifuConfig) error {
	if cfg.Project.Preset != "python-uv" || os.Getenv("UV_NO_SYNC") == "" {
		return nil
	}
	for _, step := range cfg.Workflow.VerifySteps {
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
