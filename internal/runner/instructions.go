package runner

import (
	"bytes"
	"fmt"

	"github.com/withnic/reifu/internal/model"
	"github.com/withnic/reifu/internal/syncer"
)

// promptAdditionAgents read docs/agents/<agent>.md only through the prompt:
// Codex loads project config only for trusted projects and Gemini CLI has no
// project rules directory (ADR-015). Claude Code and Antigravity read the
// files reifu sync writes.
var promptAdditionAgents = []model.AgentName{model.AgentCodex, model.AgentGemini}

func (e *execution) loadPromptAdditions() error {
	for _, agent := range promptAdditionAgents {
		used := (!e.implementer.IsCustom && e.implementer.Name == string(agent)) ||
			(!e.run.NoReview && !e.reviewer.IsCustom && e.reviewer.Name == string(agent))
		if !used {
			continue
		}
		data, err := syncer.ReadInstructions(e.Root, agent)
		if err != nil {
			return err
		}
		if data == nil {
			continue
		}
		if e.promptAdditions == nil {
			e.promptAdditions = make(map[string][]byte)
		}
		e.promptAdditions[string(agent)] = data
	}
	return nil
}

// withPromptAddition appends the agent's own instructions after the phase
// prompt so they apply on top of CORE.md (AGENTS.md in older projects).
func withPromptAddition(prompt []byte, agent string, addition []byte) []byte {
	if len(addition) == 0 {
		return prompt
	}
	var out bytes.Buffer
	out.Write(bytes.TrimRight(prompt, "\n"))
	fmt.Fprintf(&out, "\n\n## %s だけへの追加の指示（%s）\n\n", agent, syncer.InstructionSource(model.AgentName(agent)))
	out.Write(bytes.TrimRight(addition, "\n"))
	out.WriteString("\n")
	return out.Bytes()
}
