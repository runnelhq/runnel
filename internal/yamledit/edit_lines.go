package yamledit

import (
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/goccy/go-yaml/ast"
)

// nodesAt returns the nodes at a path in a mapping, e.g. [cases * to]; "*" stands for
// every item of a list.
func nodesAt(n ast.Node, path []string) []ast.Node {
	if n == nil {
		return nil
	}
	if len(path) == 0 {
		return []ast.Node{n}
	}
	if path[0] == "*" {
		var out []ast.Node
		for _, item := range seqValues(n) {
			out = append(out, nodesAt(item, path[1:])...)
		}
		return out
	}
	return nodesAt(valueOf(entries(n), path[0]), path[1:])
}

func seqValues(n ast.Node) []ast.Node {
	if seq, ok := n.(*ast.SequenceNode); ok {
		return seq.Values
	}
	return nil
}

func leadingSpace(s string) string {
	return s[:len(s)-len(strings.TrimLeft(s, " \t"))]
}

func (e *editor) remove(n ast.Node) {
	e.edits = append(e.edits, lineEdit{start: minLine(n), end: maxLine(n)})
}

func (e *editor) replace(n ast.Node, lines ...string) {
	e.edits = append(e.edits, lineEdit{start: minLine(n), end: maxLine(n), lines: lines})
}

func (e *editor) insert(before int, lines ...string) {
	e.edits = append(e.edits, lineEdit{start: before, end: before - 1, lines: lines})
}

func (e *editor) insertAtEnd(lines ...string) {
	e.insert(len(e.lines)+1, lines...)
	e.atEnd = true
}

// lineEdit replaces the lines start..end (1-based, inclusive) with lines; end < start inserts before start.
type lineEdit struct {
	start, end int
	lines      []string
}

// applyLineEdits applies the edits from the bottom up. Insertions at the same line end
// up in the order they were added.
func applyLineEdits(lines []string, edits []lineEdit) []string {
	order := make([]int, len(edits))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(i, j int) bool {
		a, b := edits[order[i]], edits[order[j]]
		if a.start != b.start {
			return a.start > b.start
		}
		return order[i] > order[j]
	})
	for _, i := range order {
		e := edits[i]
		lines = slices.Replace(lines, e.start-1, e.end, e.lines...)
	}
	return lines
}

func coord(v float64) string {
	if v == float64(int64(v)) {
		return strconv.FormatInt(int64(v), 10)
	}
	return strconv.FormatFloat(v, 'f', -1, 64)
}

// entries returns the key/value pairs of a mapping node (a mapping with one key is
// represented by a single MappingValueNode).
func entries(n ast.Node) []*ast.MappingValueNode {
	switch n := n.(type) {
	case *ast.MappingNode:
		return n.Values
	case *ast.MappingValueNode:
		return []*ast.MappingValueNode{n}
	}
	return nil
}

func keyOf(es []*ast.MappingValueNode, key string) *ast.MappingValueNode {
	for _, e := range es {
		if t := e.Key.GetToken(); t != nil && t.Value == key {
			return e
		}
	}
	return nil
}

func valueOf(es []*ast.MappingValueNode, key string) ast.Node {
	if e := keyOf(es, key); e != nil {
		return e.Value
	}
	return nil
}

// lineRange collects the first and last line of the tokens of a node.
type lineRange struct{ min, max int }

func (r *lineRange) Visit(n ast.Node) ast.Visitor {
	if n == nil {
		return nil
	}
	if t := n.GetToken(); t != nil && t.Position != nil {
		line := t.Position.Line
		if r.min == 0 || line < r.min {
			r.min = line
		}
		end := line
		if lit, ok := n.(*ast.LiteralNode); ok && lit.Value != nil {
			end += strings.Count(strings.TrimSuffix(lit.Value.Value, "\n"), "\n") + 1
		}
		r.max = max(r.max, end)
	}
	return r
}

func nodeLines(n ast.Node) lineRange {
	var r lineRange
	ast.Walk(&r, n)
	return r
}

func minLine(n ast.Node) int { return nodeLines(n).min }
func maxLine(n ast.Node) int { return nodeLines(n).max }
