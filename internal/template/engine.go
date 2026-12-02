package template

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"strings"
	"text/template"
	"time"

	"github.com/withnic/reifu/internal/model"
)

//go:embed all:embedded
var embedded embed.FS

type TemplateData struct {
	ProjectName, Preset string
	Year                int
	Config              model.ReifuConfig
	Commands            []model.CommandStep
	Gitignore           []string
	HasSourceSpec       bool
	SubagentModel       string
	SubagentEffort      string
}

type RenderOptions struct {
	Docs          bool
	HasSourceSpec bool
}

func Render(cfg model.ReifuConfig, docs bool) (map[string][]byte, error) {
	return RenderWithOptions(cfg, RenderOptions{Docs: docs})
}

func RenderWithOptions(cfg model.ReifuConfig, opts RenderOptions) (map[string][]byte, error) {
	if cfg.Permissions.AllowCommands == nil {
		cfg.Permissions.AllowCommands = []string{}
	}
	if cfg.Permissions.DenyCommands == nil {
		cfg.Permissions.DenyCommands = []string{}
	}
	if cfg.Permissions.DenyPaths == nil {
		cfg.Permissions.DenyPaths = []string{}
	}
	data := TemplateData{
		ProjectName:   cfg.Project.Name,
		Preset:        cfg.Project.Preset,
		Year:          time.Now().Year(),
		Config:        cfg,
		Commands:      cfg.Workflow.Commands,
		Gitignore:     cfg.Workflow.Gitignore,
		HasSourceSpec: opts.HasSourceSpec,
	}
	files := map[string]string{
		"AGENTS.md":      "common/AGENTS.md.tmpl",
		".gitattributes": "common/gitattributes.tmpl",
		".gitignore":     "common/gitignore.tmpl",
		".reifu.jsonc":   "common/reifu.jsonc.tmpl",
	}
	// Preset-specific additions for one agent (docs/agents/<agent>.md).
	if agentEntries, err := fs.ReadDir(embedded, "embedded/agents/"+cfg.Project.Preset); err == nil {
		for _, entry := range agentEntries {
			if !entry.IsDir() {
				files["docs/agents/"+strings.TrimSuffix(entry.Name(), ".tmpl")] = "agents/" + cfg.Project.Preset + "/" + entry.Name()
			}
		}
	}
	rawFiles := map[string]string{}
	if opts.Docs {
		files["docs/specs/README.md"] = "specs/README.md.tmpl"
		files["prompts/phases/.gitkeep"] = "prompts/phases/.gitkeep"
		docEntries, err := fs.ReadDir(embedded, "embedded/docs")
		if err != nil {
			return nil, err
		}
		for _, entry := range docEntries {
			if entry.IsDir() {
				continue
			}
			name := "docs/" + entry.Name()
			target := "docs/design/" + strings.TrimSuffix(entry.Name(), ".tmpl")
			files[target] = name
		}
		promptEntries, err := fs.ReadDir(embedded, "embedded/prompts")
		if err != nil {
			return nil, err
		}
		for _, entry := range promptEntries {
			if entry.IsDir() {
				continue
			}
			name := "prompts/" + entry.Name()
			target := "prompts/" + strings.TrimSuffix(entry.Name(), ".tmpl")
			files[target] = name
		}
		// Escalation stage prompts contain raw {{...}} placeholders for external
		// orchestrators and must be emitted verbatim without text/template parsing.
		stageEntries, err := fs.ReadDir(embedded, "embedded/docs_prompts")
		if err != nil {
			return nil, err
		}
		for _, entry := range stageEntries {
			if entry.IsDir() {
				continue
			}
			rawFiles["docs/prompts/"+entry.Name()] = "docs_prompts/" + entry.Name()
		}
	}
	result := make(map[string][]byte, len(files)+len(rawFiles))
	for target, source := range files {
		out, err := renderEmbedded(source, data)
		if err != nil {
			return nil, err
		}
		result[target] = out
	}
	for target, source := range rawFiles {
		raw, err := embedded.ReadFile("embedded/" + source)
		if err != nil {
			return nil, err
		}
		result[target] = bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n"))
	}
	return result, nil
}

// FeatureGuide renders one of the standard feature prompts for an older project.
func FeatureGuide(cfg model.ReifuConfig, review bool) ([]byte, error) {
	source := "prompts/add_feature.md.tmpl"
	if review {
		source = "prompts/spec_review.md.tmpl"
	}
	return renderEmbedded(source, TemplateData{ProjectName: cfg.Project.Name, Preset: cfg.Project.Preset, Config: cfg})
}

const (
	SubagentPath          = ".agents/agents/neon-specialist.md"
	DefaultSubagentModel  = "pro"
	DefaultSubagentEffort = "medium"
	SubagentRulesHeading  = "## サブエージェント自動委譲ルール（Orchestrator 運用）"
)

// RenderSubagent renders the opt-in Antigravity subagent definition for cfg's preset.
func RenderSubagent(cfg model.ReifuConfig, modelName, effort string) ([]byte, error) {
	if modelName == "" {
		modelName = DefaultSubagentModel
	}
	if effort == "" {
		effort = DefaultSubagentEffort
	}
	return renderEmbedded("common/neon-specialist.md.tmpl", TemplateData{
		ProjectName:    cfg.Project.Name,
		Preset:         cfg.Project.Preset,
		Config:         cfg,
		SubagentModel:  modelName,
		SubagentEffort: effort,
	})
}

// RenderSubagentRules renders the Orchestrator delegation rules section for AGENTS.md.
func RenderSubagentRules(cfg model.ReifuConfig) ([]byte, error) {
	return renderEmbedded("common/subagent_rules.md.tmpl", TemplateData{
		ProjectName: cfg.Project.Name,
		Preset:      cfg.Project.Preset,
		Config:      cfg,
	})
}

// StagePrompt returns the raw Markdown escalation template for Level 1..3.
func StagePrompt(level int) ([]byte, error) {
	var name string
	switch level {
	case 1:
		name = "stage1_local.md"
	case 2:
		name = "stage2_expand.md"
	case 3:
		name = "stage3_pivot.md"
	default:
		return nil, fmt.Errorf("unknown escalation stage level %d", level)
	}
	raw, err := embedded.ReadFile("embedded/docs_prompts/" + name)
	if err != nil {
		return nil, err
	}
	return bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n")), nil
}

func renderEmbedded(source string, data TemplateData) ([]byte, error) {
	raw, err := embedded.ReadFile("embedded/" + source)
	if err != nil {
		return nil, err
	}
	tmpl, err := template.New(source).Delims("[[", "]]").Option("missingkey=error").Funcs(template.FuncMap{
		"json": jsonText,
		"join": strings.Join,
	}).Parse(string(raw))
	if err != nil {
		return nil, fmt.Errorf("parse template %s: %w", source, err)
	}
	var out bytes.Buffer
	if err := tmpl.Execute(&out, data); err != nil {
		return nil, fmt.Errorf("render %s: %w", source, err)
	}
	return out.Bytes(), nil
}

func jsonText(value any) (string, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(value); err != nil {
		return "", err
	}
	return strings.TrimSuffix(buf.String(), "\n"), nil
}
