package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/runnelhq/runnel/internal/history"
	"github.com/runnelhq/runnel/internal/model"
)

// statusNotStarted is the status of "runnel run --json" for a run that could not start.
const statusNotStarted = "notStarted"

// problemsError reports problems in files that keep a run from starting; it ends the
// command with exit code 2 like errExitCode.
type problemsError struct {
	diags model.Errors
}

func (e problemsError) Error() string { return e.diags.Error() }

func (e problemsError) Unwrap() error { return errExitCode(exitNotRun) }

// runProblem is a problem in a file in the result of "runnel run --json", as the server
// reports them (/validate).
type runProblem struct {
	File     string `json:"file"`
	Line     int    `json:"line,omitempty"`
	Column   int    `json:"column,omitempty"`
	Path     string `json:"path,omitempty"`
	Severity string `json:"severity"`
	Message  string `json:"message"`
}

// notStartedRun is the result of "runnel run --json" for a run that could not start.
type notStartedRun struct {
	// Path is the file as given.
	Path     string       `json:"path"`
	Kind     string       `json:"kind"`
	Status   string       `json:"status"`
	Error    string       `json:"error"`
	Problems []runProblem `json:"problems,omitempty"`
}

func notStartedResult(file string, err error) notStartedRun {
	res := notStartedRun{Path: filepath.ToSlash(file), Kind: "workflow", Status: statusNotStarted}
	if strings.HasSuffix(file, pipelineSuffix) {
		res.Kind = "pipeline"
	}
	if err == nil {
		res.Error = "the run did not start"
		return res
	}
	pe, ok := errors.AsType[problemsError](err)
	if !ok {
		res.Error = err.Error()
		return res
	}
	errs := 0
	for _, d := range pe.diags {
		if d.Severity == model.SeverityError {
			errs++
		}
		res.Problems = append(res.Problems, runProblem{File: filepath.ToSlash(d.File), Line: d.Pos.Line, Column: d.Pos.Column,
			Path: d.Path, Severity: d.Severity.String(), Message: d.Msg})
	}
	res.Error = fmt.Sprintf("the file has %d error(s)", errs)
	return res
}

// result is the result of "runnel run --json" once the run has ended: its state as
// GET /api/v1/runs/{id} shows it. Outputs and parameters larger than the history keeps
// are left out with a note in the error, as in the history.
func (r *cliRun) result(file string) any {
	if r.detail == nil {
		return notStartedResult(file, r.launchErr)
	}
	d := *r.detail
	if data, err := json.Marshal(d.Run); err == nil && len(data) > history.MaxDataBytes {
		d.Outputs, d.Params = nil, nil
		note := fmt.Sprintf("outputs and parameters not shown: more than %d bytes", history.MaxDataBytes)
		if d.Error != "" {
			note = d.Error + "; " + note
		}
		d.Error = note
	}
	return d
}
