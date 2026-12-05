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

// Calls checks the calls of other workflows (core.run-workflow) whose path is
// fixed (ADR 0008): the file exists and can be read, the parameters are declared,
// required ones are given and fixed values fit, and no workflow calls itself, also
// not through others, and the file lies in the project folder. Paths with ${…} or
// {{ … }} are checked when the action runs; without allowedTargets they get a warning,
// since their target is only known then (ADR 0008, Nachtrag S25b).
// projectDir and file are as in prepare.Spec (file: the workflow file on disk).
func Calls(w *model.Workflow, projectDir, file string) model.Errors {
	var errs model.Errors
	for i, a := range w.Actions {
		if a.Type == ActionTypeRunPipeline || a.Type == ActionTypeRunWorkflow {
			errs = append(errs, checkDynamicTarget(w, i, a)...)
		}
		if a.Type == ActionTypeRunPipeline {
			errs = append(errs, checkPipelineCall(w, i, a, projectDir, file)...)
			continue
		}
		path, ok := StaticText(a.With["workflow"])
		if a.Type != ActionTypeRunWorkflow || !ok || path == "" {
			continue
		}
		at := fmt.Sprintf("$.actions[%d].with", i)
		childFile, name := Resolve(projectDir, file, path)
		if err := InProject(projectDir, childFile, "workflow", name); err != nil {
			errs = append(errs, w.ErrorAt(at+".workflow", "action %q: %v", a.ID, err))
			continue
		}
		child, err := readWorkflow(childFile, name)
		if err != nil {
			errs = append(errs, w.ErrorAt(at+".workflow", "action %q: %v", a.ID, err))
			continue
		}
		params, _ := a.With["params"].(map[string]any)
		errs = append(errs, checkParamsOf(w, at, a.ID, child, name, params)...)
		if chain := callsBack(projectDir, Absolute(file), w.Name, childFile, name, map[string]bool{}); chain != nil {
			errs = append(errs, w.ErrorAt(at+".workflow", "action %q: the workflow calls itself (%s)",
				a.ID, strings.Join(append([]string{w.Name}, chain...), " → ")))
		}
	}
	return errs
}

// checkDynamicTarget warns about a call whose target is only known when the action runs
// and that has no allowedTargets: a value from outside (parameters of a trigger, data)
// could then call any workflow or pipeline of the project.
func checkDynamicTarget(w *model.Workflow, i int, a model.Action) model.Errors {
	key, what, example := "pipeline", "pipeline", "pipelines/import-*.pipeline.yaml"
	if a.Type == ActionTypeRunWorkflow {
		key, what, example = "workflow", "workflow", "workflows/import-*.workflow.yaml"
	}
	if _, static := StaticText(a.With[key]); static || a.With[key] == nil || a.With["allowedTargets"] != nil {
		return nil
	}
	return model.Errors{w.WarningAt(fmt.Sprintf("$.actions[%d].with.%s", i, key),
		"action %q: the %s is only known when the action runs; restrict it with allowedTargets, e.g. [%s]", a.ID, what, example)}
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

func readWorkflow(file, name string) (*model.Workflow, error) {
	data, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("workflow file %s not found", name)
	} else if err != nil {
		return nil, fmt.Errorf("cannot read workflow file %s: %w", name, err)
	}
	w, err := model.ParseWorkflow(name, data)
	if err != nil {
		return nil, fmt.Errorf("workflow file %s has errors; check it with \"runnel validate\"", name)
	}
	return w, nil
}

// checkPipelineCall checks a call of a pipeline (core.run-pipeline) with a fixed path:
// the file exists and is a pipeline, and the parameters fit (like workflow calls).
func checkPipelineCall(w *model.Workflow, i int, a model.Action, projectDir, file string) model.Errors {
	path, ok := StaticText(a.With["pipeline"])
	if !ok || path == "" {
		return nil
	}
	at := fmt.Sprintf("$.actions[%d].with", i)
	childFile, name := Resolve(projectDir, file, path)
	if err := InProject(projectDir, childFile, "pipeline", name); err != nil {
		return model.Errors{w.ErrorAt(at+".pipeline", "action %q: %v", a.ID, err)}
	}
	data, err := os.ReadFile(childFile)
	if errors.Is(err, fs.ErrNotExist) {
		return model.Errors{w.ErrorAt(at+".pipeline", "action %q: pipeline file %s not found", a.ID, name)}
	} else if err != nil {
		return model.Errors{w.ErrorAt(at+".pipeline", "action %q: cannot read pipeline file %s: %v", a.ID, name, err)}
	}
	pl, err := model.ParsePipeline(name, data)
	if err != nil {
		return model.Errors{w.ErrorAt(at+".pipeline", "action %q: pipeline file %s has errors; check it with \"runnel validate\"", a.ID, name)}
	}
	params, _ := a.With["params"].(map[string]any)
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

// callsBack follows the fixed calls of a workflow file and returns the names of the
// workflows along the way if they lead back to root; nil otherwise.
func callsBack(projectDir, root, rootName, file, name string, seen map[string]bool) []string {
	abs := Absolute(file)
	if abs == root {
		return []string{rootName}
	}
	if seen[abs] {
		return nil
	}
	seen[abs] = true
	w, err := readWorkflow(file, name)
	if err != nil {
		return nil
	}
	for _, a := range w.Actions {
		path, ok := StaticText(a.With["workflow"])
		if a.Type != ActionTypeRunWorkflow || !ok || path == "" {
			continue
		}
		childFile, childName := Resolve(projectDir, file, path)
		if chain := callsBack(projectDir, root, rootName, childFile, childName, seen); chain != nil {
			return append([]string{w.Name}, chain...)
		}
	}
	return nil
}
