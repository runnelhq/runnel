package expr

// This file holds the code that relies on how expr-lang works inside, beyond what its
// API promises. It is written for github.com/expr-lang/expr v1.17.8; the code in the
// other files of the package uses only the API (options, the AST, the virtual machine).
// TestExprLangAssumptions checks each assumption directly. Before updating expr-lang,
// run it and review this file (see the comment in go.mod and CONTRIBUTING.md).
//
// The assumptions:
//
//  1. Compiling: exprlang.Compile creates the config with conf.CreateNew, applies the
//     options, deletes the disabled built-ins, calls config.Check, checker.ParseCheck,
//     optimizer.Optimize (binding a *file.Error to the source) and compiler.Compile.
//     compileTree does the same itself, so that it can change the checked tree
//     (withBudget) and check it again with checker.Check.
//  2. Variables: *vm.Program keeps the number of its variables (let) in the unexported
//     int field "variables" (programVariables).
//  3. Start of a program: `let a = f(); let b = g(); …` with functions f and g without
//     arguments compiles to OpCall0 f, OpStore 0, OpCall0 g, OpStore 1 at the start of
//     the bytecode; the variables are numbered from 0 in the order of their declaration
//     (newProgram).
//  4. OpLoadVar i pushes vm.Variables[i]: it can replace OpCall0 without changing the
//     stack (newProgram).
//  5. vm.VM.Run keeps vm.Variables when it has at least as many entries as the program
//     has variables; it only makes a new slice when it is shorter (presetVariables).
//  6. A variable of type func(...any) any is called with OpCallFast, without reflection
//     (the cost of $t per round of a list function, see budgetOptions).
//  7. The list functions with a predicate (all, none, any, one, filter, map, count, sum,
//     find, findIndex, findLast, findLastIndex, groupBy, sortBy, reduce) are an
//     ast.BuiltinNode with an ast.PredicateNode argument, which runs once per entry
//     (budgetVisitor puts $t or $group in front of it).
//  8. builtin.Index names the built-ins that the functions with limits call
//     (builtinFunc): join, replace, toJSON, keys, fromJSON, min and max. Each has Func,
//     or since v1.18 only Safe with the memory budget of expr-lang (join, replace,
//     toJSON), which builtinFunc calls without that budget.
//  9. Messages: a compile error is several lines, the first one ends with the position
//     " (line:column)" (cleanError); reading a missing name gives "cannot fetch NAME from
//     TYPE", a missing index "index out of range: …" (msgFetch, msgIndex; runtimeError
//     in try.go).
// 10. Messages of the checker for operators on types that do not fit: "invalid
//     operation: OP (mismatched types X and Y)" and "invalid operation: OP (mismatched
//     type X)", with the Go types (reflect.Type.String); cleanError names the types as
//     users know them (mismatched, operatorError).
// 11. matches with a pattern written out compiles to OpMatchesConst, which converts a
//     value that is neither a text nor nil with a.([]byte); for any other value the run
//     ends with "interface conversion: interface {} is T, not []uint8", T its Go type
//     (matchesConst). No other instruction converts to []byte, so the message names
//     matches; replacing the operator would compile the pattern on every evaluation.
// 12. The list functions with a predicate (7) read a value that is no list by reflection:
//     "reflect: call of reflect.Value.Len on K Value", for a map "… Value.Index on map
//     Value", K its kind or zero for nil (noList). No other instruction gives them.

import (
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"strings"

	exprlang "github.com/expr-lang/expr"
	"github.com/expr-lang/expr/ast"
	"github.com/expr-lang/expr/builtin"
	"github.com/expr-lang/expr/checker"
	"github.com/expr-lang/expr/compiler"
	"github.com/expr-lang/expr/conf"
	"github.com/expr-lang/expr/file"
	"github.com/expr-lang/expr/optimizer"
	"github.com/expr-lang/expr/vm"
)

// compileTree compiles code like exprlang.Compile with opts, but calls change on the
// checked tree and checks it again before optimizing it (assumption 1); it returns what
// change reports.
func compileTree(code string, opts []exprlang.Option, change func(*ast.Node) bool) (*vm.Program, bool, error) {
	config := conf.CreateNew()
	for _, op := range opts {
		op(config)
	}
	for name := range config.Disabled {
		delete(config.Builtins, name)
	}
	config.Check()
	tree, err := checker.ParseCheck(code, config)
	if err != nil {
		return nil, false, err
	}
	changed := change(&tree.Node)
	if _, err := checker.Check(tree, config); err != nil {
		return nil, false, err
	}
	if err := optimizer.Optimize(&tree.Node, config); err != nil {
		if fe, ok := errors.AsType[*file.Error](err); ok {
			return nil, false, fe.Bind(tree.Source)
		}
		return nil, false, err
	}
	prog, err := compiler.Compile(tree, config)
	if err != nil {
		return nil, false, err
	}
	return prog, changed, nil
}

// programVariables returns the number of variables of p (assumption 2).
func programVariables(p *vm.Program) int {
	return int(reflect.ValueOf(p).Elem().FieldByName("variables").Int())
}

// newProgram makes the program keep the budget (and $t) that run puts into its first
// variables: it starts with $budget() (and $ticker()) and storing the results there,
// which becomes loading them (assumptions 3 and 4).
func newProgram(p *vm.Program, ticks bool) (*program, error) {
	vars := programVariables(p)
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

// presetVariables returns the variables of m with at least n entries; what run puts there
// stays for m.Run (assumption 5).
func presetVariables(m *vm.VM, n int) []any {
	if len(m.Variables) < n {
		m.Variables = make([]any, n)
	}
	return m.Variables
}

// builtinFunc returns the built-in function name of expr-lang (assumption 8).
func builtinFunc(name string) func(...any) (any, error) {
	b := builtin.Builtins[builtin.Index[name]]
	if b.Func != nil || b.Safe == nil {
		return b.Func
	}
	// Since v1.18 some built-ins only have Safe, with the memory budget of expr-lang;
	// Runnel checks its own limits around them.
	return func(args ...any) (any, error) {
		out, _, err := b.Safe(^uint(0), args...)
		return out, err
	}
}

// positionSuffix is the position within the expression that expr-lang appends, e.g. " (1:6)".
var positionSuffix = regexp.MustCompile(`\s*\(\d+:\d+\)$`)

// cleanError shortens the messages of expr-lang to their first line, without the
// position inside the expression (the file position is reported separately; assumption 9).
func cleanError(err error) string {
	msg := err.Error()
	if i := strings.Index(msg, "\n"); i >= 0 {
		msg = msg[:i]
	}
	msg = strings.TrimSpace(positionSuffix.ReplaceAllString(msg, ""))
	if m := mismatched.FindStringSubmatch(msg); m != nil {
		if m[3] == "" {
			return fmt.Sprintf("invalid operation: %s%s", m[1], goTypeName(m[2]))
		}
		return operatorError(m[1], goTypeName(m[2]), goTypeName(m[3])).Error()
	}
	if m := matchesConst.FindStringSubmatch(msg); m != nil {
		return operatorError("matches", goTypeName(m[1]), "string").Error()
	}
	if m := noList.FindStringSubmatch(msg); m != nil {
		switch m[1] {
		case "zero":
			return "expected a list, got null"
		case "map":
			return "expected a list, got a map (a list in it is read by its name, e.g. .items)"
		}
		return "expected a list, got " + goTypeName(m[1])
	}
	return msg
}

// noList is the message of a list function for a value that is no list (assumption 12),
// with its kind.
var noList = regexp.MustCompile(`^reflect: call of reflect\.Value\.(?:Len|Index) on (\w+) Value$`)

// matchesConst is the message of OpMatchesConst for a value on the left that is not a
// text (assumption 11), with its Go type.
var matchesConst = regexp.MustCompile(`^interface conversion: interface \{\} is (.+), not \[\]uint8$`)

// mismatched is the message of the checker for an operator on types that do not fit
// (assumption 10): the operator and one or two Go types.
var mismatched = regexp.MustCompile(`^invalid operation: (\S+) \(mismatched types? (.+?)(?: and (.+))?\)$`)

// goTypeName names a Go type of a message of expr-lang (reflect.Type.String) like
// typeName names a value.
func goTypeName(s string) string {
	switch {
	case s == "[]uint8":
		return "binary"
	case strings.HasPrefix(s, "["):
		return "list"
	case strings.HasPrefix(s, "map["):
		return "map"
	case strings.HasPrefix(s, "int") || strings.HasPrefix(s, "uint"):
		return "int"
	case strings.HasPrefix(s, "float"):
		return "float"
	case s == "time.Time":
		return "datetime"
	case s == "time.Duration":
		return "duration"
	case s == "decimal.Decimal":
		return "decimal"
	case s == "interface {}":
		return "any"
	}
	return s
}

// The messages of expr-lang for reading a missing name or index (assumption 9).
const (
	msgFetch     = "cannot fetch "
	msgFetchFrom = " from "
	msgIndex     = "index out of range"
)
