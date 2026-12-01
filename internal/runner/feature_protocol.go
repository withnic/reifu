package runner

import (
	"regexp"
	"strings"
)

const featureMarker = "REIFU_FEATURE:"

var featureListItem = regexp.MustCompile(`^(?:[-*]|[0-9]+[.)])[ \t]+(.+)$`)

// parseFeatureAnswer prefers the final response, so progress text does not
// become questions. A reply after a hook may omit the marker; the last one
// written earlier still counts (ADR-022).
func parseFeatureAnswer(answer *agentAnswer) (status, message string, questions []string) {
	if _, _, found := lastMarker(answer.response, featureMarker); found {
		return parseFeatureOutput(answer.response)
	}
	return parseFeatureOutput(answer.text.String())
}

// parseFeatureOutput uses the last protocol line, including when an agent
// rewrites its answer after a hook.
func parseFeatureOutput(output string) (status, message string, questions []string) {
	lines := strings.Split(strings.ReplaceAll(output, "\r\n", "\n"), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		value, ok := markerValue(lines[i], featureMarker)
		if !ok {
			continue
		}
		switch value {
		case "ready", "incomplete":
			return value, "", nil
		case "need_input":
			message = strings.TrimSpace(strings.Join(lines[:i], "\n"))
			return value, message, featureQuestions(message)
		default:
			return "", "", nil
		}
	}
	return "", "", nil
}

func featureQuestions(message string) []string {
	var questions, paragraph, paragraphs []string
	for _, line := range strings.Split(message, "\n") {
		line = strings.TrimSpace(line)
		if m := featureListItem.FindStringSubmatch(line); m != nil {
			questions = append(questions, strings.TrimSpace(m[1]))
		}
		if line != "" {
			paragraph = append(paragraph, line)
		} else if len(paragraph) != 0 {
			paragraphs = append(paragraphs, strings.Join(paragraph, "\n"))
			paragraph = nil
		}
	}
	if len(questions) != 0 {
		return questions
	}
	if len(paragraph) != 0 {
		paragraphs = append(paragraphs, strings.Join(paragraph, "\n"))
	}
	return paragraphs
}
