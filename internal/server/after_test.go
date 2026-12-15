package server

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/runnelhq/runnel/internal/history"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/runs"
	"github.com/runnelhq/runnel/internal/transforms"
	"github.com/runnelhq/runnel/internal/triggers"
)

// afterRuns waits until there are n runs of the trigger and returns them, newest first.
func afterRuns(t *testing.T, s *Server, trigger string, n int) []runs.Run {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		list, err := s.runs.Find(context.Background(), history.Filter{Trigger: trigger})
		if err != nil {
			t.Fatal(err)
		}
		if len(list) >= n || time.Now().After(deadline) {
			if len(list) != n {
				t.Fatalf("%d runs of %s, want %d: %+v", len(list), trigger, n, list)
			}
			return list
		}
	}
}

// Ended runs of triggers start the after triggers that wait for them (ADR 0035): with
// the trigger after:<name>, the ended run as parent and the environment of the trigger,
// also as a chain and next to the error workflow. A run that does not start counts as
// failed. Runs of the editor start none.
func TestAfterTriggers(t *testing.T) {
	dir, s := newRunProject(t)
	writeFile(t, filepath.Join(dir, "project.yaml"), "kind: Project\napiVersion: runnel/v1\nname: demo\nsettings:\n  onError: report\n")
	writeFile(t, filepath.Join(dir, "workflows", "fail.workflow.yaml"), failWorkflow)
	writeFile(t, filepath.Join(dir, "workflows", "report.workflow.yaml"), reportWorkflow)
	writeFile(t, filepath.Join(dir, "workflows", "cleanup.workflow.yaml"), "kind: Workflow\napiVersion: runnel/v1\n"+
		"actions:\n  - { id: start, type: core.start }\n  - { id: log, type: core.log, with: { message: \"cleanup in ${TARGET}\" } }\nlinks:\n  - { from: start, to: log }\n")
	writeFile(t, filepath.Join(dir, "pipelines", "count.pipeline.yaml"), "kind: Pipeline\napiVersion: runnel/v1\n"+
		"transforms:\n  - { id: read, type: csv.input, with: { path: data/in.csv, delimiter: \";\" } }\n")
	s.transforms = transforms.Builtin()
	writeFile(t, filepath.Join(dir, "triggers", "on-fail.trigger.yaml"), "kind: Trigger\napiVersion: runnel/v1\ntype: after\n"+
		"workflow: cleanup\nenvironment: dev\nwith:\n  workflow: fail\n  status: [failed]\n  overlap: allow\n")
	writeFile(t, filepath.Join(dir, "triggers", "then.trigger.yaml"), "kind: Trigger\napiVersion: runnel/v1\ntype: after\n"+
		"pipeline: count\nwith:\n  workflow: cleanup\n  overlap: allow\n")
	s.triggers.Reload()
	if probs := s.triggers.Problems(); len(probs) != 0 {
		t.Fatal(probs)
	}

	// Runs of the editor and "Run target now" start no after triggers.
	run := startRun(t, s, `{"path": "workflows/fail.workflow.yaml", "params": {"WHO": "me"}}`)
	waitRun(t, s, run.ID, func(d runs.Detail) bool { return d.Status != runs.StatusRunning })
	writeFile(t, filepath.Join(dir, "triggers", "nightly.trigger.yaml"), "kind: Trigger\napiVersion: runnel/v1\ntype: cron\n"+
		"workflow: fail\nparams: { WHO: me }\nwith: { schedule: \"0 3 * * *\" }\n")
	run = startRun(t, s, `{"trigger": "triggers/nightly.trigger.yaml"}`)
	waitRun(t, s, run.ID, func(d runs.Detail) bool { return d.Status != runs.StatusRunning })

	// A run of a trigger fails: the error workflow and the chain fail → cleanup → count.
	nightly := func(params string) *model.Trigger {
		t.Helper()
		tr, err := model.ParseTrigger("triggers/nightly.trigger.yaml", []byte("kind: Trigger\napiVersion: runnel/v1\ntype: cron\n"+
			"workflow: fail\n"+params+"with: { schedule: \"0 3 * * *\" }\n"))
		if err != nil {
			t.Fatal(err)
		}
		return tr
	}
	started, err := s.startTrigger(nightly("params: { WHO: you }\n"), triggers.StartRequest{})
	if err != nil {
		t.Fatal(err)
	}
	cleanup := afterRuns(t, s, "after:on-fail", 1)[0]
	d := waitRun(t, s, cleanup.ID, func(d runs.Detail) bool { return d.Status != runs.StatusRunning })
	if d.Status != "succeeded" || d.Parent != started.ID || d.Environment != "dev" || d.Path != "workflows/cleanup.workflow.yaml" ||
		!strings.Contains(logText(d), "cleanup in dev") {
		t.Errorf("cleanup run %+v, log %q", d.Run, logText(d))
	}
	count := afterRuns(t, s, "after:then", 1)[0]
	d = waitRun(t, s, count.ID, func(d runs.Detail) bool { return d.Status != runs.StatusRunning })
	if d.Status != "succeeded" || d.Parent != cleanup.ID || d.Kind != "pipeline" {
		t.Errorf("count run %+v", d.Run)
	}
	errorRuns(t, s, 1)

	// A run that does not start (missing parameter) counts as failed, without parent.
	if _, err := s.startTrigger(nightly(""), triggers.StartRequest{}); err == nil {
		t.Fatal("started without WHO")
	}
	cleanup = afterRuns(t, s, "after:on-fail", 2)[0]
	if cleanup.Parent != "" {
		t.Errorf("cleanup run %+v", cleanup)
	}
	afterRuns(t, s, "after:then", 2)
	errorRuns(t, s, 2)

	// The error workflow starts no after triggers: nothing waits for report, and no
	// further run of cleanup was started by it.
	time.Sleep(50 * time.Millisecond)
	afterRuns(t, s, "after:on-fail", 2)
}
