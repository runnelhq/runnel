package yamledit

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/goccy/go-yaml"
	"github.com/goccy/go-yaml/ast"
)

// set changes one field of a step in place, adds it or removes it.
func (e *editor) set(f SetField) error {
	items := seqValues(valueOf(e.top, e.d.stepsKey))
	i := slices.Index(e.d.steps, f.ID)
	if i < 0 || i >= len(items) {
		return fmt.Errorf("the %s was not found in the file", e.d.noun)
	}
	item := items[i]
	itemEntries := entries(item)
	if m, ok := item.(*ast.MappingNode); ok && m.IsFlowStyle || len(itemEntries) == 0 {
		return fmt.Errorf("the %s is written in flow style ({ … }); write it as a block to edit it in the properties", e.d.noun)
	}
	indent := strings.Repeat(" ", itemEntries[0].Key.GetToken().Position.Column-1)
	value := f.Value
	if len(f.List) > 0 {
		value = mappingList(f.List)
	}
	if len(f.Texts) > 0 {
		value = rawValue(flowList(f.Texts))
	}
	if len(f.Map) > 0 {
		value = inFileOrder(f.Map, entries(valueOf(entries(valueOf(itemEntries, "with")), strings.TrimPrefix(f.Field, "with."))))
	}
	return e.setField(itemEntries, maxLine(item), indent, f.Field, value)
}

// inFileOrder orders the entries of a mapping like the keys already in the file (the
// editor gets mappings with sorted keys); new keys follow in the order given.
func inFileOrder(m []KeyValue, existing []*ast.MappingValueNode) []KeyValue {
	out := make([]KeyValue, 0, len(m))
	used := map[string]bool{}
	for _, e := range existing {
		key := e.Key.GetToken().Value
		for _, kv := range m {
			if kv.Key == key && !used[key] {
				out = append(out, kv)
				used[key] = true
			}
		}
	}
	for _, kv := range m {
		if !used[kv.Key] {
			out = append(out, kv)
			used[kv.Key] = true
		}
	}
	return out
}

// setField sets "field", "parent.child" or a deeper path in a block mapping with the given entries and
// indentation; a missing entry is inserted after the line after.
func (e *editor) setField(es []*ast.MappingValueNode, after int, indent, field string, value any) error {
	parent, child, nested := strings.Cut(field, ".")
	if !nested {
		return e.setEntry(keyOf(es, parent), after, indent, parent, value)
	}

	pe := keyOf(es, parent)
	if pe == nil {
		if value == nil {
			return nil
		}
		lines, err := pathLines(indent+"  ", child, value)
		if err != nil {
			return err
		}
		e.insert(after+1, append([]string{indent + parent + ":"}, lines...)...)
		return nil
	}
	children := entries(pe.Value)
	if m, ok := pe.Value.(*ast.MappingNode); ok && m.IsFlowStyle && len(children) > 0 {
		return fmt.Errorf("%q is written in flow style ({ … }); write it as a block to edit it in the properties", parent)
	}
	if len(children) == 0 {
		// "with:" without entries (or "with: {}"): replace the line.
		if value == nil {
			return nil
		}
		line := minLine(pe)
		if maxLine(pe) != line {
			return fmt.Errorf("%q cannot be edited in the properties", parent)
		}
		prefix, err := e.prefix(pe)
		if err != nil {
			return err
		}
		lines, err := pathLines(indent+"  ", child, value)
		if err != nil {
			return err
		}
		e.edits = append(e.edits, lineEdit{start: line, end: line, lines: append([]string{prefix + parent + ":"}, lines...)})
		return nil
	}
	childIndent := strings.Repeat(" ", children[0].Key.GetToken().Position.Column-1)
	if strings.Contains(child, ".") {
		// Deeper, e.g. with.auth.hmac.header (E24a): the same one level down.
		return e.setField(children, maxLine(pe.Value), childIndent, child, value)
	}
	ce := keyOf(children, child)
	if value == nil && ce != nil && len(children) == 1 {
		return e.setEntry(pe, 0, "", parent, nil) // the last entry: remove the parent as well
	}
	return e.setEntry(ce, maxLine(pe.Value), childIndent, child, value)
}

// pathLines writes "a.b: value" as "a:" with "b: value" below it.
func pathLines(indent, path string, value any) ([]string, error) {
	head, rest, nested := strings.Cut(path, ".")
	if !nested {
		return entryLines(indent, path, value)
	}
	lines, err := pathLines(indent+"  ", rest, value)
	return append([]string{indent + head + ":"}, lines...), err
}

// setDoc sets a field of the workflow or pipeline itself. A missing description is
// added after apiVersion (or kind), missing settings before the steps.
func (e *editor) setDoc(f WorkflowField) error {
	after := len(e.lines)
	head := keyOf(e.top, "apiVersion")
	if head == nil {
		head = keyOf(e.top, "kind")
	}
	if after, ok := e.orderedAfter(f.Field); ok {
		if f.Field == "internal" && f.Value == false {
			f.Value = nil // false is the default
		}
		return e.setField(e.top, after, "", f.Field, f.Value)
	}
	switch {
	case f.Field == "description" && head != nil:
		after = maxLine(head)
	default:
		for _, k := range []string{e.d.stepsKey, "links", "layout", "notes"} {
			if next := keyOf(e.top, k); next != nil {
				after = minLine(next) - 1
				break
			}
		}
	}
	if after == len(e.lines) {
		e.atEnd = true
	}
	return e.setField(e.top, after, "", f.Field, f.Value)
}

// setEntry replaces, removes (nil value) or – if entry is nil – inserts "key: value" after the given line.
func (e *editor) setEntry(entry *ast.MappingValueNode, after int, indent, key string, value any) error {
	if entry == nil {
		if value == nil {
			return nil
		}
		lines, err := entryLines(indent, key, value)
		if err != nil {
			return err
		}
		e.insert(after+1, lines...)
		return nil
	}
	prefix, err := e.prefix(entry)
	if err != nil {
		return err
	}
	if value == nil {
		if strings.Contains(prefix, "-") {
			return fmt.Errorf("%q is the first field and cannot be removed here", key)
		}
		e.remove(entry)
		return nil
	}
	lines, err := entryLines(strings.Repeat(" ", len(prefix)), key, value)
	if err != nil {
		return err
	}
	lines[0] = prefix + strings.TrimLeft(lines[0], " ")
	if len(lines) == 1 {
		lines[0] += e.trailingComment(entry)
	}
	e.replace(entry, lines...)
	return nil
}

// trailingComment returns the comment after a one-line scalar entry ("   # short"), or "".
func (e *editor) trailingComment(entry *ast.MappingValueNode) string {
	t := entry.Value.GetToken()
	if t == nil || t.Position == nil || minLine(entry) != maxLine(entry) {
		return ""
	}
	line := []rune(e.lines[t.Position.Line-1])
	at := t.Position.Column - 1
	if at < 0 || at >= len(line) {
		return ""
	}
	end := at + len([]rune(t.Value))
	if q := line[at]; q == '"' || q == '\'' {
		end = at + 1
		for end < len(line) {
			escaped := (q == '"' && line[end] == '\\') || (q == '\'' && line[end] == q && end+1 < len(line) && line[end+1] == q)
			if escaped {
				end += 2 // \" or '' does not end the text
				continue
			}
			if line[end] == q {
				break
			}
			end++
		}
		end++
	}
	if end > len(line) {
		return ""
	}
	if rest := string(line[end:]); strings.HasPrefix(strings.TrimSpace(rest), "#") {
		return rest
	}
	return ""
}

// prefix returns the text before the key of an entry: its indentation, maybe with "- ".
func (e *editor) prefix(entry *ast.MappingValueNode) (string, error) {
	pos := entry.Key.GetToken().Position
	line := []rune(e.lines[pos.Line-1])
	if pos.Column-1 > len(line) || strings.Trim(string(line[:pos.Column-1]), " -") != "" {
		return "", errors.New("the field shares its line with others; change it in the YAML file")
	}
	return string(line[:pos.Column-1]), nil
}

// entryLines writes "key: value" with the given indentation; multi-line texts become a literal block.
func entryLines(indent, key string, value any) ([]string, error) {
	switch v := value.(type) {
	case bool:
		return []string{fmt.Sprintf("%s%s: %t", indent, key, v)}, nil
	case float64:
		return []string{indent + key + ": " + coord(v)}, nil
	case int:
		return []string{fmt.Sprintf("%s%s: %d", indent, key, v)}, nil
	case string:
		if block, ok := literalBlock(indent, v); ok {
			return append([]string{indent + key + ": " + block[0]}, block[1:]...), nil
		}
		return []string{indent + key + ": " + yamlScalar(v)}, nil
	case rawValue:
		return []string{indent + key + ": " + string(v)}, nil
	case []any:
		// A list of texts, e.g. with.status of an after trigger (S74d), in flow style.
		items := make([]string, len(v))
		for i, item := range v {
			text, ok := item.(string)
			if !ok {
				return nil, fmt.Errorf("unsupported value in the list %q: %T", key, item)
			}
			items[i] = yamlScalar(text)
		}
		return []string{indent + key + ": [" + strings.Join(items, ", ") + "]"}, nil
	case mappingList:
		lines := []string{indent + key + ":"}
		for _, item := range v {
			parts := make([]string, len(item))
			for i, kv := range item {
				parts[i] = kv.Key + ": " + flowValue(kv.Value)
			}
			lines = append(lines, indent+"  - { "+strings.Join(parts, ", ")+" }")
		}
		return lines, nil
	case []KeyValue:
		lines := []string{indent + key + ":"}
		for _, kv := range v {
			entry, err := entryLines(indent+"  ", kv.Key, kv.Value)
			if err != nil {
				return nil, err
			}
			lines = append(lines, entry...)
		}
		return lines, nil
	}
	return nil, fmt.Errorf("unsupported value %T", value)
}

// mappingList is a list of mappings, written one per line in flow style.
type mappingList [][]KeyValue

// yamlScalar writes a text as plain YAML scalar if it reads back unchanged, otherwise double-quoted.
func yamlScalar(s string) string {
	if s != "" && s == strings.TrimSpace(s) && !strings.ContainsAny(s[:1], "-?:,[]{}#&*!|>'\"%@`") &&
		!strings.Contains(s, ": ") && !strings.Contains(s, " #") && !strings.HasSuffix(s, ":") {
		var v map[string]any
		if err := yaml.Unmarshal([]byte("v: "+s), &v); err == nil && v["v"] == s {
			return s
		}
	}
	return strconv.Quote(s)
}

// literalBlock writes a multi-line text as "|" block; ok is false for texts it cannot hold
// exactly, e.g. with spaces before the first text, which YAML takes for the indentation.
func literalBlock(indent, s string) ([]string, bool) {
	if !strings.Contains(s, "\n") {
		return nil, false
	}
	head, body := "|-", s
	if before, ok := strings.CutSuffix(s, "\n"); ok {
		head, body = "|", before
	}
	if strings.HasSuffix(body, "\n") || strings.HasPrefix(body, " ") || strings.ContainsAny(body, "\t\r") {
		return nil, false
	}
	lines := []string{head}
	for l := range strings.SplitSeq(body, "\n") {
		if l == "" {
			lines = append(lines, "")
		} else {
			lines = append(lines, indent+"  "+l)
		}
	}
	var back struct {
		V string `yaml:"v"`
	}
	if err := yaml.Unmarshal([]byte(indent+"v: "+strings.Join(lines, "\n")+"\n"), &back); err != nil || back.V != s {
		return nil, false
	}
	return lines, true
}
