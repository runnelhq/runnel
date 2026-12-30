package yamledit

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/goccy/go-yaml/ast"

	"github.com/runnelhq/runnel/internal/model"
)

// EditAction applies an edit to the text of a composite action (<name>.action.yaml, ADR
// 0034; E44b1) like EditWorkflow: its content on the canvas, a field of its head with
// SetWorkflow (label, description, category, internal, errors, example) and an entry
// under with: or outputs: with Entries (list "with" or "outputs", by the index of the
// entry in the file). Only the lines concerned are changed.
func EditAction(name string, data []byte, edit WorkflowEdit) ([]byte, error) {
	return editText(name, data, func(text []byte) (*graphDoc, *graphEdit, error) {
		d, c, err := actionDoc(name, text)
		if d == nil {
			return nil, nil, err
		}
		g, err := workflowEdit(edit, c.Links)
		return d, g, err
	})
}

var (
	actionFields = map[string]bool{"label": true, "description": true, "category": true, "internal": true, "errors": true, "example": true}
	// actionOrder is the order of the keys of the head in the format, for inserting new ones.
	actionOrder = []string{"kind", "apiVersion", "label", "description", "category", "internal", "with", "outputs", "errors", "limits", "example"}
	// withFields are the fields of an entry under with: in the order of the format.
	withFields = []string{"name", "type", "description", "required", "default", "enum", "format", "connectionTypes", "example"}
)

// actionDoc reads a composite action for the line editor; like workflowDoc, field errors
// do not prevent editing.
func actionDoc(name string, text []byte) (*graphDoc, *model.CompositeAction, error) {
	if err := checkLineEnds(string(text)); err != nil {
		return nil, nil, err
	}
	c, err := model.ReadCompositeAction(name, text)
	if c == nil {
		return nil, nil, err
	}
	d := &graphDoc{noun: "action", docNoun: "composite action", stepsKey: "actions", body: c.Content.Body(),
		stepFields: settableFields, docFields: actionFields, order: actionOrder, action: c, notes: c.Notes,
		lists: map[string]int{"with": len(c.FieldNames), "outputs": len(c.OutputNames)}}
	for _, a := range c.Actions {
		d.steps = append(d.steps, a.ID)
	}
	for _, l := range c.Links {
		d.links = append(d.links, linkRef{l.From, l.To})
	}
	return d, c, nil
}

// orderedAfter returns the line after which a missing key of the head is inserted: after
// the last key that comes before it in the format; ok is false for other keys.
func (e *editor) orderedAfter(key string) (int, bool) {
	i := slices.Index(e.d.order, key)
	if i < 0 {
		return 0, false
	}
	after, found := 0, false
	for _, k := range e.d.order[:i] {
		if entry := keyOf(e.top, k); entry != nil {
			after, found = max(after, maxLine(entry)), true
		}
	}
	return after, found
}

// checkMapEntry checks an entry edit of a composite action beyond checkEntries.
func (e *editor) checkMapEntry(en EntryEdit) error {
	names := e.d.action.FieldNames
	if en.List == "outputs" {
		names = e.d.action.OutputNames
	}
	name, rename := en.Name, en.Op == "set" && en.Field == "name"
	if rename {
		name, _ = en.Value.(string)
	}
	if en.Op != "add" && !rename {
		return nil
	}
	if !configKeyPattern.MatchString(name) {
		return fmt.Errorf("invalid name %q (letters, digits, - and _, starting with a letter or _)", name)
	}
	if slices.Contains(names, name) && (!rename || names[en.Index] != name) {
		return fmt.Errorf("%q exists already", name)
	}
	return nil
}

// applyMapEntry applies an entry edit under with: or outputs: of a composite action,
// whose entries are the keys of a mapping.
func (e *editor) applyMapEntry(en EntryEdit) error {
	key := keyOf(e.top, en.List)
	var items []*ast.MappingValueNode
	if key != nil {
		if m, ok := key.Value.(*ast.MappingNode); ok && m.IsFlowStyle && len(m.Values) > 0 {
			return fmt.Errorf("%q is written in flow style ({ … }); write it as a block to edit it in the properties", en.List)
		}
		items = entries(key.Value)
	}
	switch en.Op {
	case "add":
		return e.addMapEntry(key, items, en)
	case "delete":
		if len(items) == 1 {
			e.remove(key) // no empty "with:" is left behind
		} else {
			e.remove(items[en.Index])
		}
		return nil
	case "move":
		a, b := items[en.Index], items[en.Index+en.By]
		e.replace(a, e.lines[minLine(b)-1:maxLine(b)]...)
		e.replace(b, e.lines[minLine(a)-1:maxLine(a)]...)
		return nil
	}
	item := items[en.Index]
	value, _ := e.entryValue(en)
	if en.Field == "name" {
		return e.renameKey(item, value.(string))
	}
	if list, ok := value.([]string); ok {
		value = rawValue(flowList(list))
	}
	if m, ok := item.Value.(*ast.MappingNode); ok && m.IsFlowStyle {
		if minLine(item) != maxLine(item) {
			return errors.New("the entry is written in flow style over several lines; write it as a block to edit it in the properties")
		}
		return e.rewriteMapEntry(item, en, value)
	}
	prefix, err := e.prefix(item)
	if err != nil {
		return err
	}
	head := prefix + item.Key.GetToken().Value + ":"
	es := entries(item.Value)
	if len(es) == 0 { // "name:" or "name: {}" on one line
		if value == nil {
			return nil
		}
		if minLine(item) != maxLine(item) {
			return errors.New("the entry cannot be changed in the properties")
		}
		lines, err := entryLines(prefix+"  ", en.Field, value)
		if err != nil {
			return err
		}
		e.replace(item, append([]string{head}, lines...)...)
		return nil
	}
	if value == nil && len(es) == 1 && keyOf(es, en.Field) != nil {
		e.replace(item, head+" {}") // the last field: the entry stays
		return nil
	}
	indent := strings.Repeat(" ", es[0].Key.GetToken().Position.Column-1)
	return e.setEntry(keyOf(es, en.Field), maxLine(item), indent, en.Field, value)
}

// addMapEntry adds an entry at the end of with: or outputs:, written as a block; a
// missing mapping is inserted at its place in the format.
func (e *editor) addMapEntry(key *ast.MappingValueNode, items []*ast.MappingValueNode, en EntryEdit) error {
	first := "type: string"
	if en.List == "outputs" {
		first = `value: ""`
	}
	if len(items) > 0 {
		indent := strings.Repeat(" ", items[0].Key.GetToken().Position.Column-1)
		e.insert(maxLine(key)+1, indent+en.Name+":", indent+"  "+first)
		return nil
	}
	lines := []string{en.List + ":", "  " + en.Name + ":", "    " + first}
	if key != nil { // "with:" or "with: {}"
		if minLine(key) != maxLine(key) {
			return fmt.Errorf("%q cannot be edited in the properties", en.List)
		}
		e.replace(key, lines...)
		return nil
	}
	if after, ok := e.orderedAfter(en.List); ok {
		e.insert(after+1, lines...)
		return nil
	}
	e.insert(1, lines...)
	return nil
}

// renameKey writes the key of an entry anew on its line.
func (e *editor) renameKey(item *ast.MappingValueNode, name string) error {
	t := item.Key.GetToken()
	line := e.lines[t.Position.Line-1]
	at := t.Position.Column - 1
	if at < 0 || at+len(t.Value) > len(line) || line[at:at+len(t.Value)] != t.Value {
		return errors.New("the name is quoted; rename it in the YAML file")
	}
	e.edits = append(e.edits, lineEdit{start: t.Position.Line, end: t.Position.Line,
		lines: []string{line[:at] + name + line[at+len(t.Value):]}})
	return nil
}

// rewriteMapEntry writes a one-line entry (name: { … }) anew with the changed field,
// keeping its comment.
func (e *editor) rewriteMapEntry(item *ast.MappingValueNode, en EntryEdit, value any) error {
	fields, err := e.mapEntryFields(en)
	if err != nil {
		return err
	}
	written := ""
	switch v := value.(type) {
	case nil:
	case rawValue:
		written = string(v)
	default:
		written = flowValue(v)
	}
	found := false
	var parts []string
	for _, f := range fields {
		if f[0] == en.Field {
			found = true
			if value == nil {
				continue
			}
			f[1] = written
		}
		parts = append(parts, f[0]+": "+f[1])
	}
	if !found && value != nil {
		parts = append(parts, en.Field+": "+written)
	}
	prefix, err := e.prefix(item)
	if err != nil {
		return err
	}
	line := e.lines[minLine(item)-1]
	comment := ""
	if i := strings.LastIndex(line, "}"); i >= 0 && strings.HasPrefix(strings.TrimSpace(line[i+1:]), "#") {
		comment = line[i+1:]
	}
	body := "{}"
	if len(parts) > 0 {
		body = "{ " + strings.Join(parts, ", ") + " }"
	}
	e.replace(item, prefix+item.Key.GetToken().Value+": "+body+comment)
	return nil
}

// mapEntryFields returns the fields of an entry of a composite action as they are written.
func (e *editor) mapEntryFields(en EntryEdit) ([][2]string, error) {
	c := e.d.action
	if en.List == "outputs" {
		o := c.Outputs[c.OutputNames[en.Index]]
		var d docEntry
		d.add("type", o.Type, false)
		d.add("description", o.Description, false)
		d.add("value", o.Value, true)
		return d.fields, nil
	}
	f := c.With[c.FieldNames[en.Index]]
	var d docEntry
	d.add("type", f.Type, false)
	d.add("description", f.Description, false)
	if f.Required {
		d.fields = append(d.fields, [2]string{"required", "true"})
	}
	for _, x := range []struct {
		key string
		v   any
	}{{"default", f.Default}, {"example", f.Example}} {
		switch v := x.v.(type) {
		case nil:
		case string, bool, int, uint64, float64:
			d.fields = append(d.fields, [2]string{x.key, flowValue(v)})
		default:
			return nil, fmt.Errorf("%s is not a single value; change the entry in the YAML file", x.key)
		}
	}
	if len(f.Enum) > 0 {
		parts := make([]string, len(f.Enum))
		for i, v := range f.Enum {
			parts[i] = flowValue(v)
		}
		d.fields = append(d.fields, [2]string{"enum", "[" + strings.Join(parts, ", ") + "]"})
	}
	d.add("format", f.Format, false)
	if len(f.ConnectionTypes) > 0 {
		d.fields = append(d.fields, [2]string{"connectionTypes", flowList(f.ConnectionTypes)})
	}
	return d.fields, nil
}
