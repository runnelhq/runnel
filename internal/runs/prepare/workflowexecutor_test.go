package prepare

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/runnelhq/runnel/internal/actions"
	"github.com/runnelhq/runnel/internal/engine/pipeline"
	"github.com/runnelhq/runnel/internal/engine/workflow"
	"github.com/runnelhq/runnel/internal/record"
	"github.com/runnelhq/runnel/internal/transforms"
)

// workflowExecutorPipeline runs the workflow child once per record (ADR 0021, section
// 4): its outputs go to sent, a record per run to runs, the records to done, those of
// the failed runs to failed. The third record makes child fail.
func workflowExecutorPipeline(with string) string {
	return fmt.Sprintf(`kind: Pipeline
apiVersion: runnel/v1
transforms:
  - { id: gen, type: core.generate-rows, with: { count: "5", numberField: nr } }
  - { id: name, type: core.calculate, with: { fields: [ { name: name, value: "n{{ record.nr }}" }, { name: fail, value: "{{ record.nr == 3 }}" } ] } }
  - id: per
    type: core.workflow-executor
    with:
%s
  - { id: sent, type: core.to-result }
  - { id: runs, type: core.dummy }
  - { id: done, type: core.dummy }
  - { id: failed, type: core.dummy }
links:
  - { from: gen, to: name }
  - { from: name, to: per }
  - { from: per, to: sent }
  - { from: per, to: runs }
  - { from: per, to: done }
  - { from: per, to: failed, type: error }
`, with)
}

const workflowExecutorWith = `      workflow: child
      params: { NAME: "{{ record.name }}", COUNT: "{{ record.nr }}", FAIL: "{{ record.fail }}" }
      outputs: sent
      results: runs`

// prepareWith prepares pipelines/main.pipeline.yaml of dir with the action types.
func prepareWith(t *testing.T, dir string) (*PreparedPipeline, *pipelineLog, error) {
	t.Helper()
	file := filepath.Join(dir, "pipelines", "main.pipeline.yaml")
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	log := &pipelineLog{}
	p, err := Pipeline(PipelineSpec{Start: Start{Name: "pipelines/main.pipeline.yaml", File: file, Data: data, ProjectDir: dir,
		Transforms: transforms.Builtin(), Actions: actions.Builtin()}, Observer: log.observe})
	return p, log, err
}

func TestWorkflowExecutor(t *testing.T) {
	dir := project(t, map[string]string{
		"workflows/child.workflow.yaml": childWorkflow,
		"pipelines/main.pipeline.yaml":  workflowExecutorPipeline(workflowExecutorWith),
	})
	p, log, err := prepareWith(t, dir)
	if err != nil {
		t.Fatal(err)
	}
	// outputs get the outputs the workflow declares, with their types.
	if s, _ := p.Runner.Schema("sent"); fmt.Sprint(s.Fields) != fmt.Sprint([]record.FieldDef{{Name: "GREETING", Type: record.String}, {Name: "DOUBLE", Type: record.Int}}) {
		t.Errorf("outputs schema %+v", s)
	}
	if s, _ := p.Runner.Schema("runs"); strings.Join(s.Names(), ",") != "runId,status,durationMs,error,COUNT,FAIL,NAME" {
		t.Errorf("results schema %+v", s)
	}
	res := p.Runner.Run(context.Background())
	if res.Status != pipeline.Succeeded {
		t.Fatalf("%s: %v\n%s", res.Status, res.Err, log)
	}
	if c := res.Counts; c["per"].Read != 5 || c["sent"].Read != 4 || c["runs"].Read != 5 || c["done"].Read != 4 || c["failed"].Read != 1 {
		t.Fatalf("counts %+v\n%s", c, log)
	}
	if got := fmt.Sprint(res.Rows[1].Map()); got != "map[DOUBLE:4 GREETING:Hello n2]" {
		t.Errorf("outputs %s", got)
	}
	// The log of the workflow goes to the log of the transform.
	for _, want := range []string{"[per] child/greet: Hello n1", "5 runs of workflow child: 4 succeeded, 1 failed"} {
		if !strings.Contains(log.String(), want) {
			t.Errorf("log without %q:\n%s", want, log)
		}
	}
}

func TestWorkflowExecutorChecks(t *testing.T) {
	for _, tt := range []struct {
		name, with, want string
	}{
		{"unknown", "      workflow: chlid", `unknown workflow "chlid"`},
		{"undeclared", "      workflow: child\n      params: { NAME: a, COLOR: \"{{ record.name }}\" }", "parameter COLOR is not declared by workflow child (declared: NAME, COUNT, FAIL)"},
		{"missing", "      workflow: child", "missing required parameter NAME of workflow child"},
		{"invalid", "      workflow: child\n      params: { NAME: a, COUNT: zwei }", "parameter COUNT (int)"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := project(t, map[string]string{
				"workflows/child.workflow.yaml": childWorkflow,
				"pipelines/main.pipeline.yaml":  workflowExecutorPipeline(tt.with),
			})
			if _, _, err := prepareWith(t, dir); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("err %v, want %q", err, tt.want)
			}
		})
	}
}

// A workflow that runs a pipeline whose executor runs the workflow again would call
// itself without end; the pipeline cannot start.
func TestWorkflowExecutorCallsItself(t *testing.T) {
	dir := project(t, map[string]string{
		"workflows/parent.workflow.yaml": parent("      workflow: child\n      params: { NAME: a }"),
		"workflows/child.workflow.yaml": `kind: Workflow
apiVersion: runnel/v1
parameters:
  - { name: NAME }
actions:
  - { id: start, type: core.start }
  - { id: run, type: core.run-pipeline, with: { pipeline: main } }
links:
  - { from: start, to: run }
`,
		"pipelines/main.pipeline.yaml": workflowExecutorPipeline("      workflow: child\n      params: { NAME: \"{{ record.name }}\" }"),
	})
	res, rec, err := start(t, dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != workflow.Failed || !strings.Contains(res.Err.Error(), "workflow child calls itself (parent → child → main → child)") {
		t.Errorf("%s: %v\n%s", res.Status, res.Err, rec.logs())
	}
}

// Without the action types (e.g. the tests of a pipeline), the workflow is checked, but
// the run of the executor fails.
func TestWorkflowExecutorWithoutActions(t *testing.T) {
	dir := project(t, map[string]string{
		"workflows/child.workflow.yaml": childWorkflow,
		"pipelines/main.pipeline.yaml":  workflowExecutorPipeline(workflowExecutorWith),
	})
	p, log, err := prepareMain(t, dir)
	if err != nil {
		t.Fatal(err)
	}
	if res := p.Runner.Run(context.Background()); res.Status != pipeline.Succeeded || res.Counts["failed"].Read != 5 {
		t.Errorf("%s %v %+v\n%s", res.Status, res.Err, res.Counts, log)
	}
}

func BenchmarkWorkflowExecutor(b *testing.B) {
	const count = 1000
	with := "      workflow: child\n      params: { NAME: \"{{ record.name }}\", COUNT: \"{{ record.nr }}\" }\n      outputs: sent"
	for _, bb := range []struct{ name, with string }{{"record", ""}, {"group100", "\n      groupBy: size\n      groupSize: 100"}} {
		b.Run(bb.name, func(b *testing.B) {
			main := strings.Replace(workflowExecutorPipeline(with+bb.with), `count: "5"`, fmt.Sprintf("count: %q", fmt.Sprint(count)), 1)
			dir := project(b, map[string]string{"workflows/child.workflow.yaml": childWorkflow, "pipelines/main.pipeline.yaml": main})
			file := filepath.Join(dir, "pipelines", "main.pipeline.yaml")
			b.ReportAllocs()
			for range b.N {
				p, err := Pipeline(PipelineSpec{Start: Start{Name: "pipelines/main.pipeline.yaml", File: file, Data: []byte(main), ProjectDir: dir,
					Transforms: transforms.Builtin(), Actions: actions.Builtin()}})
				if err != nil {
					b.Fatal(err)
				}
				if res := p.Runner.Run(context.Background()); res.Status != pipeline.Succeeded || res.Counts["done"].Read != count {
					b.Fatalf("%s %v %+v", res.Status, res.Err, res.Counts)
				}
			}
			b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N*count), "ns/record")
		})
	}
}
