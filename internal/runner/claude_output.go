package runner

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/withnic/reifu/internal/model"
)

// outputParser reads an agent's structured stdout, writes readable text and
// reports the commands it ran (agy and Claude, spec 023).
type outputParser interface {
	io.Writer
	finish() agyOutputOutcome
}

type agentPermissionError struct {
	agent    string
	commands []string
	tools    []model.CommandRecord
}

func (outcome *agyOutputOutcome) collectDenials(agent string) *agentPermissionError {
	refused := &agentPermissionError{agent: agent}
	for _, rec := range outcome.Commands {
		if rec.Status != model.CommandDenied {
			continue
		}
		label := firstSet(rec.Command, rec.Tool)
		if label == "" {
			continue
		}
		if !slices.Contains(outcome.DeniedCommands, label) {
			outcome.DeniedCommands = append(outcome.DeniedCommands, label)
		}
		if rec.DeniedBy == "headless_auto_deny" {
			refused.add(rec)
		}
	}
	outcome.AllowCommandSuggests = refused.commands
	if len(refused.commands) == 0 && len(refused.tools) == 0 {
		return nil
	}
	return refused
}

func deniedShellCommand(agent, tool string) bool {
	return tool == "Bash" || (agent == "agy" && isCommandTool(tool))
}

func (e *agentPermissionError) add(rec model.CommandRecord) {
	if deniedShellCommand(e.agent, rec.Tool) {
		label := firstSet(rec.Command, rec.Tool)
		if !slices.Contains(e.commands, label) {
			e.commands = append(e.commands, label)
		}
		return
	}
	if !slices.ContainsFunc(e.tools, func(prev model.CommandRecord) bool { return prev.Tool == rec.Tool }) {
		e.tools = append(e.tools, rec)
	}
}

func toolDenialAdvice(rec model.CommandRecord) string {
	tool := rec.Tool
	switch {
	case rec.Agent != "claude":
		return fmt.Sprintf("%q は reifu のランでは使えません。", tool)
	case strings.HasPrefix(tool, "mcp__"):
		return fmt.Sprintf("MCP のツール %q は reifu のランでは承認されません。使わせるなら Claude Code の設定（.claude/settings.json の permissions.allow）で承認してください（仕様 041）", tool)
	case slices.Contains(ScopedClaudeTools, tool):
		return fmt.Sprintf("%q のこの操作（プロジェクトの外や保護されたパスなど）は reifu のランでは許可されません", tool)
	case rec.IsCustom:
		return fmt.Sprintf("%q を使うには .reifu.jsonc の runner.agents.claude に指定した起動引数と Claude Code の権限設定を確認してください。", tool)
	default:
		role := model.ClaudeToolsImplement
		if rec.Step == reviewStep || rec.Step == "final_review" || rec.Step == reviewStep+"_gate_fix" {
			role = model.ClaudeToolsReview
		}
		return fmt.Sprintf("%q は reifu のランでは使えません。使わせるなら .reifu.jsonc の %s に足してください（仕様 041）", tool, role.ConfigKey())
	}
}

func (e *agentPermissionError) Error() string {
	var advice []string
	if len(e.commands) > 0 {
		quoted := make([]string, len(e.commands))
		for i, command := range e.commands {
			quoted[i] = fmt.Sprintf("%q", command)
		}
		advice = append(advice, strings.Join(quoted, ", ")+"; add the needed patterns to permissions.allow_commands in .reifu.jsonc and run reifu run --resume")
	}
	for _, rec := range e.tools {
		advice = append(advice, toolDenialAdvice(rec))
	}
	return e.agent + " was denied permission(s) it needed: " + strings.Join(advice, " ")
}

// usesClaudeStream reports whether a Claude command prints stream-json.
func usesClaudeStream(a AgentCommand) bool {
	if a.Name != "claude" {
		return false
	}
	for i := 1; i < len(a.Argv); i++ {
		if a.Argv[i] == "--output-format=stream-json" ||
			(a.Argv[i] == "--output-format" && i+1 < len(a.Argv) && a.Argv[i+1] == "stream-json") {
			return true
		}
	}
	return false
}

type claudeEvent struct {
	Type              string            `json:"type"`
	Subtype           string            `json:"subtype"`
	Message           json.RawMessage   `json:"message"`
	ToolName          string            `json:"tool_name"`
	ToolUseID         string            `json:"tool_use_id"`
	DecisionReason    string            `json:"decision_reason_type"`
	IsError           bool              `json:"is_error"`
	Result            string            `json:"result"`
	PermissionDenials []claudeDenial    `json:"permission_denials"`
	Usage             *model.TokenUsage `json:"usage,omitempty"`
}

type claudeDenial struct {
	ToolName  string         `json:"tool_name"`
	ToolUseID string         `json:"tool_use_id"`
	ToolInput map[string]any `json:"tool_input"`
}

type claudeMessage struct {
	Content []claudeContent `json:"content"`
}

type claudeContent struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     map[string]any  `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	IsError   bool            `json:"is_error"`
	Content   json.RawMessage `json:"content"`
}

type claudeTool struct {
	name, target string
}

type claudeOutputParser struct {
	step             string
	agent            AgentCommand
	out              io.Writer
	buf              bytes.Buffer
	tools            map[string]claudeTool
	records          map[string]int // tool use ID to its command or denial record
	commands         []model.CommandRecord
	result           *claudeEvent
	streamedText     bool
	endedWithNewline bool
	writeErr         error
}

func newClaudeOutputParser(step string, agent AgentCommand, out io.Writer) *claudeOutputParser {
	return &claudeOutputParser{
		step: step, agent: agent, out: out,
		tools:            make(map[string]claudeTool),
		records:          make(map[string]int),
		endedWithNewline: true,
	}
}

func (p *claudeOutputParser) Write(data []byte) (int, error) {
	p.buf.Write(data)
	for {
		raw := p.buf.Bytes()
		idx := bytes.IndexByte(raw, '\n')
		if idx < 0 {
			break
		}
		line := string(bytes.TrimRight(raw[:idx], "\r"))
		p.buf.Next(idx + 1)
		p.processLine(line)
	}
	return len(data), nil
}

func (p *claudeOutputParser) emitText(text string) {
	if text == "" || p.writeErr != nil {
		return
	}
	if _, err := io.WriteString(p.out, text); err != nil {
		p.writeErr = err
		return
	}
	p.endedWithNewline = strings.HasSuffix(text, "\n")
}

func (p *claudeOutputParser) emitLine(line string) {
	if line == "" {
		return
	}
	if !p.endedWithNewline {
		p.emitText("\n")
	}
	p.emitText(line + "\n")
}

func (p *claudeOutputParser) processLine(line string) {
	trimmed := strings.TrimSpace(strings.TrimPrefix(line, "\ufeff"))
	if trimmed == "" {
		return
	}
	var ev claudeEvent
	if err := json.Unmarshal([]byte(trimmed), &ev); err != nil || ev.Type == "" {
		p.emitLine(trimmed)
		return
	}
	switch ev.Type {
	case "assistant":
		var msg claudeMessage
		if json.Unmarshal(ev.Message, &msg) != nil {
			return
		}
		for _, c := range msg.Content {
			switch c.Type {
			case "text":
				if strings.TrimSpace(c.Text) != "" {
					p.emitLine(strings.TrimRight(c.Text, "\n"))
					p.streamedText = true
				}
			case "tool_use":
				p.tools[c.ID] = claudeTool{name: c.Name, target: toolTarget(c.Input)}
			}
		}
	case "user":
		var msg claudeMessage
		if json.Unmarshal(ev.Message, &msg) != nil {
			return
		}
		for _, c := range msg.Content {
			if _, recorded := p.records[c.ToolUseID]; c.Type == "tool_result" && !recorded {
				p.toolFinished(c.ToolUseID, c.IsError, toolResultText(c.Content))
			}
		}
	case "system":
		if ev.Subtype == "permission_denied" {
			var msg string
			_ = json.Unmarshal(ev.Message, &msg)
			p.denied(ev.ToolUseID, ev.ToolName, nil, msg)
		}
	case "result":
		res := ev
		p.result = &res
		if !p.streamedText && strings.TrimSpace(ev.Result) != "" {
			p.emitLine(strings.TrimRight(ev.Result, "\n"))
			p.streamedText = true
		}
	}
}

// toolTarget is the Bash command or the file a tool works on.
func toolTarget(input map[string]any) string {
	for _, key := range []string{"command", "file_path", "notebook_path", "path"} {
		if value, ok := input[key].(string); ok && strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func toolResultText(raw json.RawMessage) string {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text
	}
	var parts []struct {
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &parts) == nil {
		var b strings.Builder
		for _, part := range parts {
			b.WriteString(part.Text)
		}
		return b.String()
	}
	return ""
}

func (p *claudeOutputParser) toolFinished(id string, isError bool, text string) {
	tool, ok := p.tools[id]
	if !ok {
		return
	}
	if !isCommandTool(tool.name) {
		return
	}
	rec := model.CommandRecord{Step: p.step, Agent: p.agent.Name, IsCustom: p.agent.IsCustom, Tool: tool.name, Command: tool.target, Status: model.CommandAllowed}
	status := "ok"
	if isError {
		rec.Status, rec.Error, status = model.CommandError, firstLine(text), "error"
	}
	p.records[id] = len(p.commands)
	p.commands = append(p.commands, rec)
	p.emitLine(fmt.Sprintf("[tool] %s: %s (%s)", tool.name, tool.target, status))
}

// denied records a refused tool call. A deny rule says "has been denied";
// anything else needed a confirmation that -p cannot ask for.
func (p *claudeOutputParser) denied(id, name string, input map[string]any, msg string) {
	index, recorded := p.records[id]
	if recorded && p.commands[index].Status == model.CommandDenied {
		return
	}
	tool := p.tools[id]
	name = firstSet(name, tool.name, "unknown")
	target := firstSet(tool.target, toolTarget(input))
	deniedBy := "headless_auto_deny"
	if strings.Contains(strings.ToLower(msg), "has been denied") {
		deniedBy = "deny_rule"
	}
	rec := model.CommandRecord{
		Step: p.step, Agent: p.agent.Name, IsCustom: p.agent.IsCustom, Tool: name, Status: model.CommandDenied, DeniedBy: deniedBy,
		Error: firstSet(firstLine(msg), "permission denied"),
	}
	if isCommandTool(name) {
		rec.Command = target
	}
	if recorded {
		p.commands[index] = rec
	} else {
		if id != "" {
			p.records[id] = len(p.commands)
		}
		p.commands = append(p.commands, rec)
	}
	label := name
	if target != "" {
		label += ": " + target
	}
	p.emitLine(fmt.Sprintf("[tool] %s (denied: %s)", label, deniedBy))
}

func (p *claudeOutputParser) finish() agyOutputOutcome {
	if p.buf.Len() > 0 {
		line := string(bytes.TrimRight(p.buf.Bytes(), "\r\n"))
		p.buf.Reset()
		p.processLine(line)
	}
	if p.result != nil {
		for _, d := range p.result.PermissionDenials {
			p.denied(d.ToolUseID, d.ToolName, d.ToolInput, "")
		}
	}
	outcome := agyOutputOutcome{Commands: slices.Clone(p.commands)}
	if p.writeErr != nil {
		outcome.Err = p.writeErr
		return outcome
	}
	if p.result != nil {
		outcome.Response = p.result.Result
		if !p.result.Usage.Empty() {
			u := *p.result.Usage
			outcome.Usage = &u
		}
	}
	refused := outcome.collectDenials("claude")
	switch {
	case p.result == nil:
		outcome.Err = fmt.Errorf("claude output ended without a result event")
	case p.result.IsError || p.result.Subtype != "success":
		outcome.Err = &agentResultError{
			Agent:  "claude",
			Status: firstSet(p.result.Subtype, "error"),
			Detail: firstSet(firstLine(p.result.Result), "no message"),
		}
	case refused != nil:
		outcome.Err = refused
	}
	outcome.HasStructuredResponse = p.streamedText
	return outcome
}
