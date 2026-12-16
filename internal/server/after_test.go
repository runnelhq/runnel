package server

import (
	"context"
	"net/http"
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

// trigger.run (ADR 0035): the run that started an after trigger, in the params of the
// trigger, in workflows and in pipelines; the failed run in the error workflow. Values
// from it are data: ${…} in them is not resolved.
func TestTriggerRun(t *testing.T) {
	dir, s := newRunProject(t)
	s.transforms = transforms.Builtin()
	writeFile(t, filepath.Join(dir, "project.yaml"), "kind: Project\napiVersion: runnel/v1\nname: demo\nsettings:\n  onError: report\n")
	writeFile(t, filepath.Join(dir, "workflows", "fail.workflow.yaml"), failWorkflow)
	writeFile(t, filepath.Join(dir, "workflows", "report.workflow.yaml"), "kind: Workflow\napiVersion: runnel/v1\nactions:\n"+
		"  - { id: start, type: core.start }\n"+
		"  - { id: log, type: core.log, with: { message: \"report {{ trigger.run.action }} {{ trigger.run.status }} outputs={{ len(trigger.run.outputs) }}\" } }\n"+
		"links:\n  - { from: start, to: log }\n")
	writeFile(t, filepath.Join(dir, "workflows", "ok.workflow.yaml"), "kind: Workflow\napiVersion: runnel/v1\n"+
		"outputs:\n  - { name: COUNT, value: \"7\" }\nactions:\n  - { id: start, type: core.start }\n")
	writeFile(t, filepath.Join(dir, "workflows", "show.workflow.yaml"), "kind: Workflow\napiVersion: runnel/v1\n"+
		"parameters:\n  - { name: FROM }\nactions:\n  - { id: start, type: core.start }\n"+
		"  - { id: log, type: core.log, with: { message: \"from=${FROM} id={{ trigger.run.id }} status={{ trigger.run.status }} action={{ trigger.run.action }} error={{ trigger.run.error }} trigger={{ trigger.run.trigger }} outputs={{ toJSON(trigger.run.outputs) }} counts={{ toJSON(trigger.run.counts) }} later={{ trigger.run.finished >= trigger.run.started }}\" } }\n"+
		"links:\n  - { from: start, to: log }\n")
	writeFile(t, filepath.Join(dir, "pipelines", "count.pipeline.yaml"), "kind: Pipeline\napiVersion: runnel/v1\ntransforms:\n"+
		"  - { id: read, type: csv.input, with: { path: data/in.csv, delimiter: \";\" } }\n"+
		"  - { id: keep, type: core.filter, with: { condition: \"{{ trigger?.run?.status == 'succeeded' }}\" } }\n"+
		"links:\n  - { from: read, to: keep }\n")
	after := func(name, target, source, extra string) {
		writeFile(t, filepath.Join(dir, "triggers", name+".trigger.yaml"), "kind: Trigger\napiVersion: runnel/v1\ntype: after\n"+
			target+"\n"+extra+"with:\n  "+source+"\n  status: [succeeded, failed]\n  overlap: allow\n")
	}
	after("on-fail", "workflow: show", "workflow: fail", "params:\n  FROM: \"{{ trigger.run.name + '/' + '$' + '{TARGET}' }}\"\n")
	after("on-ok", "workflow: show", "workflow: ok", "")
	after("count", "pipeline: count", "workflow: ok", "")
	after("on-count", "workflow: show", "pipeline: count", "")
	s.triggers.Reload()
	if probs := s.triggers.Problems(); len(probs) != 0 {
		t.Fatal(probs)
	}
	cron := func(target, params string) *model.Trigger {
		t.Helper()
		tr, err := model.ParseTrigger("triggers/nightly.trigger.yaml", []byte("kind: Trigger\napiVersion: runnel/v1\ntype: cron\n"+
			"workflow: "+target+"\n"+params+"with: { schedule: \"0 3 * * *\" }\n"))
		if err != nil {
			t.Fatal(err)
		}
		return tr
	}
	shown := func(trigger string, n int) string {
		t.Helper()
		r := afterRuns(t, s, trigger, n)[0]
		d := waitRun(t, s, r.ID, func(d runs.Detail) bool { return d.Status != runs.StatusRunning })
		if d.Status != "succeeded" {
			t.Fatalf("run %+v, log %q", d.Run, logText(d))
		}
		return strings.NewReplacer("\n", "", "  ", "").Replace(logText(d)) // toJSON indents
	}

	// A failed run: action and error, the value of the param stays as it is.
	started, err := s.startTrigger(cron("fail", "params: { WHO: you }\n"), triggers.StartRequest{})
	if err != nil {
		t.Fatal(err)
	}
	want := "from=fail/${TARGET} id=" + started.ID + " status=failed action=boom error=broken for you trigger=cron:nightly outputs={} counts={} later=true"
	if got := shown("after:on-fail", 1); !strings.Contains(got, want) {
		t.Errorf("log %q, want %q", got, want)
	}
	// The error workflow gets the failed run, without its outputs.
	e := errorRuns(t, s, 1)[0]
	d := waitRun(t, s, e.ID, func(d runs.Detail) bool { return d.Status != runs.StatusRunning })
	if !strings.Contains(logText(d), "report boom failed outputs=0") {
		t.Errorf("error run log %q", logText(d))
	}

	// A succeeded workflow gives its outputs; the pipeline started after it sees
	// trigger, and the run after the pipeline its counts.
	if _, err := s.startTrigger(cron("ok", ""), triggers.StartRequest{}); err != nil {
		t.Fatal(err)
	}
	if got := shown("after:on-ok", 1); !strings.Contains(got, `status=succeeded action= error= trigger=cron:nightly outputs={"COUNT": "7"} counts={}`) {
		t.Errorf("log %q", got)
	}
	want = `counts={"keep": {"errors": 0,"read": 1,"written": 1},"read": {"errors": 0,"read": 0,"written": 1}}`
	if got := shown("after:on-count", 1); !strings.Contains(got, "status=succeeded") || !strings.Contains(got, "trigger=after:count") ||
		!strings.Contains(got, `outputs={}`) || !strings.Contains(got, want) {
		t.Errorf("log %q, want %q", got, want)
	}

	// "Run target now" of an after trigger: trigger is nil; the expression in its
	// params fails, the pipeline runs with trigger nil.
	expect(t, do(t, s, "POST", "/api/v1/runs", `{"trigger": "triggers/on-fail.trigger.yaml"}`), http.StatusUnprocessableEntity, "parameter FROM of trigger on-fail")
	run := startRun(t, s, `{"trigger": "triggers/count.trigger.yaml"}`)
	d = waitRun(t, s, run.ID, func(d runs.Detail) bool { return d.Status != runs.StatusRunning })
	if d.Status != "succeeded" || d.Actions[1].Counts == nil || d.Actions[1].Counts.Written != 0 {
		t.Errorf("count run %+v %+v", d.Run, d.Actions[1])
	}
}
