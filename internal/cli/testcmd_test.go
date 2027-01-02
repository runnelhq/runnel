package cli

import (
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

var (
	// The parts of the output of runnel test that change from run to run: durations,
	// times of log lines and run ids.
	testDuration = regexp.MustCompile(`(test\.yaml \((?:pipeline|workflow) [\w-]+\)) [0-9.]+(µs|ms|s|m)`)
	testLogTime  = regexp.MustCompile(`(?m)^\d\d:\d\d:\d\d\.\d{3} `)
	testRunID    = regexp.MustCompile(`run [0-9A-Z]{26}`)
	testMs       = regexp.MustCompile(`"durationMs": \d+`)
	testLogIn    = regexp.MustCompile(` in [0-9.hmsµ]+$`)
	// A log line of a step or transform, e.g. "<time> INFO  [gross] read 2, written 2".
	testLogID = regexp.MustCompile(`^<time> \w+ +\[([^\]]+)\] `)
)

func normalizeTestOutput(s string) string {
	s = testDuration.ReplaceAllString(s, "$1 <duration>")
	s = testLogTime.ReplaceAllString(s, "<time> ")
	s = testRunID.ReplaceAllString(s, "run <id>")
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = testLogIn.ReplaceAllString(l, " in <duration>")
	}
	sortStepLines(lines)
	s = strings.Join(lines, "\n")
	return testMs.ReplaceAllString(s, `"durationMs": 0`)
}

// sortStepLines sorts each run of consecutive log lines of steps or transforms by their id
// and keeps the order of the lines of one id: the transforms of a pipeline run in goroutines
// of their own, so the order of their lines among each other is not fixed (#787).
func sortStepLines(lines []string) {
	id := func(l string) string { return testLogID.FindStringSubmatch(l)[1] }
	for i := 0; i < len(lines); i++ {
		j := i
		for j < len(lines) && testLogID.MatchString(lines[j]) {
			j++
		}
		slices.SortStableFunc(lines[i:j], func(a, b string) int { return strings.Compare(id(a), id(b)) })
		i = max(i, j-1)
	}
}

func TestSortStepLines(t *testing.T) {
	lines := []string{
		`<time> INFO  pipeline "p" started`,
		`<time> INFO  [read] read 0, written 3`,
		`<time> INFO  [write] read 2, written 0`,
		`<time> INFO  [large] kept 2 of 3 records`,
		`<time> INFO  [large] read 3, written 2`,
		`<time> INFO  pipeline "p" succeeded`,
		`<time> INFO  [b] first`,
		`<time> INFO  [a] second`,
	}
	sortStepLines(lines)
	want := []string{
		`<time> INFO  pipeline "p" started`,
		`<time> INFO  [large] kept 2 of 3 records`,
		`<time> INFO  [large] read 3, written 2`,
		`<time> INFO  [read] read 0, written 3`,
		`<time> INFO  [write] read 2, written 0`,
		`<time> INFO  pipeline "p" succeeded`,
		`<time> INFO  [a] second`,
		`<time> INFO  [b] first`,
	}
	if !slices.Equal(lines, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(lines, "\n"), strings.Join(want, "\n"))
	}
}

// TestTestExamples runs the tests of examples/tests: two pass, one fails on purpose; the
// output is compared with golden files, and the outputs of the pipeline are not written.
func TestTestExamples(t *testing.T) {
	golden, err := filepath.Abs("testdata")
	if err != nil {
		t.Fatal(err)
	}
	chdirRepoRoot(t)
	code, out, errOut := run(t, "test", "examples/tests")
	if code != 1 || errOut != "" {
		t.Errorf("exit code %d, stderr %q, want 1 and none", code, errOut)
	}
	compareTestGolden(t, filepath.Join(golden, "test-examples.golden"), normalizeTestOutput(out))

	code, out, errOut = run(t, "test", "--json", "examples/tests")
	if code != 1 {
		t.Errorf("--json: exit code %d, want 1", code)
	}
	if !strings.Contains(errOut, `pipeline "orders" succeeded`) { // the log of the failed test
		t.Errorf("--json: the log should be on stderr, got %q", errOut)
	}
	compareTestGolden(t, filepath.Join(golden, "test-examples.golden.json"), normalizeTestOutput(out))

	entries, err := os.ReadDir("examples/tests/out")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() != ".gitkeep" {
			t.Errorf("a test wrote examples/tests/out/%s", e.Name())
		}
	}

	code, out, _ = run(t, "test", "-v", "examples/tests/tests/large-orders.test.yaml")
	if code != 0 || !strings.Contains(out, "PASSED") || !strings.Contains(out, `[write] read 2`) {
		t.Errorf("-v: exit code %d, want 0 with the log of the passed test:\n%s", code, out)
	}
}

func compareTestGolden(t *testing.T, golden, got string) {
	t.Helper()
	if *updateGolden {
		if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("missing golden file (run with -update): %v", err)
	}
	if got != strings.ReplaceAll(string(want), "\r\n", "\n") {
		t.Errorf("output differs from %s (run with -update if intended)\n--- got:\n%s\n--- want:\n%s", golden, got, want)
	}
}

// testProject writes a project with a pipeline and the given files.
func testProject(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	all := map[string]string{
		"project.yaml": "kind: Project\napiVersion: runnel/v1\nname: demo\n",
		"pipelines/count.pipeline.yaml": `kind: Pipeline
apiVersion: runnel/v1
transforms:
  - { id: gen, type: core.generate-rows, with: { count: "3", numberField: nr } }
  - { id: out, type: csv.output, with: { path: out/x.csv } }
links:
  - { from: gen, to: out }
`,
	}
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

const testFileHead = "kind: Test\napiVersion: runnel/v1\n"

func TestTestExitCodes(t *testing.T) {
	dir := testProject(t, map[string]string{
		"tests/flow.test.yaml":  testFileHead + "workflow: import\n",
		"tests/bad.test.yaml":   testFileHead + "pipeline: count\nfoo: 1\n",
		"tests/count.test.yaml": testFileHead + "pipeline: count\nexpect:\n  out:\n    records: [{ nr: 1 }]\n",
	})
	for _, c := range []struct {
		name string
		args []string
		code int
		out  []string
	}{
		{"not a test file", []string{filepath.Join(dir, "project.yaml")}, 2, []string{"is not a test file"}},
		{"missing", []string{filepath.Join(dir, "nothing")}, 2, nil},
		{"no tests", []string{filepath.Join(dir, "pipelines")}, 2, []string{"no test files (*.test.yaml) found"}},
		{"too many args", []string{dir, dir}, 2, nil},
		{"workflow", []string{filepath.Join(dir, "tests", "flow.test.yaml")}, 1, []string{"ERROR", "(workflow import)", `"import"`}},
		{"invalid file", []string{filepath.Join(dir, "tests", "bad.test.yaml")}, 1, []string{"ERROR", "bad.test.yaml:4:1: error:", `"foo"`}},
		{"failed", []string{filepath.Join(dir, "tests", "count.test.yaml")}, 1, []string{"FAILED", "out row 2: extra record {\"nr\":2}"}},
		{"all", []string{dir}, 1, []string{"3 tests: 0 passed, 1 failed, 2 with errors"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			code, out, errOut := run(t, append([]string{"test"}, c.args...)...)
			if code != c.code {
				t.Errorf("exit code %d, want %d\n%s%s", code, c.code, out, errOut)
			}
			for _, s := range c.out {
				if !strings.Contains(out+errOut, s) {
					t.Errorf("output lacks %q:\n%s%s", s, out, errOut)
				}
			}
		})
	}
}

func TestTestWithoutProject(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "x.test.yaml")
	if err := os.WriteFile(file, []byte(testFileHead+"pipeline: count\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, _ := run(t, "test", file)
	if code != 1 || !strings.Contains(out, "a test needs a project") {
		t.Errorf("exit code %d, output:\n%s", code, out)
	}
	code, out, _ = run(t, "validate", file)
	if code != 1 || !strings.Contains(out, "a test needs a project") {
		t.Errorf("validate: exit code %d, output:\n%s", code, out)
	}
}

// TestTestDiffLimit: the text shows at most 20 differences per test, --json all.
func TestTestDiffLimit(t *testing.T) {
	var recs strings.Builder
	for range 25 {
		recs.WriteString("      - { nr: 0 }\n")
	}
	dir := testProject(t, map[string]string{
		"tests/many.test.yaml": testFileHead + "pipeline: count\nexpect:\n  out:\n    records:\n" + recs.String(),
	})
	_, out, _ := run(t, "test", dir)
	if n := strings.Count(out, "  out row "); n != maxTextDiffs {
		t.Errorf("%d differences shown, want %d:\n%s", n, maxTextDiffs, out)
	}
	if !strings.Contains(out, "… and 5 more (all with --json") {
		t.Errorf("the rest is not counted:\n%s", out)
	}
	_, out, _ = run(t, "test", "--json", dir)
	if n := strings.Count(out, `"transform": "out"`); n != 25 {
		t.Errorf("--json: %d differences, want 25", n)
	}
}

func TestValidateTests(t *testing.T) {
	dir := testProject(t, map[string]string{
		"tests/ok.test.yaml":       testFileHead + "pipeline: count\ninputs:\n  gen:\n    file: tests/gen.csv\nexpect:\n  out:\n    records: []\n",
		"tests/gen.csv":            "nr\n1\n",
		"tests/target.test.yaml":   testFileHead + "pipeline: cuont\n",
		"tests/ids.test.yaml":      testFileHead + "pipeline: count\ninputs:\n  read:\n    records: []\nexpect:\n  gen:\n    file: tests/missing.csv\nallowExternal: [nope]\n",
		"tests/path.test.yaml":     testFileHead + "pipeline: count\ninputs:\n  gen:\n    path: tests/gen.csv\n",
		"other/ok.test.yaml":       testFileHead + "pipeline: count\n",
		"tests/dir.test.yaml":      testFileHead + "pipeline: count\nexpect:\n  out:\n    file: tests/folder.csv\n",
		"tests/folder.csv/x.txt":   "",
		"tests/workflow.test.yaml": testFileHead + "workflow: missing\n",
	})
	code, out, _ := run(t, "validate", dir)
	if code != 1 {
		t.Errorf("exit code %d, want 1", code)
	}
	for _, want := range []string{
		"target.test.yaml:3:11: error: unknown pipeline \"cuont\" (did you mean \"count\"?)",
		"ids.test.yaml:6:5: error: pipeline \"count\" has no transform \"read\"",
		"ids.test.yaml:10:17: error: pipeline \"count\" has no transform \"nope\"",
		"ids.test.yaml:9:11: error: tests/missing.csv:",
		"path.test.yaml:6:11: error: transform \"gen\" (core.generate-rows) does not read a file from path",
		"dir.test.yaml:6:11: error: tests/folder.csv is a folder, not a file",
		"workflow.test.yaml:3:11: error: unknown workflow \"missing\"",
		"test name \"ok\" is also used by",
		"1 pipeline file and 7 test files checked: 9 errors",
	} {
		if !strings.Contains(filepath.ToSlash(out), want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if regexp.MustCompile(`tests/ok\.test\.yaml:\d`).MatchString(filepath.ToSlash(out)) {
		t.Errorf("the valid test has problems:\n%s", out)
	}
}

// TestTestUpdate writes what failed tests got as their new expectation: records in the
// test file (comments and CRLF stay), a CSV file (byte order mark and CRLF stay) and a
// JSON file; the written data are compared with golden files, and the tests pass after.
// Tests that fail before the comparison write nothing.
func TestTestUpdate(t *testing.T) {
	pipeline, err := os.ReadFile("../../examples/tests/pipelines/orders.pipeline.yaml")
	if err != nil {
		t.Fatal(err)
	}
	inputs := "inputs:\n  read:\n    records:\n" +
		"      - { nr: 1, customer: \"Smith, Jr.\", amount: 150 }\n" +
		"      - { nr: 2, customer: \"123\", amount: 200.5 }\n" +
		"      - { nr: 3, customer: \"a: b # c\", amount: 99 }\n" +
		"      - { nr: 4, customer: null, amount: 1000.25 }\n"
	head := testFileHead + "pipeline: orders\n" + inputs
	yamlTest := strings.ReplaceAll("# The records are written below.\n"+head+
		"expect:\n  write:\n    # one record per line\n    records:\n      - { nr: 1, gross: 1 }   # wrong\n    order: exact\n", "\n", "\r\n")
	dir := testProject(t, map[string]string{
		"pipelines/orders.pipeline.yaml": string(pipeline),
		"tests/yaml.test.yaml":           yamlTest,
		"tests/csv.test.yaml":            head + "expect:\n  write:\n    file: tests/data/csv.csv\n",
		"tests/data/csv.csv":             "\ufeffnr,gross\r\n1,1\r\n",
		"tests/json.test.yaml":           head + "expect:\n  write:\n    file: tests/data/json.json\n    order: any\n",
		"tests/data/json.json":           "[]\n",
		"tests/early/missing.test.yaml":  head + "expect:\n  write:\n    file: tests/data/missing.csv\n",
		"pipelines/boom.pipeline.yaml": `kind: Pipeline
apiVersion: runnel/v1
transforms:
  - { id: gen, type: core.generate-rows, with: { count: "1", numberField: nr } }
  - { id: calc, type: core.calculate, with: { fields: [{ name: x, value: "{{ int('x') }}" }] } }
  - { id: out, type: csv.output, with: { path: out/x.csv } }
links:
  - { from: gen, to: calc }
  - { from: calc, to: out }
`,
		"tests/early/fails.test.yaml": testFileHead + "pipeline: boom\nexpect:\n  out:\n    records: [{ nr: 1 }]\n",
	})
	tests := filepath.Join(dir, "tests")

	code, out, errOut := run(t, "test", "--update", tests)
	if code != 1 { // the tests in tests/early fail before the comparison
		t.Errorf("exit code %d, want 1\n%s%s", code, out, errOut)
	}
	for _, s := range []string{
		"updated the expectation of write in tests/data/csv.csv",
		"updated the expectation of write in tests/data/json.json",
		"updated the expectation of write in " + filepath.ToSlash(filepath.Join(tests, "yaml.test.yaml")),
		"not updated: the test failed before the comparison",
		"5 tests: 0 passed, 4 failed, 1 with errors, 3 updated",
		"the pipeline failed: transform \"calc\"",
	} {
		if !strings.Contains(out, s) {
			t.Errorf("output lacks %q:\n%s", s, out)
		}
	}
	for file, golden := range map[string]string{
		"tests/yaml.test.yaml": "update-yaml.golden", "tests/data/csv.csv": "update-csv.golden",
		"tests/data/json.json": "update-json.golden",
	} {
		got, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(file)))
		if err != nil {
			t.Fatal(err)
		}
		compareTestGolden(t, filepath.Join("testdata", golden), strings.ReplaceAll(string(got), "\r", "<CR>"))
	}
	if _, err := os.Stat(filepath.Join(dir, "tests", "data", "missing.csv")); !os.IsNotExist(err) {
		t.Errorf("a test that failed before the comparison wrote its file: %v", err)
	}
	if got, _ := os.ReadFile(filepath.Join(tests, "early", "fails.test.yaml")); !strings.HasSuffix(string(got), "    records: [{ nr: 1 }]\n") {
		t.Errorf("a test whose run failed was updated:\n%s", got)
	}

	code, out, _ = run(t, "test", tests)
	if code != 1 || !strings.Contains(out, "5 tests: 3 passed, 1 failed, 1 with errors") || !strings.Contains(out, "FAILED "+filepath.ToSlash(filepath.Join(tests, "early", "fails.test.yaml"))) {
		t.Errorf("after --update: exit code %d, want 1 with 3 passed:\n%s", code, out)
	}
	code, out, _ = run(t, "test", "--update", filepath.Join(tests, "csv.test.yaml"))
	if code != 0 || !strings.Contains(out, "1 test: 1 passed, 0 failed, 0 with errors, 0 updated") {
		t.Errorf("--update of a test that passes: exit code %d, want 0:\n%s", code, out)
	}
}

// TestTestUpdateOutside: --update does not write outside the project folder; a file of
// test data outside it is an error before the run.
func TestTestUpdateOutside(t *testing.T) {
	dir := testProject(t, map[string]string{
		"tests/out.test.yaml": testFileHead + "pipeline: count\nexpect:\n  out:\n    file: ../outside.csv\n",
	})
	outside := filepath.Join(filepath.Dir(dir), "outside.csv")
	if err := os.WriteFile(outside, []byte("nr\n1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, errOut := run(t, "test", "--update", filepath.Join(dir, "tests"))
	if code != 1 || !strings.Contains(out, "ERROR") || strings.Contains(out, "updated the expectation") {
		t.Errorf("exit code %d, want 1 with an error and nothing updated:\n%s%s", code, out, errOut)
	}
	if got, _ := os.ReadFile(outside); string(got) != "nr\n1\n" {
		t.Errorf("the file outside the project was changed: %q", got)
	}
}

// TestTestUpdateWorkflow: --update writes outputs with fixed values into the test file;
// a test with other differences still fails, and one whose status differs writes nothing.
func TestTestUpdateWorkflow(t *testing.T) {
	flow := `kind: Workflow
apiVersion: runnel/v1
outputs:
  - { name: COUNT, type: int, value: "{{ len(results.fetch.output) }}" }
  - { name: FIRST, value: "{{ results.fetch.output[0] }}" }
  - { name: ALL, type: json, value: "{{ toJSON(results.fetch.output) }}" }
actions:
  - { id: start, type: core.start }
  - { id: fetch, type: http.request, with: { url: "https://example.invalid" } }
  - { id: done, type: core.log, with: { message: done } }
links:
  - { from: start, to: fetch }
  - { from: fetch, to: done }
`
	head := testFileHead + "workflow: fetch\nmocks:\n  fetch:\n    output: [a, b]\n"
	dir := testProject(t, map[string]string{
		"workflows/fetch.workflow.yaml": flow,
		"tests/outputs.test.yaml": strings.ReplaceAll(head+"expect:\n  outputs:\n    # the number\n    COUNT: 1\n"+
			"    FIRST: \"{{ value == 'a' }}\"\n    ALL: [x]\n", "\n", "\r\n"),
		"tests/ran.test.yaml":    head + "expect:\n  outputs:\n    COUNT: 1\n  skipped: [done]\n",
		"tests/status.test.yaml": head + "expect:\n  status: failed\n  outputs:\n    COUNT: 1\n",
	})
	tests := filepath.Join(dir, "tests")
	code, out, errOut := run(t, "test", "--update", tests)
	if code != 1 {
		t.Errorf("exit code %d, want 1\n%s%s", code, out, errOut)
	}
	for _, s := range []string{
		"output COUNT: expected 1, got 2",
		"output ALL: expected [\"x\"], got [\"a\",\"b\"]",
		"updated the expectation of output COUNT in " + filepath.ToSlash(filepath.Join(tests, "outputs.test.yaml")),
		"updated the expectation of output ALL in",
		"step done was not skipped (succeeded)",
		"still failing: --update writes only fixed values under outputs",
		"status: expected failed, got success",
		"not updated: the status differs; --update writes only outputs",
		"3 tests: 0 passed, 3 failed, 0 with errors, 2 updated",
	} {
		if !strings.Contains(out, s) {
			t.Errorf("output lacks %q:\n%s", s, out)
		}
	}
	got, err := os.ReadFile(filepath.Join(tests, "outputs.test.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	want := strings.ReplaceAll(head+"expect:\n  outputs:\n    # the number\n    COUNT: 2\n"+
		"    FIRST: \"{{ value == 'a' }}\"\n    ALL: [\"a\",\"b\"]\n", "\n", "\r\n")
	if string(got) != want {
		t.Errorf("outputs.test.yaml:\n%s\nwant:\n%s", got, want)
	}
	if got, _ := os.ReadFile(filepath.Join(tests, "status.test.yaml")); !strings.Contains(string(got), "COUNT: 1") {
		t.Errorf("status.test.yaml was changed:\n%s", got)
	}
	code, out, _ = run(t, "test", filepath.Join(tests, "outputs.test.yaml"))
	if code != 0 {
		t.Errorf("after --update: exit code %d, want 0\n%s", code, out)
	}
	code, out, _ = run(t, "test", "--update", filepath.Join(tests, "ran.test.yaml"))
	if code != 1 || !strings.Contains(out, "not updated: --update writes only fixed values under outputs") {
		t.Errorf("ran, its output already updated: exit code %d, want 1\n%s", code, out)
	}
}
