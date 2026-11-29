package expr

import (
	"fmt"
	"strings"
	"testing"
)

func TestParts(t *testing.T) {
	env := map[string]any{
		"params": map[string]any{"DRY_RUN": false, "MIN": 2},
		"result": map[string]any{"output": map[string]any{"count": 12, "items": []any{1, 2, 3}}},
		"results": map[string]any{"fetch": map[string]any{"output": map[string]any{"n": 3}},
			"my-step": map[string]any{"success": true}},
		"vars": map[string]any{}, "env": map[string]any{}, "run": map[string]any{}, "request": nil,
	}
	for _, tc := range []struct{ text, want string }{
		{"{{ result.output.count > 0 && !params.DRY_RUN }}",
			"result.output.count > 0=true; - result.output.count=12; params.DRY_RUN=false"},
		{"{{ result.output.count == 0 || params.DRY_RUN }}",
			"result.output.count == 0=false; - result.output.count=12; params.DRY_RUN=false"},
		// Nested operators, no literals, the longest paths once.
		{"{{ (true || params.DRY_RUN) && not (result.output.count > params.MIN and result.output.count < 100) }}",
			"params.DRY_RUN=false; result.output.count > params.MIN=true; - result.output.count=12; - params.MIN=2; result.output.count < 100=true; - result.output.count=12"},
		{"{{ len(result.output.items) > 0 && result?.output?.count > 1 }}",
			"len(result.output.items) > 0=true; - result.output.items=[1 2 3]; result?.output?.count > 1=true; - result?.output?.count=12"},
		{`{{ results["fetch"].output.n > 1 && results["my-step"].success }}`,
			`results.fetch.output.n > 1=true; - results.fetch.output.n=3; results["my-step"].success=true`},
		// Variables of closures are no paths; a single comparison is one operand.
		{"{{ any(result.output.items, # > params.MIN) }}",
			"any(result.output.items, # > params.MIN)=true; - result.output.items=[1 2 3]; - params.MIN=2"},
		// A part that cannot be evaluated does not stop the others.
		{"{{ result.output.missing.x > 0 || params.DRY_RUN }}",
			"result.output.missing.x > 0=error; - result.output.missing.x=error; params.DRY_RUN=false"},
	} {
		tpl, err := Compile(tc.text, WorkflowRoots)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, p := range tpl.Parts(env) {
			s := p.Code
			if p.Path {
				s = "- " + s
			}
			if p.Err != nil {
				s += "=error"
			} else {
				s += fmt.Sprintf("=%v", p.Value)
			}
			got = append(got, s)
		}
		if strings.Join(got, "; ") != tc.want {
			t.Errorf("%s:\n got %s\nwant %s", tc.text, strings.Join(got, "; "), tc.want)
		}
	}
}

func TestPartsLimits(t *testing.T) {
	var ops []string
	for i := range 15 {
		ops = append(ops, fmt.Sprintf("params.P%d", i))
	}
	tpl, err := Compile("{{ "+strings.Join(ops, " && ")+" }}", WorkflowRoots)
	if err != nil {
		t.Fatal(err)
	}
	if parts := tpl.Parts(map[string]any{"params": map[string]any{}}); len(parts) != MaxParts {
		t.Errorf("%d parts", len(parts))
	}
	// Texts with an expression in them have no parts.
	tpl, _ = Compile("count {{ 1 }}", WorkflowRoots)
	if parts := tpl.Parts(nil); parts != nil {
		t.Errorf("parts of a text: %v", parts)
	}
}
