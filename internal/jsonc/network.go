package jsonc

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
)

// SetNetworkAccess edits the token in place or inserts a missing member.
// Strip preserves byte offsets, including those of comments and trailing commas.
func SetNetworkAccess(src []byte, enabled bool) ([]byte, error) {
	clean, err := Strip(src)
	if err != nil {
		return nil, err
	}
	if !bytes.HasPrefix(bytes.TrimSpace(clean), []byte("{")) || !json.Valid(clean) {
		return nil, fmt.Errorf("expected a JSONC object")
	}
	value := strconv.FormatBool(enabled)
	member := `"network_access": ` + value
	_, sandbox, offset, err := objectField(clean, "sandbox")
	if err != nil {
		return nil, err
	}
	switch {
	case sandbox == nil:
		close := bytes.LastIndexByte(clean, '}')
		return insertNetworkMember(src, clean, close, `"sandbox": {`+member+`}`)
	case bytes.Equal(sandbox, []byte("null")):
		return replaceNetworkText(src, offset, offset+len(sandbox), "{"+member+"}")
	case sandbox[0] != '{':
		return nil, fmt.Errorf("sandbox must be an object")
	default:
		_, current, start, err := objectField(sandbox, "network_access")
		if err != nil {
			return nil, err
		}
		if current != nil {
			return replaceNetworkText(src, offset+start, offset+start+len(current), value)
		}
		return insertNetworkMember(src, clean, offset+len(sandbox)-1, member)
	}
}

func insertNetworkMember(src, clean []byte, close int, member string) ([]byte, error) {
	last := close
	for space(clean[last-1]) {
		last--
	}
	out := bytes.Clone(src[:last])
	if clean[last-1] != '{' {
		trailing, err := hasComma(src[last:close])
		if err != nil {
			return nil, err
		}
		if !trailing {
			out = append(out, ',')
		}
	}
	lineStart := bytes.LastIndexByte(src[:close], '\n') + 1
	if lineStart >= last && len(bytes.TrimSpace(src[lineStart:close])) == 0 {
		closeIndent := src[lineStart:close]
		newline := "\n"
		if lineStart >= 2 && src[lineStart-2] == '\r' {
			newline = "\r\n"
		}
		out = append(out, src[last:lineStart]...)
		out = append(out, memberIndent(src, last, closeIndent, clean[last-1] == '{')...)
		out = append(out, member+newline...)
		out = append(out, src[lineStart:]...)
	} else {
		out = append(out, src[last:close]...)
		out = append(out, " "+member...)
		out = append(out, src[close:]...)
	}
	return verifyEdit(out)
}

// memberIndent reuses the previous member's indentation when it is nested
// deeper than the closing brace, and otherwise indents one level past it.
func memberIndent(src []byte, last int, closeIndent []byte, empty bool) []byte {
	if !empty {
		lineStart := bytes.LastIndexByte(src[:last], '\n') + 1
		line := src[lineStart:last]
		indent := line[:len(line)-len(bytes.TrimLeft(line, " \t"))]
		if len(indent) > len(closeIndent) && bytes.HasPrefix(indent, closeIndent) {
			return indent
		}
	}
	unit := []byte("  ")
	if bytes.ContainsRune(closeIndent, '\t') {
		unit = []byte("\t")
	}
	return append(bytes.Clone(closeIndent), unit...)
}

func replaceNetworkText(src []byte, start, end int, value string) ([]byte, error) {
	out := append(bytes.Clone(src[:start]), value...)
	return verifyEdit(append(out, src[end:]...))
}
