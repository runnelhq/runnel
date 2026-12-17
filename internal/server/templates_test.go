package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/runnelhq/runnel/internal/actions"
)

// helloTemplate is the template "hello" of templateCatalog: a workflow with a secret and
// an expression with {{name}}, a trigger that is off and a variable.
var helloTemplate = map[string]string{
	"template.yaml": "id: hello\nfiles:\n  - path: \"{name}/{name}.workflow.yaml\"\n  - path: \"{name}/{name}.trigger.yaml\"\n" +
		"variables:\n  - name: GREETING\n    default: hi\n  - name: TARGET\n    default: world\n",
	"recipe.md": "# Hello\n",
	"files/{name}/{name}.workflow.yaml": "kind: Workflow\napiVersion: runnel/v1\n# {name}\nsteps:\n  - id: say\n    type: core.log\n" +
		"    with:\n      message: \"{{ name }} ${secret:API_KEY}\"\n",
	"files/{name}/{name}.trigger.yaml": "kind: Trigger\napiVersion: runnel/v1\nenabled: false\nworkflow: \"{name}\"\n",
}

// templateCatalog serves a catalog with the template "hello"; damaged serves its
// workflow with another content than index.json says.
func templateCatalog(t *testing.T, damaged bool) string {
	t.Helper()
	return templateCatalogOf(t, helloTemplate, damaged)
}

func templateCatalogOf(t *testing.T, files map[string]string, damaged bool) string {
	t.Helper()
	var list []map[string]any
	for _, p := range slices.Sorted(maps.Keys(files)) {
		sum := sha256.Sum256([]byte(files[p]))
		list = append(list, map[string]any{"path": p, "size": len(files[p]), "sha256": hex.EncodeToString(sum[:])})
	}
	index, _ := json.Marshal(map[string]any{"format": 1, "templates": []map[string]any{{
		"id": "hello", "name": "Hello", "description": "Says hello.", "kind": "solution", "minVersion": "v1.0.0", "files": list}}})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/index.json" {
			_, _ = w.Write(index)
			return
		}
		content, ok := files[strings.TrimPrefix(r.URL.Path, "/hello/")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		if damaged && strings.HasSuffix(r.URL.Path, ".workflow.yaml") {
			content = "kind: Workflox\n"
		}
		_, _ = w.Write([]byte(content))
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func templateServer(t *testing.T, url string) (*Server, *[]string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "demo")
	writeFile(t, filepath.Join(dir, "project.yaml"), "kind: Project\napiVersion: runnel/v1\nname: demo\n")
	var log []string
	s, err := New(Options{Dir: dir, Registry: actions.Builtin(), UI: fstest.MapFS{}, TemplatesURL: url,
		HistoryDir: filepath.Join(t.TempDir(), "history"), Warn: func(m string) { log = append(log, m) }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = s.Shutdown(context.Background())
		_ = s.Close()
	})
	return s, &log
}

func TestTemplatesAPI(t *testing.T) {
	s, _ := templateServer(t, templateCatalog(t, false))
	expect(t, do(t, s, "GET", "/api/v1/templates", ""), http.StatusOK, `"id": "hello"`)
	rec := do(t, s, "GET", "/api/v1/templates/hello", "")
	expect(t, rec, http.StatusOK, `"main": "{name}/{name}.workflow.yaml"`)
	expect(t, rec, http.StatusOK, `"name": "GREETING"`)
	expect(t, rec, http.StatusOK, `"recipe": "# Hello\n"`)
	expect(t, do(t, s, "GET", "/api/v1/templates/other", ""), http.StatusNotFound, "template_not_found")
	expect(t, do(t, s, "GET", "/api/v1/templates/"+strings.Repeat("x", 200), ""), http.StatusNotFound, "…")
}

func TestTemplatesAPIRejects(t *testing.T) {
	s, log := templateServer(t, templateCatalog(t, true))
	rec := do(t, s, "GET", "/api/v1/templates/hello", "")
	expect(t, rec, http.StatusBadGateway, "template_unavailable")
	if strings.Contains(rec.Body.String(), "127.0.0.1") || strings.Contains(rec.Body.String(), "SHA-256") {
		t.Errorf("answer with details: %s", rec.Body.String())
	}
	if !strings.Contains(strings.Join(*log, "\n"), "SHA-256") {
		t.Errorf("log = %v", *log)
	}

	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close()
	s, _ = templateServer(t, srv.URL)
	rec = do(t, s, "GET", "/api/v1/templates", "")
	expect(t, rec, http.StatusOK, `"problem": "The template catalog cannot be reached`)
	if strings.Contains(rec.Body.String(), "127.0.0.1") {
		t.Errorf("answer with details: %s", rec.Body.String())
	}

	s, _ = templateServer(t, "off")
	expect(t, do(t, s, "GET", "/api/v1/templates", ""), http.StatusOK, `"off": true`)
	expect(t, do(t, s, "GET", "/api/v1/templates/hello", ""), http.StatusNotFound, "template_not_found")
}

func TestTemplatesURLMustBeHTTPS(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "demo")
	writeFile(t, filepath.Join(dir, "project.yaml"), "kind: Project\napiVersion: runnel/v1\nname: demo\n")
	_, err := New(Options{Dir: dir, Registry: actions.Builtin(), UI: fstest.MapFS{}, TemplatesURL: "http://mirror.example/"})
	if err == nil || !strings.Contains(err.Error(), "https://") {
		t.Fatalf("err = %v", err)
	}
	if got := templatesDir(""); got != "" {
		t.Errorf("templatesDir without history = %q", got)
	}
	if got := templatesDir(filepath.Join("a", "history")); got != filepath.Join("a", "history", "templates") {
		t.Errorf("templatesDir = %q", got)
	}
}
