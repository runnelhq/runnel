package check

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/runnelhq/runnel/internal/expr"
	"github.com/runnelhq/runnel/internal/model"
)

// Types of the actions that call another workflow or a pipeline.
const (
	ActionTypeRunWorkflow = "core.run-workflow"
	ActionTypeRunPipeline = "core.run-pipeline"
)

// CallKinds are the kinds of building blocks the actions that call others name, by
// type: core.run-workflow a workflow, core.run-pipeline a pipeline (ADR 0032).
var CallKinds = map[string]string{ActionTypeRunWorkflow: model.KindWorkflow, ActionTypeRunPipeline: model.KindPipeline}

// TransformCallKinds are the kinds of building blocks the transforms that call others name,
// by type (ADR 0021): mappings and the pipeline executor a pipeline, the workflow executor a
// workflow.
var TransformCallKinds = map[string]string{ActionTypeRunPipeline: model.KindPipeline, "core.pipeline-executor": model.KindPipeline,
	"core.workflow-executor": model.KindWorkflow}

// Calls checks the calls of other workflows and pipelines (core.run-workflow,
// core.run-pipeline) whose name is fixed (ADR 0008, 0032): the name is a name and not a
// path, the workflow or pipeline exists in blocks (the building blocks of the project)
// and can be read, the parameters are declared, required ones are given and fixed
// values fit, and no workflow calls itself, also not through others. Names with ${…} or
// {{ … }} are checked when the action runs; without allowedTargets they get a warning,
// since their target is only known then (ADR 0008, Nachtrag S25b). file is the workflow
// file on disk, to find calls back to it. With nil blocks (the project folder cannot be
// walked) only the names themselves are checked.
func Calls(w *model.Workflow, blocks *model.Blocks, file string) model.Errors {
	var errs model.Errors
	for i, a := range w.Actions {
		kind := CallKinds[a.Type]
		if kind == "" {
			continue
		}
		key := strings.ToLower(kind)
		errs = append(errs, checkDynamicTarget(w, i, a, key)...)
		name, ok := StaticText(a.With[key])
		if !ok || name == "" {
			continue
		}
		at := fmt.Sprintf("$.actions[%d].with", i)
		if msg := model.CheckRefName(kind, name); msg != "" || blocks == nil {
			if msg != "" {
				errs = append(errs, w.ErrorAt(at+"."+key, "action %q: %s", a.ID, msg))
			}
			continue
		}
		target, err := blocks.Resolve(kind, name)
		if err != nil {
			errs = append(errs, w.ErrorAt(at+"."+key, "action %q: %v", a.ID, err))
			continue
		}
		params, _ := a.With["params"].(map[string]any)
		if kind == model.KindPipeline {
			errs = append(errs, checkPipelineCall(w, at, a, blocks.File(target.Path), name, params)...)
			continue
		}
		child, err := readWorkflow(blocks.File(target.Path), name)
		if err != nil {
			errs = append(errs, w.ErrorAt(at+".workflow", "action %q: %v", a.ID, err))
			continue
		}
		errs = append(errs, checkParamsOf(w, at, a.ID, child, name, params)...)
		if chain := callsBack(blocks, Absolute(file), target, map[string]bool{}); chain != nil {
			errs = append(errs, w.ErrorAt(at+".workflow", "action %q: the workflow calls itself (%s)",
				a.ID, strings.Join(append([]string{w.Name}, chain...), " → ")))
		}
	}
	return errs
}

// checkDynamicTarget warns about a call whose target is only known when the action runs
// and that has no allowedTargets: a value from outside (parameters of a trigger, data)
// could then call any workflow or pipeline of the project.
func checkDynamicTarget(w *model.Workflow, i int, a model.Action, key string) model.Errors {
	if _, static := StaticText(a.With[key]); static || a.With[key] == nil || a.With["allowedTargets"] != nil {
		return nil
	}
	return model.Errors{w.WarningAt(fmt.Sprintf("$.actions[%d].with.%s", i, key),
		"action %q: the %s is only known when the action runs; restrict it with allowedTargets, e.g. [import-*]", a.ID, key)}
}

// StaticText returns a value as text if it is fixed, i.e. contains no ${…} or {{ … }}.
func StaticText(v any) (string, bool) {
	var s string
	switch v := v.(type) {
	case string:
		s = v
	case nil:
		return "", false
	default:
		s = expr.Format(v)
	}
	if strings.Contains(s, "${") || expr.Contains(s) {
		return "", false
	}
	return s, true
}

// readWorkflow reads the workflow file of the workflow name.
func readWorkflow(file, name string) (*model.Workflow, error) {
	data, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("unknown workflow %q (its file was removed)", name)
	} else if err != nil {
		return nil, fmt.Errorf("cannot read workflow %s: %w", name, err)
	}
	w, err := model.ParseWorkflow(file, data)
	if err != nil {
		return nil, fmt.Errorf("workflow %s has errors; check it with \"runnel validate\"", name)
	}
	return w, nil
}

// checkPipelineCall checks the parameters of a call of the pipeline name (file on disk),
// like those of workflow calls.
func checkPipelineCall(w *model.Workflow, at string, a model.Action, file, name string, params map[string]any) model.Errors {
	data, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return model.Errors{w.ErrorAt(at+".pipeline", "action %q: unknown pipeline %q (its file was removed)", a.ID, name)}
	} else if err != nil {
		return model.Errors{w.ErrorAt(at+".pipeline", "action %q: cannot read pipeline %s: %v", a.ID, name, err)}
	}
	pl, err := model.ParsePipeline(file, data)
	if err != nil {
		return model.Errors{w.ErrorAt(at+".pipeline", "action %q: pipeline %s has errors; check it with \"runnel validate\"", a.ID, name)}
	}
	return GivenParams(w.ErrorAt, at, fmt.Sprintf("action %q: ", a.ID), pl.Parameters, "pipeline "+name, params)
}

func checkParamsOf(w *model.Workflow, at, id string, child *model.Workflow, name string, params map[string]any) model.Errors {
	return GivenParams(w.ErrorAt, at, fmt.Sprintf("action %q: ", id), child.Parameters, "workflow "+name, params)
}

// ErrorAt creates an error at a YAML path of a file (Workflow.ErrorAt, Trigger.ErrorAt …).
type ErrorAt func(path, format string, args ...any) *model.Error

// GivenParams checks the parameters given to a called workflow or pipeline (what);
// at is the YAML path of the mapping that holds params, who starts the messages.
func GivenParams(errAt ErrorAt, at, who string, parameters []model.Parameter, what string, params map[string]any) model.Errors {
	var errs model.Errors
	declaredParams := map[string]model.Parameter{}
	for _, p := range parameters {
		declaredParams[p.Name] = p
		if _, given := params[p.Name]; !given && p.Required && p.Default == "" {
			errs = append(errs, errAt(at, "%smissing required parameter %s of %s", who, p.Name, what))
		}
	}
	for _, key := range slices.Sorted(maps.Keys(params)) {
		p, ok := declaredParams[key]
		if !ok {
			errs = append(errs, errAt(at+".params."+key, "%sparameter %s is not declared by %s (declared: %s)",
				who, key, what, DeclaredOf(parameters)))
			continue
		}
		if text, fixed := StaticText(params[key]); fixed {
			if _, err := p.CheckValue(text); err != nil {
				errs = append(errs, errAt(at+".params."+key, "%sparameter %s (%s): %v", who, key, p.Type.OrString(), err))
			}
		}
	}
	return errs
}

// DeclaredOf lists parameter names for messages; "none" without parameters.
func DeclaredOf(params []model.Parameter) string {
	if len(params) == 0 {
		return "none"
	}
	names := make([]string, len(params))
	for i, p := range params {
		names[i] = p.Name
	}
	return strings.Join(names, ", ")
}

// callsBack follows the fixed calls of the workflow x and returns the names of the
// workflows along the way if they lead back to the file root; nil otherwise.
func callsBack(blocks *model.Blocks, root string, x model.Block, seen map[string]bool) []string {
	file := blocks.File(x.Path)
	if Absolute(file) == root {
		return []string{x.Name}
	}
	if seen[x.Path] {
		return nil
	}
	seen[x.Path] = true
	w, err := readWorkflow(file, x.Name)
	if err != nil {
		return nil
	}
	for _, a := range w.Actions {
		name, ok := StaticText(a.With["workflow"])
		if a.Type != ActionTypeRunWorkflow || !ok || name == "" {
			continue
		}
		child, ok := blocks.Find(model.KindWorkflow, name)
		if !ok {
			continue
		}
		if chain := callsBack(blocks, root, child, seen); chain != nil {
			return append([]string{x.Name}, chain...)
		}
	}
	return nil
}
