package app

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/withnic/reifu/internal/agenttrust"
)

type trustReport struct {
	Agents []agenttrust.Result `json:"agents"`
}

func (c CLI) trust(args []string) error {
	f := c.flags("trust", "[dir]")
	agents := f.String("agent", "", "comma-separated agents to register (claude, codex, gemini, agy; default: the project's agents)")
	asJSON := f.Bool("json", false, "emit the trust results as JSON")
	dryRun := f.Bool("dry-run", false, "show the proposed changes without writing")
	root, err := c.projectRoot(f, "trust", args)
	if err != nil {
		return err
	}
	store := agenttrust.DefaultStore(c.HomeDir)
	var names []string
	if *agents != "" {
		for _, name := range strings.Split(*agents, ",") {
			name = strings.TrimSpace(name)
			if !slices.Contains(agenttrust.Agents, name) {
				return fmt.Errorf("unknown agent %q (use %s)", name, strings.Join(agenttrust.Agents, ", "))
			}
			if !slices.Contains(names, name) {
				names = append(names, name)
			}
		}
	} else {
		cfg, err := projectConfig(root, false)
		if err != nil {
			return err
		}
		names = store.Targets(agentNames(cfg.Agents.Targets))
	}

	report, failed := registerTrust(store, root, names, *dryRun)
	err = errors.Join(failed...)
	if *asJSON {
		return errors.Join(err, writeJSON(c.Stdout, report))
	}
	for _, result := range report.Agents {
		var line string
		switch {
		case result.Error != "":
			continue
		case result.Changed:
			line = fmt.Sprintf("%s: 設定（%s）に、このプロジェクトを信頼することを書きました\n", result.Agent, result.ConfigPath)
		case result.Trust == agenttrust.Trusted:
			line = fmt.Sprintf("%s: 信頼済みです\n", result.Agent)
		case result.Trust == agenttrust.NotRequired:
			line = fmt.Sprintf("%s: 信頼の確認は要りません\n", result.Agent)
		default:
			line = fmt.Sprintf("%s: 設定（%s）に以下を追加します\n%s", result.Agent, result.ConfigPath, result.Addition)
		}
		if _, werr := fmt.Fprint(c.Stdout, line); werr != nil {
			return errors.Join(err, werr)
		}
	}
	if len(names) == 0 && err == nil {
		_, err = fmt.Fprintln(c.Stdout, "信頼を確かめるエージェントがありません")
	}
	return err
}

func registerTrust(store agenttrust.Store, root string, names []string, dryRun bool) (trustReport, []error) {
	report := trustReport{Agents: []agenttrust.Result{}}
	var failed []error
	for _, name := range names {
		result, err := store.Trust(name, root, dryRun)
		if err != nil {
			result.Error = err.Error()
			failed = append(failed, fmt.Errorf("%s: %w", name, err))
		}
		report.Agents = append(report.Agents, result)
	}
	return report, failed
}

func agentNames[T ~string](agents []T) []string {
	names := make([]string, len(agents))
	for i, agent := range agents {
		names[i] = string(agent)
	}
	return names
}
