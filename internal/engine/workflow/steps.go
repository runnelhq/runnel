package workflow

import (
	"context"
	"time"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/expr"
	"github.com/runnelhq/runnel/internal/model"
)

// SkipReason is the reason the engine gives for a skipped action (ADR 0003).
const SkipReason = "no incoming link applies"

// SkipReasonNotAll is the reason for an action with join allSucceeded that is skipped
// because one of its incoming links did not fire.
const SkipReasonNotAll = "join allSucceeded: an incoming link did not fire"

// StepRecorder receives the data of the steps of a run: what each action got and
// returned (E23a). The runs package sets it only for the runs started in the editor;
// without it (nil) the engine collects nothing.
type StepRecorder interface {
	// Start is called once before the first action with the context of expressions at
	// the start of the run: vars, params and run (E25a). The maps must not be changed.
	Start(vars, params, run map[string]any)
	// Begin is called for each execution of an action (loops and join each run it again)
	// with the index of the link that started it (-1: none, e.g. the start action).
	Begin(a *model.Action, startedBy int) StepTrace
	// Skipped is called when an action is skipped, with the reason.
	Skipped(a *model.Action, reason string)
	// Link is called for each evaluation of an enabled link, and for the links that were
	// not evaluated: their source was skipped, the join of their target timed out or the
	// run ended before (E23d1).
	Link(ev LinkEval)
}

// LinkResult is the result of a link in a run (E23d1).
type LinkResult string

// Results of a link.
const (
	LinkFollowed     LinkResult = "followed"
	LinkNotFollowed  LinkResult = "not followed"
	LinkNotEvaluated LinkResult = "not evaluated"
)

// LinkReason tells why a link was followed or not.
type LinkReason string

// Reasons of the result of a link.
const (
	// ReasonStatus: the status of the source decided (success, failure, always).
	ReasonStatus LinkReason = "status"
	// ReasonCondition: the value of the expression in when decided.
	ReasonCondition LinkReason = "condition"
	// ReasonError: the condition could not be evaluated; the run fails.
	ReasonError         LinkReason = "error"
	ReasonSourceSkipped LinkReason = "source skipped"
	ReasonJoinTimedOut  LinkReason = "join timed out"
	ReasonRunEnded      LinkReason = "run ended"
)

// LinkEval is one evaluation of a link (E23d1).
type LinkEval struct {
	// Link is the index of the link in the workflow.
	Link   int
	Result LinkResult
	Reason LinkReason
	// Source is the execution of the source that was evaluated; nil if the source did
	// not run (then Status is Skipped or empty).
	Source StepTrace
	Status Status
	// IgnoredError: the source failed, but continueOnError counts it as succeeded.
	IgnoredError bool
	// When is the condition after ${…}, Parts the values of its parts and Err the error
	// of the evaluation (only for conditions with an expression).
	When  string
	Parts []expr.Part
	Err   error
}

// CallTrace is a StepTrace that also keeps the steps inside a composite action (E44b4a).
type CallTrace interface {
	// Call returns the recorder for the content w of the call in entry (from 1; 0 without
	// forEach), with the action types reg of the run; nil: none.
	Call(entry int, w *model.Workflow, reg *action.Registry) StepRecorder
}

type callStepsKey struct{}

// withCallSteps passes the recorder of the content of a composite action called by the
// attempt of entry to the action, if trace keeps calls.
func withCallSteps(ctx context.Context, trace StepTrace, entry int) context.Context {
	ct, ok := trace.(CallTrace)
	if !ok {
		return context.WithValue(ctx, callStepsKey{}, nil)
	}
	return context.WithValue(ctx, callStepsKey{}, func(w *model.Workflow, reg *action.Registry) StepRecorder {
		return ct.Call(entry, w, reg)
	})
}

// CallSteps returns the recorder for the content w of a composite action that the
// current action runs (Options.Steps of its runner), and ctx without it, so that the
// actions inside do not take it; nil: the data of the steps inside is not kept.
func CallSteps(ctx context.Context, w *model.Workflow, reg *action.Registry) (StepRecorder, context.Context) {
	f, _ := ctx.Value(callStepsKey{}).(func(*model.Workflow, *action.Registry) StepRecorder)
	if f == nil {
		return nil, ctx
	}
	return f(w, reg), context.WithValue(ctx, callStepsKey{}, nil)
}

// StepTrace collects the data of one execution of an action. Attempt and Entry may be
// called by several goroutines at the same time (forEach with parallel).
type StepTrace interface {
	// Entries is called with the number of entries of forEach before they run.
	Entries(n int)
	// Attempt is called after each attempt: entry is the number of the entry of forEach
	// (from 1; 0 without forEach) and row its value, with the configuration as it reached
	// the action (nil if it could not be resolved), res and err what the action returned.
	Attempt(entry int, row any, attempt int, with map[string]any, res action.Result, err error)
	// Entry is called when an entry of forEach has ended (cancelled: stopped because
	// another entry failed).
	Entry(entry int, status Status)
	// End is called when the execution has ended, with the result of the action (for
	// forEach the list of the entries).
	End(status Status, d time.Duration, res action.Result, err error)
}
