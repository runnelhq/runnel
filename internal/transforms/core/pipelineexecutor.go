package core

import (
	"fmt"
	"maps"
	"sync"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/record"
	"github.com/runnelhq/runnel/internal/transform"
)

// core.pipeline-executor runs another pipeline of the project once per record or group
// (ADR 0021, section 4): the records go in through core.from-result, the parameters can
// come from the first of them. What reaches core.to-result goes to the transform named
// by rows, a record per run to that of results; the other data links get the records
// once their run has succeeded (main), those of a run that fails go to the error link.
// copies runs that many pipelines at once.
var pipelineExecutorDefinition = transform.Definition{
	Parallel:     true,
	Type:         "core.pipeline-executor",
	Category:     transform.CategoryExecution,
	Reach:        action.ByContent,
	Label:        "Pipeline Executor",
	Description:  "Runs a pipeline of the project once per record or group, with parameters from the record",
	Example:      "pipeline: customer-orders\nparams:\n  KDNR: \"{{ record.kdnr }}\"\nrows: orders\nresults: runs\n",
	Config:       pipelineExecutor{},
	New:          newPipelineExecutor,
	RecordErrors: true,
	Reference: action.Reference{
		Records: "Runs the pipeline once for each record, or with groupBy once for each group of records (size: groupSize records; field: records in a row with the same value of groupField), which it receives at core.from-result; params see the first record of the group. The records that reach its core.to-result go to the transform of rows, one record per run (runId, status, rows, durationMs, error and the parameters) to that of results; the other data links get the records unchanged once their run has succeeded. Fields listed in input and output get their new name in their place.",
		Errors:  "The records of a run that fails (parameters not valid, the pipeline stops with an error) go to the error link; without one, the pipeline stops. Records the pipeline already passed to rows stay there.",
		Limits:  []string{"copies runs that many pipelines at once; each copy forms its own groups.", "A group holds at most 100,000 records in memory until its run ends; groupSize is at most that.", "Pipelines run within each other at most 10 levels deep."},
	},
}

type pipelineExecutor struct {
	Pipeline       string         `json:"pipeline" doc:"Pipeline to run per record, by name (its file name without .pipeline.yaml); it needs exactly one core.from-result" schema:"required,example=customer-orders"`
	Params         map[string]any `json:"params" doc:"Values for the parameters of the pipeline, by name; {{ … }} is evaluated per record, e.g. {{ record.kdnr }}" schema:"expressions"`
	Rows           string         `json:"rows" doc:"Transform for the records that reach core.to-result of the pipeline; a data link must lead there. The other data links get the records unchanged" schema:"format=runnel-target,example=orders"`
	Results        string         `json:"results" doc:"Transform for one record per run: runId, status, rows, durationMs, error and the parameters; a data link must lead there" schema:"format=runnel-target,example=runs"`
	executorGroups `json:""`
	Input          []renameField `json:"input" doc:"Fields to rename for the pipeline: name in the incoming records, as in the pipeline; others stay as they are"`
	Output         []renameField `json:"output" doc:"Fields to rename in the records for rows: name at core.to-result, as here; others stay as they are"`

	ex       executor
	inNames  map[string]string
	outNames map[string]string
	in       record.Schema
	mappings transform.Mappings
	warn     sync.Once
	toRows   bool
}

func newPipelineExecutor(with map[string]any) (transform.Transform, error) {
	t := &pipelineExecutor{}
	if err := transform.DecodeConfig(with, t); err != nil {
		return nil, err
	}
	if err := checkPipelineName(t.Pipeline); err != nil {
		return nil, &transform.FieldError{Field: "pipeline", Err: err}
	}
	var err error
	if t.inNames, err = renames("input", t.Input); err != nil {
		return nil, err
	}
	if t.outNames, err = renames("output", t.Output); err != nil {
		return nil, err
	}
	t.ex, err = newExecutor("pipeline", t.Pipeline, t.Params, t.Results, t.executorGroups, record.Field{Name: "rows", Value: record.Int})
	if err != nil {
		return nil, err
	}
	return t, nil
}

// Init checks the pipeline with the schema of the incoming records under their new
// names; the records for rows get the schema at its core.to-result under the names of
// output, the other links that of the incoming records.
func (t *pipelineExecutor) Init(ic *transform.InitContext) (record.Schema, error) {
	for i, f := range t.Input {
		ic.Use(f.Name, fmt.Sprintf("input[%d].name", i))
	}
	t.ex.init(ic, executorOutput{"rows", t.Rows})
	checkClashes(ic, "input", t.Input, ic.In, "the incoming records")
	t.in = renameSchema(ic.In, t.Input)
	if ic.Mappings == nil {
		return ic.In, nil // e.g. the schemas of a test: not checked
	}
	t.mappings = ic.Mappings
	m, err := ic.Mappings(transform.MappingCall{Name: t.Pipeline, Params: maps.Clone(t.ex.fixed), Later: t.ex.later(), In: t.in, Check: true})
	if err != nil {
		ic.Error("pipeline", err.Error())
		return ic.In, nil
	}
	out, ok := m.Output()
	switch {
	case !ok && t.Rows != "":
		ic.Error("rows", fmt.Sprintf("pipeline %s has no core.to-result, so no records come back for rows", t.Pipeline))
	case !ok && len(t.Output) > 0:
		ic.Error("output", fmt.Sprintf("pipeline %s has no core.to-result, so nothing comes back to rename", t.Pipeline))
	case ok:
		for i, f := range t.Output {
			if _, known := out.Field(f.Name); !known && !out.Open {
				ic.Error(fmt.Sprintf("output[%d].name", i), fmt.Sprintf("field %q does not reach core.to-result of pipeline %s%s (fields: %s)",
					f.Name, t.Pipeline, model.Suggest(f.Name, out.Names()), fieldList(out)))
			}
		}
		checkClashes(ic, "output", t.Output, out, "the records at core.to-result of pipeline "+t.Pipeline)
		if t.Rows != "" {
			ic.SchemaTo(t.Rows, renameSchema(out, t.Output))
		}
	}
	t.toRows = ok && t.Rows != ""
	return ic.In, nil
}
