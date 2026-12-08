package triggers

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/secretstore"
)

func project(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	files["project.yaml"] = "kind: Project\napiVersion: runnel/v1\nname: test\n"
	for name, content := range files {
		write(t, dir, name, content)
	}
	return dir
}

const triggerTarget = `kind: Workflow
apiVersion: runnel/v1
parameters:
  - { name: DAYS, type: int, required: true }
  - { name: MODE, enum: [full, delta], default: delta }
actions:
  - { id: start, type: core.start }
`

func trigger(t *testing.T, body string) *model.Trigger {
	t.Helper()
	tr, err := model.ParseTrigger("triggers/t.trigger.yaml", []byte("kind: Trigger\napiVersion: runnel/v1\ntype: cron\nwith: { schedule: \"0 2 * * *\" }\n"+body))
	if err != nil {
		t.Fatal(err)
	}
	return tr
}

func TestCheckTrigger(t *testing.T) {
	dir := project(t, map[string]string{
		"workflows/target.workflow.yaml":    triggerTarget,
		"workflows/broken.workflow.yaml":    "kind: Workflow\n",
		"crm/target.pipeline.yaml":          "kind: Pipeline\napiVersion: runnel/v1\nparameters:\n  - { name: N, required: true }\ntransforms:\n  - { id: rows, type: core.generate-rows, with: { count: 1 } }\n",
		"environments/dev.environment.yaml": "kind: Environment\napiVersion: runnel/v1\n",
	})
	p, err := model.LoadProject(dir)
	if err != nil {
		t.Fatal(err)
	}
	if errs := CheckTrigger(trigger(t, "workflow: target\nenvironment: dev\nparams: { DAYS: 3, MODE: full }\n"), p, blocksOf(t, dir), nil, ""); len(errs) != 0 {
		t.Errorf("valid trigger: %v", errs)
	}
	for _, c := range []struct{ body, want string }{
		{"workflow: missing\n", `triggers/t.trigger.yaml:5:11: unknown workflow "missing"`},
		{"workflow: targt\n", `unknown workflow "targt" (did you mean "target"?)`},
		{"workflow: broken\n", `triggers/t.trigger.yaml:5:11: workflow broken has errors; check it with "runnel validate"`},
		{"pipeline: broken\n", `triggers/t.trigger.yaml:5:11: unknown pipeline "broken" (broken is a workflow)`},
		{"pipeline: target\n", "missing required parameter N of pipeline target"},
		{"workflow: target\n", "missing required parameter DAYS of workflow target"},
		{"workflow: target\nparams: { DAYS: x }\n", `parameter DAYS (int)`},
		{"workflow: target\nparams: { DAYS: 1, MODE: half }\n", `parameter MODE (string)`},
		{"workflow: target\nparams: { DAYS: 1, WEEKS: 2 }\n", "parameter WEEKS is not declared by workflow target (declared: DAYS, MODE)"},
		{"workflow: target\nenvironment: prod\nparams: { DAYS: 1 }\n", `environment "prod" not found (environments: dev)`},
	} {
		errs := CheckTrigger(trigger(t, c.body), p, blocksOf(t, dir), nil, "")
		if len(errs) == 0 || !strings.Contains(errs.Error(), c.want) {
			t.Errorf("%q: got %v, want %q", c.body, errs, c.want)
		}
	}
	if got := TriggerParams(trigger(t, "workflow: x\nparams: { DAYS: 3, MODE: full, ON: true }\n")); got["DAYS"] != "3" || got["MODE"] != "full" || got["ON"] != "true" {
		t.Errorf("params %v", got)
	}
}

// The parameter of a file trigger is declared by the target, with type string for
// mode each and json for mode batch; the trigger sets it, so params must not.
func TestCheckFileTrigger(t *testing.T) {
	dir := project(t, map[string]string{"workflows/target.workflow.yaml": `kind: Workflow
apiVersion: runnel/v1
parameters:
  - { name: FILE, required: true }
  - { name: FILES, type: json }
  - { name: KIND, enum: [a, b] }
actions:
  - { id: start, type: core.start }
`})
	p, err := model.LoadProject(dir)
	if err != nil {
		t.Fatal(err)
	}
	file := func(with, params string) *model.Trigger {
		t.Helper()
		tr, err := model.ParseTrigger("triggers/f.trigger.yaml", []byte("kind: Trigger\napiVersion: runnel/v1\ntype: file\nworkflow: target\n"+params+"with:\n  folder: in\n"+with))
		if err != nil {
			t.Fatal(err)
		}
		return tr
	}
	if errs := CheckTrigger(file("  param: FILE\n", ""), p, blocksOf(t, dir), nil, ""); len(errs) != 0 {
		t.Errorf("each: %v", errs)
	}
	if errs := CheckTrigger(file("  param: FILES\n  mode: batch\n", "params: { FILE: x }\n"), p, blocksOf(t, dir), nil, ""); len(errs) != 0 {
		t.Errorf("batch: %v", errs)
	}
	for _, c := range []struct{ with, params, want string }{
		{"  param: NAME\n", "", "parameter NAME is not declared by workflow target (declared: FILE, FILES, KIND)"},
		{"  param: FILES\n", "params: { FILE: x }\n", "parameter FILES of workflow target has type json; with mode: each it gets the path of a file, so it must have type string"},
		{"  param: FILE\n  mode: batch\n", "", "it gets a JSON list of paths, so it must have type json"},
		{"  param: FILE\n", "params: { FILE: x }\n", "parameter FILE is set by the file trigger (with.param); remove it from params"},
		{"  param: KIND\n", "params: { FILE: x }\n", "allows only some values (enum)"},
		{"  param: FILES\n  mode: batch\n", "", "missing required parameter FILE"},
	} {
		errs := CheckTrigger(file(c.with, c.params), p, blocksOf(t, dir), nil, "")
		if len(errs) == 0 || !strings.Contains(errs.Error(), c.want) {
			t.Errorf("%q %q: got %v, want %q", c.with, c.params, errs, c.want)
		}
	}
}

// An http trigger is checked against its target: placeholders are parameters that are
// not fixed, the token is set; required parameters may come with the request (S38a).
func TestCheckHTTPTrigger(t *testing.T) {
	dir := project(t, map[string]string{"workflows/target.workflow.yaml": triggerTarget})
	p, err := model.LoadProject(dir)
	if err != nil {
		t.Fatal(err)
	}
	http := func(path, auth, params string) *model.Trigger {
		t.Helper()
		tr, err := model.ParseTrigger("triggers/h.trigger.yaml", []byte("kind: Trigger\napiVersion: runnel/v1\ntype: http\nworkflow: target\n"+
			params+"with:\n  method: GET\n  path: "+path+"\n  auth: "+auth+"\n"))
		if err != nil {
			t.Fatal(err)
		}
		return tr
	}
	t.Setenv("RUNNEL_TEST_TOKEN", strings.Repeat("x", MinTokenLength))
	local := secretstore.Fixed(&secretstore.Store{Dir: t.TempDir()}) // an empty local secret store
	if errs := CheckTrigger(http("/days/{DAYS}", `{ token: "${env:RUNNEL_TEST_TOKEN}" }`, "params: { MODE: full }\n"), p, blocksOf(t, dir), nil, ""); len(errs) != 0 {
		t.Errorf("valid: %v", errs)
	}
	// A short token can be guessed: a warning, the trigger stays usable (threat model, B2).
	t.Setenv("RUNNEL_TEST_TOKEN", strings.Repeat("x", MinTokenLength-1))
	errs := CheckTrigger(http("/days/{DAYS}", `{ token: "${env:RUNNEL_TEST_TOKEN}" }`, "params: { MODE: full }\n"), p, blocksOf(t, dir), nil, "")
	if len(errs) != 1 || errs.HasErrors() || !strings.Contains(errs.Error(), "h.trigger.yaml:9:18: warning: the token has fewer than 32 characters") ||
		strings.Contains(errs.Error(), strings.Repeat("x", 8)) {
		t.Errorf("short token: %v", errs)
	}
	t.Setenv("RUNNEL_TEST_TOKEN", strings.Repeat("x", MinTokenLength))
	if errs := CheckTrigger(http("/run", "none", ""), p, blocksOf(t, dir), nil, ""); len(errs) != 0 {
		t.Errorf("DAYS may come with the request: %v", errs)
	}
	for _, c := range []struct{ path, auth, params, want string }{
		{"/x/{WEEKS}", "none", "", "placeholder {WEEKS} is not a parameter of workflow target (declared: DAYS, MODE)"},
		{"/x/{MODE}", "none", "params: { MODE: full }\n", "placeholder {MODE} is also set under params"},
		{"/x", "none", "params: { MODE: half }\n", "parameter MODE (string) of workflow target"},
		{"/x", "none", "params: { YEARS: 1 }\n", "parameter YEARS is not declared"},
		{"/x", `{ token: "${env:RUNNEL_TEST_UNSET}" }`, "", "environment variable RUNNEL_TEST_UNSET with the token is not set"},
		// Without secretStore, ${secret:…} reads from the local store (S39d).
		{"/x", `{ token: "${secret:import-token}" }`, "", `secret "import-token" is not set in the local secret store of this project`},
		{"/x", `{ token: "${secret:env/RUNNEL_TEST_UNSET}" }`, "", "environment variable RUNNEL_TEST_UNSET is not set (secret store env)"},
	} {
		errs := CheckTrigger(http(c.path, c.auth, c.params), p, blocksOf(t, dir), local, "")
		if len(errs) == 0 || !strings.Contains(errs.Error(), c.want) {
			t.Errorf("%s %s: got %v, want %q", c.path, c.params, errs, c.want)
		}
	}
}

// secretToken is long enough for no warning (MinTokenLength).
const secretToken = "t0ken-from-secret-0123456789abcdef"

// The token of an http trigger as a secret (ADR 0022): read from the default store of
// the trigger's environment, and compared like a token from an environment variable.
func TestHTTPTriggerSecretToken(t *testing.T) {
	dir := project(t, map[string]string{
		"workflows/target.workflow.yaml":     triggerTarget,
		"environments/prod.environment.yaml": "kind: Environment\napiVersion: runnel/v1\nsecretStore: env\n",
	})
	p, err := model.LoadProject(dir)
	if err != nil {
		t.Fatal(err)
	}
	tr, err := model.ParseTrigger("triggers/h.trigger.yaml", []byte("kind: Trigger\napiVersion: runnel/v1\ntype: http\nworkflow: target\n"+
		"environment: prod\nwith:\n  method: GET\n  path: /days/{DAYS}\n  auth: { token: \"${secret:RUNNEL_TEST_TOKEN}\" }\n"))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("RUNNEL_TEST_TOKEN", secretToken)
	if errs := CheckTrigger(tr, p, blocksOf(t, dir), nil, ""); len(errs) != 0 {
		t.Fatalf("valid: %v", errs)
	}
	for header, want := range map[string]bool{"Bearer " + secretToken: true, "Bearer wrong": false, "": false} {
		r := httptest.NewRequest(http.MethodGet, "/days/3", nil)
		r.Header.Set("Authorization", header)
		if got := authorized(tr, r); got != want {
			t.Errorf("authorized(%q) = %v", header, got)
		}
	}
}

// blocksOf returns the building blocks of the project in dir.
func blocksOf(t *testing.T, dir string) *model.Blocks {
	t.Helper()
	b, err := model.ScanProject(dir)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
