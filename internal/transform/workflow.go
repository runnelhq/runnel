package transform

import (
	"context"
	"log/slog"

	"github.com/runnelhq/runnel/internal/record"
)

// CalledWorkflow is a workflow of the project that core.workflow-executor runs (ADR
// 0021, section 4), prepared with the parameters of one run.
type CalledWorkflow interface {
	// Outputs is the schema of the outputs the workflow declares, in their order.
	Outputs() record.Schema
	// Run runs the workflow once and returns when it has ended, with its run id (empty
	// if it did not start) and its outputs; an error is that of the workflow. log
	// writes a line of the workflow to the log of the transform.
	Run(ctx context.Context, log func(slog.Level, string)) (WorkflowRun, error)
}

// WorkflowRun is what a run of a called workflow reports.
type WorkflowRun struct {
	RunID   string
	Outputs map[string]any
}

// WorkflowCall names the workflow of core.workflow-executor and its parameters.
type WorkflowCall struct {
	// Name is the name of the workflow (ADR 0032).
	Name string
	// Params are the values of its parameters.
	Params map[string]string
	// Later are parameters whose values are known only per run, from a record: they
	// count as given, their values are not checked.
	Later []string
	// Check only checks the workflow and its outputs, in Init; Run of the result is
	// not used.
	Check bool
}

// Workflows prepares the workflow of core.workflow-executor; Init of the transform calls
// it (InitContext.Workflows). The error describes why the workflow cannot run.
type Workflows func(WorkflowCall) (CalledWorkflow, error)
