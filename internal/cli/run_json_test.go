package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/runnelhq/runnel/internal/runs"
)

// runJSON runs "runnel run --json" and decodes stdout, which must be one JSON object.
func runJSON(t *testing.T, args ...string) (code int, res map[string]any, errOut string) {
	t.Helper()
	code, out, errOut := run(t, append([]string{"run", "--json"}, args...)...)
	dec := json.NewDecoder(strings.NewReader(out))
	if err := dec.Decode(&res); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, out)
	}
	if dec.More() {
		t.Fatalf("stdout holds more than one JSON value:\n%s", out)
	}
	return code, res, errOut
}

func TestRunJSONWorkflow(t *testing.T) {
	chdirRepoRoot(t)
	code, out, errOut := run(t, "run", "--json", "--param", "GREETING=Moin", "examples/hello/workflows/hello.workflow.yaml")
	if code != 0 {
		t.Fatalf("exit code %d, stderr:\n%s", code, errOut)
	}
	var d runs.Detail
	if err := json.Unmarshal([]byte(out), &d); err != nil {
		t.Fatalf("stdout is not a run: %v\n%s", err, out)
	}
	if d.ID == "" || d.Path != "workflows/hello.workflow.yaml" || d.Kind != "workflow" || d.Name != "hello" || d.Status != "succeeded" ||
		d.Trigger != "cli" || d.Environment != "dev" || d.FinishedAt == nil || d.Params["GREETING"] != "Moin" {
		t.Errorf("run %+v", d.Run)
	}
	if got := d.Outputs["MESSAGE"]; got != "Moin, World!" {
		t.Errorf("output MESSAGE %v", got)
	}
	if len(d.Actions) == 0 || len(d.Log) == 0 {
		t.Errorf("actions %d, log %d", len(d.Actions), len(d.Log))
	}
	// The log goes to stderr, in the format of --log-format.
	if !strings.Contains(errOut, `workflow "hello" started`) || !strings.Contains(errOut, `output MESSAGE = "Moin, World!"`) {
		t.Errorf("stderr:\n%s", errOut)
	}
	_, _, errOut = run(t, "run", "--json", "--log-format", "json", "examples/hello/workflows/hello.workflow.yaml")
	if !strings.Contains(errOut, `"msg":"workflow \"hello\" started (environment dev), run `) {
		t.Errorf("stderr with --log-format json:\n%s", errOut)
	}
}

func TestRunJSONPipeline(t *testing.T) {
	chdirRepoRoot(t)
	code, res, errOut := runJSON(t, "--param", "ROWS=100", "examples/pipelines/pipelines/numbers.pipeline.yaml")
	if code != 0 || res["status"] != "succeeded" || res["kind"] != "pipeline" {
		t.Fatalf("exit code %d, result %v, stderr:\n%s", code, res, errOut)
	}
	counts := map[string]any{}
	for _, a := range res["actions"].([]any) {
		a := a.(map[string]any)
		counts[a["id"].(string)] = a["counts"]
	}
	if c, ok := counts["numbers"].(map[string]any); !ok || c["written"] != float64(100) {
		t.Errorf("counts of numbers: %v", counts["numbers"])
	}
	if !strings.Contains(errOut, "[numbers] read 0, written 100 in ") {
		t.Errorf("stderr:\n%s", errOut)
	}
}

func TestRunJSONFailed(t *testing.T) {
	file := writeWorkflow(t, `
actions:
  - { id: start, type: core.start }
  - { id: check, type: core.wait, with: { duration: "${WAIT}" } }
links:
  - { from: start, to: check }
`)
	code, res, _ := runJSON(t, "--param", "WAIT=later", file)
	if code != exitRunFailed || res["status"] != "failed" || !strings.Contains(res["error"].(string), `invalid duration "later"`) {
		t.Fatalf("exit code %d, result %v", code, res)
	}
	var check map[string]any
	for _, a := range res["actions"].([]any) {
		if a := a.(map[string]any); a["id"] == "check" {
			check = a
		}
	}
	if check["status"] != "failed" || !strings.Contains(check["error"].(string), "invalid duration") {
		t.Errorf("action check: %v", check)
	}
}

func TestRunJSONNotStarted(t *testing.T) {
	chdirRepoRoot(t)
	code, res, errOut := runJSON(t, "examples/broken/graph.workflow.yaml")
	if code != exitNotRun || res["status"] != statusNotStarted || res["kind"] != "workflow" || res["path"] != "examples/broken/graph.workflow.yaml" {
		t.Fatalf("exit code %d, result %v", code, res)
	}
	problems, _ := res["problems"].([]any)
	found := false
	for _, p := range problems {
		p := p.(map[string]any)
		if strings.Contains(p["message"].(string), `unknown action "imprt"`) {
			found = p["severity"] == "error" && p["file"] == "examples/broken/graph.workflow.yaml" && p["line"].(float64) > 0
		}
	}
	if !found || !strings.HasPrefix(res["error"].(string), "the file has ") {
		t.Errorf("result %v", res)
	}
	// The problems are still printed for people.
	if !strings.Contains(errOut, `unknown action "imprt"`) {
		t.Errorf("stderr:\n%s", errOut)
	}

	for _, tt := range []struct {
		name string
		args []string
		kind string
		want string
	}{
		{"invalid pipeline", []string{"examples/broken/cycle.pipeline.yaml"}, "pipeline", "the file has "},
		{"missing parameter", []string{writeWorkflow(t, "parameters:\n  - { name: TARGET, required: true }\nactions:\n  - { id: start, type: core.start }\n")},
			"workflow", "missing required parameter(s) [TARGET] (set with --param NAME=VALUE)"},
		{"invalid flag value", []string{"--param", "no-equals", "examples/hello/workflows/hello.workflow.yaml"}, "workflow", `invalid --param "no-equals"`},
		{"missing file", []string{"does-not-exist.workflow.yaml"}, "workflow", "does-not-exist.workflow.yaml"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			code, res, _ := runJSON(t, tt.args...)
			if code != exitNotRun || res["status"] != statusNotStarted || res["kind"] != tt.kind || !strings.Contains(res["error"].(string), tt.want) {
				t.Errorf("exit code %d, result %v", code, res)
			}
		})
	}
}

func TestRunJSONLargeOutputs(t *testing.T) {
	file := writeWorkflow(t, `
outputs:
  - { name: A, value: "${A}" }
actions:
  - { id: start, type: core.start }
`)
	big := strings.Repeat("x", 600_000)
	code, res, _ := runJSON(t, "--history", "none", "--param", "A="+big, "--param", "B="+big, file)
	errText, _ := res["error"].(string)
	if code != 0 || res["status"] != "succeeded" || res["outputs"] != nil || res["params"] != nil ||
		!strings.Contains(errText, "outputs and parameters not shown: more than") {
		t.Errorf("exit code %d, status %v, outputs kept %v, error %q", code, res["status"], res["outputs"] != nil, errText)
	}
}

func TestRunParamsFile(t *testing.T) {
	file := writeWorkflow(t, `
parameters:
  - { name: A }
  - { name: B, type: int }
  - { name: C, type: json }
outputs:
  - { name: A, value: "${A}" }
  - { name: B, value: "${B}" }
  - { name: C, value: "${C}" }
actions:
  - { id: start, type: core.start }
`)
	dir := t.TempDir()
	write := func(name, content string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	for _, tt := range []struct {
		name, file string
		args       []string
		want       map[string]any
	}{
		{"json", write("p.json", `{"A": "from file", "B": 7, "C": {"x": [1, 2]}}`), nil,
			map[string]any{"A": "from file", "B": "7", "C": `{"x":[1,2]}`}},
		{"yaml", write("p.yaml", "# values\nA: \"0042\"\nB: 0012\nC: [a, b]\n"), nil,
			map[string]any{"A": "0042", "B": "0012", "C": `["a","b"]`}},
		{"--param wins", write("q.json", `{"A": "file", "B": 1, "C": "{}"}`), []string{"--param", "A=flag"},
			map[string]any{"A": "flag", "B": "1", "C": "{}"}},
		{"utf-8 bom", write("bom.json", "\xef\xbb\xbf{\"A\": \"ä\", \"B\": 2, \"C\": \"[]\"}"), nil,
			map[string]any{"A": "ä", "B": "2", "C": "[]"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			args := append([]string{"--history", "none", "--params-file", tt.file}, tt.args...)
			code, res, errOut := runJSON(t, append(args, file)...)
			if code != 0 {
				t.Fatalf("exit code %d, result %v, stderr:\n%s", code, res, errOut)
			}
			params, _ := res["params"].(map[string]any)
			for k, v := range tt.want {
				if params[k] != v {
					t.Errorf("param %s = %#v, want %#v", k, params[k], v)
				}
			}
		})
	}
}

func TestRunParamsFileRejected(t *testing.T) {
	file := writeWorkflow(t, "actions:\n  - { id: start, type: core.start }\n")
	dir := t.TempDir()
	big := filepath.Join(dir, "big.json")
	if err := os.WriteFile(big, []byte(`{"A": "`+strings.Repeat("x", maxParamsFile)+`"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct{ name, content, want string }{
		{"list", "[1, 2]", "expected an object"},
		{"text", "just text", "expected an object"},
		{"invalid name", `{"A-B": 1}`, `invalid parameter name "A-B"`},
		{"null", `{"A": null}`, `parameter "A": no value (null)`},
		{"twice", "A: 1\nA: 2\n", "A"},
		{"syntax", `{"A": `, "--params-file"},
		{"two documents", "A: 1\n---\nB: 2\n", "single object"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(dir, strings.ReplaceAll(tt.name, " ", "_")+".yaml")
			if err := os.WriteFile(path, []byte(tt.content), 0o644); err != nil {
				t.Fatal(err)
			}
			code, _, errOut := run(t, "run", "--params-file", path, file)
			if code != exitNotRun || !strings.Contains(errOut, tt.want) || !strings.Contains(errOut, "--params-file") {
				t.Errorf("exit code %d, stderr %q, want containing %q", code, errOut, tt.want)
			}
		})
	}
	code, _, errOut := run(t, "run", "--params-file", big, file)
	if code != exitNotRun || !strings.Contains(errOut, "larger than 1048576 bytes") {
		t.Errorf("large file: exit code %d, stderr %q", code, errOut)
	}
	code, _, errOut = run(t, "run", "--params-file", filepath.Join(dir, "missing.json"), file)
	if code != exitNotRun || !strings.Contains(errOut, "missing.json") {
		t.Errorf("missing file: exit code %d, stderr %q", code, errOut)
	}
}

func TestReadParamsFileStdin(t *testing.T) {
	params, err := readParamsFile("-", strings.NewReader(`{"A": "x", "B": true, "C": 1.50}`))
	if err != nil || params["A"] != "x" || params["B"] != "true" || params["C"] != "1.50" {
		t.Errorf("params %v, error %v", params, err)
	}
	params, err = readParamsFile("-", strings.NewReader(""))
	if err != nil || len(params) != 0 {
		t.Errorf("empty: params %v, error %v", params, err)
	}
}
