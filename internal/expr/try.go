package expr

import (
	"context"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode"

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
	return TryContext(context.Background(), s, roots, env)
}

// TryContext is Try that stops soon after ctx has ended: the evaluation and the parts
// share the budget (MaxTotal) and end with an error.
func TryContext(ctx context.Context, s string, roots []string, env map[string]any) Trial {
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
	st := &state{vm: vm.VM{MemoryBudget: TryMemoryBudget}}
	st.start(ctx)
	var b strings.Builder
	for _, p := range t.parts {
		if p.prog == nil {
			b.WriteString(p.text)
			continue
		}
		v, err := run(p, env, st)
		if err == nil && !t.whole {
			var text string
			if text, err = formatText(v); err == nil {
				err = st.b.text(b.Len() + len(text))
			}
			if err != nil {
				err = &Error{Code: p.code, Msg: err.Error()}
			}
			b.WriteString(text)
		}
		if err != nil {
			tr.Err = runtimeError(p, err, env, t.roots)
			break
		}
		if t.whole {
			tr.Value = v
		}
	}
	if !t.whole && tr.Err == nil {
		tr.Value = b.String()
	}
	tr.Parts = t.tryParts(env, st)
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
	name, fetch := strings.CutPrefix(e.Msg, "cannot fetch ")
	if !fetch && !strings.HasPrefix(e.Msg, "index out of range") {
		return te
	}
	name, _, _ = strings.Cut(name, " from ")
	tree, perr := parser.Parse(p.code)
	if perr != nil {
		return te
	}
	var found *missing
	ast.Walk(&tree.Node, &missingVisitor{roots: roots, env: env, outside: !fetch, found: &found})
	if found == nil {
		return te
	}
	te.Offset = p.start + runeOffset(p.code, found.at)
	if !fetch {
		te.Msg = fmt.Sprintf("%s has %s, [%s] is outside", found.path, entries(found.size), found.key)
		return te
	}
	te.Empty, te.Keys, te.Suggestion = found.path, found.keys, similarKey(found.key, found.keys)
	te.Msg = fmt.Sprintf("cannot read %s of nothing – %s is empty", name, found.path)
	return te
}

// entries tells the number of entries of a list.
func entries(n int) string {
	switch n {
	case 0:
		return "no entries"
	case 1:
		return "1 entry"
	}
	return strconv.Itoa(n) + " entries"
}

// maxKeys is the number of keys TrialError lists at most.
const maxKeys = 20

// missing is a part of a path that its map or list does not have (runtimeError).
type missing struct {
	path, key string
	keys      []string
	// size is the length of the list an index is outside of.
	size int
	// at is the rune position of the part in the expression.
	at int
}

// missingVisitor finds the first path with fixed names and indexes with a name that is
// missing in its map or empty and is read from afterwards, e.g.
// results.fetch.output.items[0].custmer.name, or (outside) with an index outside of its
// list.
type missingVisitor struct {
	roots   []string
	env     map[string]any
	outside bool
	found   **missing
}

func (v *missingVisitor) Visit(node *ast.Node) {
	if *v.found != nil {
		return
	}
	m, ok := (*node).(*ast.MemberNode)
	if !ok {
		return
	}
	steps := v.pathOf(m)
	if len(steps) < 2 {
		return
	}
	cur := v.env[steps[0].key]
	for i := 1; i < len(steps); i++ {
		s, last := steps[i], i == len(steps)-1
		next, f, ok := s.from(cur)
		switch {
		case !ok:
			return
		case f == notInMap:
			if !last && !v.outside {
				keys := slices.Sorted(maps.Keys(cur.(map[string]any)))
				if len(keys) > maxKeys {
					keys = keys[:maxKeys]
				}
				*v.found = &missing{path: joinPath(steps[:i+1]), key: s.key, keys: keys, at: s.node.Location().From}
			}
			return
		case f == outsideList:
			if v.outside {
				*v.found = &missing{path: joinPath(steps[:i]), key: s.text, size: len(cur.([]any)), at: s.node.Location().From}
			}
			return
		case next == nil && !last: // there, but empty: the next part cannot be read
			if !v.outside {
				*v.found = &missing{path: joinPath(steps[:i+1]), at: steps[i+1].node.Location().From}
			}
			return
		}
		cur = next
	}
}

// step is a part of a path: a name (key) or an index of a list, with its node and, for
// an index, its text as written.
type step struct {
	key   string
	index *int
	text  string
	node  ast.Node
}

// Why step.from found no value.
const (
	there = iota
	notInMap
	outsideList
)

// from returns the value of s in cur (a map or a list) and whether it is there; ok is
// false if s does not fit cur.
func (s step) from(cur any) (next any, f int, ok bool) {
	switch c := cur.(type) {
	case map[string]any:
		if s.index != nil {
			return nil, there, false
		}
		next, has := c[s.key]
		if !has {
			return nil, notInMap, true
		}
		return next, there, true
	case []any:
		if s.index == nil {
			return nil, there, false
		}
		n := *s.index
		if n < 0 {
			n += len(c)
		}
		if n < 0 || n >= len(c) {
			return nil, outsideList, true
		}
		return c[n], there, true
	}
	return nil, there, false
}

// pathOf returns the parts of a path with fixed names and indexes from a root (e.g.
// results, fetch, output, items, [0]); nil if m is no such path.
func (v *missingVisitor) pathOf(m ast.Node) []step {
	var steps []step
	n := m
	for {
		switch x := n.(type) {
		case *ast.ChainNode:
			n = x.Node
			continue
		case *ast.MemberNode:
			s, ok := v.property(x.Property)
			if !ok || x.Method {
				return nil
			}
			steps = append(steps, s)
			n = x.Node
			continue
		case *ast.IdentifierNode:
			if !slices.Contains(v.roots, x.Value) {
				return nil
			}
			steps = append(steps, step{key: x.Value, node: x})
			slices.Reverse(steps)
			return steps
		}
		return nil
	}
}

// property returns the step of a property: a name, a whole number (also negative) or a
// path (e.g. a variable) whose value is one of them.
func (v *missingVisitor) property(p ast.Node) (step, bool) {
	index := func(n int) (step, bool) { return step{index: &n, text: p.String(), node: p}, true }
	switch x := p.(type) {
	case *ast.StringNode:
		return step{key: x.Value, node: p}, true
	case *ast.IntegerNode:
		return index(x.Value)
	case *ast.UnaryNode:
		if i, ok := x.Node.(*ast.IntegerNode); ok && x.Operator == "-" {
			return index(-i.Value)
		}
	case *ast.IdentifierNode, *ast.MemberNode, *ast.ChainNode:
		switch k := v.value(p).(type) {
		case string:
			return step{key: k, node: p}, true
		case int:
			return index(k)
		case float64:
			if k == math.Trunc(k) && math.Abs(k) < 1<<31 {
				return index(int(k))
			}
		}
	}
	return step{}, false
}

// value returns the value of a path, nil if it is not there.
func (v *missingVisitor) value(p ast.Node) any {
	steps := v.pathOf(p)
	if len(steps) == 0 {
		return nil
	}
	cur := v.env[steps[0].key]
	for _, s := range steps[1:] {
		next, f, ok := s.from(cur)
		if !ok || f != there {
			return nil
		}
		cur = next
	}
	return cur
}

// joinPath writes the parts of a path as in an expression, e.g. results.fetch.items[0].
func joinPath(steps []step) string {
	var b strings.Builder
	for i, s := range steps {
		switch {
		case s.index != nil:
			b.WriteString("[" + s.text + "]")
		case i == 0:
			b.WriteString(s.key)
		case isName(s.key):
			b.WriteString("." + s.key)
		default:
			b.WriteString("[" + strconv.Quote(s.key) + "]")
		}
	}
	return b.String()
}

// isName tells whether s can be written after a dot in a path.
func isName(s string) bool {
	for i, r := range s {
		if r != '_' && !unicode.IsLetter(r) && (i == 0 || !unicode.IsDigit(r)) {
			return false
		}
	}
	return s != ""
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
	s := &state{vm: vm.VM{MemoryBudget: TryMemoryBudget}}
	s.start(context.Background())
	return t.tryParts(env, s)
}

func (t *Template) tryParts(env map[string]any, s *state) []Part {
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
			values[i].Value, values[i].Err = run(sub.part, env, s)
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
