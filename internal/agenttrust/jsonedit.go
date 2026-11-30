package agenttrust

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

// member is one key of a JSON object. Members keep their order and raw values
// so that rewriting a file only changes the entry reifu adds.
type member struct {
	key   string
	value json.RawMessage
}

// objectMembers reads a JSON object. Empty input is an empty object.
func objectMembers(raw []byte) ([]member, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil, errors.New("not a JSON object")
	}
	var members []member
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		key, ok := tok.(string)
		if !ok {
			return nil, errors.New("invalid object key")
		}
		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			return nil, err
		}
		members = append(members, member{key: key, value: value})
	}
	if tok, err := dec.Token(); err != nil || tok != json.Delim('}') {
		return nil, errors.New("unterminated JSON object")
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("trailing data after JSON object")
	}
	return members, nil
}

// encodeObject writes members compactly; render indents the result.
func encodeObject(members []member) ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteByte('{')
	for i, m := range members {
		if i > 0 {
			buf.WriteByte(',')
		}
		key, err := marshal(m.key)
		if err != nil {
			return nil, err
		}
		buf.Write(key)
		buf.WriteByte(':')
		var value bytes.Buffer
		if err := json.Compact(&value, m.value); err != nil {
			return nil, err
		}
		buf.Write(value.Bytes())
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

func marshal(value any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(value); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

// render indents with two spaces, as the agents write these files, and keeps
// whether the original ended with a newline.
func render(members []member, original []byte, newlineWhenNew bool) ([]byte, error) {
	compact, err := encodeObject(members)
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	if err := json.Indent(&out, compact, "", "  "); err != nil {
		return nil, err
	}
	newline := newlineWhenNew
	if len(original) != 0 {
		newline = bytes.HasSuffix(original, []byte("\n"))
	}
	if newline {
		out.WriteByte('\n')
	}
	return out.Bytes(), nil
}

// upsert replaces the value of the first member whose key matches, or appends one.
func upsert(members []member, key string, same func(a, b string) bool, update func(old json.RawMessage, found bool) (json.RawMessage, error)) ([]member, error) {
	for i, m := range members {
		if same(m.key, key) {
			value, err := update(m.value, true)
			if err != nil {
				return nil, err
			}
			members[i].value = value
			return members, nil
		}
	}
	value, err := update(nil, false)
	if err != nil {
		return nil, err
	}
	return append(members, member{key: key, value: value}), nil
}

// updateObject applies edit to a nested object value (a missing value is an empty object).
func updateObject(old json.RawMessage, found bool, name string, edit func([]member) ([]member, error)) (json.RawMessage, error) {
	var members []member
	if found {
		var err error
		members, err = objectMembers(old)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
	}
	members, err := edit(members)
	if err != nil {
		return nil, err
	}
	return encodeObject(members)
}

func exact(a, b string) bool { return a == b }
