package expr

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"unicode/utf8"

	exprlang "github.com/expr-lang/expr"
	"github.com/expr-lang/expr/ast"
	"github.com/expr-lang/expr/vm"
)

// The budget of one evaluation (ADR 0006, Nachtrag "Länge erzeugter Texte"). MaxText
// limits each text; the budget limits what one evaluation creates in total, so that a
// list function cannot repeat a large text again and again (map(1..1000, big + 'x')),
// and stops an evaluation whose context ends (the time of the editor's evaluation, a
// cancelled run). expr-lang has no state per evaluation that functions can reach, so the
// budget is a variable of the program: every program starts as let $budget = …; the
// value is set by run before the program runs (its slot in the variables of the virtual
// machine), and the calls of the functions with limits get it as first argument.

// MaxTotal is the most an evaluation may create in bytes: its texts (each at most
// MaxText) and the lists of split, keys and fromJSON, counted with entrySize per entry,
// and the entries of groupBy (groupSize). Four texts of the largest size fit; an expression that creates hundreds of
// them stops. With one evaluation per transform at a time, a pipeline needs at most
// this much per transform.
const MaxTotal = 64 << 20

// entrySize is what an entry of a list counts in the budget: a value with its type
// (16 bytes) and the header of a text.
const entrySize = 32

// groupSize is what an entry of groupBy counts: the entry in its group, the group and the
// key in the map take about 150 bytes.
const groupSize = 128

// maxEntries is the most entries == compares and min and max look at, and the most a
// result may have when it contains the same lists again and again (see checkValue).
const maxEntries = 10_000_000

// maxDepth is how deeply the lists and maps of a result may be nested (as JSON readers).
const maxDepth = 10_000

var (
	errTooMuch    = fmt.Errorf("the expression creates more than %d bytes of texts and lists", MaxTotal)
	errStopped    = errors.New("the evaluation was stopped: the run was cancelled or its time is up")
	errTooLarge   = fmt.Errorf("the values have more than %d entries (lists in lists) and cannot be compared", maxEntries)
	errValueLarge = fmt.Errorf("the result has more than %d entries (the same lists again and again)", maxEntries)
	errValueDeep  = fmt.Errorf("the result is nested more than %d levels deep", maxDepth)
)

// budget is the state of one evaluation. A nil budget has no total and never stops.
type budget struct {
	used int
	done <-chan struct{}
	ctx  context.Context
}

// stopped is errStopped with the error of the context (e.g. context.Canceled).
type stopped struct{ cause error }

func (stopped) Error() string   { return errStopped.Error() }
func (e stopped) Unwrap() error { return e.cause }

// state is what an evaluation needs: the virtual machine, the budget and $t, made once.
type state struct {
	vm   vm.VM
	b    budget
	tick func(...any) any
}

// ticker returns $t of the state (see budgetOptions).
func (s *state) ticker() func(...any) any {
	if s.tick == nil {
		b := &s.b
		s.tick = func(...any) any {
			if err := b.stop(); err != nil {
				panic(err)
			}
			return nil
		}
	}
	return s.tick
}

func (s *state) start(ctx context.Context) {
	s.b = budget{done: ctx.Done(), ctx: ctx}
}

// use counts n bytes that the evaluation creates.
func (b *budget) use(n int) error {
	if b == nil {
		return nil
	}
	if b.used += n; b.used > MaxTotal {
		return errTooMuch
	}
	return nil
}

// text counts a text the evaluation creates of n bytes.
func (b *budget) text(n int) error {
	if n > MaxText {
		return errTextTooLong
	}
	return b.use(n)
}

// stop returns an error once the context of the evaluation has ended.
func (b *budget) stop() error {
	if b == nil || b.done == nil {
		return nil
	}
	select {
	case <-b.done:
		return stopped{b.ctx.Err()}
	default:
		return nil
	}
}

const (
	budgetVar = "$b"
	tickVar   = "$t"
)

var budgetType = reflect.TypeFor[*budget]()

// limitedNames are the functions declared with limited; withBudget renames their calls.
var limitedNames = map[string]bool{}

// limited declares the function name with the types users see (the compiler checks the
// expression with them) and its twin "$name", which gets the budget as first argument;
// withBudget turns the calls of name into calls of the twin.
func limited(name string, f func(b *budget, p []any) (any, error), types ...any) []exprlang.Option {
	limitedNames[name] = true
	twin := make([]any, len(types))
	for i, t := range types {
		ft := reflect.TypeOf(t).Elem()
		in := append([]reflect.Type{budgetType}, slices.Collect(ft.Ins())...)
		twin[i] = reflect.New(reflect.FuncOf(in, slices.Collect(ft.Outs()), ft.IsVariadic())).Interface()
	}
	return []exprlang.Option{
		exprlang.Function(name, func(p ...any) (any, error) { return f(nil, p) }, types...),
		exprlang.Function("$"+name, func(p ...any) (any, error) {
			b, _ := p[0].(*budget)
			if err := b.stop(); err != nil {
				return nil, err
			}
			return f(b, p[1:])
		}, twin...),
	}
}

// unlimited declares a function like limited that needs no budget (it gets nil): the
// call stays as it is, without the cost of passing the budget on.
func unlimited(name string, f func(b *budget, p []any) (any, error), types ...any) []exprlang.Option {
	return []exprlang.Option{exprlang.Function(name, func(p ...any) (any, error) { return f(nil, p) }, types...)}
}

// budgetOptions are the functions that only withBudget calls. $budget and $ticker give
// the first two variables (see newProgram). $t, the second, is called in each round of a
// list function: it stops the evaluation when its context ends. As a variable of type
// func(...any) any it is called without arguments and without allocating (OpCallFast),
// unlike a function with the budget as argument, which costs about 40 ns per round.
// $group also counts the entry groupBy adds.
var budgetOptions = []exprlang.Option{
	exprlang.Function("$budget", func(...any) (any, error) { return nil, nil }, new(func() *budget)),
	exprlang.Function("$ticker", func(...any) (any, error) { return nil, nil }, new(func() func(...any) any)),
	exprlang.Function("$group", func(p ...any) (any, error) {
		b, _ := p[0].(*budget)
		if err := b.stop(); err != nil {
			return nil, err
		}
		return nil, b.use(groupSize)
	}, new(func(*budget) any)),
}

// withBudget makes the expression a let of the budget and passes it on: to the functions
// with limits and to $t in the conditions of list functions; it reports whether there is
// one.
func withBudget(root *ast.Node) bool {
	v := &budgetVisitor{}
	ast.Walk(root, v)
	if v.ticks {
		*root = &ast.VariableDeclaratorNode{Name: tickVar, Value: &ast.CallNode{Callee: &ast.IdentifierNode{Value: "$ticker"}}, Expr: *root}
	}
	*root = &ast.VariableDeclaratorNode{Name: budgetVar, Value: &ast.CallNode{Callee: &ast.IdentifierNode{Value: "$budget"}}, Expr: *root}
	return v.ticks
}

type budgetVisitor struct{ ticks bool }

func (v *budgetVisitor) Visit(node *ast.Node) {
	switch n := (*node).(type) {
	case *ast.CallNode:
		if id, ok := n.Callee.(*ast.IdentifierNode); ok && limitedNames[id.Value] {
			n.Callee = &ast.IdentifierNode{Value: "$" + id.Value}
			n.Arguments = append([]ast.Node{&ast.IdentifierNode{Value: budgetVar}}, n.Arguments...)
		}
	case *ast.BuiltinNode:
		for _, a := range n.Arguments {
			if p, ok := a.(*ast.PredicateNode); ok {
				call := &ast.CallNode{Callee: &ast.IdentifierNode{Value: tickVar}}
				if n.Name == "groupBy" {
					call = &ast.CallNode{Callee: &ast.IdentifierNode{Value: "$group"}, Arguments: []ast.Node{&ast.IdentifierNode{Value: budgetVar}}}
				} else {
					v.ticks = true
				}
				p.Node = &ast.SequenceNode{Nodes: []ast.Node{call, p.Node}}
			}
		}
	}
}

// program is a compiled expression; vars is the number of its variables, ticks tells
// that its second variable is $t.
type program struct {
	*vm.Program
	vars  int
	ticks bool
}

// newProgram makes the program keep the budget (and $t) that run puts into its first
// variables: it starts with $budget() (and $ticker()) and storing the results there,
// which becomes loading them.
func newProgram(p *vm.Program, ticks bool) (*program, error) {
	vars := int(reflect.ValueOf(p).Elem().FieldByName("variables").Int())
	n := 1
	if ticks {
		n = 2
	}
	if len(p.Bytecode) < 2*n || vars < n {
		return nil, errUnexpected
	}
	for i := range n {
		if p.Bytecode[2*i] != vm.OpCall0 || p.Bytecode[2*i+1] != vm.OpStore || p.Arguments[2*i+1] != i {
			return nil, errUnexpected
		}
		p.Bytecode[2*i], p.Arguments[2*i] = vm.OpLoadVar, i
	}
	return &program{Program: p, vars: vars, ticks: ticks}, nil
}

// errUnexpected is the error when a new version of expr-lang compiles differently.
var errUnexpected = errors.New("internal error: unexpected program")

// checkValue returns an error for a result that contains the same lists or maps so often
// that it has more than maxEntries entries (e.g. reduce(1..40, [#acc, #acc], 1)), or that
// is nested more than maxDepth levels: whoever uses the value would walk it without end.
// Values that are not nested cost nothing; a large list from the data is walked once.
func checkValue(v any) error {
	switch v.(type) {
	case []any, map[string]any:
		n := 0
		return walk(v, 0, &n)
	}
	return nil
}

func walk(v any, depth int, n *int) error {
	if depth > maxDepth {
		return errValueDeep
	}
	switch v := v.(type) {
	case []any:
		if *n += len(v); *n > maxEntries {
			return errValueLarge
		}
		for _, e := range v {
			if err := walk(e, depth+1, n); err != nil {
				return err
			}
		}
	case map[string]any:
		if *n += len(v); *n > maxEntries {
			return errValueLarge
		}
		for _, e := range v {
			if err := walk(e, depth+1, n); err != nil {
				return err
			}
		}
	}
	return nil
}

// countEntries counts the entries of lists in lists, at most limit+1.
func countEntries(v any, limit int) int {
	n := 0
	var count func(v any)
	count = func(v any) {
		if l, ok := v.([]any); ok {
			for _, e := range l {
				if n++; n > limit {
					return
				}
				count(e)
			}
		}
	}
	count(v)
	return n
}

// brief writes a value for an error message, shortened to about 100 bytes: a message
// must not repeat a large text or walk a large list.
func brief(v any) string {
	s, ok := v.(string)
	if !ok {
		if textSize(v, 0, false, 0, 200) > 200 {
			switch v.(type) {
			case []any, []string:
				return "a list"
			case map[string]any:
				return "a map"
			}
		}
		s = Format(v)
	}
	if len(s) > 100 {
		i := 100
		for i > 0 && !utf8.RuneStart(s[i]) {
			i--
		}
		s = s[:i] + "…"
	}
	return s
}
