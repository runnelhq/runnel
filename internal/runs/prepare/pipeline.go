package prepare

import (
	"github.com/runnelhq/runnel/internal/check"
	"github.com/runnelhq/runnel/internal/engine/pipeline"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/record"
	"github.com/runnelhq/runnel/internal/state"
	"github.com/runnelhq/runnel/internal/transform"
	"github.com/runnelhq/runnel/internal/vars"
)

// PipelineSpec describes a pipeline run to prepare, like Spec for workflows.
type PipelineSpec struct {
	Start
	Observer func(pipeline.Event)
	// Rows are records for core.from-result (from core.run-pipeline, or the JSON list
	// in the body of a request to an http trigger).
	Rows []record.Record
	// Preview runs only a part of the pipeline as data preview (S44); nil: all of it.
	Preview *PreviewSpec
	// Rewrite replaces parts of the pipeline before the run, as a test does (ADR 0033): it
	// returns the pipeline to run and the registry with the types it uses. Connections and
	// secrets are then resolved only for the transforms that run. nil: none.
	Rewrite func(pl *model.Pipeline, reg *transform.Registry) (*model.Pipeline, *transform.Registry, error)

	// callerSchema is the schema of the records a mapping passes in (ADR 0021).
	callerSchema *record.Schema
}

// PreparedPipeline is the result of Pipeline; it is also returned when it fails,
// holding what was found up to the failure.
type PreparedPipeline struct {
	Runner   *pipeline.Runner
	Pipeline *model.Pipeline
	Project  *model.Project
	Env      *model.Environment
	Warnings model.Errors
	// Undeclared lists parameters given at start but not declared by the pipeline.
	Undeclared []string
	// Preview relates the links of a preview to those of the pipeline (PipelineSpec.Preview).
	Preview Preview
	// Mask hides the values of the secrets of the run, e.g. in the differences of a test.
	Mask *vars.Mask
}

// Pipeline loads, checks and prepares a pipeline run (roadmap S13b). Problems in
// the files are returned as model.Errors, other problems as plain errors.
func Pipeline(spec PipelineSpec) (*PreparedPipeline, error) {
	p := &PreparedPipeline{}
	if spec.blocks == nil && spec.ProjectDir != "" {
		spec.blocks = check.Blocks(spec.ProjectDir, "") // the only walk of the project folder for this run
	}
	spec.Transforms = check.WithPluginTransforms(spec.Transforms, spec.ProjectDir, spec.blocks) // transforms of plugins (S50a)
	pl, diags, err := parsePipeline(spec.Name, spec.Data)
	if err != nil {
		return p, err
	}
	p.Pipeline = pl
	if diags.HasErrors() {
		return p, diags
	}
	diags = append(diags, check.DeprecatedInPipeline(pl, spec.Transforms)...)
	p.Warnings = diags

	if p.Project, p.Env, err = scope(spec.ProjectDir, spec.blocks, spec.Env, spec.Name); err != nil {
		return p, err
	}
	if p.Undeclared, err = checkParams(pl.Parameters, StartParams(spec.TriggerParams, spec.Params)); err != nil {
		return p, err
	}
	if p.Env != nil {
		spec.Env = p.Env.Name // the default one if none was given
	}
	run, opts := pl, pipeline.Options{}
	if spec.Preview != nil {
		if run, p.Preview, err = previewPipeline(pl, spec.Preview.UpTo, spec.Transforms); err != nil {
			return p, err
		}
		limit := min(max(spec.Preview.Limit, 1), MaxPreviewLimit)
		opts.InputLimit, opts.SampleRows = limit, limit
	}
	if spec.Rewrite != nil {
		if run, spec.Transforms, err = spec.Rewrite(run, spec.Transforms); err != nil {
			return p, err
		}
	}
	if errs := append(pl.CheckSQL(check.TransformSQLField(spec.Transforms)), pl.CheckScript(check.TransformScriptField(spec.Transforms))...); len(errs) > 0 {
		return p, errs
	}
	var start starter
	var finish finisher
	spec.state, start, finish = outerState(spec.state, spec.State, spec.ProjectDir, state.Run{Environment: spec.Env, ID: spec.RunID, Path: spec.Name})
	scope, mask := secretScope(withTriggerParams(model.PipelineScope(pl, p.Project, p.Env, spec.Params, spec.Secrets), spec.TriggerParams), spec.state)
	p.Mask = mask
	conns := connectionResolver(p.Project, p.Env, spec.Secrets, mask)
	if errs := check.ResolveConnections(check.PipelineSteps(run, spec.Transforms), conns); len(errs) > 0 {
		return p, errs
	}
	p.Runner, err = pipeline.Prepare(run, pipeline.Options{
		InputLimit:   opts.InputLimit,
		SampleRows:   opts.SampleRows,
		Registry:     spec.Transforms,
		Scope:        scope,
		Mask:         mask,
		Connections:  conns,
		Plugins:      pluginStreams(spec.ProjectDir, spec.Env, mask),
		Environment:  spec.Env,
		Observer:     spec.Observer,
		RunID:        spec.RunID,
		Rows:         spec.Rows,
		CallerSchema: spec.callerSchema,
		Mappings:     spec.mappings(),
		Workflows:    spec.workflows(),
		Respond:      spec.Respond,
		Trigger:      spec.TriggerData,
		Start:        start,
		Finish:       finish,
		BaseDir:      BaseDir(spec.ProjectDir, spec.file()),
	})
	if err == nil {
		// Warnings of the schemas, e.g. fields that are not known (ADR 0007).
		p.Warnings = append(p.Warnings, p.Runner.Warnings()...)
		p.Warnings.Sort()
	}
	return p, err
}
