package runner

import (
	"context"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/withnic/reifu/internal/model"
	"github.com/withnic/reifu/internal/sysenv"
)

const (
	hookBeforeRun   = "before_run"
	hookAfterRun    = "after_run"
	hookBeforePhase = "before_phase"
	hookAfterPhase  = "after_phase"
)

func (e *execution) planHooks() *model.RunPlanHooks {
	if e.NoHooks {
		return nil
	}
	cfg := e.Config.Runner.Hooks
	out := &model.RunPlanHooks{
		OnFailure:      cfg.EffectiveOnFailure(),
		DefaultLessons: cfg.UsesDefaultAfterRun(),
	}
	if cfg != nil {
		out.BeforeRun = cloneCommands(cfg.BeforeRun)
		out.BeforePhase = cloneCommands(cfg.BeforePhase)
		out.AfterPhase = cloneCommands(cfg.AfterPhase)
		if cfg.AfterRun != nil {
			out.AfterRun = cloneCommands(*cfg.AfterRun)
		}
	}
	if len(out.BeforeRun) == 0 && len(out.BeforePhase) == 0 && len(out.AfterPhase) == 0 &&
		len(out.AfterRun) == 0 && !out.DefaultLessons {
		return nil
	}
	return out
}

func cloneCommands(list model.CommandList) [][]string {
	if len(list) == 0 {
		return nil
	}
	out := make([][]string, len(list))
	for i, cmd := range list {
		out[i] = slices.Clone(cmd)
	}
	return out
}

func (e *execution) runHookCommands(ctx context.Context, hookName string, cmds model.CommandList, logRel string, phaseName string, phaseIndex int) error {
	if e.NoHooks || len(cmds) == 0 {
		return nil
	}
	cfg := e.Config.Runner.Hooks
	onFailure := cfg.EffectiveOnFailure()
	timeout := cfg.EffectiveTimeout()
	for idx, argv := range cmds {
		if err := e.runOneHookCommand(ctx, hookName, idx, argv, logRel, timeout, phaseName, phaseIndex); err != nil {
			if onFailure == model.HookFailWarn {
				fmt.Fprintf(e.Diagnostics, "warning: hook %s: %s (see %s)\n", hookName, sanitizeOneLine(err.Error()), logRel)
				return nil
			}
			return fmt.Errorf("hook %s failed (see %s): %w", hookName, logRel, err)
		}
	}
	return nil
}

func (e *execution) runOneHookCommand(ctx context.Context, hookName string, idx int, argv []string, logRel string, timeout time.Duration, phaseName string, phaseIndex int) error {
	path, err := resolveExecutable(e.Root, argv[0])
	if err != nil {
		return fmt.Errorf("command[%d] executable %q: %w", idx, argv[0], err)
	}
	makeCommand, err := sysenv.PrepareCommand(path, argv[1:])
	if err != nil {
		return fmt.Errorf("command[%d] %q: %w", idx, argv[0], err)
	}
	logFile, err := e.openRunLog(logRel)
	if err != nil {
		return err
	}
	hookCtx := ctx
	var cancel context.CancelFunc
	if timeout > 0 {
		hookCtx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	cmd := makeCommand(hookCtx)
	cmd.Dir = e.Root
	env := append(cmd.Environ(),
		"REIFU_RUN_ID="+e.run.RunID,
		"REIFU_ROOT="+e.Root,
		"REIFU_HOOK="+hookName,
		"REIFU_PHASE_TOTAL="+strconv.Itoa(len(e.run.Phases)),
	)
	if phaseName != "" {
		env = append(env,
			"REIFU_PHASE="+phaseName,
			"REIFU_PHASE_INDEX="+strconv.Itoa(phaseIndex),
		)
	}
	cmd.Env = env
	var out io.Writer = logFile
	if e.Progress != nil && e.Progress != io.Discard {
		out = io.MultiWriter(logFile, e.Progress)
	}
	cmd.Stdout, cmd.Stderr = out, out
	cmd.WaitDelay = 2 * time.Second
	sysenv.KillTreeOnCancel(cmd)
	runErr := cmd.Run()
	closeErr := logFile.Close()
	if runErr != nil {
		if hookCtx.Err() != nil {
			return fmt.Errorf("command[%d] %q: %w", idx, argv[0], hookCtx.Err())
		}
		return fmt.Errorf("command[%d] %q: %w", idx, argv[0], runErr)
	}
	return closeErr
}

// runAfterRunHook runs outside the run lock so both custom `reifu ...` commands
// and the default `ExtractLessons` can acquire `.reifu/run.lock` safely.
func (e *execution) runAfterRunHook(ctx context.Context) error {
	if e.NoHooks || len(e.run.Phases) == 0 {
		return nil
	}
	cfg := e.Config.Runner.Hooks
	logRel := e.run.RunDir + "/" + hookAfterRun + ".log"
	if !cfg.UsesDefaultAfterRun() {
		return e.runHookCommands(ctx, hookAfterRun, *cfg.AfterRun, logRel, "", 0)
	}
	if _, err := os.Stat(e.Root); err != nil {
		return nil
	}
	onFailure := cfg.EffectiveOnFailure()
	opts := LessonsExtractOptions{
		Root:         e.Root,
		Config:       e.Config,
		Kind:         "all",
		Agent:        e.run.Agent,
		Limit:        DefaultLessonsLimit,
		NoCommit:     e.run.NoCommit,
		AllowDirty:   e.AllowDirty,
		Timeout:      e.Timeout,
		TimeoutSet:   true,
		Progress:     e.Progress,
		Diagnostics:  e.Diagnostics,
		CodexTrust:   e.CodexTrust,
		AgentTrust:   e.AgentTrust,
		ScanIdentity: e.ScanIdentity,
		LimitsDir:    e.LimitsDir,
	}
	if _, err := ExtractLessons(ctx, opts); err != nil {
		if onFailure == model.HookFailWarn {
			fmt.Fprintf(e.Diagnostics, "warning: hook %s (lessons extract): %s\n", hookAfterRun, sanitizeOneLine(err.Error()))
			return nil
		}
		return fmt.Errorf("hook %s (lessons extract) failed: %w", hookAfterRun, err)
	}
	return nil
}

func (e *execution) hasPendingPhases() bool {
	return slices.ContainsFunc(e.run.Phases, func(p model.PhaseRunRecord) bool {
		return p.Status != model.PhaseCompleted
	})
}

func sanitizeOneLine(s string) string {
	return strings.NewReplacer("\r", " ", "\n", " ").Replace(s)
}
