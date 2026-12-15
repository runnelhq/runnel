package cli

import (
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var (
	// The parts of the output of runnel test that change from run to run: durations,
	// times of log lines and run ids.
	testDuration = regexp.MustCompile(`(test\.yaml \(pipeline \w+\)) [0-9.]+(µs|ms|s|m)`)
	testLogTime  = regexp.MustCompile(`(?m)^\d\d:\d\d:\d\d\.\d{3} `)
	testRunID    = regexp.MustCompile(`run [0-9A-Z]{26}`)
	testMs       = regexp.MustCompile(`"durationMs": \d+`)
	testLogIn    = regexp.MustCompile(` in [0-9.hmsµ]+$`)
)

func normalizeTestOutput(s string) string {
	s = testDuration.ReplaceAllString(s, "$1 <duration>")
	s = testLogTime.ReplaceAllString(s, "<time> ")
	s = testRunID.ReplaceAllString(s, "run <id>")
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = testLogIn.ReplaceAllString(l, " in <duration>")
	}
	s = strings.Join(lines, "\n")
	return testMs.ReplaceAllString(s, `"durationMs": 0`)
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
	if *update {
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
		{"workflow", []string{filepath.Join(dir, "tests", "flow.test.yaml")}, 1, []string{"ERROR", "tests of workflows are not supported yet"}},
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
