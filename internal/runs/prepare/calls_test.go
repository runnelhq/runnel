package prepare

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/runnelhq/runnel/internal/actions"
	"github.com/runnelhq/runnel/internal/engine/workflow"
	"github.com/runnelhq/runnel/internal/transforms"
)

const childWorkflow = `kind: Workflow
apiVersion: runnel/v1
parameters:
  - { name: NAME, required: true }
  - { name: COUNT, type: int, default: "1" }
  - { name: FAIL, type: bool, default: "false" }
outputs:
  - { name: GREETING, value: "Hello {{ params.NAME }}" }
  - { name: DOUBLE, type: int, value: "{{ params.COUNT * 2 }}" }
actions:
  - { id: start, type: core.start }
  - { id: greet, type: core.log, with: { message: "Hello {{ params.NAME }}" } }
  - { id: stop, type: core.abort, with: { message: "child gave up" } }
links:
  - { from: start, to: greet }
  - { from: greet, to: stop, when: "{{ params.FAIL }}" }
`

// project writes a project with the given workflow files (name → content) and returns its folder.
func project(t testing.TB, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	files["project.yaml"] = "kind: Project\napiVersion: runnel/v1\nname: test\n"
	for name, content := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func parent(with string) string {
	return `kind: Workflow
apiVersion: runnel/v1
parameters:
  - { name: TARGET, default: child }
outputs:
  - { name: RESULT, value: "{{ results.call.output.GREETING }} / {{ results.call.output.DOUBLE + 1 }}" }
actions:
  - { id: start, type: core.start }
  - id: call
    type: core.run-workflow
    with:
` + with + `
links:
  - { from: start, to: call }
`
}

type recorder struct {
	mu     sync.Mutex
	events []workflow.Event
}

func (r *recorder) observe(e workflow.Event) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, e)
}

func (r *recorder) logs() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var b strings.Builder
	for _, e := range r.events {
		if e.Kind == workflow.Log {
			b.WriteString(e.Level.String() + " [" + e.ActionID + "] " + e.Message + "\n")
		}
	}
	return b.String()
}

// start prepares and runs workflows/parent.workflow.yaml of a project.
func start(t *testing.T, dir string, params map[string]string) (workflow.Result, *recorder, error) {
	t.Helper()
	return startCtx(context.Background(), t, dir, params)
}

func startCtx(ctx context.Context, t *testing.T, dir string, params map[string]string) (workflow.Result, *recorder, error) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "workflows", "parent.workflow.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	rec := &recorder{}
	p, err := Prepare(Spec{
		Start: Start{Name: "workflows/parent.workflow.yaml", File: filepath.Join(dir, "workflows", "parent.workflow.yaml"),
			Data: data, ProjectDir: dir, Params: params, Actions: actions.Builtin(), Transforms: transforms.Builtin()}, Observer: rec.observe,
	})
	if err != nil {
		return workflow.Result{}, rec, err
	}
	return p.Runner.Run(ctx), rec, nil
}

func TestRunWorkflowCall(t *testing.T) {
	dir := project(t, map[string]string{
		"workflows/child.workflow.yaml": childWorkflow,
		"workflows/parent.workflow.yaml": parent(`      workflow: child
      params: { NAME: Ada, COUNT: "{{ 1 + 2 }}" }`),
	})
	res, rec, err := start(t, dir, nil)
	if err != nil || res.Status != workflow.Succeeded {
		t.Fatalf("status %s: %v %v\n%s", res.Status, err, res.Err, rec.logs())
	}
	if got := res.Outputs["RESULT"]; got != "Hello Ada / 7" {
		t.Errorf("RESULT = %#v", got)
	}
	logs := rec.logs()
	for _, want := range []string{
		`DEBUG [call] workflow "child" started, run `,
		"DEBUG [call] child/greet: started (core.log)",
		"INFO [call] child/greet: Hello Ada",
		"DEBUG [call] child/stop: skipped (no incoming link applies)",
		`INFO [call] workflow "child" succeeded in `,
	} {
		if !strings.Contains(logs, want) {
			t.Errorf("missing %q in log:\n%s", want, logs)
		}
	}
	// The called workflow has its own run id; its events are not passed on as events of the caller.
	for _, e := range rec.events {
		if e.RunID != res.RunID {
			t.Errorf("event of another run: %+v", e)
		}
	}
}

func TestRunWorkflowCallFails(t *testing.T) {
	dir := project(t, map[string]string{
		"workflows/child.workflow.yaml": childWorkflow,
		"pipelines/count.pipeline.yaml": "kind: Pipeline\napiVersion: runnel/v1\ntransforms:\n  - { id: rows, type: core.generate-rows, with: { count: 1 } }\n",
		"workflows/parent.workflow.yaml": parent(`      workflow: "${TARGET}"
      params: { NAME: Ada, FAIL: "{{ params.TARGET == 'child' }}", EXTRA: "{{ params.TARGET == 'x' }}" }`),
	})
	for _, tt := range []struct {
		target, want string
	}{
		// Names with variables are looked up when the action runs (ADR 0032).
		{"missing", `unknown workflow "missing"`},
		{"chil", `unknown workflow "chil" (did you mean "child"?)`},
		{"count", `unknown workflow "count" (count is a pipeline)`},
		{"parent", "workflow parent calls itself (parent → parent)"},
		// A value from outside (e.g. a parameter of an http trigger) is a name, never a path.
		{"workflows/child.workflow.yaml", `workflow "workflows/child.workflow.yaml" is a path; use the name: child`},
		{"../secret.workflow.yaml", `workflow "../secret.workflow.yaml" is a path; use the name: secret`},
		{"Child", `invalid workflow name "Child"`},
	} {
		res, _, err := start(t, dir, map[string]string{"TARGET": tt.target})
		if err != nil || res.Status != workflow.Failed || !strings.Contains(res.Err.Error(), tt.want) {
			t.Errorf("%s: %v %v, want containing %q", tt.target, err, res.Err, tt.want)
		}
	}
	// Undeclared parameters are an error for called workflows.
	res, _, _ := start(t, dir, nil)
	if res.Err == nil || !strings.Contains(res.Err.Error(), `workflow child cannot be started: parameter(s) [EXTRA] not declared by workflow "child" (declared: NAME, COUNT, FAIL)`) {
		t.Errorf("undeclared: %v", res.Err)
	}
}

// allowedTargets restricts a target only known at run time (ADR 0008, Nachtrag S25b),
// by name (ADR 0032).
func TestRunWorkflowCallAllowedTargets(t *testing.T) {
	dir := project(t, map[string]string{
		"workflows/child.workflow.yaml": childWorkflow,
		"workflows/other.workflow.yaml": childWorkflow,
		"workflows/parent.workflow.yaml": parent(`      workflow: "${TARGET}"
      allowedTargets: [child*]
      params: { NAME: Ada }`),
	})
	res, _, err := start(t, dir, map[string]string{"TARGET": "child"})
	if err != nil || res.Status != workflow.Succeeded {
		t.Errorf("allowed: %v %v", err, res.Err)
	}
	res, _, err = start(t, dir, map[string]string{"TARGET": "other"})
	want := "workflow other is not one of the allowed targets (child*)"
	if err != nil || res.Status != workflow.Failed || !strings.Contains(res.Err.Error(), want) {
		t.Errorf("not allowed: %v %v", err, res.Err)
	}
}

func TestRunWorkflowCallFailureOfChild(t *testing.T) {
	dir := project(t, map[string]string{
		"workflows/child.workflow.yaml": childWorkflow,
		"workflows/parent.workflow.yaml": parent(`      workflow: child
      params: { NAME: Ada, FAIL: true }`),
	})
	res, rec, _ := start(t, dir, nil)
	if res.Status != workflow.Failed || res.Err == nil || !strings.Contains(res.Err.Error(), "workflow child failed: child gave up") {
		t.Errorf("%s %v\n%s", res.Status, res.Err, rec.logs())
	}
}

func TestRunWorkflowCallCancelled(t *testing.T) {
	dir := project(t, map[string]string{
		"workflows/slow.workflow.yaml":   "kind: Workflow\napiVersion: runnel/v1\nactions:\n  - { id: start, type: core.start }\n  - { id: wait, type: core.wait, with: { duration: 1h } }\nlinks:\n  - { from: start, to: wait }\n",
		"workflows/parent.workflow.yaml": parent(`      workflow: slow`),
	})
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	res, _, err := startCtx(ctx, t, dir, nil)
	if err != nil || res.Status != workflow.Cancelled {
		t.Errorf("status %s: %v %v", res.Status, err, res.Err)
	}
}

func TestRunWorkflowWithoutProject(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "child.workflow.yaml"), []byte(childWorkflow), 0o644); err != nil {
		t.Fatal(err)
	}
	data := []byte(parent("      workflow: child\n      params: { NAME: Bo }"))
	name := filepath.Join(dir, "parent.workflow.yaml")
	p, err := Prepare(Spec{Start: Start{Name: name, Data: data, Actions: actions.Builtin()}})
	if err != nil {
		t.Fatal(err)
	}
	if res := p.Runner.Run(context.Background()); res.Status != workflow.Succeeded || res.Outputs["RESULT"] != "Hello Bo / 3" {
		t.Errorf("%s %v %v", res.Status, res.Err, res.Outputs)
	}
}

// A run that calls another workflow by name (ADR 0032): the building blocks of the
// project are scanned once per run and shared with the called workflow.
func BenchmarkRunWorkflowCall(b *testing.B) {
	benchmarkCall(b, "      workflow: child\n      params: { NAME: Ada }")
}

func benchmarkCall(b *testing.B, with string) {
	dir := b.TempDir()
	files := map[string]string{
		"project.yaml":                      "kind: Project\napiVersion: runnel/v1\nname: test\n",
		"workflows/child.workflow.yaml":     childWorkflow,
		"workflows/parent.workflow.yaml":    parent(with),
		"pipelines/other.pipeline.yaml":     "kind: Pipeline\napiVersion: runnel/v1\ntransforms:\n  - { id: rows, type: core.generate-rows, with: { count: 1 } }\n",
		"environments/dev.environment.yaml": "kind: Environment\napiVersion: runnel/v1\n",
	}
	for name, content := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			b.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			b.Fatal(err)
		}
	}
	file := filepath.Join(dir, "workflows", "parent.workflow.yaml")
	data := []byte(parent(with))
	b.ReportAllocs()
	for b.Loop() {
		p, err := Prepare(Spec{Start: Start{Name: "workflows/parent.workflow.yaml", File: file, Data: data, ProjectDir: dir,
			Actions: actions.Builtin(), Transforms: transforms.Builtin()}})
		if err != nil {
			b.Fatal(err)
		}
		if res := p.Runner.Run(context.Background()); res.Status != workflow.Succeeded {
			b.Fatal(res.Err)
		}
	}
}
