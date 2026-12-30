package expr

import (
	"context"
	"testing"
)

// FuzzCompile checks that any text compiles or fails cleanly, and that a compiled
// template evaluates without a panic.
func FuzzCompile(f *testing.F) {
	for _, s := range []string{
		"plain", "{{ 1 + 2 }}", "a {{ result.rows }} b {{ run.id }}", "{{ formatDate(today(), 'yyyy-MM-dd') }}",
		"{{ padLeft(params.X, 5, '0') }}", "{{", "}}", "{{ {a: 1} }}", "{{ coalesce(nil, '') }}",
		"{{ padRight('x', 2000000000, '0') }}",
		// Texts that grow (MaxText).
		"{{ reduce(1..30, #acc + #acc, 'x') }}", "{{ let a = upper('x'); let b = a + a; b + b }}",
		"{{ join(map(1..3, params.X), '-') }}", "{{ replace(params.X, '', '--') }}", "{{ replaceRegex('ab', '(.)', '$1$1') }}",
		"{{ toJSON([params.X, [params.X]]) }}", "{{ concat(', ', [params.X, ''], params.X) }}", "{{ params.X }}{{ [1, 2] }}",
		// Totals, lists in lists and functions with limits (MaxTotal, maxEntries).
		"{{ len(map(1..100, params.X + 'x')) }}", "{{ let a = reduce(1..40, [#acc, #acc], 1); a == a && a in [a] }}",
		"{{ reduce(1..40, [#acc, #acc], 1) }}", "{{ max(reduce(1..30, [#acc, #acc], [1])) }}", "{{ split(params.X, '') }}",
		"{{ upper('\xff') + lower(params.X) }}", "{{ formatDate(now(), 'MMMMEEEE') }}", "{{ substr(params.X, -1, 2) + right('äb', 1) }}",
		"{{ params.X matches params.X }}", "{{ keys(groupBy(1..9, # % 3)) }}", `{{ fromJSON('[1, {"a": [2]}]') }}`,
		"{{ matchRegex(params.X, params.X)?.match }}", "{{ matchAllRegex(params.X, '(?P<a>.)|(b)') }}",
		"{{ normalize(' ä  ß ') + padLeft('x', 3, 'äö') }}",
	} {
		f.Add(s)
	}
	env := map[string]any{"params": map[string]any{"X": "7"}, "result": map[string]any{"rows": 3}, "run": map[string]any{"id": "r"}}
	f.Fuzz(func(_ *testing.T, s string) {
		tpl, err := Compile(s, WorkflowRoots)
		if err != nil {
			return
		}
		_, _ = tpl.Eval(context.Background(), env)
	})
}
