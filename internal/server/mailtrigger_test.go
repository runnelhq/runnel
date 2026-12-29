package server

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/runs"
	"github.com/runnelhq/runnel/internal/triggers"
)

// trigger.mail (ADR 0037) in the params of a mail trigger and in its target. The texts come from
// the sender and are data: neither {{ … }} nor ${…} in them is resolved. A reason a run does not
// start for is reported to the error workflow once.
func TestTriggerMail(t *testing.T) {
	dir, s := newRunProject(t)
	writeFile(t, filepath.Join(dir, "project.yaml"), "kind: Project\napiVersion: runnel/v1\nname: demo\nsettings:\n  onError: report\n")
	writeFile(t, filepath.Join(dir, "workflows", "report.workflow.yaml"), reportWorkflow)
	writeFile(t, filepath.Join(dir, "workflows", "show.workflow.yaml"), "kind: Workflow\napiVersion: runnel/v1\n"+
		"parameters:\n  - { name: SUBJECT }\nactions:\n  - { id: start, type: core.start }\n"+
		"  - { id: log, type: core.log, with: { message: \"param=${SUBJECT} subject={{ trigger?.mail?.subject }} files={{ len(trigger?.mail?.attachments ?? []) }} run={{ trigger?.run == nil }}\" } }\n"+
		"links:\n  - { from: start, to: log }\n")
	parse := func(target string) *model.Trigger {
		t.Helper()
		tr, err := model.ParseTrigger("triggers/in.trigger.yaml", []byte("kind: Trigger\napiVersion: runnel/v1\ntype: mail\nworkflow: "+target+"\n"+
			"params: { SUBJECT: \"{{ trigger?.mail?.subject ?? 'none' }}\" }\nwith: { connection: box, moveTo: Done }\n"))
		if err != nil {
			t.Fatal(err)
		}
		return tr
	}
	shown := func(r triggers.StartRequest) string {
		t.Helper()
		started, err := s.startTrigger(parse("show"), r)
		if err != nil {
			t.Fatal(err)
		}
		d := waitRun(t, s, started.ID, func(d runs.Detail) bool { return d.Status != runs.StatusRunning })
		if d.Trigger != "mail:in" {
			t.Errorf("trigger %q", d.Trigger)
		}
		return logText(d)
	}
	bad := "${TARGET} {{ 1 + 1 }}"
	mail := triggers.StartRequest{Trigger: map[string]any{"mail": map[string]any{"id": "m1", "subject": bad, "attachments": []any{map[string]any{"name": "a.pdf"}}}}}
	if got := shown(mail); !strings.Contains(got, "param="+bad+" subject="+bad+" files=1 run=true") {
		t.Errorf("log %q", got)
	}
	if got := shown(triggers.StartRequest{}); !strings.Contains(got, "param=none") || !strings.Contains(got, "files=0 run=true") {
		t.Errorf("without a mail: log %q", got)
	}

	_, err := s.startTrigger(parse("missing"), mail)
	if err == nil {
		t.Fatal("a missing workflow was started")
	}
	writeFile(t, filepath.Join(dir, "workflows", "broken.workflow.yaml"), "kind: Workflow\napiVersion: runnel/v1\nparameters:\n  - { name: SUBJECT }\nactions:\n  - { id: x, type: nope.nope }\n")
	for range 3 {
		_, err := s.startTrigger(parse("broken"), mail)
		if err == nil {
			t.Fatal("a broken workflow was started")
		}
		mail.Before = err.Error()
	}
	errorRuns(t, s, 1)
	time.Sleep(50 * time.Millisecond)
	errorRuns(t, s, 1)
}
