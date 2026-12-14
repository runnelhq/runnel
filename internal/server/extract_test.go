package server

import (
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/runnelhq/runnel/internal/runs"
	"github.com/runnelhq/runnel/internal/server/editing"
	"github.com/runnelhq/runnel/internal/server/project"
)

const greetWorkflow = `kind: Workflow
apiVersion: runnel/v1
parameters:
  - { name: NAME, type: string, default: world }
outputs:
  - { name: GREETING, value: "{{ results.shout.output }}" }
actions:
  - { id: start, type: core.start }
  - id: greet
    type: core.script
    with:
      params: { name: "{{ params.NAME }}" }
      script: return "hello " + params.name
  - id: shout
    type: core.script
    with:
      params: { text: "{{ results.greet.output }}" }
      script: return params.text.toUpperCase() + "!"
  - id: done
    type: core.log
    with:
      message: "{{ results.shout.output }}"
links:
  - { from: start, to: greet }
  - { from: greet, to: shout }
  - { from: shout, to: done }
`

const greetPath = "workflows/greet.workflow.yaml"

func extractBody(t *testing.T, content string, more map[string]any) string {
	t.Helper()
	body := map[string]any{"path": greetPath, "content": content, "file": "actions/greeting.action.yaml",
		"ids": []string{"greet", "shout"}, "label": "Greeting"}
	maps.Copy(body, more)
	return mustJSON(t, body)
}

func greetingRun(t *testing.T, s *Server) any {
	t.Helper()
	run := startRun(t, s, `{"path": "`+greetPath+`", "params": {"NAME": "ann"}}`)
	d := waitRun(t, s, run.ID, func(d runs.Detail) bool { return d.Status != runs.StatusRunning })
	if d.Status != "succeeded" {
		t.Fatalf("run %+v, log %+v", d.Run, d.Log)
	}
	return d.Outputs["GREETING"]
}

// TestExtract: the preview changes nothing; saving writes both files, and the workflow
// gives the same outputs as before (E45).
func TestExtract(t *testing.T) {
	dir, s := newProject(t)
	writeFile(t, filepath.Join(dir, filepath.FromSlash(greetPath)), greetWorkflow)
	before := greetingRun(t, s)
	if before != "HELLO ANN!" {
		t.Fatalf("output before = %v", before)
	}

	rec := do(t, s, "POST", "/api/v1/extract", extractBody(t, greetWorkflow, nil))
	var res editing.ExtractResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("preview: status %d: %s", rec.Code, rec.Body)
	}
	if res.Saved || res.Errors != 0 || !strings.Contains(res.Workflow, "type: project.greeting") ||
		!strings.Contains(res.Action, "kind: Action") || res.File != "actions/greeting.action.yaml" {
		t.Errorf("preview: %+v", res)
	}
	if len(res.Fields) != 1 || res.Fields[0].Type != "string" || len(res.Outputs) != 1 || res.Outputs[0].Type != "any" {
		t.Errorf("fields %+v, outputs %+v", res.Fields, res.Outputs)
	}
	if _, err := os.Stat(filepath.Join(dir, "actions", "greeting.action.yaml")); !os.IsNotExist(err) {
		t.Fatalf("the preview wrote the file: %v", err)
	}

	etag := project.ETag([]byte(greetWorkflow))
	rec = do(t, s, "POST", "/api/v1/extract", extractBody(t, greetWorkflow, map[string]any{"save": true, "etag": etag}))
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || rec.Code != http.StatusOK || !res.Saved {
		t.Fatalf("save: status %d: %s", rec.Code, rec.Body)
	}
	saved, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(greetPath)))
	if err != nil || string(saved) != res.Workflow || res.ETag != project.ETag(saved) {
		t.Fatalf("saved workflow (%v):\n%s", err, saved)
	}
	if action, err := os.ReadFile(filepath.Join(dir, "actions", "greeting.action.yaml")); err != nil || string(action) != res.Action {
		t.Fatalf("saved action (%v):\n%s", err, action)
	}
	if after := greetingRun(t, s); after != before {
		t.Errorf("output after = %v, before %v", after, before)
	}
}

// TestExtractRejected: bad requests, conflicts, refusals and oversized bodies.
func TestExtractRejected(t *testing.T) {
	dir, s := newProject(t)
	writeFile(t, filepath.Join(dir, filepath.FromSlash(greetPath)), greetWorkflow)
	etag := project.ETag([]byte(greetWorkflow))
	post := func(content string, more map[string]any) *httptest.ResponseRecorder {
		return do(t, s, "POST", "/api/v1/extract", extractBody(t, content, more))
	}

	expect(t, post(greetWorkflow, map[string]any{"ids": []string{"nope"}}), http.StatusBadRequest, `cannot move action \"nope\"`)
	expect(t, post(greetWorkflow, map[string]any{"file": "actions/greeting.workflow.yaml"}), http.StatusBadRequest, "must be a composite action")
	expect(t, post(greetWorkflow, map[string]any{"path": "data/in.csv"}), http.StatusBadRequest, "only actions of workflows")
	expect(t, post(greetWorkflow, map[string]any{"name": "other"}), http.StatusBadRequest, "does not match the file")
	expect(t, post(greetWorkflow, map[string]any{"file": "../greeting.action.yaml"}), http.StatusBadRequest, "")
	expect(t, post(greetWorkflow, map[string]any{"unknown": 1}), http.StatusBadRequest, "invalid request")
	expect(t, post(greetWorkflow, map[string]any{"save": true}), http.StatusPreconditionRequired, "ETag")
	expect(t, post(greetWorkflow, map[string]any{"ids": []string{"start", "greet"}}), http.StatusUnprocessableEntity, `"text": "start is the start of the workflow"`)
	expect(t, post("kind: Workflow\nactions: [", nil), http.StatusUnprocessableEntity, "has errors")

	// A list from outside: the type comes from the catalog (core.script gives any here).
	listFlow := strings.Replace(greetWorkflow, "      params: { text: \"{{ results.greet.output }}\" }",
		"      params: { text: \"{{ results.list.output }}\" }", 1)
	listFlow = strings.Replace(listFlow, "  - id: done\n", "  - { id: list, type: file.list, with: { folder: data } }\n  - id: done\n", 1)
	expect(t, post(listFlow, map[string]any{"ids": []string{"shout"}}), http.StatusUnprocessableEntity, "a list, from outside")

	// The workflow changed since the editor read it.
	expect(t, post(greetWorkflow, map[string]any{"save": true, "etag": `"old"`}), http.StatusConflict, "changed in the meantime")
	// The new file exists (also by the name in another folder).
	writeFile(t, filepath.Join(dir, "other", "greeting.action.yaml"), "kind: Action\napiVersion: runnel/v1\nlabel: G\nactions:\n  - { id: start, type: core.start }\n")
	expect(t, post(greetWorkflow, map[string]any{"save": true, "etag": etag}), http.StatusConflict, "already exists")
	if data, _ := os.ReadFile(filepath.Join(dir, filepath.FromSlash(greetPath))); string(data) != greetWorkflow {
		t.Errorf("a refused save changed the workflow")
	}

	big := strings.Repeat("#", int(project.MaxFileSize)+128*1024)
	expect(t, post(big, nil), http.StatusRequestEntityTooLarge, "too large")
}
