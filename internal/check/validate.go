// Package check holds the static checks of workflows, pipelines, connections and
// settings: what "runnel validate", the editor and the triggers check in the files
// without running them. Prepare in internal/runs uses the same checks before a run.
package check

import (
	"fmt"
	"strings"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/composite"
	"github.com/runnelhq/runnel/internal/engine/pipeline"
	"github.com/runnelhq/runnel/internal/engine/workflow"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/schema"
	"github.com/runnelhq/runnel/internal/transform"
)

// WorkflowCheck describes how Workflow checks a workflow ("runnel validate" and
// the editor).
type WorkflowCheck struct {
	// Variables checks the variables of the workflow against Project, Env and Params;
	// false if the project cannot be read.
	Variables bool
	Project   *model.Project
	Env       string
	Params    map[string]string

	Registry *action.Registry
	// ProjectDir and File locate the workflow for the calls of other workflows and
	// pipelines (Calls) and its error workflow.
	ProjectDir string
	File       string
	// Blocks are the building blocks names refer to (ADR 0032); nil: those of
	// ProjectDir, or of the folder of File without a project (see Blocks).
	Blocks *model.Blocks
}

// Workflow checks a workflow beyond its fields, like before a run: its variables,
// then – only on an otherwise valid workflow – the types and configurations of its
// actions and its calls of other workflows and pipelines. diags are the problems found
// so far (e.g. those of w.Validate); the result holds them and the new ones, sorted.
// The error is set for problems unrelated to the content (e.g. an unknown environment).
func Workflow(w *model.Workflow, diags model.Errors, c WorkflowCheck) (model.Errors, error) {
	c.Registry = ProjectActions(c.Registry, c.ProjectDir, c.Blocks) // of plugins (S49b2) and composite actions (ADR 0034)
	if c.Variables {
		contexts, err := model.VarContexts(w, c.Project, c.Env, c.Params)
		if err != nil {
			return nil, err
		}
		diags = append(diags, w.CheckVariables(contexts)...)
	}
	var stores []string // with the project known, the default stores are checked too
	if c.Variables {
		stores = model.SecretStoresOf(c.Project, c.Env)
	}
	diags = append(diags, w.CheckSecrets(ActionSecretField(c.Registry), stores)...)
	diags = append(diags, w.CheckSQL(ActionSQLField(c.Registry))...)
	diags = append(diags, w.CheckProgram(ActionProgramField(c.Registry))...)
	diags = append(diags, w.CheckScript(ActionScriptField(c.Registry))...)
	if c.Variables && c.Project != nil {
		diags = append(diags, checkConnectionRefs(WorkflowSteps(w, c.Registry), c.Project, c.Env, c.Params)...)
	}
	diags = append(diags, DeprecatedInWorkflow(w, c.Registry)...)
	diags = append(diags, InternalInWorkflow(w, c.Registry)...)
	diags = append(diags, ResultWithJoins(w)...)
	blocks := c.Blocks
	if blocks == nil && c.Project != nil {
		blocks = c.Project.Blocks
	}
	if blocks == nil {
		blocks = Blocks(c.ProjectDir, c.File)
	}
	if !diags.HasErrors() {
		diags = append(diags, workflow.Check(w, workflow.Options{Registry: c.Registry})...)
		diags = append(diags, Calls(w, blocks, c.File)...)
	}
	diags = append(diags, OnError(w.ErrorAt, w.WarningAt, w.Settings.OnError, blocks, w.Name)...)
	diags.Sort()
	return diags, nil
}

// Pipeline checks a pipeline beyond its fields and graph, like before a run: the
// types, configurations and fields of its transforms (ADR 0007) and its mappings (ADR
// 0021), only if diags (the problems found so far) has no errors and registry is set.
// env limits the check of connections named by variables to one environment (empty: all).
// file is the pipeline file on disk, to find mappings calling it. The result is sorted.
func Pipeline(p *model.Pipeline, diags model.Errors, registry *transform.Registry, project *model.Project, env, file string) model.Errors {
	var blocks *model.Blocks
	if project != nil {
		registry = WithPluginTransforms(registry, project.Dir, project.Blocks) // transforms of plugins (S50a)
		blocks = project.Blocks
	}
	diags = append(diags, p.CheckSecrets(TransformSecretField(registry), nil)...)
	diags = append(diags, p.CheckSQL(TransformSQLField(registry))...)
	diags = append(diags, p.CheckScript(TransformScriptField(registry))...)
	if project != nil {
		diags = append(diags, checkConnectionRefs(PipelineSteps(p, registry), project, env, nil)...)
		if blocks == nil {
			blocks = Blocks(project.Dir, "")
		}
		diags = append(diags, OnError(p.ErrorAt, p.WarningAt, p.Settings.OnError, blocks, "")...)
	}
	diags = append(diags, DeprecatedInPipeline(p, registry)...)
	if !diags.HasErrors() && registry != nil {
		if blocks == nil {
			blocks = Blocks("", file)
		}
		diags = append(diags, pipeline.Check(p, PipelineOptions(blocks, registry, file))...)
	}
	diags.Sort()
	return diags
}

// DeprecatedInWorkflow warns about each renamed or deprecated field in the actions of
// a workflow, with the replacement (ADR 0029, section 4).
func DeprecatedInWorkflow(w *model.Workflow, reg *action.Registry) model.Errors {
	if reg == nil {
		return nil
	}
	return WorkflowSteps(w, reg).deprecated(func(typ string) []action.Deprecated {
		def, _ := reg.Lookup(typ)
		return def.Deprecated
	})
}

// InternalInWorkflow reports each action of a workflow whose type is an internal
// composite action (internal: true, ADR 0034): only composite actions may use it.
func InternalInWorkflow(w *model.Workflow, reg *action.Registry) model.Errors {
	if reg == nil {
		return nil
	}
	var diags model.Errors
	for i, a := range w.Actions {
		if d, ok := reg.Descriptor(a.Type); ok && d.Internal {
			diags = append(diags, w.ErrorAt(fmt.Sprintf("$.actions[%d].type", i), "action %q: %s", a.ID, composite.InternalUse(a.Type)))
		}
	}
	return diags
}

// DeprecatedInPipeline is DeprecatedInWorkflow for the transforms of a pipeline.
func DeprecatedInPipeline(p *model.Pipeline, reg *transform.Registry) model.Errors {
	if reg == nil {
		return nil
	}
	return PipelineSteps(p, reg).deprecated(func(typ string) []action.Deprecated {
		def, _ := reg.Lookup(typ)
		return def.Deprecated
	})
}

// deprecated warns about the renamed or deprecated fields of the steps; fields returns
// them for a step type.
func (s Steps) deprecated(fields func(typ string) []action.Deprecated) model.Errors {
	var diags model.Errors
	for i, typ := range s.types {
		for _, u := range action.FindDeprecated(s.withs[i], fields(typ)) {
			diags = append(diags, s.warningAt(fmt.Sprintf("$.%s[%d].with%s", s.list, i, u.Path), "%s %q: %s", s.noun, s.ids[i], u.Message))
		}
	}
	return diags
}

// ActionSecretField tells whether a field of an action type holds a secret (format
// runnel-secret, ADR 0022): only such fields may use ${secret:…}.
func ActionSecretField(reg *action.Registry) func(typ, field string) bool {
	return func(typ, field string) bool {
		if reg == nil {
			return false
		}
		d, ok := reg.Descriptor(typ)
		return ok && secretField(d.Schema, field)
	}
}

// TransformSecretField is ActionSecretField for transforms.
func TransformSecretField(reg *transform.Registry) func(typ, field string) bool {
	return func(typ, field string) bool {
		if reg == nil {
			return false
		}
		d, ok := reg.Descriptor(typ)
		return ok && secretField(d.Schema, field)
	}
}

func secretField(s *schema.Schema, field string) bool {
	if s == nil {
		return false
	}
	// A value in a mapping of secrets, e.g. env.TOKEN of shell.run, or in the params of
	// a script (ADR 0028), e.g. params.TOKEN of core.script, but not nested deeper.
	rest := ""
	if i := strings.IndexAny(field, ".["); i >= 0 {
		field, rest = field[:i], field[i:]
	}
	for _, p := range s.Properties {
		if p.Name == field {
			return p.Schema.Format == schema.FormatSecret ||
				p.Schema.Format == schema.FormatParams && rest != "" && strings.Count(rest, ".")+strings.Count(rest, "[") == 1
		}
	}
	return false
}
