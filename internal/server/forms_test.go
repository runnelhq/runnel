package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/runnelhq/runnel/internal/server/editing"
	"github.com/runnelhq/runnel/internal/yamledit"
)

// POST /forms/edit (S39c2a): reads a connection for the form and sets one field
// in its text, keeping the rest.
func TestEditConnectionForm(t *testing.T) {
	_, s := newProject(t)
	text := "kind: Connection\napiVersion: runnel/v1\ntype: sqlite\nwith:\n  path: out/app.db  # the file\n"
	body := func(set string) string {
		b, _ := json.Marshal(map[string]any{"path": "connections/db.connection.yaml", "content": text})
		if set == "" {
			return string(b)
		}
		return strings.TrimSuffix(string(b), "}") + `,"set":` + set + "}"
	}
	var res editing.FormEditResponse
	rec := do(t, s, "POST", "/api/v1/forms/edit", body(""))
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || res.Connection == nil || res.Connection.Type != "sqlite" || res.Connection.With["path"] != "out/app.db" || res.Content != text {
		t.Fatalf("%s %v", rec.Body, err)
	}
	rec = do(t, s, "POST", "/api/v1/forms/edit", body(`{"field":"with.readOnly","value":true}`))
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || !strings.HasSuffix(res.Content, "  path: out/app.db  # the file\n  readOnly: true\n") || res.Connection.With["readOnly"] != true {
		t.Fatalf("%s %v", rec.Body, err)
	}
	expect(t, do(t, s, "POST", "/api/v1/forms/edit", body(`{"field":"name","value":"x"}`)), http.StatusBadRequest, "cannot be set")
	expect(t, do(t, s, "POST", "/api/v1/forms/edit", `{"path":"workflows/a.workflow.yaml","content":""}`), http.StatusBadRequest, "only connection, trigger and environment files")
	// A file that does not read has no connection for the form.
	if rec := do(t, s, "POST", "/api/v1/forms/edit", `{"path":"connections/db.connection.yaml","content":"kind: ["}`); rec.Code != 200 || strings.Contains(rec.Body.String(), `"connection"`) {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
	expect(t, do(t, s, "POST", "/api/v1/forms/edit", `{"path":"../x.yaml","content":""}`), http.StatusBadRequest, "")
	expect(t, do(t, s, "POST", "/api/v1/forms/edit", body(""), "Origin", "http://evil.example"), http.StatusForbidden, "other origins")
}

// POST /forms/insert: adds a field of the reference and says what to select.
func TestInsertField(t *testing.T) {
	_, s := newProject(t)
	post := func(path, content, field string) string {
		b, _ := json.Marshal(map[string]any{"path": path, "content": content, "field": json.RawMessage(field)})
		return string(b)
	}
	const url = "/api/v1/forms/insert"
	for _, path := range []string{"project.yaml", "environments/a.environment.yaml", "connections/a.connection.yaml", "triggers/a.trigger.yaml", "tests/a.test.yaml"} {
		rec := do(t, s, "POST", url, post(path, "with: { a: 1 }\n", `{"parent":"with","key":"b","text":"2"}`))
		var res yamledit.InsertedField
		if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || res != (yamledit.InsertedField{Content: "with: { a: 1, b: 2 }\n", Line: 1, From: 17, To: 18}) {
			t.Errorf("%s: %d %s", path, rec.Code, rec.Body)
		}
	}
	expect(t, do(t, s, "POST", url, post("workflows/a.workflow.yaml", "", `{"key":"b"}`)), http.StatusBadRequest, "fields can only be inserted into")
	expect(t, do(t, s, "POST", url, post("../project.yaml", "", `{"key":"b"}`)), http.StatusBadRequest, "")
	expect(t, do(t, s, "POST", url, post("project.yaml", "name: [", `{"key":"b"}`)), http.StatusBadRequest, "project.yaml:1")
	expect(t, do(t, s, "POST", url, post("project.yaml", "", `{"key":"b"}`), "Origin", "http://evil.example"), http.StatusForbidden, "other origins")
}

// The form of a trigger (E20a): the fields as written, the schedule in words with the
// next times, the fields a new type removed.
func TestEditTriggerForm(t *testing.T) {
	_, s := newProject(t)
	text := "kind: Trigger\napiVersion: runnel/v1\ntype: cron\nworkflow: a\nparams:\n  DAY: today\nwith:\n  schedule: \"0 2 * * 1-5\"\n  timezone: Europe/Berlin\n"
	body := func(set string) string {
		b, _ := json.Marshal(map[string]any{"path": "triggers/nightly.trigger.yaml", "content": text})
		if set == "" {
			return string(b)
		}
		return strings.TrimSuffix(string(b), "}") + `,"set":` + set + "}"
	}
	var res editing.FormEditResponse
	rec := do(t, s, "POST", "/api/v1/forms/edit", body(""))
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || res.Trigger == nil || res.Trigger.Type != "cron" || res.Trigger.Params["DAY"] != "today" ||
		res.Trigger.Schedule == nil || res.Trigger.Schedule.Text != "At 02:00, Monday to Friday" || len(res.Trigger.Schedule.Next) != 3 {
		t.Fatalf("%s %v", rec.Body, err)
	}
	next, err := time.Parse(time.RFC3339, res.Trigger.Schedule.Next[0])
	if _, offset := next.Zone(); err != nil || next.Hour() != 2 || (offset != 3600 && offset != 7200) {
		t.Errorf("next %v %v", next, err)
	}
	rec = do(t, s, "POST", "/api/v1/forms/edit", body(`{"field":"type","value":"interval"}`))
	res = editing.FormEditResponse{}
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || res.Trigger.Type != "interval" || res.Trigger.Schedule != nil ||
		strings.Join(res.Removed, ",") != "schedule,timezone" || strings.Contains(res.Content, "with:") {
		t.Fatalf("%s %v", rec.Body, err)
	}
	// A schedule that does not read: no words, no times; the problem comes from /validate.
	text = strings.Replace(text, "0 2 * * 1-5", "99 * * * *", 1)
	res = editing.FormEditResponse{}
	if err := json.Unmarshal(do(t, s, "POST", "/api/v1/forms/edit", body("")).Body.Bytes(), &res); err != nil || res.Trigger == nil || res.Trigger.Schedule != nil {
		t.Fatalf("%+v %v", res, err)
	}
	expect(t, do(t, s, "POST", "/api/v1/forms/edit", body(`{"field":"workflow","value":null}`)), http.StatusBadRequest, "cannot be removed")
	expect(t, do(t, s, "POST", "/api/v1/forms/edit", body(`{"field":"target","value":"a"}`)), http.StatusBadRequest, "cannot be set")
	// What the trigger starts, by name (ADR 0032): setting the pipeline removes the workflow.
	res = editing.FormEditResponse{}
	rec = do(t, s, "POST", "/api/v1/forms/edit", body(`{"field":"pipeline","value":"count"}`))
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || res.Trigger == nil || res.Trigger.Pipeline != "count" || res.Trigger.Workflow != "" ||
		strings.Contains(res.Content, "workflow:") || !strings.Contains(rec.Body.String(), `"pipeline": "count"`) {
		t.Fatalf("%s %v", rec.Body, err)
	}
	if rec := do(t, s, "POST", "/api/v1/forms/edit", `{"path":"triggers/x.trigger.yaml","content":"with: [1]"}`); rec.Code != 200 || strings.Contains(rec.Body.String(), `"trigger"`) {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
	// The signature (E24a): a variant as a mapping in the mapping, then one field of it;
	// deeper or other paths are refused.
	text = "kind: Trigger\napiVersion: runnel/v1\ntype: http\nworkflow: a\nwith:\n  method: POST\n  path: /hook\n  auth:\n    token: ${secret:hook-token}\n"
	res = editing.FormEditResponse{}
	rec = do(t, s, "POST", "/api/v1/forms/edit", body(`{"field":"with.auth","map":[{"key":"hmac","value":[{"key":"secret","value":"${secret:hook-hmac}"}]}]}`))
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || !strings.HasSuffix(res.Content, "  auth:\n    hmac:\n      secret: ${secret:hook-hmac}\n") || res.Trigger == nil {
		t.Fatalf("%s %v", rec.Body, err)
	}
	text = res.Content
	res = editing.FormEditResponse{}
	rec = do(t, s, "POST", "/api/v1/forms/edit", body(`{"field":"with.auth.hmac.timestamp.maxAge","value":"10m"}`))
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || !strings.HasSuffix(res.Content, "      secret: ${secret:hook-hmac}\n      timestamp:\n        maxAge: 10m\n") {
		t.Fatalf("%s %v", rec.Body, err)
	}
	expect(t, do(t, s, "POST", "/api/v1/forms/edit", body(`{"field":"with.auth.hmac.timestamp.maxAge.x","value":"1"}`)), http.StatusBadRequest, "cannot be set")
	expect(t, do(t, s, "POST", "/api/v1/forms/edit", body(`{"field":"with.auth.token.x","value":"1"}`)), http.StatusBadRequest, "cannot be set")
	expect(t, do(t, s, "POST", "/api/v1/forms/edit", body(`{"field":"with.auth","map":[{"key":"hmac","value":[{"key":"a\nb: c","value":"1"}]}]}`)), http.StatusBadRequest, "invalid entry")
}

// GET /schemas/trigger lists the fields under with: of each type (E20a).
func TestTriggerSchemaVariants(t *testing.T) {
	_, s := newProject(t)
	var sc struct {
		Properties map[string]struct {
			Variants map[string]struct {
				Properties map[string]struct {
					Group string `json:"x-runnel-group"`
				} `json:"properties"`
				Required []string `json:"required"`
			} `json:"x-runnel-variants"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(do(t, s, "GET", "/api/v1/schemas/trigger", "").Body.Bytes(), &sc); err != nil {
		t.Fatal(err)
	}
	v := sc.Properties["with"].Variants
	// history for every type since S26c, catchUp and catchUpWithin for cron since S37b.
	if len(v) != 6 || len(v["mail"].Properties) != 12 || v["mail"].Properties["moveTo"].Group != "Mails" || strings.Join(v["mail"].Required, ",") != "connection" || len(v["after"].Properties) != 5 || v["after"].Properties["status"].Group != "When" || len(v["cron"].Properties) != 6 || v["cron"].Properties["catchUp"].Group != "More" || v["cron"].Properties["history"].Group != "More" || v["cron"].Properties["schedule"].Group != "When" || v["http"].Properties["auth"].Group != "Sign-in" ||
		strings.Join(v["http"].Required, ",") != "method,path,auth" {
		t.Fatalf("%+v", v)
	}
	if _, ok := v["interval"].Properties["schedule"]; ok {
		t.Error("schedule offered for interval")
	}
	// The fields of a signature below auth, with their texts (E24a).
	var hmac struct {
		Properties map[string]struct {
			Variants map[string]struct {
				Properties map[string]struct {
					Properties map[string]struct {
						Properties map[string]struct {
							Description string `json:"description"`
							Enum        []string
						} `json:"properties"`
						Required []string `json:"required"`
					} `json:"properties"`
				} `json:"properties"`
			} `json:"x-runnel-variants"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(do(t, s, "GET", "/api/v1/schemas/trigger", "").Body.Bytes(), &hmac); err != nil {
		t.Fatal(err)
	}
	h := hmac.Properties["with"].Variants["http"].Properties["auth"].Properties["hmac"]
	if len(h.Properties) != 8 || h.Properties["header"].Description != "The header with the signature" || strings.Join(h.Properties["algorithm"].Enum, "|") != "sha256|sha512" ||
		strings.Join(h.Required, ",") != "secret,header" {
		t.Errorf("hmac: %+v", h)
	}
}

// The forms of environments and project.yaml (E20b): variables as written, the secrets
// of secretStore: inline only by name, never their values.
func TestEditSettingsForm(t *testing.T) {
	_, s := newProject(t)
	env := "kind: Environment\napiVersion: runnel/v1\nvariables:\n  HOST: db01\n  PORT: 1433\nsecretStore: inline\nsecrets:\n  token: Pa55word\n"
	b, _ := json.Marshal(map[string]any{"path": "environments/prod.environment.yaml", "content": env, "set": map[string]any{"field": "secrets.api", "value": "an0ther"}})
	rec := do(t, s, "POST", "/api/v1/forms/edit", string(b))
	var res editing.FormEditResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || res.Environment == nil || res.Environment.Name != "prod" ||
		res.Environment.Variables["HOST"] != "db01" || strings.Join(res.Environment.SecretNames, ",") != "api,token" || res.Environment.SecretStore != "inline" {
		t.Fatalf("%s %v", rec.Body, err)
	}
	// The values are in the text the editor holds, but not in the fields of the form.
	if form, _ := json.Marshal(res.Environment); strings.Contains(string(form), "Pa55word") || strings.Contains(string(form), "an0ther") {
		t.Errorf("secret value in the form: %s", form)
	}
	b, _ = json.Marshal(map[string]any{"path": "project.yaml", "content": "kind: Project\napiVersion: runnel/v1\nname: demo\n", "set": map[string]any{"field": "defaultEnvironment", "value": "dev"}})
	res = editing.FormEditResponse{}
	if err := json.Unmarshal(do(t, s, "POST", "/api/v1/forms/edit", string(b)).Body.Bytes(), &res); err != nil || res.Project == nil ||
		res.Project.DefaultEnvironment != "dev" || res.Content != "kind: Project\napiVersion: runnel/v1\nname: demo\ndefaultEnvironment: dev\n" {
		t.Fatalf("%+v %v", res, err)
	}
	b, _ = json.Marshal(map[string]any{"path": "environments/prod.environment.yaml", "content": env, "set": map[string]any{"field": "name", "value": "qa"}})
	expect(t, do(t, s, "POST", "/api/v1/forms/edit", string(b)), http.StatusBadRequest, "cannot be set")
	expect(t, do(t, s, "POST", "/api/v1/forms/edit", `{"path":"data/in.csv","content":""}`), http.StatusBadRequest, "only connection, trigger and environment files")
}
