package runs

import (
	"maps"
	"time"

	"github.com/runnelhq/runnel/internal/engine/workflow"
)

// TriggerRunOf returns trigger.run in expressions for a run that ended (ADR 0035): the
// data of the run that starts an after trigger. action and error are set only when it
// failed; error is masked like the log. Workflows give their outputs, pipelines the
// counts of their transforms.
func TriggerRunOf(d Detail) map[string]any {
	var counts map[string]any
	if d.Kind == "pipeline" {
		counts = map[string]any{}
		for _, a := range d.Actions {
			if a.Counts != nil {
				counts[a.ID] = map[string]any{"read": a.Counts.Read, "written": a.Counts.Written, "errors": a.Counts.Errors}
			}
		}
	}
	return triggerRun(d.Run, firstFailed(d), counts)
}

// TriggerRun returns trigger.run in expressions for the error workflow of f (ADR 0035):
// the failed run, without its outputs (ADR 0027).
func (f Failure) TriggerRun() map[string]any {
	r := f.Run
	r.Outputs = nil
	return triggerRun(r, f.Action, nil)
}

// triggerRun builds trigger.run from a run, its first failed action and the counts of
// its transforms (pipelines).
func triggerRun(r Run, action string, counts map[string]any) map[string]any {
	status := string(r.Status)
	finished := r.StartedAt
	if r.FinishedAt != nil {
		finished = *r.FinishedAt
	}
	outputs := map[string]any{}
	if r.Kind != "pipeline" {
		maps.Copy(outputs, r.Outputs)
	}
	if counts == nil {
		counts = map[string]any{}
	}
	errText := ""
	if r.Status != workflow.Failed {
		action = ""
	} else {
		errText = r.Error
	}
	return map[string]any{
		"id": r.ID, "name": r.Name, "path": r.Path, "status": status, "trigger": r.Trigger,
		"started": r.StartedAt, "finished": finished, "action": action, "error": errText,
		"outputs": outputs, "counts": counts,
	}
}

// firstFailed returns the action or transform of d that failed first; empty if none did.
func firstFailed(d Detail) string {
	var id string
	var first *time.Time
	for _, a := range d.Actions {
		if a.Status != workflow.Failed {
			continue
		}
		if id == "" || (a.FinishedAt != nil && (first == nil || a.FinishedAt.Before(*first))) {
			id, first = a.ID, a.FinishedAt
		}
	}
	return id
}
