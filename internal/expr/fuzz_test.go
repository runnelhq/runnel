package expr

import "testing"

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
	} {
		f.Add(s)
	}
	env := map[string]any{"params": map[string]any{"X": "7"}, "result": map[string]any{"rows": 3}, "run": map[string]any{"id": "r"}}
	f.Fuzz(func(_ *testing.T, s string) {
		tpl, err := Compile(s, WorkflowRoots)
		if err != nil {
			return
		}
		_, _ = tpl.Eval(env)
	})
}
