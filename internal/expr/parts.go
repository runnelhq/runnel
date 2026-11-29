package expr

import (
	"slices"
	"strings"

	"github.com/expr-lang/expr/ast"
	"github.com/expr-lang/expr/parser"
	"github.com/expr-lang/expr/vm"
)

// MaxParts is the number of parts Parts returns at most.
const MaxParts = 10

// Part is a part of a condition with its value in one evaluation (E23d1): an operand
// of &&, || or ! at the top level, or a path used in it (result.output.count).
type Part struct {
	// Code is the text of the part, written by the parser (spaces may differ).
	Code string
	// Path is set for a path in the operand before it.
	Path  bool
	Value any
	// Err is set when the part could not be evaluated; Value is nil then.
	Err error
}

// Parts evaluates the parts of a template that is one expression, e.g. a condition of a
// link, with the values of its evaluation: the operands of &&, || and ! at the top level
// (literals left out) and the paths in them, at most MaxParts. An operand that is a path
// has no paths of its own. A part that cannot be evaluated has Err set; the others are
// still evaluated. Nil if the template is no single expression.
func (t *Template) Parts(env map[string]any) []Part {
	t.partsOnce.Do(t.findParts)
	if len(t.subs) == 0 {
		return nil
	}
	out := make([]Part, len(t.subs))
	var m vm.VM
	for i, sub := range t.subs {
		out[i] = Part{Code: sub.code, Path: sub.path, Err: sub.err}
		if sub.err == nil {
			out[i].Value, out[i].Err = run(sub.part, env, &m)
		}
	}
	return out
}

// subPart is a part of a condition, compiled once (see Parts).
type subPart struct {
	part
	path bool
	err  error
}

// findParts finds and compiles the parts of the template, once.
func (t *Template) findParts() {
	if !t.whole {
		return
	}
	tree, err := parser.Parse(t.parts[0].code)
	if err != nil {
		return
	}
	add := func(code string, path bool) {
		sub := subPart{part: part{code: code}, path: path}
		if sub.prog, err = compile(code, t.roots); err != nil {
			sub.err = &Error{Code: code, Msg: cleanError(err)}
		}
		t.subs = append(t.subs, sub)
	}
	for _, op := range operands(tree.Node, nil) {
		if isLiteral(op) {
			continue
		}
		if len(t.subs) >= MaxParts {
			break
		}
		add(op.String(), false)
		if t.isPath(op) {
			continue
		}
		for _, p := range t.paths(op) {
			if len(t.subs) >= MaxParts {
				break
			}
			add(p, true)
		}
	}
}

// operands returns the operands of &&, || and ! of n, from left to right; n itself if
// it is none of them.
func operands(n ast.Node, out []ast.Node) []ast.Node {
	switch n := n.(type) {
	case *ast.BinaryNode:
		switch n.Operator {
		case "&&", "||", "and", "or":
			return operands(n.Right, operands(n.Left, out))
		}
	case *ast.UnaryNode:
		switch n.Operator {
		case "!", "not":
			return operands(n.Node, out)
		}
	}
	return append(out, n)
}

func isLiteral(n ast.Node) bool {
	switch n.(type) {
	case *ast.NilNode, *ast.BoolNode, *ast.IntegerNode, *ast.FloatNode, *ast.StringNode, *ast.ConstantNode:
		return true
	}
	return false
}

// isPath reports whether n reads a member of a root with fixed names, e.g.
// result.output.count or results["fetch"].output.
func (t *Template) isPath(n ast.Node) bool {
	if c, ok := n.(*ast.ChainNode); ok {
		n = c.Node
	}
	m, ok := n.(*ast.MemberNode)
	if !ok || m.Method {
		return false
	}
	switch m.Property.(type) {
	case *ast.StringNode, *ast.IntegerNode:
	default:
		return false
	}
	if id, ok := m.Node.(*ast.IdentifierNode); ok {
		return slices.Contains(t.roots, id.Value)
	}
	return t.isPath(m.Node)
}

// paths returns the longest paths in n in the order of appearance, without duplicates.
func (t *Template) paths(n ast.Node) []string {
	var all []string
	ast.Walk(&n, pathVisitor{t: t, out: &all})
	var out []string
	for _, p := range all {
		if slices.Contains(out, p) || slices.ContainsFunc(all, func(q string) bool { return isPrefix(p, q) }) {
			continue
		}
		out = append(out, p)
	}
	return out
}

// isPrefix reports whether path p is the beginning of the longer path q.
func isPrefix(p, q string) bool {
	if len(q) <= len(p) || !strings.HasPrefix(q, p) {
		return false
	}
	switch q[len(p)] {
	case '.', '[', '?':
		return true
	}
	return false
}

type pathVisitor struct {
	t   *Template
	out *[]string
}

func (v pathVisitor) Visit(node *ast.Node) {
	if v.t.isPath(*node) {
		*v.out = append(*v.out, (*node).String())
	}
}
