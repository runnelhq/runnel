package workflow

import (
	"context"
	"strings"
	"testing"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/vars"
)

type programConfig struct {
	Program string `json:"program" schema:"format=runnel-program"`
}

// The program of shell.run (format runnel-program, ADR 0023) gets the variables of the
// run, but no expressions: "{{ … }}" stays as written; without a scope the text stays.
func TestRunProgramVariablesOnly(t *testing.T) {
	w := parse(t, `
actions:
  - { id: start, type: core.start }
  - { id: run, type: test.program, with: { program: "${TOOLS}/{{ vars.TOOLS }}.exe" } }
links:
  - { from: start, to: run }
`)
	for _, c := range []struct {
		name  string
		scope *vars.Scope
		want  string
	}{
		{"scope", vars.NewScope(vars.Layer{Name: "test", Values: map[string]string{"TOOLS": "C:/Tools"}}), "C:/Tools/{{ vars.TOOLS }}.exe"},
		{"no scope", nil, "${TOOLS}/{{ vars.TOOLS }}.exe"},
	} {
		t.Run(c.name, func(t *testing.T) {
			reg := testRegistry(t)
			var got any
			reg.Register(action.Definition{Type: "test.program", Config: programConfig{}, New: func(with map[string]any) (action.Action, error) {
				return action.Func(func(context.Context, *action.ExecContext) (action.Result, error) {
					got = with["program"]
					return action.Result{}, nil
				}), nil
			}})
			r, err := Prepare(w, Options{Registry: reg, Scope: c.scope})
			if err != nil {
				t.Fatal(err)
			}
			if res := r.Run(context.Background()); res.Status != Succeeded {
				t.Fatalf("result = %+v", res)
			}
			if got != c.want {
				t.Errorf("program = %v, want %q", got, c.want)
			}
		})
	}

	// An unknown variable fails the action with the name of the field.
	scope := vars.NewScope(vars.Layer{Name: "test", Values: map[string]string{}})
	reg := testRegistry(t)
	reg.Register(action.Definition{Type: "test.program", Config: programConfig{}, New: func(map[string]any) (action.Action, error) {
		return action.Func(func(context.Context, *action.ExecContext) (action.Result, error) { return action.Result{}, nil }), nil
	}})
	r, err := Prepare(w, Options{Registry: reg, Scope: scope})
	if err != nil {
		t.Fatal(err)
	}
	if res := r.Run(context.Background()); res.Status != Failed || res.Err == nil ||
		!strings.Contains(res.Err.Error(), `program: variable "TOOLS" is undefined`) {
		t.Errorf("unknown variable: %+v", res)
	}
}
