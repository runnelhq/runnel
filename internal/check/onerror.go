package check

import (
	"errors"
	"io/fs"
	"os"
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
// 0027) against the project: the error workflow exists, is a workflow, has no required
// parameters besides FAILED_… and declares those as string. self is the file of the
// setting ("" for project.yaml); a workflow that names itself gets a warning. errAt and
// warnAt locate the problems at "$.settings.onError".
func OnError(errAt, warnAt ErrorAt, value, projectDir, self string) model.Errors {
	const at = "$.settings.onError"
	if value == "" || value == model.OnErrorNone || model.CheckOnErrorPath(value) != "" {
		return nil // the syntax is checked with the file
	}
	file, name := Resolve(projectDir, self, value)
	if self != "" && Absolute(file) == Absolute(self) {
		return model.Errors{warnAt(at, "onError names this workflow itself; it is ignored here (the setting of %s applies)", model.ProjectFile)}
	}
	data, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return model.Errors{errAt(at, "error workflow %s not found", name)}
	} else if err != nil {
		return model.Errors{errAt(at, "cannot read error workflow %s: %v", name, err)}
	}
	w, err := model.ParseWorkflow(name, data)
	if err != nil {
		return model.Errors{errAt(at, "error workflow %s has errors; check it with \"runnel validate\"", name)}
	}
	var errs model.Errors
	for _, p := range w.Parameters {
		switch {
		case slices.Contains(FailedParams, p.Name):
			if p.Type.OrString() != model.TypeString {
				errs = append(errs, errAt(at, "error workflow %s: parameter %s must be of type string, not %s", name, p.Name, p.Type))
			}
		case p.Required && p.Default == "":
			errs = append(errs, errAt(at, "error workflow %s: required parameter %s is not given; an error workflow only gets %s",
				name, p.Name, strings.Join(FailedParams, ", ")))
		}
	}
	return errs
}
