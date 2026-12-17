package workflow

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/connection"
	"github.com/runnelhq/runnel/internal/model"
)

// The root connection in the configuration of an action with ConnectionValues (S95):
// with.connection is evaluated first, the connection resolved, and only the names used
// are asked for.
func TestConnectionRoot(t *testing.T) {
	var asked atomic.Value
	var calls atomic.Int32
	reg := testRegistry(t)
	reg.Register(action.Definition{Type: "http.request",
		New: func(with map[string]any) (action.Action, error) {
			return action.Func(func(context.Context, *action.ExecContext) (action.Result, error) {
				return action.Result{Output: with["url"]}, nil
			}), nil
		},
		ConnectionValues: func(_ context.Context, c connection.Resolved, uses func(string) bool) (map[string]any, error) {
			calls.Add(1)
			if c.Type != "m365" {
				return nil, errors.New("connection.drive needs m365")
			}
			asked.Store([]bool{uses("site"), uses("drive")})
			return map[string]any{"site": "sites/" + c.Name, "drive": "drives/" + c.Name}, nil
		},
	})
	resolve := func(_ context.Context, name string) (connection.Resolved, error) {
		if name == "api" {
			return connection.Resolved{Name: name, Type: "http"}, nil
		}
		return connection.Resolved{Name: name, Type: "m365"}, nil
	}
	run := func(with string) (Result, any) {
		t.Helper()
		w := parse(t, `
parameters:
  - { name: CONN, type: string, default: sp }
outputs:
  - { name: OUT, value: "{{ results.get.output }}" }
actions:
  - { id: start, type: core.start }
  - { id: get, type: http.request, with: `+with+` }
links:
  - { from: start, to: get }
`)
		r, err := Prepare(w, Options{Registry: reg, Connections: resolve})
		if err != nil {
			t.Fatal(err)
		}
		res := r.Run(context.Background())
		return res, res.Outputs["OUT"]
	}
	res, out := run(`{ connection: "{{ params.CONN }}", url: "{{ connection.drive }}/root/children" }`)
	if res.Status != Succeeded || out != "drives/sp/root/children" || calls.Load() != 1 {
		t.Fatalf("%+v %v %d", res, out, calls.Load())
	}
	if got := asked.Load().([]bool); got[0] || !got[1] {
		t.Errorf("uses site, drive: %v", got)
	}
	// Without the root no connection is resolved.
	if res, out := run(`{ connection: sp, url: users }`); res.Status != Succeeded || out != "users" || calls.Load() != 1 {
		t.Fatalf("%+v %v %d", res, out, calls.Load())
	}
	if res, _ := run(`{ connection: api, url: "{{ connection.site }}" }`); res.Status != Failed || !strings.Contains(res.Err.Error(), "connection.drive needs m365") {
		t.Fatalf("%+v", res)
	}
	if res, _ := run(`{ url: "{{ connection.site }}" }`); res.Status != Failed || !strings.Contains(res.Err.Error(), "need a connection under with.connection") {
		t.Fatalf("%+v", res)
	}
}

// Only the types of model.ConnectionRootTypes have the root, and not in the field
// connection itself.
func TestConnectionRootCheck(t *testing.T) {
	for with, want := range map[string]string{
		`type: test.out, with: { value: "{{ connection.site }}" }`:                   "unknown name connection; connection is only available in http.request",
		`type: http.request, with: { connection: "{{ connection.site }}", url: x }`:  "unknown name connection; connection is only available in http.request",
		`type: http.request, with: { connection: sp, url: "{{ connection.site }}" }`: "",
	} {
		w, err := model.ParseWorkflow("test.workflow.yaml", []byte("kind: Workflow\napiVersion: runnel/v1\n"+`
actions:
  - { id: start, type: core.start }
  - { id: get, `+with+` }
links:
  - { from: start, to: get }
`))
		if err == nil {
			if diags := w.Validate(); diags.HasErrors() {
				err = diags
			}
		}
		if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Errorf("%s: %v, want %q", with, err, want)
		}
	}
}
