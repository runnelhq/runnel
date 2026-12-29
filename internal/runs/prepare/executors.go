package prepare

import (
	"context"
	"log/slog"
	"path/filepath"

	"github.com/runnelhq/runnel/internal/check"
	"github.com/runnelhq/runnel/internal/record"
	"github.com/runnelhq/runnel/internal/transform"
)

// Workflows of core.workflow-executor (ADR 0021, section 4): the transform runs a
// workflow of the project once per record or group, in the same project and environment,
// with only the parameters it gives. Like a workflow called by core.run-workflow, its log
// goes to the log of the transform, prefixed with "<workflow>/<action>: ".

// workflows returns what prepares the workflows of the executors of the run of spec.
func (spec PipelineSpec) workflows(envName string) transform.Workflows {
	file := spec.pipelineFile()
	chain := spec.callers()
	return func(call transform.WorkflowCall) (transform.CalledWorkflow, error) {
		if spec.blocks == nil {
			// Looked up once, for the first call; the others share them.
			spec.blocks = check.Blocks(spec.ProjectDir, file)
		}
		t, err := check.FindWorkflow(spec.blocks, chain, call)
		if err != nil {
			return nil, err
		}
		if call.Check || spec.Actions == nil {
			return check.StaticWorkflow(t.Outputs), nil
		}
		return &calledWorkflow{t: t, spec: Spec{
			Name: t.Path, Data: t.Data, File: filepath.FromSlash(t.File), ProjectDir: spec.ProjectDir, Env: envName, Params: call.Params,
			Registry: spec.Actions, Transforms: spec.Registry, Secrets: spec.Secrets, TriggerData: spec.TriggerData,
			blocks: spec.blocks, chain: chain, strict: true, state: spec.state,
		}}, nil
	}
}

// calledWorkflow is the workflow of an executor, prepared to run with the parameters of
// one run.
type calledWorkflow struct {
	t    *check.WorkflowTarget
	spec Spec
}

func (w *calledWorkflow) Outputs() record.Schema { return w.t.Outputs }

func (w *calledWorkflow) Run(ctx context.Context, log func(slog.Level, string)) (transform.WorkflowRun, error) {
	spec := w.spec
	spec.Observer = forward(log)
	res, err := runCalled(ctx, spec, w.t.Name)
	return transform.WorkflowRun{RunID: res.RunID, Outputs: res.Outputs}, err
}
