// Package expr evaluates {{ … }} expressions in workflow values (ADR 0006) with
// expr-lang. A value that consists of exactly one expression keeps the type of its
// result (number, date, list …); expressions inside a text are inserted as text.
// Expressions are compiled once, when a file is loaded, so that syntax errors are
// reported by "runnel validate" and in the editor, not only during a run.
package expr

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	exprlang "github.com/expr-lang/expr"
	"github.com/expr-lang/expr/ast"
	"github.com/expr-lang/expr/file"
	"github.com/expr-lang/expr/parser"
	"github.com/expr-lang/expr/types"
	"github.com/shopspring/decimal"

	"github.com/runnelhq/runnel/internal/record"
)

// MaxLength is the longest expression accepted (between the braces).
const MaxLength = 4096

// maxNodes limits the size of a compiled expression.
const maxNodes = 2000

// WorkflowRoots are the names a workflow expression can refer to (ADR 0006).
var WorkflowRoots = []string{"vars", "params", "env", "run", "result", "results", "request", "trigger"}

// ActionRoots are the names an expression in the configuration (with, forEach) of a
// workflow action can refer to: the workflow names and action, the id and type of the
// action itself (S78). Link conditions, parameter defaults and outputs have no action.
var ActionRoots = append(append([]string(nil), WorkflowRoots...), "action")

// RowRoots are the names an expression in the configuration of a workflow action with
// forEach can refer to: the names of ActionRoots and row, the current entry (S24b).
var RowRoots = append(append([]string(nil), ActionRoots...), "row")

// CompositeRoots are the names an expression in a composite action can refer to (ADR
// 0034): with, the fields of the call, the outer run and the results of the inner
// actions; no vars, params, env or request.
var CompositeRoots = []string{"with", "run", "result", "results"}

// CompositeActionRoots are CompositeRoots with action, for the configuration of an inner action.
var CompositeActionRoots = append(append([]string(nil), CompositeRoots...), "action")

// CompositeRowRoots are CompositeActionRoots with row, for an inner action with forEach.
var CompositeRowRoots = append(append([]string(nil), CompositeActionRoots...), "row")

// TransformRoots are the names an expression in the configuration of a pipeline
// transform evaluated once per run can refer to (core.constant): vars, params, env, run
// trigger (the run or mail that started it, ADR 0035, 0037) and transform, the id and
// type of the transform itself (S78).
var TransformRoots = []string{"vars", "params", "env", "run", "trigger", "transform"}

// ConnectionRoot is the name of the connection of an action in its configuration (S95):
// only in http.request with an m365 connection, not in the field connection itself.
const ConnectionRoot = "connection"

// ValuesRoot is the name of the values above in with.values of core.set (S133a): only
// there, where the action evaluates them in order (action.ExecContext.Eval).
const ValuesRoot = "values"

// TriggerParamRoots are the names an expression in the params of an after or mail trigger
// can refer to (ADR 0035, 0037): trigger, the run or mail that started it.
var TriggerParamRoots = []string{"trigger"}

// NameRoots are the names an expression in a field that names a field of the records can
// refer to (S83), e.g. name of core.calculate: values that are fixed before the run, so
// that the fields of every link are known when the pipeline starts.
var NameRoots = []string{"vars", "params", "env"}

// RecordRoots are the names an expression evaluated per record of a pipeline can refer
// to, e.g. the condition of core.filter (ADR 0006): record and TransformRoots.
var RecordRoots = append([]string{"record"}, TransformRoots...)

// Template is a text with {{ … }} expressions, compiled.
type Template struct {
	parts []part
	// whole is set when the value consists of exactly one expression.
	whole bool
	// roots are the names the expressions may use (Parts compiles its parts with them).
	roots []string
	// subs are the parts of a condition (Parts), found once.
	partsOnce sync.Once
	subs      []subPart
}

type part struct {
	text string
	prog *program
	code string
	// start is the byte position of code in the value.
	start int
}

// Error is a problem with an expression; Offset is the byte position of its "{{" in the value.
type Error struct {
	Offset int
	Code   string
	Msg    string
	// At is the byte position of the problem in the value when Compile found it (the
	// start of the expression if the problem has no place in it); 0 if unknown (E25a).
	At int
	// pos is the position of the problem in Code: the index of the rune plus one; 0 if
	// unknown.
	pos int
	// err is the error of the evaluation, e.g. context.Canceled when it was stopped.
	err error
}

func (e *Error) Unwrap() error { return e.err }

func (e *Error) Error() string {
	return fmt.Sprintf("expression {{ %s }}: %s", e.Code, e.Msg)
}

// Contains reports whether s contains the start of an expression.
func Contains(s string) bool {
	return strings.Contains(s, "{{")
}

// Compile parses the expressions of s. roots are the names an expression may use
// (e.g. WorkflowRoots); any other name is an error.
func Compile(s string, roots []string) (*Template, error) {
	t := &Template{roots: roots}
	rest := s
	offset := 0
	for {
		i := strings.Index(rest, "{{")
		if i < 0 {
			if rest != "" {
				t.parts = append(t.parts, part{text: rest})
			}
			break
		}
		if i > 0 {
			t.parts = append(t.parts, part{text: rest[:i]})
		}
		end := strings.Index(rest[i+2:], "}}")
		if end < 0 {
			return nil, &Error{Offset: offset + i, Code: strings.TrimSpace(rest[i+2:]), Msg: `missing closing "}}"`}
		}
		raw := rest[i+2 : i+2+end]
		code := strings.TrimSpace(raw)
		start := offset + i + 2 + len(raw) - len(strings.TrimLeftFunc(raw, unicode.IsSpace))
		if code == "" {
			return nil, &Error{Offset: offset + i, Msg: "the expression is empty"}
		}
		if len(code) > MaxLength {
			return nil, &Error{Offset: offset + i, Code: code[:40] + "…", Msg: fmt.Sprintf("the expression is longer than %d characters", MaxLength)}
		}
		prog, err := compile(code, roots)
		if err != nil {
			e := &Error{Offset: offset + i, Code: code, Msg: cleanError(err), pos: errorPos(err), At: start}
			if e.pos > 0 {
				e.At += runeOffset(code, e.pos-1)
			}
			return nil, e
		}
		t.parts = append(t.parts, part{prog: prog, code: code, start: start})
		next := i + 2 + end + 2
		offset += next
		rest = rest[next:]
	}
	// A value that is one expression (apart from surrounding spaces) keeps the result's type.
	var progs []part
	blank := true
	for _, p := range t.parts {
		if p.prog != nil {
			progs = append(progs, p)
		} else if strings.TrimSpace(p.text) != "" {
			blank = false
		}
	}
	if len(progs) == 1 && blank {
		t.parts, t.whole = progs, true
	}
	return t, nil
}

var varRef = regexp.MustCompile(`\$\{[^}]*\}`)

// Check compiles the expressions of s as they will be after ${…} references have been
// resolved (ADR 0006). A reference outside quotes can only stand for a number or a
// boolean, inside quotes it is text; the check uses 0, which fits both.
func Check(s string, roots []string) error {
	_, err := Compile(varRef.ReplaceAllString(s, "0"), roots)
	return err
}

// programs caches compiled expressions by code and roots (S38b2): the same workflow
// runs again and again, e.g. for each request to an http trigger. Programs can be run
// by several goroutines at once. The cache is cleared when it is full.
var programs = struct {
	sync.Mutex
	m map[string]*program
}{m: map[string]*program{}}

// maxPrograms is the number of compiled expressions kept.
const maxPrograms = 4096

func compile(code string, roots []string) (*program, error) {
	key := code + "\x00" + strings.Join(roots, ",")
	programs.Lock()
	prog := programs.m[key]
	programs.Unlock()
	if prog != nil {
		return prog, nil
	}
	prog, err := compileProgram(code, roots)
	if err != nil {
		return nil, err
	}
	programs.Lock()
	if len(programs.m) >= maxPrograms {
		clear(programs.m)
	}
	programs.m[key] = prog
	programs.Unlock()
	return prog, nil
}

// compileProgram compiles like exprlang.Compile, and then passes the budget on
// (withBudget), once the expression has been checked with the types users see.
func compileProgram(code string, roots []string) (*program, error) {
	// The roots are maps with any keys; row (forEach) can be any value: a number, a
	// text or an object.
	env := make(types.Map, len(roots))
	for _, r := range roots {
		env[r] = types.TypeOf(map[string]any{})
	}
	// row (a record) and value (an expected value in a test) may hold
	// anything, not only a map.
	for _, r := range []string{"row", "value"} {
		if _, ok := env[r]; ok {
			env[r] = types.Any
		}
	}
	if err := checkCalls(code); err != nil {
		return nil, err
	}
	opts := append([]exprlang.Option{exprlang.Env(env), exprlang.MaxNodes(maxNodes)}, builtinOptions...)
	opts = append(opts, functions...)
	opts = append(opts, textFunctions...)
	opts = append(opts, operators...)
	opts = append(opts, textLimits...)
	opts = append(opts, budgetOptions...)
	prog, ticks, err := compileTree(code, opts, withBudget)
	if err != nil {
		return nil, err
	}
	return newProgram(prog, ticks)
}

// Static reports whether the template has no expressions.
func (t *Template) Static() bool {
	for _, p := range t.parts {
		if p.prog != nil {
			return false
		}
	}
	return true
}

// IsText reports whether the template joins text and expressions, so that its result is
// always a text (see Eval).
func (t *Template) IsText() bool {
	return !t.whole && !t.Static()
}

// fieldRef is an expression that only names a member, e.g. record.amount.
var fieldRef = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*)\.([A-Za-z_][A-Za-z0-9_]*)$`)

// Member returns the name of the member when the template is exactly one expression that
// names a member of root and nothing else, e.g. "amount" for {{ record.amount }}.
func (t *Template) Member(root string) (string, bool) {
	if !t.whole || len(t.parts) != 1 {
		return "", false
	}
	m := fieldRef.FindStringSubmatch(t.parts[0].code)
	if m == nil || m[1] != root {
		return "", false
	}
	return m[2], true
}

// Eval evaluates the template. A value that consists of one expression returns the
// result with its type; otherwise the parts are joined as text (see Format). The
// evaluation stops soon after ctx has ended (with an error).
func (t *Template) Eval(ctx context.Context, env map[string]any) (any, error) {
	s := new(state)
	s.start(ctx)
	return t.eval(env, s)
}

// eval evaluates the template with the virtual machine and budget of s.
func (t *Template) eval(env map[string]any, s *state) (any, error) {
	if t.whole {
		return run(t.parts[0], env, s)
	}
	return t.join(env, s, func(_ string, v any) (string, error) { return formatText(v) })
}

// join joins the texts of the template and the results of its expressions, written by
// text; before is the text so far.
func (t *Template) join(env map[string]any, s *state, text func(before string, v any) (string, error)) (string, error) {
	var b strings.Builder
	for _, p := range t.parts {
		if p.prog == nil {
			b.WriteString(p.text)
			continue
		}
		v, err := run(p, env, s)
		if err != nil {
			return "", err
		}
		x, err := text(b.String(), v)
		if err == nil {
			err = s.b.text(b.Len() + len(x))
		}
		if err != nil {
			return "", &Error{Code: p.code, Msg: err.Error(), err: err}
		}
		b.WriteString(x)
	}
	return b.String(), nil
}

// EvalBool evaluates a condition (e.g. of a link); the result must be true or false.
// The evaluation stops soon after ctx has ended (with an error).
func (t *Template) EvalBool(ctx context.Context, env map[string]any) (bool, error) {
	s := new(state)
	s.start(ctx)
	return t.evalBool(env, s)
}

func (t *Template) evalBool(env map[string]any, s *state) (bool, error) {
	v, err := t.eval(env, s)
	if err != nil {
		return false, err
	}
	b, ok := v.(bool)
	if !ok {
		return false, fmt.Errorf("expression {{ %s }}: the result must be true or false, got %s", t.code(), brief(v))
	}
	return b, nil
}

func (t *Template) code() string {
	for _, p := range t.parts {
		if p.prog != nil {
			return p.code
		}
	}
	return ""
}

// Evaluator evaluates a template again and again with one virtual machine, e.g. once
// per record, which saves allocations per evaluation. It is not safe for concurrent use.
type Evaluator struct {
	t *Template
	s state
}

// Evaluator returns an evaluator of the template.
func (t *Template) Evaluator() *Evaluator { return &Evaluator{t: t} }

// Eval is Template.Eval with the evaluator's virtual machine.
func (e *Evaluator) Eval(ctx context.Context, env map[string]any) (any, error) {
	e.s.start(ctx)
	return e.t.eval(env, &e.s)
}

// Join evaluates the template to a text in which the result of each expression is written
// by text, e.g. encoded for an address; before is the text so far.
func (e *Evaluator) Join(ctx context.Context, env map[string]any, text func(before string, v any) (string, error)) (string, error) {
	e.s.start(ctx)
	return e.t.join(env, &e.s, text)
}

// EvalBool is Template.EvalBool with the evaluator's virtual machine.
func (e *Evaluator) EvalBool(ctx context.Context, env map[string]any) (bool, error) {
	e.s.start(ctx)
	return e.t.evalBool(env, &e.s)
}

// run runs the program of p with the virtual machine and budget of s; the budget is the
// first variable of the program (see newProgram).
func run(p part, env map[string]any, s *state) (any, error) {
	vars := presetVariables(&s.vm, p.prog.vars)
	vars[0] = &s.b
	if p.prog.ticks {
		vars[1] = s.ticker()
	}
	v, err := s.vm.Run(p.prog.Program, env)
	if err == nil {
		err = checkValue(v)
	}
	if err != nil {
		return nil, &Error{Code: p.code, Msg: cleanError(err), pos: errorPos(err), err: err}
	}
	return v, nil
}

// errorPos returns the position of an error of expr-lang in the expression: the index of
// the rune plus one; 0 if it has none.
func errorPos(err error) int {
	if fe, ok := errors.AsType[*file.Error](err); ok {
		return fe.From + 1
	}
	return 0
}

// runeOffset returns the byte position of rune n in s (len(s) after its end).
func runeOffset(s string, n int) int {
	for i := range s {
		if n == 0 {
			return i
		}
		n--
	}
	return len(s)
}

// Format writes a value as text: dates in ISO 8601, whole numbers without decimals,
// lists and objects as JSON, nothing for nil.
func Format(v any) string {
	switch v := v.(type) {
	case nil:
		return ""
	case string:
		return v
	case time.Time:
		if v.Nanosecond() == 0 {
			return v.Format(time.RFC3339)
		}
		return v.Format(time.RFC3339Nano)
	case time.Duration:
		return v.String()
	case decimal.Decimal:
		return v.String()
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case float32:
		return strconv.FormatFloat(float64(v), 'f', -1, 32)
	case bool:
		return strconv.FormatBool(v)
	case int:
		return strconv.Itoa(v)
	case int64:
		return strconv.FormatInt(v, 10)
	case int8, int16, int32, uint, uint8, uint16, uint32, uint64:
		return fmt.Sprint(v)
	case error:
		return v.Error()
	}
	b, err := json.Marshal(record.JSONValue(v))
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(b)
}

// IsError reports whether err is an expression error (and returns it).
func IsError(err error) (*Error, bool) {
	var e *Error
	ok := errors.As(err, &e)
	return e, ok
}

// Members returns the names used after root in the expressions of t, in order of
// appearance and without duplicates: "record" for {{ record.amount > record.limit }}
// gives amount and limit. Only fixed names count (record.amount, record["amount"]).
func (t *Template) Members(root string) []string {
	var names []string
	for _, p := range t.parts {
		if p.prog == nil {
			continue
		}
		tree, err := parser.Parse(p.code)
		if err != nil {
			continue
		}
		ast.Walk(&tree.Node, memberVisitor{root: root, names: &names})
	}
	return names
}

// Uses reports whether the expressions of t refer to root in any way (root.name,
// root[name], len(root) …).
func (t *Template) Uses(root string) bool {
	names, only := t.OnlyMembers(root)
	return !only || len(names) > 0
}

// anyRoots are all names an expression can refer to anywhere; RootUse compiles with them,
// since it only looks for one root and leaves the check of the others to the file.
var anyRoots = func() []string {
	var all []string
	for _, list := range [][]string{RowRoots, CompositeRowRoots, RecordRoots, {ConnectionRoot, ValuesRoot}} {
		for _, r := range list {
			if !slices.Contains(all, r) {
				all = append(all, r)
			}
		}
	}
	return all
}()

// RootUse looks for root in the {{ … }} expressions of v, a text or a map or list of texts
// (e.g. the configuration of an action): the names used after it (root.site), and whether
// it is used in another way (root[name], len(root)), which may need any of them.
func RootUse(v any, root string) (names []string, other bool) {
	switch v := v.(type) {
	case string:
		if !Contains(v) {
			return nil, false
		}
		t, err := Compile(v, anyRoots)
		if err != nil {
			return nil, false // reported by the check of the file
		}
		names, only := t.OnlyMembers(root)
		return names, !only
	case map[string]any:
		for _, k := range slices.Sorted(maps.Keys(v)) {
			n, o := RootUse(v[k], root)
			names, other = appendNew(names, n), other || o
		}
	case []any:
		for _, e := range v {
			n, o := RootUse(e, root)
			names, other = appendNew(names, n), other || o
		}
	}
	return names, other
}

func appendNew(list, add []string) []string {
	for _, s := range add {
		if !slices.Contains(list, s) {
			list = append(list, s)
		}
	}
	return list
}

// OnlyMembers is like Members, but also reports whether the expressions use root only
// through fixed names: false for record[name], len(record) or "x" in record, which
// may need any field.
func (t *Template) OnlyMembers(root string) ([]string, bool) {
	var names []string
	only := true
	for _, p := range t.parts {
		if p.prog == nil {
			continue
		}
		tree, err := parser.Parse(p.code)
		if err != nil {
			return nil, false
		}
		v := memberVisitor{root: root, names: &names, fixed: new(int), uses: new(int)}
		ast.Walk(&tree.Node, v)
		only = only && *v.fixed == *v.uses
	}
	return names, only
}

type memberVisitor struct {
	root  string
	names *[]string
	// fixed counts the uses of root with a fixed name (root.name), uses all of them.
	fixed, uses *int
}

func (v memberVisitor) Visit(node *ast.Node) {
	if id, ok := (*node).(*ast.IdentifierNode); ok && id.Value == v.root && v.uses != nil {
		*v.uses++
	}
	m, ok := (*node).(*ast.MemberNode)
	if !ok {
		return
	}
	id, ok := m.Node.(*ast.IdentifierNode)
	if !ok || id.Value != v.root {
		return
	}
	if s, ok := m.Property.(*ast.StringNode); ok {
		if v.fixed != nil {
			*v.fixed++
		}
		if !slices.Contains(*v.names, s.Value) {
			*v.names = append(*v.names, s.Value)
		}
	}
}

// MemberPaths returns the chains of fixed names used after root in the expressions of t,
// e.g. [period output from] for {{ results.period.output.from }}; a chain stops at the
// first part that is not a fixed name (results[id], results.x[0]). Every part of a
// chain also appears on its own ([period], [period output]); duplicates appear once.
func (t *Template) MemberPaths(root string) [][]string {
	var out [][]string
	seen := map[string]bool{}
	for _, p := range t.parts {
		if p.prog == nil {
			continue
		}
		tree, err := parser.Parse(p.code)
		if err != nil {
			continue
		}
		ast.Walk(&tree.Node, memberPathVisitor{root: root, add: func(path []string) {
			if key := strings.Join(path, "\x00"); !seen[key] {
				seen[key] = true
				out = append(out, path)
			}
		}})
	}
	return out
}

type memberPathVisitor struct {
	root string
	add  func([]string)
}

func (v memberPathVisitor) Visit(node *ast.Node) {
	m, ok := (*node).(*ast.MemberNode)
	if !ok {
		return
	}
	var path []string
	var n ast.Node = m
	for {
		member, ok := n.(*ast.MemberNode)
		if !ok {
			break
		}
		s, ok := member.Property.(*ast.StringNode)
		if !ok {
			return
		}
		path = append(path, s.Value)
		n = member.Node
	}
	if id, ok := n.(*ast.IdentifierNode); ok && id.Value == v.root {
		slices.Reverse(path)
		v.add(path)
	}
}

// CompileChecked compiles s like Check, as it will be after ${…} references have been
// resolved, and returns the template, e.g. to look at the names it uses.
func CompileChecked(s string, roots []string) (*Template, error) {
	return Compile(varRef.ReplaceAllString(s, "0"), roots)
}
