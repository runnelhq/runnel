package runs

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/runnelhq/runnel/internal/stepdata"
)

const exprWorkflow = `kind: Workflow
apiVersion: runnel/v1
name: steps
parameters:
  - { name: NAME, default: ada }
actions:
  - { id: start, type: core.start }
  - { id: a, type: test.step, with: { text: "a {{ params.NAME }}", password: "${secret:RUNNEL_TEST_PW}" } }
  - { id: b, type: test.step, with: { text: b, fail: "true", password: "${secret:RUNNEL_TEST_PW}" } }
  - { id: handle, type: core.log, with: { message: handled } }
  - { id: each, type: test.step, forEach: "{{ [10, 20] }}", with: { text: "row {{ row }}" } }
  - { id: never, type: core.log, with: { message: x } }
links:
  - { from: start, to: a }
  - { from: a, to: b }
  - { from: b, to: handle, when: failure }
  - { from: handle, to: each }
  - { from: b, to: never }
`

// The context of a field as the engine saw it (E25a): only the results of the steps that
// had ended before, result of the step that started it, row of an entry, for a link the
// results up to its source; secrets masked.
func TestExprContext(t *testing.T) {
	dir := stepsProject(t)
	m := NewManager()
	defer func() { _ = m.Shutdown(context.Background()) }()
	id := runSteps(t, m, dir, exprWorkflow, true)

	get := func(f stepdata.ExprField) stepdata.ExprContext {
		t.Helper()
		c, err := m.ExprContext(id, f)
		if err != nil {
			t.Fatalf("%+v: %v", f, err)
		}
		data, _ := json.Marshal(c)
		if strings.Contains(string(data), "Pa55word!") {
			t.Errorf("secret value in the context: %s", data)
		}
		return c
	}
	results := func(c stepdata.ExprContext) string {
		var ids []string
		for _, a := range []string{"start", "a", "b", "handle", "each", "never"} {
			if _, ok := c.Values["results"].(map[string]any)[a]; ok {
				ids = append(ids, a)
			}
		}
		return strings.Join(ids, ",")
	}
	result := func(c stepdata.ExprContext) map[string]any {
		r, _ := c.Values["result"].(map[string]any)
		return r
	}

	c := get(stepdata.ExprField{Action: "a", Link: -1})
	vars, _ := c.Values["vars"].(map[string]any)
	params, _ := c.Values["params"].(map[string]any)
	run, _ := c.Values["run"].(map[string]any)
	if results(c) != "start" || result(c)["id"] != "start" || vars["NAME"] != "ada" || params["NAME"] != "ada" ||
		run["id"] != id || run["workflow"] != "steps" || run["lastError"] != "" || c.Vars["HOST"] != "api.example.com" ||
		len(c.Values["env"].(map[string]any)) != 0 || c.ForEach || c.NotRun {
		t.Errorf("a: %+v", c)
	}
	c = get(stepdata.ExprField{Action: "b", Link: -1})
	out, _ := result(c)["output"].(map[string]any)
	if results(c) != "start,a" || result(c)["id"] != "a" || out["echo"] != "token ***" || out["text"] != "a ada" {
		t.Errorf("b: %+v", c)
	}

	// The condition of b → handle sees b as result and its error as run.lastError.
	c = get(stepdata.ExprField{Link: 2})
	run, _ = c.Values["run"].(map[string]any)
	if results(c) != "start,a,b" || result(c)["id"] != "b" || result(c)["success"] != false ||
		result(c)["error"] != "failed b with ***" || run["lastError"] != "failed b with ***" {
		t.Errorf("link 2: %+v", c)
	}

	c = get(stepdata.ExprField{Action: "each", Link: -1, Entry: 2})
	if !c.ForEach || c.Values["row"] != 20 || results(c) != "start,a,b,handle" || result(c)["id"] != "handle" {
		t.Errorf("each: %+v", c)
	}
	if c = get(stepdata.ExprField{Action: "each", Link: -1}); c.Values["row"] != 10 {
		t.Errorf("each, first entry: %v", c.Values["row"])
	}

	// A step that did not run sees all that ran.
	c = get(stepdata.ExprField{Action: "never", Link: -1})
	if !c.NotRun || results(c) != "start,a,b,handle,each" || c.Values["result"] != nil {
		t.Errorf("never: %+v", c)
	}

	for _, f := range []stepdata.ExprField{{Action: "nope", Link: -1}, {Action: "each", Link: -1, Entry: 3}, {Action: "a", Link: -1, Run: 2}, {Link: 9}} {
		if _, err := m.ExprContext(id, f); !errors.Is(err, stepdata.ErrNoStep) {
			t.Errorf("%+v: %v", f, err)
		}
	}
	if _, err := m.ExprContext("01NOPE", stepdata.ExprField{Action: "a", Link: -1}); !errors.Is(err, ErrNoStepData) {
		t.Errorf("other run: %v", err)
	}
}

// Data cut in the run is named with its path in expressions.
func TestExprContextTruncated(t *testing.T) {
	dir := stepsProject(t)
	m := NewManager()
	defer func() { _ = m.Shutdown(context.Background()) }()
	id := runSteps(t, m, dir, `kind: Workflow
apiVersion: runnel/v1
name: steps
actions:
  - { id: start, type: core.start }
  - { id: big, type: test.step, with: { text: big, size: 15000 } }
  - { id: next, type: core.log, with: { message: x } }
links:
  - { from: start, to: big }
  - { from: big, to: next }
`, true)
	c, err := m.ExprContext(id, stepdata.ExprField{Action: "next", Link: -1})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, cut := range c.Truncated {
		if cut.Part == "results" && cut.Path == "results.big.output.items" && cut.Kind == "list" && cut.Length == 15000 {
			found = true
		}
	}
	if !found {
		t.Errorf("truncated: %+v", c.Truncated)
	}
}
