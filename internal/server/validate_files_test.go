package server

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/runnelhq/runnel/internal/server/editing"
	"github.com/runnelhq/runnel/internal/server/project"
)

// TestValidateText checks project.yaml, environments and triggers from the text in the
// editor (E10): problems with line and column, nothing for valid files.
func TestValidateText(t *testing.T) {
	dir, s := newProject(t)
	writeFile(t, filepath.Join(dir, "triggers", "nightly.trigger.yaml"),
		"kind: Trigger\napiVersion: runnel/v1\ntype: cron\nworkflow: import\nwith: { schedule: \"0 2 * * *\" }\n")
	for _, tt := range []struct {
		path, content string
		want          []string // messages (substrings), in order; none: valid
	}{
		{"project.yaml", "kind: Project\napiVersion: runnel/v1\nname: demo\ndefaultEnvironment: dev\n", nil},
		{"project.yaml", "kind: Project\napiVersion: runnel/v1\nname: demo\ndefaultEnvironment: prod\n", []string{`default environment "prod" not found`}},
		{"project.yaml", "kind: Project\napiVersion: runnel/v1\nname: demo\nvariables: { 1x: a }\n", []string{`invalid variable name "1x"`}},
		// settings.onError (ADR 0027): the error workflow must exist.
		{"project.yaml", "kind: Project\napiVersion: runnel/v1\nname: demo\nsettings: { onError: import }\n", nil},
		{"project.yaml", "kind: Project\napiVersion: runnel/v1\nname: demo\nsettings: { onError: gone }\n", []string{`onError: unknown workflow "gone"`}},
		{"environments/dev.environment.yaml", "kind: Environment\napiVersion: runnel/v1\n", nil},
		{"environments/dev.environment.yaml", "kind: Environment\napiVersion: runnel/v1\nname: development\n", []string{`unknown field "name" (the name comes from the file name: dev)`}},
		{"environments/Dev.environment.yaml", "kind: Environment\napiVersion: runnel/v1\n", []string{`invalid environment name "Dev" in the file name`}},
		{"environments/dev.environment.yaml", "kind: Environment\napiVersion: runnel/v1\nvariables: [\n", []string{""}},
		// Connections (S20a): fields against the type.
		{"connections/db.connection.yaml", "kind: Connection\napiVersion: runnel/v1\ntype: sqlite\nwith: { path: out/db.sqlite }\n", nil},
		{"connections/db.connection.yaml", "kind: Connection\napiVersion: runnel/v1\ntype: sqlite\nwith: { file: x }\n", []string{`sqlite connection: unknown field "file"`}},
		{"connections/db.connection.yaml", "kind: Connection\napiVersion: runnel/v1\ntype: oracle\n", []string{`unknown connection type "oracle"`}},
		// Secrets in plain text (S39a2): a warning at secrets:, in the environment and in project.yaml.
		{"environments/dev.environment.yaml", "kind: Environment\napiVersion: runnel/v1\nsecretStore: inline\nsecrets: { api-token: dev-123 }\n", []string{"secrets in plain text (secretStore: inline)"}},
		{"project.yaml", "kind: Project\napiVersion: runnel/v1\nname: demo\nsecrets: { api-token: x }\n", []string{"secrets in plain text"}},
		{"triggers/nightly.trigger.yaml", "kind: Trigger\napiVersion: runnel/v1\ntype: cron\nworkflow: import\nwith: { schedule: \"0 3 * * *\" }\n", nil},
		// The field target is gone (ADR 0032): the hint names the field and the name.
		{"triggers/new.trigger.yaml", "kind: Trigger\napiVersion: runnel/v1\ntype: cron\ntarget: workflows/import.workflow.yaml\nwith: { schedule: \"0 3 * * *\" }\n",
			[]string{`unknown field "target" (name what to start by name instead of the path: workflow: import)`}},
		{"triggers/new.trigger.yaml", "kind: Trigger\napiVersion: runnel/v1\ntype: cron\nworkflow: workflows/import.workflow.yaml\nwith: { schedule: \"0 3 * * *\" }\n",
			[]string{`workflow "workflows/import.workflow.yaml" is a path; use the name: import`}},
		{"project.yaml", "kind: Project\napiVersion: runnel/v1\nname: demo\nsettings: { onError: workflows/import.workflow.yaml }\n", []string{`onError: workflow "workflows/import.workflow.yaml" is a path; use the name: import`}},
		{"triggers/new.trigger.yaml", "kind: Trigger\napiVersion: runnel/v1\ntype: cron\nworkflow: none\nwith: { schedule: \"0 3 * * *\" }\n",
			[]string{`unknown workflow "none"`}},
		// In any folder (ADR 0032): checked as a trigger, the name against all triggers.
		{"crm/nightly.trigger.yaml", "kind: Trigger\napiVersion: runnel/v1\ntype: cron\nworkflow: import\nwith: { schedule: \"0 3 * * *\" }\n",
			[]string{`trigger name "nightly" is also used by triggers/nightly.trigger.yaml`}},
		{"crm/import.workflow.yaml", "kind: Workflow\napiVersion: runnel/v1\nactions:\n  - { id: start, type: core.start }\n",
			[]string{`workflow name "import" is also used by workflows/import.workflow.yaml`}},
		// The kind must match the ending of the file name.
		{"crm/x.pipeline.yaml", "kind: Workflow\napiVersion: runnel/v1\nactions:\n  - { id: start, type: core.start }\n",
			[]string{`the file name ends with .pipeline.yaml (a pipeline), but the file is a workflow`}},
		{"triggers/new.trigger.yaml", "kind: Trigger\napiVersion: runnel/v1\ntype: cron\nworkflow: import\nwith: { schedule: \"soon\" }\n", []string{"schedule"}},
	} {
		rec := do(t, s, "POST", "/api/v1/validate", mustJSON(t, map[string]string{"path": tt.path, "content": tt.content}))
		var res editing.ValidateResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s %v", tt.path, rec.Code, rec.Body, err)
		}
		found := 0
		for _, p := range res.Problems {
			if found < len(tt.want) && strings.Contains(p.Message, tt.want[found]) {
				// Problems of the file name are at the file, without a line.
				if p.Line == 0 && tt.want[found] != "" && !strings.Contains(p.Message, "file name") && !strings.Contains(p.Message, "is also used by") {
					t.Errorf("%s: %q has no line", tt.path, p.Message)
				}
				found++
			}
		}
		if found != len(tt.want) || (tt.want == nil && len(res.Problems) > 0) {
			t.Errorf("%s with %q: problems %+v; want %q", tt.path, tt.content, res.Problems, tt.want)
		}
	}
}

// A value of the wrong type names the field and keeps its YAML path for the editor (K5).
func TestValidateTypeError(t *testing.T) {
	_, s := newProject(t)
	content := "kind: Workflow\napiVersion: runnel/v1\nactions:\n  - id: start\n    type: core.start\n    retry: { attempts: often }\n"
	rec := do(t, s, "POST", "/api/v1/validate", mustJSON(t, map[string]string{"path": "workflows/import.workflow.yaml", "content": content}))
	var res editing.ValidateResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("%d %s %v", rec.Code, rec.Body, err)
	}
	want := project.Problem{File: "workflows/import.workflow.yaml", Line: 6, Column: 24, Path: "$.actions[0].retry.attempts",
		Severity: "error", Message: "actions[0].retry.attempts: expected an integer, got a text"}
	if len(res.Problems) != 1 || res.Problems[0] != want {
		t.Errorf("problems %+v; want %+v", res.Problems, want)
	}
}
