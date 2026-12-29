package server

import (
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/runnelhq/runnel/internal/actions"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/runs"
	"github.com/runnelhq/runnel/internal/state"
	"github.com/runnelhq/runnel/internal/triggers"
)

// A run started by a trigger stores its state, one of the editor only reads it (S104a).
func TestRunState(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "demo")
	writeFile(t, filepath.Join(dir, "project.yaml"), "kind: Project\napiVersion: runnel/v1\nname: demo\n")
	writeFile(t, filepath.Join(dir, "workflows", "mark.workflow.yaml"), `kind: Workflow
apiVersion: runnel/v1
parameters:
  - { name: N, type: int, default: "1" }
actions:
  - { id: start, type: core.start }
  - { id: set, type: core.set-state, with: { key: n, value: "{{ params.N }}" } }
links:
  - { from: start, to: set }
`)
	writeFile(t, filepath.Join(dir, "triggers", "hourly.trigger.yaml"), "kind: Trigger\napiVersion: runnel/v1\ntype: interval\nworkflow: mark\nenabled: false\nparams:\n  N: 3\nwith:\n  every: 1h\n")
	s, err := New(Options{Dir: dir, Registry: actions.Builtin(), UI: fstest.MapFS{}, HistoryDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Shutdown(t.Context()); _ = s.Close() })
	stored := func() any {
		t.Helper()
		e, _, err := state.New(state.Config{Dir: s.stateDir}, state.Run{}).Get(t.Context(), "n")
		if err != nil {
			t.Fatal(err)
		}
		return e.Value
	}
	finished := func(d runs.Detail) bool { return d.Status != runs.StatusRunning }
	for _, body := range []string{`{"path": "workflows/mark.workflow.yaml"}`, `{"trigger": "triggers/hourly.trigger.yaml"}`} {
		d := waitRun(t, s, startRun(t, s, body).ID, finished)
		noted := false
		for _, l := range d.Log {
			noted = noted || strings.Contains(l.Message, `state "n" not saved: run from the editor`)
		}
		if d.Status != "succeeded" || !noted || stored() != nil {
			t.Errorf("%s: %+v, log %+v, stored %v", body, d.Run, d.Log, stored())
		}
	}

	// The choice of the run dialog (S104c1).
	for _, c := range []struct {
		state, n string
		stored   any
		log      []string
	}{
		{"read", "7", nil, []string{`state "n" not saved: run from the editor`}},
		{"save", "8", int64(8), []string{`state "n" saved`}},
		{"empty", "9", int64(8), []string{"the run starts with an empty state", `state "n" not saved: run with an empty state`}},
	} {
		d := waitRun(t, s, startRun(t, s, `{"path": "workflows/mark.workflow.yaml", "state": "`+c.state+`", "params": {"N": "`+c.n+`"}}`).ID, finished)
		var log []string
		for _, l := range d.Log {
			if strings.Contains(l.Message, "state") && l.Level != "debug" {
				log = append(log, l.Message)
			}
		}
		if d.Status != "succeeded" || stored() != c.stored || !slices.Equal(log, c.log) {
			t.Errorf("%s: %+v, log %q, stored %v", c.state, d.Run, log, stored())
		}
	}
	for _, body := range []string{`{"path": "workflows/mark.workflow.yaml", "state": "all"}`, `{"trigger": "triggers/hourly.trigger.yaml", "state": "save"}`} {
		if rec := do(t, s, http.MethodPost, "/api/v1/runs", body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", body, rec.Code, rec.Body)
		}
	}

	tr, err := model.ParseTrigger("triggers/night.trigger.yaml", []byte("kind: Trigger\napiVersion: runnel/v1\ntype: cron\nworkflow: mark\nparams:\n  N: 3\nwith: { schedule: \"0 3 * * *\" }\n"))
	if err != nil {
		t.Fatal(err)
	}
	started, err := s.startTrigger(tr, triggers.StartRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if d := waitRun(t, s, started.ID, finished); d.Status != "succeeded" || stored() != int64(3) {
		t.Errorf("trigger: %+v, stored %v", d.Run, stored())
	}
}
