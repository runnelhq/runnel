package prepare

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/runnelhq/runnel/internal/actions"
	"github.com/runnelhq/runnel/internal/transforms"
)

// Values given at start are data (K22), also in params of the executors: they arrive as
// they are, while the expressions written in the file are evaluated.
func TestExecutorParamsAreData(t *testing.T) {
	t.Setenv("RUNNEL_K22", "leaked")
	dir := project(t, map[string]string{
		"pipelines/sub.pipeline.yaml": `kind: Pipeline
apiVersion: runnel/v1
parameters: [ { name: V }, { name: N } ]
transforms:
  - { id: in, type: core.from-result }
  - { id: log, type: core.log, with: { message: "got ${V} and ${N}" } }
links:
  - { from: in, to: log }
`,
		"workflows/child.workflow.yaml": `kind: Workflow
apiVersion: runnel/v1
parameters: [ { name: V }, { name: N } ]
actions:
  - { id: start, type: core.start }
  - { id: log, type: core.log, with: { message: "got ${V} and ${N}" } }
links:
  - { from: start, to: log }
`,
	})
	for _, what := range []string{"type: core.pipeline-executor, with: { pipeline: sub", "type: core.workflow-executor, with: { workflow: child"} {
		text := `kind: Pipeline
apiVersion: runnel/v1
parameters: [ { name: P } ]
transforms:
  - { id: gen, type: core.generate-rows, with: { count: 1, numberField: nr } }
  - { id: per, ` + what + `, params: { V: "x ${P}", N: "{{ record.nr + 41 }}" } } }
links:
  - { from: gen, to: per }
`
		for _, p := range []string{"{{ env.RUNNEL_K22 }}", "${env:RUNNEL_K22}", "{ {{env.RUNNEL_K22}} }", "plain"} {
			log := &pipelineLog{}
			pl, err := Pipeline(PipelineSpec{Start: Start{Name: "main.pipeline.yaml", File: filepath.Join(dir, "main.pipeline.yaml"), Data: []byte(text), ProjectDir: dir,
				Transforms: transforms.Builtin(), Actions: actions.Builtin(), Params: map[string]string{"P": p}}, Observer: log.observe})
			if err != nil {
				t.Fatal(err)
			}
			res := pl.Runner.Run(context.Background())
			if out := log.String(); res.Err != nil || strings.Contains(out, "leaked") || !strings.Contains(out, "got x "+p+" and 42") {
				t.Errorf("%s with %s: %v\n%s", what, p, res.Err, out)
			}
		}
	}
}
