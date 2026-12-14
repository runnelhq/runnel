package server

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/runnelhq/runnel/internal/runs"
	"github.com/runnelhq/runnel/internal/stepdata"
)

// The data of the steps inside composite actions in a run of the editor (E44b4a): per
// call, per entry of forEach, and of a composite action inside another one.
func TestCallStepData(t *testing.T) {
	dir, s := newProject(t)
	writeFile(t, filepath.Join(dir, "actions", "greet.action.yaml"), `apiVersion: runnel/v1
kind: Action
label: Greet
with:
  name: { type: string, required: true }
outputs:
  text: { value: "{{ results.say.output.echo }}" }
actions:
  - { id: start, type: core.start }
  - id: say
    type: core.script
    with:
      params: { name: "{{ with.name }}" }
      script: 'return { echo: "hello " + params.name };'
links:
  - { from: start, to: say }
`)
	writeFile(t, filepath.Join(dir, "actions", "twice.action.yaml"), `apiVersion: runnel/v1
kind: Action
label: Twice
actions:
  - { id: start, type: core.start }
  - { id: inner, type: project.greet, with: { name: inner } }
links:
  - { from: start, to: inner }
`)
	writeFile(t, filepath.Join(dir, "workflows", "hi.workflow.yaml"), `kind: Workflow
apiVersion: runnel/v1
actions:
  - { id: start, type: core.start }
  - { id: one, type: project.greet, with: { name: Ada } }
  - { id: each, type: project.greet, forEach: "{{ ['Bo', 'Cy'] }}", with: { name: "{{ row }}" } }
  - { id: nested, type: project.twice }
  - { id: plain, type: core.log, with: { message: done } }
links:
  - { from: start, to: one }
  - { from: one, to: each }
  - { from: each, to: nested }
  - { from: nested, to: plain }
`)
	run := startRun(t, s, `{"path": "workflows/hi.workflow.yaml"}`)
	if d := waitRun(t, s, run.ID, func(d runs.Detail) bool { return d.Status != runs.StatusRunning }); d.Status != "succeeded" {
		t.Fatalf("%s: %s", d.Status, d.Error)
	}
	base := "/api/v1/runs/" + run.ID + "/steps"

	// The outer steps tell that they have data of calls.
	var list struct{ Steps []stepdata.Summary }
	rec := do(t, s, "GET", base, "")
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	calls := map[string]bool{}
	for _, st := range list.Steps {
		calls[st.ActionID] = st.Calls
	}
	if !calls["one"] || !calls["each"] || !calls["nested"] || calls["plain"] || calls["start"] {
		t.Errorf("calls %v: %s", calls, rec.Body)
	}

	// The steps inside a call, and the data of one with the texts of the content.
	expect(t, do(t, s, "GET", base+"?call=one", ""), http.StatusOK, `"actionId": "say"`)
	say := func(query string) stepdata.Data {
		t.Helper()
		rec := do(t, s, "GET", base+"/say?"+query, "")
		var d stepdata.Data
		if err := json.Unmarshal(rec.Body.Bytes(), &d); err != nil || rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", query, rec.Code, rec.Body)
		}
		return d
	}
	d := say("call=one")
	params, _ := d.Input["params"].(map[string]any)
	out, _ := d.Output.(map[string]any)
	if d.RunID != run.ID || d.Status != "succeeded" || params["name"] != "Ada" || out["echo"] != "hello Ada" ||
		d.InputSources["params.name"] != "{{ with.name }}" {
		t.Errorf("one: %+v", d)
	}
	// forEach: one call per entry.
	for entry, name := range map[string]string{"1": "Bo", "2": "Cy"} {
		d := say("call=each:1:" + entry)
		if params, _ := d.Input["params"].(map[string]any); params["name"] != name {
			t.Errorf("entry %s: %+v", entry, d.Input)
		}
	}
	// A composite action inside another one.
	if d := say("call=nested/inner"); d.Input["params"].(map[string]any)["name"] != "inner" {
		t.Errorf("nested: %+v", d.Input)
	}

	// Refused: a call that is none, a step without calls, a path that is no path.
	for _, c := range []struct {
		query string
		code  int
		want  string
	}{
		{"?call=nope", http.StatusNotFound, "no data for this step"},
		{"?call=plain", http.StatusNotFound, "no data for this step"},
		{"?call=each", http.StatusNotFound, "no data for this step"}, // forEach: the call is per entry
		{"?call=each:1:3", http.StatusNotFound, "no data for this step"},
		{"?call=one:2", http.StatusNotFound, "no data for this step"},
		{"?call=one:0", http.StatusBadRequest, "not a number from 1"},
		{"?call=one:1:1:1", http.StatusBadRequest, "invalid call"},
		{"?call=/one", http.StatusBadRequest, "invalid call"},
		{"/say?call=one/x", http.StatusNotFound, "no data for this step"},
		{"/say?call=one:x", http.StatusBadRequest, "not a number from 1"},
	} {
		expect(t, do(t, s, "GET", base+c.query, ""), c.code, c.want)
	}
}
