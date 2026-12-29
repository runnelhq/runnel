package expr

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	exprlang "github.com/expr-lang/expr"
	"github.com/expr-lang/expr/ast"
	"github.com/expr-lang/expr/builtin"
	"github.com/expr-lang/expr/parser"
	"github.com/expr-lang/expr/vm"
)

// TestExprLangAssumptions checks each assumption listed in exprlang_internals.go
// directly, so that an update of expr-lang names the one that no longer holds.
func TestExprLangAssumptions(t *testing.T) {
	changed := func(t *testing.T, assumption string) {
		t.Helper()
		t.Errorf("expr-lang changed: %s; see exprlang_internals.go before updating expr-lang", assumption)
	}
	zero := exprlang.Function("f", func(...any) (any, error) { return 0, nil }, new(func() int))

	t.Run("1 compile", func(t *testing.T) {
		for _, code := range []string{`1 + 2 * x`, `let a = x; a > 1 ? "y" : "n"`, `map(1..3, # * x)`, `f() + len("abc")`} {
			opts := []exprlang.Option{exprlang.Env(map[string]any{"x": 2}), zero}
			want, err := exprlang.Compile(code, opts...)
			if err != nil {
				t.Fatal(err)
			}
			got, _, err := compileTree(code, opts, func(*ast.Node) bool { return false })
			if err != nil || got.Disassemble() != want.Disassemble() {
				changed(t, "compileTree no longer compiles "+code+" like exprlang.Compile")
			}
		}
	})

	t.Run("2 variables", func(t *testing.T) {
		p, err := exprlang.Compile(`let a = 1; let b = 2; a + b`)
		if err != nil {
			t.Fatal(err)
		}
		f, ok := reflect.TypeFor[vm.Program]().FieldByName("variables")
		if !ok || f.Type.Kind() != reflect.Int || programVariables(p) != 2 {
			changed(t, `*vm.Program keeps the number of its variables in the int field "variables"`)
		}
	})

	g := exprlang.Function("g", func(...any) (any, error) { return 0, nil }, new(func() int))
	t.Run("3 start of a program", func(t *testing.T) {
		p, err := exprlang.Compile(`let a = f(); let b = g(); a + b`, zero, g)
		if err != nil {
			t.Fatal(err)
		}
		want := []vm.Opcode{vm.OpCall0, vm.OpStore, vm.OpCall0, vm.OpStore}
		if len(p.Bytecode) < 4 || !slices.Equal(p.Bytecode[:4], want) || p.Arguments[1] != 0 || p.Arguments[3] != 1 {
			changed(t, "let a = f(); let b = g() starts with OpCall0, OpStore 0, OpCall0, OpStore 1")
		}
	})

	t.Run("4 and 5 load variables", func(t *testing.T) {
		p, err := exprlang.Compile(`let a = f(); let b = g(); a + b`, zero, g)
		if err != nil {
			t.Fatal(err)
		}
		prog, err := newProgram(p, true)
		if err != nil {
			t.Fatal(err)
		}
		var m vm.VM
		vars := presetVariables(&m, prog.vars)
		vars[0], vars[1] = 40, 2
		v, err := m.Run(prog.Program, nil)
		if err != nil || v != 42 {
			changed(t, "OpLoadVar i pushes vm.Variables[i] in place of OpCall0")
		}
		if len(m.Variables) == 0 || &m.Variables[0] != &vars[0] {
			changed(t, "vm.VM.Run keeps vm.Variables when it is long enough")
		}
	})

	t.Run("6 fast call", func(t *testing.T) {
		tick := exprlang.Function("tick", func(...any) (any, error) { return nil, nil }, new(func() func(...any) any))
		p, err := exprlang.Compile(`let t = tick(); t()`, tick)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Contains(p.Bytecode, vm.OpCallFast) {
			changed(t, "a variable of type func(...any) any is called with OpCallFast")
		}
	})

	t.Run("7 predicates", func(t *testing.T) {
		for _, name := range []string{"all", "none", "any", "one", "filter", "map", "count", "sum", "find",
			"findIndex", "findLast", "findLastIndex", "groupBy", "sortBy", "reduce"} {
			tree, err := parser.Parse(name + "(l, #)")
			if err != nil {
				t.Fatal(err)
			}
			b, ok := tree.Node.(*ast.BuiltinNode)
			if !ok || !slices.ContainsFunc(b.Arguments, func(n ast.Node) bool { _, ok := n.(*ast.PredicateNode); return ok }) {
				changed(t, name+" is an ast.BuiltinNode with an ast.PredicateNode argument")
			}
		}
		n := 0
		count := exprlang.Function("count1", func(...any) (any, error) { n++; return 1, nil }, new(func() int))
		p, err := exprlang.Compile(`sum(1..5, count1())`, count)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := exprlang.Run(p, nil); err != nil || n != 5 {
			changed(t, "the predicate of a list function runs once per entry")
		}
	})

	t.Run("8 built-ins", func(t *testing.T) {
		for _, name := range []string{"join", "replace", "toJSON", "keys", "fromJSON", "min", "max"} {
			i, ok := builtin.Index[name]
			if !ok || builtin.Builtins[i].Name != name || builtinFunc(name) == nil {
				changed(t, "builtin.Index names the built-in "+name)
			}
		}
	})

	t.Run("9 messages", func(t *testing.T) {
		_, err := exprlang.Compile("1 +\n2 +")
		if err == nil {
			t.Fatal("no error")
		}
		first, _, _ := strings.Cut(err.Error(), "\n")
		if !strings.Contains(err.Error(), "\n") || !positionSuffix.MatchString(first) {
			changed(t, `the first line of a compile error ends with " (line:column)"`)
		}
		_, err = exprlang.Eval(`a.name`, map[string]any{"a": nil})
		if err == nil || !strings.HasPrefix(err.Error(), msgFetch+"name"+msgFetchFrom) {
			changed(t, `reading a name from nil gives "cannot fetch NAME from TYPE"`)
		}
		_, err = exprlang.Eval(`l[5]`, map[string]any{"l": []any{1}})
		if err == nil || !strings.HasPrefix(err.Error(), msgIndex) {
			changed(t, `a missing index gives "index out of range: …"`)
		}
	})

	t.Run("10 mismatched types", func(t *testing.T) {
		for code, want := range map[string][]string{
			"[1] + {'a': 1}": {"+", "[]interface {}", "map[string]interface {}"},
			"now() - 1.5":    {"-", "time.Time", "float64"},
			"-'a'":           {"-", "string", ""},
		} {
			_, err := exprlang.Compile(code)
			if err == nil {
				t.Fatalf("%s: no error", code)
			}
			first, _, _ := strings.Cut(err.Error(), "\n")
			m := mismatched.FindStringSubmatch(positionSuffix.ReplaceAllString(first, ""))
			if m == nil || !slices.Equal(m[1:], want) {
				changed(t, `an operator on types that do not fit gives "invalid operation: OP (mismatched types X and Y)" with Go types: `+first)
			}
		}
	})

	t.Run("11 matches with a pattern written out", func(t *testing.T) {
		p, err := exprlang.Compile(`vars.x matches "a"`, exprlang.Env(map[string]any{"vars": map[string]any{}}))
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Contains(p.Bytecode, vm.OpMatchesConst) {
			changed(t, "matches with a pattern written out compiles to OpMatchesConst")
		}
		for _, c := range []struct {
			v      any
			goType string
		}{{1, "int"}, {true, "bool"}, {[]any{"a"}, "[]interface {}"}} {
			_, err := exprlang.Run(p, map[string]any{"vars": map[string]any{"x": c.v}})
			first := ""
			if err != nil {
				first, _, _ = strings.Cut(err.Error(), "\n")
			}
			if m := matchesConst.FindStringSubmatch(positionSuffix.ReplaceAllString(first, "")); m == nil || m[1] != c.goType {
				changed(t, `matches with a value that is not a text gives "interface conversion: interface {} is T, not []uint8": `+first)
			}
		}
	})

	t.Run("12 list functions with a value that is no list", func(t *testing.T) {
		p, err := exprlang.Compile(`map(vars.x, #)`, exprlang.Env(map[string]any{"vars": map[string]any{}}))
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range []struct {
			v    any
			kind string
		}{{5, "int"}, {nil, "zero"}, {map[string]any{"a": 1}, "map"}} {
			_, err := exprlang.Run(p, map[string]any{"vars": map[string]any{"x": c.v}})
			first := ""
			if err != nil {
				first, _, _ = strings.Cut(err.Error(), "\n")
			}
			if m := noList.FindStringSubmatch(positionSuffix.ReplaceAllString(first, "")); m == nil || m[1] != c.kind {
				changed(t, `a list function with a value that is no list gives "reflect: call of reflect.Value.Len (or Index) on K Value": `+first)
			}
		}
	})
}
