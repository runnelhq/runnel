package core

import (
	"context"
	"errors"

	"log/slog"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/expr"
	"github.com/runnelhq/runnel/internal/model"
)

// core.run-workflow runs another workflow of the project (a sub-workflow) and waits
// until it has finished. The called workflow gets only the parameters given here,
// plus the variables of the project and environment; its outputs become the output of
// the action, e.g. {{ results.import.output.ROWS }}. A failed workflow fails the action.
var runWorkflowDefinition = action.Definition{
	Type:        "core.run-workflow",
	Category:    action.CategoryExecution,
	Reach:       action.ByContent,
	Label:       "Run Workflow",
	Description: "Runs another workflow with parameters; output: its outputs",
	Example:     "workflow: import-region\nparams:\n  REGION: north\n",
	Config:      runWorkflow{},
	New:         newRunWorkflow,
	Reference: action.Reference{
		Outputs: []action.OutputField{{Name: "output", Type: "object", Description: "The outputs of the called workflow by name, e.g. output.ROWS"}},
		Errors:  "Fails when the workflow fails, cannot be started (unknown name, parameter not declared or invalid, calls itself) or is not in allowedTargets; cancelling the run cancels the called workflow.",
	},
}

type runWorkflow struct {
	Workflow string         `json:"workflow" doc:"Workflow to run, by name (its file name without .workflow.yaml)" schema:"required,example=import"`
	Params   map[string]any `json:"params" doc:"Values for the parameters of the workflow, by name"`
	// AllowedTargets restricts a workflow given by ${…} or {{ … }} (ADR 0008, Nachtrag S25b).
	AllowedTargets []string `json:"allowedTargets" doc:"Names of the workflows this action may call, with wildcards, e.g. import-*; for a workflow given by a variable or expression"`
}

func newRunWorkflow(with map[string]any) (action.Action, error) {
	a := &runWorkflow{}
	if err := action.DecodeConfig(with, a); err != nil {
		return nil, err
	}
	if err := checkTargets(a.AllowedTargets); err != nil {
		return nil, err
	}
	return a, nil
}

func (a *runWorkflow) Execute(ctx context.Context, ec *action.ExecContext) (action.Result, error) {
	if err := ctx.Err(); err != nil {
		return action.Result{}, err
	}
	if a.Workflow == "" {
		return action.Result{}, errors.New("no workflow given")
	}
	if msg := model.CheckRefName(model.KindWorkflow, a.Workflow); msg != "" {
		return action.Result{}, errors.New(msg)
	}
	if err := allowed(a.Workflow, a.AllowedTargets, "workflow"); err != nil {
		return action.Result{}, err
	}
	if ec.RunWorkflow == nil {
		return action.Result{}, errors.New("running other workflows is not available here")
	}
	// Parameters are text, like on the command line; the called workflow converts
	// them to the declared type. Numbers, dates and lists from expressions are formatted.
	params := make(map[string]string, len(a.Params))
	for name, v := range a.Params {
		params[name] = expr.Format(v)
	}
	outputs, err := ec.RunWorkflow(ctx, a.Workflow, params)
	if err != nil {
		if ctx.Err() != nil {
			return action.Result{}, ctx.Err()
		}
		return action.Result{}, err
	}
	if outputs == nil {
		outputs = map[string]any{}
	}
	ec.Logf(slog.LevelDebug, "%s returned %d output(s)", a.Workflow, len(outputs))
	return action.Result{Output: outputs}, nil
}
