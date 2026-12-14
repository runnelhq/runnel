package server

import (
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/runnelhq/runnel/internal/runs"
)

// greetAction is a composite action with a required field, a field with a type and
// default, and outputs of both types.
const greetAction = `apiVersion: runnel/v1
kind: Action
label: Greet
with:
  name: { type: string, required: true }
  times: { type: integer, default: 2 }
outputs:
  text: { type: string, value: "{{ 'hello ' + with.name }}" }
  count: { type: integer, value: "{{ with.times }}" }
actions:
  - { id: start, type: core.start }
  - { id: say, type: core.log, with: { message: "{{ 'hello ' + with.name }}" } }
links:
  - { from: start, to: say }
`

func TestTryCompositeAction(t *testing.T) {
	dir, s := newProject(t)
	writeFile(t, filepath.Join(dir, "actions", "greet.action.yaml"), greetAction)

	run := startRun(t, s, `{"path": "actions/greet.action.yaml", "with": {"name": "Ada", "times": 3}, "environment": "dev"}`)
	if run.Name != "greet" || run.Path != "actions/greet.action.yaml" || run.Environment != "dev" || run.Trigger != "" {
		t.Errorf("run %+v", run)
	}
	d := waitRun(t, s, run.ID, func(d runs.Detail) bool { return d.Status != runs.StatusRunning })
	if d.Status != "succeeded" {
		t.Fatalf("run %+v, log %+v", d.Run, d.Log)
	}
	// The steps are those inside, with their own ids; the step that calls it is left out.
	if len(d.Actions) != 2 || d.Actions[0].ID != "start" || d.Actions[1].ID != "say" || d.Actions[1].Status != "succeeded" {
		for _, a := range d.Actions {
			t.Logf("action %+v", *a)
		}
		t.Errorf("actions of the run")
	}
	found := false
	for _, l := range d.Log {
		if l.ActionID == "say" && l.Message == "hello Ada" {
			found = true
		}
		if l.ActionID == "try" {
			t.Errorf("log of the calling step: %+v", l)
		}
	}
	if !found {
		t.Errorf("log %+v", d.Log)
	}
	if d.Outputs["text"] != "hello Ada" || d.Outputs["count"] != float64(3) {
		t.Errorf("outputs %#v", d.Outputs)
	}
}

func TestTryCompositeActionRejected(t *testing.T) {
	dir, s := newRunProject(t)
	writeFile(t, filepath.Join(dir, "actions", "greet.action.yaml"), greetAction)
	writeFile(t, filepath.Join(dir, "actions", "inner.action.yaml"), "apiVersion: runnel/v1\nkind: Action\nlabel: Inner\ninternal: true\nactions:\n  - { id: start, type: core.start }\n")
	writeFile(t, filepath.Join(dir, "actions", "broken.action.yaml"), "apiVersion: runnel/v1\nkind: Action\nlabel: Broken\nactions:\n  - { id: start, type: core.start }\n  - { id: x, type: core.nope }\n")

	for _, c := range []struct{ name, body, want string }{
		{"missing required field", `{"path": "actions/greet.action.yaml"}`, `name`},
		{"wrong type", `{"path": "actions/greet.action.yaml", "with": {"name": "Ada", "times": "many"}}`, `times`},
		{"unknown field", `{"path": "actions/greet.action.yaml", "with": {"name": "Ada", "nope": 1}}`, `nope`},
		{"secret outside a field for secrets", `{"path": "actions/greet.action.yaml", "with": {"name": "${secret:TOKEN}"}}`, `secret`},
		{"internal", `{"path": "actions/inner.action.yaml"}`, `internal`},
		{"params", `{"path": "actions/greet.action.yaml", "params": {"name": "Ada"}}`, `under with, not params`},
		{"with for a workflow", `{"path": "workflows/wait.workflow.yaml", "with": {"name": "Ada"}}`, `with is only for composite actions`},
		{"with for a trigger", `{"trigger": "triggers/x.trigger.yaml", "with": {}}`, `takes path, environment and params from the trigger`},
	} {
		t.Run(c.name, func(t *testing.T) {
			expect(t, do(t, s, "POST", "/api/v1/runs", c.body), http.StatusBadRequest, c.want)
		})
	}
	// A composite action with problems lists them, like a workflow.
	expect(t, do(t, s, "POST", "/api/v1/runs", `{"path": "actions/broken.action.yaml"}`), http.StatusUnprocessableEntity,
		"the composite action cannot be started")
}

func TestTryCompositeActionFails(t *testing.T) {
	dir, s := newProject(t)
	writeFile(t, filepath.Join(dir, "actions", "fail.action.yaml"), `apiVersion: runnel/v1
kind: Action
label: Fail
actions:
  - { id: start, type: core.start }
  - { id: stop, type: core.abort, with: { message: "no files" } }
links:
  - { from: start, to: stop }
`)
	run := startRun(t, s, `{"path": "actions/fail.action.yaml"}`)
	d := waitRun(t, s, run.ID, func(d runs.Detail) bool { return d.Status != runs.StatusRunning })
	if d.Status != "failed" || !strings.Contains(d.Error, "no files") || d.Outputs != nil {
		t.Errorf("run %+v", d.Run)
	}
	if len(d.Actions) != 2 || d.Actions[1].ID != "stop" || d.Actions[1].Status != "failed" {
		t.Errorf("actions %+v", d.Actions)
	}
}

func TestTryCompositeActionSecret(t *testing.T) {
	dir, s := newProject(t)
	writeFile(t, filepath.Join(dir, "actions", "key.action.yaml"), `apiVersion: runnel/v1
kind: Action
label: Key
with:
  token: { format: secret, required: true }
actions:
  - { id: start, type: core.start }
`)
	body := `{"path": "actions/key.action.yaml", "with": {"token": "${secret:env/RUNNEL_TEST_TRY_TOKEN}"}}`
	expect(t, do(t, s, "POST", "/api/v1/runs", body), http.StatusBadRequest, "RUNNEL_TEST_TRY_TOKEN")
	t.Setenv("RUNNEL_TEST_TRY_TOKEN", "s3cret")
	run := startRun(t, s, body)
	if d := waitRun(t, s, run.ID, func(d runs.Detail) bool { return d.Status != runs.StatusRunning }); d.Status != "succeeded" {
		t.Errorf("run %+v", d.Run)
	}
}
