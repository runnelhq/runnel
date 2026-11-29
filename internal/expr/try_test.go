package expr

import (
	"context"
	"strings"
	"testing"
)

func tryEnv() map[string]any {
	return map[string]any{
		"params":  map[string]any{"ORDERS": 25, "DAY": "19.11.2026"},
		"vars":    map[string]any{},
		"env":     map[string]any{},
		"run":     map[string]any{"id": "r1"},
		"result":  nil,
		"request": nil,
		"results": map[string]any{"fetch": map[string]any{"output": map[string]any{"customer": map[string]any{"name": "Ada"}, "count": 3}}},
	}
}

func codes(parts []Part) string {
	var out []string
	for _, p := range parts {
		out = append(out, p.Code)
	}
	return strings.Join(out, " | ")
}

// The value with its type, and the parts of a field (E25a): each {{ … }} of a text, the
// condition of ?: and the chosen branch, calls inside calls from the inside out, paths.
func TestTry(t *testing.T) {
	env := tryEnv()
	for _, tc := range []struct {
		name, text string
		value      any
		whole      bool
		parts      string
	}{
		{"text", "{{ params.ORDERS }} orders of {{ upper(results.fetch.output.customer.name) }}", "25 orders of ADA", false,
			"params.ORDERS | upper(results.fetch.output.customer.name) | results.fetch.output.customer.name"},
		{"ternary", "{{ params.ORDERS > 10 ? upper(results.fetch.output.customer.name) : lower(run.id) }}", "ADA", true,
			"params.ORDERS > 10 | params.ORDERS | upper(results.fetch.output.customer.name) | results.fetch.output.customer.name"},
		{"other branch", "{{ params.ORDERS > 100 ? upper(results.fetch.output.customer.name) : lower(run.id) }}", "r1", true,
			"params.ORDERS > 100 | params.ORDERS | lower(run.id) | run.id"},
		{"nested calls", "{{ formatDate(addDays(parseDate(params.DAY, 'dd.MM.yyyy'), 30), 'dd.MM.yyyy') }}", "19.12.2026", true,
			"parseDate(params.DAY, \"dd.MM.yyyy\") | addDays(parseDate(params.DAY, \"dd.MM.yyyy\"), 30) | params.DAY"},
		{"operands", "{{ results.fetch.output.count > 0 && !(params.ORDERS < 5) }}", true, true,
			"results.fetch.output.count > 0 | results.fetch.output.count | params.ORDERS < 5 | params.ORDERS"},
		{"plain", "no expression", "no expression", false, ""},
	} {
		tr := Try(context.Background(), tc.text, WorkflowRoots, env)
		if tr.Err != nil || tr.Value != tc.value || tr.Whole != tc.whole || codes(tr.Parts) != tc.parts {
			t.Errorf("%s: %#v %v %v\n%s", tc.name, tr.Value, tr.Whole, tr.Err, codes(tr.Parts))
		}
	}

	// At most MaxParts parts.
	var b strings.Builder
	for i := range 15 {
		b.WriteString("{{ params.ORDERS + " + strings.Repeat("1", i+1) + " }} ")
	}
	if tr := Try(context.Background(), b.String(), WorkflowRoots, env); len(tr.Parts) != MaxParts {
		t.Errorf("%d parts", len(tr.Parts))
	}
}

// Problems with their position, the empty path, the keys and a suggestion; a runtime
// error still gives the parts.
func TestTryErrors(t *testing.T) {
	env := tryEnv()
	tr := Try(context.Background(), "Hello\n{{ upper(results.fetch.output.custmer.name) }}", WorkflowRoots, env)
	e := tr.Err
	line, col := LineColumn("Hello\n{{ upper(results.fetch.output.custmer.name) }}", e.Offset)
	if e.Kind != KindRuntime || e.Msg != "cannot read name of nothing – results.fetch.output.custmer is empty" ||
		e.Empty != "results.fetch.output.custmer" || strings.Join(e.Keys, ",") != "count,customer" || e.Suggestion != "customer" ||
		line != 2 || col != 31 || tr.Value != nil {
		t.Errorf("runtime: %+v at %d:%d", e, line, col)
	}
	if len(tr.Parts) != 2 || tr.Parts[1].Err == nil {
		t.Errorf("parts: %+v", tr.Parts)
	}

	// Reading from a path that is there but empty.
	if e := Try(context.Background(), "{{ results.fetch.output.none }}{{ run.nothing.x }}", WorkflowRoots, env).Err; e == nil ||
		e.Msg != "cannot read x of nothing – run.nothing is empty" || e.Suggestion != "" {
		t.Errorf("empty: %+v", e)
	}

	// Paths with indexes: of lists (also from the end and as a variable) and of maps.
	output := env["results"].(map[string]any)["fetch"].(map[string]any)["output"].(map[string]any)
	output["items"] = []any{map[string]any{"customer": map[string]any{"name": "Ada"}, "id": 1}, nil}
	output["ix"] = 0
	env["params"].(map[string]any)["N"] = 1.0
	env["vars"].(map[string]any)["list"] = []any{[]any{map[string]any{"a": 1}}}
	for _, tc := range []struct {
		text, msg, empty, keys, suggestion string
		col                                int
	}{
		{"{{ results.fetch.output.items[0].custmer.name }}", "cannot read name of nothing – results.fetch.output.items[0].custmer is empty",
			"results.fetch.output.items[0].custmer", "customer,id", "customer", 34},
		{"{{ results.fetch.output.items[-1].customer }}", "cannot read customer of nothing – results.fetch.output.items[-1] is empty",
			"results.fetch.output.items[-1]", "", "", 35},
		{"{{ results.fetch.output.items[params.N].customer }}", "cannot read customer of nothing – results.fetch.output.items[params.N] is empty",
			"results.fetch.output.items[params.N]", "", "", 41},
		{"{{ results.fetch.output.items[results.fetch.output.ix].custmer.name }}", "cannot read name of nothing – results.fetch.output.items[results.fetch.output.ix].custmer is empty",
			"results.fetch.output.items[results.fetch.output.ix].custmer", "customer,id", "customer", 56},
		{`{{ results["fetch"].output["itms"][0] }}`, "cannot read 0 of nothing – results.fetch.output.itms is empty",
			"results.fetch.output.itms", "count,customer,items,ix", "items", 28},
		{`{{ results.fetch?.output["items"][0]["custmer"].name }}`, "cannot read name of nothing – results.fetch.output.items[0].custmer is empty",
			"results.fetch.output.items[0].custmer", "customer,id", "customer", 38},
		{"{{ vars.list[0][0].b.c }}", "cannot read c of nothing – vars.list[0][0].b is empty", "vars.list[0][0].b", "a", "a", 20},
		{"{{ results.fetch.output.items[5].customer }}", "results.fetch.output.items has 2 entries, [5] is outside", "", "", "", 31},
		{"{{ len(vars.list[0][-2]) }}", "vars.list[0] has 1 entry, [-2] is outside", "", "", "", 21},
	} {
		e := Try(context.Background(), tc.text, WorkflowRoots, env).Err
		if e == nil {
			t.Errorf("%q: no error", tc.text)
			continue
		}
		if _, col := LineColumn(tc.text, e.Offset); e.Msg != tc.msg || e.Empty != tc.empty || strings.Join(e.Keys, ",") != tc.keys ||
			e.Suggestion != tc.suggestion || col != tc.col {
			t.Errorf("%q: %+v at %d", tc.text, e, col)
		}
	}

	for _, tc := range []struct {
		text, msg   string
		line, col   int
		kind, empty string
	}{
		{"{{ len(params.DAY }}", "unexpected token EOF", 1, 17, KindSyntax, ""},
		{"a {{ custmer.name }}", "unknown name custmer", 1, 6, KindSyntax, ""},
		{"x\n  {{ 1 +\n 2 + }}", "unexpected token EOF", 3, 4, KindSyntax, ""},
		{"{{ x }", `missing closing "}}"`, 1, 1, KindSyntax, ""},
		{"{{ nope(1) }}", `unknown function "nope"`, 1, 4, KindSyntax, ""},
		{"{{ int('x') }}", "", 1, 4, KindRuntime, ""},
	} {
		tr := Try(context.Background(), tc.text, WorkflowRoots, env)
		if tr.Err == nil {
			t.Errorf("%q: no error", tc.text)
			continue
		}
		line, col := LineColumn(tc.text, tr.Err.Offset)
		if tr.Err.Kind != tc.kind || !strings.HasPrefix(tr.Err.Msg, tc.msg) || line != tc.line || col != tc.col {
			t.Errorf("%q: %s %q at %d:%d", tc.text, tr.Err.Kind, tr.Err.Msg, line, col)
		}
		if tc.kind == KindSyntax && (tr.Parts != nil || tr.Value != nil) {
			t.Errorf("%q: parts or value with a syntax error", tc.text)
		}
	}
}

func TestLineColumn(t *testing.T) {
	for _, tc := range []struct {
		s         string
		off       int
		line, col int
	}{{"abc", 0, 1, 1}, {"abc", 2, 1, 3}, {"a\nbc", 3, 2, 2}, {"äb", 2, 1, 2}, {"x", 99, 1, 2}, {"x", -1, 1, 1}} {
		if line, col := LineColumn(tc.s, tc.off); line != tc.line || col != tc.col {
			t.Errorf("%q %d: %d:%d", tc.s, tc.off, line, col)
		}
	}
}

// FuzzTry checks that trying any text gives a value or a problem within the text,
// without a panic.
func FuzzTry(f *testing.F) {
	for _, s := range []string{
		"{{ params.ORDERS > 10 ? upper(run.id) : 'x' }}", "a {{ results.fetch.output.custmer.name }} b", "{{ len(params.DAY }}",
		"{{ formatDate(addDays(today(), 1), 'dd.MM.yyyy') }}", "{{ map([1, 2], # * 2) }}", "{{ x }", "x\n{{ 1 +\n }}",
	} {
		f.Add(s)
	}
	env := tryEnv()
	f.Fuzz(func(t *testing.T, s string) {
		tr := Try(context.Background(), s, WorkflowRoots, env)
		if tr.Err != nil && (tr.Err.Offset < 0 || tr.Err.Offset > len(s)) {
			t.Errorf("%q: offset %d", s, tr.Err.Offset)
		}
		if len(tr.Parts) > MaxParts {
			t.Errorf("%q: %d parts", s, len(tr.Parts))
		}
	})
}
