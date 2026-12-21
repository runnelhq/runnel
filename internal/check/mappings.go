package check

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/runnelhq/runnel/internal/engine/pipeline"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/record"
	"github.com/runnelhq/runnel/internal/transform"
)

// Mappings: pipelines run as part of another one by the transform core.run-pipeline
// (ADR 0021). The run before it (internal/runs/prepare) and "runnel validate" find
// and check them the same way; only the run prepares them to run.

// Types of the transforms a mapping connects to.
const (
	TransformTypeFromResult = "core.from-result"
	TransformTypeToResult   = "core.to-result"
)

// MaxMappingDepth is the number of levels mappings may be nested (ADR 0021).
const MaxMappingDepth = 10

// Caller is a pipeline in the chain of mappings, to find one calling itself.
type Caller struct {
	File string // absolute path, see Absolute
	Name string // for messages
}

// CallerOf returns the caller for the pipeline file; nil without a file.
func CallerOf(file string) []Caller {
	if file == "" {
		return nil
	}
	return []Caller{{File: Absolute(file), Name: model.NameOf(file)}}
}

// MappingTarget is the pipeline of a mapping, found and checked by FindMapping.
type MappingTarget struct {
	// Name is that of the pipeline, Path its file in the project (ADR 0032), File on disk.
	Name, Path, File string
	Data             []byte
	Pipeline         *model.Pipeline
	// ToResult is the id of its core.to-result; empty without one.
	ToResult string
	// Chain is the chain of mappings with this pipeline last, for its own mappings.
	Chain []Caller
}

// FindMapping finds the pipeline of a mapping among blocks and checks what does not
// need a run: it exists and has no errors in its fields, does not call itself (also
// through others), is not nested deeper than MaxMappingDepth, has exactly one
// core.from-result and at most one core.to-result, and its parameters fit those given.
// chain are the pipelines that lead to the call, the calling one last.
func FindMapping(blocks *model.Blocks, chain []Caller, call transform.MappingCall) (*MappingTarget, error) {
	if blocks == nil {
		return nil, fmt.Errorf("cannot look up pipeline %q: no project and no file", call.Name)
	}
	x, err := blocks.Resolve(model.KindPipeline, call.Name)
	if err != nil {
		return nil, err
	}
	t := &MappingTarget{Name: x.Name, Path: x.Path, File: blocks.File(x.Path)}
	if t.Chain, err = Enter(chain, "pipeline", t.Name, t.File); err != nil {
		return nil, err
	}
	if t.Data, err = readBlock(t.File, "pipeline", t.Name); err != nil {
		return nil, err
	}
	pl, err := model.ParsePipeline(x.Path, t.Data)
	if err != nil || pl.Validate().HasErrors() {
		return nil, fmt.Errorf("pipeline %s has errors; check it with \"runnel validate\"", t.Name)
	}
	t.Pipeline = pl
	if t.ToResult, err = mappingShape(pl); err != nil {
		return nil, err
	}
	return t, givenParams("pipeline", pl.Name, pl.Parameters, call.Params, call.Later)
}

// mappingShape checks that a pipeline has exactly one core.from-result and at most one
// core.to-result, and returns the id of that one.
func mappingShape(pl *model.Pipeline) (string, error) {
	var from, to []string
	for _, t := range pl.Transforms {
		switch t.Type {
		case TransformTypeFromResult:
			from = append(from, t.ID)
		case TransformTypeToResult:
			to = append(to, t.ID)
		}
	}
	switch {
	case len(from) == 0:
		return "", fmt.Errorf("pipeline %s has no %s to receive the records", pl.Name, TransformTypeFromResult)
	case len(from) > 1:
		return "", fmt.Errorf("pipeline %s has %d transforms %s (%s); a mapping needs exactly one", pl.Name, len(from), TransformTypeFromResult, strings.Join(from, ", "))
	case len(to) > 1:
		return "", fmt.Errorf("pipeline %s has %d transforms %s (%s); a mapping needs at most one", pl.Name, len(to), TransformTypeToResult, strings.Join(to, ", "))
	case len(to) == 1:
		return to[0], nil
	}
	return "", nil
}

// givenParams checks the parameters given to the pipeline of a mapping or the workflow
// of an executor (kind and name for messages): declared, required ones given and fixed
// values valid; those of later are given per run.
func givenParams(kind, name string, declaredParams []model.Parameter, given map[string]string, later []string) error {
	params := maps.Clone(given)
	if params == nil {
		params = map[string]string{}
	}
	for _, name := range later {
		params[name] = "${" + name + "}" // known when the pipeline runs
	}
	declared := map[string]model.Parameter{}
	var errs []string
	for _, p := range declaredParams {
		declared[p.Name] = p
		if _, given := params[p.Name]; !given && p.Required && p.Default == "" {
			errs = append(errs, fmt.Sprintf("missing required parameter %s of %s %s", p.Name, kind, name))
		}
	}
	for _, param := range slices.Sorted(maps.Keys(params)) {
		p, ok := declared[param]
		switch {
		case !ok:
			errs = append(errs, fmt.Sprintf("parameter %s is not declared by %s %s (declared: %s)", param, kind, name, DeclaredOf(declaredParams)))
		case strings.Contains(params[param], "${"):
			// known at the run
		default:
			if _, err := p.CheckValue(params[param]); err != nil {
				errs = append(errs, fmt.Sprintf("parameter %s (%s): %v", param, p.Type.OrString(), err))
			}
		}
	}
	if len(errs) > 0 {
		return errors.New(strings.Join(errs, "; "))
	}
	return nil
}

// Mappings checks the pipelines of mappings like before a run, but does not prepare
// them to run: Init of core.run-pipeline gets the schema at their core.to-result.
// chain is that of the pipeline whose mappings are checked (CallerOf).
func Mappings(blocks *model.Blocks, reg *transform.Registry, chain []Caller) transform.Mappings {
	return func(call transform.MappingCall) (transform.Mapping, error) {
		t, err := FindMapping(blocks, chain, call)
		if err != nil {
			return nil, err
		}
		r, err := pipeline.Prepare(t.Pipeline, pipeline.Options{Registry: reg, CallerSchema: &call.In, Mappings: Mappings(blocks, reg, t.Chain), Workflows: Workflows(blocks, t.Chain)})
		if err != nil {
			return nil, MappingError(t.Name, err)
		}
		m := staticMapping{}
		if t.ToResult != "" {
			m.out, m.ok = r.Schema(t.ToResult)
		}
		return m, nil
	}
}

// MappingError describes why the pipeline name of a mapping cannot run: the errors of
// err, without warnings.
func MappingError(name string, err error) error {
	if diags, ok := errors.AsType[model.Errors](err); ok {
		var msgs []string
		for _, d := range diags {
			if d.Severity != model.SeverityWarning {
				msgs = append(msgs, d.Error())
			}
		}
		return fmt.Errorf("pipeline %s cannot be started: %s", name, strings.Join(msgs, "; "))
	}
	return fmt.Errorf("pipeline %s cannot be started: %w", name, err)
}

// staticMapping is a mapping that is checked but cannot run.
type staticMapping struct {
	out record.Schema
	ok  bool
}

func (m staticMapping) Output() (record.Schema, bool) { return m.out, m.ok }

func (staticMapping) Run(context.Context, *transform.Stream) (*transform.MappingRun, error) {
	return nil, errors.New("running pipelines is not available here")
}
