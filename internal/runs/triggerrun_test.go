package runs

import (
	"testing"
	"time"

	"github.com/runnelhq/runnel/internal/engine/pipeline"
	"github.com/runnelhq/runnel/internal/engine/workflow"
)

func TestTriggerRunOf(t *testing.T) {
	start := time.Date(2026, 12, 1, 2, 0, 0, 0, time.UTC)
	at := func(s int) *time.Time { v := start.Add(time.Duration(s) * time.Second); return &v }
	run := Run{ID: "r1", Kind: "workflow", Name: "import", Path: "workflows/import.workflow.yaml", Trigger: "cron:nightly",
		Status: workflow.Failed, StartedAt: start, FinishedAt: at(9), Error: "broken", Outputs: map[string]any{"COUNT": "7"}}
	d := Detail{Run: run, Actions: []*ActionState{
		{ID: "late", Status: workflow.Failed, FinishedAt: at(5)},
		{ID: "ok", Status: workflow.Succeeded, FinishedAt: at(1)},
		{ID: "early", Status: workflow.Failed, FinishedAt: at(3)},
	}}
	got := TriggerRunOf(d)
	if got["action"] != "early" || got["error"] != "broken" || got["status"] != "failed" || got["trigger"] != "cron:nightly" ||
		got["finished"] != *at(9) || got["outputs"].(map[string]any)["COUNT"] != "7" || len(got["counts"].(map[string]any)) != 0 {
		t.Errorf("failed workflow: %v", got)
	}
	// Succeeded: no action and no error.
	d.Status, d.Error = workflow.Succeeded, ""
	if got := TriggerRunOf(d); got["action"] != "" || got["error"] != "" {
		t.Errorf("succeeded: %v", got)
	}
	// The error workflow gets no outputs (ADR 0027).
	f := Failure{Run: run, Action: "early"}
	if got := f.TriggerRun(); got["action"] != "early" || len(got["outputs"].(map[string]any)) != 0 {
		t.Errorf("failure: %v", got)
	}
	// Pipelines: counts per transform, no outputs; a run that has not finished uses its start.
	p := Detail{Run: Run{ID: "r2", Kind: "pipeline", Status: workflow.Succeeded, StartedAt: start, Outputs: map[string]any{"x": 1}},
		Actions: []*ActionState{{ID: "in", Counts: &pipeline.Counts{Read: 3, Written: 2, Errors: 1}}, {ID: "none"}}}
	got = TriggerRunOf(p)
	counts := got["counts"].(map[string]any)
	if c, ok := counts["in"].(map[string]any); !ok || c["read"] != int64(3) || c["written"] != int64(2) || c["errors"] != int64(1) || len(counts) != 1 ||
		len(got["outputs"].(map[string]any)) != 0 || got["finished"] != start {
		t.Errorf("pipeline: %v", got)
	}
}
