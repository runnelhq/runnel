package core

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/expr"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/record"
	"github.com/runnelhq/runnel/internal/transform"
)

// core.run-pipeline runs another pipeline of the project as part of this one, a mapping
// (ADR 0021): the records stream through its core.from-result and core.to-result, with
// backpressure all the way. Fields can be renamed on the way in (input) and out
// (output). The same type name exists as action (ADR 0013).
var runPipelineDefinition = transform.Definition{
	Type:        "core.run-pipeline",
	Category:    transform.CategoryExecution,
	Reach:       action.ByContent,
	Label:       "Run Pipeline",
	Description: "Runs a pipeline of the project as part of this one; the records stream through it",
	Example:     "pipeline: clean-addresses\ninput:\n  - { name: kdStrasse, as: street }\noutput:\n  - { name: street, as: kdStrasse }\n",
	Config:      runPipeline{},
	New:         newRunPipeline,
	Reference: action.Reference{
		Records: "Passes each record to core.from-result of the pipeline and passes on what reaches its core.to-result; without core.to-result it passes on nothing. Fields listed in input and output get their new name in their place, all others stay as they are.",
		Errors:  "Fails when the pipeline cannot be started (unknown name, parameter not declared or invalid, not exactly one core.from-result, calls itself) or stops with an error. Records on error links of the pipeline stay there.",
		Limits:  []string{"Pipelines run as mappings within each other at most 10 levels deep."},
	},
}

type runPipeline struct {
	Pipeline string         `json:"pipeline" doc:"Pipeline to run, by name (its file name without .pipeline.yaml); it needs exactly one core.from-result" schema:"required,example=clean-addresses"`
	Params   map[string]any `json:"params" doc:"Values for the parameters of the pipeline, by name; ${…} is resolved, {{ … }} is not"`
	Input    []renameField  `json:"input" doc:"Fields to rename for the pipeline: name in the incoming records, as in the pipeline; others stay as they are"`
	Output   []renameField  `json:"output" doc:"Fields to rename after the pipeline: name at its core.to-result, as in the outgoing records; others stay as they are"`

	params          map[string]string
	inNames         map[string]string
	outNames        map[string]string
	mapping         transform.Mapping
	inWarn, outWarn sync.Once
	// ran is the last run of the pipeline (transform.Mapped).
	ran atomic.Pointer[transform.MappingRun]
}

type renameField struct {
	Name string `json:"name" doc:"Name of the field" schema:"required,format=runnel-field,example=kdStrasse"`
	As   string `json:"as" doc:"New name of the field" schema:"required,format=runnel-new-field,example=street"`
}

func newRunPipeline(with map[string]any) (transform.Transform, error) {
	t := &runPipeline{}
	if err := transform.DecodeConfig(with, t); err != nil {
		return nil, err
	}
	if err := t.checkName(); err != nil {
		return nil, &transform.FieldError{Field: "pipeline", Err: err}
	}
	// Parameters are text, like on the command line; the pipeline converts them.
	t.params = make(map[string]string, len(t.Params))
	for name, v := range t.Params {
		text := expr.Format(v)
		if expr.Contains(text) {
			return nil, &transform.FieldError{Field: "params." + name, Err: errors.New("{{ … }} is not evaluated here; give a fixed value or ${…}")}
		}
		t.params[name] = text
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

// checkName checks the name of the pipeline (checkPipelineName).
func (t *runPipeline) checkName() error { return checkPipelineName(t.Pipeline) }

// checkPipelineName checks the name of the pipeline of a mapping or an executor: it
// names a fixed pipeline, so that its fields are known before the run (ADR 0021).
func checkPipelineName(name string) error { return checkCalledName(model.KindPipeline, name) }

// checkCalledName checks the fixed name of the pipeline or workflow a transform runs.
func checkCalledName(kind, name string) error {
	what := strings.ToLower(kind)
	switch {
	case name == "":
		return fmt.Errorf("no %s given", what)
	case strings.Contains(name, "${") || expr.Contains(name):
		return fmt.Errorf("give the name of the %s itself, not ${…} or {{ … }}: its fields must be known before the run", what)
	}
	if msg := model.CheckRefName(kind, name); msg != "" {
		return errors.New(msg)
	}
	return nil
}

// renames returns the new names of the fields of input or output (list), old → new.
func renames(list string, fields []renameField) (map[string]string, error) {
	if len(fields) == 0 {
		return nil, nil
	}
	names := make(map[string]string, len(fields))
	results := map[string]bool{}
	for i, f := range fields {
		at := fmt.Sprintf("%s[%d]", list, i)
		switch {
		case f.Name == "" || f.As == "":
			return nil, &transform.FieldError{Field: at, Err: errors.New("every entry needs name and as")}
		case names[f.Name] != "":
			return nil, &transform.FieldError{Field: at + ".name", Err: fmt.Errorf("the field %q is renamed twice", f.Name)}
		case results[f.As]:
			return nil, &transform.FieldError{Field: at + ".as", Err: fmt.Errorf("the field %q would exist twice", f.As)}
		}
		names[f.Name], results[f.As] = f.As, true
	}
	return names, nil
}

// Init prepares the pipeline with the schema of the incoming records under their new
// names and returns the schema at its core.to-result under the names of output.
func (t *runPipeline) Init(ic *transform.InitContext) (record.Schema, error) {
	for i, f := range t.Input {
		ic.Use(f.Name, fmt.Sprintf("input[%d].name", i))
	}
	checkClashes(ic, "input", t.Input, ic.In, "the incoming records")
	in := renameSchema(ic.In, t.Input)
	if ic.Mappings == nil {
		return record.OpenSchema(), nil // e.g. the schemas of a test: not prepared
	}
	m, err := ic.Mappings(transform.MappingCall{Name: t.Pipeline, Params: maps.Clone(t.params), In: in})
	if err != nil {
		ic.Error("pipeline", err.Error())
		return record.OpenSchema(), nil
	}
	t.mapping = m
	out, ok := m.Output()
	if !ok {
		if len(t.Output) > 0 {
			ic.Error("output", fmt.Sprintf("pipeline %s has no core.to-result, so nothing comes back to rename", t.Pipeline))
		}
		return record.Schema{}, nil
	}
	for i, f := range t.Output {
		if _, known := out.Field(f.Name); !known && !out.Open {
			ic.Error(fmt.Sprintf("output[%d].name", i), fmt.Sprintf("field %q does not reach core.to-result of pipeline %s%s (fields: %s)",
				f.Name, t.Pipeline, model.Suggest(f.Name, out.Names()), fieldList(out)))
		}
	}
	checkClashes(ic, "output", t.Output, out, "the records at core.to-result of pipeline "+t.Pipeline)
	return renameSchema(out, t.Output), nil
}

// MappedSchema returns the schema at core.to-result of the pipeline before the renames
// of output (transform.Mapped).
func (t *runPipeline) MappedSchema() (record.Schema, bool) {
	if t.mapping == nil {
		return record.Schema{}, false
	}
	return t.mapping.Output()
}

// checkClashes reports a new name that a known field has which is not renamed itself:
// it would exist twice.
func checkClashes(ic *transform.InitContext, list string, fields []renameField, s record.Schema, where string) {
	renamed := map[string]bool{}
	for _, f := range fields {
		renamed[f.Name] = true
	}
	for i, f := range fields {
		if _, known := s.Field(f.As); known && !renamed[f.As] {
			ic.Error(fmt.Sprintf("%s[%d].as", list, i), fmt.Sprintf("the field %q exists already in %s and would exist twice; rename it too or choose another name", f.As, where))
		}
	}
}

// renameSchema returns the schema with the fields renamed in their places, like
// Record.Rename: a field that is not renamed but has a new name of another one is
// dropped. In an open schema a renamed field it does not know is added at the end.
func renameSchema(s record.Schema, fields []renameField) record.Schema {
	if len(fields) == 0 {
		return s
	}
	names, targets := map[string]string{}, map[string]bool{}
	for _, f := range fields {
		names[f.Name], targets[f.As] = f.As, true
	}
	out := record.Schema{Open: s.Open}
	for _, f := range s.Fields {
		to, ok := names[f.Name]
		switch {
		case ok:
			delete(names, f.Name)
			f.Name = to
		case targets[f.Name]:
			continue
		}
		out.Fields = append(out.Fields, f)
	}
	for _, f := range fields {
		if _, missing := names[f.Name]; missing && s.Open {
			out = out.With(f.As, record.Unknown)
		}
	}
	return out
}

func fieldList(s record.Schema) string {
	if len(s.Fields) == 0 {
		return "none"
	}
	return strings.Join(s.Names(), ", ")
}

func (t *runPipeline) Process(ctx context.Context, in <-chan transform.Batch, out *transform.Output) error {
	if t.mapping == nil {
		if err := ctx.Err(); err != nil {
			return err
		}
		return errors.New("running pipelines is not available here")
	}
	s := &transform.Stream{In: in, Emit: out.Emit, Log: func(l slog.Level, msg string) { out.Logf(l, "%s", msg) }}
	if t.inNames != nil {
		s.Received = func(r *record.Record) {
			if r.Rename(t.inNames) {
				t.inWarn.Do(func() { out.Logf(slog.LevelWarn, "input: a renamed field replaced a field of the same name") })
			}
		}
	}
	if t.outNames != nil {
		s.Emit = func(r record.Record) error {
			if r.Rename(t.outNames) {
				t.outWarn.Do(func() { out.Logf(slog.LevelWarn, "output: a renamed field replaced a field of the same name") })
			}
			return out.Emit(r)
		}
	}
	run, err := t.mapping.Run(ctx, s)
	if run != nil {
		t.ran.Store(run)
	}
	return err
}

// MappingRun returns the last run of the pipeline (transform.Mapped).
func (t *runPipeline) MappingRun() *transform.MappingRun { return t.ran.Load() }
