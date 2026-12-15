package testrun

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/transforms"
)

const projectYAML = "kind: Project\napiVersion: runnel/v1\nname: demo\n"

// ordersPipeline reads orders, keeps the large ones and writes them; the output must
// never be written by a test.
const ordersPipeline = `kind: Pipeline
apiVersion: runnel/v1
parameters:
  - name: MIN
    type: decimal
    default: "100"
transforms:
  - id: read
    type: csv.input
    with:
      path: data/orders.csv
      fields:
        - { name: nr, type: int }
        - { name: customer }
        - { name: amount, type: decimal }
  - id: large
    type: core.filter
    with:
      condition: "{{ record.amount >= params.MIN }}"
  - id: write
    type: csv.output
    with:
      path: out/large.csv
links:
  - { from: read, to: large }
  - { from: large, to: write }
`

// project writes a project with the orders pipeline and the given files.
func project(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	all := map[string]string{"project.yaml": projectYAML, "pipelines/orders.pipeline.yaml": ordersPipeline,
		"data/orders.csv": "nr,customer,amount\n1,Ada,50\n2,Bob,150\n3,Cy,300\n"}
	maps.Copy(all, files)
	for name, content := range all {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func runTest(t *testing.T, dir, test string) Result {
	t.Helper()
	tt, err := model.ParseTest("tests/orders.test.yaml", []byte(test))
	if err != nil {
		t.Fatal(err)
	}
	return Pipeline(context.Background(), tt, Options{ProjectDir: dir, Registry: transforms.Builtin()})
}

const header = "kind: Test\napiVersion: runnel/v1\npipeline: orders\n"

func TestPipelinePassed(t *testing.T) {
	dir := project(t, map[string]string{"tests/large.csv": "nr,customer,amount\n2,Bob,150.00\n3,Cy,300\n"})
	res := runTest(t, dir, header+`inputs:
  read:
    records:
      - { nr: 1, customer: Ada, amount: 50 }
      - { nr: 2, customer: Bob, amount: "150" }
      - { nr: 3, customer: Cy, amount: 300 }
expect:
  write:
    file: tests/large.csv
`)
	if res.Status != Passed || res.Err != nil {
		t.Fatalf("result %+v", res)
	}
	if _, err := os.Stat(filepath.Join(dir, "out")); !os.IsNotExist(err) {
		t.Error("the test wrote the output of the pipeline")
	}
}

func TestPipelineFailed(t *testing.T) {
	dir := project(t, nil)
	res := runTest(t, dir, header+`params:
  MIN: 200
inputs:
  read:
    path: data/orders.csv
expect:
  large:
    records:
      - { nr: 3, customer: Cy, amount: 301 }
      - { nr: 4, customer: Dan, amount: 400 }
`)
	if res.Status != Failed || res.DiffCount != 2 {
		t.Fatalf("result %+v", res)
	}
	d := res.Diffs[0]
	if d.Transform != "large" || d.Row != 1 || d.Kind != DiffValue || d.Field != "amount" || fmt.Sprint(d.Got) != "300" {
		t.Errorf("first difference %+v", d)
	}
	if res.Diffs[1].Kind != DiffMissing || res.Diffs[1].Row != 2 {
		t.Errorf("second difference %+v", res.Diffs[1])
	}
}

func TestPipelineTolerance(t *testing.T) {
	dir := project(t, nil)
	res := runTest(t, dir, header+`inputs:
  read:
    records: [{ nr: 1, customer: Ada, amount: 100.004 }, { nr: 2, customer: Bob, amount: 200 }]
expect:
  write:
    order: any
    tolerance: 0.01
    ignore: [customer]
    records: [{ nr: 2, amount: 200 }, { nr: 1, amount: 100 }]
`)
	if res.Status != Passed {
		t.Fatalf("result %+v", res)
	}
}

func TestPipelineRejected(t *testing.T) {
	dir := project(t, map[string]string{"tests/big.json": "[" + strings.Repeat(`{"nr":1},`, MaxRecords) + `{"nr":2}]`})
	cases := []struct{ name, test, want string }{
		{"external", "expect:\n  write:\n    records: []\n",
			"a transform acts outside the run: give test data under inputs, or allow the real call under allowExternal: read (csv.input)"},
		{"unknown transform", "inputs:\n  nope:\n    records: []\n", `pipeline "orders" has no transform "nope"`},
		{"input with links", "inputs:\n  large:\n    records: []\n", `transform "large" has incoming links`},
		{"path of no file source", "inputs:\n  read:\n    records: []\n  large:\n    path: data/orders.csv\n", `transform "large" (core.filter) does not read a file from path`},
		{"missing file", "inputs:\n  read:\n    file: tests/none.csv\n", "tests/none.csv"},
		{"too many records", "inputs:\n  read:\n    file: tests/big.json\n", "more than 100000 records"},
		{"wrong type", "inputs:\n  read:\n    records: [{ nr: x }]\n", "record 1, field nr"},
		{"field not in the schema", "inputs:\n  read:\n    records: [{ id: 1 }]\n", "field id is not in the output"},
		{"allowExternal unknown", "inputs:\n  read:\n    records: []\nallowExternal: [nope]\n", `pipeline "orders" has no transform "nope"`},
		{"unknown pipeline", "", `unknown pipeline "other"`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			test := header + c.test
			if c.name == "unknown pipeline" {
				test = "kind: Test\napiVersion: runnel/v1\npipeline: other\n"
			}
			res := runTest(t, dir, test)
			if res.Status != Error || res.Err == nil || !strings.Contains(res.Err.Error(), c.want) {
				t.Fatalf("result %+v, want an error with %q", res, c.want)
			}
		})
	}
}

func TestPipelineAllowExternal(t *testing.T) {
	dir := project(t, map[string]string{"tests/all.csv": "nr,customer,amount\n1,Ada,50\n2,Bob,150\n3,Cy,300\n"})
	res := runTest(t, dir, header+"params:\n  MIN: 0\nallowExternal: [read]\nexpect:\n  large:\n    file: tests/all.csv\n")
	if res.Status != Passed {
		t.Fatalf("result %+v", res)
	}
}

func TestPipelineRunFails(t *testing.T) {
	dir := project(t, nil)
	res := runTest(t, dir, header+"inputs:\n  read:\n    records: [{ nr: 1, amount: 10 }]\nparams:\n  MIN: x\n")
	if res.Status != Error || res.Err == nil {
		t.Fatalf("result %+v", res)
	}
}

func TestPipelineTooManyCaught(t *testing.T) {
	dir := project(t, map[string]string{"pipelines/many.pipeline.yaml": "kind: Pipeline\napiVersion: runnel/v1\ntransforms:\n" +
		"  - { id: gen, type: core.generate-rows, with: { count: 100001 } }\n  - { id: keep, type: core.dummy }\nlinks:\n  - { from: gen, to: keep }\n"})
	res := runTest(t, dir, "kind: Test\napiVersion: runnel/v1\npipeline: many\nexpect:\n  keep:\n    records: []\n")
	if res.Status != Failed || res.Err == nil || !strings.Contains(res.Err.Error(), `transform "keep" passed on more than 100000 records`) {
		t.Fatalf("result %+v", res)
	}
}

func TestPipelineTimeout(t *testing.T) {
	dir := project(t, map[string]string{"pipelines/slow.pipeline.yaml": `kind: Pipeline
apiVersion: runnel/v1
transforms:
  - id: gen
    type: core.generate-rows
    with: { count: 100000000 }
  - id: keep
    type: core.dummy
links:
  - { from: gen, to: keep }
`})
	res := runTest(t, dir, "kind: Test\napiVersion: runnel/v1\npipeline: slow\ntimeout: 50ms\n")
	if res.Status != Error || res.Err == nil || !strings.Contains(res.Err.Error(), "longer than its timeout") {
		t.Fatalf("result %+v", res)
	}
}

// TestPipelineNoSecrets: an output with a connection whose password is a secret is
// replaced, so the test runs without the secret.
func TestPipelineNoSecrets(t *testing.T) {
	dir := project(t, map[string]string{
		"connections/crm.connection.yaml": "kind: Connection\napiVersion: runnel/v1\ntype: postgres\nwith:\n  host: db.example.com\n  database: crm\n  user: app\n  password: ${secret:env/RUNNEL_TEST_MISSING_PASSWORD}\n",
		"pipelines/load.pipeline.yaml": "kind: Pipeline\napiVersion: runnel/v1\ntransforms:\n  - { id: gen, type: core.generate-rows, with: { count: 2 } }\n" +
			"  - { id: save, type: db.table-output, with: { connection: crm, table: rows } }\nlinks:\n  - { from: gen, to: save }\n",
		"pipelines/read.pipeline.yaml": "kind: Pipeline\napiVersion: runnel/v1\ntransforms:\n  - { id: read, type: db.table-input, with: { connection: crm, sql: SELECT 1 } }\n",
	})
	res := runTest(t, dir, "kind: Test\napiVersion: runnel/v1\npipeline: load\nexpect:\n  save:\n    records: [{}, {}]\n")
	if res.Status != Passed {
		t.Fatalf("result %+v", res)
	}
	// A source that reads for real needs the secret.
	res = runTest(t, dir, "kind: Test\napiVersion: runnel/v1\npipeline: read\nallowExternal: [read]\n")
	if res.Status != Error || !strings.Contains(res.Err.Error(), "RUNNEL_TEST_MISSING_PASSWORD") {
		t.Fatalf("a real call without the secret: %+v", res)
	}
}

// TestPipelineErrorPlace: a transform caught by a test does not move the place of a
// message about a transform after it in the file.
func TestPipelineErrorPlace(t *testing.T) {
	broken := strings.Replace(ordersPipeline, "  - id: write\n", "  - id: half\n    type: core.calculate\n    with:\n      fields:\n        - { name: x, value: \"{{ nope(1) }}\" }\n  - id: write\n", 1)
	broken = strings.Replace(broken, "  - { from: large, to: write }", "  - { from: large, to: half }\n  - { from: half, to: write }", 1)
	dir := project(t, map[string]string{"pipelines/orders.pipeline.yaml": broken})
	res := runTest(t, dir, header+"inputs:\n  read:\n    records: []\nexpect:\n  large:\n    records: []\n")
	want := filepath.ToSlash(filepath.Join(dir, "pipelines", "orders.pipeline.yaml")) + ":23:7:"
	if res.Status != Error || res.Err == nil || !strings.Contains(res.Err.Error(), want) {
		t.Fatalf("result %+v, want an error at %s", res, want)
	}
}

func TestCheck(t *testing.T) {
	dir := project(t, map[string]string{"tests/in.csv": "nr\n1\n", "tests/folder.csv/x": ""})
	blocks, err := model.ScanProject(dir)
	if err != nil {
		t.Fatal(err)
	}
	reg := transforms.Builtin()
	for _, c := range []struct{ name, test, want string }{
		{"ok", header + "inputs:\n  read:\n    file: tests/in.csv\nexpect:\n  write:\n    records: []\n", ""},
		{"path", header + "inputs:\n  read:\n    path: tests/in.csv\n", ""},
		{"unknown pipeline", "kind: Test\napiVersion: runnel/v1\npipeline: ordres\n", `unknown pipeline "ordres" (did you mean "orders"?)`},
		{"unknown workflow", "kind: Test\napiVersion: runnel/v1\nworkflow: import\n", `unknown workflow "import"`},
		{"unknown id", header + "expect:\n  nope:\n    records: []\n", `pipeline "orders" has no transform "nope"`},
		{"incoming links", header + "inputs:\n  large:\n    records: []\n", `transform "large" has incoming links`},
		{"missing file", header + "expect:\n  write:\n    file: tests/none.csv\n", "tests/none.csv:"},
		{"folder", header + "expect:\n  write:\n    file: tests/folder.csv\n", "tests/folder.csv is a folder"},
		{"missing path", header + "inputs:\n  read:\n    path: tests/none.csv\n", "tests/none.csv:"},
	} {
		t.Run(c.name, func(t *testing.T) {
			tt, err := model.ParseTest("tests/x.test.yaml", []byte(c.test))
			if err != nil {
				t.Fatal(err)
			}
			errs := Check(tt, blocks, reg)
			switch {
			case c.want == "" && len(errs) > 0:
				t.Errorf("problems: %v", errs)
			case c.want != "" && !strings.Contains(errs.Error(), c.want):
				t.Errorf("problems %v, want %q", errs, c.want)
			}
		})
	}
	if errs := Check(&model.Test{}, nil, reg); errs != nil {
		t.Errorf("without blocks: %v", errs)
	}
}
