package server

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/runnelhq/runnel/internal/runs"
	"github.com/runnelhq/runnel/internal/stepdata"
)

const linksWorkflow = `kind: Workflow
apiVersion: runnel/v1
name: links
parameters:
  - { name: DRY_RUN, type: bool, default: "true" }
actions:
  - { id: start, type: core.start }
  - { id: fetch, type: core.log, with: { message: fetched } }
  - { id: save, type: core.log, with: { message: saved } }
  - { id: skip, type: core.log, with: { message: dry run } }
links:
  - { from: start, to: fetch }
  - { from: fetch, to: save, when: "{{ result.success && !params.DRY_RUN }}" }
  - { from: fetch, to: skip, when: "{{ params.DRY_RUN }}" }
`

// The results of the links of a run of the editor (E23d1) and the link that started a step.
func TestLinkData(t *testing.T) {
	dir, s := newRunProject(t)
	writeFile(t, filepath.Join(dir, "workflows", "links.workflow.yaml"), linksWorkflow)
	run := startRun(t, s, `{"path": "workflows/links.workflow.yaml"}`)
	if d := waitRun(t, s, run.ID, func(d runs.Detail) bool { return d.Status != runs.StatusRunning }); d.Status != "succeeded" {
		t.Fatalf("%s: %s", d.Status, d.Error)
	}

	rec := do(t, s, "GET", "/api/v1/runs/"+run.ID+"/links", "")
	var body struct {
		RunID string              `json:"runId"`
		Links []stepdata.LinkData `json:"links"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("%d: %s", rec.Code, rec.Body)
	}
	if body.RunID != run.ID || len(body.Links) != 3 {
		t.Fatalf("%s", rec.Body)
	}
	save, skip := body.Links[1], body.Links[2]
	if save.Result != "not followed" || save.Reason != "condition" || save.Value == nil || *save.Value || len(save.Parts) != 2 ||
		save.Parts[1].Code != "params.DRY_RUN" || save.Parts[1].Value != true || save.Source == nil || save.Source.Status != "succeeded" {
		t.Errorf("fetch → save: %s", rec.Body)
	}
	if skip.Result != "followed" || skip.Evaluations != 1 {
		t.Errorf("fetch → skip: %s", rec.Body)
	}
	expect(t, do(t, s, "GET", "/api/v1/runs/"+run.ID+"/steps/skip", ""), http.StatusOK, `"startedBy": 2`)

	// Refused like the data of the steps: unknown run, other origins and hosts.
	expect(t, do(t, s, "GET", "/api/v1/runs/01NOPE/links", ""), http.StatusNotFound, "no data kept for this run")
	expect(t, do(t, s, "GET", "/api/v1/runs/"+run.ID+"/links", "", "Origin", "http://evil.example"), http.StatusForbidden, "other origins")
	expect(t, do(t, s, "GET", "/api/v1/runs/"+run.ID+"/links", "", "Host", "evil.example"), http.StatusForbidden, "localhost")

	// A new run of the editor drops the results of the previous one.
	next := startRun(t, s, `{"path": "workflows/wait.workflow.yaml", "params": {"DELAY": "1ms"}}`)
	waitRun(t, s, next.ID, func(d runs.Detail) bool { return d.Status != runs.StatusRunning })
	expect(t, do(t, s, "GET", "/api/v1/runs/"+run.ID+"/links", ""), http.StatusNotFound, "no data kept for this run")
	expect(t, do(t, s, "GET", "/api/v1/runs/"+next.ID+"/links", ""), http.StatusOK, `"links"`)
}
