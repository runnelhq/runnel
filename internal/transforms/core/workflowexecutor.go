package core

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/record"
	"github.com/runnelhq/runnel/internal/transform"
)

// core.workflow-executor runs a workflow of the project once per record or group (ADR
// 0021, section 4), like core.pipeline-executor: the parameters can come from the first
// record of the group, the workflow gets no records. The outputs of a run that succeeded
// go as one record to the transform named by outputs, a record per run to that of
// results; the other data links get the records once their run has succeeded (main),
// those of a run that fails go to the error link. copies runs that many workflows at
// once.
var workflowExecutorDefinition = transform.Definition{
	Parallel:     true,
	Type:         "core.workflow-executor",
	Category:     transform.CategoryExecution,
	Reach:        action.ByContent,
	Label:        "Workflow Executor",
	Description:  "Runs a workflow of the project once per record or group, with parameters from the record",
	Example:      "workflow: send-invoice\nparams:\n  KDNR: \"{{ record.kdnr }}\"\noutputs: sent\nresults: runs\n",
	Config:       workflowExecutor{},
	New:          newWorkflowExecutor,
	RecordErrors: true,
	Reference: action.Reference{
		Records: "Runs the workflow once for each record, or with groupBy once for each group of records (size: groupSize records; field: records in a row with the same value of groupField); params see the first record of the group, the workflow gets no records. The outputs of a run that succeeded go as one record to the transform of outputs, with a field per output of the workflow; one record per run (runId, status, durationMs, error and the parameters) goes to that of results; the other data links get the records unchanged once their run has succeeded.",
		Errors:  "The records of a run that fails (parameters not valid, the workflow fails or cannot be started) go to the error link; without one, the pipeline stops.",
		Limits:  []string{"copies runs that many workflows at once; each copy forms its own groups.", "A group holds at most 100,000 records in memory until its run ends; groupSize is at most that.", "Workflows and pipelines run within each other at most 10 levels deep."},
	},
}

type workflowExecutor struct {
	Workflow       string         `json:"workflow" doc:"Workflow to run per record, by name (its file name without .workflow.yaml)" schema:"required,example=send-invoice"`
	Params         map[string]any `json:"params" doc:"Values for the parameters of the workflow, by name; {{ … }} is evaluated per record, e.g. {{ record.kdnr }}" schema:"expressions"`
	Outputs        string         `json:"outputs" doc:"Transform for one record per run that succeeded, with the outputs of the workflow as fields; a data link must lead there. The other data links get the records unchanged" schema:"format=runnel-target,example=sent"`
	Results        string         `json:"results" doc:"Transform for one record per run: runId, status, durationMs, error and the parameters; a data link must lead there" schema:"format=runnel-target,example=runs"`
	executorGroups `json:""`

	ex        executor
	workflows transform.Workflows
}

func newWorkflowExecutor(with map[string]any) (transform.Transform, error) {
	t := &workflowExecutor{}
	if err := transform.DecodeConfig(with, t); err != nil {
		return nil, err
	}
	if err := checkCalledName(model.KindWorkflow, t.Workflow); err != nil {
		return nil, &transform.FieldError{Field: "workflow", Err: err}
	}
	var err error
	if t.ex, err = newExecutor("workflow", t.Workflow, t.Params, t.Results, t.executorGroups); err != nil {
		return nil, err
	}
	return t, nil
}

// Init checks the workflow and its parameters; the records for outputs get the outputs
// it declares, the other links the incoming records.
func (t *workflowExecutor) Init(ic *transform.InitContext) (record.Schema, error) {
	t.ex.init(ic, executorOutput{"outputs", t.Outputs})
	if ic.Workflows == nil {
		return ic.In, nil // e.g. the schemas of a test: not checked
	}
	t.workflows = ic.Workflows
	w, err := ic.Workflows(transform.WorkflowCall{Name: t.Workflow, Params: maps.Clone(t.ex.fixed), Later: t.ex.later(), Check: true})
	if err != nil {
		ic.Error("workflow", err.Error())
		return ic.In, nil
	}
	if t.Outputs != "" {
		out := w.Outputs()
		if len(out.Fields) == 0 {
			ic.Warn("outputs", fmt.Sprintf("workflow %s declares no outputs, so the records for outputs have no fields", t.Workflow))
		}
		ic.SchemaTo(t.Outputs, out)
	}
	return ic.In, nil
}

func (t *workflowExecutor) Process(ctx context.Context, in <-chan transform.Batch, out *transform.Output) error {
	if t.workflows == nil {
		if err := ctx.Err(); err != nil {
			return err
		}
		return errors.New("running workflows is not available here")
	}
	n, err := t.ex.process(ctx, in, out, t.run)
	if err != nil || n.runs == 0 {
		return err // a copy without records has nothing to report
	}
	out.Logf(slog.LevelInfo, "%d runs of workflow %s: %d succeeded, %d failed", n.runs, t.Workflow, n.runs-n.failed, n.failed)
	return nil
}

// run runs the workflow once with the parameters of the group and passes its outputs to
// outputs.
func (t *workflowExecutor) run(ctx context.Context, out *transform.Output, _ []record.Record, params map[string]string) (string, []any, error) {
	w, err := t.workflows(transform.WorkflowCall{Name: t.Workflow, Params: params})
	if err != nil {
		return "", nil, err
	}
	run, err := w.Run(ctx, func(l slog.Level, msg string) { out.Logf(l, "%s", msg) })
	if err != nil || t.Outputs == "" {
		return run.RunID, nil, err
	}
	schema := w.Outputs()
	fields := make([]record.Field, 0, len(schema.Fields))
	for _, f := range schema.Fields {
		v, err := record.Normalize(run.Outputs[f.Name])
		if err != nil {
			return run.RunID, nil, fmt.Errorf("output %s: %w", f.Name, err)
		}
		fields = append(fields, record.Field{Name: f.Name, Value: v})
	}
	return run.RunID, nil, out.EmitTo(t.Outputs, record.New(fields...))
}
