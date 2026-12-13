package cli

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The examples of v1.0.0 must pass validate and run the same with every 1.x (ADR 0029,
// section 7). testdata/contract/v1/examples is a fixed copy of examples/ from v1.0.0; it and
// the results below change only with a major version (docs/dev/RELEASE.md), never with
// -update: delete validate.golden or runs.golden.json to make them anew.
const (
	contractExamples        = "testdata/contract/v1/examples"
	contractExamplesValid   = "testdata/contract/v1/validate.golden"
	contractExamplesResults = "testdata/contract/v1/runs.golden.json"
)

// problemLine reads "file:line:column: severity: message" of validate.
var problemLine = regexp.MustCompile(`^(.+?:\d+:\d+): (error|warning): (.*)$`)

// TestContractExamplesValidate: validate reports no new problem in the examples of 1.0.
// Messages may change their text; the same errors stay at the same places (examples/broken
// has some on purpose), and a new warning is allowed only for something deprecated.
func TestContractExamplesValidate(t *testing.T) {
	base, err := filepath.Abs(contractExamplesValid)
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(filepath.Dir(contractExamples))
	code, out, errOut := run(t, "validate", "examples")
	if errOut != "" {
		t.Fatalf("stderr: %s", errOut)
	}
	if _, err := os.Stat(base); os.IsNotExist(err) {
		writeContractBaseline(t, base, out)
		return
	}
	data, err := os.ReadFile(base)
	if err != nil {
		t.Fatal(err)
	}
	if code != 1 { // examples/broken has errors
		t.Errorf("exit code %d, want 1", code)
	}
	was, now := validateProblems(string(data)), validateProblems(out)
	for key, msg := range now {
		if _, ok := was[key]; ok || strings.HasSuffix(key, ": warning") && strings.Contains(msg, "deprecated") {
			continue
		}
		t.Errorf("new problem in an example of 1.0: %s: %s", key, msg)
	}
	for key, msg := range was {
		if _, ok := now[key]; !ok && strings.HasSuffix(key, ": error") {
			t.Errorf("error of 1.0 no longer reported: %s: %s", key, msg)
		}
	}
}

// validateProblems maps "file:line:column: severity" to the message.
func validateProblems(out string) map[string]string {
	m := map[string]string{}
	for line := range strings.SplitSeq(strings.ReplaceAll(out, "\r\n", "\n"), "\n") {
		if p := problemLine.FindStringSubmatch(line); p != nil {
			m[filepath.ToSlash(p[1])+": "+p[2]] = p[3]
		}
	}
	return m
}

// exampleRuns are the workflows and pipelines of the examples that run without services
// outside the computer, in this order (workflows before pipelines of the same example, so
// that the database exists). Programs and PowerShell are left out: they differ by system.
var exampleRunDirs = []string{"hello", "expressions", "files", "sub-workflows", "database", "pipelines"}

var exampleRunSkip = map[string]bool{
	"hello/workflows/powershell.workflow.yaml": true,
	"hello/workflows/program.workflow.yaml":    true,
}

// exampleResult is what a run of an example gives: status and outputs, and the files it
// leaves in the example folder.
type exampleResult struct {
	Status  string         `json:"status"`
	Outputs map[string]any `json:"outputs,omitempty"`
}

// TestContractExamplesRun: the examples of 1.0 run with the same status and outputs and
// leave the same files as with 1.0. The examples run one after another in a fixed order
// (per folder first workflows, then pipelines, each sorted by name) in one copy, so later
// runs see what earlier ones left behind; "failed" and "notStarted" in the baseline are
// results of 1.0 as well (e.g. a check before the import, examples that need parameters).
func TestContractExamplesRun(t *testing.T) {
	base, err := filepath.Abs(contractExamplesResults)
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(t.TempDir(), "examples")
	if err := os.CopyFS(root, os.DirFS(contractExamples)); err != nil {
		t.Fatal(err)
	}
	before := exampleFiles(t, root)
	t.Chdir(root)

	results := map[string]exampleResult{}
	for _, dir := range exampleRunDirs {
		for _, kind := range []string{"*.workflow.yaml", "*.pipeline.yaml"} {
			files, err := filepath.Glob(filepath.Join(dir, "*", kind))
			if err != nil {
				t.Fatal(err)
			}
			slices.Sort(files)
			for _, f := range files {
				name := filepath.ToSlash(f)
				if exampleRunSkip[name] {
					continue
				}
				_, out, _ := run(t, "run", "--json", "--history", "none", f)
				var res exampleResult
				if err := json.Unmarshal([]byte(out), &res); err != nil {
					t.Fatalf("%s: %v\n%s", name, err, out)
				}
				results[name] = normalizeOutputs(res, root)
			}
		}
	}
	var created []string
	for _, f := range exampleFiles(t, root) {
		if !slices.Contains(before, f) {
			created = append(created, isoDate.ReplaceAllString(f, "<date>"))
		}
	}
	got := struct {
		Runs    map[string]exampleResult `json:"runs"`
		Created []string                 `json:"created"`
	}{results, created}
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(got); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(base); os.IsNotExist(err) {
		writeContractBaseline(t, base, b.String())
		return
	}
	want, err := os.ReadFile(base)
	if err != nil {
		t.Fatal(err)
	}
	if b.String() != strings.ReplaceAll(string(want), "\r\n", "\n") {
		t.Errorf("the examples of 1.0 run differently than with 1.0 (%s)\n--- got:\n%s\n--- want:\n%s", contractExamplesResults, b.String(), want)
	}
}

// isoDate finds dates like 2026-12-15 that examples take from the time of the run,
// milliseconds the time an action took, backslashes the separators of Windows paths (also
// doubled, when an output is JSON text with paths).
var (
	isoDate      = regexp.MustCompile(`\d{4}-\d{2}-\d{2}`)
	milliseconds = regexp.MustCompile(`\b\d+ ms\b`)
	backslashes  = regexp.MustCompile(`\\+`)
)

// normalizeOutputs writes the folder of the copy as "<examples>", paths with "/", dates
// as "<date>" and durations as "<n> ms", so that the results are the same on every
// computer and every day.
func normalizeOutputs(res exampleResult, root string) exampleResult {
	roots := []string{backslashes.ReplaceAllString(root, "/")}
	if long, err := filepath.EvalSymlinks(root); err == nil && long != root {
		roots = append(roots, backslashes.ReplaceAllString(long, "/")) // Windows: long name instead of RUNNER~1
	}
	for k, v := range res.Outputs {
		res.Outputs[k] = normalizeValue(v, roots)
	}
	return res
}

// normalizeValue normalizes every text in an output value.
func normalizeValue(v any, roots []string) any {
	switch v := v.(type) {
	case string:
		s := backslashes.ReplaceAllString(v, "/")
		for _, r := range roots {
			s = strings.ReplaceAll(s, r, "<examples>")
		}
		s = isoDate.ReplaceAllString(s, "<date>")
		return milliseconds.ReplaceAllString(s, "<n> ms")
	case []any:
		for i, e := range v {
			v[i] = normalizeValue(e, roots)
		}
	case map[string]any:
		for k, e := range v {
			v[k] = normalizeValue(e, roots)
		}
	}
	return v
}

// exampleFiles lists the files below root, relative and with "/".
func exampleFiles(t *testing.T, root string) []string {
	t.Helper()
	var files []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(root, path)
		files = append(files, filepath.ToSlash(rel))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(files)
	return files
}

// writeContractBaseline writes a missing baseline of the examples; the test fails so that
// a missing file is never taken for a pass.
func writeContractBaseline(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Fatalf("%s was missing and has been written; check it and run the test again", path)
}

func TestNormalizeOutputs(t *testing.T) {
	res := exampleResult{Outputs: map[string]any{
		"MOVED":  `["C:\\Users\\RUNNER~1\\Temp\\001\\examples\\files\\out\\done\\report.csv"]`,
		"FOLDER": `C:\Users\RUNNER~1\Temp\001\examples\files\out\archive\2026-12-15`,
		"TOOK":   []any{"succeeded after 12 ms"},
	}}
	got := normalizeOutputs(res, `C:\Users\RUNNER~1\Temp\001\examples`).Outputs
	want := map[string]any{
		"MOVED":  `["<examples>/files/out/done/report.csv"]`,
		"FOLDER": "<examples>/files/out/archive/<date>",
		"TOOK":   []any{"succeeded after <n> ms"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}
