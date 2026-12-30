package yamledit

import (
	"errors"
	"fmt"
	"strings"

	"github.com/goccy/go-yaml/ast"

	"github.com/runnelhq/runnel/internal/model"
)

// layout removes the entries of deleted actions and sets the moved ones.
func (e *editor) layout() {
	layoutKey := keyOf(e.top, "layout")
	layoutEntries := entries(valueOf(e.top, "layout"))
	indent := "  "
	if len(layoutEntries) > 0 {
		indent = strings.Repeat(" ", max(0, layoutEntries[0].Key.GetToken().Position.Column-1))
	}
	if m, ok := valueOf(e.top, "layout").(*ast.MappingNode); ok && m.IsFlowStyle && len(layoutEntries) > 0 {
		e.flowLayout(m)
		return
	}
	layoutLine := func(id string, p model.Point) string {
		return fmt.Sprintf("%s%s: { x: %s, y: %s }", indent, id, coord(p.X), coord(p.Y))
	}
	present := map[string]bool{}
	for _, entry := range layoutEntries {
		id := entry.Key.GetToken().Value
		present[id] = true
		switch p, moved := e.edit.Move[id]; {
		case e.deleted[id]:
			e.remove(entry)
		case moved:
			e.replace(entry, layoutLine(id, p))
		}
	}
	added := e.newPositions(present, layoutLine)
	if len(added) == 0 {
		return
	}
	switch {
	case len(layoutEntries) > 0:
		e.insert(maxLine(valueOf(e.top, "layout"))+1, added...)
	case layoutKey != nil:
		// "layout:" without entries (or "layout: {}"): replace the line.
		line := layoutKey.GetToken().Position.Line
		e.edits = append(e.edits, lineEdit{start: line, end: line, lines: append([]string{"layout:"}, added...)})
	default:
		lines := append([]string{"layout:"}, added...)
		if notes := keyOf(e.top, "notes"); notes != nil {
			e.insert(minLine(notes), lines...)
			return
		}
		e.insertAtEnd(lines...)
	}
}

// flowLayout is layout for a mapping in braces ({ a: { x: 1, y: 2 } }), whose entries
// share their lines: once a position changes, it is written with one line per entry.
func (e *editor) flowLayout(m *ast.MappingNode) {
	line := func(id string, p model.Point) string {
		return fmt.Sprintf("  %s: { x: %s, y: %s }", id, coord(p.X), coord(p.Y))
	}
	present, changed := map[string]bool{}, false
	lines := []string{"layout:"}
	for _, entry := range m.Values {
		id := entry.Key.GetToken().Value
		present[id] = true
		switch p, moved := e.edit.Move[id]; {
		case e.deleted[id]:
			changed = true
		case moved:
			changed = true
			lines = append(lines, line(id, p))
		default:
			lines = append(lines, "  "+id+": "+flowPoint(entry.Value))
		}
	}
	added := e.newPositions(present, line)
	if !changed && len(added) == 0 {
		return
	}
	if lines = append(lines, added...); len(lines) == 1 {
		lines = nil
	}
	e.edits = append(e.edits, lineEdit{start: keyOf(e.top, "layout").GetToken().Position.Line, end: maxLine(m), lines: lines})
}

// flowPoint writes the position of a step as it is in the file, on one line.
func flowPoint(n ast.Node) string {
	parts := make([]string, 0, 2)
	for _, kv := range entries(n) {
		parts = append(parts, kv.Key.GetToken().Value+": "+kv.Value.GetToken().Value)
	}
	return "{ " + strings.Join(parts, ", ") + " }"
}

// newPositions returns the lines of the moved steps that have no position yet (present).
func (e *editor) newPositions(present map[string]bool, line func(id string, p model.Point) string) []string {
	var added []string
	order := make([]string, 0, len(e.d.steps)+len(e.edit.Add))
	order = append(order, e.d.steps...) // in the order of the steps, for a readable file
	for _, a := range e.edit.Add {
		order = append(order, a.ID)
	}
	for _, r := range e.edit.Insert {
		order = append(order, r.ID)
	}
	for _, id := range order {
		if p, moved := e.edit.Move[id]; moved && !present[id] && !e.deleted[id] {
			added = append(added, line(id, p))
		}
	}
	return added
}

// appendItems appends block items (each given as its lines without "- ") to the list
// under key. A missing list is created before the first of the keys given in before,
// or at the end of the file.
func (e *editor) appendItems(key string, items [][]string, before ...string) error {
	entry := keyOf(e.top, key)
	var seq *ast.SequenceNode
	if entry != nil {
		seq, _ = entry.Value.(*ast.SequenceNode)
	}
	if seq != nil && len(seq.Values) > 0 {
		if seq.IsFlowStyle {
			return fmt.Errorf("the list %q is written in flow style ([…]); write it as a block list to edit it on the canvas", key)
		}
		first := minLine(seq.Values[0])
		indent := leadingSpace(e.lines[first-1])
		e.insert(maxLine(seq)+1, itemLines(indent, items)...)
		return nil
	}
	lines := append([]string{key + ":"}, itemLines("  ", items)...)
	if entry != nil {
		// "key:" without items (or "key: []"): replace the line.
		line := entry.GetToken().Position.Line
		if minLine(entry) != line || maxLine(entry) != line {
			return fmt.Errorf("the list %q cannot be edited on the canvas", key)
		}
		e.edits = append(e.edits, lineEdit{start: line, end: line, lines: lines})
		return nil
	}
	for _, k := range before {
		if next := keyOf(e.top, k); next != nil {
			e.insert(minLine(next), lines...)
			return nil
		}
	}
	e.insertAtEnd(lines...)
	return nil
}

func itemLines(indent string, items [][]string) []string {
	var out []string
	for _, item := range items {
		for i, l := range item {
			if l == "" {
				out = append(out, "")
				continue
			}
			prefix := indent + "  "
			if i == 0 {
				prefix = indent + "- "
			}
			out = append(out, prefix+l)
		}
	}
	return out
}

// flowLink writes a link in flow style: { from: a, to: b, when: failure }.
func flowLink(l linkItem) string {
	parts := []string{"from: " + l.From, "to: " + l.To}
	for _, f := range l.Fields {
		parts = append(parts, f[0]+": "+f[1])
	}
	return "{ " + strings.Join(parts, ", ") + " }"
}

// rewriteLink replaces a link item. A link on one line in flow style stays one line
// (with its comment); a block item is written in block style.
func (e *editor) rewriteLink(item ast.Node, l linkItem) error {
	start, end := minLine(item), maxLine(item)
	line := e.lines[start-1]
	indent := leadingSpace(line)
	if m, ok := item.(*ast.MappingNode); ok && m.IsFlowStyle && start == end && strings.HasPrefix(line[len(indent):], "- ") {
		comment := ""
		if i := strings.LastIndex(line, "}"); i >= 0 && strings.HasPrefix(strings.TrimSpace(line[i+1:]), "#") {
			comment = line[i+1:]
		}
		e.edits = append(e.edits, lineEdit{start: start, end: end, lines: []string{indent + "- " + flowLink(l) + comment}})
		return nil
	}
	if !strings.HasPrefix(line[len(indent):], "- ") {
		return errors.New("the link cannot be changed on the canvas; change it in the YAML file")
	}
	item2 := []string{"from: " + l.From, "to: " + l.To}
	for _, f := range l.Fields {
		item2 = append(item2, f[0]+": "+f[1])
	}
	e.edits = append(e.edits, lineEdit{start: start, end: end, lines: itemLines(indent, [][]string{item2})})
	return nil
}

// removeItem removes a list item that has lines of its own.
func (e *editor) removeItem(item ast.Node, what string) error {
	start := minLine(item)
	line := e.lines[start-1]
	if !strings.HasPrefix(line[len(leadingSpace(line)):], "- ") {
		return fmt.Errorf("the %s cannot be deleted on the canvas because it shares a line with others; change it in the YAML file", what)
	}
	e.remove(item)
	return nil
}
