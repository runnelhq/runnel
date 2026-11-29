package expr

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/expr-lang/expr/ast"
	"github.com/expr-lang/expr/conf"
	"github.com/expr-lang/expr/parser"
	"github.com/expr-lang/expr/vm"
)

// Trying a value outside of a run (E25a, expression editor): its value, the parts of its
// expressions with their values, and problems with their position.

// TryMemoryBudget is the memory budget of expr-lang for one evaluation: the same as in a
// run, so that trying an expression fails where the run would.
var TryMemoryBudget = conf.DefaultMemoryBudget

// Kinds of problems found by Try.
const (
	KindSyntax  = "syntax"
	KindRuntime = "runtime"
)

// Trial is the result of Try.
type Trial struct {
	// Value is the value of the text; Whole tells that the text is one expression, so
	// that the value keeps its type (otherwise it is a text).
	Value any
	Whole bool
	Parts []Part
	Err   *TrialError
}

// TrialError is a problem with the text.
type TrialError struct {
	Kind string
	Msg  string
	// Offset is the byte position of the problem in the text.
	Offset int
	// Empty is the path that was empty (nil) where a name was read from it, Keys the keys
	// of the map that lacked it and Suggestion the closest of them; empty if unknown.
	Empty      string
	Keys       []string
	Suggestion string
}

// Try evaluates the text s like a run would, with env as the context (roots are the
// names it may use): the value, the parts of its expressions (TryParts) and the first
// problem. A syntax error gives neither value nor parts.
func Try(s string, roots []string, env map[string]any) Trial {
	t, err := Compile(s, roots)
	if err != nil {
		e, _ := IsError(err)
		if e == nil {
			return Trial{Err: &TrialError{Kind: KindSyntax, Msg: err.Error()}}
		}
		off := e.At
		if off == 0 {
			off = e.Offset
		}
		return Trial{Err: &TrialError{Kind: KindSyntax, Msg: e.Msg, Offset: off}}
	}
	tr := Trial{Whole: t.whole}
	m := &vm.VM{MemoryBudget: TryMemoryBudget}
	var b strings.Builder
	for _, p := range t.parts {
		if p.prog == nil {
			b.WriteString(p.text)
			continue
		}
		v, err := run(p, env, m)
		if err != nil {
			tr.Err = runtimeError(p, err, env, t.roots)
			break
		}
		if t.whole {
			tr.Value = v
		} else {
			b.WriteString(Format(v))
		}
	}
	if !t.whole && tr.Err == nil {
		tr.Value = b.String()
	}
	tr.Parts = t.TryParts(env)
	return tr
}

// runtimeError describes an error of the evaluation of p, with the path that was empty
// and the keys of the map it was looked up in.
func runtimeError(p part, err error, env map[string]any, roots []string) *TrialError {
	e, ok := IsError(err)
	if !ok {
		return &TrialError{Kind: KindRuntime, Msg: err.Error(), Offset: p.start}
	}
	te := &TrialError{Kind: KindRuntime, Msg: e.Msg, Offset: p.start}
	if e.pos > 0 {
		te.Offset = p.start + runeOffset(p.code, e.pos-1)
	}
	name, ok := strings.CutPrefix(e.Msg, "cannot fetch ")
	if !ok {
		return te
	}
	name, _, _ = strings.Cut(name, " from ")
	tree, perr := parser.Parse(p.code)
	if perr != nil {
		return te
	}
	var found *missing
	ast.Walk(&tree.Node, &missingVisitor{roots: roots, env: env, found: &found})
	if found == nil {
		return te
	}
	te.Empty, te.Keys, te.Suggestion = found.path, found.keys, similarKey(found.key, found.keys)
	te.Offset = p.start + runeOffset(p.code, found.at)
	te.Msg = fmt.Sprintf("cannot read %s of nothing – %s is empty", name, found.path)
	return te
}

// maxKeys is the number of keys TrialError lists at most.
const maxKeys = 20

// missing is a name of a path that its map does not have (runtimeError).
type missing struct {
	path, key string
	keys      []string
	// at is the rune position of the name in the expression.
	at int
}

// missingVisitor finds the first path with fixed names with a name that is missing in its
// map or empty and is read from afterwards, e.g. results.fetch.output.custmer.name.
type missingVisitor struct {
	roots []string
	env   map[string]any
	found **missing
}

func (v *missingVisitor) Visit(node *ast.Node) {
	if *v.found != nil {
		return
	}
	m, ok := (*node).(*ast.MemberNode)
	if !ok {
		return
	}
	names, nodes := pathOf(m)
	if len(names) < 3 || !slices.Contains(v.roots, names[0]) {
		return
	}
	cur, ok := v.env[names[0]].(map[string]any)
	for i := 1; ok && i < len(names)-1; i++ {
		next, has := cur[names[i]]
		switch {
		case !has:
			keys := slices.Sorted(maps.Keys(cur))
			if len(keys) > maxKeys {
				keys = keys[:maxKeys]
			}
			*v.found = &missing{path: strings.Join(names[:i+1], "."), key: names[i], keys: keys, at: nodes[i].Location().From}
			return
		case next == nil: // there, but empty: the next name cannot be read
			*v.found = &missing{path: strings.Join(names[:i+1], "."), at: nodes[i+1].Location().From}
			return
		}
		cur, ok = next.(map[string]any)
	}
}

// pathOf returns the names of a path with fixed names, from the root (e.g. results,
// fetch, output), and the node of each name; nil if m is no such path.
func pathOf(m *ast.MemberNode) ([]string, []ast.Node) {
	var names []string
	var nodes []ast.Node
	var n ast.Node = m
	for {
		switch x := n.(type) {
		case *ast.ChainNode:
			n = x.Node
			continue
		case *ast.MemberNode:
			s, ok := x.Property.(*ast.StringNode)
			if !ok || x.Method {
				return nil, nil
			}
			names, nodes = append(names, s.Value), append(nodes, x.Property)
			n = x.Node
			continue
		case *ast.IdentifierNode:
			names, nodes = append(names, x.Value), append(nodes, x)
			slices.Reverse(names)
			slices.Reverse(nodes)
			return names, nodes
		}
		return nil, nil
	}
}

// similarKey returns the key closest to name, at most two edits away; empty if none.
func similarKey(name string, keys []string) string {
	if name == "" {
		return ""
	}
	best, dist := "", 3
	for _, k := range keys {
		if d := editDistance(strings.ToLower(name), strings.ToLower(k)); d < dist {
			best, dist = k, d
		}
	}
	return best
}

// TryParts evaluates the parts of the expressions of a value for the expression editor
// (E25a), at most MaxParts: in a text with expressions each {{ … }}; in each expression
// the operands of &&, || and ! (like Parts), the condition of ?: and the branch it
// chose, calls inside calls from the inside out, and the paths. The value itself is no
// part. A part that cannot be evaluated has Err set.
func (t *Template) TryParts(env map[string]any) []Part {
	f := &partFinder{t: t}
	for _, p := range t.parts {
		if p.prog == nil {
			continue
		}
		tree, err := parser.Parse(p.code)
		if err != nil {
			continue
		}
		if !t.whole {
			f.add(p.code, false, -1, false)
		}
		f.expression(tree.Node)
	}
	var out []Part
	var m vm.VM
	m.MemoryBudget = TryMemoryBudget
	values := make([]Part, len(f.subs))
	shown := make([]bool, len(f.subs))
	for i, sub := range f.subs {
		if sub.cond >= 0 {
			// A branch of ?: only when its condition was shown and chose it.
			if c, ok := values[sub.cond].Value.(bool); !shown[sub.cond] || !ok || values[sub.cond].Err != nil || c != sub.branch {
				continue
			}
		}
		values[i] = Part{Code: sub.code, Path: sub.path, Err: sub.err}
		if sub.err == nil {
			values[i].Value, values[i].Err = run(sub.part, env, &m)
		}
		shown[i] = true
		out = append(out, values[i])
	}
	return out
}

// partFinder collects the parts of the expressions of a template (TryParts).
type partFinder struct {
	t    *Template
	subs []tryPart
}

type tryPart struct {
	subPart
	// cond is the index of the condition of ?: whose branch this is (-1: none), branch
	// the value of the condition that chooses it.
	cond   int
	branch bool
}

// add compiles and adds a part; it returns its index (also of a part with the same code
// added before), -1 if it was not added. A part
// that does not compile alone (e.g. it uses # of a list function) is left out.
func (f *partFinder) add(code string, path bool, cond int, branch bool) int {
	if i := slices.IndexFunc(f.subs, func(s tryPart) bool { return s.code == code }); i >= 0 {
		return i
	}
	if len(f.subs) >= MaxParts {
		return -1
	}
	prog, err := compile(code, f.t.roots)
	if err != nil {
		return -1
	}
	f.subs = append(f.subs, tryPart{subPart: subPart{part: part{code: code, prog: prog}, path: path}, cond: cond, branch: branch})
	return len(f.subs) - 1
}

// expression adds the parts of one expression: its operands of &&, || and !, or, for
// an expression that is none of them, what is inside it.
func (f *partFinder) expression(n ast.Node) {
	ops := operands(n, nil)
	if len(ops) == 1 && ops[0] == n {
		f.inside(n, -1, false)
		return
	}
	for _, op := range ops {
		if isLiteral(op) {
			continue
		}
		f.add(op.String(), false, -1, false)
		f.inside(op, -1, false)
	}
}

// inside adds the parts inside n: for ?: the condition and both branches with what is
// inside them (TryParts keeps the chosen branch), calls inside n from the inside out and
// the paths. cond and branch tag the parts as those of a branch (see tryPart).
func (f *partFinder) inside(n ast.Node, cond int, branch bool) {
	if f.t.isPath(n) {
		return
	}
	if c, ok := n.(*ast.ConditionalNode); ok {
		i := f.add(c.Cond.String(), false, cond, branch)
		f.inside(c.Cond, cond, branch)
		if i < 0 {
			return
		}
		for k, exp := range []ast.Node{c.Exp1, c.Exp2} {
			if !isLiteral(exp) {
				f.add(exp.String(), false, i, k == 0)
				f.inside(exp, i, k == 0)
			}
		}
		return
	}
	var calls []ast.Node
	ast.Walk(&n, callCollector{root: n, out: &calls}) // after the calls inside them
	for _, c := range calls {
		f.add(c.String(), false, cond, branch)
	}
	for _, p := range f.t.paths(n) {
		f.add(p, true, cond, branch)
	}
}

// callCollector collects the calls in an expression except the expression itself.
type callCollector struct {
	root ast.Node
	out  *[]ast.Node
}

func (v callCollector) Visit(node *ast.Node) {
	switch (*node).(type) {
	case *ast.CallNode, *ast.BuiltinNode:
		if *node != v.root {
			*v.out = append(*v.out, *node)
		}
	}
}

// LineColumn returns the line and the column (in characters) of a byte position in s,
// both from 1.
func LineColumn(s string, offset int) (line, column int) {
	offset = min(max(offset, 0), len(s))
	before := s[:offset]
	line = strings.Count(before, "\n") + 1
	if i := strings.LastIndexByte(before, '\n'); i >= 0 {
		before = before[i+1:]
	}
	return line, len([]rune(before)) + 1
}
