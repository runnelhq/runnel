package composite

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/shopspring/decimal"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/actions"
	"github.com/runnelhq/runnel/internal/engine/workflow"
	"github.com/runnelhq/runnel/internal/expr"
	"github.com/runnelhq/runnel/internal/model"
)

// echoConfig is the configuration of test.echo: it returns its fields as output.
type echoConfig struct {
	Text  string `json:"text" doc:"Text"`
	Token string `json:"token" doc:"Token" schema:"format=runnel-secret"`
}

type echo struct{ c echoConfig }

func (e *echo) Execute(_ context.Context, ec *action.ExecContext) (action.Result, error) {
	ec.Log(0, "text "+e.c.Text)
	return action.Result{Output: map[string]any{"text": e.c.Text, "token": e.c.Token}}, nil
}

// registry returns the built-in action types, test.echo and the composite actions
// given as name and file content (without apiVersion and kind).
func registry(t testing.TB, files map[string]string) *action.Registry {
	t.Helper()
	base := actions.Builtin().With([]action.Definition{{
		Type: "test.echo", Label: "Echo", Description: "Returns its fields", Config: echoConfig{},
		New: func(with map[string]any) (action.Action, error) {
			e := &echo{}
			return e, action.DecodeConfig(with, &e.c)
		},
	}}, nil)
	var reg *action.Registry
	var defs []action.Definition
	for name, text := range files {
		c := parse(t, name+".action.yaml", text)
		defs = append(defs, Definition(c, Type(model.ProjectNamespace, c), func() *action.Registry { return reg }))
	}
	reg = base.With(defs, nil)
	return reg
}

// runOuter runs a workflow with the given actions and links (YAML lists) and returns
// its result and the log lines as "id: message".
func runOuter(t testing.TB, reg *action.Registry, body string) (workflow.Result, []string) {
	t.Helper()
	w, err := model.ParseWorkflow("outer.workflow.yaml", []byte("apiVersion: runnel/v1\nkind: Workflow\n"+body))
	if err != nil {
		t.Fatal(err)
	}
	if errs := w.Validate(); errs.HasErrors() {
		t.Fatal(errs)
	}
	var logs []string
	r, err := workflow.Prepare(w, workflow.Options{Registry: reg, Observer: func(e workflow.Event) {
		if e.Kind == workflow.Log {
			logs = append(logs, e.ActionID+": "+e.Message)
		}
	}})
	if err != nil {
		t.Fatal(err)
	}
	return r.Run(context.Background()), logs
}

const greet = `label: Greet
with:
  name: { required: true }
  count: { type: integer, default: 2 }
  loud: { type: boolean, default: false }
outputs:
  text: { type: string, value: "hello {{ with.name }}" }
  double: { type: integer, value: "{{ with.count * 2 }}" }
  run: { value: "{{ run.workflow }}" }
actions:
  - { id: start, type: core.start }
  - { id: say, type: core.log, with: { message: "hello {{ with.name }} x{{ with.count }} {{ with.loud }}" } }
links:
  - { from: start, to: say }
`

func TestRunOutputsAndLog(t *testing.T) {
	reg := registry(t, map[string]string{"greet": greet})
	res, logs := runOuter(t, reg, `outputs:
  - { name: text, value: "{{ results.g.output.text }}" }
  - { name: double, type: int, value: "{{ results.g.output.double }}" }
  - { name: run, value: "{{ results.g.output.run }}" }
actions:
  - { id: start, type: core.start }
  - { id: g, type: project.greet, with: { name: World, count: "3" } }
links:
  - { from: start, to: g }
`)
	if res.Status != workflow.Succeeded {
		t.Fatalf("result = %+v", res)
	}
	if got := fmt.Sprint(res.Outputs); got != "map[double:6 run:outer text:hello World]" {
		t.Errorf("outputs = %s", got)
	}
	// Start and end of the inner actions as debug; their durations vary.
	want := []string{"g: start: started (core.start)", "g: start: succeeded in ", "g: say: started (core.log)",
		"g: say: hello World x3 false", "g: say: succeeded in "}
	if len(logs) != len(want) {
		t.Fatalf("log = %q", logs)
	}
	for i, w := range want {
		if !strings.HasPrefix(logs[i], w) {
			t.Errorf("log[%d] = %q, want %q…", i, logs[i], w)
		}
	}
}

func TestRunEnds(t *testing.T) {
	reg := registry(t, map[string]string{
		"stop": `label: Stop
with:
  why: {}
actions:
  - { id: start, type: core.start }
  - { id: abort, type: core.abort, with: { message: "stopped: {{ with.why }}" } }
  - { id: never, type: core.log, with: { message: never } }
links:
  - { from: start, to: abort }
  - { from: abort, to: never }
`,
		"done": `label: Done
with:
  why: {}
outputs:
  ok: { type: boolean, value: "{{ true }}" }
actions:
  - { id: start, type: core.start }
  - { id: end, type: core.success }
  - { id: never, type: core.log, with: { message: never } }
links:
  - { from: start, to: end }
  - { from: end, to: never }
`,
		"fails": `label: Fails
with:
  why: {}
actions:
  - { id: start, type: core.start }
  - { id: read, type: file.read, with: { path: missing.txt } }
links:
  - { from: start, to: read }
`,
		"handled": `label: Handled
with:
  why: {}
actions:
  - { id: start, type: core.start }
  - { id: read, type: file.read, with: { path: missing.txt } }
  - { id: note, type: core.log, with: { message: "handled {{ result.error != '' }}" } }
links:
  - { from: start, to: read }
  - { from: read, to: note, when: failure }
`,
	})
	t.Chdir(t.TempDir())
	tests := []struct{ typ, status, want string }{
		{"project.stop", "failed", "stopped: no reason"},
		{"project.done", "succeeded", "map[ok:true]"},
		{"project.fails", "failed", `action "read" failed:`},
		{"project.handled", "succeeded", "handled true"},
	}
	for _, tt := range tests {
		t.Run(tt.typ, func(t *testing.T) {
			res, logs := runOuter(t, reg, fmt.Sprintf(`outputs:
  - { name: out, type: json, value: "{{ toJSON(results.x.output) }}" }
actions:
  - { id: start, type: core.start }
  - { id: x, type: %s, with: { why: no reason } }
links:
  - { from: start, to: x }
`, tt.typ))
			got := fmt.Sprint(res.Outputs) + " " + strings.Join(logs, "|")
			if res.Err != nil {
				got = res.Err.Error()
			}
			if string(res.Status) != tt.status || !strings.Contains(got, tt.want) {
				t.Errorf("status %s, %s; want %s, %q", res.Status, got, tt.status, tt.want)
			}
		})
	}
}

func TestRunSecrets(t *testing.T) {
	reg := registry(t, map[string]string{"auth": `label: Auth
with:
  key: { format: secret }
outputs:
  token: { value: "{{ results.call.output.token }}" }
  text: { value: "{{ results.call.output.text }}" }
actions:
  - { id: start, type: core.start }
  - { id: call, type: test.echo, with: { token: "{{ with.key }}", text: "key {{ with.key }}" } }
links:
  - { from: start, to: call }
`})
	res, _ := runOuter(t, reg, `outputs:
  - { name: out, type: json, value: "{{ toJSON(results.a.output) }}" }
actions:
  - { id: start, type: core.start }
  - { id: a, type: project.auth, with: { key: s3cret } }
links:
  - { from: start, to: a }
`)
	if res.Status != workflow.Succeeded {
		t.Fatalf("result = %+v", res)
	}
	// The secret reaches the field for secrets as it is; expressions do not see it.
	if got := fmt.Sprint(res.Outputs["out"]); got != "map[text:key  token:s3cret]" {
		t.Errorf("outputs = %s", got)
	}
}

func TestRunFieldValues(t *testing.T) {
	reg := registry(t, map[string]string{"greet": greet, "pick": `label: Pick
with:
  size: { type: integer, enum: [1, 2] }
  mode: { enum: [a, b], default: a }
outputs:
  out: { type: string, value: "{{ with.mode }}{{ with.size }}" }
actions:
  - { id: start, type: core.start }
`})
	tests := []struct{ with, want string }{
		{"{ name: x, count: abc }", `field "count": abc is not of type integer`},
		{"{ name: x, count: 1.5 }", `field "count": 1.5 is not of type integer`},
		{"{ name: x, loud: maybe }", `field "loud": maybe is not of type boolean`},
	}
	for _, tt := range tests {
		res, _ := runOuter(t, reg, `actions:
  - { id: start, type: core.start }
  - { id: g, type: project.greet, with: `+tt.with+` }
links:
  - { from: start, to: g }
`)
		if res.Status != workflow.Failed || !strings.Contains(res.Err.Error(), tt.want) {
			t.Errorf("with %s: %v, want %q", tt.with, res.Err, tt.want)
		}
	}
	for with, want := range map[string]string{"{ size: 2 }": "a2", "{ size: 3 }": "not one of the allowed values", "{ mode: c }": "not one of"} {
		res, _ := runOuter(t, reg, `outputs:
  - { name: out, value: "{{ results.p.output.out }}" }
actions:
  - { id: start, type: core.start }
  - { id: p, type: project.pick, with: `+with+` }
links:
  - { from: start, to: p }
`)
		got := fmt.Sprint(res.Outputs["out"])
		if res.Err != nil {
			got = res.Err.Error()
		}
		if !strings.Contains(got, want) {
			t.Errorf("with %s: %s, want %q", with, got, want)
		}
	}
}

func TestRunDepth(t *testing.T) {
	// A circle is rejected when the files are loaded (Circles); the limit at run time
	// stops it all the same.
	reg := registry(t, map[string]string{"loop": `label: Loop
actions:
  - { id: start, type: core.start }
  - { id: again, type: project.loop }
links:
  - { from: start, to: again }
`})
	res, _ := runOuter(t, reg, `actions:
  - { id: start, type: core.start }
  - { id: l, type: project.loop }
links:
  - { from: start, to: l }
`)
	want := "composite actions are nested more than 10 deep: project.loop → project.loop"
	if res.Status != workflow.Failed || !strings.Contains(res.Err.Error(), want) {
		t.Errorf("result = %v, want %q", res.Err, want)
	}
}

func TestRunTimeoutAndForEach(t *testing.T) {
	reg := registry(t, map[string]string{"slow": `label: Slow
with:
  n: { type: integer }
outputs:
  n: { type: integer, value: "{{ with.n }}" }
actions:
  - { id: start, type: core.start }
  - { id: wait, type: core.wait, with: { duration: "{{ with.n == 0 ? '1m' : '0s' }}" } }
links:
  - { from: start, to: wait }
`})
	res, _ := runOuter(t, reg, `actions:
  - { id: start, type: core.start }
  - { id: s, type: project.slow, timeout: 50ms, with: { n: 0 } }
links:
  - { from: start, to: s }
`)
	if res.Status != workflow.Failed || !strings.Contains(res.Err.Error(), "timed out after 50ms") {
		t.Errorf("timeout: %v", res.Err)
	}
	// Each entry of forEach runs the content with its own state.
	res, _ = runOuter(t, reg, `outputs:
  - { name: out, type: json, value: "{{ toJSON(map(results.s.output.items, .output.n)) }}" }
actions:
  - { id: start, type: core.start }
  - { id: s, type: project.slow, forEach: "{{ [1, 2, 3] }}", with: { n: "{{ row }}" } }
links:
  - { from: start, to: s }
`)
	if got := fmt.Sprint(res.Outputs["out"]); res.Status != workflow.Succeeded || got != "[1 2 3]" {
		t.Errorf("forEach: %s, %v", got, res.Err)
	}
}

// BenchmarkCompositeCall measures one call of a composite action with two steps,
// including the preparation of its content.
func BenchmarkCompositeCall(b *testing.B) {
	reg := registry(b, map[string]string{"greet": greet})
	w, err := model.ParseWorkflow("outer.workflow.yaml", []byte(`apiVersion: runnel/v1
kind: Workflow
actions:
  - { id: start, type: core.start }
  - { id: g, type: project.greet, with: { name: World, count: 3 } }
links:
  - { from: start, to: g }
`))
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		r, err := workflow.Prepare(w, workflow.Options{Registry: reg})
		if err != nil {
			b.Fatal(err)
		}
		if res := r.Run(context.Background()); res.Status != workflow.Succeeded {
			b.Fatal(res.Err)
		}
	}
}

// BenchmarkPlainCall is the same workflow with test.echo in place of the composite
// action, for comparison.
func BenchmarkPlainCall(b *testing.B) {
	reg := registry(b, nil)
	w, err := model.ParseWorkflow("outer.workflow.yaml", []byte(`apiVersion: runnel/v1
kind: Workflow
actions:
  - { id: start, type: core.start }
  - { id: g, type: test.echo, with: { text: hello } }
links:
  - { from: start, to: g }
`))
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		r, err := workflow.Prepare(w, workflow.Options{Registry: reg})
		if err != nil {
			b.Fatal(err)
		}
		if res := r.Run(context.Background()); res.Status != workflow.Succeeded {
			b.Fatal(res.Err)
		}
	}
}

// Decimals, e.g. amounts from a database, and whole numbers above 2^53 keep their value
// as fields and outputs.
func TestConvertNumbers(t *testing.T) {
	dec := decimal.RequireFromString
	for _, tt := range []struct {
		typ  string
		v    any
		want string
	}{
		{"number", dec("19.99"), "19.99"},
		{"number", dec("0.1000000000000000000001"), "0.1000000000000000000001"},
		{"integer", dec("3.00"), "3"},
		{"integer", dec("3.5"), "error"},
		{"integer", dec("99999999999999999999"), "error"},
		{"integer", int64(9007199254740993), "9007199254740993"},
		{"integer", "9007199254740993", "9007199254740993"},
		{"integer", json.Number("9007199254740993"), "9007199254740993"},
		{"integer", "1e3", "1000"},
		{"integer", 1e300, "error"},
	} {
		got := "error"
		if v, err := convert(tt.typ, tt.v); err == nil {
			got = expr.Format(v)
		}
		if got != tt.want {
			t.Errorf("%s %v: %s, want %s", tt.typ, tt.v, got, tt.want)
		}
	}
	if !equal(1.5, dec("1.50")) || equal(1.5, dec("1.51")) {
		t.Error("a decimal is not compared by its value with enum")
	}
}
