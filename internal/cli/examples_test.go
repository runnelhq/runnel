package cli

import (
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The tests in this file change a copy of an example the way the manual tests of
// docs/TESTPLAN.md do ("in a copy of … change … and run validate") and check what
// a user sees: the message with its position and the exit code.

// copyExample copies examples/<name> into a temporary folder and returns that folder.
func copyExample(t *testing.T, name string) string {
	t.Helper()
	src := filepath.Join("..", "..", "examples", name)
	dst := filepath.Join(t.TempDir(), name)
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	return dst
}

// editFile replaces old by repl in a file of the copy; old must occur exactly once,
// so that a changed example fails the test instead of testing nothing.
func editFile(t *testing.T, dir, file, old, repl string) {
	t.Helper()
	path := filepath.Join(dir, filepath.FromSlash(file))
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(data), old); n != 1 {
		t.Fatalf("%s: %q occurs %d times, want once", file, old, n)
	}
	if err := os.WriteFile(path, []byte(strings.Replace(string(data), old, repl, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestExampleTypos: typing errors in a copy of an example are reported with file,
// line and column, and "run" does not start (W28, W30, W37, W40–W42).
func TestExampleTypos(t *testing.T) {
	for _, tt := range []struct {
		test, example, file, old, repl string
		want                           []string
	}{
		{
			"W28", "expressions", "workflows/orders.workflow.yaml",
			`{ from: check, to: many, when: "{{ params.ORDERS`, `{ from: check, to: many, when: "{{ parms.ORDERS`,
			[]string{"orders.workflow.yaml:42:", "error:", "unknown name"},
		},
		{
			"W30", "sub-workflows", "workflows/nightly.workflow.yaml", "REGION: north", "REGON: north",
			[]string{"nightly.workflow.yaml:", "error:", "parameter REGON is not declared"},
		},
		{
			"W37", "pipelines", "pipelines/orders.pipeline.yaml", "record.Betrag >=", "record.Betrg >=",
			[]string{"orders.pipeline.yaml:38:", "error:", `field "Betrg" does not exist in the incoming records (did you mean "Betrag"?)`},
		},
		{
			"W40", "pipelines", "pipelines/segments.pipeline.yaml", "> 0 }}\", to: standard }", "> 0 }}\", to: standart }",
			[]string{"segments.pipeline.yaml:", "error:", `no data link leads to "standart" (did you mean "standard"?)`},
		},
		{
			"W41 copies", "pipelines", "pipelines/parallel.pipeline.yaml",
			"type: core.generate-rows\n", "type: core.generate-rows\n    copies: 2\n",
			[]string{"parallel.pipeline.yaml:", "error:", "core.generate-rows cannot run in several copies"},
		},
		{
			"W41 strict", "pipelines", "pipelines/parallel.pipeline.yaml", "      numberField: n\n", "",
			[]string{"parallel.pipeline.yaml:", "error:", `field "n" does not exist`},
		},
		{
			"W42", "pipelines", "workflows/import.workflow.yaml", "        BATCH: ${BATCH}\n", "        BATCH: ${BATCH}\n        BATCHES: 1\n",
			[]string{"import.workflow.yaml:", "error:",
				"parameter BATCHES is not declared by pipeline pipelines/customers.pipeline.yaml (declared: BATCH, OUTPUT, REJECTED)"},
		},
	} {
		t.Run(tt.test, func(t *testing.T) {
			dir := copyExample(t, tt.example)
			editFile(t, dir, tt.file, tt.old, tt.repl)
			code, out, errOut := run(t, "validate", dir)
			if code != 1 {
				t.Errorf("validate: exit code %d, want %d", code, 1)
			}
			for _, want := range tt.want {
				if !strings.Contains(out, want) {
					t.Errorf("validate: missing %q in:\n%s%s", want, out, errOut)
				}
			}
			if code, out, errOut := run(t, "run", "--history", "none", filepath.Join(dir, filepath.FromSlash(tt.file))); code != exitUsage {
				t.Errorf("run: exit code %d, want %d:\n%s%s", code, exitUsage, out, errOut)
			}
		})
	}
}

// TestExampleDisabledLink (W33): with the link pause → done disabled the workflow
// succeeds with a warning, and validate reports done as unreachable.
func TestExampleDisabledLink(t *testing.T) {
	dir := copyExample(t, "hello")
	editFile(t, dir, "workflows/hello.workflow.yaml", "{ from: pause, to: done }", "{ from: pause, to: done, disabled: true }")
	file := filepath.Join(dir, "workflows", "hello.workflow.yaml")
	code, out, errOut := run(t, "run", "--history", "none", file)
	if code != 0 || !strings.Contains(out, `WARN  workflow ended without reaching its end action "done" (no link led there)`) {
		t.Errorf("run: exit code %d:\n%s%s", code, out, errOut)
	}
	want := `hello.workflow.yaml:25:9: warning: action "done" is not reachable from the start action "start" and will never run`
	if code, out, _ := run(t, "validate", file); code != 0 || !strings.Contains(out, want) {
		t.Errorf("validate: exit code %d, missing %q in:\n%s", code, want, out)
	}
}

// TestRunParallelWorkflowExample (W7, W8): both branches run at the same time and combine
// waits for both; a failing branch reaches report-error and the workflow succeeds.
func TestRunParallelWorkflowExample(t *testing.T) {
	chdirRepoRoot(t)
	file := "examples/hello/workflows/parallel.workflow.yaml"
	code, out, errOut := run(t, "run", "-v", "--history", "none", "--param", "DELAY_A=300ms", "--param", "DELAY_B=100ms", file)
	if code != 0 {
		t.Fatalf("exit code %d:\n%s%s", code, out, errOut)
	}
	startA := strings.Index(out, "[fetch-a] started")
	startB := strings.Index(out, "[fetch-b] started")
	doneA := strings.Index(out, "[fetch-a] succeeded")
	combine := strings.Index(out, "[combine] Both branches are done")
	if startA < 0 || startB < 0 || doneA < 0 || combine < 0 || startB > doneA || combine < doneA {
		t.Errorf("order of the branches:\n%s", out)
	}
	if !strings.Contains(out, "[report-error] skipped") {
		t.Errorf("report-error not skipped:\n%s", out)
	}

	code, out, errOut = run(t, "run", "--history", "none", "--param", "DELAY_A=100ms", "--param", "DELAY_B=oops", file)
	if code != 0 {
		t.Fatalf("DELAY_B=oops: exit code %d:\n%s%s", code, out, errOut)
	}
	for _, want := range []string{"[fetch-b] failed", "[report-error] A branch failed", "[combine] Both branches are done", `workflow "parallel" succeeded`} {
		if !strings.Contains(out, want) {
			t.Errorf("DELAY_B=oops: missing %q in:\n%s", want, out)
		}
	}
}

// TestRunFilesExampleUpperCase (W29): on Windows the pattern of file.copy matches
// ORDERS-3.CSV regardless of case, like Explorer; elsewhere only the lower case files.
func TestRunFilesExampleUpperCase(t *testing.T) {
	dir := copyExample(t, "files")
	if err := os.WriteFile(filepath.Join(dir, "inbox", "ORDERS-3.CSV"), []byte("id;amount\n3;9.95\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	want := "2"
	if runtime.GOOS == "windows" {
		want = "3"
	}
	archive := t.TempDir()
	code, out, errOut := run(t, "run", "--history", "none", "--param", "ARCHIVE="+archive, filepath.Join(dir, "workflows", "archive.workflow.yaml"))
	if code != 0 || !strings.Contains(out, "[copy] copied "+want+" files to ") || !strings.Contains(out, `output FILES = "`+want+`"`) {
		t.Errorf("exit code %d:\n%s%s", code, out, errOut)
	}
}

// TestRunForEachExampleFailure (W45): a file with an invalid amount fails its entry,
// the other files still run (stopOnError: false), and the workflow fails at the end.
func TestRunForEachExampleFailure(t *testing.T) {
	dir := copyExample(t, "pipelines")
	bad := "Nr;Kunde;Betrag;Datum\n2003;Klein KG;viel;20.11.2026\n"
	if err := os.WriteFile(filepath.Join(dir, "inbox", "orders-2026-11-20.csv"), []byte(bad), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, errOut := run(t, "run", "--history", "none", filepath.Join(dir, "workflows", "each-file.workflow.yaml"))
	if code != 1 {
		t.Errorf("exit code %d, want %d", code, 1)
	}
	for _, want := range []string{"[1/3] total/read: read 2 rows", "[2/3] total/read: read 3 rows", "1 of 3 entries failed; first: entry"} {
		if !strings.Contains(out+errOut, want) {
			t.Errorf("missing %q in:\n%s%s", want, out, errOut)
		}
	}
}

// TestRunBrokenFields (W35): run does not start a pipeline with an unknown field.
func TestRunBrokenFields(t *testing.T) {
	chdirRepoRoot(t)
	code, out, errOut := run(t, "run", "--history", "none", "examples/broken/fields.pipeline.yaml")
	if want := `field "amout" does not exist in the incoming records (did you mean "amount"?)`; code != exitUsage || !strings.Contains(out+errOut, want) {
		t.Errorf("exit code %d, want %d and %q:\n%s%s", code, exitUsage, want, out, errOut)
	}
}

// TestRunWithoutErrorLink (W39): without the error link of types, the record that is
// not a number stops the pipeline with its message.
func TestRunWithoutErrorLink(t *testing.T) {
	dir := copyExample(t, "pipelines")
	editFile(t, dir, "pipelines/customers.pipeline.yaml", "  - { from: types, to: rejected, type: error }\n", "")
	code, out, errOut := run(t, "run", "--history", "none", "--param", "OUTPUT="+filepath.Join(t.TempDir(), "crm.csv"),
		filepath.Join(dir, "pipelines", "customers.pipeline.yaml"))
	if want := `record 4, field "umsatz": "k. A." is not a number`; code != 1 || !strings.Contains(out+errOut, want) {
		t.Errorf("exit code %d, want 1 and %q:\n%s%s", code, want, out, errOut)
	}
}
