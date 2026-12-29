package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/runnelhq/runnel/internal/server/files"
	"github.com/runnelhq/runnel/internal/transforms"
)

// TestFolders creates and deletes folders (E11); only empty ones can be deleted.
func TestFolders(t *testing.T) {
	dir, s := newProject(t)
	expect(t, do(t, s, "POST", "/api/v1/folders", `{"path": "data/archive"}`), http.StatusCreated, `"data/archive"`)
	if info, err := os.Stat(filepath.Join(dir, "data", "archive")); err != nil || !info.IsDir() {
		t.Fatalf("folder not created: %v", err)
	}
	expect(t, do(t, s, "POST", "/api/v1/folders", `{"path": "data/archive"}`), http.StatusConflict, "already exists")
	expect(t, do(t, s, "POST", "/api/v1/folders", `{"path": ".hidden"}`), http.StatusBadRequest, "hidden")
	expect(t, do(t, s, "POST", "/api/v1/folders", `{"path": "../out"}`), http.StatusBadRequest, "invalid path")

	expect(t, do(t, s, "DELETE", "/api/v1/folders/data", ""), http.StatusConflict, "only empty folders")
	writeFile(t, filepath.Join(dir, "data", "archive", ".keep"), "")
	expect(t, do(t, s, "DELETE", "/api/v1/folders/data/archive", ""), http.StatusConflict, "hidden files")
	_ = os.Remove(filepath.Join(dir, "data", "archive", ".keep"))
	expect(t, do(t, s, "DELETE", "/api/v1/folders/data/archive", ""), http.StatusNoContent, "")
	expect(t, do(t, s, "DELETE", "/api/v1/folders/data/archive", ""), http.StatusNotFound, "folder not found")
	expect(t, do(t, s, "DELETE", "/api/v1/folders/data/in.csv", ""), http.StatusBadRequest, "is a file")
}

// TestRename renames and moves files and folders within the project.
func TestRename(t *testing.T) {
	dir, s := newProject(t)
	expect(t, do(t, s, "POST", "/api/v1/rename", `{"from": "workflows/import.workflow.yaml", "to": "workflows/load.workflow.yaml"}`), http.StatusOK, `"workflows/load.workflow.yaml"`)
	if _, err := os.Stat(filepath.Join(dir, "workflows", "load.workflow.yaml")); err != nil {
		t.Fatal(err)
	}
	expect(t, do(t, s, "POST", "/api/v1/rename", `{"from": "data", "to": "input/data"}`), http.StatusOK, "")
	if _, err := os.Stat(filepath.Join(dir, "input", "data", "in.csv")); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		body   string
		status int
		want   string
	}{
		{`{"from": "workflows/load.workflow.yaml", "to": "workflows/Archive.workflow.yaml"}`, http.StatusConflict, "already exists"},
		{`{"from": "input", "to": "input/inner"}`, http.StatusBadRequest, "into itself"},
		{`{"from": "input", "to": "input"}`, http.StatusBadRequest, "the old one"},
		{`{"from": "none.yaml", "to": "x.yaml"}`, http.StatusNotFound, "file not found"},
		{`{"from": "input", "to": "../x"}`, http.StatusBadRequest, "invalid path"},
		{`{"from": "project.yaml", "to": "old/project.yaml"}`, http.StatusConflict, "the project needs it"},
		{`{"from": "input"}`, http.StatusBadRequest, "missing file path"},
	} {
		expect(t, do(t, s, "POST", "/api/v1/rename", tt.body), tt.status, tt.want)
	}
}

// TestReferences lists the places that name a workflow (ADR 0032): triggers (also the
// workflow an after trigger waits for, ADR 0035), calls and
// settings.onError of project.yaml, workflows and pipelines.
func TestReferences(t *testing.T) {
	t.Run("mail trigger", func(t *testing.T) {
		dir, s := newProject(t)
		writeFile(t, filepath.Join(dir, "connections", "box.connection.yaml"), "kind: Connection\napiVersion: runnel/v1\ntype: imap\nwith: { host: h, user: u, password: \"${env:P}\" }\n")
		writeFile(t, filepath.Join(dir, "triggers", "in.trigger.yaml"),
			"kind: Trigger\napiVersion: runnel/v1\ntype: mail\nworkflow: import\nwith:\n  connection: box\n  moveTo: Done\n")
		rec := do(t, s, "GET", "/api/v1/references/connections/box.connection.yaml", "")
		expect(t, rec, http.StatusOK, `"what": "trigger (mail)"`)
		expect(t, rec, http.StatusOK, `"line": 6`)
	})
	dir, s := newProject(t)
	writeFile(t, filepath.Join(dir, "triggers", "nightly.trigger.yaml"),
		"kind: Trigger\napiVersion: runnel/v1\ntype: cron\nworkflow: import\nwith: { schedule: \"0 2 * * *\" }\n")
	// An after trigger names the workflow it waits for under with (ADR 0035).
	writeFile(t, filepath.Join(dir, "triggers", "after.trigger.yaml"),
		"kind: Trigger\napiVersion: runnel/v1\ntype: after\nworkflow: report\nwith:\n  workflow: import\n")
	writeFile(t, filepath.Join(dir, "workflows", "main.workflow.yaml"), `kind: Workflow
apiVersion: runnel/v1
actions:
  - { id: start, type: core.start }
  - { id: sub, type: core.run-workflow, with: { workflow: import } }
  - { id: pipe, type: core.run-pipeline, with: { pipeline: import } }
links:
  - { from: start, to: sub }
settings:
  onError: import
`)
	writeFile(t, filepath.Join(dir, "pipelines", "p.pipeline.yaml"), "kind: Pipeline\napiVersion: runnel/v1\nsettings:\n  onError: import\n")
	writeFile(t, filepath.Join(dir, "project.yaml"), "kind: Project\napiVersion: runnel/v1\nname: demo\nsettings:\n  onError: import\n")
	rec := do(t, s, "GET", "/api/v1/references/workflows/import.workflow.yaml", "")
	var res struct{ References []files.Reference }
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("%d %s %v", rec.Code, rec.Body, err)
	}
	const target = "workflows/import.workflow.yaml"
	want := []files.Reference{
		{File: "triggers/after.trigger.yaml", What: "trigger (after)", Field: "workflow", Target: target, Value: "import", Line: 6},
		{File: "triggers/nightly.trigger.yaml", What: "trigger", Field: "workflow", Target: target, Value: "import", Line: 4},
		{File: "project.yaml", What: "error workflow", Field: "onError", Target: target, Value: "import", Line: 5},
		{File: "pipelines/p.pipeline.yaml", What: "error workflow", Field: "onError", Target: target, Value: "import", Line: 4},
		{File: "workflows/main.workflow.yaml", What: "error workflow", Field: "onError", Target: target, Value: "import", Line: 10},
		{File: "workflows/main.workflow.yaml", What: "action sub (core.run-workflow)", Field: "workflow", Target: target, Value: "import", Line: 5},
	}
	if !slices.Equal(res.References, want) {
		t.Errorf("references\n%+v\nwant\n%+v", res.References, want)
	}
	rec = do(t, s, "GET", "/api/v1/references/workflows/Archive.workflow.yaml", "")
	expect(t, rec, http.StatusOK, `"references": []`)

	// Renaming changes the chosen references to the new name.
	var refs []string
	for _, r := range want {
		refs = append(refs, fmt.Sprintf(`{"file": %q, "line": %d}`, r.File, r.Line))
	}
	rec = do(t, s, "POST", "/api/v1/rename", `{"from": "workflows/import.workflow.yaml", "to": "flows/load.workflow.yaml", "references": [`+strings.Join(refs, ", ")+`]}`)
	expect(t, rec, http.StatusOK, `"path": "flows/load.workflow.yaml"`)
	for file, text := range map[string]string{
		"triggers/nightly.trigger.yaml": "\nworkflow: load\n",
		"triggers/after.trigger.yaml":   "\nworkflow: report\nwith:\n  workflow: load\n",
		"project.yaml":                  "  onError: load\n",
		"pipelines/p.pipeline.yaml":     "  onError: load\n",
		"workflows/main.workflow.yaml":  "with: { workflow: load } }\n  - { id: pipe, type: core.run-pipeline, with: { pipeline: import } }\n",
	} {
		if got := readFile(t, filepath.Join(dir, filepath.FromSlash(file))); !strings.Contains(got, text) {
			t.Errorf("%s:\n%s\nwant containing %q", file, got, text)
		}
	}
	if got := readFile(t, filepath.Join(dir, "workflows", "main.workflow.yaml")); !strings.Contains(got, "  onError: load\n") {
		t.Errorf("onError of the workflow:\n%s", got)
	}
}

// TestRenameReferences renames and moves files and folders (E12, ADR 0032): renaming
// changes the chosen references to the new name, only the name in that line; moving to
// another folder keeps the name and changes nothing.
func TestRenameReferences(t *testing.T) {
	dir, s := newProject(t)
	trigger := "kind: Trigger\napiVersion: runnel/v1\ntype: cron\n# runs the import\npipeline: count\nwith: { schedule: \"0 2 * * *\" }\n"
	writeFile(t, filepath.Join(dir, "triggers", "nightly", "count.trigger.yaml"), trigger)
	main := `kind: Workflow
apiVersion: runnel/v1
actions:
  - { id: start, type: core.start }
  - { id: count, type: core.run-pipeline, with: { pipeline: count } }
  - id: again
    type: core.run-pipeline
    with:
      pipeline: count # same pipeline
  - { id: dyn, type: core.run-pipeline, with: { pipeline: "count-${NAME}" } }
links:
  - { from: start, to: count }
  - { from: count, to: again }
  - { from: again, to: dyn }
`
	writeFile(t, filepath.Join(dir, "workflows", "main.workflow.yaml"), main)
	writeFile(t, filepath.Join(dir, "pipelines", "count.pipeline.yaml"), "kind: Pipeline\napiVersion: runnel/v1\n")

	var refs struct{ References []files.Reference }
	rec := do(t, s, "GET", "/api/v1/references/pipelines", "")
	if err := json.Unmarshal(rec.Body.Bytes(), &refs); err != nil || len(refs.References) != 3 {
		t.Fatalf("references of the folder: %s %v", rec.Body, err)
	}
	if r := refs.References[0]; r.File != "triggers/nightly/count.trigger.yaml" || r.Field != "pipeline" || r.Value != "count" || r.Target != "pipelines/count.pipeline.yaml" || r.Line != 5 {
		t.Errorf("trigger reference %+v", r)
	}

	// Moving to another folder keeps the name: nothing changes.
	chosen := `[{"file": "triggers/nightly/count.trigger.yaml", "line": 5}, {"file": "workflows/main.workflow.yaml", "line": 5}, {"file": "workflows/main.workflow.yaml", "line": 3}]`
	rec = do(t, s, "POST", "/api/v1/rename", `{"from": "pipelines/count.pipeline.yaml", "to": "shared/count.pipeline.yaml", "references": `+chosen+`}`)
	var res files.RenameResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("%d %s %v", rec.Code, rec.Body, err)
	}
	if len(res.Updated) != 0 || len(res.NotUpdated) != 1 || res.NotUpdated[0].Line != 3 || !strings.Contains(res.NotUpdated[0].Reason, "not found") {
		t.Errorf("response %+v", res)
	}
	if readFile(t, filepath.Join(dir, "triggers", "nightly", "count.trigger.yaml")) != trigger || readFile(t, filepath.Join(dir, "workflows", "main.workflow.yaml")) != main {
		t.Error("moving changed a reference")
	}

	// Renaming: the trigger and the first call change, the second call (line 9) is not chosen.
	rec = do(t, s, "POST", "/api/v1/rename", `{"from": "shared/count.pipeline.yaml", "to": "shared/total.pipeline.yaml", "references": `+chosen+`}`)
	res = files.RenameResponse{}
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("%d %s %v", rec.Code, rec.Body, err)
	}
	if len(res.Updated) != 2 || len(res.NotUpdated) != 1 || res.NotUpdated[0].Line != 3 {
		t.Errorf("response %+v", res)
	}
	if got := readFile(t, filepath.Join(dir, "triggers", "nightly", "count.trigger.yaml")); got != strings.Replace(trigger, "pipeline: count", "pipeline: total", 1) {
		t.Errorf("trigger:\n%s", got)
	}
	want := strings.Replace(main, "{ pipeline: count }", "{ pipeline: total }", 1)
	if got := readFile(t, filepath.Join(dir, "workflows", "main.workflow.yaml")); got != want {
		t.Errorf("workflow:\n%s", got)
	}

	// Moving the folder of the referring file, then renaming: the file is changed at its new place.
	rec = do(t, s, "POST", "/api/v1/rename", `{"from": "workflows", "to": "flows/all", "references": []}`)
	expect(t, rec, http.StatusOK, `"updated": []`)
	rec = do(t, s, "POST", "/api/v1/rename", `{"from": "shared/total.pipeline.yaml", "to": "shared/sum.pipeline.yaml", "references": [{"file": "flows/all/main.workflow.yaml", "line": 5}]}`)
	expect(t, rec, http.StatusOK, `"flows/all/main.workflow.yaml"`)
	if got := readFile(t, filepath.Join(dir, "flows", "all", "main.workflow.yaml")); !strings.Contains(got, "{ pipeline: sum }") ||
		!strings.Contains(got, "pipeline: count # same pipeline") {
		t.Errorf("workflow after moving the folder:\n%s", got)
	}

	// A file in another encoding is not changed, and the reason is given.
	utf16 := []byte{0xff, 0xfe}
	for _, r := range "kind: Trigger\napiVersion: runnel/v1\ntype: cron\npipeline: sum\nwith: { schedule: \"0 2 * * *\" }\n" {
		utf16 = append(utf16, byte(r), 0)
	}
	if err := os.WriteFile(filepath.Join(dir, "triggers", "other.trigger.yaml"), utf16, 0o644); err != nil {
		t.Fatal(err)
	}
	rec = do(t, s, "POST", "/api/v1/rename", `{"from": "shared/sum.pipeline.yaml", "to": "shared/count.pipeline.yaml", "references": [{"file": "triggers/other.trigger.yaml", "line": 4}]}`)
	expect(t, rec, http.StatusOK, "only UTF-8 files can be changed")
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// TestRenameConnection renames a connection file (S20b): connection: in workflows and
// pipelines change to the new name, which comes from the file name (ADR 0032); an id
// with the same word in the same line stays. Moving the file to another folder keeps the
// name and needs no change.
func TestRenameConnection(t *testing.T) {
	dir, s := newProject(t)
	s.transforms = transforms.Builtin()
	s.fileAPI.Transforms = s.transforms
	conn := "kind: Connection\napiVersion: runnel/v1\ntype: sqlite\nwith: { path: out/app.db }\n"
	writeFile(t, filepath.Join(dir, "connections", "app.connection.yaml"), conn)
	wf := `kind: Workflow
apiVersion: runnel/v1
actions:
  - { id: start, type: core.start }
  - { id: app, type: db.execute, with: { connection: app, sql: "DELETE FROM t" } }
links:
  - { from: start, to: app }
`
	writeFile(t, filepath.Join(dir, "workflows", "db.workflow.yaml"), wf)
	pl := "kind: Pipeline\napiVersion: runnel/v1\ntransforms:\n  - id: in\n    type: db.table-input\n    with:\n      connection: \"app\"\n      sql: SELECT * FROM t\n"
	writeFile(t, filepath.Join(dir, "pipelines", "read.pipeline.yaml"), pl)

	var refs struct{ References []files.Reference }
	rec := do(t, s, "GET", "/api/v1/references/connections/app.connection.yaml", "")
	if err := json.Unmarshal(rec.Body.Bytes(), &refs); err != nil || len(refs.References) != 2 {
		t.Fatalf("references: %s %v", rec.Body, err)
	}
	want := []files.Reference{
		{File: "pipelines/read.pipeline.yaml", What: "transform in (db.table-input)", Field: "connection", Target: "connections/app.connection.yaml", Value: "app", Line: 7},
		{File: "workflows/db.workflow.yaml", What: "action app (db.execute)", Field: "connection", Target: "connections/app.connection.yaml", Value: "app", Line: 5},
	}
	for i, r := range refs.References {
		if r != want[i] {
			t.Errorf("reference %d = %+v, want %+v", i, r, want[i])
		}
	}

	body := `{"from": "connections/app.connection.yaml", "to": "connections/shop.connection.yaml", "references": [
		{"file": "workflows/db.workflow.yaml", "line": 5}, {"file": "pipelines/read.pipeline.yaml", "line": 7}]}`
	rec = do(t, s, "POST", "/api/v1/rename", body)
	var res files.RenameResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || rec.Code != http.StatusOK || len(res.Updated) != 2 || len(res.NotUpdated) != 0 {
		t.Fatalf("%d %s %v", rec.Code, rec.Body, err)
	}
	for file, want := range map[string]string{
		"connections/shop.connection.yaml": conn,
		"workflows/db.workflow.yaml":       strings.Replace(wf, "connection: app", "connection: shop", 1),
		"pipelines/read.pipeline.yaml":     strings.Replace(pl, `connection: "app"`, `connection: "shop"`, 1),
	} {
		if got := readFile(t, filepath.Join(dir, filepath.FromSlash(file))); got != want {
			t.Errorf("%s:\n%s", file, got)
		}
	}

	// Moving the connection to another folder keeps its name: no reference changes.
	rec = do(t, s, "GET", "/api/v1/references/connections/shop.connection.yaml", "")
	if err := json.Unmarshal(rec.Body.Bytes(), &refs); err != nil || len(refs.References) != 2 {
		t.Fatalf("references: %s %v", rec.Body, err)
	}
	rec = do(t, s, "POST", "/api/v1/rename", `{"from": "connections/shop.connection.yaml", "to": "crm/shop.connection.yaml", "references": [
		{"file": "workflows/db.workflow.yaml", "line": 5}]}`)
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || rec.Code != http.StatusOK || len(res.Updated) != 0 {
		t.Fatalf("move: %d %s %v", rec.Code, rec.Body, err)
	}
	if got := readFile(t, filepath.Join(dir, "workflows", "db.workflow.yaml")); !strings.Contains(got, "connection: shop") {
		t.Errorf("after the move:\n%s", got)
	}
}

// Steps that call a composite action (ADR 0034) refer to it by type project.<name>:
// /references lists them in workflows and other composite actions (E44b2b2, "Used by"),
// and renaming the file changes the type.
func TestRenameCompositeAction(t *testing.T) {
	dir, s := newProject(t)
	greet := "apiVersion: runnel/v1\nkind: Action\nlabel: Greet\nactions:\n  - { id: start, type: core.start }\n"
	writeFile(t, filepath.Join(dir, "actions", "greet.action.yaml"), greet)
	twice := "apiVersion: runnel/v1\nkind: Action\nlabel: Twice\nactions:\n  - { id: start, type: core.start }\n  - id: one\n    type: project.greet\n"
	writeFile(t, filepath.Join(dir, "actions", "twice.action.yaml"), twice)
	wf := "kind: Workflow\napiVersion: runnel/v1\nactions:\n  - { id: start, type: core.start }\n  - { id: hi, type: \"project.greet\" }\n  - { id: other, type: project.greeting }\n"
	writeFile(t, filepath.Join(dir, "workflows", "hi.workflow.yaml"), wf)

	var refs struct{ References []files.Reference }
	rec := do(t, s, "GET", "/api/v1/references/actions/greet.action.yaml", "")
	if err := json.Unmarshal(rec.Body.Bytes(), &refs); err != nil || len(refs.References) != 2 {
		t.Fatalf("references: %s %v", rec.Body, err)
	}
	want := []files.Reference{
		{File: "actions/twice.action.yaml", What: "action one", Field: "type", Target: "actions/greet.action.yaml", Value: "project.greet", Line: 7},
		{File: "workflows/hi.workflow.yaml", What: "action hi", Field: "type", Target: "actions/greet.action.yaml", Value: "project.greet", Line: 5},
	}
	for i, r := range refs.References {
		if r != want[i] {
			t.Errorf("reference %d = %+v, want %+v", i, r, want[i])
		}
	}

	body := `{"from": "actions/greet.action.yaml", "to": "actions/welcome.action.yaml", "references": [
		{"file": "workflows/hi.workflow.yaml", "line": 5}, {"file": "actions/twice.action.yaml", "line": 7}]}`
	rec = do(t, s, "POST", "/api/v1/rename", body)
	var res files.RenameResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || rec.Code != http.StatusOK || len(res.Updated) != 2 || len(res.NotUpdated) != 0 {
		t.Fatalf("%d %s %v", rec.Code, rec.Body, err)
	}
	for file, want := range map[string]string{
		"workflows/hi.workflow.yaml": strings.Replace(wf, `type: "project.greet"`, `type: "project.welcome"`, 1),
		"actions/twice.action.yaml":  strings.Replace(twice, "type: project.greet", "type: project.welcome", 1),
	} {
		if got := readFile(t, filepath.Join(dir, filepath.FromSlash(file))); got != want {
			t.Errorf("%s:\n%s", file, got)
		}
	}
}

// References also come from pipelines that call others (mappings, executors) and from
// tests; renaming changes them.
func TestRenamePipelineAndTestReferences(t *testing.T) {
	dir, s := newProject(t)
	pipeline := `kind: Pipeline
apiVersion: runnel/v1
transforms:
  - { id: gen, type: core.generate-rows, with: { count: 1 } }
  - { id: map, type: core.run-pipeline, with: { pipeline: import } }
  - { id: exec, type: core.pipeline-executor, with: { pipeline: import } }
  - { id: flow, type: core.workflow-executor, with: { workflow: import } }
  - { id: other, type: core.filter, with: { pipeline: import } }
`
	writeFile(t, filepath.Join(dir, "pipelines", "p.pipeline.yaml"), pipeline)
	writeFile(t, filepath.Join(dir, "pipelines", "import.pipeline.yaml"), "kind: Pipeline\napiVersion: runnel/v1\n")
	writeFile(t, filepath.Join(dir, "tests", "flow.test.yaml"), "kind: Test\napiVersion: runnel/v1\nworkflow: import\nexpect: { status: success }\n")
	writeFile(t, filepath.Join(dir, "tests", "pipe.test.yaml"), "kind: Test\napiVersion: runnel/v1\npipeline: import\n")
	for _, tt := range []struct {
		file, to string
		want     []files.Reference
	}{
		{"pipelines/import.pipeline.yaml", "pipelines/load.pipeline.yaml", []files.Reference{
			{File: "pipelines/p.pipeline.yaml", What: "transform map (core.run-pipeline)", Field: "pipeline", Value: "import", Line: 5},
			{File: "pipelines/p.pipeline.yaml", What: "transform exec (core.pipeline-executor)", Field: "pipeline", Value: "import", Line: 6},
			{File: "tests/pipe.test.yaml", What: "test", Field: "pipeline", Value: "import", Line: 3},
		}},
		{"workflows/import.workflow.yaml", "workflows/load.workflow.yaml", []files.Reference{
			{File: "pipelines/p.pipeline.yaml", What: "transform flow (core.workflow-executor)", Field: "workflow", Value: "import", Line: 7},
			{File: "tests/flow.test.yaml", What: "test", Field: "workflow", Value: "import", Line: 3},
		}},
	} {
		var res struct{ References []files.Reference }
		rec := do(t, s, "GET", "/api/v1/references/"+tt.file, "")
		if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
			t.Fatal(err)
		}
		var keys []string
		for i, r := range tt.want {
			tt.want[i].Target = tt.file
			keys = append(keys, fmt.Sprintf(`{"file": %q, "line": %d}`, r.File, r.Line))
		}
		if !slices.Equal(res.References, tt.want) {
			t.Errorf("references\n%+v\nwant\n%+v", res.References, tt.want)
		}
		rec = do(t, s, "POST", "/api/v1/rename", fmt.Sprintf(`{"from": %q, "to": %q, "references": [%s]}`, tt.file, tt.to, strings.Join(keys, ", ")))
		expect(t, rec, http.StatusOK, `"notUpdated": []`)
	}
	want := strings.Replace(strings.ReplaceAll(pipeline, ": import }", ": load }"), "filter, with: { pipeline: load }", "filter, with: { pipeline: import }", 1)
	if got := readFile(t, filepath.Join(dir, "pipelines", "p.pipeline.yaml")); got != want {
		t.Errorf("pipeline:\n%s", got)
	}
	if got := readFile(t, filepath.Join(dir, "tests", "flow.test.yaml")); !strings.Contains(got, "\nworkflow: load\n") {
		t.Errorf("test:\n%s", got)
	}
}

// Requests beyond the limit are answered with 413, not as invalid JSON.
func TestRequestTooLarge(t *testing.T) {
	_, s := newProject(t)
	large := `{"path": "` + strings.Repeat("x", 40<<20) + `"}`
	for _, tt := range []struct{ method, path string }{
		{"POST", "/api/v1/runs"}, {"POST", "/api/v1/validate"}, {"POST", "/api/v1/workflows/edit"}, {"POST", "/api/v1/preview"},
	} {
		expect(t, do(t, s, tt.method, tt.path, large), http.StatusRequestEntityTooLarge, "request body too large")
	}
}
