package model

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testHead = "apiVersion: runnel/v1\nkind: Test\n"

func TestParseTestPipeline(t *testing.T) {
	src := testHead + `description: Keeps even numbers.
pipeline: numbers
params: { LIMIT: 10 }
timeout: 30s
inputs:
  read: { file: tests/data/numbers.csv }
  lookup:
    records:
      - { id: 1, name: one }
  sheet: { path: tests/data/in.xlsx }
expect:
  write: { file: tests/data/even.json, order: any, tolerance: 0.001, ignore: [loadedAt] }
  none: { records: [] }
allowExternal: [mail]
`
	x, err := ParseTest("tests/even.test.yaml", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	if x.Name != "even" {
		t.Errorf("name = %q", x.Name)
	}
	if kind, name := x.Target(); kind != KindPipeline || name != "numbers" {
		t.Errorf("target = %s %s", kind, name)
	}
	if x.Inputs["read"].File != "tests/data/numbers.csv" || !x.Inputs["lookup"].HasRecords || x.Inputs["sheet"].Path == "" {
		t.Errorf("inputs = %+v", x.Inputs)
	}
	if w := x.ExpectRecords["write"]; w.Order != OrderAny || w.Tolerance != 0.001 || len(w.Ignore) != 1 {
		t.Errorf("expect write = %+v", w)
	}
	if n := x.ExpectRecords["none"]; !n.HasRecords || len(n.Records) != 0 {
		t.Errorf("expect none = %+v", n)
	}
	if x.ExpectRun != nil {
		t.Error("a pipeline has no expected run")
	}
}

func TestParseTestWorkflow(t *testing.T) {
	src := testHead + `workflow: daily-archive
mocks:
  list: { output: [] }
  notify: { output: null }
  upload: { error: no connection }
expect:
  status: failed
  outputs: { archived: 0, note: "{{ value startsWith 'nothing' }}" }
  ran: [start, list]
  skipped: [zip]
`
	x, err := ParseTest("archive.test.yaml", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	if !x.Mocks["list"].HasOutput || !x.Mocks["notify"].HasOutput || x.Mocks["upload"].Error != "no connection" {
		t.Errorf("mocks = %+v", x.Mocks)
	}
	r := x.ExpectRun
	if r == nil || r.Status != TestFailed || len(r.Ran) != 2 || r.Skipped[0] != "zip" || r.Outputs["archived"] != uint64(0) {
		t.Errorf("expect = %+v", r)
	}
}

func TestParseTestErrors(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		{"no target", "inputs: {}\n", "missing what to test"},
		{"both", "workflow: a\npipeline: b\n", "either a workflow or a pipeline"},
		{"path as name", "pipeline: pipelines/a.pipeline.yaml\n", "use the name: a"},
		{"kind", "pipeline: a\n", ""},
		{"mocks in pipeline", "pipeline: a\nmocks: { x: { output: 1 } }\n", "mocks replace steps of a workflow"},
		{"inputs in workflow", "workflow: a\ninputs: { x: { file: a.csv } }\n", "inputs replace what transforms"},
		{"no data", "pipeline: a\ninputs: { x: {} }\n", "give the test data with file, records or path"},
		{"two data", "pipeline: a\ninputs: { x: { file: a.csv, path: b.xlsx } }\n", "only one of file, records and path"},
		{"order in inputs", "pipeline: a\ninputs: { x: { file: a.csv, order: any } }\n", "order is only for expect"},
		{"path in expect", "pipeline: a\nexpect: { x: { path: a.xlsx } }\n", "path is only for inputs"},
		{"no expected data", "pipeline: a\nexpect: { x: { order: any } }\n", "give the expected records with file or records"},
		{"bad order", "pipeline: a\nexpect: { x: { records: [], order: sorted } }\n", `unknown order "sorted"`},
		{"negative tolerance", "pipeline: a\nexpect: { x: { records: [], tolerance: -1 } }\n", "tolerance must not be negative"},
		{"unknown in expect", "pipeline: a\nexpect: { x: { records: [], sort: 1 } }\n", `unknown field "sort"`},
		{"outside", "pipeline: a\ninputs: { x: { file: ../a.csv } }\n", "must be a path inside the project folder"},
		{"absolute", "pipeline: a\ninputs: { x: { file: 'C:\\data\\a.csv' } }\n", "must be a path inside the project folder"},
		{"extension", "pipeline: a\ninputs: { x: { file: a.xlsx } }\n", "must be a .csv or .json file"},
		{"variable", "pipeline: a\ninputs: { x: { path: '${env:DIR}/a.xlsx' } }\n", "variables and expressions are not supported"},
		{"mock without result", "workflow: a\nmocks: { x: {} }\n", "give output (the result of the step) or error"},
		{"mock with both", "workflow: a\nmocks: { x: { output: 1, error: no } }\n", "either output or error, not both"},
		{"status", "workflow: a\nexpect: { status: ok }\n", `unknown status "ok"`},
		{"ran and skipped", "workflow: a\nexpect: { ran: [x], skipped: [x] }\n", "also under ran"},
		{"unknown in run", "workflow: a\nexpect: { result: 1 }\n", `unknown field "result"`},
		{"twice", "workflow: a\nallowExternal: [x, x]\n", "x is named twice"},
		{"timeout", "workflow: a\ntimeout: 0s\n", "timeout must be a fixed duration greater than 0"},
		{"expression", "workflow: a\nparams: { A: '{{ now() }}' }\n", "expressions {{ … }} are not supported in tests"},
		{"unknown", "workflow: a\nexpected: {}\n", `unknown field "expected"`},
	} {
		t.Run(c.name, func(t *testing.T) {
			head := testHead
			if c.name == "kind" {
				head = "apiVersion: runnel/v1\nkind: Tests\n"
				c.want = `kind must be "Test"`
			}
			_, err := ParseTest("tests/x.test.yaml", []byte(head+c.src))
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want %q", err, c.want)
			}
			if !strings.Contains(err.Error(), "tests/x.test.yaml:") {
				t.Errorf("no file in %v", err)
			}
		})
	}
}

func TestParseTestPosition(t *testing.T) {
	src := testHead + "pipeline: a\ninputs:\n  read:\n    file: ../a.csv\n"
	_, err := ParseTest("x.test.yaml", []byte(src))
	if err == nil || !strings.HasPrefix(err.Error(), "x.test.yaml:6:") {
		t.Fatalf("err = %v, want line 6", err)
	}
}

func TestParseTestName(t *testing.T) {
	if _, err := ParseTest("Bad_Name.test.yaml", []byte(testHead+"workflow: a\n")); err == nil || !strings.Contains(err.Error(), `invalid test name "Bad_Name"`) {
		t.Fatalf("err = %v", err)
	}
}

// FuzzParseTest checks that arbitrary test files never make parsing panic.
func FuzzParseTest(f *testing.F) {
	files, _ := filepath.Glob(filepath.Join("testdata", "test", "*.test.yaml"))
	for _, file := range files {
		if data, err := os.ReadFile(file); err == nil {
			f.Add(data)
		}
	}
	f.Add([]byte(testHead + "pipeline: a\ninputs: { x: { records: [{a: 1}] } }\nexpect: { y: { file: a.csv, order: any } }\n"))
	f.Add([]byte(testHead + "workflow: a\nmocks: { x: { output: [1] } }\nexpect: { status: success, ran: [x] }\n"))
	f.Fuzz(func(_ *testing.T, data []byte) {
		x, err := ParseTest("tests/fuzz.test.yaml", data)
		if err != nil {
			return
		}
		_, _ = x.Target()
	})
}
