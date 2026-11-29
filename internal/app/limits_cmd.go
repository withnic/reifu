package app

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/withnic/reifu/internal/limits"
	"github.com/withnic/reifu/internal/model"
	"github.com/withnic/reifu/internal/runner"
)

var limitAgents = []string{"claude", "codex", "gemini", "agy"}

type limitsReport struct {
	Agents map[string]model.AgentLimit `json:"agents"`
}

type limitsClearReport struct {
	Agent   string `json:"agent"`
	Cleared bool   `json:"cleared"`
}

// limitsDir is where agent-limits.json lives: CacheDir in tests, otherwise
// the reifu folder of the user cache directory.
func (c CLI) limitsDir() (string, error) {
	if c.CacheDir != "" {
		return c.CacheDir, nil
	}
	return limits.DefaultDir()
}

// activeLimits reads the current limits, warning instead of failing when the
// record cannot be read.
func (c CLI) activeLimits() map[string]model.AgentLimit {
	dir, err := c.limitsDir()
	if err != nil {
		fmt.Fprintf(c.Stderr, "warning: locate agent limits: %v\n", err)
		return nil
	}
	active, err := limits.Store{Dir: dir}.Active(time.Now())
	if err != nil {
		fmt.Fprintf(c.Stderr, "warning: %v\n", err)
	}
	return active
}

func (c CLI) limits(args []string) error {
	const usage = "Usage: reifu limits [--json]\n       reifu limits clear <agent> [--json]"
	if len(args) > 0 && (args[0] == "-h" || args[0] == "--help") {
		_, err := fmt.Fprintln(c.Stdout, usage)
		return err
	}
	if len(args) > 0 && args[0] == "clear" {
		return c.limitsClear(args[1:], usage)
	}
	f := c.flags("limits", "")
	asJSON := f.Bool("json", false, "emit the agents at their usage limit as JSON")
	operands, err := c.parseFlags(f, "limits", "", args)
	if err != nil {
		return err
	}
	if len(operands) != 0 {
		return errors.New(usage)
	}
	active := c.activeLimits()
	if *asJSON {
		if active == nil {
			active = map[string]model.AgentLimit{}
		}
		return writeJSON(c.Stdout, limitsReport{Agents: active})
	}
	if len(active) == 0 {
		_, err := fmt.Fprintln(c.Stdout, "no agent is at its usage limit")
		return err
	}
	return c.printLimits(active)
}

func (c CLI) printLimits(active map[string]model.AgentLimit) error {
	agents := make([]string, 0, len(active))
	for agent := range active {
		agents = append(agents, agent)
	}
	slices.Sort(agents)
	for _, agent := range agents {
		if _, err := fmt.Fprintln(c.Stdout, describeLimit(agent, active[agent], time.Now())); err != nil {
			return err
		}
	}
	return nil
}

func describeLimit(agent string, limit model.AgentLimit, now time.Time) string {
	if limit.Until == nil {
		return fmt.Sprintf("%s: usage limit (reset time unknown)", agent)
	}
	left := limit.Until.Sub(now).Round(time.Minute)
	return fmt.Sprintf("%s: usage limit until %s, %s left", agent, runner.FormatLimitTime(*limit.Until), formatLeft(left))
}

func formatLeft(d time.Duration) string {
	if d < time.Minute {
		return "<1m"
	}
	hours, minutes := int(d.Hours()), int(d.Minutes())%60
	if hours == 0 {
		return fmt.Sprintf("%dm", minutes)
	}
	return fmt.Sprintf("%dh%dm", hours, minutes)
}

func (c CLI) limitsClear(args []string, usage string) error {
	f := c.flags("limits clear", "<agent>")
	asJSON := f.Bool("json", false, "emit the result as JSON")
	operands, err := c.parseFlags(f, "limits clear", "<agent>", args)
	if err != nil {
		return err
	}
	if len(operands) != 1 {
		return errors.New(usage)
	}
	agent := operands[0]
	if !slices.Contains(limitAgents, agent) {
		return fmt.Errorf("unknown agent %q (want one of %v)", agent, limitAgents)
	}
	dir, err := c.limitsDir()
	if err != nil {
		return err
	}
	cleared, err := limits.Store{Dir: dir}.Clear(agent)
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(c.Stdout, limitsClearReport{Agent: agent, Cleared: cleared})
	}
	if cleared {
		_, err = fmt.Fprintf(c.Stdout, "cleared the usage limit of %s\n", agent)
	} else {
		_, err = fmt.Fprintf(c.Stdout, "%s is not at its usage limit\n", agent)
	}
	return err
}
