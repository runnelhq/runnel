package core

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"sync"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/expr"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/record"
	"github.com/runnelhq/runnel/internal/transform"
)

// core.pipeline-executor runs another pipeline of the project once per record (ADR
// 0021, section 4): the record goes in through core.from-result, the parameters can
// come from it. What reaches core.to-result goes to the transform named by rows; the
// other data links get the record once its run has succeeded (main), a record whose
// run fails goes to the error link. copies runs that many pipelines at once.
var pipelineExecutorDefinition = transform.Definition{
	Parallel:     true,
	Type:         "core.pipeline-executor",
	Category:     transform.CategoryExecution,
	Reach:        action.ByContent,
	Label:        "Pipeline Executor",
	Description:  "Runs a pipeline of the project once per record, with parameters from the record",
	Example:      "pipeline: customer-orders\nparams:\n  KDNR: \"{{ record.kdnr }}\"\nrows: orders\n",
	Config:       pipelineExecutor{},
	New:          newPipelineExecutor,
	RecordErrors: true,
	Reference: action.Reference{
		Records: "Runs the pipeline once for each record, which it receives at core.from-result. The records that reach its core.to-result go to the transform of rows; the other data links get each record unchanged once its run has succeeded. Fields listed in input and output get their new name in their place.",
		Errors:  "A record whose run fails (parameters not valid, the pipeline stops with an error) goes to the error link; without one, the pipeline stops. Records the pipeline already passed to rows stay there.",
		Limits:  []string{"copies runs that many pipelines at once.", "Pipelines run within each other at most 10 levels deep."},
	},
}

type pipelineExecutor struct {
	Pipeline string         `json:"pipeline" doc:"Pipeline to run per record, by name (its file name without .pipeline.yaml); it needs exactly one core.from-result" schema:"required,example=customer-orders"`
	Params   map[string]any `json:"params" doc:"Values for the parameters of the pipeline, by name; {{ … }} is evaluated per record, e.g. {{ record.kdnr }}"`
	Rows     string         `json:"rows" doc:"Transform for the records that reach core.to-result of the pipeline; a data link must lead there. The other data links get the records unchanged" schema:"format=runnel-target,example=orders"`
	Input    []renameField  `json:"input" doc:"Fields to rename for the pipeline: name in the incoming records, as in the pipeline; others stay as they are"`
	Output   []renameField  `json:"output" doc:"Fields to rename in the records for rows: name at core.to-result, as here; others stay as they are"`

	fixed    map[string]string
	exprs    map[string]*transform.Expression
	inNames  map[string]string
	outNames map[string]string
	in       record.Schema
	mappings transform.Mappings
	// main are the targets of the records after their run: all but rows.
	main   []string
	warn   sync.Once
	toRows bool
}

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
	return t, nil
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
	checkClashes(ic, "input", t.Input, ic.In, "the incoming records")
	t.in = renameSchema(ic.In, t.Input)
	t.main = slices.DeleteFunc(slices.Clone(ic.Targets), func(id string) bool { return id == t.Rows })
	if t.Rows != "" && !slices.Contains(ic.Targets, t.Rows) {
		ic.Error("rows", fmt.Sprintf("no data link leads to %q%s", t.Rows, model.Suggest(t.Rows, ic.Targets)))
	}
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

func (t *pipelineExecutor) Process(ctx context.Context, in <-chan transform.Batch, out *transform.Output) error {
	if t.mappings == nil {
		if err := ctx.Err(); err != nil {
			return err
		}
		return errors.New("running pipelines is not available here")
	}
	var n executorCounts
	for b := range in {
		for _, r := range b {
			if err := t.runFor(ctx, out, r, &n); err != nil {
				return err
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if n.runs == 0 {
		return nil // a copy without records has nothing to report
	}
	out.Logf(slog.LevelInfo, "%d runs of pipeline %s: %d succeeded, %d failed; %d records for rows", n.runs, t.Pipeline, n.runs-n.failed, n.failed, n.rows)
	return nil
}

// executorCounts are the runs of a transform and the records they passed to rows.
type executorCounts struct {
	runs, failed, rows int64
}

// runFor runs the pipeline for one record and passes the record on: on the links of
// main once the run succeeded, to the error link when it failed.
func (t *pipelineExecutor) runFor(ctx context.Context, out *transform.Output, r record.Record, n *executorCounts) error {
	n.runs++
	err := t.run(ctx, out, r, n)
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	if err != nil {
		n.failed++
		return out.Fail(r, "", fmt.Errorf("record %d: %w", n.runs, err))
	}
	for i, target := range t.main {
		rec := r
		if i < len(t.main)-1 {
			rec = r.Clone() // each link gets its own record
		}
		if err := out.EmitTo(target, rec); err != nil {
			return err
		}
	}
	return nil
}

// run runs the pipeline once with the record as its only input.
func (t *pipelineExecutor) run(ctx context.Context, out *transform.Output, r record.Record, n *executorCounts) error {
	params := maps.Clone(t.fixed)
	for name, e := range t.exprs {
		v, err := e.Value(ctx, out, r)
		if err != nil {
			return fmt.Errorf("params.%s: %w", name, err)
		}
		params[name] = expr.Format(v)
	}
	m, err := t.mappings(transform.MappingCall{Name: t.Pipeline, Params: params, In: t.in})
	if err != nil {
		return err
	}
	one := r.Clone() // the pipeline may change it; main gets the record as it came
	if t.inNames != nil && one.Rename(t.inNames) {
		t.warnOnce(out, "input")
	}
	ch := make(chan transform.Batch, 1)
	ch <- transform.Batch{one}
	close(ch)
	s := &transform.Stream{In: ch, Log: func(l slog.Level, msg string) { out.Logf(l, "%s", msg) }, Emit: func(rec record.Record) error {
		if !t.toRows {
			return nil
		}
		if t.outNames != nil && rec.Rename(t.outNames) {
			t.warnOnce(out, "output")
		}
		n.rows++
		return out.EmitTo(t.Rows, rec)
	}}
	_, err = m.Run(ctx, s)
	return err
}

// warnOnce reports once per run that a renamed field replaced one of the same name.
func (t *pipelineExecutor) warnOnce(out *transform.Output, list string) {
	t.warn.Do(func() { out.Logf(slog.LevelWarn, "%s: a renamed field replaced a field of the same name", list) })
}
