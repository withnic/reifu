package app

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/withnic/reifu/internal/fsx"
	"github.com/withnic/reifu/internal/model"
	"github.com/withnic/reifu/internal/syncer"
	"github.com/withnic/reifu/internal/template"
)

var subagentModelPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$`)

type subagentInitReport struct {
	Root    string   `json:"root"`
	Preset  string   `json:"preset"`
	Model   string   `json:"model"`
	Effort  string   `json:"effort"`
	DryRun  bool     `json:"dry_run"`
	Changed bool     `json:"changed"`
	Files   []string `json:"files"`
	Skipped []string `json:"skipped,omitempty"`
}

func (c CLI) subagent(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: reifu subagent <init>")
	}
	switch args[0] {
	case "init":
		return c.subagentInit(args[1:])
	case "--help", "-h", "help":
		_, err := fmt.Fprintln(c.Stdout, "Usage: reifu subagent init [dir] [--model <name>] [--effort <low|medium|high>] [--force] [--dry-run] [--json]")
		return err
	default:
		return fmt.Errorf("unknown subagent command %q", args[0])
	}
}

func (c CLI) subagentInit(args []string) error {
	const usage = "[dir]"
	f := c.flags("subagent init", usage)
	modelName := f.String("model", template.DefaultSubagentModel, "model tier or name for the subagent (default: pro)")
	effort := f.String("effort", template.DefaultSubagentEffort, "reasoning effort (low, medium, high)")
	force := f.Bool("force", false, "replace existing subagent definition and delegation rules")
	dryRun := f.Bool("dry-run", false, "preview changes without writing")
	asJSON := f.Bool("json", false, "emit a JSON report")
	operands, err := c.parseFlags(f, "subagent init", usage, args)
	if err != nil {
		return err
	}
	if len(operands) > 1 {
		return errors.New("expected at most one project directory")
	}
	if !subagentModelPattern.MatchString(*modelName) {
		return fmt.Errorf("invalid subagent model %q", *modelName)
	}
	switch *effort {
	case "low", "medium", "high":
	default:
		return fmt.Errorf("invalid subagent effort %q (expected low, medium, or high)", *effort)
	}
	dir := ""
	if len(operands) == 1 {
		dir = operands[0]
	}
	root, err := c.resolveDir(dir)
	if err != nil {
		return err
	}
	if err := c.rejectHomeDir(root); err != nil {
		return err
	}
	var cfg model.ReifuConfig
	rawMaster, err := readRegular(root, syncer.MasterPath)
	if err != nil {
		return err
	}
	if rawMaster == nil {
		return fmt.Errorf("read %s: %w", syncer.MasterPath, os.ErrNotExist)
	}
	cfg, err = parseProjectConfig(rawMaster)
	if err != nil {
		return err
	}

	subagentBytes, err := template.RenderSubagent(cfg, *modelName, *effort)
	if err != nil {
		return err
	}
	rulesBytes, err := template.RenderSubagentRules(cfg)
	if err != nil {
		return err
	}

	report := subagentInitReport{
		Root:   root,
		Preset: cfg.Project.Preset,
		Model:  *modelName,
		Effort: *effort,
		DryRun: *dryRun,
		Files:  []string{},
	}

	run := func() error {
		reserved := append(slices.Clone(protectedLinkPaths), template.SubagentPath)
		if err := fsx.ValidateLinkPaths(root, reserved, cfg.Links.Targets); err != nil {
			return err
		}
		writes := make(map[string][]byte)
		replace := make(map[string]bool)

		currentSubagent, err := readRegular(root, template.SubagentPath)
		if err != nil {
			return err
		}
		switch {
		case currentSubagent == nil:
			writes[template.SubagentPath] = subagentBytes
		case bytes.Equal(currentSubagent, subagentBytes):
		case *force:
			writes[template.SubagentPath] = subagentBytes
			replace[template.SubagentPath] = true
		default:
			return fmt.Errorf("initialize %s: file exists (use --force)", template.SubagentPath)
		}

		// The rules go to CORE.md; older projects keep them in AGENTS.md.
		rulesTarget := template.CorePath
		currentAgents, err := readRegular(root, rulesTarget)
		if err != nil {
			return err
		}
		if currentAgents == nil {
			rulesTarget = linkSource
			if currentAgents, err = readRegular(root, rulesTarget); err != nil {
				return err
			}
		}
		if currentAgents == nil {
			report.Skipped = append(report.Skipped, linkSource)
		} else {
			start, end := subagentRulesSection(currentAgents)
			switch {
			case start < 0:
				proposed := appendMarkdownSection(currentAgents, rulesBytes)
				if !bytes.Equal(currentAgents, proposed) {
					writes[rulesTarget] = proposed
					replace[rulesTarget] = true
				}
			case *force:
				replacement := rulesBytes
				if end < len(currentAgents) && !bytes.HasSuffix(replacement, []byte("\n\n")) {
					replacement = append(slices.Clone(replacement), '\n')
				}
				proposed := slices.Concat(currentAgents[:start], replacement, currentAgents[end:])
				if !bytes.Equal(currentAgents, proposed) {
					writes[rulesTarget] = proposed
					replace[rulesTarget] = true
				}
			default:
				report.Skipped = append(report.Skipped, rulesTarget)
			}
		}

		links, err := presetLinks(root, cfg, writes)
		if err != nil {
			return err
		}
		files := slices.Sorted(maps.Keys(writes))
		report.Changed = len(files) > 0
		if *dryRun {
			report.Files = append(report.Files, files...)
			for _, link := range links {
				report.Files = append(report.Files, link.Target)
			}
			slices.Sort(report.Files)
			return nil
		}
		for _, file := range files {
			if dir := path.Dir(file); dir != "." {
				if err := fsx.EnsureDirWithinRoot(root, dir); err != nil {
					return err
				}
			}
			write := fsx.WriteNewFileAtomic
			if replace[file] {
				write = fsx.WriteFileAtomic
			}
			if file == linkSource || file == template.CorePath {
				write = fsx.WriteFileAtomicPreservingBytes
			}
			if err := write(root, file, writes[file]); err != nil {
				return err
			}
			report.Files = append(report.Files, file)
			if file == linkSource {
				for _, link := range links {
					if _, err := fsx.EnsureLink(root, linkSource, link.Target, link.Mode, true); err != nil {
						return err
					}
					report.Files = append(report.Files, link.Target)
				}
			}
		}
		slices.Sort(report.Files)
		return nil
	}

	if *dryRun {
		if err := run(); err != nil {
			return err
		}
	} else {
		if err := fsx.WithFileLock(root, run); err != nil {
			return err
		}
	}

	if *asJSON {
		return writeJSON(c.Stdout, report)
	}
	if !report.Changed {
		_, err = fmt.Fprintln(c.Stdout, "すでに設定済みです")
		return err
	}
	if *dryRun {
		_, err = fmt.Fprintf(c.Stdout, "Would write %s\n", strings.Join(report.Files, ", "))
		return err
	}
	_, err = fmt.Fprintf(c.Stdout, "Antigravity サブエージェントを設定しました: %s\n", strings.Join(report.Files, ", "))
	return err
}

func subagentRulesSection(data []byte) (start, end int) {
	start = -1
	offset := 0
	target := []byte(template.SubagentRulesHeading)
	for _, line := range bytes.SplitAfter(data, []byte("\n")) {
		heading := bytes.TrimRight(line, "\r\n")
		if start >= 0 && bytes.HasPrefix(heading, []byte("## ")) {
			return start, offset
		}
		if bytes.Equal(heading, target) {
			start = offset
		}
		offset += len(line)
	}
	return start, len(data)
}

func appendMarkdownSection(base, section []byte) []byte {
	trimmed := bytes.TrimRight(base, "\r\n")
	if len(trimmed) == 0 {
		return slices.Clone(section)
	}
	return slices.Concat(trimmed, []byte("\n\n"), section)
}
