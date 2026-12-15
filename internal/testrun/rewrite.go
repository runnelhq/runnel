package testrun

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/engine/pipeline"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/record"
	"github.com/runnelhq/runnel/internal/transform"
)

// Types of the transforms a test puts into a pipeline. They are in the reserved
// namespace core, so that no plugin has them, but only in the registry of a test run:
// files cannot name them.
const (
	inputType   = "core.test-input"
	captureType = "core.test-capture"
	// capturePrefix starts the id of the transform that catches the records of a
	// transform that is not an output; ":" is not valid in ids of files.
	capturePrefix = "test:"
)

// plan is a pipeline test made ready for the run: the test data by transform id and the
// records caught at the transforms in expect.
type plan struct {
	test       *model.Test
	projectDir string
	// sources are the records of the inputs with test data (file or records), in the
	// types of their outputs; schemas are those outputs.
	sources map[string][]record.Record
	schemas map[string]record.Schema
	caught  *catcher
	// notRun are the outputs that the rewrite replaced: they write nothing.
	notRun []Replaced
}

// Replaced is an output of a pipeline that writes nothing in a test: its records are
// discarded or, if it is under expect, compared.
type Replaced struct {
	ID   string `json:"id"`
	Type string `json:"type"`
}

// ref is the configuration of the transforms of a test: the id of the transform they
// stand for.
type ref struct {
	ID string `json:"id" doc:"Id of the transform in the pipeline" schema:"required"`
}

// rewrite replaces the parts of the pipeline the test names (ADR 0033, section 2):
// inputs with test data, outputs without expect discard their records, records at the
// transforms in expect are caught. It fails before the run if a transform acts outside
// the run without test data and without allowExternal.
func (p *plan) rewrite(pl *model.Pipeline, reg *transform.Registry) (*model.Pipeline, *transform.Registry, error) {
	if errs := p.checkIDs(pl, reg); len(errs) > 0 {
		return nil, nil, errs
	}
	if err := p.loadInputs(pl, reg); err != nil {
		return nil, nil, err
	}
	reg = reg.With([]transform.Definition{p.inputDefinition(), p.captureDefinition()}, nil)
	out := *pl
	out.Transforms = make([]model.Transform, 0, len(pl.Transforms)+len(p.test.ExpectRecords))
	out.Links = slices.Clone(pl.Links)
	var captures []model.Transform
	for _, t := range pl.Transforms {
		def, _ := reg.Lookup(t.Type)
		_, expected := p.test.ExpectRecords[t.ID]
		switch in, ok := p.test.Inputs[t.ID]; {
		case ok && in.Path != "":
			t.With = maps.Clone(t.With)
			t.With["path"] = in.Path
		case ok:
			t = replaced(t, inputType)
		case def.Category == transform.CategoryOutput && expected:
			p.notRun = append(p.notRun, Replaced{ID: t.ID, Type: t.Type})
			t = replaced(t, captureType)
			expected = false // the output itself catches
		case def.Category == transform.CategoryOutput:
			p.notRun = append(p.notRun, Replaced{ID: t.ID, Type: t.Type})
			t = model.Transform{ID: t.ID, Type: "core.dummy"} // writes nothing
		}
		out.Transforms = append(out.Transforms, t)
		if expected {
			captures = append(captures, model.Transform{ID: capturePrefix + t.ID, Type: captureType, With: map[string]any{"id": t.ID}})
			out.Links = append(out.Links, model.PipelineLink{From: t.ID, To: capturePrefix + t.ID})
		}
	}
	// at the end: the transforms of the file keep their index, by which messages find
	// their place in the file
	out.Transforms = append(out.Transforms, captures...)
	if err := p.checkExternal(&out, reg); err != nil {
		return nil, nil, err
	}
	return &out, reg, nil
}

// replaced returns a transform of a test type in place of t, with its links.
func replaced(t model.Transform, typ string) model.Transform {
	return model.Transform{ID: t.ID, Type: typ, With: map[string]any{"id": t.ID}, Distribution: t.Distribution}
}

// checkIDs checks that the transforms named by the test exist and fit what it does
// with them.
func (p *plan) checkIDs(pl *model.Pipeline, reg *transform.Registry) model.Errors {
	byID := map[string]model.Transform{}
	for _, t := range pl.Transforms {
		byID[t.ID] = t
	}
	incoming, dataLinks := map[string]bool{}, map[string]int{}
	for _, l := range pl.Links {
		incoming[l.To] = true
		if l.Type != model.ErrorLink && l.Type != model.InfoLink {
			dataLinks[l.From]++
		}
	}
	t := p.test
	var errs model.Errors
	missing := func(path, id string) bool {
		if _, ok := byID[id]; ok {
			return false
		}
		errs = append(errs, t.ErrorAt(path, "pipeline %q has no transform %q", pl.Name, id))
		return true
	}
	for _, id := range sortedKeys(t.Inputs) {
		path := "$.inputs." + id
		if missing(path, id) {
			continue
		}
		def, known := reg.Lookup(byID[id].Type) // unknown types are reported with the pipeline
		switch {
		case t.Inputs[id].Path != "" && known && !def.FileSource:
			errs = append(errs, t.ErrorAt(path+".path", "transform %q (%s) does not read a file from path; give records or a file instead", id, byID[id].Type))
		case t.Inputs[id].Path == "" && incoming[id]:
			errs = append(errs, t.ErrorAt(path, "transform %q has incoming links; test data can only replace transforms without them", id))
		}
	}
	for _, id := range sortedKeys(t.ExpectRecords) {
		if missing("$.expect."+id, id) {
			continue
		}
		def, _ := reg.Lookup(byID[id].Type)
		if def.Category != transform.CategoryOutput && byID[id].Distribution == model.DistributeRoundRobin && dataLinks[id] > 0 {
			errs = append(errs, t.ErrorAt("$.expect."+id, "transform %q passes its records on with distribution: roundRobin; a test cannot catch them there yet", id))
		}
	}
	for i, id := range t.AllowExternal {
		missing(fmt.Sprintf("$.allowExternal[%d]", i), id)
	}
	return errs
}

// loadInputs reads the test data of the inputs that get records and converts them into
// the schemas of their outputs.
func (p *plan) loadInputs(pl *model.Pipeline, reg *transform.Registry) error {
	schemas := pipeline.Schemas(pl, pipeline.Options{Registry: reg})
	for _, id := range sortedKeys(p.test.Inputs) {
		in := p.test.Inputs[id]
		if in.Path != "" {
			continue
		}
		d, err := loadData(p.projectDir, in)
		if err != nil {
			return p.test.ErrorAt("$.inputs."+id, "inputs of %q: %v", id, err)
		}
		s := schemas[id].Output
		if p.sources[id], err = toSchema(d, s); err != nil {
			return p.test.ErrorAt("$.inputs."+id, "inputs of %q: %v", id, err)
		}
		p.schemas[id] = s
	}
	return nil
}

// checkExternal fails if a transform that runs acts outside the run without test data
// and is not in allowExternal; it names all of them at once.
func (p *plan) checkExternal(pl *model.Pipeline, reg *transform.Registry) error {
	var found []string
	for _, t := range pl.Transforms {
		def, _ := reg.Lookup(t.Type)
		if def.Reach.External() && p.test.Inputs[t.ID].Path == "" && !slices.Contains(p.test.AllowExternal, t.ID) {
			found = append(found, fmt.Sprintf("%s (%s)", t.ID, t.Type))
		}
	}
	if len(found) == 0 {
		return nil
	}
	return p.test.ErrorAt(p.test.TargetField(), "%s outside the run: give test data under inputs, or allow the real call under allowExternal: %s",
		plural(len(found), "a transform acts", "transforms act"), strings.Join(found, ", "))
}

func plural(n int, one, more string) string {
	if n == 1 {
		return one
	}
	return more
}

// inputDefinition is the type of the inputs with test data: they pass the records on in
// the schema of the transform they replace.
func (p *plan) inputDefinition() transform.Definition {
	return transform.Definition{
		Type: inputType, Category: transform.CategoryInput, Reach: action.Inside, Label: "Test Data",
		Description: "Passes the records of a test on", Config: ref{},
		New: func(with map[string]any) (transform.Transform, error) {
			var r ref
			if err := transform.DecodeConfig(with, &r); err != nil {
				return nil, err
			}
			return &source{records: p.sources[r.ID], schema: p.schemas[r.ID]}, nil
		},
	}
}

// captureDefinition is the type that catches the records at a transform in expect.
func (p *plan) captureDefinition() transform.Definition {
	return transform.Definition{
		Type: captureType, Category: transform.CategoryOutput, Reach: action.Inside, Label: "Test Expectation",
		Description: "Keeps the records for the comparison of a test", Config: ref{},
		New: func(with map[string]any) (transform.Transform, error) {
			var r ref
			if err := transform.DecodeConfig(with, &r); err != nil {
				return nil, err
			}
			return &capture{id: r.ID, caught: p.caught}, nil
		},
	}
}

// source passes the records of a test on.
type source struct {
	records []record.Record
	schema  record.Schema
}

func (s *source) Init(*transform.InitContext) (record.Schema, error) { return s.schema, nil }

// Process passes the records on; a source has no incoming links.
func (s *source) Process(_ context.Context, _ <-chan transform.Batch, out *transform.Output) error {
	for _, r := range s.records {
		if err := out.Emit(r.Clone()); err != nil {
			return err
		}
	}
	return nil
}

// capture keeps the records it receives for the comparison.
type capture struct {
	id     string
	caught *catcher
}

func (c *capture) Init(*transform.InitContext) (record.Schema, error) { return record.Schema{}, nil }

func (c *capture) Process(_ context.Context, in <-chan transform.Batch, _ *transform.Output) error {
	for b := range in {
		for _, r := range b {
			if err := c.caught.add(c.id, r.Clone()); err != nil {
				return err
			}
		}
	}
	return nil
}

// catcher holds the records caught by transform id; copies of a transform add at the
// same time.
type catcher struct {
	mu      sync.Mutex
	records map[string][]record.Record
}

func (c *catcher) add(id string, r record.Record) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.records[id]) == MaxRecords {
		return fmt.Errorf("transform %q passed on more than %d records; a test compares at most that many", id, MaxRecords)
	}
	c.records[id] = append(c.records[id], r)
	return nil
}

func (c *catcher) get(id string) []record.Record {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.records[id]
}

func sortedKeys[V any](m map[string]V) []string {
	return slices.Sorted(maps.Keys(m))
}
