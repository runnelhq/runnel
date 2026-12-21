package core

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/expr"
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
	Pipeline string         `json:"pipeline" doc:"Pipeline to run per record, by name (its file name without .pipeline.yaml); it needs exactly one core.from-result" schema:"required,example=customer-orders"`
	Params   map[string]any `json:"params" doc:"Values for the parameters of the pipeline, by name; {{ … }} is evaluated per record, e.g. {{ record.kdnr }}"`
	Rows     string         `json:"rows" doc:"Transform for the records that reach core.to-result of the pipeline; a data link must lead there. The other data links get the records unchanged" schema:"format=runnel-target,example=orders"`
	Results  string         `json:"results" doc:"Transform for one record per run: runId, status, rows, durationMs, error and the parameters; a data link must lead there" schema:"format=runnel-target,example=runs"`
	// GroupSize is text, so that it can be a variable (${SIZE}).
	GroupBy    string        `json:"groupBy" doc:"none: a run per record; size: a run per groupSize records; field: a run per records in a row with the same value of groupField" schema:"enum=none|size|field,default=none"`
	GroupSize  string        `json:"groupSize" doc:"Records per run with groupBy: size, e.g. 100 or ${SIZE}" schema:"example=100"`
	GroupField string        `json:"groupField" doc:"Field whose value forms the groups with groupBy: field; sort by it first, as only records in a row form a group" schema:"format=runnel-field,example=kdnr"`
	Input      []renameField `json:"input" doc:"Fields to rename for the pipeline: name in the incoming records, as in the pipeline; others stay as they are"`
	Output     []renameField `json:"output" doc:"Fields to rename in the records for rows: name at core.to-result, as here; others stay as they are"`

	fixed    map[string]string
	exprs    map[string]*transform.Expression
	inNames  map[string]string
	outNames map[string]string
	in       record.Schema
	mappings transform.Mappings
	// main are the targets of the records after their run: all but rows and results.
	main   []string
	warn   sync.Once
	toRows bool
	// size is the most records of a group: 1 without groupBy, groupSize with size.
	size int
	// result is the schema of the records for results.
	result record.Schema
}

// maxGroup is the most records a group holds in memory until its run ends.
const maxGroup = 100_000

func newPipelineExecutor(with map[string]any) (transform.Transform, error) {
	t := &pipelineExecutor{}
	if err := transform.DecodeConfig(with, t); err != nil {
		return nil, err
	}
	if err := checkPipelineName(t.Pipeline); err != nil {
		return nil, &transform.FieldError{Field: "pipeline", Err: err}
	}
	// Parameters are text, like on the command line; the pipeline converts them.
	t.fixed, t.exprs = map[string]string{}, map[string]*transform.Expression{}
	for name, v := range t.Params {
		text := expr.Format(v)
		if !expr.Contains(text) {
			t.fixed[name] = text
			continue
		}
		e, err := transform.CompileExpression(text)
		if err != nil {
			return nil, &transform.FieldError{Field: "params." + name, Err: err}
		}
		t.exprs[name] = e
	}
	var err error
	if t.inNames, err = renames("input", t.Input); err != nil {
		return nil, err
	}
	if t.outNames, err = renames("output", t.Output); err != nil {
		return nil, err
	}
	if err := t.parseGroups(); err != nil {
		return nil, err
	}
	// The record per run for results: its fields, then the parameters as text.
	t.result = record.Schema{}.With("runId", record.String).With("status", record.String).With("rows", record.Int).
		With("durationMs", record.Int).With("error", record.String)
	for _, name := range t.paramNames() {
		if !resultFields[name] {
			t.result = t.result.With(name, record.String)
		}
	}
	return t, nil
}

// parseGroups checks groupBy with groupSize and groupField.
func (t *pipelineExecutor) parseGroups() error {
	t.size = 1
	switch t.GroupBy {
	case "", "none":
	case "size":
		n, ok, err := transform.ParseWholeNumber("groupSize", t.GroupSize)
		if err != nil {
			return err
		}
		// Not ok: ${…} that is resolved only before the run.
		if (!ok && t.GroupSize == "") || (ok && (n < 1 || n > maxGroup)) {
			return fmt.Errorf("groupSize: %q is not a whole number from 1 to %d", t.GroupSize, maxGroup)
		}
		t.size = int(max(n, 1))
	case "field":
		if t.GroupField == "" {
			return errors.New("groupField: groupBy: field needs the field whose value forms the groups")
		}
		t.size = maxGroup
	default:
		return fmt.Errorf("groupBy: %q is not none, size or field", t.GroupBy)
	}
	return nil
}

// Init checks the pipeline with the schema of the incoming records under their new
// names; the records for rows get the schema at its core.to-result under the names of
// output, the other links that of the incoming records.
func (t *pipelineExecutor) Init(ic *transform.InitContext) (record.Schema, error) {
	for i, f := range t.Input {
		ic.Use(f.Name, fmt.Sprintf("input[%d].name", i))
	}
	for _, name := range slices.Sorted(maps.Keys(t.exprs)) {
		for _, f := range t.exprs[name].Fields() {
			ic.Use(f, "params."+name)
		}
	}
	// A field of another kind of group stays, e.g. after groupBy was changed in the editor.
	if t.GroupSize != "" && t.GroupBy != "size" {
		ic.Warn("groupSize", "groupSize is used only with groupBy: size")
	}
	if t.GroupField != "" && t.GroupBy != "field" {
		ic.Warn("groupField", "groupField is used only with groupBy: field")
	}
	if t.GroupBy == "field" {
		ic.Use(t.GroupField, "groupField")
		if ic.Copies > 1 {
			ic.Warn("groupBy", fmt.Sprintf("each of the %d copies forms its own groups: records with the same value of %s can run in different groups; use copies: 1", ic.Copies, t.GroupField))
		}
	}
	checkClashes(ic, "input", t.Input, ic.In, "the incoming records")
	t.in = renameSchema(ic.In, t.Input)
	t.main = slices.DeleteFunc(slices.Clone(ic.Targets), func(id string) bool { return id == t.Rows || id == t.Results })
	t.checkTargets(ic)
	if ic.Mappings == nil {
		return ic.In, nil // e.g. the schemas of a test: not checked
	}
	t.mappings = ic.Mappings
	m, err := ic.Mappings(transform.MappingCall{Name: t.Pipeline, Params: maps.Clone(t.fixed), Later: slices.Sorted(maps.Keys(t.exprs)), In: t.in, Check: true})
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

// checkTargets checks that rows and results name targets of data links, not the same,
// and gives results the schema of its records.
func (t *pipelineExecutor) checkTargets(ic *transform.InitContext) {
	for _, f := range []struct{ field, id string }{{"rows", t.Rows}, {"results", t.Results}} {
		if f.id != "" && !slices.Contains(ic.Targets, f.id) {
			ic.Error(f.field, fmt.Sprintf("no data link leads to %q%s", f.id, model.Suggest(f.id, ic.Targets)))
		}
	}
	if t.Results != "" && t.Results == t.Rows {
		ic.Error("results", fmt.Sprintf("rows and results both name %q; each output needs a data link of its own", t.Results))
	}
	if t.Results != "" {
		ic.SchemaTo(t.Results, t.result)
	}
}

// paramNames are the names of the parameters given in params, in order.
func (t *pipelineExecutor) paramNames() []string {
	return slices.Sorted(maps.Keys(t.Params))
}
