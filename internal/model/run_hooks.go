package model

import (
	"fmt"
	"time"
)

// HookFailMode controls whether a failing lifecycle hook stops the run or only
// emits a warning.
type HookFailMode string

const (
	HookFailStop HookFailMode = "stop"
	HookFailWarn HookFailMode = "warn"
)

// DefaultRunHookTimeout is the default timeout for each lifecycle hook command.
const DefaultRunHookTimeout = 5 * time.Minute

func (m HookFailMode) Validate() error {
	switch m {
	case "", HookFailStop, HookFailWarn:
		return nil
	default:
		return invalid("runner.hooks.on_failure", fmt.Errorf("invalid mode %q (want stop or warn)", m))
	}
}

// RunnerHooksConfig configures lifecycle hooks for `reifu run`.
// When Hooks or AfterRun is nil, `after_run` defaults to running
// `reifu lessons extract`. Set `after_run` to [] to disable it.
type RunnerHooksConfig struct {
	BeforeRun   CommandList  `json:"before_run,omitempty"`
	AfterRun    *CommandList `json:"after_run,omitempty"`
	BeforePhase CommandList  `json:"before_phase,omitempty"`
	AfterPhase  CommandList  `json:"after_phase,omitempty"`
	OnFailure   HookFailMode `json:"on_failure,omitempty"`
	Timeout     string       `json:"timeout,omitempty"`
}

func (c *RunnerHooksConfig) Validate() error {
	if c == nil {
		return nil
	}
	if err := c.BeforeRun.Validate("runner.hooks.before_run"); err != nil {
		return err
	}
	if c.AfterRun != nil {
		if err := c.AfterRun.Validate("runner.hooks.after_run"); err != nil {
			return err
		}
	}
	if err := c.BeforePhase.Validate("runner.hooks.before_phase"); err != nil {
		return err
	}
	if err := c.AfterPhase.Validate("runner.hooks.after_phase"); err != nil {
		return err
	}
	if err := c.OnFailure.Validate(); err != nil {
		return err
	}
	if c.Timeout != "" {
		d, err := time.ParseDuration(c.Timeout)
		if err != nil {
			return invalid("runner.hooks.timeout", fmt.Errorf("invalid duration %q: %w", c.Timeout, err))
		}
		if d < 0 {
			return invalid("runner.hooks.timeout", fmt.Errorf("must be nonnegative"))
		}
	}
	return nil
}

// EffectiveOnFailure returns runner.hooks.on_failure or its default (stop).
func (c *RunnerHooksConfig) EffectiveOnFailure() HookFailMode {
	if c != nil && c.OnFailure != "" {
		return c.OnFailure
	}
	return HookFailStop
}

// EffectiveTimeout returns the configured hook timeout or DefaultRunHookTimeout.
// An explicit "0" / "0s" returns 0 (unlimited).
func (c *RunnerHooksConfig) EffectiveTimeout() time.Duration {
	if c == nil || c.Timeout == "" {
		return DefaultRunHookTimeout
	}
	d, err := time.ParseDuration(c.Timeout)
	if err != nil {
		return DefaultRunHookTimeout
	}
	return d
}

// UsesDefaultAfterRun reports whether `after_run` runs the default
// `reifu lessons extract`.
func (c *RunnerHooksConfig) UsesDefaultAfterRun() bool {
	return c == nil || c.AfterRun == nil
}

// RunPlanHooks summarizes lifecycle hooks in `reifu run --dry-run`.
type RunPlanHooks struct {
	BeforeRun      [][]string   `json:"before_run,omitempty"`
	BeforePhase    [][]string   `json:"before_phase,omitempty"`
	AfterPhase     [][]string   `json:"after_phase,omitempty"`
	AfterRun       [][]string   `json:"after_run,omitempty"`
	DefaultLessons bool         `json:"default_lessons,omitempty"`
	OnFailure      HookFailMode `json:"on_failure,omitempty"`
}
