package expr

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"time"

	exprlang "github.com/expr-lang/expr"
	"github.com/expr-lang/expr/ast"
	"github.com/expr-lang/expr/vm/runtime"
	"github.com/shopspring/decimal"
)

// Operators on values whose type is only known at run time (fields of a record,
// parameters) are replaced by calls of the functions below (ADR 0006): they compute
// exactly with decimal values (shopspring/decimal) and otherwise behave like the
// operators of expr-lang. Operators on known types (1 + 2, now() > …) stay as they are,
// except for those with limits: + on texts, == and != on lists and maps, in for a list or
// map in a list that is not written out, and matches with a pattern that is not written out.

// opFuncs are the functions that replace the operators, by operator.
var opFuncs = map[string]string{
	"+": "_add", "-": "_sub", "*": "_mul", "/": "_div", "%": "_mod",
	"<": "_lt", ">": "_gt", "<=": "_le", ">=": "_ge", "==": "_eq", "!=": "_ne",
}

// dynamicOps patches the operators whose operands have no known type.
type dynamicOps struct{}

func (dynamicOps) Visit(node *ast.Node) {
	switch n := (*node).(type) {
	case *ast.BinaryNode:
		fn, ok := opFuncs[n.Operator]
		switch {
		case n.Operator == "in" && (dynamic(n.Left) || composite(n.Left) && !literalList(n.Right)):
			fn = "_in"
		case n.Operator == "matches" && !isStringNode(n.Right):
			fn = "_matches"
		case !ok:
			return
		case !dynamic(n.Left) && !dynamic(n.Right):
			switch {
			case n.Operator == "+" && isString(n.Left.Type()) && isString(n.Right.Type()):
				// + on two texts checks the length of the result (MaxText).
				call := &ast.CallNode{Callee: &ast.IdentifierNode{Value: "_cat"}, Arguments: []ast.Node{n.Left, n.Right}}
				ast.Patch(node, call)
				call.SetType(stringType)
				return
			case (n.Operator == "==" || n.Operator == "!=") && (composite(n.Left) || composite(n.Right)):
				// Lists in lists are compared with a limit (equalValues).
			default:
				return
			}
		}
		ast.Patch(node, &ast.CallNode{Callee: &ast.IdentifierNode{Value: fn}, Arguments: []ast.Node{n.Left, n.Right}})
	case *ast.UnaryNode:
		if n.Operator == "-" && dynamic(n.Node) {
			ast.Patch(node, &ast.CallNode{Callee: &ast.IdentifierNode{Value: "_neg"}, Arguments: []ast.Node{n.Node}})
		}
	}
}

func dynamic(n ast.Node) bool {
	t := n.Type()
	return t == nil || t.Kind() == reflect.Interface
}

func composite(n ast.Node) bool {
	t := n.Type()
	return t != nil && (t.Kind() == reflect.Slice || t.Kind() == reflect.Array || t.Kind() == reflect.Map)
}

func isStringNode(n ast.Node) bool {
	_, ok := n.(*ast.StringNode)
	return ok
}

// literalList reports whether n is a list written out of texts, numbers and the like,
// e.g. ['a', 'b'], which expr-lang turns into a fast lookup.
func literalList(n ast.Node) bool {
	l, ok := n.(*ast.ArrayNode)
	if !ok {
		return false
	}
	for _, e := range l.Nodes {
		switch e.(type) {
		case *ast.StringNode, *ast.IntegerNode, *ast.FloatNode, *ast.BoolNode, *ast.NilNode:
		default:
			return false
		}
	}
	return true
}

// inNumbers is in for a decimal, or for a number in a list with decimals: numbers are
// compared by value, as == does. known is false if expr-lang can decide.
func inNumbers(needle, list any) (found, known bool) {
	x, ok := toDecimal(needle)
	if !ok {
		return false, false
	}
	dec := isDecimal(needle)
	switch l := list.(type) {
	case []any:
		for _, e := range l {
			if !dec && !isDecimal(e) {
				continue // two plain numbers: compared by expr-lang
			}
			if y, ok := toDecimal(e); ok && x.Equal(y) {
				return true, true
			}
		}
		return false, dec
	case []int: // a range, e.g. 1..10, or a list written out
		return dec && slices.ContainsFunc(l, func(e int) bool { return x.Equal(decimal.NewFromInt(int64(e))) }), dec
	case []float64:
		return dec && slices.ContainsFunc(l, func(e float64) bool { return x.Equal(decimal.NewFromFloat(e)) }), dec
	}
	return false, false
}

var operators = concatOptions(
	[]exprlang.Option{exprlang.Patch(dynamicOps{})},
	arith("_add", "+", decimal.Decimal.Add, add),
	arith("_sub", "-", decimal.Decimal.Sub, func(_ *budget, a, b any) any { return runtime.Subtract(a, b) }),
	arith("_mul", "*", decimal.Decimal.Mul, func(_ *budget, a, b any) any { return runtime.Multiply(a, b) }),
	arith("_div", "/", divide, func(_ *budget, a, b any) any { return runtime.Divide(a, b) }),
	arith("_mod", "%", modulo, func(_ *budget, a, b any) any { return runtime.Modulo(a, b) }),
	compare("_lt", "<", func(c int) bool { return c < 0 }, runtime.Less),
	compare("_gt", ">", func(c int) bool { return c > 0 }, runtime.More),
	compare("_le", "<=", func(c int) bool { return c <= 0 }, runtime.LessOrEqual),
	compare("_ge", ">=", func(c int) bool { return c >= 0 }, runtime.MoreOrEqual),
	equal("_eq", false),
	equal("_ne", true),
	unlimited("_in", func(_ *budget, p []any) (any, error) {
		needle, list := p[0], p[1]
		if found, known := inNumbers(needle, list); known {
			return found, nil
		}
		if l, ok := list.([]string); ok { // a list of texts written out
			text, ok := needle.(string)
			return ok && slices.Contains(l, text), nil
		}
		if l, ok := list.([]any); ok {
			if _, nested := needle.([]any); nested {
				for _, e := range l {
					if eq, err := equalValues(e, needle); err != nil || eq {
						return eq, err
					}
				}
				return false, nil
			}
		}
		return runtime.In(needle, list), nil
	}),
	unlimited("_matches", matches),
	[]exprlang.Option{exprlang.Function("_neg", func(p ...any) (any, error) {
		switch v := p[0].(type) {
		case nil:
			return nil, nil
		case decimal.Decimal:
			return v.Neg(), nil
		}
		return safe("-", p[0], nil, func() any { return runtime.Negate(p[0]) })
	})},
)

var errDivZero = errors.New("division by zero")

func divide(a, b decimal.Decimal) decimal.Decimal {
	if b.IsZero() {
		panic(errDivZero)
	}
	return a.Div(b)
}

func modulo(a, b decimal.Decimal) decimal.Decimal {
	if b.IsZero() {
		panic(errDivZero)
	}
	return a.Mod(b)
}

// arith computes with decimals if one operand is a decimal, else like expr-lang. With an
// empty value (null) the result is null, as in SQL: a record without amount has no
// amount with tax either.
func arith(name, op string, dec func(a, b decimal.Decimal) decimal.Decimal, plain func(bu *budget, a, b any) any) []exprlang.Option {
	declare := unlimited
	if name == "_add" { // only + can make a text
		declare = limited
	}
	return declare(name, func(bu *budget, p []any) (any, error) {
		a, b := p[0], p[1]
		if a == nil || b == nil {
			return nil, nil
		}
		if isDecimal(a) || isDecimal(b) {
			x, y, err := decimals(op, a, b)
			if err != nil {
				return nil, err
			}
			return safe(op, a, b, func() any { return dec(x, y) })
		}
		return safe(op, a, b, func() any { return plain(bu, a, b) })
	})
}

// compare orders two values. A null value is neither smaller nor larger than another:
// the result is false, as in SQL – a filter skips records without a value.
func compare(name, op string, ok func(int) bool, plain func(a, b any) bool) []exprlang.Option {
	return []exprlang.Option{exprlang.Function(name, func(p ...any) (any, error) {
		a, b := p[0], p[1]
		if a == nil || b == nil {
			return false, nil
		}
		if isDecimal(a) || isDecimal(b) {
			x, y, err := decimals(op, a, b)
			if err != nil {
				return nil, err
			}
			return ok(x.Cmp(y)), nil
		}
		return safe(op, a, b, func() any { return plain(a, b) })
	})}
}

func equal(name string, not bool) []exprlang.Option {
	return unlimited(name, func(_ *budget, p []any) (any, error) {
		a, b := p[0], p[1]
		var eq bool
		if (isDecimal(a) || isDecimal(b)) && a != nil && b != nil {
			x, y, err := decimals("==", a, b)
			eq = err == nil && x.Equal(y) // a decimal is never equal to a text
		} else {
			var err error
			if eq, err = equalValues(a, b); err != nil {
				return nil, err
			}
		}
		return eq != not, nil
	})
}

// equalValues is == of expr-lang, which compares lists in lists entry by entry: a list
// that contains the same list again and again (reduce(1..40, [#acc, #acc], 1)) has
// 2^40 entries. The same list is equal at once; otherwise at most maxEntries entries are
// compared. Maps are compared by reflect.DeepEqual, which looks at each pair only once.
func equalValues(a, b any) (bool, error) {
	if _, ok := a.([]any); !ok {
		return runtime.Equal(a, b), nil
	}
	n := 0
	eq := equalLists(a, b, &n)
	if n > maxEntries {
		return false, errTooLarge
	}
	return eq, nil
}

func equalLists(a, b any, n *int) bool {
	x, ok := a.([]any)
	if !ok {
		return runtime.Equal(a, b)
	}
	y, ok := b.([]any)
	if !ok {
		return runtime.Equal(a, b)
	}
	if len(x) != len(y) {
		return false
	}
	if len(x) == 0 || &x[0] == &y[0] {
		return true
	}
	for i := range x {
		if *n++; *n > maxEntries || !equalLists(x[i], y[i], n) {
			return false
		}
	}
	return true
}

func isDecimal(v any) bool {
	_, ok := v.(decimal.Decimal)
	return ok
}

// decimals converts two numbers to decimals; text is not converted (ADR 0006).
func decimals(op string, a, b any) (decimal.Decimal, decimal.Decimal, error) {
	x, okA := toDecimal(a)
	y, okB := toDecimal(b)
	if !okA || !okB {
		return x, y, operatorError(op, typeName(a), typeName(b))
	}
	return x, y, nil
}

func toDecimal(v any) (decimal.Decimal, bool) {
	switch v := v.(type) {
	case decimal.Decimal:
		return v, true
	case int:
		return decimal.NewFromInt(int64(v)), true
	case int64:
		return decimal.NewFromInt(v), true
	case int32:
		return decimal.NewFromInt(int64(v)), true
	case float64:
		return decimal.NewFromFloat(v), true
	case float32:
		return decimal.NewFromFloat32(v), true
	}
	return decimal.Decimal{}, false
}

// typeName names a type in messages like the types of records (ADR 0007); a list or a map
// (type json of a record) is named as such.
func typeName(v any) string {
	switch v.(type) {
	case nil:
		return "null"
	case decimal.Decimal:
		return "decimal"
	case string:
		return "string"
	case time.Time:
		return "datetime"
	case []byte:
		return "binary"
	case bool:
		return "bool"
	case int, int64, int32:
		return "int"
	case float64, float32:
		return "float"
	}
	switch reflect.ValueOf(v).Kind() {
	case reflect.Slice, reflect.Array:
		return "list"
	case reflect.Map:
		return "map"
	}
	return goTypeName(fmt.Sprintf("%T", v))
}

// operatorError is the error for an operator on two values of the types a and b: + on
// two lists points to append, which joins them; matches on a list to any, which tests
// its entries.
func operatorError(op, a, b string) error {
	switch {
	case op == "+" && a == "list" && b == "list":
		return errors.New("+ cannot join lists; use append(a, b)")
	case op == "matches" && a == "list":
		return fmt.Errorf("invalid operation: list matches %s; to test the entries of a list, use any(list, # matches pattern)", b)
	}
	return fmt.Errorf("invalid operation: %s %s %s", a, op, b)
}

// safe turns the panics of expr-lang's runtime (e.g. "1" + 2) into errors that name
// the types like records do (int, not int64).
func safe(op string, a, b any, f func() any) (v any, err error) {
	defer func() {
		if r := recover(); r != nil {
			if e, ok := r.(error); ok && (errors.Is(e, errDivZero) || errors.Is(e, errTextTooLong) || errors.Is(e, errTooMuch)) {
				err = e
				return
			}
			if b == nil && op == "-" {
				err = fmt.Errorf("invalid operation: -%s", typeName(a))
				return
			}
			err = operatorError(op, typeName(a), typeName(b))
		}
	}()
	return f(), nil
}
