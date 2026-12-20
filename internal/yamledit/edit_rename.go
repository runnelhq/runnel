package yamledit

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/goccy/go-yaml/ast"
)

// renameSpot is a place in a line with an id to rename.
type renameSpot struct {
	col  int
	from string
	to   string
}

// rename changes step ids in place: the id of the step, from/to of links and layout keys.
func (e *editor) rename() error {
	for line, ss := range e.renameSpots() {
		text, err := e.renameLine(line, ss)
		if err != nil {
			return err
		}
		e.edits = append(e.edits, lineEdit{start: line, end: line, lines: []string{text}})
	}
	return nil
}

// renameSpots returns the places of the renamed ids by line.
func (e *editor) renameSpots() map[int][]renameSpot {
	spots := map[int][]renameSpot{}
	add := func(n ast.Node, id string) {
		if n == nil {
			return
		}
		t := n.GetToken()
		if to, ok := e.edit.Rename[id]; ok && t != nil && t.Position != nil {
			spots[t.Position.Line] = append(spots[t.Position.Line], renameSpot{t.Position.Column, id, to})
		}
	}
	for i, item := range seqValues(valueOf(e.top, e.d.stepsKey)) {
		if i < len(e.d.steps) {
			add(valueOf(entries(item), "id"), e.d.steps[i])
		}
		// Fields that name other transforms (to, default, else …) follow the new ids.
		for _, s := range e.targetNodes(item) {
			add(s, s.Value)
		}
	}
	for i, item := range seqValues(valueOf(e.top, "links")) {
		if i < len(e.d.links) {
			add(valueOf(entries(item), "from"), e.d.links[i].From)
			add(valueOf(entries(item), "to"), e.d.links[i].To)
		}
	}
	for _, entry := range entries(valueOf(e.top, "layout")) {
		add(entry.Key, entry.Key.GetToken().Value)
	}
	return spots
}

// targetNodes returns the texts in the configuration of a step that name other steps.
func (e *editor) targetNodes(item ast.Node) []*ast.StringNode {
	if e.edit.Targets == nil {
		return nil
	}
	typ, ok := valueOf(entries(item), "type").(*ast.StringNode)
	if !ok {
		return nil
	}
	var out []*ast.StringNode
	for _, path := range e.edit.Targets(typ.Value) {
		for _, n := range nodesAt(valueOf(entries(item), "with"), path) {
			if s, ok := n.(*ast.StringNode); ok {
				out = append(out, s)
			}
		}
	}
	return out
}

// renameLine returns a line with the ids at its spots renamed.
func (e *editor) renameLine(line int, ss []renameSpot) (string, error) {
	// Right to left, so that the columns of the other spots stay valid.
	sort.Slice(ss, func(i, j int) bool { return ss[i].col > ss[j].col })
	text := []rune(e.lines[line-1])
	for _, s := range ss {
		at := s.col - 1
		if at < 0 || at >= len(text) {
			return "", fmt.Errorf("cannot rename %s %q: unexpected file content in line %d", e.d.noun, s.from, line)
		}
		old := s.from
		if q := text[at]; q == '"' || q == '\'' {
			old = string(q) + s.from + string(q)
		}
		if !strings.HasPrefix(string(text[at:]), old) {
			return "", fmt.Errorf("cannot rename %s %q: unexpected file content in line %d", e.d.noun, s.from, line)
		}
		text = slices.Concat(text[:at], []rune(s.to), text[at+len([]rune(old)):])
	}
	return string(text), nil
}
