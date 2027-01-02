package prepare

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/runnelhq/runnel/internal/actions"
	"github.com/runnelhq/runnel/internal/engine/pipeline"
	"github.com/runnelhq/runnel/internal/engine/workflow"
	"github.com/runnelhq/runnel/internal/state"
	"github.com/runnelhq/runnel/internal/transforms"
)

// markWorkflow reads the key n, sets it to the parameter N and fails afterwards if FAIL is set.
const markWorkflow = `kind: Workflow
apiVersion: runnel/v1
parameters:
  - { name: N, type: int, default: "1" }
  - { name: FAIL, type: bool, default: "false" }
outputs:
  - { name: BEFORE, type: int, value: "{{ results.get.output.value }}" }
  - { name: FOUND, type: bool, value: "{{ results.get.output.found }}" }
actions:
  - { id: start, type: core.start }
  - { id: get, type: core.get-state, with: { key: n, type: int, default: 0 } }
  - { id: set, type: core.set-state, with: { key: n, value: "{{ params.N }}" } }
  - { id: stop, type: core.abort, with: { message: gave up } }
links:
  - { from: start, to: get }
  - { from: get, to: set }
  - { from: set, to: stop, when: "{{ params.FAIL }}" }
`

func runState(t *testing.T, dir string, cfg state.Config, params map[string]string) (workflow.Result, *recorder) {
	t.Helper()
	file := filepath.Join(dir, "workflows", "parent.workflow.yaml")
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	rec := &recorder{}
	p, err := Prepare(Spec{Start: Start{Name: "workflows/parent.workflow.yaml", File: file, Data: data, ProjectDir: dir, Params: params, State: cfg,
		Actions: actions.Builtin(), Transforms: transforms.Builtin()}, Observer: rec.observe})
	if err != nil {
		t.Fatal(err)
	}
	return p.Runner.Run(context.Background()), rec
}

// stored returns the value the next run sees.
func stored(t *testing.T, cfg state.Config, key string) any {
	t.Helper()
	e, _, err := state.New(cfg, state.Run{}).Get(t.Context(), key)
	if err != nil {
		t.Fatal(err)
	}
	return e.Value
}

func TestStateBetweenRuns(t *testing.T) {
	dir := project(t, map[string]string{"workflows/parent.workflow.yaml": markWorkflow})
	cfg := state.Config{Dir: t.TempDir()}
	for i, x := range []struct {
		cfg          state.Config
		n, fail      string
		before, next int64
		found        bool
	}{
		{cfg: cfg, n: "5", fail: "false", before: 0, next: 5},
		{cfg: cfg, n: "6", fail: "true", next: 5}, // a failed run changes nothing
		{cfg: state.Config{Dir: cfg.Dir, NoSave: "--no-state"}, n: "7", fail: "false", before: 5, next: 5, found: true},
		{cfg: state.Config{Empty: true}, n: "8", fail: "false", before: 0, next: 5},
		{cfg: cfg, n: "9", fail: "false", before: 5, next: 9, found: true},
	} {
		res, rec := runState(t, dir, x.cfg, map[string]string{"N": x.n, "FAIL": x.fail})
		if failed := res.Status == workflow.Failed; failed != (x.fail == "true") {
			t.Fatalf("%d: %s %v\n%s", i, res.Status, res.Err, rec.logs())
		}
		if x.fail == "false" && (res.Outputs["BEFORE"] != x.before || res.Outputs["FOUND"] != x.found) {
			t.Errorf("%d: outputs %v", i, res.Outputs)
		}
		if got := stored(t, cfg, "n"); got != x.next {
			t.Errorf("%d: stored %v, want %d", i, got, x.next)
		}
		if note := strings.Contains(rec.logs(), `state "n" not saved: --no-state`); note != (x.cfg.NoSave != "") {
			t.Errorf("%d: log\n%s", i, rec.logs())
		}
	}
}

// A cancelled run keeps the old state, also when the value was set already.
func TestStateCancelled(t *testing.T) {
	wf := strings.Replace(markWorkflow, `type: core.abort, with: { message: gave up }`, `type: core.wait, with: { duration: 1m }`, 1)
	dir := project(t, map[string]string{"workflows/parent.workflow.yaml": wf})
	cfg := state.Config{Dir: t.TempDir()}
	data := []byte(wf)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	p, err := Prepare(Spec{Start: Start{Name: "workflows/parent.workflow.yaml", Data: data, ProjectDir: dir, Params: map[string]string{"FAIL": "true"}, State: cfg,
		Actions: actions.Builtin(), Transforms: transforms.Builtin()}, Observer: func(e workflow.Event) {
		if e.Kind == workflow.ActionStarted && e.ActionID == "stop" {
			cancel()
		}
	}})
	if err != nil {
		t.Fatal(err)
	}
	if res := p.Runner.Run(ctx); res.Status != workflow.Cancelled {
		t.Errorf("%s: %v", res.Status, res.Err)
	}
	if got := stored(t, cfg, "n"); got != nil {
		t.Errorf("stored %v", got)
	}
}

// The state cannot be stored: the run has failed.
func TestStateNotSaved(t *testing.T) {
	dir := project(t, map[string]string{"workflows/parent.workflow.yaml": markWorkflow})
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	// The folder of the state is below a file. Reading finds nothing, or fails already.
	res, _ := runState(t, dir, state.Config{Dir: filepath.Join(file, "x")}, nil)
	if res.Status != workflow.Failed || res.Err == nil {
		t.Errorf("%s: %v", res.Status, res.Err)
	}

	// Another run stores the key while this one runs: it fails and names that run.
	cfg := state.Config{Dir: t.TempDir()}
	var last workflow.Event
	p, err := Prepare(Spec{Start: Start{Name: "parent", Data: []byte(markWorkflow), ProjectDir: dir, State: cfg,
		Actions: actions.Builtin(), Transforms: transforms.Builtin()}, Observer: func(e workflow.Event) {
		last = e
		if e.Kind == workflow.ActionFinished && e.ActionID == "set" {
			other := state.New(cfg, state.Run{ID: "OTHER"})
			if err := other.Set(context.Background(), "n", 2); err != nil {
				t.Error(err)
			}
			if err := other.Finish(context.Background(), func(slog.Level, string) {}); err != nil {
				t.Error(err)
			}
		}
	}})
	if err != nil {
		t.Fatal(err)
	}
	res = p.Runner.Run(t.Context())
	want := `the state was not saved: "n" was changed by run OTHER after this run had read it`
	if res.Status != workflow.Failed || res.Err == nil || res.Err.Error() != want || res.Outputs != nil {
		t.Errorf("%s: %v %v", res.Status, res.Err, res.Outputs)
	}
	if last.Kind != workflow.RunFinished || last.Status != workflow.Failed {
		t.Errorf("last event %+v", last)
	}
	if got := stored(t, cfg, "n"); got != int64(2) {
		t.Errorf("stored %v", got)
	}
}

// The state of a called workflow belongs to the outer run: it is stored at its end, and
// that of a failed call is dropped, also if the caller handles the failure.
func TestStateCalled(t *testing.T) {
	const caller = `kind: Workflow
apiVersion: runnel/v1
parameters:
  - { name: FAIL, default: "false" }
  - { name: ABORT, type: bool, default: "false" }
actions:
  - { id: start, type: core.start }
  - { id: call, type: core.run-workflow, with: { workflow: mark, params: { N: "5", FAIL: "${FAIL}" } } }
  - { id: handled, type: core.log, with: { message: handled } }
  - { id: stop, type: core.abort, with: { message: gave up } }
links:
  - { from: start, to: call }
  - { from: call, to: handled, when: failure }
  - { from: call, to: stop, when: "{{ params.ABORT }}" }
`
	dir := project(t, map[string]string{"workflows/parent.workflow.yaml": caller, "workflows/mark.workflow.yaml": markWorkflow})
	for name, x := range map[string]struct {
		params map[string]string
		status workflow.Status
		want   any
	}{
		"succeeded":    {nil, workflow.Succeeded, int64(5)},
		"call failed":  {map[string]string{"FAIL": "true"}, workflow.Succeeded, nil},
		"outer failed": {map[string]string{"ABORT": "true"}, workflow.Failed, nil},
	} {
		cfg := state.Config{Dir: t.TempDir()}
		res, rec := runState(t, dir, cfg, x.params)
		if res.Status != x.status {
			t.Errorf("%s: %s %v\n%s", name, res.Status, res.Err, rec.logs())
		}
		if got := stored(t, cfg, "n"); got != x.want {
			t.Errorf("%s: stored %v, want %v", name, got, x.want)
		}
	}
}

// A pipeline stores what the workflows of its core.workflow-executor set, those of the
// failed runs excepted; the same when a workflow calls the pipeline.
func TestStatePipeline(t *testing.T) {
	child := strings.NewReplacer("key: n,", `key: "n{{ params.N }}",`).Replace(markWorkflow)
	pl := `kind: Pipeline
apiVersion: runnel/v1
transforms:
  - { id: gen, type: core.generate-rows, with: { count: "3", numberField: nr } }
  - id: per
    type: core.workflow-executor
    with: { workflow: child, params: { N: "{{ record.nr }}", FAIL: "{{ record.nr == 2 }}" } }
  - { id: done, type: core.dummy }
  - { id: failed, type: core.dummy }
links:
  - { from: gen, to: per }
  - { from: per, to: done }
  - { from: per, to: failed, type: error }
`
	dir := project(t, map[string]string{
		"workflows/child.workflow.yaml": child,
		"pipelines/main.pipeline.yaml":  pl,
		"workflows/parent.workflow.yaml": "kind: Workflow\napiVersion: runnel/v1\nactions:\n  - { id: start, type: core.start }\n" +
			"  - { id: call, type: core.run-pipeline, with: { pipeline: main } }\nlinks:\n  - { from: start, to: call }\n",
	})
	check := func(name string, cfg state.Config) {
		t.Helper()
		if a, b, c := stored(t, cfg, "n1"), stored(t, cfg, "n2"), stored(t, cfg, "n3"); a != int64(1) || b != nil || c != int64(3) {
			t.Errorf("%s: stored %v %v %v", name, a, b, c)
		}
	}
	cfg := state.Config{Dir: t.TempDir()}
	p, err := Pipeline(PipelineSpec{Start: Start{Name: "pipelines/main.pipeline.yaml", Data: []byte(pl), ProjectDir: dir, State: cfg,
		Transforms: transforms.Builtin(), Actions: actions.Builtin()}})
	if err != nil {
		t.Fatal(err)
	}
	if res := p.Runner.Run(t.Context()); res.Status != pipeline.Succeeded {
		t.Fatalf("%s: %v", res.Status, res.Err)
	}
	check("pipeline", cfg)

	cfg = state.Config{Dir: t.TempDir()}
	if res, rec := runState(t, dir, cfg, nil); res.Status != workflow.Succeeded {
		t.Fatalf("%s: %v\n%s", res.Status, res.Err, rec.logs())
	}
	check("called pipeline", cfg)
}

// A secret of a called workflow is refused too, and there is no state without a project.
func TestStateRefused(t *testing.T) {
	t.Setenv("RUNNEL_TEST_PW", "Pa55word!")
	wf := `kind: Workflow
apiVersion: runnel/v1
actions:
  - { id: start, type: core.start }
  - { id: set, type: core.set-state, with: { key: pw, value: "x ${secret:RUNNEL_TEST_PW}" } }
links:
  - { from: start, to: set }
`
	dir := project(t, map[string]string{"workflows/parent.workflow.yaml": wf})
	if err := os.WriteFile(filepath.Join(dir, "project.yaml"), []byte("kind: Project\napiVersion: runnel/v1\nname: t\nsecretStore: env\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	data := []byte(wf)
	cfg := state.Config{Dir: t.TempDir()}
	if p, err := Prepare(Spec{Start: Start{Name: "parent", Data: data, ProjectDir: dir, State: cfg, Actions: actions.Builtin(), Transforms: transforms.Builtin()}}); err == nil {
		if res := p.Runner.Run(t.Context()); res.Err == nil || strings.Contains(res.Err.Error(), "Pa55word!") {
			t.Errorf("a secret was accepted or shown: %v", res.Err)
		}
	}
	if got := stored(t, cfg, "pw"); got != nil {
		t.Errorf("stored %v", got)
	}

	p, err := Prepare(Spec{Start: Start{Name: "parent", Data: []byte(markWorkflow), State: cfg, Actions: actions.Builtin(), Transforms: transforms.Builtin()}})
	if err != nil {
		t.Fatal(err)
	}
	if res := p.Runner.Run(t.Context()); res.Err == nil || !strings.Contains(res.Err.Error(), "the file belongs to no project") {
		t.Errorf("without a project: %v", res.Err)
	}
}

// Several values are read and set by one action (S166), with values from expressions.
func TestStateValuesBetweenRuns(t *testing.T) {
	dir := project(t, map[string]string{"workflows/parent.workflow.yaml": `kind: Workflow
apiVersion: runnel/v1
parameters:
  - { name: N, type: int, default: "1" }
outputs:
  - { name: BEFORE, value: "{{ results.get.output.values.n }} {{ results.get.output.values.text }} {{ results.get.output.found.n }}" }
actions:
  - { id: start, type: core.start }
  - { id: get, type: core.get-state, with: { values: [{ name: n, key: "k.{{ 'n' }}", type: int, default: 0 }, { name: text, key: k.text, default: none }] } }
  - { id: set, type: core.set-state, with: { values: [{ key: k.n, value: "{{ params.N }}" }, { key: k.text, value: "t{{ params.N }}" }] } }
links:
  - { from: start, to: get }
  - { from: get, to: set }
`})
	cfg := state.Config{Dir: t.TempDir()}
	for i, want := range []string{"0 none false", "1 t1 true"} {
		res, _ := runState(t, dir, cfg, map[string]string{"N": string(rune('1' + i))})
		if res.Status != workflow.Succeeded || res.Outputs["BEFORE"] != want {
			t.Errorf("run %d: %v %v, want %q", i+1, res.Status, res.Outputs, want)
		}
	}
	if v := stored(t, cfg, "k.n"); fmt.Sprint(v) != "2" {
		t.Errorf("stored %v", v)
	}
}
