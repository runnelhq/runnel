package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/spf13/cobra"

	"github.com/runnelhq/runnel/internal/actions"
	"github.com/runnelhq/runnel/internal/engine/pipeline"
	"github.com/runnelhq/runnel/internal/logfile"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/testrun"
	"github.com/runnelhq/runnel/internal/transforms"
)

// maxTextDiffs is the number of differences per test the text output shows (ADR 0033,
// section 4); --json shows all that were kept.
const maxTextDiffs = 20

// maxDiffValue shortens values in the text output.
const maxDiffValue = 200

type testOptions struct {
	env     string
	verbose bool
	json    bool
	update  bool
}

func newTestCommand() *cobra.Command {
	var opts testOptions
	cmd := &cobra.Command{
		Use:   "test [path]",
		Short: "Run the tests of pipelines and workflows",
		Long: "Runs tests (*" + model.TestEnding + "): a pipeline with test data instead of what its sources read,\n" +
			"compared with the expected records, or a workflow with mocks in place of steps, compared\n" +
			"with its expected status, outputs and steps (ADR 0033). Outputs of pipelines write\n" +
			"nothing; a transform or step that reaches outside the run needs test data or a mock, or\n" +
			"allowExternal in the test file.\n\n" +
			"The path is a test file or a folder (all test files below it); without a path, the\n" +
			"current folder. Tests run one after another and are not kept in the run history.\n" +
			"--environment overrides the environment of every test.\n\n" +
			"The log of a run is shown for tests that did not pass, and with -v for all.\n" +
			"--json prints the results as one JSON object on stdout and the logs on stderr.\n\n" +
			"--update writes the records a failed test got as its new expectation: into the file\n" +
			"under file (CSV or JSON, as before) or into records of the test file, whose other\n" +
			"lines and comments stay. Only transforms with differences are written; a test that\n" +
			"fails before the comparison writes nothing. For workflows, --update writes the outputs\n" +
			"with differences as fixed values under outputs; conditions, status, ran and skipped\n" +
			"stay, and a test whose status differs writes nothing. Check the changes before you\n" +
			"keep them.\n\n" +
			"Exit codes: 0 all tests passed (with --update: or all their differences were written),\n" +
			"1 a test failed or could not run,\n" +
			"2 nothing tested (invalid arguments, a path that does not exist, no test files found).",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return notChecked(runTests(cmd.Context(), cmd.OutOrStdout(), cmd.ErrOrStderr(), args, opts))
		},
	}
	cmd.Flags().StringVar(&opts.env, "environment", "", "environment of the project for all tests")
	cmd.Flags().BoolVarP(&opts.verbose, "verbose", "v", false, "show the log of every test, with every transform start and end")
	cmd.Flags().BoolVar(&opts.json, "json", false, "print the results as JSON on stdout and the logs on stderr")
	cmd.Flags().BoolVar(&opts.update, "update", false, "write what failed tests got as their new expectation")
	return cmd
}

// isTestFile reports whether a file is a test (*.test.yaml, ADR 0033).
func isTestFile(file string) bool {
	return model.KindOf(file) == model.KindTest
}

// test checks a test file: its fields, and against its project its target, the
// transforms it names and the files of its test data (ADR 0033).
func (v *validator) test(file string) error {
	t, err := model.LoadTest(file)
	if err != nil {
		diags, ok := errors.AsType[model.Errors](err)
		if !ok {
			return err
		}
		v.report(diags)
		return nil
	}
	root, found, err := model.FindProjectDir(filepath.Dir(file))
	if err != nil {
		return err
	}
	if !found {
		v.report(model.Errors{{File: filepath.ToSlash(file), Msg: fmt.Sprintf("a test needs a project: no %s in its folder or above", model.ProjectFile)}})
		return nil
	}
	if _, _, err := v.project(root); err != nil {
		return err
	}
	v.report(testrun.Check(t, v.scan(root), v.transforms))
	return nil
}

// testOutcome is the result of a test in the output of runnel test --json.
type testOutcome struct {
	File       string         `json:"file"`
	Name       string         `json:"name,omitempty"`
	Target     *testTarget    `json:"target,omitempty"`
	Status     string         `json:"status"`
	DurationMs int64          `json:"durationMs"`
	Error      string         `json:"error,omitempty"`
	Problems   []runProblem   `json:"problems,omitempty"`
	Diffs      []testrun.Diff `json:"diffs,omitempty"`
	DiffCount  int            `json:"diffCount,omitempty"`
	// Updated are the expectations --update wrote.
	Updated []testrun.Updated `json:"updated,omitempty"`
	// resolved: Updated covers every difference, the test no longer counts as failed.
	resolved bool
}

type testTarget struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
}

// testReport is the output of runnel test --json.
type testReport struct {
	Tests  []testOutcome `json:"tests"`
	Passed int           `json:"passed"`
	Failed int           `json:"failed"`
	Errors int           `json:"errors"`
	// Updated counts the failed tests whose expectations --update wrote.
	Updated int `json:"updated"`
}

// runTests runs the tests below the path of args. A test that did not pass ends with
// errExitCode(1); other errors mean nothing was tested.
func runTests(ctx context.Context, out, errOut io.Writer, args []string, opts testOptions) error {
	path := "."
	if len(args) > 0 {
		path = args[0]
	}
	files, err := findTests(path)
	if err != nil {
		return err
	}
	if len(files) == 0 {
		return fmt.Errorf("no test files (*%s) found in %s", model.TestEnding, path)
	}
	logOut := out
	if opts.json {
		logOut = errOut
	}
	report := testReport{Tests: []testOutcome{}}
	unresolved := 0 // failed tests whose differences --update did not all write
	for _, file := range files {
		o := runTest(ctx, logOut, file, opts)
		report.Tests = append(report.Tests, o)
		switch o.Status {
		case testrun.Passed:
			report.Passed++
		case testrun.Failed:
			report.Failed++
			if len(o.Updated) > 0 {
				report.Updated++
			}
			if !o.resolved {
				unresolved++
			}
		default:
			report.Errors++
		}
		if ctx.Err() != nil {
			break
		}
	}
	if opts.json {
		_ = writeJSON(out, report)
	} else {
		updated := ""
		if opts.update {
			updated = fmt.Sprintf(", %d updated", report.Updated)
		}
		_, _ = fmt.Fprintf(out, "%s: %d passed, %d failed, %d with errors%s\n", plural(len(report.Tests), "test"), report.Passed, report.Failed, report.Errors, updated)
	}
	switch {
	case ctx.Err() != nil:
		return errExitCode(ExitCancelled)
	case unresolved+report.Errors > 0:
		return errExitCode(1)
	}
	return nil
}

// findTests returns the test files of a path: the file itself, or those below a folder
// (hidden folders are skipped).
func findTests(path string) ([]string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		if !isTestFile(path) {
			return nil, fmt.Errorf("%s is not a test file (*%s)", path, model.TestEnding)
		}
		return []string{path}, nil
	}
	var files []string
	err = filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case d.IsDir() && p != path && strings.HasPrefix(d.Name(), "."):
			return filepath.SkipDir
		case !d.IsDir() && isTestFile(p):
			files = append(files, p)
		}
		return nil
	})
	slices.Sort(files)
	return files, err
}

// runTest runs one test file and prints its result; the log of the run follows for a
// test that did not pass, or with -v.
func runTest(ctx context.Context, out io.Writer, file string, opts testOptions) testOutcome {
	o := testOutcome{File: filepath.ToSlash(file), Status: testrun.Error}
	var log bytes.Buffer
	res, t, root := execTest(ctx, &log, file, opts)
	if t != nil {
		kind, name := t.Target()
		o.Name, o.Target = t.Name, &testTarget{Kind: model.KindWord(kind), Name: name}
	}
	o.Status, o.Diffs, o.DiffCount, o.DurationMs = res.Status, res.Diffs, res.DiffCount, res.Duration.Milliseconds()
	if res.Err != nil {
		o.Error, o.Problems = testError(res.Err)
	}
	notUpdated := ""
	if opts.update && res.Status == testrun.Failed {
		var err error
		o.Updated, err = testrun.Update(t, res, root, file)
		switch {
		case res.NotUpdated() != "":
			notUpdated = "not updated: " + res.NotUpdated()
		case err != nil:
			// Written are only the expectations in Updated; the test stays failed.
			o.Status, o.Error = testrun.Error, "--update: "+err.Error()
		case res.Resolved(len(o.Updated)):
			o.resolved = true
		default:
			notUpdated = "still failing: --update writes only fixed values under outputs"
		}
	}
	if !opts.json {
		printOutcome(out, o, res.Duration)
		if notUpdated != "" {
			_, _ = fmt.Fprintf(out, "  %s\n", notUpdated)
		}
	}
	if opts.verbose || o.Status != testrun.Passed {
		_, _ = log.WriteTo(out)
	}
	return o
}

// execTest reads the test and runs it in its project; t is nil if it cannot be read.
// root is the project folder as passed to the run.
func execTest(ctx context.Context, log io.Writer, file string, opts testOptions) (res testrun.Result, t *model.Test, root string) {
	t, err := model.LoadTest(file)
	if err != nil {
		return testrun.Result{Status: testrun.Error, Err: err}, nil, ""
	}
	dir, found, err := model.FindProjectDir(filepath.Dir(file))
	switch {
	case err != nil:
		return testrun.Result{Status: testrun.Error, Err: err}, t, ""
	case !found:
		return testrun.Result{Status: testrun.Error, Err: fmt.Errorf("a test needs a project: no %s in its folder or above", model.ProjectFile)}, t, ""
	}
	kind, name := t.Target()
	rl, err := newRunLogger(log, runOptions{verbose: opts.verbose, log: logOptions{level: "info", format: logfile.FormatText}}, name, nil)
	if err != nil {
		return testrun.Result{Status: testrun.Error, Err: err}, t, ""
	}
	root = displayPath(dir)
	topts := testrun.Options{ProjectDir: root, Env: opts.env, Registry: transforms.Builtin(), Secrets: userSecrets()}
	if kind == model.KindWorkflow {
		topts.Actions, topts.WorkflowObserver = actions.Builtin(), rl.event
		return testrun.Workflow(ctx, t, topts), t, root
	}
	logger := &pipelineLogger{runLogger: *rl}
	topts.Observer = func(e pipeline.Event) { logger.event(e) }
	return testrun.Pipeline(ctx, t, topts), t, root
}

// testError returns the text of the error of a test and the problems in files it names.
func testError(err error) (string, []runProblem) {
	var diags model.Errors
	if d, ok := errors.AsType[*model.Error](err); ok {
		diags = model.Errors{d}
	} else if ds, ok := errors.AsType[model.Errors](err); ok {
		diags = ds
	}
	if len(diags) == 0 {
		return err.Error(), nil
	}
	problems := make([]runProblem, 0, len(diags))
	for _, d := range diags {
		problems = append(problems, runProblem{File: filepath.ToSlash(d.File), Line: d.Pos.Line, Column: d.Pos.Column,
			Path: d.Path, Severity: d.Severity.String(), Message: d.Msg})
	}
	return plural(len(diags), "problem") + " in files", problems
}

// printOutcome prints the result of a test with its problems and at most maxTextDiffs
// differences.
func printOutcome(out io.Writer, o testOutcome, d time.Duration) {
	p := &printer{w: out}
	target := ""
	if o.Target != nil {
		target = fmt.Sprintf(" (%s %s)", o.Target.Kind, o.Target.Name)
	}
	p.printf("%s %s%s %s\n", strings.ToUpper(o.Status), o.File, target, d.Round(time.Millisecond))
	if len(o.Problems) > 0 {
		for _, pr := range o.Problems {
			loc := pr.File
			if pr.Line > 0 {
				loc = fmt.Sprintf("%s:%d:%d", loc, pr.Line, pr.Column)
			}
			p.printf("  %s: %s: %s\n", loc, pr.Severity, pr.Message)
		}
	} else if o.Error != "" {
		p.printf("  %s\n", o.Error)
	}
	for i, d := range o.Diffs {
		if i == maxTextDiffs {
			break
		}
		p.printf("  %s\n", diffText(d))
	}
	if n := o.DiffCount - min(len(o.Diffs), maxTextDiffs); n > 0 {
		p.printf("  … and %d more (all with --json, up to %d per transform)\n", n, testrun.MaxDiffs)
	}
	for _, u := range o.Updated {
		what := u.Transform
		if u.Output != "" {
			what = "output " + u.Output
		}
		p.printf("  updated the expectation of %s in %s\n", what, filepath.ToSlash(u.File))
	}
}

// diffText describes a difference in a line.
func diffText(d testrun.Diff) string {
	at := fmt.Sprintf("%s row %d", d.Transform, d.Row)
	switch d.Kind {
	case testrun.DiffStatus:
		return fmt.Sprintf("status: expected %s, got %s", d.Expected, d.Got)
	case testrun.DiffOutput:
		if d.Got == nil {
			return fmt.Sprintf("output %s: missing (expected %s)", d.Field, diffValue(d.Expected))
		}
		return fmt.Sprintf("output %s: expected %s, got %s", d.Field, diffValue(d.Expected), diffValue(d.Got))
	case testrun.DiffNotRan:
		return fmt.Sprintf("step %s did not run (%s)", d.Step, d.Got)
	case testrun.DiffNotSkipped:
		return fmt.Sprintf("step %s was not skipped (%s)", d.Step, d.Got)
	case testrun.DiffValue:
		return fmt.Sprintf("%s field %s: expected %s, got %s", at, d.Field, diffValue(d.Expected), diffValue(d.Got))
	case testrun.DiffMissingField:
		return fmt.Sprintf("%s: missing field %s (expected %s)", at, d.Field, diffValue(d.Expected))
	case testrun.DiffExtraField:
		return fmt.Sprintf("%s: extra field %s (got %s)", at, d.Field, diffValue(d.Got))
	case testrun.DiffMissing:
		return fmt.Sprintf("%s: missing record %s", at, diffValue(d.Expected))
	default:
		return fmt.Sprintf("%s: extra record %s", at, diffValue(d.Got))
	}
}

// diffValue writes a value as JSON, shortened to maxDiffValue characters.
func diffValue(v any) string {
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return fmt.Sprint(v)
	}
	s := strings.TrimSuffix(b.String(), "\n")
	if utf8.RuneCountInString(s) > maxDiffValue {
		s = string([]rune(s)[:maxDiffValue]) + "…"
	}
	return s
}
