package model

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/goccy/go-yaml/ast"

	"github.com/runnelhq/runnel/internal/expr"
)

// KindTest is the kind of the files *.test.yaml (ADR 0033).
const KindTest = "Test"

// TestEnding is the ending of the file of a test.
const TestEnding = ".test.yaml"

// DefaultTestTimeout ends a test without timeout.
const DefaultTestTimeout = 5 * time.Minute

// Orders of the comparison of expected records (expect.<id>.order).
const (
	// OrderExact compares the records one by one in their order (the default).
	OrderExact = "exact"
	// OrderAny compares the records regardless of their order.
	OrderAny = "any"
)

// Expected status of a workflow under test (expect.status).
const (
	TestSuccess = "success"
	TestFailed  = "failed"
)

// Test is the content of a file <name>.test.yaml (ADR 0033): a workflow or a pipeline
// with fixed inputs and the expected result.
type Test struct {
	Kind       string `yaml:"kind" json:"kind" doc:"Type of the file" schema:"required,enum=Test"`
	APIVersion string `yaml:"apiVersion" json:"apiVersion" doc:"Version of the file format" schema:"required,enum=runnel/v1"`
	// Name comes from the file name, e.g. even for even.test.yaml.
	Name        string `yaml:"-" json:"name"`
	Description string `yaml:"description,omitempty" json:"description,omitempty" doc:"What the test checks"`
	// Workflow or Pipeline names what the test runs: exactly one of them, by name.
	Workflow string `yaml:"workflow,omitempty" json:"workflow,omitempty" doc:"Workflow to test, by name; a test runs either a workflow or a pipeline" schema:"example=import"`
	Pipeline string `yaml:"pipeline,omitempty" json:"pipeline,omitempty" doc:"Pipeline to test, by name; a test runs either a workflow or a pipeline" schema:"example=count"`
	// Params are the parameter values of the run.
	Params map[string]any `yaml:"params,omitempty" json:"params,omitempty" doc:"Values for the parameters of the target, by name"`
	// Environment of the run; empty: the project's default environment.
	Environment string `yaml:"environment,omitempty" json:"environment,omitempty" doc:"Environment of the run; empty: the default environment of the project" schema:"example=dev"`
	// Timeout ends the test; empty: DefaultTestTimeout.
	Timeout Duration `yaml:"timeout,omitempty" json:"timeout,omitempty" doc:"Time after which the test fails, e.g. 30s or 5m" schema:"default=5m"`
	// Inputs replace what transforms of a pipeline read, by transform id.
	Inputs map[string]TestData `yaml:"inputs,omitempty" json:"inputs,omitempty" doc:"Pipeline: test data instead of what a transform reads, by transform id"`
	// Mocks replace steps of a workflow, by step id.
	Mocks map[string]TestMock `yaml:"mocks,omitempty" json:"mocks,omitempty" doc:"Workflow: fixed results instead of running a step, by step id"`
	// AllowExternal lists steps or transforms that really run although they act outside.
	AllowExternal []string `yaml:"allowExternal,omitempty" json:"allowExternal,omitempty" doc:"Steps or transforms that really run although they reach outside (send, write, call)"`
	// Expect is read into ExpectRecords (pipeline) or ExpectRun (workflow).
	Expect any `yaml:"expect,omitempty" json:"expect,omitempty" doc:"Pipeline: expected records by transform id; workflow: status, outputs, ran and skipped"`

	// ExpectRecords are the expected records of a pipeline, by transform id.
	ExpectRecords map[string]TestData `yaml:"-" json:"-"`
	// ExpectRun is the expected result of a workflow.
	ExpectRun *TestRun `yaml:"-" json:"-"`

	src *source
}

// TestData are records for a test: from a file in the project (CSV or JSON), written in
// the test file, or (inputs only) read by the source itself from another file (path).
type TestData struct {
	File    string           `yaml:"file,omitempty" json:"file,omitempty" doc:"CSV file with a header line or JSON file with a list of objects, relative to the project folder"`
	Records []map[string]any `yaml:"records,omitempty" json:"records,omitempty" doc:"Records written in the test file"`
	Path    string           `yaml:"path,omitempty" json:"path,omitempty" doc:"inputs only: file the source reads with its own settings instead of its path, relative to the project folder"`
	// Order, Tolerance and Ignore belong to expect.
	Order     string   `yaml:"order,omitempty" json:"order,omitempty" doc:"expect only: exact compares the records in their order, any regardless of it" schema:"enum=exact|any,default=exact"`
	Tolerance float64  `yaml:"tolerance,omitempty" json:"tolerance,omitempty" doc:"expect only: largest difference between numbers that still counts as equal" schema:"default=0"`
	Ignore    []string `yaml:"ignore,omitempty" json:"ignore,omitempty" doc:"expect only: fields that are not compared"`

	// HasRecords is set when the field records is given, also as an empty list.
	HasRecords bool `yaml:"-" json:"-"`
}

// TestMock is the fixed result of a step of a workflow: an output or an error.
type TestMock struct {
	Output any    `yaml:"output,omitempty" json:"output,omitempty" doc:"Value the step gives as results.<id>.output"`
	Error  string `yaml:"error,omitempty" json:"error,omitempty" doc:"The step fails with this text"`

	// HasOutput is set when the field output is given, also as null.
	HasOutput bool `yaml:"-" json:"-"`
}

// TestRun is the expected result of a workflow.
type TestRun struct {
	Status  string         `yaml:"status,omitempty" json:"status,omitempty" doc:"Expected end of the run" schema:"enum=success|failed,default=success"`
	Outputs map[string]any `yaml:"outputs,omitempty" json:"outputs,omitempty" doc:"Expected outputs of the workflow: a value or a condition {{ … }} with value"`
	Ran     []string       `yaml:"ran,omitempty" json:"ran,omitempty" doc:"Steps that must have run"`
	Skipped []string       `yaml:"skipped,omitempty" json:"skipped,omitempty" doc:"Steps that must have been skipped"`
}

// ParseTest parses a test from YAML and checks its fields; name is used in messages.
// The ids and files it names are checked with the project and the target.
func ParseTest(name string, data []byte) (*Test, error) {
	return parseFile(readFile(name, data, func(s *source) *Test { return &Test{src: s} }))
}

// LoadTest reads and parses a test file.
func LoadTest(path string) (*Test, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return ParseTest(filepath.ToSlash(path), data)
}

// File returns the name of the file as given to ParseTest.
func (t *Test) File() string { return t.src.name }

// ErrorAt creates an error located at a YAML path of the test file, e.g. "$.inputs.read".
func (t *Test) ErrorAt(path, format string, args ...any) *Error {
	return t.src.errorf(path, format, args...)
}

// Target returns the kind (Workflow or Pipeline) and the name of what the test runs.
func (t *Test) Target() (kind, name string) {
	if t.Pipeline != "" && t.Workflow == "" {
		return KindPipeline, t.Pipeline
	}
	return KindWorkflow, t.Workflow
}

// TargetField returns the YAML path of the field that names the target.
func (t *Test) TargetField() string {
	kind, _ := t.Target()
	return "$." + KindWord(kind)
}

func (t *Test) validate() error {
	s := t.src
	errs := checkHeader(s, t.Kind, KindTest, t.APIVersion)
	t.Name = strings.TrimSuffix(baseName(s.name), TestEnding)
	if strings.HasSuffix(baseName(s.name), TestEnding) && !ValidName(t.Name) {
		errs = append(errs, &Error{File: s.name, Msg: fmt.Sprintf("invalid test name %q in the file name (%s)", t.Name, nameRule)})
	}
	errs = append(errs, t.checkTarget()...)
	for _, key := range slices.Sorted(maps.Keys(t.Params)) {
		if v, ok := t.Params[key].(string); ok && expr.Contains(v) {
			errs = append(errs, s.errorf(keyPath("$.params", key), "parameter %s: expressions {{ … }} are not supported in tests; use a fixed value or ${…}", key))
		}
	}
	if v, err := t.Timeout.Value(); err != nil || (t.Timeout != "" && v == 0) || t.Timeout.Deferred() {
		errs = append(errs, s.errorf("$.timeout", "timeout must be a fixed duration greater than 0, e.g. 30s or 5m"))
	}
	errs = append(errs, t.checkAllowExternal()...)
	kind, _ := t.Target()
	top := entries(unwrap(s.body))
	if kind == KindPipeline {
		errs = append(errs, t.checkPipelineParts(top)...)
	} else {
		errs = append(errs, t.checkWorkflowParts(top)...)
	}
	if len(errs) > 0 {
		errs.Sort()
		return errs
	}
	return nil
}

// checkTarget checks that the test names exactly one workflow or pipeline, by name.
func (t *Test) checkTarget() Errors {
	switch {
	case t.Workflow == "" && t.Pipeline == "":
		return Errors{t.src.errorf("$", "missing what to test: give workflow: <name> or pipeline: <name>")}
	case t.Workflow != "" && t.Pipeline != "":
		return Errors{t.src.errorf("$.pipeline", "a test runs either a workflow or a pipeline, not both; remove workflow or pipeline")}
	}
	kind, name := t.Target()
	if msg := CheckRefName(kind, name); msg != "" {
		return Errors{t.src.errorf(t.TargetField(), "%s", msg)}
	}
	return nil
}

func (t *Test) checkAllowExternal() Errors {
	var errs Errors
	seen := map[string]bool{}
	for i, id := range t.AllowExternal {
		p := fmt.Sprintf("$.allowExternal[%d]", i)
		switch {
		case id == "":
			errs = append(errs, t.src.errorf(p, "allowExternal: empty id"))
		case seen[id]:
			errs = append(errs, t.src.errorf(p, "allowExternal: %s is named twice", id))
		}
		seen[id] = true
	}
	return errs
}

// checkPipelineParts checks inputs and expect of a pipeline; mocks belong to workflows.
func (t *Test) checkPipelineParts(top []*ast.MappingValueNode) Errors {
	var errs Errors
	if len(t.Mocks) > 0 {
		errs = append(errs, t.src.errorf("$.mocks", "mocks replace steps of a workflow; in a pipeline give test data under inputs"))
	}
	for _, id := range keys(valueOf(top, "inputs")) {
		d := t.Inputs[id]
		d.HasRecords = hasField(valueOf(top, "inputs"), id, "records")
		t.Inputs[id] = d
		errs = append(errs, t.checkData(keyPath("$.inputs", id), d, true)...)
	}
	n := valueOf(top, "expect")
	if n == nil {
		return errs
	}
	if err := t.src.decodeNode(n, &t.ExpectRecords); err != nil {
		return append(errs, asErrors(err)...)
	}
	for _, id := range keys(n) {
		d := t.ExpectRecords[id]
		d.HasRecords = hasField(n, id, "records")
		t.ExpectRecords[id] = d
		errs = append(errs, t.checkData(keyPath("$.expect", id), d, false)...)
	}
	return errs
}

// checkWorkflowParts checks mocks and expect of a workflow; inputs belong to pipelines.
func (t *Test) checkWorkflowParts(top []*ast.MappingValueNode) Errors {
	var errs Errors
	if len(t.Inputs) > 0 {
		errs = append(errs, t.src.errorf("$.inputs", "inputs replace what transforms of a pipeline read; in a workflow give fixed results under mocks"))
	}
	mocks := valueOf(top, "mocks")
	for _, id := range keys(mocks) {
		m := t.Mocks[id]
		m.HasOutput = hasField(mocks, id, "output")
		t.Mocks[id] = m
		p := keyPath("$.mocks", id)
		switch {
		case m.HasOutput && hasField(mocks, id, "error"):
			errs = append(errs, t.src.errorf(p, "mock of %s: give either output or error, not both", id))
		case !m.HasOutput && m.Error == "":
			errs = append(errs, t.src.errorf(p, "mock of %s: give output (the result of the step) or error (the text it fails with)", id))
		}
	}
	n := valueOf(top, "expect")
	if n == nil {
		return errs
	}
	t.ExpectRun = &TestRun{}
	if err := t.src.decodeNode(n, t.ExpectRun); err != nil {
		return append(errs, asErrors(err)...)
	}
	return append(errs, t.checkRun()...)
}

func (t *Test) checkRun() Errors {
	var errs Errors
	r := t.ExpectRun
	if r.Status != "" && r.Status != TestSuccess && r.Status != TestFailed {
		errs = append(errs, t.src.errorf("$.expect.status", "unknown status %q (expected success or failed)", r.Status))
	}
	ran := map[string]bool{}
	for i, id := range r.Ran {
		if ran[id] {
			errs = append(errs, t.src.errorf(fmt.Sprintf("$.expect.ran[%d]", i), "ran: %s is named twice", id))
		}
		ran[id] = true
	}
	skipped := map[string]bool{}
	for i, id := range r.Skipped {
		p := fmt.Sprintf("$.expect.skipped[%d]", i)
		switch {
		case ran[id]:
			errs = append(errs, t.src.errorf(p, "skipped: %s is also under ran; a step either runs or is skipped", id))
		case skipped[id]:
			errs = append(errs, t.src.errorf(p, "skipped: %s is named twice", id))
		}
		skipped[id] = true
	}
	return errs
}

// checkData checks test data under inputs (in) or expect.
func (t *Test) checkData(p string, d TestData, in bool) Errors {
	var errs Errors
	given := 0
	for _, set := range []bool{d.File != "", d.HasRecords, in && d.Path != ""} {
		if set {
			given++
		}
	}
	switch {
	case !in && d.Path != "":
		errs = append(errs, t.src.errorf(p+".path", "path is only for inputs; give the expected records with file or records"))
	case given == 0 && in:
		errs = append(errs, t.src.errorf(p, "give the test data with file, records or path"))
	case given == 0:
		errs = append(errs, t.src.errorf(p, "give the expected records with file or records"))
	case given > 1:
		errs = append(errs, t.src.errorf(p, "give only one of file, records and path"))
	}
	if d.File != "" {
		errs = append(errs, t.checkDataPath(p+".file", d.File, true)...)
	}
	if in && d.Path != "" {
		errs = append(errs, t.checkDataPath(p+".path", d.Path, false)...)
	}
	if in {
		for _, f := range []struct {
			set  bool
			name string
		}{{d.Order != "", "order"}, {d.Tolerance != 0, "tolerance"}, {len(d.Ignore) > 0, "ignore"}} {
			if f.set {
				errs = append(errs, t.src.errorf(p+"."+f.name, "%s is only for expect", f.name))
			}
		}
		return errs
	}
	if d.Order != "" && d.Order != OrderExact && d.Order != OrderAny {
		errs = append(errs, t.src.errorf(p+".order", "unknown order %q (expected exact or any)", d.Order))
	}
	if d.Tolerance < 0 {
		errs = append(errs, t.src.errorf(p+".tolerance", "tolerance must not be negative"))
	}
	return errs
}

// checkDataPath checks a file of test data: relative to the project and inside it,
// without variables; a file for test data is CSV or JSON.
func (t *Test) checkDataPath(p, file string, data bool) Errors {
	f := slash(file)
	switch {
	case strings.Contains(f, "${") || expr.Contains(f):
		return Errors{t.src.errorf(p, "%s: variables and expressions are not supported in test data; give a fixed path", fieldName(p))}
	case path.IsAbs(f) || (len(f) > 1 && f[1] == ':') || !isLocalPath(f):
		return Errors{t.src.errorf(p, "%s %q must be a path inside the project folder, relative to it", fieldName(p), file)}
	}
	if ext := strings.ToLower(path.Ext(f)); data && ext != ".csv" && ext != ".json" {
		return Errors{t.src.errorf(p, "file %q: test data must be a .csv or .json file", file)}
	}
	return nil
}

// isLocalPath reports whether a path with / stays below its starting folder.
func isLocalPath(p string) bool {
	if p == "" || strings.HasPrefix(p, "/") {
		return false
	}
	c := path.Clean(p)
	return c != "." && c != ".." && !strings.HasPrefix(c, "../")
}

// hasField reports whether the mapping under key of the mapping n has the field, also
// with an empty value.
func hasField(n ast.Node, key, field string) bool {
	return keyOf(entries(unwrap(valueOf(entries(unwrap(n)), key))), field) != nil
}

// asErrors returns err as Errors.
func asErrors(err error) Errors {
	if es, ok := errors.AsType[Errors](err); ok {
		return es
	}
	return Errors{{Msg: err.Error()}}
}
