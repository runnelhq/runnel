package yamledit

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/goccy/go-yaml/ast"

	"github.com/runnelhq/runnel/internal/model"
)

// SetTestRecords replaces the expected records of a transform in the text of a test file
// (expect.<id>.records; runnel test --update, ADR 0033) and returns the new text. Only
// the lines of records change: comments, order and formatting of the rest stay, and so do
// CRLF line endings. Each record is written on one line in flow style, its fields in the
// given order. Values are null, true/false, texts, numbers as json.Number, int64 or
// float64, and lists and objects of them (written as JSON).
func SetTestRecords(name string, data []byte, id string, records [][]KeyValue) ([]byte, error) {
	text, eol := splitEOL(data)
	if err := checkLineEnds(text); err != nil {
		return nil, err
	}
	body, err := model.ParseYAML(name, []byte(text))
	if err != nil {
		return nil, err
	}
	e := &editor{top: entries(body), lines: strings.Split(strings.TrimSuffix(text, "\n"), "\n")}
	entry := keyOf(entries(valueOf(e.top, "expect")), id)
	if entry == nil {
		return nil, fmt.Errorf("expect has no entry %q", id)
	}
	if m, ok := entry.Value.(*ast.MappingNode); ok && m.IsFlowStyle {
		return nil, fmt.Errorf("expect of %q is written in flow style ({ … }); write it as a block to update it", id)
	}
	rec := keyOf(entries(entry.Value), "records")
	if rec == nil {
		return nil, fmt.Errorf("expect of %q has no records", id)
	}
	prefix, err := e.prefix(rec)
	if err != nil {
		return nil, err
	}
	lines, err := recordLines(prefix, records)
	if err != nil {
		return nil, err
	}
	e.replace(rec, lines...)
	res := strings.Join(applyLineEdits(e.lines, e.edits), eol)
	if strings.HasSuffix(text, "\n") {
		res += eol
	}
	if _, err := model.ParseYAML(name, []byte(strings.ReplaceAll(res, "\r\n", "\n"))); err != nil {
		return nil, fmt.Errorf("the records could not be written to %s: %w", name, err)
	}
	return []byte(res), nil
}

// SetTestOutputs replaces the expected outputs of a workflow test in the text of a test
// file (expect.outputs.<name>; runnel test --update, ADR 0033) and returns the new text.
// Each output keeps its line and is written as one value in flow style; values are those
// of SetTestRecords. Only the given outputs change; comments and the rest stay, and so
// do CRLF line endings.
func SetTestOutputs(name string, data []byte, outputs []KeyValue) ([]byte, error) {
	text, eol := splitEOL(data)
	if err := checkLineEnds(text); err != nil {
		return nil, err
	}
	body, err := model.ParseYAML(name, []byte(text))
	if err != nil {
		return nil, err
	}
	e := &editor{top: entries(body), lines: strings.Split(strings.TrimSuffix(text, "\n"), "\n")}
	outs := keyOf(entries(valueOf(e.top, "expect")), "outputs")
	if outs == nil {
		return nil, errors.New("expect has no outputs")
	}
	if m, ok := outs.Value.(*ast.MappingNode); ok && m.IsFlowStyle {
		return nil, errors.New("expect.outputs is written in flow style ({ … }); write it as a block to update it")
	}
	for _, kv := range outputs {
		entry := keyOf(entries(outs.Value), kv.Key)
		if entry == nil {
			return nil, fmt.Errorf("expect.outputs has no entry %q", kv.Key)
		}
		prefix, err := e.prefix(entry)
		if err != nil {
			return nil, err
		}
		v, err := recordValue(kv.Value)
		if err != nil {
			return nil, fmt.Errorf("output %s: %w", kv.Key, err)
		}
		e.replace(entry, prefix+flowScalar(kv.Key)+": "+v)
	}
	res := strings.Join(applyLineEdits(e.lines, e.edits), eol)
	if strings.HasSuffix(text, "\n") {
		res += eol
	}
	if _, err := model.ParseYAML(name, []byte(strings.ReplaceAll(res, "\r\n", "\n"))); err != nil {
		return nil, fmt.Errorf("the outputs could not be written to %s: %w", name, err)
	}
	return []byte(res), nil
}

// splitEOL returns the text with LF line endings and the line ending of the file.
func splitEOL(data []byte) (text, eol string) {
	text, eol = string(data), "\n"
	if strings.Contains(text, "\r\n") {
		eol = "\r\n"
	}
	return strings.ReplaceAll(text, "\r\n", "\n"), eol
}

// recordLines writes "records:" with one record per line below it; prefix is the text
// before the key, its indentation.
func recordLines(prefix string, records [][]KeyValue) ([]string, error) {
	if len(records) == 0 {
		return []string{prefix + "records: []"}, nil
	}
	indent := strings.Repeat(" ", len(prefix)) + "  "
	lines := []string{prefix + "records:"}
	for i, r := range records {
		parts := make([]string, len(r))
		for j, kv := range r {
			v, err := recordValue(kv.Value)
			if err != nil {
				return nil, fmt.Errorf("record %d, field %s: %w", i+1, kv.Key, err)
			}
			parts[j] = flowScalar(kv.Key) + ": " + v
		}
		if len(parts) == 0 {
			lines = append(lines, indent+"- {}")
			continue
		}
		lines = append(lines, indent+"- { "+strings.Join(parts, ", ")+" }")
	}
	return lines, nil
}

// recordValue writes a value of a record so that it reads back as the same value in a
// flow mapping.
func recordValue(v any) (string, error) {
	switch v := v.(type) {
	case nil:
		return "null", nil
	case bool:
		return strconv.FormatBool(v), nil
	case json.Number:
		return v.String(), nil
	case int64:
		return strconv.FormatInt(v, 10), nil
	case float64:
		return strconv.FormatFloat(v, 'g', -1, 64), nil
	case string:
		return flowScalar(v), nil
	case map[string]any, []any:
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(v); err != nil {
			return "", err
		}
		return strings.TrimSuffix(buf.String(), "\n"), nil
	}
	return "", errors.New("the value cannot be written in YAML")
}
