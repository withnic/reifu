package syncer

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"unicode/utf8"

	"github.com/withnic/reifu/internal/fsx"
	"github.com/withnic/reifu/internal/model"
)

// InstructionsDir holds the per-agent additions to AGENTS.md.
const InstructionsDir = "docs/agents"

// MaxInstructionBytes caps docs/agents/<agent>.md.
const MaxInstructionBytes = 64 << 10

// instructionOutputs are the files each agent reads by itself next to its
// project instructions. Codex and Gemini have none: the runner appends their
// instructions to the prompt instead (ADR-015).
var instructionOutputs = map[model.AgentName]string{
	model.AgentClaude: ".claude/rules/reifu-agent.md",
	model.AgentAgy:    ".agents/rules/reifu-agent.md",
}

// InstructionSource returns docs/agents/<agent>.md.
func InstructionSource(agent model.AgentName) string {
	return InstructionsDir + "/" + string(agent) + ".md"
}

// ReadInstructions reads docs/agents/<agent>.md. A missing file returns nil.
func ReadInstructions(root string, agent model.AgentName) ([]byte, error) {
	data, err := readOptional(root, InstructionSource(agent))
	if err != nil || data == nil {
		return nil, err
	}
	return checkInstructions(agent, data)
}

func checkInstructions(agent model.AgentName, data []byte) ([]byte, error) {
	source := InstructionSource(agent)
	if len(data) > MaxInstructionBytes {
		return nil, fmt.Errorf("%s is larger than %d bytes", source, MaxInstructionBytes)
	}
	if !utf8.Valid(data) {
		return nil, fmt.Errorf("%s is not valid UTF-8", source)
	}
	return normalizedText(data), nil
}

// AgentInstructions lists the existing docs/agents/<agent>.md sources.
func AgentInstructions(root string) (map[model.AgentName]string, error) {
	found := make(map[model.AgentName]string)
	for _, agent := range model.OverrideAgents {
		data, err := ReadInstructions(root, agent)
		if err != nil {
			return nil, err
		}
		if data != nil {
			found[agent] = InstructionSource(agent)
		}
	}
	return found, nil
}

func renderInstructions(agent model.AgentName, source []byte, notice string) []byte {
	if notice == "" {
		notice = fmt.Sprintf("generated from %s. Edit the source and run reifu sync.", InstructionSource(agent))
	}
	header := "<!-- reifu: " + notice + " -->\n\n"
	if agent == model.AgentAgy {
		// Antigravity reads workspace rules only with an activation trigger.
		header = "---\ntrigger: always_on\n---\n" + header
	}
	return append([]byte(header), source...)
}

type instructionAction struct {
	path   string
	data   []byte // nil removes the file
	remove bool
}

type instructionPlan struct {
	reports []model.InstructionReport
	actions []instructionAction
	managed map[string]string
	drifted []string
}

// planInstructions decides which generated instruction files to write or
// remove. A generated file that was edited, or a file reifu did not write, is
// reported as drifted and kept unless force is set.
// sources, when it has an agent, replaces that agent's file on disk.
func planInstructions(root string, cfg model.ReifuConfig, state *model.ReifuState, options Options) (instructionPlan, error) {
	var plan instructionPlan
	var recorded map[string]string
	if state != nil {
		recorded = state.ManagedInstructions
	}
	for _, agent := range model.OverrideAgents {
		target, ok := instructionOutputs[agent]
		if !ok {
			continue
		}
		var desired []byte
		if agent == model.AgentAgy || slices.Contains(cfg.Agents.Targets, agent) {
			var source []byte
			var notice string
			var err error
			if given, ok := options.Instructions[agent]; ok {
				source, err = checkInstructions(agent, given)
				notice = options.InlineInstructionHeader
			} else {
				source, err = ReadInstructions(root, agent)
			}
			if err != nil {
				return plan, err
			}
			if source != nil {
				desired = renderInstructions(agent, source, notice)
			}
		}
		current, err := readOptional(root, target)
		if err != nil {
			return plan, err
		}
		previous, tracked := recorded[target]
		edited := current != nil && (!tracked || SHA256(current) != previous)
		report := model.InstructionReport{Agent: agent, Source: InstructionSource(agent), Path: target, Status: model.StatusInSync}
		switch {
		case desired == nil && current == nil:
			continue
		case desired == nil && !tracked:
			// Not reifu's file.
			continue
		case desired != nil && current != nil && string(current) == string(desired):
		case edited:
			report.Status = model.StatusDrifted
		default:
			report.Status = model.StatusMasterUpdated
		}
		if report.Status == model.StatusDrifted {
			plan.drifted = append(plan.drifted, target)
		}
		plan.reports = append(plan.reports, report)
		if report.Status != model.StatusInSync && (report.Status != model.StatusDrifted || options.Force) {
			plan.actions = append(plan.actions, instructionAction{path: target, data: desired, remove: desired == nil})
		}
		if desired != nil {
			// A drifted file stops sync unless forced, so this is only
			// recorded once reifu has written the content.
			plan.managed = withEntry(plan.managed, target, SHA256(desired))
		}
	}
	return plan, nil
}

// planNewInstructions plans the instruction files of a project directory that
// does not exist yet, from the sources init will write there.
func planNewInstructions(cfg model.ReifuConfig, sources map[model.AgentName][]byte) (instructionPlan, error) {
	var plan instructionPlan
	for _, agent := range model.OverrideAgents {
		target, ok := instructionOutputs[agent]
		given, hasSource := sources[agent]
		if !ok || !hasSource || (agent != model.AgentAgy && !slices.Contains(cfg.Agents.Targets, agent)) {
			continue
		}
		source, err := checkInstructions(agent, given)
		if err != nil {
			return plan, err
		}
		desired := renderInstructions(agent, source, "")
		plan.reports = append(plan.reports, model.InstructionReport{Agent: agent, Source: InstructionSource(agent), Path: target, Status: model.StatusMasterUpdated})
		plan.actions = append(plan.actions, instructionAction{path: target, data: desired})
		plan.managed = withEntry(plan.managed, target, SHA256(desired))
	}
	return plan, nil
}

func withEntry(m map[string]string, key, value string) map[string]string {
	if m == nil {
		m = make(map[string]string)
	}
	m[key] = value
	return m
}

func (p instructionPlan) changedPaths() []string {
	var paths []string
	for _, action := range p.actions {
		paths = append(paths, action.path)
	}
	return paths
}

func (p instructionPlan) apply(root string) error {
	for _, action := range p.actions {
		if action.remove {
			if err := fsx.ValidateWithinRoot(root, action.path); err != nil {
				return err
			}
			if err := os.Remove(filepath.Join(root, filepath.FromSlash(action.path))); err != nil && !os.IsNotExist(err) {
				return fmt.Errorf("remove %s: %w", action.path, err)
			}
			continue
		}
		if err := fsx.EnsureDirWithinRoot(root, path.Dir(action.path)); err != nil {
			return err
		}
		if err := fsx.WriteFileAtomic(root, action.path, action.data); err != nil {
			return err
		}
	}
	return nil
}
