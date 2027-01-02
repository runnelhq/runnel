// Package prepare loads, checks and prepares workflow and pipeline runs: parameters,
// calls of other workflows and pipelines, connections, secrets, plugins, previews and
// the words of the run events.
//
// Prepare is shared by "runnel run" and the server, so that both accept and reject
// the same workflows, environments and parameters.
package prepare

import (
	"cmp"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/check"
	"github.com/runnelhq/runnel/internal/connection"
	"github.com/runnelhq/runnel/internal/engine/workflow"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/state"
	"github.com/runnelhq/runnel/internal/stepdata"
	"github.com/runnelhq/runnel/internal/transform"
)

// Start is what the runs of workflows and pipelines have in common: the file, where and
// with which values it runs, and what started it.
type Start struct {
	// Name identifies the file in messages, e.g. "workflows/import.workflow.yaml".
	Name string
	// File is the path of the file on disk, if Name is not (e.g. relative to the project).
	// Without a project, called workflows and pipelines are found relative to it, and
	// relative paths refer to its folder (ADR 0020).
	File string
	// Data is the content of the file.
	Data []byte
	// ProjectDir is the directory of the project (with project.yaml); "" without a project.
	ProjectDir string
	// Env names the environment; "" selects the project's default environment.
	Env string
	// Params are the parameter values given at start: data, ${…} and {{ … }} in them
	// stay text (K22).
	Params map[string]string
	// TriggerParams are the params of a trigger file, written by its author: ${…} in
	// them is resolved. A value in Params for the same name takes precedence.
	TriggerParams map[string]string

	// Actions are the action types. A pipeline needs them for the workflows of
	// core.workflow-executor (ADR 0021); nil there: they are checked, but cannot run.
	Actions *action.Registry
	// Transforms are the transform types. A workflow needs them for the pipelines called
	// with core.run-pipeline; nil there: calling pipelines is not available.
	Transforms *transform.Registry

	RunID string
	// Trigger names what started the run, e.g. "cron:nightly"; empty: started by hand.
	Trigger string
	// Client is the address of the caller of an http trigger.
	Client string
	// CatchUp is the missed time of a cron schedule the run catches up (catchUp:
	// latest, S37b); zero: none.
	CatchUp time.Time
	// Respond answers the waiting caller of an http trigger (http.response, S38b1, S38c);
	// passed on to called workflows.
	Respond action.Responder
	// TriggerData is trigger in expressions: run, the run that started an after trigger or the
	// failed run of an error workflow (ADR 0035, runs.TriggerRunOf), or mail, the mail that
	// started a mail trigger (ADR 0037); nil: trigger is nil.
	TriggerData map[string]any
	// History decides whether the run is kept when it has ended: all (default),
	// errors or none (runs of http triggers, S38b2).
	History string
	// Parent is the run this one belongs to (Run.Parent): the failed run of an error
	// workflow (ADR 0027), the run that started an after trigger (ADR 0035).
	Parent string
	// NoOnError starts no error workflow when the run fails (ADR 0027), e.g. for runs of
	// the editor or with runnel run --no-on-error.
	NoOnError bool
	// Secrets is the local secret store ${secret:local/…} is read from (ADR 0022), e.g.
	// secretstore.Source(secretstore.User), or that of the Windows service; passed on to
	// called workflows and pipelines. nil: the store local is not available.
	Secrets model.LocalSecrets
	// State says where the state of the project is kept and whether the run changes it (ADR
	// 0036); called workflows and pipelines share it. Without a project there is none.
	State state.Config

	// state is that of the call, for called workflows and pipelines; nil for an outer run.
	state *state.State
	// blocks are the building blocks the names of calls refer to (ADR 0032): those of
	// the project, or without a project those in the folder of the file. Found once per
	// run and shared with the called workflows and pipelines; nil: not looked up yet.
	blocks *model.Blocks
	// chain are the workflows and pipelines whose calls lead to this one; for a called
	// pipeline itself last (ADR 0021). nil for a file started on its own.
	chain []check.Caller
}

// Spec describes a workflow run to prepare.
type Spec struct {
	Start
	Observer func(workflow.Event)
	// Request is the request of the caller of an http trigger (request in expressions);
	// passed on to called workflows (S38b1).
	Request map[string]any
	// StepData keeps the input and output of each step in memory for the editor (E23a):
	// only for the runs started in the editor, never for called workflows.
	StepData bool
	// Rewrite replaces parts of the workflow before the run, as a test does (ADR 0033): it
	// returns the workflow to run and the registry with the types it uses. It is called
	// after the checks of the file, so that their messages refer to the file; secrets and
	// connections are then resolved only for the steps that run. Called workflows are not
	// rewritten. nil: none.
	Rewrite func(w *model.Workflow, reg *action.Registry) (*model.Workflow, *action.Registry, error)

	// strict rejects parameters the workflow does not declare (called workflows).
	strict bool
}

// BaseDir is the folder relative paths of a run refer to (ADR 0020): the project folder,
// or without a project the folder of the workflow or pipeline file.
func BaseDir(projectDir, file string) string {
	if projectDir != "" {
		return projectDir
	}
	return filepath.Dir(file)
}

// file returns the path of the file on disk.
func (s Start) file() string { return cmp.Or(s.File, s.Name) }

// called is the start of a workflow or pipeline that the run of s calls: it shares the
// project, environment, types, secrets, trigger, building blocks and state of its caller and
// gets only the parameters of the call. The caller sets chain.
func (s Start) called(name, file string, data []byte, params map[string]string) Start {
	return Start{Name: name, File: file, Data: data, ProjectDir: s.ProjectDir, Env: s.Env, Params: params,
		Actions: s.Actions, Transforms: s.Transforms, TriggerData: s.TriggerData, Secrets: s.Secrets, blocks: s.blocks, state: s.state}
}

// Prepared is the result of Prepare. It is also returned when Prepare fails, holding
// what was found up to the failure.
type Prepared struct {
	Runner   *workflow.Runner
	Workflow *model.Workflow
	Project  *model.Project
	Env      *model.Environment
	// Warnings found while checking the files; they do not prevent the run.
	Warnings model.Errors
	// Undeclared lists parameters given at start but not declared by the workflow;
	// they are still available as variables.
	Undeclared []string
	// Steps keeps the data of the steps (Spec.StepData); nil: none.
	Steps *stepdata.Recorder
}

// Prepare loads, checks and prepares a run. Problems in the files are returned as
// model.Errors (including the warnings found at that stage); problems with the
// environment or parameters as plain errors.
func Prepare(spec Spec) (*Prepared, error) {
	p := &Prepared{}
	if spec.blocks == nil && spec.ProjectDir != "" {
		spec.blocks = check.Blocks(spec.ProjectDir, "") // the only walk of the project folder for this run
	}
	spec.Actions = check.ProjectActions(spec.Actions, spec.ProjectDir, spec.blocks) // of plugins (S49b2) and composite actions (ADR 0034)
	w, diags, err := parseWorkflow(spec.Name, spec.Data)
	if err != nil {
		return p, err
	}
	p.Workflow = w
	if spec.blocks == nil && spec.ProjectDir == "" && hasCalls(w) {
		spec.blocks = check.Blocks("", spec.file())
	}
	diags = append(diags, check.Calls(w, spec.blocks, spec.file())...)
	// ${secret:…} outside the fields for secrets, ${…} in SQL (ADR 0022) and parameters
	// or expressions in the program of shell.run (ADR 0023) stop the run before it starts.
	diags = append(diags, w.CheckSecrets(check.ActionSecretField(spec.Actions), nil)...)
	diags = append(diags, w.CheckSQL(check.ActionSQLField(spec.Actions))...)
	diags = append(diags, w.CheckProgram(check.ActionProgramField(spec.Actions))...)
	diags = append(diags, w.CheckScript(check.ActionScriptField(spec.Actions))...)
	diags = append(diags, check.DeprecatedInWorkflow(w, spec.Actions)...)
	diags = append(diags, check.InternalInWorkflow(w, spec.Actions)...)
	if diags.HasErrors() {
		diags.Sort()
		return p, diags
	}
	p.Warnings = diags
	if spec.Rewrite != nil {
		if w, spec.Actions, err = spec.Rewrite(w, spec.Actions); err != nil {
			return p, err
		}
		p.Workflow = w
	}

	if p.Project, p.Env, err = scope(spec.ProjectDir, spec.blocks, spec.Env, spec.Name); err != nil {
		return p, err
	}

	if p.Undeclared, err = checkParams(w.Parameters, StartParams(spec.TriggerParams, spec.Params)); err != nil {
		return p, err
	}
	if spec.strict && len(p.Undeclared) > 0 {
		return p, fmt.Errorf("parameter(s) %v not declared by workflow %q (declared: %s)", p.Undeclared, w.Name, declared(w))
	}

	var defaultJoin model.JoinMode
	if p.Project != nil {
		defaultJoin = p.Project.Settings.DefaultJoin
	}
	if p.Env != nil {
		spec.Env = p.Env.Name // the default one if none was given
	}
	var start starter
	var finish finisher
	spec.state, start, finish = outerState(spec.state, spec.State, spec.ProjectDir, state.Run{Environment: spec.Env, ID: spec.RunID, Path: spec.Name})
	scope, mask := secretScope(withTriggerParams(model.Scope(w, p.Project, p.Env, spec.Params, spec.Secrets), spec.TriggerParams), spec.state)
	if errs := resolveSecrets(w, scope, spec.Actions); len(errs) > 0 {
		return p, errs
	}
	conns := connectionResolver(p.Project, p.Env, spec.Secrets, mask)
	if errs := check.ResolveConnections(check.WorkflowSteps(w, spec.Actions), conns); len(errs) > 0 {
		return p, errs
	}
	var steps workflow.StepRecorder
	if spec.StepData {
		project := p.Project
		p.Steps = stepdata.New(w, spec.Actions, mask, conns, project, func() *connection.Registry { return connectionTypes(project) })
		steps = p.Steps
	}
	p.Runner, err = workflow.Prepare(w, workflow.Options{
		Registry:    spec.Actions,
		DefaultJoin: defaultJoin,
		Scope:       scope,
		Mask:        mask,
		Connections: conns,
		Plugins:     pluginSession(spec.ProjectDir, spec.Env, mask),
		Observer:    spec.Observer,
		RunID:       spec.RunID,
		Environment: spec.Env,
		Workflows:   spec.workflows(),
		Pipelines:   spec.pipelines(),
		Request:     spec.Request,
		Trigger:     spec.TriggerData,
		Respond:     spec.Respond,
		BaseDir:     BaseDir(spec.ProjectDir, spec.file()),
		Steps:       steps,
		State:       spec.state,
		Start:       start,
		Finish:      finish,
	})
	return p, err
}

// declared lists the parameter names of a workflow for messages.
func declared(w *model.Workflow) string { return check.DeclaredOf(w.Parameters) }

// ErrMissingParameters is wrapped by the error of Prepare when required parameters are missing.
var ErrMissingParameters = errors.New("missing required parameter(s)")

// hasCalls reports whether a workflow calls other workflows or pipelines.
func hasCalls(w *model.Workflow) bool {
	return slices.ContainsFunc(w.Actions, func(a model.Action) bool { return check.CallKinds[a.Type] != "" })
}

// scope loads the project of a run and selects its environment; without a project
// directory, giving an environment is an error. blocks are those of the project if
// known (nil: the project folder is walked). name names the file in messages.
func scope(projectDir string, blocks *model.Blocks, env, name string) (*model.Project, *model.Environment, error) {
	if projectDir == "" {
		if env != "" {
			return nil, nil, fmt.Errorf("environment %s: no project (%s) found for %s", env, model.ProjectFile, name)
		}
		return nil, nil, nil
	}
	p, err := loadProject(projectDir, blocks)
	if err != nil {
		return nil, nil, err
	}
	e, err := p.SelectEnvironment(env)
	return p, e, err
}

// CheckValues checks the values given at start against the declared parameters: problems
// are values that do not match the type or allowed values ("parameter X (type): …"),
// missing the required parameters without value and default. Parameters for which skip
// reports true are not checked (e.g. fixed values of a trigger).
func CheckValues(parameters []model.Parameter, values map[string]string, skip func(name string) bool) (problems, missing []string) {
	for _, p := range parameters {
		if skip != nil && skip(p.Name) {
			continue
		}
		value, given := values[p.Name]
		if !given {
			if p.Required && p.Default == "" {
				missing = append(missing, p.Name)
			}
			continue
		}
		if _, err := p.CheckValue(value); err != nil {
			problems = append(problems, fmt.Sprintf("parameter %s (%s): %v", p.Name, p.Type.OrString(), err))
		}
	}
	return problems, missing
}

// checkParams fails for missing required parameters and values that do not match
// the declared type or allowed values. It returns the undeclared parameters, sorted.
func checkParams(parameters []model.Parameter, params map[string]string) ([]string, error) {
	declared := map[string]bool{}
	for _, p := range parameters {
		declared[p.Name] = true
	}
	problems, missing := CheckValues(parameters, params, nil)
	if len(missing) > 0 {
		prefix := ""
		if len(problems) > 0 {
			prefix = strings.Join(problems, "; ") + "; "
		}
		return nil, fmt.Errorf("%s%w %v", prefix, ErrMissingParameters, missing)
	}
	if len(problems) > 0 {
		return nil, errors.New(strings.Join(problems, "; "))
	}
	var undeclared []string
	for name := range params {
		if !declared[name] {
			undeclared = append(undeclared, name)
		}
	}
	slices.Sort(undeclared)
	return undeclared, nil
}
