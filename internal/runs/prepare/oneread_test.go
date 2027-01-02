package prepare

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/runnelhq/runnel/internal/actions"
	"github.com/runnelhq/runnel/internal/engine/workflow"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/transforms"
)

const callingWorkflow = `kind: Workflow
apiVersion: runnel/v1
outputs:
  - { name: TEXT, value: "{{ results.child.output.TEXT }}" }
actions:
  - { id: start, type: core.start }
  - { id: child, type: core.run-workflow, with: { workflow: child } }
  - { id: pipe, type: core.run-pipeline, with: { pipeline: outer } }
  - { id: read, type: db.query, with: { connection: shop, sql: "SELECT 1 AS n" } }
links:
  - { from: start, to: child }
  - { from: child, to: pipe }
  - { from: pipe, to: read }
`

// callingFiles are a workflow with everything that looks up building blocks: a called
// workflow, a composite action, a called pipeline with a mapping and an executor, and a
// connection.
func callingFiles() map[string]string {
	return map[string]string{
		"workflows/main.workflow.yaml": callingWorkflow,
		"workflows/child.workflow.yaml": `kind: Workflow
apiVersion: runnel/v1
outputs:
  - { name: TEXT, value: first }
actions:
  - { id: start, type: core.start }
  - { id: say, type: project.say, with: { text: hello } }
links:
  - { from: start, to: say }
`,
		"actions/say.action.yaml": `kind: Action
apiVersion: runnel/v1
label: Say
with:
  text: { type: string }
actions:
  - { id: start, type: core.start }
  - { id: log, type: core.log, with: { message: "{{ with.text }}" } }
links:
  - { from: start, to: log }
`,
		"connections/shop.connection.yaml": "kind: Connection\napiVersion: runnel/v1\ntype: sqlite\nwith: { path: shop.db }\n",
		"pipelines/outer.pipeline.yaml": `kind: Pipeline
apiVersion: runnel/v1
transforms:
  - { id: gen, type: core.generate-rows, with: { count: 2, numberField: n } }
  - { id: map, type: core.run-pipeline, with: { pipeline: inner } }
  - { id: run, type: core.workflow-executor, with: { workflow: child } }
links:
  - { from: gen, to: map }
  - { from: map, to: run }
`,
		"pipelines/inner.pipeline.yaml": `kind: Pipeline
apiVersion: runnel/v1
transforms:
  - { id: in, type: core.from-result }
  - { id: out, type: core.to-result }
links:
  - { from: in, to: out }
`,
	}
}

// runMain prepares and runs the workflow main of the project in dir.
func runMain(t testing.TB, dir string) workflow.Result {
	t.Helper()
	file := filepath.Join(dir, "workflows", "main.workflow.yaml")
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	p, err := Prepare(Spec{Start: Start{Name: "workflows/main.workflow.yaml", File: file, Data: data, ProjectDir: dir,
		Actions: actions.Builtin(), Transforms: transforms.Builtin()}})
	if err != nil {
		t.Fatal(err)
	}
	res := p.Runner.Run(context.Background())
	if res.Status != workflow.Succeeded {
		t.Fatalf("%s: %v", res.Status, res.Err)
	}
	return res
}

// A run walks the project folder once, however many workflows, pipelines and composite
// actions it calls (ADR 0032).
func TestOneWalkPerRun(t *testing.T) {
	dir := project(t, callingFiles())
	before := model.ProjectScans()
	runMain(t, dir)
	if n := model.ProjectScans() - before; n != 1 {
		t.Errorf("the project folder was walked %d times, want 1", n)
	}

	data, err := os.ReadFile(filepath.Join(dir, "pipelines", "outer.pipeline.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	before = model.ProjectScans()
	p, err := Pipeline(PipelineSpec{Start: Start{Name: "pipelines/outer.pipeline.yaml", Data: data, ProjectDir: dir, Transforms: transforms.Builtin(), Actions: actions.Builtin()}})
	if err != nil {
		t.Fatal(err)
	}
	if res := p.Runner.Run(context.Background()); res.Err != nil {
		t.Fatal(res.Err)
	}
	if n := model.ProjectScans() - before; n != 1 {
		t.Errorf("pipeline: the project folder was walked %d times, want 1", n)
	}
}

// Each run sees the files as they are when it starts: a changed one, and one moved to
// another folder just before.
func TestRunSeesFilesSavedBefore(t *testing.T) {
	dir := project(t, callingFiles())
	if got := runMain(t, dir).Outputs["TEXT"]; got != "first" {
		t.Fatalf("output %v", got)
	}
	child := filepath.Join(dir, "workflows", "child.workflow.yaml")
	data, err := os.ReadFile(child)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(child); err != nil {
		t.Fatal(err)
	}
	moved := filepath.Join(dir, "sub", "child.workflow.yaml")
	if err := os.MkdirAll(filepath.Dir(moved), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(moved, []byte(strings.Replace(string(data), "value: first", "value: second", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := runMain(t, dir).Outputs["TEXT"]; got != "second" {
		t.Errorf("output %v, want that of the file saved just before the start", got)
	}
}

// BenchmarkStartLargeFolder measures a run in a project with 10,000 other files, alone and
// with a called workflow (#911).
//
//	go test ./internal/runs/prepare -run XXX -bench StartLargeFolder -benchmem
func BenchmarkStartLargeFolder(b *testing.B) {
	const small = "kind: Workflow\napiVersion: runnel/v1\nactions:\n  - { id: start, type: core.start }\n"
	const calls = small + "  - { id: call, type: core.run-workflow, with: { workflow: small } }\nlinks:\n  - { from: start, to: call }\n"
	for _, c := range []struct{ name, main string }{{"alone", small}, {"calls", calls}} {
		b.Run(c.name, func(b *testing.B) {
			dir := project(b, map[string]string{"workflows/main.workflow.yaml": c.main, "workflows/small.workflow.yaml": small, "done/x.csv": ""})
			for i := range 10_000 {
				if err := os.WriteFile(filepath.Join(dir, "done", fmt.Sprintf("order-%05d.csv", i)), nil, 0o644); err != nil {
					b.Fatal(err)
				}
			}
			for b.Loop() {
				runMain(b, dir)
			}
		})
	}
}
