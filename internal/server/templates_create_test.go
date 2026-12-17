package server

import (
	"encoding/json"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTemplateDetailVariablesAndSecrets(t *testing.T) {
	s, _ := templateServer(t, templateCatalog(t, false))
	writeFile(t, filepath.Join(s.proj.Dir, "project.yaml"), "kind: Project\napiVersion: runnel/v1\nname: demo\nvariables:\n  GREETING: hello\n")
	rec := do(t, s, "GET", "/api/v1/templates/hello", "")
	var d struct {
		Variables []struct {
			Name   string `json:"name"`
			Exists bool   `json:"exists"`
		} `json:"variables"`
		Secrets []struct {
			Name         string `json:"name"`
			Environments map[string]struct {
				State string `json:"state"`
			} `json:"environments"`
		} `json:"secrets"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &d); err != nil {
		t.Fatal(err)
	}
	if len(d.Variables) != 2 || !d.Variables[0].Exists || d.Variables[1].Exists {
		t.Errorf("variables = %+v", d.Variables)
	}
	if len(d.Secrets) != 1 || d.Secrets[0].Name != "API_KEY" || len(d.Secrets[0].Environments) != 1 {
		t.Errorf("secrets = %+v", d.Secrets)
	}
}

func TestCreateTemplate(t *testing.T) {
	s, _ := templateServer(t, templateCatalog(t, false))
	project := "kind: Project\napiVersion: runnel/v1\nname: demo\n# my variables\nvariables:\n  GREETING: hello # keep\n"
	writeFile(t, filepath.Join(s.proj.Dir, "project.yaml"), project)

	rec := do(t, s, "POST", "/api/v1/templates/hello", `{"name":"greet","dryRun":true}`)
	expect(t, rec, http.StatusOK, `"created": false`)
	expect(t, rec, http.StatusOK, `"greet/greet.trigger.yaml"`)
	expect(t, rec, http.StatusOK, `"variables": [`+"\n    \"TARGET\"")
	if _, err := os.Stat(filepath.Join(s.proj.Dir, "greet")); err == nil {
		t.Fatal("dry run wrote files")
	}

	rec = do(t, s, "POST", "/api/v1/templates/hello", `{"name":"greet"}`)
	expect(t, rec, http.StatusCreated, `"main": "greet/greet.workflow.yaml"`)
	wf, err := os.ReadFile(filepath.Join(s.proj.Dir, "greet", "greet.workflow.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(wf), "# greet\n") || !strings.Contains(string(wf), "{{ name }}") {
		t.Errorf("workflow = %q", wf)
	}
	trigger, _ := os.ReadFile(filepath.Join(s.proj.Dir, "greet", "greet.trigger.yaml"))
	if !strings.Contains(string(trigger), "enabled: false") || !strings.Contains(string(trigger), `workflow: "greet"`) {
		t.Errorf("trigger = %q", trigger)
	}
	got, _ := os.ReadFile(filepath.Join(s.proj.Dir, "project.yaml"))
	if !strings.HasPrefix(string(got), project) || !strings.Contains(string(got), "TARGET: world") || strings.Contains(string(got), "GREETING: hi") {
		t.Errorf("project.yaml = %q", got)
	}

	// The same name again: the files exist, nothing changes.
	rec = do(t, s, "POST", "/api/v1/templates/hello", `{"name":"greet"}`)
	expect(t, rec, http.StatusConflict, "template_conflict")
	expect(t, rec, http.StatusConflict, `"path": "greet/greet.workflow.yaml"`)
}

func TestCreateTemplateConflicts(t *testing.T) {
	s, _ := templateServer(t, templateCatalog(t, false))
	// A workflow with the name elsewhere: names are unique per kind.
	writeFile(t, filepath.Join(s.proj.Dir, "other", "greet.workflow.yaml"), "kind: Workflow\napiVersion: runnel/v1\nsteps: []\n")
	before, _ := os.ReadFile(filepath.Join(s.proj.Dir, "project.yaml"))
	rec := do(t, s, "POST", "/api/v1/templates/hello", `{"name":"greet"}`)
	expect(t, rec, http.StatusConflict, "other/greet.workflow.yaml")
	if _, err := os.Stat(filepath.Join(s.proj.Dir, "greet")); err == nil {
		t.Error("files written despite a conflict")
	}
	after, _ := os.ReadFile(filepath.Join(s.proj.Dir, "project.yaml"))
	if string(before) != string(after) {
		t.Errorf("project.yaml changed: %q", after)
	}
	// A dry run reports the conflict with 200.
	expect(t, do(t, s, "POST", "/api/v1/templates/hello", `{"name":"greet","dryRun":true}`), http.StatusOK, `"conflicts"`)
	// Another name works.
	expect(t, do(t, s, "POST", "/api/v1/templates/hello", `{"name":"greet-2"}`), http.StatusCreated, `"created": true`)
}

func TestCreateTemplateRejects(t *testing.T) {
	s, _ := templateServer(t, templateCatalog(t, false))
	for _, name := range []string{"", "Greet", "1greet", "greet--x", "../x", "greet/x", strings.Repeat("a", 41)} {
		body, _ := json.Marshal(map[string]string{"name": name})
		expect(t, do(t, s, "POST", "/api/v1/templates/hello", string(body)), http.StatusBadRequest, "invalid_name")
	}
	expect(t, do(t, s, "POST", "/api/v1/templates/other", `{"name":"greet"}`), http.StatusNotFound, "template_not_found")
	expect(t, do(t, s, "POST", "/api/v1/templates/hello", `{"name":"greet","x":1}`), http.StatusBadRequest, "")
	expect(t, do(t, s, "POST", "/api/v1/templates/hello", `{"name":"greet"}`, "Origin", "https://evil.example"), http.StatusForbidden, "")

	writeFile(t, filepath.Join(s.proj.Dir, "project.yaml"), "kind: Project\nvariables: [\n")
	expect(t, do(t, s, "POST", "/api/v1/templates/hello", `{"name":"greet"}`), http.StatusUnprocessableEntity, "project_invalid")
	if _, err := os.Stat(filepath.Join(s.proj.Dir, "greet")); err == nil {
		t.Error("files written with a broken project.yaml")
	}
}

func TestCreateTemplateRollsBack(t *testing.T) {
	s, _ := templateServer(t, templateCatalog(t, false))
	// A folder project.yaml/ is in the way, so writing project.yaml fails after the
	// files of the template: they and their folder are removed again.
	tmpl, err := s.templates.Get(t.Context(), "hello")
	if err != nil {
		t.Fatal(err)
	}
	rendered := tmpl.Render("greet")
	if err := os.Remove(filepath.Join(s.proj.Dir, "project.yaml")); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(s.proj.Dir, "project.yaml", "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := s.writeTemplate(rendered, []byte("kind: Project\n")); err == nil {
		t.Fatal("no error")
	}
	if _, err := os.Stat(filepath.Join(s.proj.Dir, "greet")); err == nil {
		t.Error("files of the template remain after the error")
	}
}

func TestTemplateWithTriggerOnIsRejected(t *testing.T) {
	files := maps.Clone(helloTemplate)
	files["files/{name}/{name}.trigger.yaml"] = "kind: Trigger\napiVersion: runnel/v1\nworkflow: \"{name}\"\n"
	s, log := templateServer(t, templateCatalogOf(t, files, false))
	expect(t, do(t, s, "POST", "/api/v1/templates/hello", `{"name":"greet"}`), http.StatusBadGateway, "template_unavailable")
	if !strings.Contains(strings.Join(*log, "\n"), "not turned off") {
		t.Errorf("log = %v", *log)
	}
	if _, err := os.Stat(filepath.Join(s.proj.Dir, "greet")); err == nil {
		t.Error("files written")
	}
}
