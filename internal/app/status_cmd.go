package app

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/withnic/reifu/internal/agenttrust"
	"github.com/withnic/reifu/internal/codextrust"
	"github.com/withnic/reifu/internal/model"
	"github.com/withnic/reifu/internal/runner"
	"github.com/withnic/reifu/internal/syncer"
	"github.com/withnic/reifu/internal/sysenv"
)

var phase0PresetMarker = regexp.MustCompile(`<!-- reifu:preset=([^\r\n]*?) -->`)
var recommendedPresetName = regexp.MustCompile(`^[a-z0-9-]+$`)

func (c CLI) status(args []string) error {
	f := c.flags("status", "[dir]")
	quiet := f.Bool("quiet", false, "signal issues with exit code 2")
	asJSON := f.Bool("json", false, "emit a JSON status report")
	root, err := c.projectRoot(f, "status", args)
	if err != nil {
		return err
	}
	defer c.updateNotice(*asJSON || *quiet)
	env, err := sysenv.Detect(root)
	if err != nil {
		return err
	}
	cfg, err := projectConfig(root, !*asJSON || *quiet)
	if err != nil {
		return err
	}
	// The JSON API can inspect runner information before reifu is initialized.
	linked := []model.LinkReport{}
	state := syncer.Result{StateMissing: true, Targets: map[model.AgentName]model.TargetReport{}}
	if cfg.Version != 0 {
		linked, err = inspectLinks(root, cfg.Links)
		if err != nil {
			return err
		}
		state, err = syncer.Inspect(root)
		if err != nil {
			return err
		}
	}
	report := model.StatusReport{
		Root: root, Env: string(env), Links: linked, Skills: state.Skills, Targets: state.Targets,
		StateMissing: state.StateMissing, HasIssues: state.StateMissing || state.HasSkillIssues || state.HasInstructionIssues,
		Instructions: state.Instructions,
	}
	if cfg.Version != 0 {
		report.Sandbox = &model.SandboxStatus{Mode: cfg.Sandbox.Mode, NetworkAccess: cfg.Sandbox.NetworkAccess}
		if found, err := syncer.AgentInstructions(root); err != nil {
			return err
		} else if len(found) != 0 {
			report.AgentInstructions = found
		}
		if slices.Contains(cfg.Agents.Targets, model.AgentCodex) {
			report.Codex = &model.CodexStatus{Trust: codextrust.DefaultStore(c.HomeDir).Check(root)}
		}
		trust := agenttrust.DefaultStore(c.HomeDir)
		for _, agent := range trust.Targets(agentNames(cfg.Agents.Targets)) {
			if report.Trust == nil {
				report.Trust = map[string]string{}
			}
			report.Trust[agent] = trust.Check(agent, root)
		}
		gateStatus, err := c.gateReport(root, cfg)
		if err != nil {
			fmt.Fprintf(c.Stderr, "warning: read gate approvals: %v\n", err)
		}
		report.Gate = &gateStatus
		report.HasIssues = report.HasIssues || !gateStatus.IsApproved
	}
	report.AgentLimits = c.activeLimits()
	for _, link := range report.Links {
		report.HasIssues = report.HasIssues || !linkOK(cfg.Links.Mode, link)
	}
	for _, target := range report.Targets {
		report.HasIssues = report.HasIssues || (target.Status != model.StatusSkipped && target.Status != model.StatusInSync)
	}
	if overview, readErr := readRegular(root, "docs/design/01_project_overview.md"); readErr == nil {
		if match := phase0PresetMarker.FindSubmatch(overview); match != nil && recommendedPresetName.Match(match[1]) {
			report.RecommendedPreset = string(match[1])
		}
	}
	if *asJSON {
		runnerStatus := runner.InspectStatus(context.Background(), root, cfg)
		report.Runner = &runnerStatus
		if err := writeJSON(c.Stdout, report); err != nil {
			return err
		}
	} else if !*quiet {
		if err := c.printStatus(report); err != nil {
			return err
		}
		if name := report.RecommendedPreset; name != "" && name != cfg.Project.Preset {
			if _, err := fmt.Fprintf(c.Stdout, "Phase 0 で勧めたプリセット: %s（`reifu preset apply %s` で切り替え）\n", name, name); err != nil {
				return err
			}
		}
	}
	if *quiet && report.HasIssues {
		return &model.ExitError{Code: model.ExitDrift}
	}
	return nil
}

func (c CLI) printStatus(report model.StatusReport) error {
	if _, err := fmt.Fprintf(c.Stdout, "%s (%s)\n", report.Root, report.Env); err != nil {
		return err
	}
	if report.Codex != nil {
		if _, err := fmt.Fprintf(c.Stdout, "Codex trust: %s\n", report.Codex.Trust); err != nil {
			return err
		}
	}
	if len(report.Trust) != 0 {
		var parts []string
		for _, agent := range agenttrust.Agents {
			if trust, ok := report.Trust[agent]; ok {
				parts = append(parts, agent+"="+trust)
			}
		}
		if _, err := fmt.Fprintf(c.Stdout, "Agent trust: %s\n", strings.Join(parts, ", ")); err != nil {
			return err
		}
	}
	if report.StateMissing {
		if _, err := fmt.Fprintln(c.Stdout, "STATE_MISSING: run reifu sync to create the baseline."); err != nil {
			return err
		}
	}
	for _, link := range report.Links {
		if err := c.printLink(link); err != nil {
			return err
		}
	}
	for _, skill := range report.Skills {
		if err := c.printLink(skill); err != nil {
			return err
		}
	}
	agents := make([]model.AgentName, 0, len(report.Targets))
	for agent := range report.Targets {
		agents = append(agents, agent)
	}
	slices.Sort(agents)
	for _, agent := range agents {
		target := report.Targets[agent]
		overrides := ""
		if target.Overrides {
			overrides = "  (agents.overrides)"
		}
		if _, err := fmt.Fprintf(c.Stdout, "%s  %s  %s%s\n", agent, target.Status, target.Path, overrides); err != nil {
			return err
		}
	}
	if err := c.printLimits(report.AgentLimits); err != nil {
		return err
	}
	if report.Gate != nil && !report.Gate.Gate.Empty() {
		if err := printGate(c.Stdout, *report.Gate); err != nil {
			return err
		}
	}
	for _, instruction := range report.Instructions {
		if _, err := fmt.Fprintf(c.Stdout, "%s  %s  %s (from %s)\n", instruction.Agent, instruction.Status, instruction.Path, instruction.Source); err != nil {
			return err
		}
	}
	return nil
}
