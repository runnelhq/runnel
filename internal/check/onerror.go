package check

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/runnelhq/runnel/internal/model"
)

// Parameters given to an error workflow (ADR 0027), if it declares them.
const (
	ParamFailedRun      = "FAILED_RUN"
	ParamFailedPath     = "FAILED_PATH"
	ParamFailedName     = "FAILED_NAME"
	ParamFailedAction   = "FAILED_ACTION"
	ParamFailedError    = "FAILED_ERROR"
	ParamFailedTrigger  = "FAILED_TRIGGER"
	ParamFailedStarted  = "FAILED_STARTED"
	ParamFailedFinished = "FAILED_FINISHED"
)

// FailedParams lists the parameters an error workflow can declare.
var FailedParams = []string{ParamFailedRun, ParamFailedPath, ParamFailedName, ParamFailedAction,
	ParamFailedError, ParamFailedTrigger, ParamFailedStarted, ParamFailedFinished}

// OnError checks settings.onError of project.yaml, a workflow or a pipeline (ADR
// 0027) against the building blocks of the project (ADR 0032): the error workflow
// exists, has no required parameters besides FAILED_… and declares those as string.
// self is the name of the workflow with the setting ("" for project.yaml and pipelines);
// a workflow that names itself gets a warning. errAt and warnAt locate the problems at
// "$.settings.onError". With nil blocks (the project folder cannot be walked) only the
// syntax is checked, with the file.
func OnError(errAt, warnAt ErrorAt, value string, blocks *model.Blocks, self string) model.Errors {
	const at = "$.settings.onError"
	if value == "" || value == model.OnErrorNone || model.CheckOnErrorName(value) != "" || blocks == nil {
		return nil // the syntax is checked with the file
	}
	if self != "" && value == self {
		return model.Errors{warnAt(at, "onError names this workflow itself; it is ignored here (the setting of %s applies)", model.ProjectFile)}
	}
	x, err := blocks.Resolve(model.KindWorkflow, value)
	if err != nil {
		return model.Errors{errAt(at, "onError: %v", err)}
	}
	file := blocks.File(x.Path)
	data, err := os.ReadFile(filepath.FromSlash(file))
	if errors.Is(err, fs.ErrNotExist) {
		return model.Errors{errAt(at, "onError: unknown workflow %q (its file was removed)", value)}
	} else if err != nil {
		return model.Errors{errAt(at, "cannot read error workflow %s: %v", value, err)}
	}
	w, err := model.ParseWorkflow(file, data)
	if err != nil {
		return model.Errors{errAt(at, "error workflow %s has errors; check it with \"runnel validate\"", value)}
	}
	var errs model.Errors
	for _, p := range w.Parameters {
		switch {
		case slices.Contains(FailedParams, p.Name):
			if p.Type.OrString() != model.TypeString {
				errs = append(errs, errAt(at, "error workflow %s: parameter %s must be of type string, not %s", value, p.Name, p.Type))
			}
		case p.Required && p.Default == "":
			errs = append(errs, errAt(at, "error workflow %s: required parameter %s is not given; an error workflow only gets %s",
				value, p.Name, strings.Join(FailedParams, ", ")))
		}
	}
	return errs
}
