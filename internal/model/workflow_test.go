package model

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

var update = flag.Bool("update", false, "update golden files")

// TestWorkflowGolden parses every file in testdata/workflow/{valid,invalid} and compares
// the result (parsed workflow as JSON, or the error messages) with a .golden file.
// Run "go test ./internal/model -update" to regenerate the golden files after an intended change.
func TestWorkflowGolden(t *testing.T) {
	for _, dir := range []string{"valid", "invalid"} {
		files, err := filepath.Glob(filepath.Join("testdata", "workflow", dir, "*.workflow.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		if len(files) == 0 {
			t.Fatalf("no test files in %s", dir)
		}
		for _, file := range files {
			name := filepath.Base(file)
			t.Run(dir+"/"+name, func(t *testing.T) {
				data, err := os.ReadFile(file)
				if err != nil {
					t.Fatal(err)
				}
				w, err := ParseWorkflow(name, data)

				var got []byte
				if dir == "valid" {
					if err != nil {
						t.Fatalf("unexpected error:\n%v", err)
					}
					got, err = json.MarshalIndent(w, "", "  ")
					if err != nil {
						t.Fatal(err)
					}
				} else {
					if err == nil {
						t.Fatal("expected an error, got none")
					}
					if _, ok := errors.AsType[Errors](err); !ok {
						t.Fatalf("error is %T, want Errors", err)
					}
					got = []byte(err.Error())
				}
				compareGolden(t, strings.TrimSuffix(file, ".workflow.yaml")+".golden", append(got, '\n'))
			})
		}
	}
}

// TestWorkflowValidateGolden runs the graph validation on every file in testdata/workflow/graph
// and compares the diagnostics with a .golden file. Files in testdata/workflow/valid must have none.
func TestWorkflowValidateGolden(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("testdata", "workflow", "graph", "*.workflow.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		name := filepath.Base(file)
		t.Run(name, func(t *testing.T) {
			data, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			w, err := ParseWorkflow(name, data)
			if err != nil {
				t.Fatalf("parse error:\n%v", err)
			}
			got := "no problems"
			if diags := w.Validate(); len(diags) > 0 {
				got = diags.Error()
			}
			compareGolden(t, strings.TrimSuffix(file, ".workflow.yaml")+".golden", []byte(got+"\n"))
		})
	}

	valid, _ := filepath.Glob(filepath.Join("testdata", "workflow", "valid", "*.workflow.yaml"))
	for _, file := range valid {
		w, err := LoadWorkflow(file)
		if err != nil {
			t.Fatal(err)
		}
		if diags := w.Validate(); len(diags) > 0 {
			t.Errorf("%s: expected no problems, got:\n%v", file, diags)
		}
	}
}

func TestEditDistance(t *testing.T) {
	tests := []struct {
		a, b string
		want int
	}{
		{"", "", 0},
		{"load", "load", 0},
		{"laod", "load", 2},
		{"lod", "load", 1},
		{"archive", "arch", 3},
		{"über", "uber", 1},
	}
	for _, tt := range tests {
		if got := editDistance(tt.a, tt.b); got != tt.want {
			t.Errorf("editDistance(%q, %q) = %d, want %d", tt.a, tt.b, got, tt.want)
		}
	}
}

func TestErrorsHasErrors(t *testing.T) {
	warn := &Error{Severity: SeverityWarning, Msg: "w"}
	if (Errors{warn}).HasErrors() {
		t.Error("only warnings: HasErrors() = true")
	}
	if !(Errors{warn, {Msg: "e"}}).HasErrors() {
		t.Error("with error: HasErrors() = false")
	}
}

func compareGolden(t *testing.T, path string, got []byte) {
	t.Helper()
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
	if !bytes.Equal(got, want) {
		t.Errorf("result differs from %s (run with -update if intended)\n--- got:\n%s\n--- want:\n%s", path, got, want)
	}
}

func TestLoadWorkflow(t *testing.T) {
	w, err := LoadWorkflow(filepath.Join("testdata", "workflow", "valid", "minimal.workflow.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if w.Name != "minimal" || len(w.Actions) != 1 {
		t.Errorf("unexpected workflow: %+v", w)
	}

	_, err = LoadWorkflow(filepath.Join("testdata", "workflow", "invalid", "unknown-field.workflow.yaml"))
	if err == nil || !strings.HasPrefix(err.Error(), "testdata/workflow/invalid/unknown-field.workflow.yaml:6:5: ") {
		t.Errorf("error should start with the file path and position, got: %v", err)
	}

	if _, err := LoadWorkflow(filepath.Join("testdata", "does-not-exist.yaml")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("want os.ErrNotExist, got %v", err)
	}
}

func TestLinkCondition(t *testing.T) {
	tests := []struct {
		when     string
		wantKind ConditionKind
		wantExpr string
	}{
		{"", OnSuccess, ""},
		{"success", OnSuccess, ""},
		{"failure", OnFailure, ""},
		{"always", Always, ""},
		{"{{ result.rows > 0 }}", OnExpression, "result.rows > 0"},
		{"  {{result.rows>0}}  ", OnExpression, "result.rows>0"},
		{"{{ }}", "", ""},
		{"{{ a", "", ""},
		{"Success", "", ""},
		{"result.rows > 0", "", ""},
	}
	for _, tt := range tests {
		kind, expr := Link{When: tt.when}.Condition()
		if kind != tt.wantKind || expr != tt.wantExpr {
			t.Errorf("Condition(%q) = (%q, %q), want (%q, %q)", tt.when, kind, expr, tt.wantKind, tt.wantExpr)
		}
	}
}

func TestDurationValue(t *testing.T) {
	tests := []struct {
		in      Duration
		want    time.Duration
		wantErr bool
	}{
		{"", 0, false},
		{"0", 0, false},
		{"30s", 30 * time.Second, false},
		{"1h30m", 90 * time.Minute, false},
		{"30", 0, true},
		{"2x", 0, true},
		{"-1m", 0, true},
	}
	for _, tt := range tests {
		got, err := tt.in.Value()
		if got != tt.want || (err != nil) != tt.wantErr {
			t.Errorf("Duration(%q).Value() = (%v, %v), want (%v, err=%v)", tt.in, got, err, tt.want, tt.wantErr)
		}
	}
}

func TestParentPath(t *testing.T) {
	for in, want := range map[string]string{
		"$.actions[1].retry.attempts": "$.actions[1].retry",
		"$.actions[1]":                "$.actions",
		"$.actions":                   "$",
		"$":                           "",
	} {
		if got := parentPath(in); got != want {
			t.Errorf("parentPath(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestValidateExpressions(t *testing.T) {
	src := `kind: Workflow
apiVersion: runnel/v1
name: x
parameters:
  - { name: DAY, default: "{{ formatDate(today(), 'yyyy-MM-dd') }}" }
  - { name: BAD, default: "{{ today( }}" }
outputs:
  - { name: ROWS, value: "{{ results.load.rows }}" }
  - { name: OOPS, value: "{{ reslt.rows }}" }
actions:
  - id: start
    type: core.start
  - id: load
    type: core.log
    with:
      message: "rows: {{ result.rows }}, day {{ params.DAY }}"
      list: ["{{ 1 + }}"]
links:
  - { from: start, to: load, when: "{{ vars.X == 'y' }}" }
  - { from: load, to: start, loop: true, when: "{{ addDays() }}" }
`
	_, err := ParseWorkflow("x.workflow.yaml", []byte(src))
	var errs Errors
	if !errors.As(err, &errs) {
		t.Fatalf("err = %v", err)
	}
	var got []string
	for _, e := range errs {
		got = append(got, e.Error())
	}
	want := []string{
		`x.workflow.yaml:6:27: parameter "BAD": default value: expression {{ today( }}: unexpected token EOF`,
		`x.workflow.yaml:9:26: output "OOPS": expression {{ reslt.rows }}: unknown name reslt`,
		`x.workflow.yaml:17:14: action "load": expression {{ 1 + }}: unexpected token EOF`,
		`x.workflow.yaml:20:48: link #2: expression {{ addDays() }}: not enough arguments to call addDays`,
	}
	if len(got) != len(want) {
		t.Fatalf("got %d problems:\n%s", len(got), strings.Join(got, "\n"))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("problem %d:\n got %s\nwant %s", i, got[i], want[i])
		}
	}
}

// action is known in the configuration and forEach of an action, not in parameter
// defaults, outputs and link conditions; transform only in pipelines (S78).
func TestValidateActionRoot(t *testing.T) {
	src := `kind: Workflow
apiVersion: runnel/v1
name: x
parameters:
  - { name: P, default: "{{ action.id }}" }
outputs:
  - { name: O, value: "{{ action.id }}" }
actions:
  - { id: start, type: core.start }
  - { id: each, type: core.log, forEach: "{{ [action.id] }}", with: { message: "{{ action.type }} {{ row }}" } }
  - { id: log, type: core.log, with: { message: "{{ action.id }} {{ transform.id }}" } }
links:
  - { from: start, to: each, when: "{{ action.id == 'start' }}" }
  - { from: each, to: log }
`
	_, err := ParseWorkflow("x.workflow.yaml", []byte(src))
	var errs Errors
	if !errors.As(err, &errs) {
		t.Fatalf("err = %v", err)
	}
	var got []string
	for _, e := range errs {
		got = append(got, e.Error())
	}
	want := []string{
		`x.workflow.yaml:5:25: parameter "P": default value: expression {{ action.id }}: unknown name action`,
		`x.workflow.yaml:7:23: output "O": expression {{ action.id }}: unknown name action`,
		`x.workflow.yaml:11:49: action "log": expression {{ transform.id }}: unknown name transform`,
		`x.workflow.yaml:13:36: link #1: expression {{ action.id == 'start' }}: unknown name action`,
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// TestValidateMessages checks that each mistake in outputs and forEach is reported
// once, without follow-up messages that point elsewhere.
func TestValidateMessages(t *testing.T) {
	for _, tt := range []struct {
		name, src string
		want      []string
	}{
		{"duplicate invalid output name", `outputs:
  - { name: 1X, value: a }
  - { name: 1X, value: b }
actions:
  - { id: start, type: core.start }
`, []string{
			`x.workflow.yaml:5:13: invalid output name "1X" (letters, digits and _, not starting with a digit)`,
			`x.workflow.yaml:6:13: invalid output name "1X" (letters, digits and _, not starting with a digit)`,
			`x.workflow.yaml:6:13: duplicate output "1X"`,
		}},
		{"two outputs without a name", `outputs:
  - { value: a }
  - { value: b }
actions:
  - { id: start, type: core.start }
`, []string{
			`x.workflow.yaml:5:7: output: missing required field "name"`,
			`x.workflow.yaml:6:7: output: missing required field "name"`,
		}},
		{"parallel out of range", `actions:
  - { id: a, type: core.log, forEach: "{{ [1] }}", parallel: -1 }
`, []string{
			`x.workflow.yaml:5:62: action "a": parallel must be between 1 and 64 (0 or missing: 1)`,
		}},
		{"negative parallel without forEach", `actions:
  - { id: a, type: core.log, parallel: -1 }
`, []string{
			`x.workflow.yaml:5:40: action "a": parallel is only possible with forEach`,
		}},
		// Durations with ${…} are checked when the run starts (K2), fixed ones here.
		{"durations with variables", `settings: { timeout: "${RUN}" }
actions:
  - { id: a, type: core.log, timeout: "${T}m", joinTimeout: "${T}", retry: { attempts: 2, backoff: "${T}" } }
  - { id: b, type: core.log, timeout: soon }
`, []string{
			`x.workflow.yaml:7:39: action "b" timeout: invalid duration "soon" (examples: 30s, 5m, 2h, 1h30m)`,
		}},
		{"forEach as plain text", `actions:
  - { id: a, type: core.log, forEach: "a,b", with: { message: "{{ row }}" } }
`, []string{
			`x.workflow.yaml:5:39: action "a": forEach must be an expression that returns a list, e.g. "{{ results.list.output }}"`,
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			src := "kind: Workflow\napiVersion: runnel/v1\nname: x\n" + tt.src
			w, err := ParseWorkflow("x.workflow.yaml", []byte(src))
			if err == nil {
				err = w.Validate().Err()
			}
			var errs Errors
			if !errors.As(err, &errs) {
				t.Fatalf("err = %v", err)
			}
			var got []string
			for _, e := range errs {
				got = append(got, e.Error())
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(tt.want, "\n"))
			}
		})
	}
}

// join: allSucceeded (K3) is valid and takes joinTimeout like all; a wrong spelling
// lists the modes.
func TestValidateJoinAllSucceeded(t *testing.T) {
	const head = "kind: Workflow\napiVersion: runnel/v1\nname: x\nactions:\n  - { id: start, type: core.start }\n"
	w, err := ParseWorkflow("x.workflow.yaml", []byte(head+"  - { id: a, type: core.log, join: allSucceeded, joinTimeout: 5m }\nlinks:\n  - { from: start, to: a }\n"))
	if err != nil {
		t.Fatal(err)
	}
	if diags := w.Validate(); len(diags) > 0 {
		t.Errorf("allSucceeded with joinTimeout: %v", diags)
	}
	w, err = ParseWorkflow("x.workflow.yaml", []byte(head+"  - { id: a, type: core.log, join: allsucceeded }\n"))
	if err == nil {
		err = w.Validate().Err()
	}
	want := `x.workflow.yaml:6:36: action "a": invalid join "allsucceeded" (expected all, allSucceeded, first or each)`
	if err == nil || err.Error() != want {
		t.Errorf("got %v, want %s", err, want)
	}
	for _, mode := range []JoinMode{"", JoinAll, JoinAllSucceeded, JoinFirst, JoinEach} {
		if !mode.Valid() || mode.Waits() == (mode == JoinFirst || mode == JoinEach) {
			t.Errorf("mode %q: valid %v, waits %v", mode, mode.Valid(), mode.Waits())
		}
	}
	if JoinMode("any").Valid() {
		t.Error(`"any" is valid`)
	}
}

// BenchmarkWorkflowValidate measures the field checks of an example workflow
// (without parsing the YAML).
func BenchmarkWorkflowValidate(b *testing.B) {
	file := filepath.Join("..", "..", "examples", "files", "workflows", "archive.workflow.yaml")
	data, err := os.ReadFile(file)
	if err != nil {
		b.Fatal(err)
	}
	w, err := ReadWorkflow(file, data)
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		if err := w.validate(); err != nil {
			b.Fatal(err)
		}
	}
}
