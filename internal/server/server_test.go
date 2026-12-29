package server

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/actions"
	"github.com/runnelhq/runnel/internal/connection"
	"github.com/runnelhq/runnel/internal/server/editing"
	"github.com/runnelhq/runnel/internal/server/files"
	"github.com/runnelhq/runnel/internal/server/project"
)

var update = flag.Bool("update", false, "update golden files")

const workflowYAML = `kind: Workflow
apiVersion: runnel/v1
actions:
  - { id: start, type: core.start }
  - { id: greet, type: core.log, with: { message: "Hello ${TARGET}" } }
links:
  - { from: start, to: greet }
`

// newProject creates a small project and a server for it.
func newProject(t testing.TB) (string, *Server) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "demo")
	files := map[string]string{
		"project.yaml":                      "kind: Project\napiVersion: runnel/v1\nname: demo\n",
		"environments/dev.environment.yaml": "kind: Environment\napiVersion: runnel/v1\nvariables:\n  TARGET: dev\n",
		"workflows/import.workflow.yaml":    workflowYAML,
		"workflows/Archive.workflow.yaml":   workflowYAML,
		"data/in.csv":                       "id;name\n1;a\n",
		".git/config":                       "hidden",
		".env":                              "hidden",
	}
	for name, content := range files {
		writeFile(t, filepath.Join(dir, name), content)
	}
	// An empty UI: tests must not depend on whether the editor was built.
	s, err := New(Options{Dir: dir, Registry: actions.Builtin(), UI: fstest.MapFS{}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = s.Shutdown(context.Background())
		_ = s.Close()
	})
	return dir, s
}

func writeFile(t testing.TB, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// do sends a request as a local client would.
func do(t testing.TB, s *Server, method, target, body string, header ...string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req.Host = "127.0.0.1:7300"
	for i := 0; i+1 < len(header); i += 2 {
		if header[i] == "Host" {
			req.Host = header[i+1]
		} else {
			req.Header.Set(header[i], header[i+1])
		}
	}
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	return rec
}

func expect(t *testing.T, rec *httptest.ResponseRecorder, status int, bodyContains string) {
	t.Helper()
	if rec.Code != status || !strings.Contains(rec.Body.String(), bodyContains) {
		t.Errorf("status %d, body %q; want %d containing %q", rec.Code, rec.Body.String(), status, bodyContains)
	}
}

func golden(t *testing.T, name string, got []byte) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *update {
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("missing golden file (run with -update): %v", err)
	}
	if !bytes.Equal(got, bytes.ReplaceAll(want, []byte("\r\n"), []byte("\n"))) {
		t.Errorf("response differs from %s (run with -update if intended)\n--- got:\n%s", path, got)
	}
}

func TestGuard(t *testing.T) {
	_, s := newProject(t)
	expect(t, do(t, s, "GET", "/api/v1/catalog", "", "Host", "evil.example:7300"), http.StatusForbidden, "localhost or 127.0.0.1")
	expect(t, do(t, s, "GET", "/api/v1/catalog", "", "Origin", "http://evil.example"), http.StatusForbidden, "other origins")
	expect(t, do(t, s, "GET", "/api/v1/catalog", "", "Origin", "http://127.0.0.1:7300"), http.StatusOK, "core.log")
	expect(t, do(t, s, "GET", "/api/v1/catalog", "", "Host", "localhost:7300"), http.StatusOK, "core.log")
	expect(t, do(t, s, "GET", "/api/v1/catalog", "", "Host", "[::1]:7300"), http.StatusOK, "core.log")
}

func TestUnknownEndpoint(t *testing.T) {
	_, s := newProject(t)
	expect(t, do(t, s, "GET", "/api/v1/nothing", ""), http.StatusNotFound, "unknown endpoint GET /api/v1/nothing")
	expect(t, do(t, s, "GET", "/", ""), http.StatusOK, "does not include the editor")
}

func TestProject(t *testing.T) {
	dir, s := newProject(t)
	rec := do(t, s, "GET", "/api/v1/projects/current", "")
	var info files.ProjectInfo
	if err := json.Unmarshal(rec.Body.Bytes(), &info); err != nil || info.Name != "demo" || info.Dir != dir ||
		strings.Join(info.Environments, ",") != "dev" || info.History != (files.HistoryInfo{KeepDays: 30, MaxRuns: 10000}) ||
		info.DefaultJoin != "" || strings.Contains(rec.Body.String(), "defaultJoin") {
		t.Errorf("project %+v, err %v", info, err)
	}
	// The error workflow (S72b) and the default join of the project (E26).
	writeFile(t, filepath.Join(dir, "project.yaml"), "kind: Project\napiVersion: runnel/v1\nname: demo\nsettings:\n  onError: report\n  defaultJoin: allSucceeded\n")
	info = files.ProjectInfo{}
	if err := json.Unmarshal(do(t, s, "GET", "/api/v1/projects/current", "").Body.Bytes(), &info); err != nil || info.OnError != "report" ||
		info.DefaultJoin != "allSucceeded" {
		t.Errorf("project %+v, err %v", info, err)
	}
}

func TestTree(t *testing.T) {
	dir, s := newProject(t)
	if runtime.GOOS != "windows" { // symbolic links need extra rights on Windows
		if err := os.Symlink(filepath.Join(dir, "data"), filepath.Join(dir, "link")); err != nil {
			t.Fatal(err)
		}
	}
	rec := do(t, s, "GET", "/api/v1/projects/current/tree", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	golden(t, "tree.golden.json", rec.Body.Bytes())
}

// A folder without permission hides neither the others in the explorer nor their uses in
// the lists.
func TestTreeUnreadableFolder(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs a folder this user cannot read")
	}
	dir, s := newProject(t)
	locked := filepath.Join(dir, "locked")
	writeFile(t, filepath.Join(locked, "a.workflow.yaml"), workflowYAML)
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o700) }) //nolint:gosec // so that the folder can be removed
	rec := do(t, s, "GET", "/api/v1/projects/current/tree", "")
	expect(t, rec, http.StatusOK, `"unreadable": true`)
	expect(t, rec, http.StatusOK, "import.workflow.yaml")
	expect(t, do(t, s, "GET", "/api/v1/secrets", ""), http.StatusOK, `"truncated": true`)
}

func TestGetFile(t *testing.T) {
	_, s := newProject(t)
	rec := do(t, s, "GET", "/api/v1/files/workflows/import.workflow.yaml", "")
	expect(t, rec, http.StatusOK, "kind: Workflow")
	if rec.Header().Get("ETag") != project.ETag([]byte(workflowYAML)) || !strings.HasPrefix(rec.Header().Get("Content-Type"), "application/yaml") {
		t.Errorf("headers %v", rec.Header())
	}
	expect(t, do(t, s, "GET", "/api/v1/files/workflows/missing.workflow.yaml", ""), http.StatusNotFound, "file not found")
	expect(t, do(t, s, "GET", "/api/v1/files/workflows", ""), http.StatusBadRequest, "is a directory")
	expect(t, do(t, s, "GET", "/api/v1/files/.git/config", ""), http.StatusBadRequest, "hidden")
}

func TestGetFileOutsideProject(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symbolic links need extra rights on Windows")
	}
	dir, s := newProject(t)
	outside := filepath.Join(t.TempDir(), "secret.txt")
	writeFile(t, outside, "secret")
	if err := os.Symlink(outside, filepath.Join(dir, "secret.txt")); err != nil {
		t.Fatal(err)
	}
	if rec := do(t, s, "GET", "/api/v1/files/secret.txt", ""); rec.Code == http.StatusOK || strings.Contains(rec.Body.String(), "secret\"") {
		t.Errorf("file outside the project was served: %d %s", rec.Code, rec.Body)
	}
}

func TestPutFile(t *testing.T) {
	dir, s := newProject(t)
	const path = "/api/v1/files/workflows/import.workflow.yaml"
	oldTag := project.ETag([]byte(workflowYAML))
	changed := strings.Replace(workflowYAML, "Hello", "Hi", 1)

	expect(t, do(t, s, "PUT", path, changed), http.StatusPreconditionRequired, "If-Match")
	expect(t, do(t, s, "PUT", path, changed, "If-Match", `"0000"`), http.StatusPreconditionFailed, "changed in the meantime")
	rec := do(t, s, "PUT", path, changed, "If-Match", oldTag)
	expect(t, rec, http.StatusOK, `"path": "workflows/import.workflow.yaml"`)
	if rec.Header().Get("ETag") != project.ETag([]byte(changed)) {
		t.Errorf("ETag %q", rec.Header().Get("ETag"))
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "workflows", "import.workflow.yaml")); string(data) != changed {
		t.Errorf("file content %q", data)
	}
	// A second save with the old ETag (e.g. from another browser) is rejected.
	expect(t, do(t, s, "PUT", path, workflowYAML, "If-Match", oldTag), http.StatusPreconditionFailed, "changed in the meantime")

	// Creating a file, including missing directories.
	expect(t, do(t, s, "PUT", "/api/v1/files/new/sub/x.workflow.yaml", "x"), http.StatusCreated, `"path": "new/sub/x.workflow.yaml"`)
	expect(t, do(t, s, "PUT", "/api/v1/files/gone.workflow.yaml", "x", "If-Match", oldTag), http.StatusPreconditionFailed, "deleted in the meantime")
	expect(t, do(t, s, "PUT", "/api/v1/files/big.csv", strings.Repeat("x", project.MaxFileSize+1)), http.StatusRequestEntityTooLarge, "10 MiB")
	expect(t, do(t, s, "PUT", "/api/v1/files/a%3Ab.yaml", "x"), http.StatusBadRequest, "must not contain")

	// No temporary files are left behind.
	entries, _ := os.ReadDir(filepath.Join(dir, "workflows"))
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".runnel-") {
			t.Errorf("temporary file left: %s", e.Name())
		}
	}
}

func TestDeleteFile(t *testing.T) {
	dir, s := newProject(t)
	const path = "/api/v1/files/data/in.csv"
	tag := project.ETag([]byte("id;name\n1;a\n"))
	expect(t, do(t, s, "DELETE", path, ""), http.StatusPreconditionRequired, "If-Match")
	expect(t, do(t, s, "DELETE", path, "", "If-Match", `"0000"`), http.StatusPreconditionFailed, "changed in the meantime")
	if rec := do(t, s, "DELETE", path, "", "If-Match", tag); rec.Code != http.StatusNoContent {
		t.Errorf("status %d: %s", rec.Code, rec.Body)
	}
	if _, err := os.Stat(filepath.Join(dir, "data", "in.csv")); !os.IsNotExist(err) {
		t.Errorf("file still exists: %v", err)
	}
	expect(t, do(t, s, "DELETE", path, "", "If-Match", tag), http.StatusPreconditionFailed, "deleted in the meantime")

	// project.yaml stays: without it the project would no longer be found.
	expect(t, do(t, s, "DELETE", "/api/v1/files/project.yaml", "", "If-Match", "*"), http.StatusConflict, "the project needs it")
	if _, err := os.Stat(filepath.Join(dir, "project.yaml")); err != nil {
		t.Errorf("project.yaml deleted: %v", err)
	}
}

func TestCatalog(t *testing.T) {
	_, s := newProject(t)
	var c editing.Catalog
	rec := do(t, s, "GET", "/api/v1/catalog", "")
	if err := json.Unmarshal(rec.Body.Bytes(), &c); err != nil || len(c.Actions) == 0 || c.Actions[0].Schema == nil {
		t.Errorf("catalog %s, err %v", rec.Body, err)
	}
	// The connection types for the help of the editor (E15g), with test, errors and example.
	i := slices.IndexFunc(c.ConnectionTypes, func(d connection.Descriptor) bool { return d.Type == "sftp" })
	if i < 0 || c.ConnectionTypes[i].Test == "" || c.ConnectionTypes[i].Errors == "" || c.ConnectionTypes[i].Example == "" || c.ConnectionTypes[i].Plugin != "" {
		t.Errorf("connection types %+v", c.ConnectionTypes)
	}
}

// The composite actions of the project (ADR 0034) are in the catalog as project.<name>,
// with the fields of their head; their files have the kind action.
func TestCatalogCompositeAction(t *testing.T) {
	dir, s := newProject(t)
	writeFile(t, filepath.Join(dir, "actions", "greet.action.yaml"), "apiVersion: runnel/v1\nkind: Action\nlabel: Greet\n"+
		"with:\n  name: { required: true }\nactions:\n  - { id: start, type: core.start }\n")
	writeFile(t, filepath.Join(dir, "actions", "helper.action.yaml"), "apiVersion: runnel/v1\nkind: Action\nlabel: Helper\n"+
		"internal: true\nactions:\n  - { id: start, type: core.start }\n")
	var c editing.Catalog
	if err := json.Unmarshal(do(t, s, "GET", "/api/v1/catalog", "").Body.Bytes(), &c); err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(c.Actions, func(d action.Descriptor) bool { return d.Type == "project.greet" })
	if i < 0 || c.Actions[i].Label != "Greet" || c.Actions[i].Schema == nil || len(c.Actions[i].Schema.Required) != 1 {
		t.Fatalf("actions %+v", c.Actions)
	}
	// An internal one is in the catalog for the editor, marked; the palette leaves it out.
	if i := slices.IndexFunc(c.Actions, func(d action.Descriptor) bool { return d.Type == "project.helper" }); i < 0 || !c.Actions[i].Internal || c.Actions[i-1].Internal {
		t.Errorf("internal: %+v", c.Actions)
	}
	if kind := files.Kind("actions/greet.action.yaml"); kind != "action" {
		t.Errorf("kind %q", kind)
	}
}

// TestValidateCompositeAction checks a composite action for the editor (E44b1): the head
// and the content for the canvas, and the problems of this file with the unsaved text.
func TestValidateCompositeAction(t *testing.T) {
	dir, s := newProject(t)
	writeFile(t, filepath.Join(dir, "actions", "greet.action.yaml"), "apiVersion: runnel/v1\nkind: Action\nlabel: Greet\n"+
		"with:\n  name: { required: true }\nactions:\n  - { id: start, type: core.start }\n")
	// Another composite action with an error: its problem belongs to its own file.
	writeFile(t, filepath.Join(dir, "actions", "broken.action.yaml"), "apiVersion: runnel/v1\nkind: Action\nlabel: Broken\n"+
		"actions:\n  - { id: start, type: core.nothing }\n")
	var res editing.ValidateResponse
	rec := do(t, s, "POST", "/api/v1/validate", `{"path": "actions/greet.action.yaml"}`)
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if res.Errors != 0 || res.Action == nil || res.Action.Label != "Greet" || !slices.Equal(res.Action.FieldNames, []string{"name"}) ||
		res.Workflow == nil || len(res.Workflow.Actions) != 1 {
		t.Fatalf("saved: %s", rec.Body)
	}
	// The unsaved text: an unknown type and a field of with: that is not used correctly.
	body := mustJSON(t, map[string]string{"path": "actions/greet.action.yaml", "content": "apiVersion: runnel/v1\nkind: Action\nlabel: Greet\n" +
		"actions:\n  - { id: start, type: core.start }\n  - { id: say, type: core.lgo }\nlinks:\n  - { from: start, to: say }\n"})
	rec = do(t, s, "POST", "/api/v1/validate", body)
	res = editing.ValidateResponse{}
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if res.Errors != 1 || len(res.Problems) != 1 || res.Problems[0].File != "actions/greet.action.yaml" || res.Problems[0].Line != 6 ||
		!strings.Contains(res.Problems[0].Message, "core.lgo") || res.Workflow == nil || len(res.Workflow.Actions) != 2 {
		t.Fatalf("content: %s", rec.Body)
	}
	// A syntax error: the problem, but no head and no content.
	rec = do(t, s, "POST", "/api/v1/validate", mustJSON(t, map[string]string{"path": "actions/greet.action.yaml", "content": "kind: [\n"}))
	res = editing.ValidateResponse{}
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || res.Errors == 0 || res.Action != nil || res.Workflow != nil {
		t.Fatalf("syntax: %s", rec.Body)
	}
}

// A composite action is edited like a workflow: its content on the canvas, its head and
// the entries under with: and outputs: (E44b1).
func TestEditCompositeAction(t *testing.T) {
	_, s := newProject(t)
	src := "apiVersion: runnel/v1\nkind: Action\nlabel: Greet\nwith:\n  name: { required: true }\nactions:\n  - { id: start, type: core.start }\n"
	edit := func(req map[string]any) *httptest.ResponseRecorder {
		req["path"] = "actions/greet.action.yaml"
		if _, ok := req["content"]; !ok {
			req["content"] = src
		}
		return do(t, s, "POST", "/api/v1/actions/edit", mustJSON(t, req))
	}
	for _, c := range []struct {
		req  map[string]any
		want string
	}{
		{map[string]any{"add": []any{map[string]any{"id": "say", "type": "core.log"}}}, "  - id: say\n    type: core.log\n"},
		{map[string]any{"setWorkflow": []any{map[string]any{"field": "description", "value": "Greets"}}}, "label: Greet\ndescription: Greets\nwith:"},
		{map[string]any{"entries": []any{map[string]any{"list": "with", "op": "set", "index": 0, "field": "type", "value": "string"}}},
			"  name: { required: true, type: string }\n"},
		{map[string]any{"entries": []any{map[string]any{"list": "outputs", "op": "add", "name": "text"}}},
			"outputs:\n  text:\n    value: \"\"\nactions:"},
	} {
		rec := edit(c.req)
		var res editing.EditResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || rec.Code != http.StatusOK || !strings.Contains(res.Content, c.want) {
			t.Errorf("%v: %d %s, want %q", c.req, rec.Code, rec.Body, c.want)
		}
	}
	expect(t, edit(map[string]any{"setWorkflow": []any{map[string]any{"field": "label", "value": nil}}}), http.StatusBadRequest, "label: the field is required")
	expect(t, edit(map[string]any{"content": "kind: [\n"}), http.StatusUnprocessableEntity, "the composite action has errors")
	expect(t, edit(map[string]any{"paste": map[string]any{"text": "actions: []"}}), http.StatusBadRequest, "the clipboard holds no actions or transforms")
	expect(t, edit(map[string]any{"paste": map[string]any{"text": "transforms:\n  - id: x\n    type: core.dummy\n"}}),
		http.StatusBadRequest, "Transforms can't be pasted into a composite action")
	expect(t, do(t, s, "POST", "/api/v1/actions/edit", mustJSON(t, map[string]any{"path": "workflows/import.workflow.yaml", "content": workflowYAML})),
		http.StatusBadRequest, "only composite actions")
	expect(t, do(t, s, "POST", "/api/v1/actions/edit", mustJSON(t, map[string]any{"path": "../x.action.yaml", "content": ""})),
		http.StatusBadRequest, "")
}

func TestValidate(t *testing.T) {
	_, s := newProject(t)
	tests := []struct {
		golden string
		body   string
	}{
		{"validate-saved.golden.json", `{"path": "workflows/import.workflow.yaml"}`},
		{"validate-content.golden.json", mustJSON(t, map[string]string{"path": "workflows/import.workflow.yaml", "content": `kind: Workflow
apiVersion: runnel/v1
actions:
  - { id: start, type: core.start }
  - { id: copy, type: file.shred }
  - { id: greet, type: core.log, with: { msg: "${MISSING}" } }
  - { id: lonely, type: core.dummy }
links:
  - { from: start, to: greet }
  - { from: greet, to: copy }
`})},
		{"validate-syntax.golden.json", mustJSON(t, map[string]string{"path": "workflows/new.workflow.yaml", "content": "kind: Workflow\nactions: [\n"})},
		// Invalid fields: the workflow is still returned, the errors point to the fields.
		{"validate-fields.golden.json", mustJSON(t, map[string]string{"path": "workflows/import.workflow.yaml", "content": strings.Replace(workflowYAML,
			"type: core.start }", "type: core.start, timeout: 5 mins, join: some }", 1)})},
	}
	for _, tt := range tests {
		t.Run(tt.golden, func(t *testing.T) {
			rec := do(t, s, "POST", "/api/v1/validate", tt.body)
			if rec.Code != http.StatusOK {
				t.Fatalf("status %d: %s", rec.Code, rec.Body)
			}
			golden(t, tt.golden, rec.Body.Bytes())
		})
	}
}

func TestValidateWithInvalidProject(t *testing.T) {
	dir, s := newProject(t)
	writeFile(t, filepath.Join(dir, "environments", "dev.environment.yaml"), "kind: Environment\nvariables: [1]\n")
	rec := do(t, s, "POST", "/api/v1/validate", `{"path": "workflows/import.workflow.yaml"}`)
	expect(t, rec, http.StatusOK, `"file": "environments/dev.environment.yaml"`)
}

func TestValidateBadRequests(t *testing.T) {
	_, s := newProject(t)
	expect(t, do(t, s, "POST", "/api/v1/validate", `{"path": "data/in.csv"}`), http.StatusBadRequest, "only workflows, pipelines, composite actions, tests, project.yaml, environments, triggers, connections and plugins")
	expect(t, do(t, s, "POST", "/api/v1/validate", `{"file": "x"}`), http.StatusBadRequest, "invalid request")
	expect(t, do(t, s, "POST", "/api/v1/validate", `{"path": "../x.workflow.yaml"}`), http.StatusBadRequest, "invalid path")
	expect(t, do(t, s, "POST", "/api/v1/validate", `{"path": "workflows/none.workflow.yaml"}`), http.StatusNotFound, "file not found")
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestEditWorkflow(t *testing.T) {
	_, s := newProject(t)
	body := mustJSON(t, map[string]any{
		"path":    "workflows/import.workflow.yaml",
		"content": workflowYAML,
		"move":    map[string]any{"greet": map[string]int{"x": 280, "y": 40}},
	})
	rec := do(t, s, "POST", "/api/v1/workflows/edit", body)
	var res struct{ Content string }
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	if want := workflowYAML + "layout:\n  greet: { x: 280, y: 40 }\n"; res.Content != want {
		t.Errorf("content:\n%s\nwant:\n%s", res.Content, want)
	}

	body = mustJSON(t, map[string]any{"path": "workflows/import.workflow.yaml", "content": workflowYAML, "delete": []string{"greet"}})
	rec = do(t, s, "POST", "/api/v1/workflows/edit", body)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "greet") {
		t.Errorf("delete: status %d: %s", rec.Code, rec.Body)
	}

	body = mustJSON(t, map[string]any{"path": "workflows/import.workflow.yaml", "content": workflowYAML,
		"add": []map[string]string{{"id": "log-1", "type": "core.log"}}, "addLinks": []map[string]string{{"from": "greet", "to": "log-1", "when": "failure"}}})
	rec = do(t, s, "POST", "/api/v1/workflows/edit", body)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `- id: log-1`) || !strings.Contains(rec.Body.String(), `{ from: greet, to: log-1, when: failure }`) {
		t.Errorf("add: status %d: %s", rec.Code, rec.Body)
	}
	body = mustJSON(t, map[string]any{"path": "workflows/import.workflow.yaml", "content": "kind: Workflow\napiVersion: runnel/v1\nactions:\n  - id: start\n    type: core.start\n    timeout: 5 mins\n",
		"set": []map[string]any{{"id": "start", "field": "timeout", "value": "5m"}}})
	rec = do(t, s, "POST", "/api/v1/workflows/edit", body)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `timeout: 5m\n`) {
		t.Errorf("set: status %d: %s", rec.Code, rec.Body)
	}
	body = mustJSON(t, map[string]any{"path": "workflows/import.workflow.yaml", "content": workflowYAML,
		"setWorkflow": []map[string]any{{"field": "description", "value": "Imports"}}, "updateLinks": []map[string]any{{"index": 0, "disabled": true}}})
	rec = do(t, s, "POST", "/api/v1/workflows/edit", body)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `apiVersion: runnel/v1\ndescription: Imports\n`) ||
		!strings.Contains(rec.Body.String(), `{ from: start, to: greet, disabled: true }`) {
		t.Errorf("setWorkflow/updateLinks: status %d: %s", rec.Code, rec.Body)
	}
	body = mustJSON(t, map[string]any{"path": "workflows/import.workflow.yaml", "content": workflowYAML, "rename": map[string]string{"greet": "hello"}})
	rec = do(t, s, "POST", "/api/v1/workflows/edit", body)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "greet") {
		t.Errorf("rename: status %d: %s", rec.Code, rec.Body)
	}

	expect(t, do(t, s, "POST", "/api/v1/workflows/edit", mustJSON(t, map[string]any{"path": "workflows/import.workflow.yaml", "content": workflowYAML, "delete": []string{"nope"}})),
		http.StatusBadRequest, `cannot delete action \"nope\"`)
	expect(t, do(t, s, "POST", "/api/v1/workflows/edit", mustJSON(t, map[string]any{"path": "workflows/x.workflow.yaml", "content": "kind: [\n"})),
		http.StatusUnprocessableEntity, "prevent editing")
	expect(t, do(t, s, "POST", "/api/v1/workflows/edit", mustJSON(t, map[string]any{"path": "data/in.csv", "content": ""})),
		http.StatusBadRequest, "only workflow files")
}

// The schemas of the file kinds (S58) for the help of the editor.
func TestSchemas(t *testing.T) {
	_, s := newProject(t)
	expect(t, do(t, s, "GET", "/api/v1/schemas/trigger", ""), http.StatusOK, `"schedule"`)
	expect(t, do(t, s, "GET", "/api/v1/schemas/environment", ""), http.StatusOK, `"variables"`)
	expect(t, do(t, s, "GET", "/api/v1/schemas/workflow-x", ""), http.StatusNotFound, `no schema for \"workflow-x\" (kinds: connection, environment, plugin, project, test, trigger)`)
	expect(t, do(t, s, "GET", "/api/v1/schemas/project", "", "Origin", "http://evil.example"), http.StatusForbidden, "other origins")
}

// Connection files: type lists the connection types, with: has the fields of each type
// (x-runnel-variants), so that the editor can help with them.
func TestConnectionSchema(t *testing.T) {
	_, s := newProject(t)
	rec := do(t, s, "GET", "/api/v1/schemas/connection", "")
	var sc struct {
		Properties map[string]struct {
			Enum     []string `json:"enum"`
			Variants map[string]struct {
				Properties map[string]any `json:"properties"`
			} `json:"x-runnel-variants"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &sc); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(sc.Properties["type"].Enum, " "); got != "ftp ftps http imap local m365 mysql postgres s3 sftp smb smtp sqlite sqlserver webdav" {
		t.Errorf("types: %s", got)
	}
	v := sc.Properties["with"].Variants
	if v["http"].Properties["baseUrl"] == nil || v["smtp"].Properties["host"] == nil || v["sqlite"].Properties["path"] == nil {
		t.Errorf("variants: %v", v)
	}
}

// GET /connections lists the connections of the project with their types.
func TestConnectionList(t *testing.T) {
	dir, s := newProject(t)
	list := func() string {
		var got struct{ Connections []editing.ConnectionInfo }
		rec := do(t, s, "GET", "/api/v1/connections", "")
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || got.Connections == nil {
			t.Fatalf("%s %v", rec.Body, err)
		}
		return fmt.Sprint(got.Connections)
	}
	if got := list(); got != "[]" {
		t.Errorf("empty project: %s", got)
	}
	writeFile(t, filepath.Join(dir, "connections", "shop.connection.yaml"), "kind: Connection\napiVersion: runnel/v1\ntype: sqlite\nwith: { path: x.db }\n")
	writeFile(t, filepath.Join(dir, "connections", "api.connection.yaml"), "kind: Connection\napiVersion: runnel/v1\ntype: http\nwith: { baseUrl: https://h }\n")
	writeFile(t, filepath.Join(dir, "connections", "broken.connection.yaml"), "kind: Connection\n")
	if got := list(); got != "[{api http connections/api.connection.yaml} {shop sqlite connections/shop.connection.yaml}]" {
		t.Errorf("%s", got)
	}
	expect(t, do(t, s, "GET", "/api/v1/connections", "", "Origin", "http://evil.example"), http.StatusForbidden, "other origins")
}
