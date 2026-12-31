package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path"
	"slices"
	"strings"

	"github.com/withnic/reifu/internal/fsx"
	"github.com/withnic/reifu/internal/jsonc"
	"github.com/withnic/reifu/internal/model"
	"github.com/withnic/reifu/internal/syncer"
	"github.com/withnic/reifu/internal/sysenv"
	"github.com/withnic/reifu/internal/template"
)

const presetBackup = ".reifu.jsonc.bak"

var presetPrompts = []string{"prompts/add_feature.md", "prompts/spec_review.md", "prompts/README.md"}

type presetApplyReport struct {
	Preset     string   `json:"preset"`
	Previous   string   `json:"previous"`
	Changed    bool     `json:"changed"`
	Files      []string `json:"files"`
	Skipped    []string `json:"skipped"`
	Synced     bool     `json:"synced"`
	BackupPath string   `json:"backup_path"`
	Keys       []string `json:"keys,omitempty"`
}

func (c CLI) presetApply(args []string) error {
	const usage = "<name> [dir]"
	f := c.flags("preset apply", usage)
	dryRun := f.Bool("dry-run", false, "preview changed files and configuration keys")
	asJSON := f.Bool("json", false, "emit a JSON preset application report")
	operands, err := c.parseFlags(f, "preset apply", usage, args)
	if err != nil {
		return err
	}
	if len(operands) < 1 || len(operands) > 2 {
		return errors.New("usage: reifu preset apply <name> [dir] [--dry-run] [--json]")
	}
	dir := ""
	if len(operands) == 2 {
		dir = operands[1]
	}
	root, err := c.resolveDir(dir)
	if err != nil {
		return err
	}
	if err := c.rejectHomeDir(root); err != nil {
		return err
	}
	name := operands[0]
	_, preset, err := c.Presets.Load(name)
	if err != nil {
		return err
	}
	report := presetApplyReport{Preset: name, Files: []string{}, Skipped: []string{}}
	read := func() ([]byte, model.ReifuConfig, error) {
		raw, err := readRegular(root, syncer.MasterPath)
		if err != nil {
			return nil, model.ReifuConfig{}, err
		}
		if raw == nil {
			return nil, model.ReifuConfig{}, fmt.Errorf("read %s: %w", syncer.MasterPath, os.ErrNotExist)
		}
		cfg, err := parseProjectConfig(raw)
		return raw, cfg, err
	}
	_, current, err := read()
	if err != nil {
		return err
	}
	report.Previous = current.Project.Preset
	run := func() error {
		raw, current, err := read()
		if err != nil {
			return err
		}
		report.Previous = current.Project.Preset
		if report.Previous == name {
			return nil
		}
		master, keys, err := switchPresetConfig(raw, current, preset)
		if err != nil {
			return fmt.Errorf("update %s: %w", syncer.MasterPath, err)
		}
		updated, err := parseProjectConfig(master)
		if err != nil {
			return err
		}
		writes, skipped, err := c.planPresetFiles(root, current, updated)
		if err != nil {
			return err
		}
		report.Skipped = skipped
		if !*asJSON {
			for _, file := range skipped {
				reason := "内容が生成時と異なるか、ファイルがありません"
				if file == linkSource || file == template.CorePath {
					reason = "Development commands の見出しがありません"
				}
				fmt.Fprintf(c.Stderr, "注意: %s をスキップしました（%s）\n", file, reason)
			}
		}
		if _, err := readRegular(root, presetBackup); err != nil {
			return err
		}
		links, err := presetLinks(root, current, writes)
		if err != nil {
			return err
		}
		files := slices.Sorted(maps.Keys(writes))
		linkPaths := make([]string, 0, len(links))
		for _, link := range links {
			linkPaths = append(linkPaths, link.Target)
		}
		if *dryRun {
			report.Files = append(append([]string{syncer.MasterPath, presetBackup}, files...), linkPaths...)
			report.Keys = keys
			report.Changed = true
			report.BackupPath = presetBackup
			return nil
		}
		env, err := sysenv.Detect(root)
		if err != nil {
			return err
		}
		// Ignore the backup before publishing it, and publish the master last
		// so a failed scaffold write leaves the old preset available for retry.
		for _, file := range files {
			if dir := path.Dir(file); dir != "." {
				if err := fsx.EnsureDirWithinRoot(root, dir); err != nil {
					return err
				}
			}
			if err := fsx.WriteFileAtomicPreservingBytes(root, file, writes[file]); err != nil {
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
		if err := fsx.WriteFileAtomicPreservingBytes(root, presetBackup, raw); err != nil {
			return err
		}
		report.BackupPath = presetBackup
		report.Files = append(report.Files, presetBackup)
		if err := fsx.WriteFileAtomic(root, syncer.MasterPath, master); err != nil {
			return err
		}
		report.Changed = true
		report.Files = append(report.Files, syncer.MasterPath)
		options := syncer.Options{TargetOS: string(env)}
		if !*asJSON {
			options.Warnings = c.Stderr
		}
		result, err := syncer.SyncLocked(root, options)
		report.Synced = err == nil
		if err == nil && !*asJSON {
			for _, file := range result.ChangedPaths {
				if _, err := fmt.Fprintln(c.Stdout, "Updated", file); err != nil {
					return err
				}
			}
		}
		return err
	}
	if report.Previous != name {
		if *dryRun {
			err = run()
		} else {
			err = fsx.WithFileLock(root, run)
			if report.Changed {
				c.approvePresetGate(root, preset.Gate())
			}
		}
	}
	slices.Sort(report.Files)
	if *asJSON && report.Previous != "" {
		return errors.Join(err, writeJSON(c.Stdout, report))
	}
	if err != nil {
		return err
	}
	if !report.Changed {
		_, err = fmt.Fprintf(c.Stdout, "すでに %s です\n", name)
	} else if *dryRun {
		// List the master config first: it is the change the user asked for.
		files := slices.Insert(slices.DeleteFunc(slices.Clone(report.Files), func(file string) bool {
			return file == syncer.MasterPath
		}), 0, syncer.MasterPath)
		_, err = fmt.Fprintf(c.Stdout, "Would write %s\nWould change %s\n", strings.Join(files, ", "), strings.Join(report.Keys, ", "))
	} else {
		_, err = fmt.Fprintf(c.Stdout, "プリセットを %s に切り替えました（バックアップ: %s）\n", name, report.BackupPath)
	}
	return err
}

func switchPresetConfig(raw []byte, current, preset model.ReifuConfig) ([]byte, []string, error) {
	var master map[string]any
	stripped, err := jsonc.Strip(raw)
	if err != nil {
		return nil, nil, err
	}
	decoder := json.NewDecoder(bytes.NewReader(stripped))
	decoder.UseNumber()
	if err := decoder.Decode(&master); err != nil {
		return nil, nil, err
	}
	keys := []string{}
	set := func(object map[string]any, key, qualified string, value any) error {
		before, err := json.Marshal(object[key])
		if err != nil {
			return err
		}
		after, err := json.Marshal(value)
		if err != nil {
			return err
		}
		// Encode both values with object keys in the same order.
		var canonical any
		decoder := json.NewDecoder(bytes.NewReader(after))
		decoder.UseNumber()
		if err := decoder.Decode(&canonical); err != nil {
			return err
		}
		after, err = json.Marshal(canonical)
		if err != nil {
			return err
		}
		if _, exists := object[key]; !exists || !bytes.Equal(before, after) {
			object[key] = value
			keys = append(keys, qualified)
		}
		return nil
	}
	project := master["project"].(map[string]any) // validated project.preset
	permissions, _ := master["permissions"].(map[string]any)
	if permissions == nil {
		permissions = make(map[string]any)
		master["permissions"] = permissions
	}
	deny := slices.Clone(current.Permissions.DenyCommands)
	for _, command := range preset.Permissions.DenyCommands {
		if !slices.Contains(deny, command) {
			deny = append(deny, command)
		}
	}
	// Keep the current agent overrides and add the preset's for agents that
	// have none yet.
	if len(preset.Agents.Overrides) != 0 {
		agents, _ := master["agents"].(map[string]any)
		if agents == nil {
			agents = make(map[string]any)
			master["agents"] = agents
		}
		overrides := make(map[string]any)
		if existing, ok := agents["overrides"].(map[string]any); ok {
			for agent, value := range existing {
				overrides[agent] = value
			}
		}
		for agent, override := range preset.Agents.Overrides {
			if _, ok := overrides[string(agent)]; !ok {
				overrides[string(agent)] = override
			}
		}
		if err := set(agents, "overrides", "agents.overrides", overrides); err != nil {
			return nil, nil, err
		}
	}
	if err := errors.Join(
		set(project, "preset", "project.preset", preset.Project.Preset),
		set(permissions, "allow_commands", "permissions.allow_commands", preset.Permissions.AllowCommands),
		set(permissions, "strict_allow_commands", "permissions.strict_allow_commands", preset.Permissions.StrictAllowCommands),
		set(permissions, "deny_commands", "permissions.deny_commands", deny),
		set(master, "hooks", "hooks", preset.Hooks),
		set(master, "workflow", "workflow", preset.Workflow),
	); err != nil {
		return nil, nil, err
	}
	var out bytes.Buffer
	encoder := jsonEncoder(&out)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(master); err != nil {
		return nil, nil, err
	}
	return out.Bytes(), keys, nil
}

func (c CLI) planPresetFiles(root string, current, updated model.ReifuConfig) (map[string][]byte, []string, error) {
	reserved := append(append(slices.Clone(protectedLinkPaths), presetPrompts...), template.SubagentPath, template.SandboxTemplatePath, template.SandboxLauncherPath)
	if err := fsx.ValidateLinkPaths(root, reserved, current.Links.Targets); err != nil {
		return nil, nil, err
	}
	next, err := template.Render(updated, true)
	if err != nil {
		return nil, nil, err
	}
	writes := make(map[string][]byte)
	skipped := []string{}
	// CORE.md holds the shared sections; older projects keep them in
	// AGENTS.md (spec 032 §2.6).
	contents := make(map[string][]byte)
	for _, file := range []string{template.CorePath, linkSource} {
		data, err := readRegular(root, file)
		if err != nil {
			return nil, nil, err
		}
		contents[file] = data
	}
	devTarget := ""
	for _, file := range []string{template.CorePath, linkSource} {
		if start, _ := developmentSection(contents[file]); start >= 0 {
			devTarget = file
			break
		}
	}
	newCore := next[template.CorePath]
	newStart, newEnd := developmentSection(newCore)
	switch {
	case devTarget == "" && contents[template.CorePath] != nil:
		skipped = append(skipped, template.CorePath)
	case devTarget == "":
		skipped = append(skipped, linkSource)
	case newStart < 0:
		// Never replace the section with nothing.
		skipped = append(skipped, devTarget)
	default:
		text := contents[devTarget]
		start, end := developmentSection(text)
		replacement := newCore[newStart:newEnd]
		if end < len(text) && !bytes.HasSuffix(replacement, []byte("\n\n")) {
			replacement = append(slices.Clone(replacement), '\n')
		}
		proposed := slices.Concat(text[:start], replacement, text[end:])
		if !bytes.Equal(text, proposed) {
			writes[devTarget] = proposed
		}
	}
	ignore, err := readRegular(root, ".gitignore")
	if err != nil {
		return nil, nil, err
	}
	if proposed := presetIgnore(ignore, updated); !bytes.Equal(ignore, proposed) {
		writes[".gitignore"] = proposed
	}
	// If the old preset is no longer installed, use the current config as
	// the only available record of its template inputs.
	if _, old, err := c.Presets.Load(current.Project.Preset); err == nil {
		current.Workflow = old.Workflow
	}
	previous, err := template.Render(current, true)
	if err != nil {
		return nil, nil, err
	}
	for file, data := range next {
		// Only preset-specific files: the common agy.md tells agents to read
		// CORE.md, which older projects do not have.
		if !strings.HasPrefix(file, syncer.InstructionsDir+"/") || file == template.AgyInstruction {
			continue
		}
		current, err := readRegular(root, file)
		if err != nil {
			return nil, nil, err
		}
		if current == nil {
			writes[file] = data
		} else if !bytes.Equal(current, data) {
			skipped = append(skipped, file)
		}
	}
	for _, file := range []string{template.SandboxTemplatePath, template.SandboxLauncherPath} {
		data, ok := next[file]
		if !ok {
			continue
		}
		existing, err := readRegular(root, file)
		if err != nil {
			return nil, nil, err
		}
		if existing == nil {
			writes[file] = data
		} else if !bytes.Equal(existing, data) {
			skipped = append(skipped, file)
		}
	}
	for _, file := range presetPrompts {
		data, err := readRegular(root, file)
		if err != nil {
			return nil, nil, err
		}
		switch {
		case bytes.Equal(data, next[file]):
		case bytes.Equal(data, previous[file]):
			writes[file] = next[file]
		default:
			skipped = append(skipped, file)
		}
	}
	// Opt-in Antigravity subagent: only update if already initialized in the project.
	if subagentData, err := readRegular(root, template.SubagentPath); err != nil {
		return nil, nil, err
	} else if subagentData != nil {
		prevSubagent, err := template.RenderSubagent(current, "", "")
		if err != nil {
			return nil, nil, err
		}
		nextSubagent, err := template.RenderSubagent(updated, "", "")
		if err != nil {
			return nil, nil, err
		}
		switch {
		case bytes.Equal(subagentData, nextSubagent):
		case bytes.Equal(subagentData, prevSubagent):
			writes[template.SubagentPath] = nextSubagent
		default:
			skipped = append(skipped, template.SubagentPath)
		}
	}
	rulesTarget := linkSource
	if contents[template.CorePath] != nil {
		rulesTarget = template.CorePath
	}
	base, ok := writes[rulesTarget]
	if !ok {
		base = contents[rulesTarget]
	}
	if sStart, sEnd := subagentRulesSection(base); sStart >= 0 {
		prevRules, err := template.RenderSubagentRules(current)
		if err != nil {
			return nil, nil, err
		}
		nextRules, err := template.RenderSubagentRules(updated)
		if err != nil {
			return nil, nil, err
		}
		existing := bytes.TrimRight(base[sStart:sEnd], "\r\n")
		if bytes.Equal(existing, bytes.TrimRight(prevRules, "\r\n")) {
			replacement := nextRules
			if sEnd < len(base) && !bytes.HasSuffix(replacement, []byte("\n\n")) {
				replacement = append(slices.Clone(replacement), '\n')
			}
			proposed := slices.Concat(base[:sStart], replacement, base[sEnd:])
			if !bytes.Equal(contents[rulesTarget], proposed) {
				writes[rulesTarget] = proposed
			}
		}
	}
	return writes, skipped, nil
}

func developmentSection(data []byte) (start, end int) {
	start = -1
	offset := 0
	for _, line := range bytes.SplitAfter(data, []byte("\n")) {
		heading := bytes.TrimRight(line, "\r\n")
		if start >= 0 && bytes.HasPrefix(heading, []byte("## ")) {
			return start, offset
		}
		if bytes.Equal(heading, []byte("## Development commands")) {
			start = offset
		}
		offset += len(line)
	}
	return start, len(data)
}

func presetIgnore(data []byte, cfg model.ReifuConfig) []byte {
	lines := strings.Split(strings.TrimPrefix(string(data), "\ufeff"), "\n")
	seen := make(map[string]bool, len(lines))
	header := fmt.Sprintf("# Preset-specific ignores (%s)", cfg.Project.Preset)
	insert := -1
	for i, line := range lines {
		line = strings.TrimSuffix(line, "\r")
		seen[line] = true
		if insert == -1 && line == header {
			insert = i
		}
	}
	appendLines := func(text string, lines []string) string {
		if text != "" && !strings.HasSuffix(text, "\n") {
			text += "\n"
		}
		return text + strings.Join(lines, "\n") + "\n"
	}
	text := string(data)
	if !seen[presetBackup] {
		text = appendLines(text, []string{presetBackup})
	}
	var additions []string
	for _, line := range cfg.Workflow.Gitignore {
		if line != "" && !seen[line] {
			seen[line] = true
			additions = append(additions, line)
		}
	}
	if len(additions) == 0 {
		return []byte(text)
	}
	if insert == -1 {
		return []byte(appendLines(text, append([]string{header}, additions...)))
	}
	end := 0
	for range insert + 1 {
		newline := strings.IndexByte(text[end:], '\n')
		if newline < 0 {
			return []byte(appendLines(text, additions))
		}
		end += newline + 1
	}
	return []byte(text[:end] + strings.Join(additions, "\n") + "\n" + text[end:])
}

func presetLinks(root string, cfg model.ReifuConfig, writes map[string][]byte) ([]model.LinkReport, error) {
	if _, ok := writes[linkSource]; !ok {
		return nil, nil
	}
	var links []model.LinkReport
	for _, target := range cfg.Links.Targets {
		link, err := fsx.CheckLink(root, linkSource, target)
		if err != nil {
			return nil, err
		}
		if link.Mode == model.LinkModeHard || (cfg.Links.Mode == model.LinkModeCopy && link.Status == model.LinkStatusCopy) {
			links = append(links, link)
		}
	}
	return links, nil
}
