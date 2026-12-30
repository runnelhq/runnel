package prepare

import (
	"cmp"
	"time"

	"github.com/runnelhq/runnel/internal/action"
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
	// Name identifies the pipeline file in messages.
	Name string
	// File is the path of the pipeline file on disk, if Name is not; without a project,
	// relative paths of the transforms refer to its folder (ADR 0020).
	File string
	Data []byte
	// ProjectDir is the directory of the project; "" without a project.
	ProjectDir string
	// Env names the environment; "" selects the project's default environment.
	Env string
	// Params and TriggerParams as in Spec.
	Params, TriggerParams map[string]string

	Registry *transform.Registry
	// Actions are the action types for the workflows of core.workflow-executor (ADR
	// 0021); nil: they are checked, but cannot run.
	Actions  *action.Registry
	Observer func(pipeline.Event)
	RunID    string
	// Trigger names what started the run, e.g. "cron:nightly"; empty: started by hand.
	Trigger string
	// Parent is the run this one belongs to (Run.Parent): the run that started an after
	// trigger (ADR 0035).
	Parent string
	// Client is the address of the caller of an http trigger.
	Client string
	// CatchUp is the missed time of a cron schedule the run catches up (catchUp:
	// latest, S37b); zero: none.
	CatchUp time.Time
	// Rows are records for core.from-result (from core.run-pipeline, or the JSON list
	// in the body of a request to an http trigger).
	Rows []record.Record
	// Respond answers the waiting caller of an http trigger (http.response, S38c).
	Respond action.Responder
	// TriggerData as in Spec.
	TriggerData map[string]any
	// History: see Spec.History.
	History string
	// Secrets: see Spec.Secrets.
	Secrets model.LocalSecrets
	// State: see Spec.State, for the workflows of core.workflow-executor.
	State state.Config
	// NoOnError: see Spec.NoOnError.
	NoOnError bool
	// Preview runs only a part of the pipeline as data preview (S44); nil: all of it.
	Preview *PreviewSpec
	// Rewrite replaces parts of the pipeline before the run, as a test does (ADR 0033): it
	// returns the pipeline to run and the registry with the types it uses. Connections and
	// secrets are then resolved only for the transforms that run. nil: none.
	Rewrite func(pl *model.Pipeline, reg *transform.Registry) (*model.Pipeline, *transform.Registry, error)

	// state: see Spec.state.
	state *state.State
	// blocks: see Spec.blocks (the project of a called pipeline).
	blocks *model.Blocks
	// chain are the workflows and pipelines whose calls lead to this one, itself last
	// (ADR 0021); nil for a pipeline started on its own.
	chain []check.Caller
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
	spec.Registry = check.WithPluginTransforms(spec.Registry, spec.ProjectDir, spec.blocks) // transforms of plugins (S50a)
	pl, diags, err := parsePipeline(spec.Name, spec.Data)
	if err != nil {
		return p, err
	}
	p.Pipeline = pl
	if diags.HasErrors() {
		return p, diags
	}
	diags = append(diags, check.DeprecatedInPipeline(pl, spec.Registry)...)
	p.Warnings = diags

	if p.Project, p.Env, err = scope(spec.ProjectDir, spec.blocks, spec.Env, spec.Name); err != nil {
		return p, err
	}
	if p.Undeclared, err = checkParams(pl.Parameters, StartParams(spec.TriggerParams, spec.Params)); err != nil {
		return p, err
	}
	envName := ""
	if p.Env != nil {
		envName = p.Env.Name
	}
	run, opts := pl, pipeline.Options{}
	if spec.Preview != nil {
		if run, p.Preview, err = previewPipeline(pl, spec.Preview.UpTo, spec.Registry); err != nil {
			return p, err
		}
		limit := min(max(spec.Preview.Limit, 1), MaxPreviewLimit)
		opts.InputLimit, opts.SampleRows = limit, limit
	}
	if spec.Rewrite != nil {
		if run, spec.Registry, err = spec.Rewrite(run, spec.Registry); err != nil {
			return p, err
		}
	}
	if errs := append(pl.CheckSQL(check.TransformSQLField(spec.Registry)), pl.CheckScript(check.TransformScriptField(spec.Registry))...); len(errs) > 0 {
		return p, errs
	}
	var start starter
	var finish finisher
	spec.state, start, finish = outerState(spec.state, spec.State, spec.ProjectDir, state.Run{Environment: envName, ID: spec.RunID, Path: spec.Name})
	scope, mask := secretScope(withTriggerParams(model.PipelineScope(pl, p.Project, p.Env, spec.Params, spec.Secrets), spec.TriggerParams), spec.state)
	p.Mask = mask
	conns := connectionResolver(p.Project, p.Env, spec.Secrets, mask)
	if errs := check.ResolveConnections(check.PipelineSteps(run, spec.Registry), conns); len(errs) > 0 {
		return p, errs
	}
	p.Runner, err = pipeline.Prepare(run, pipeline.Options{
		InputLimit:   opts.InputLimit,
		SampleRows:   opts.SampleRows,
		Registry:     spec.Registry,
		Scope:        scope,
		Mask:         mask,
		Connections:  conns,
		Plugins:      pluginStreams(spec.ProjectDir, envName, mask),
		Environment:  envName,
		Observer:     spec.Observer,
		RunID:        spec.RunID,
		Rows:         spec.Rows,
		CallerSchema: spec.callerSchema,
		Mappings:     spec.mappings(envName),
		Workflows:    spec.workflows(envName),
		Respond:      spec.Respond,
		Trigger:      spec.TriggerData,
		Start:        start,
		Finish:       finish,
		BaseDir:      BaseDir(spec.ProjectDir, cmp.Or(spec.File, spec.Name)),
	})
	if err == nil {
		// Warnings of the schemas, e.g. fields that are not known (ADR 0007).
		p.Warnings = append(p.Warnings, p.Runner.Warnings()...)
		p.Warnings.Sort()
	}
	return p, err
}
