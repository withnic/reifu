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

type claudePermissionError struct{ message string }

func (e *claudePermissionError) Error() string { return e.message }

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
	Type              string          `json:"type"`
	Subtype           string          `json:"subtype"`
	Message           json.RawMessage `json:"message"`
	ToolName          string          `json:"tool_name"`
	ToolUseID         string          `json:"tool_use_id"`
	DecisionReason    string          `json:"decision_reason_type"`
	IsError           bool            `json:"is_error"`
	Result            string          `json:"result"`
	PermissionDenials []claudeDenial  `json:"permission_denials"`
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
	step, agent      string
	out              io.Writer
	buf              bytes.Buffer
	tools            map[string]claudeTool
	done             map[string]bool
	commands         []model.CommandRecord
	result           *claudeEvent
	streamedText     bool
	endedWithNewline bool
	writeErr         error
}

func newClaudeOutputParser(step, agent string, out io.Writer) *claudeOutputParser {
	return &claudeOutputParser{
		step: step, agent: agent, out: out,
		tools:            make(map[string]claudeTool),
		done:             make(map[string]bool),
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
			if c.Type == "tool_result" && !p.done[c.ToolUseID] {
				p.done[c.ToolUseID] = true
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
	rec := model.CommandRecord{Step: p.step, Agent: p.agent, Tool: tool.name, Command: tool.target, Status: model.CommandAllowed}
	status := "ok"
	if isError {
		rec.Status, rec.Error, status = model.CommandError, firstLine(text), "error"
	}
	p.commands = append(p.commands, rec)
	p.emitLine(fmt.Sprintf("[tool] %s: %s (%s)", tool.name, tool.target, status))
}

// denied records a refused tool call. A deny rule says "has been denied";
// anything else needed a confirmation that -p cannot ask for.
func (p *claudeOutputParser) denied(id, name string, input map[string]any, msg string) {
	if id != "" {
		if p.done[id] {
			return
		}
		p.done[id] = true
	}
	tool := p.tools[id]
	name = firstSet(name, tool.name, "unknown")
	target := firstSet(tool.target, toolTarget(input))
	deniedBy := "headless_auto_deny"
	if strings.Contains(strings.ToLower(msg), "has been denied") {
		deniedBy = "deny_rule"
	}
	rec := model.CommandRecord{
		Step: p.step, Agent: p.agent, Tool: name, Status: model.CommandDenied, DeniedBy: deniedBy,
		Error: firstSet(firstLine(msg), "permission denied"),
	}
	if isCommandTool(name) {
		rec.Command = target
	}
	p.commands = append(p.commands, rec)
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
			if d.ToolUseID == "" || !p.done[d.ToolUseID] {
				p.denied(d.ToolUseID, d.ToolName, d.ToolInput, "")
			}
		}
	}
	outcome := agyOutputOutcome{Commands: slices.Clone(p.commands)}
	if p.writeErr != nil {
		outcome.Err = p.writeErr
		return outcome
	}
	if p.result != nil {
		outcome.Response = p.result.Result
	}
	var refused []string
	for _, rec := range outcome.Commands {
		if rec.Status != model.CommandDenied {
			continue
		}
		label := firstSet(rec.Command, rec.Tool)
		if !slices.Contains(outcome.DeniedCommands, label) {
			outcome.DeniedCommands = append(outcome.DeniedCommands, label)
		}
		if rec.DeniedBy == "headless_auto_deny" && !slices.Contains(refused, label) {
			refused = append(refused, label)
		}
	}
	outcome.AllowCommandSuggests = refused
	switch {
	case p.result == nil:
		outcome.Err = fmt.Errorf("claude output ended without a result event")
	case p.result.IsError || p.result.Subtype != "success":
		outcome.Err = fmt.Errorf("claude reported %q: %s", firstSet(p.result.Subtype, "error"), firstSet(firstLine(p.result.Result), "no message"))
	case len(refused) > 0:
		quoted := make([]string, len(refused))
		for i, c := range refused {
			quoted[i] = fmt.Sprintf("%q", c)
		}
		outcome.Err = &claudePermissionError{message: fmt.Sprintf("claude was denied permission(s) it needed: %s; add the needed patterns to permissions.allow_commands in .reifu.jsonc (or allow the edits) and run reifu run --resume", strings.Join(quoted, ", "))}
	}
	outcome.HasStructuredResponse = p.streamedText
	return outcome
}
