package yamledit

import (
	"slices"
	"strings"
	"testing"

	"github.com/runnelhq/runnel/internal/model"
)

const connText = `# The ERP database.
kind: Connection
apiVersion: runnel/v1
type: sqlserver
with:
  host: ${ERP_HOST}   # from the environment
  database: ERP
  password: ${secret:erp-pw}
`

func TestEditFileConnection(t *testing.T) {
	cases := []struct {
		f    FileField
		want string
	}{
		{FileField{Field: "with.host", Value: "db01"}, "  host: db01   # from the environment\n"},
		{FileField{Field: "with.port", Value: "1433"}, "  password: ${secret:erp-pw}\n  port: \"1433\"\n"},
		{FileField{Field: "with.encrypt", Value: false}, "  encrypt: false\n"},
		{FileField{Field: "with.password", Value: nil}, "  database: ERP\n"},
		{FileField{Field: "description", Value: "ERP, read only"}, "apiVersion: runnel/v1\ndescription: ERP, read only\ntype: sqlserver\n"},
		{FileField{Field: "type", Value: "postgres"}, "type: postgres\n"},
		{FileField{Field: "with.headers", Map: []KeyValue{{Key: "Accept", Value: "application/json"}}}, "  headers:\n    Accept: application/json\n"},
	}
	for _, c := range cases {
		out, _, err := EditFile(model.KindConnection, "connections/erp.connection.yaml", []byte(connText), c.f)
		if err != nil {
			t.Fatalf("%+v: %v", c.f, err)
		}
		if !strings.Contains(string(out), c.want) || !strings.HasPrefix(string(out), "# The ERP database.\n") {
			t.Errorf("%+v:\n%s\nwant containing %q", c.f, out, c.want)
		}
		if c.f.Field == "with.password" && strings.Contains(string(out), "password") {
			t.Errorf("not removed:\n%s", out)
		}
	}
}

func TestEditFileNewWithAndCRLF(t *testing.T) {
	text := strings.ReplaceAll("kind: Connection\napiVersion: runnel/v1\ntype: http\n", "\n", "\r\n")
	out, _, err := EditFile(model.KindConnection, "connections/api.connection.yaml", []byte(text), FileField{Field: "with.baseUrl", Value: "https://h/"})
	if err != nil || string(out) != text+"with:\r\n  baseUrl: https://h/\r\n" {
		t.Fatalf("%q %v", out, err)
	}
}

func TestEditFileRefusals(t *testing.T) {
	for _, c := range []struct {
		f    FileField
		want string
	}{
		{FileField{Field: "name", Value: "x"}, "cannot be set"},
		{FileField{Field: "target", Value: "x"}, "cannot be set"},
		{FileField{Field: "with.a b", Value: "x"}, "cannot be set"},
		{FileField{Field: "type", Value: nil}, "cannot be removed"},
		{FileField{Field: "kind.x", Value: "x"}, "cannot be set"},
	} {
		if _, _, err := EditFile(model.KindConnection, "connections/erp.connection.yaml", []byte(connText), c.f); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%+v: %v", c.f, err)
		}
	}
	if _, _, err := EditFile(model.KindConnection, "connections/erp.connection.yaml", []byte("with: {host: a}\ndescription: x\n"), FileField{Field: "with.host", Value: "b"}); err == nil || !strings.Contains(err.Error(), "flow style") {
		t.Errorf("flow style: %v", err)
	}
	if _, _, err := EditFile(model.KindConnection, "connections/erp.connection.yaml", []byte("kind: [\n"), FileField{Field: "description", Value: "b"}); err == nil {
		t.Error("broken YAML accepted")
	}
}

const triggerText = `# Imports every night.
kind: Trigger
apiVersion: runnel/v1
type: cron
workflow: import
with:
  schedule: "0 2 * * 1-5"   # weekdays
  timezone: Europe/Berlin
  overlap: skip
`

// The form of a trigger (E20a): fields of the trigger in their place, a new type removes
// the fields under with: it does not use.
func TestEditFileTrigger(t *testing.T) {
	cases := []struct {
		f       FileField
		want    string
		removed []string
	}{
		{FileField{Field: "environment", Value: "prod"}, "workflow: import\nenvironment: prod\nwith:\n", nil},
		{FileField{Field: "enabled", Value: false}, "workflow: import\nenabled: false\nwith:\n", nil},
		{FileField{Field: "params.DAY", Value: "{{ today() }}"}, "workflow: import\nparams:\n  DAY: \"{{ today() }}\"\nwith:\n", nil},
		{FileField{Field: "description", Value: "Nightly import"}, "apiVersion: runnel/v1\ndescription: Nightly import\ntype: cron\n", nil},
		{FileField{Field: "with.schedule", Value: "0 3 * * *"}, "  schedule: 0 3 * * *   # weekdays\n", nil},
		{FileField{Field: "type", Value: "interval"}, "type: interval\nworkflow: import\nwith:\n  overlap: skip\n", []string{"schedule", "timezone"}},
		{FileField{Field: "type", Value: "http"}, "type: http\nworkflow: import\n", []string{"schedule", "timezone", "overlap"}},
		{FileField{Field: "with.auth", Map: []KeyValue{{Key: "token", Value: "${secret:hook}"}}}, "  auth:\n    token: ${secret:hook}\n", nil},
		// What the trigger starts, by name (ADR 0032): one of workflow and pipeline.
		{FileField{Field: "workflow", Value: "export"}, "type: cron\nworkflow: export\nwith:\n", nil},
		{FileField{Field: "pipeline", Value: "count"}, "type: cron\npipeline: count\nwith:\n", nil},
	}
	for _, c := range cases {
		out, removed, err := EditFile(model.KindTrigger, "triggers/nightly.trigger.yaml", []byte(triggerText), c.f)
		if err != nil {
			t.Fatalf("%+v: %v", c.f, err)
		}
		if !strings.Contains(string(out), c.want) || !strings.HasPrefix(string(out), "# Imports every night.\n") || !slices.Equal(removed, c.removed) {
			t.Errorf("%+v:\n%s\nwant containing %q, removed %v (got %v)", c.f, out, c.want, c.removed, removed)
		}
		if c.f.Value == "http" && strings.Contains(string(out), "with:") {
			t.Errorf("empty with: left:\n%s", out)
		}
	}
	for _, f := range []FileField{{Field: "target", Value: "x"}, {Field: "workflow", Value: nil}, {Field: "pipeline", Value: nil},
		{Field: "params", Value: "x"}, {Field: "name", Value: "x"}, {Field: "kind", Value: "x"}} {
		if _, _, err := EditFile(model.KindTrigger, "triggers/nightly.trigger.yaml", []byte(triggerText), f); err == nil {
			t.Errorf("%+v accepted", f)
		}
	}
	// Setting one of workflow and pipeline removes the other and target of the files before.
	old := strings.Replace(triggerText, "workflow: import", "target: workflows/import.workflow.yaml # old\npipeline: x", 1)
	out, _, err := EditFile(model.KindTrigger, "triggers/nightly.trigger.yaml", []byte(old), FileField{Field: "workflow", Value: "import"})
	if err != nil || !strings.Contains(string(out), "type: cron\nworkflow: import\nwith:\n") || strings.Contains(string(out), "target") || strings.Contains(string(out), "pipeline") {
		t.Errorf("old target: %v\n%s", err, out)
	}
	if _, err := model.ParseTrigger("triggers/nightly.trigger.yaml", out); err != nil {
		t.Errorf("result: %v", err)
	}
}

// An after trigger (S74d): the states as a list of texts, the run it waits for as one of
// with.workflow and with.pipeline.
func TestEditFileAfterTrigger(t *testing.T) {
	text := "kind: Trigger\napiVersion: runnel/v1\ntype: after\nworkflow: report\nwith:\n  workflow: import # waits\n  status:\n    - failed\n  overlap: skip\n"
	cases := []struct {
		f    FileField
		want string
	}{
		{FileField{Field: "with.status", Value: []any{"succeeded", "failed"}}, "  workflow: import # waits\n  status: [succeeded, failed]\n  overlap: skip\n"},
		{FileField{Field: "with.status", Value: nil}, "  workflow: import # waits\n  overlap: skip\n"},
		{FileField{Field: "with.pipeline", Value: "count"}, "with:\n  status:\n    - failed\n  overlap: skip\n  pipeline: count\n"},
		{FileField{Field: "with.workflow", Value: "export"}, "with:\n  workflow: export # waits\n  status:\n"},
	}
	for _, c := range cases {
		out, _, err := EditFile(model.KindTrigger, "triggers/report.trigger.yaml", []byte(text), c.f)
		if err != nil {
			t.Fatalf("%+v: %v", c.f, err)
		}
		if !strings.Contains(string(out), c.want) {
			t.Errorf("%+v:\n%s\nwant containing %q", c.f, out, c.want)
		}
		if _, err := model.ParseTrigger("triggers/report.trigger.yaml", out); err != nil {
			t.Errorf("%+v: result: %v", c.f, err)
		}
	}
	// Setting the pipeline when the workflow is the only field under with: keeps with:.
	out, _, err := EditFile(model.KindTrigger, "triggers/report.trigger.yaml", []byte("kind: Trigger\napiVersion: runnel/v1\ntype: after\nworkflow: report\nwith:\n  workflow: import\n"), FileField{Field: "with.pipeline", Value: "count"})
	if err != nil || !strings.HasSuffix(string(out), "with:\n  pipeline: count\n") {
		t.Errorf("only field: %v\n%s", err, out)
	}
	for _, v := range []any{[]any{1}, []any{map[string]any{}}} {
		if _, _, err := EditFile(model.KindTrigger, "triggers/report.trigger.yaml", []byte(text), FileField{Field: "with.status", Value: v}); err == nil || !strings.Contains(err.Error(), "unsupported value") {
			t.Errorf("%v: %v", v, err)
		}
	}
}

// The forms of environments and project.yaml (E20b): variables and secrets by name, the
// fields of the project; the name of an environment stays.
func TestEditFileEnvironmentAndProject(t *testing.T) {
	env := "kind: Environment\napiVersion: runnel/v1\nvariables:\n  ERP_HOST: db01   # the server\nsecretStore: inline\nsecrets:\n  token: abc\n"
	for _, c := range []struct {
		f    FileField
		want string
	}{
		{FileField{Field: "variables.ERP_HOST", Value: "db02"}, "  ERP_HOST: db02   # the server\n"},
		{FileField{Field: "variables.INBOX", Value: `\\fs01\in`}, "  ERP_HOST: db01   # the server\n  INBOX: \\\\fs01\\in\n"},
		{FileField{Field: "variables.ERP_HOST", Value: nil}, "apiVersion: runnel/v1\nsecretStore: inline\n"},
		{FileField{Field: "description", Value: "Production"}, "apiVersion: runnel/v1\ndescription: Production\nvariables:\n"},
		{FileField{Field: "secretStore", Value: "env"}, "secretStore: env\n"},
		{FileField{Field: "secrets.api", Value: "s3cret"}, "  token: abc\n  api: s3cret\n"},
	} {
		out, _, err := EditFile(model.KindEnvironment, "environments/prod.environment.yaml", []byte(env), c.f)
		if err != nil || !strings.Contains(string(out), c.want) {
			t.Errorf("%+v: %v\n%s\nwant containing %q", c.f, err, out, c.want)
		}
	}
	if _, _, err := EditFile(model.KindEnvironment, "environments/prod.environment.yaml", []byte(env), FileField{Field: "name", Value: "qa"}); err == nil {
		t.Error("name of an environment set")
	}
	proj := "kind: Project\napiVersion: runnel/v1\nname: orders\nvariables:\n  BASE: C:\\data\n"
	for _, c := range []struct {
		f    FileField
		want string
	}{
		{FileField{Field: "name", Value: "shop"}, "name: shop\n"},
		{FileField{Field: "defaultEnvironment", Value: "dev"}, "name: orders\ndefaultEnvironment: dev\nvariables:\n"},
		{FileField{Field: "settings.maxConcurrentRuns", Value: 4}, "  BASE: C:\\data\nsettings:\n  maxConcurrentRuns: 4\n"},
		{FileField{Field: "settings.defaultJoin", Value: "first"}, "settings:\n  defaultJoin: first\n"},
		// The run history as a mapping from the form, numbers from JSON (S26e1).
		{FileField{Field: "settings.history", Map: []KeyValue{{Key: "cli", Value: "errors"}, {Key: "keepDays", Value: float64(7)}}},
			"settings:\n  history:\n    cli: errors\n    keepDays: 7\n"},
	} {
		out, _, err := EditFile(model.KindProject, "project.yaml", []byte(proj), c.f)
		if err != nil || !strings.Contains(string(out), c.want) {
			t.Errorf("%+v: %v\n%s\nwant containing %q", c.f, err, out, c.want)
		}
	}
	if _, _, err := EditFile(model.KindProject, "project.yaml", []byte(proj), FileField{Field: "name", Value: nil}); err == nil {
		t.Error("name of the project removed")
	}
}

const signedText = `kind: Trigger
apiVersion: runnel/v1
type: http
workflow: pay
with:
  method: POST
  path: /hooks/stripe
  auth:
    hmac:
      secret: ${secret:stripe-signing}   # from the dashboard
      header: Stripe-Signature
      key: v1
      payload: "{timestamp}.{body}"
      timestamp:
        key: t
  response: accepted
`

// The fields of a signature (E24a): each one changes its line, deeper fields go into
// their mapping, a new variant replaces the whole auth block.
func TestEditFileHMAC(t *testing.T) {
	cases := []struct {
		f         FileField
		want, not string
	}{
		{FileField{Field: "with.auth.hmac.header", Value: "X-Signature"}, "      header: X-Signature\n      key: v1\n", "Stripe-Signature"},
		{FileField{Field: "with.auth.hmac.secret", Value: "${secret:other}"}, "      secret: ${secret:other}   # from the dashboard\n", "stripe-signing"},
		{FileField{Field: "with.auth.hmac.encoding", Value: "base64"}, "        key: t\n      encoding: base64\n  response: accepted\n", ""},
		{FileField{Field: "with.auth.hmac.key", Value: nil}, "      header: Stripe-Signature\n      payload:", "key: v1"},
		{FileField{Field: "with.auth.hmac.timestamp.maxAge", Value: "10m"}, "        key: t\n        maxAge: 10m\n  response: accepted\n", ""},
		{FileField{Field: "with.auth.hmac.timestamp.key", Value: nil}, "      payload: \"{timestamp}.{body}\"\n  response: accepted\n", "timestamp:"},
		{FileField{Field: "with.auth.hmac.timestamp", Value: nil}, "      payload: \"{timestamp}.{body}\"\n  response: accepted\n", "key: t"},
		{FileField{Field: "with.auth.hmac.timestamp", Map: []KeyValue{{Key: "header", Value: ""}}}, "      timestamp:\n        header: \"\"\n  response: accepted\n", "key: t\n"},
		{FileField{Field: "with.auth", Map: []KeyValue{{Key: "token", Value: "${secret:stripe-token}"}}}, "  auth:\n    token: ${secret:stripe-token}\n  response: accepted\n", "hmac"},
		{FileField{Field: "with.auth", Value: "none"}, "  auth: none\n  response: accepted\n", "hmac"},
	}
	for _, c := range cases {
		out, _, err := EditFile(model.KindTrigger, "triggers/stripe.trigger.yaml", []byte(signedText), c.f)
		if err != nil {
			t.Fatalf("%+v: %v", c.f, err)
		}
		if !strings.Contains(string(out), c.want) || c.not != "" && strings.Contains(string(out), c.not) {
			t.Errorf("%+v:\n%s\nwant containing %q, not %q", c.f, out, c.want, c.not)
		}
	}

	// From a token to a signature: the whole block, the mapping in the mapping as JSON sends it.
	hook := strings.Replace(triggerText, "type: cron", "type: http", 1) + "  auth:\n    token: ${secret:nightly-token}   # old\n"
	set := FileField{Field: "with.auth", Map: []KeyValue{{Key: "hmac", Value: []any{map[string]any{"key": "secret", "value": "${secret:nightly-hmac}"}}}}}
	out, _, err := EditFile(model.KindTrigger, "triggers/nightly.trigger.yaml", []byte(hook), set)
	if want := "  overlap: skip\n  auth:\n    hmac:\n      secret: ${secret:nightly-hmac}\n"; err != nil || !strings.HasSuffix(string(out), want) {
		t.Fatalf("%v:\n%s\nwant ending with %q", err, out, want)
	}
	// A field of hmac where there is none yet (auth: none) and the time where there is none.
	out, _, err = EditFile(model.KindTrigger, "triggers/nightly.trigger.yaml", []byte(strings.Replace(hook, "  auth:\n    token: ${secret:nightly-token}   # old\n", "  auth: none\n", 1)),
		FileField{Field: "with.auth.hmac.timestamp.header", Value: "X-Time"})
	if want := "  auth:\n    hmac:\n      timestamp:\n        header: X-Time\n"; err != nil || !strings.HasSuffix(string(out), want) {
		t.Fatalf("%v:\n%s\nwant ending with %q", err, out, want)
	}
	out, _, err = EditFile(model.KindTrigger, "triggers/stripe.trigger.yaml", []byte(strings.Replace(signedText, "      timestamp:\n        key: t\n", "", 1)),
		FileField{Field: "with.auth.hmac.timestamp.header", Value: "X-Time"})
	if want := "      payload: \"{timestamp}.{body}\"\n      timestamp:\n        header: X-Time\n  response: accepted\n"; err != nil || !strings.Contains(string(out), want) {
		t.Fatalf("%v:\n%s\nwant containing %q", err, out, want)
	}
	// CRLF stays.
	out, _, err = EditFile(model.KindTrigger, "triggers/stripe.trigger.yaml", []byte(strings.ReplaceAll(signedText, "\n", "\r\n")), FileField{Field: "with.auth.hmac.prefix", Value: "v0="})
	if err != nil || !strings.Contains(string(out), "        key: t\r\n      prefix: v0=\r\n  response: accepted\r\n") {
		t.Fatalf("%v:\n%q", err, out)
	}
}

// Only the fields of hmac, nothing deeper or else under with.auth (E24a).
func TestEditFileHMACRefusals(t *testing.T) {
	for _, c := range []struct {
		kind string
		f    FileField
		want string
	}{
		{model.KindTrigger, FileField{Field: "with.auth.token", Value: "x"}, "cannot be set"},
		{model.KindTrigger, FileField{Field: "with.auth.hmac.preset", Value: "github"}, "cannot be set"},
		{model.KindTrigger, FileField{Field: "with.auth.hmac.timestamp.when", Value: "x"}, "cannot be set"},
		{model.KindTrigger, FileField{Field: "with.auth.hmac.timestamp.maxAge.x", Value: "x"}, "cannot be set"},
		{model.KindTrigger, FileField{Field: "with.auth.hmac", Value: "x"}, "cannot be set"},
		{model.KindTrigger, FileField{Field: "with.method.hmac.header", Value: "x"}, "cannot be set"},
		{model.KindTrigger, FileField{Field: "params.auth.hmac.header", Value: "x"}, "cannot be set"},
		{model.KindConnection, FileField{Field: "with.auth.hmac.header", Value: "x"}, "cannot be set"},
		{model.KindTrigger, FileField{Field: "with.auth", Map: []KeyValue{{Key: "hmac", Value: []any{map[string]any{"key": "a b", "value": "x"}}}}}, "invalid entry"},
		{model.KindTrigger, FileField{Field: "with.auth", Map: []KeyValue{{Key: "hmac", Value: []any{"secret"}}}}, "invalid entry"},
		{model.KindTrigger, FileField{Field: "with.auth", Map: []KeyValue{{Key: "hmac", Value: []any{map[string]any{"key": "secret"}}}}}, "invalid entry"},
	} {
		if _, _, err := EditFile(c.kind, "triggers/stripe.trigger.yaml", []byte(signedText), c.f); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%+v: %v", c.f, err)
		}
	}
	flow := "kind: Trigger\napiVersion: runnel/v1\ntype: http\nworkflow: w\nwith:\n  method: POST\n  path: /s\n" +
		"  auth:\n    hmac: { secret: \"${secret:x}\", header: X }\n"
	if _, _, err := EditFile(model.KindTrigger, "triggers/stripe.trigger.yaml", []byte(flow), FileField{Field: "with.auth.hmac.header", Value: "Y"}); err == nil || !strings.Contains(err.Error(), "flow style") {
		t.Errorf("flow style: %v", err)
	}
}

// The form of a mail trigger (S102b): the fields of retry one by one, after without the
// moveTo that belongs to move, and a type that leaves the folder of the project behind.
func TestEditFileMailTrigger(t *testing.T) {
	head := "kind: Trigger\napiVersion: runnel/v1\ntype: mail\nworkflow: a\nwith:\n"
	text := head + "  connection: box\n  folder: INBOX/In # new ones\n  moveTo: Done\n  retry:\n    attempts: 2 # twice\n    backoff: 1m\n"
	cases := []struct {
		text    string
		f       FileField
		want    string
		removed []string
	}{
		{text, FileField{Field: "with.retry.attempts", Value: 5}, "    attempts: 5 # twice\n    backoff: 1m\n", nil},
		{text, FileField{Field: "with.retry.backoff"}, "  retry:\n    attempts: 2 # twice\n", nil},
		{text, FileField{Field: "with.retry.strategy", Value: "exponential"}, "    backoff: 1m\n    strategy: exponential\n", nil},
		{head + "  connection: box\n", FileField{Field: "with.retry.attempts", Value: 2}, "  connection: box\n  retry:\n    attempts: 2\n", nil},
		{head + "  retry:\n    attempts: 2\n  connection: box\n", FileField{Field: "with.retry.attempts"}, "with:\n  connection: box\n", nil},
		{text, FileField{Field: "with.after", Value: "read"}, "  folder: INBOX/In # new ones\n  retry:\n    attempts: 2 # twice\n    backoff: 1m\n  after: read\n", nil},
		{head + "  after: move\n  moveTo: Done\n", FileField{Field: "with.after", Value: "read"}, "with:\n  after: read\n", nil},
		{text, FileField{Field: "with.after", Value: "move"}, "  moveTo: Done\n", nil},
		{head + "  folder: INBOX\n  interval: 1m\n", FileField{Field: "type", Value: "file"}, "with:\n  interval: 1m\n", []string{"folder"}},
		{strings.Replace(head, "mail", "file", 1) + "  folder: inbox\n  pattern: x\n  overlap: skip\n", FileField{Field: "type", Value: "mail"}, "with:\n  overlap: skip\n", []string{"folder", "pattern"}},
	}
	for _, c := range cases {
		out, removed, err := EditFile(model.KindTrigger, "triggers/a.trigger.yaml", []byte(c.text), c.f)
		if err != nil || !strings.HasSuffix(string(out), c.want) && c.f.Value != "move" || !strings.Contains(string(out), c.want) || !slices.Equal(removed, c.removed) {
			t.Errorf("%+v: %v, removed %v\n%s\nwant %q", c.f, err, removed, out, c.want)
		}
	}
	if _, _, err := EditFile(model.KindTrigger, "triggers/a.trigger.yaml", []byte(head+"  retry: { attempts: 2 }\n"), FileField{Field: "with.retry.attempts", Value: 3}); err == nil || !strings.Contains(err.Error(), "flow style") {
		t.Errorf("flow style: %v", err)
	}
	for _, f := range []string{"with.retry.x", "with.retry.attempts.x", "with.moveTo.x"} {
		if _, _, err := EditFile(model.KindTrigger, "triggers/a.trigger.yaml", []byte(text), FileField{Field: f, Value: "1"}); err == nil {
			t.Errorf("%s accepted", f)
		}
	}
}
