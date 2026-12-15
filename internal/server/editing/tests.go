package editing

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/runnelhq/runnel/internal/engine/pipeline"
	"github.com/runnelhq/runnel/internal/engine/workflow"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/runs/prepare"
	"github.com/runnelhq/runnel/internal/server/files"
	"github.com/runnelhq/runnel/internal/server/project"
	"github.com/runnelhq/runnel/internal/server/reply"
	"github.com/runnelhq/runnel/internal/testrun"
)

// Limits of tests run from the editor (E46b).
const (
	// DefaultTestTimeout ends a test that takes longer, whatever its own timeout says.
	DefaultTestTimeout = 5 * time.Minute
	// TestConcurrency is the number of tests running at once.
	TestConcurrency = 2
	// MaxTestBody is the largest request.
	MaxTestBody = 64 << 10

	maxTestLogLines = 500
	maxTestLogLine  = 2000
)

type runTestRequest struct {
	Path        string `json:"path"`
	Environment string `json:"environment,omitempty"`
	// Accept asks for the files that runnel test --update would write, with their new
	// content; nothing is written.
	Accept bool `json:"accept,omitempty"`
}

// TestResponse is the result of a test run from the editor.
type TestResponse struct {
	File        string      `json:"file"`
	Name        string      `json:"name"`
	Description string      `json:"description,omitempty"`
	Target      *testTarget `json:"target,omitempty"`
	// Setup is what the test file gives and replaces, for the summary of the editor.
	Setup      *testSetup `json:"setup,omitempty"`
	Status     string     `json:"status"`
	DurationMs int64      `json:"durationMs"`
	// Error tells why the test could not run or why its run failed; Problems are the
	// problems in files it names.
	Error     string            `json:"error,omitempty"`
	Problems  []project.Problem `json:"problems,omitempty"`
	DiffCount int               `json:"diffCount"`
	Diffs     []testrun.Diff    `json:"diffs"`
	// Records are the rows of the transforms under expect (pipelines).
	Records []testrun.Records `json:"records,omitempty"`
	// RunStatus, Outputs and Steps tell how a workflow run ended (workflows).
	RunStatus string            `json:"runStatus,omitempty"`
	Outputs   map[string]any    `json:"outputs,omitempty"`
	Steps     map[string]string `json:"steps,omitempty"`
	Log       []testLogLine     `json:"log"`
	// LogTruncated: the log had more lines than shown.
	LogTruncated bool `json:"logTruncated,omitempty"`
	// Changes are the files --update would write (with accept); NotAccepted tells why
	// there are none for a failed test.
	Changes     []testChange `json:"changes,omitempty"`
	NotAccepted string       `json:"notAccepted,omitempty"`
}

type testTarget struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
	// Path is the file of the target relative to the project; empty if not found.
	Path string `json:"path,omitempty"`
}

// testSetup is what a test file gives: test data, mocks, the expected result of a
// workflow, and the outputs of a pipeline that write nothing in the test.
type testSetup struct {
	Inputs        []testInput        `json:"inputs,omitempty"`
	NotRun        []testrun.Replaced `json:"notRun,omitempty"`
	Mocks         []string           `json:"mocks,omitempty"`
	AllowExternal []string           `json:"allowExternal,omitempty"`
	Expect        *model.TestRun     `json:"expect,omitempty"`
}

// testInput is the test data of a transform: records (counted), a file or a path the
// source reads itself.
type testInput struct {
	ID      string `json:"id"`
	Records *int   `json:"records,omitempty"`
	File    string `json:"file,omitempty"`
	Path    string `json:"path,omitempty"`
}

// setupOf returns the setup of a test; counts are the records of its test data.
func setupOf(t *model.Test, res testrun.Result) *testSetup {
	s := &testSetup{NotRun: res.NotRun, Mocks: slices.Sorted(maps.Keys(t.Mocks)), AllowExternal: t.AllowExternal, Expect: t.ExpectRun}
	for _, id := range slices.Sorted(maps.Keys(t.Inputs)) {
		in := t.Inputs[id]
		ti := testInput{ID: id, File: in.File, Path: in.Path}
		if n, ok := res.Inputs[id]; ok {
			ti.Records = &n
		}
		s.Inputs = append(s.Inputs, ti)
	}
	return s
}

type testLogLine struct {
	Time  time.Time `json:"time"`
	Level string    `json:"level"`
	Step  string    `json:"step,omitempty"`
	Msg   string    `json:"msg"`
}

type testChange struct {
	Path    string `json:"path"`
	Content string `json:"content"`
	// Transforms and Outputs are the expectations the content holds.
	Transforms []string `json:"transforms,omitempty"`
	Outputs    []string `json:"outputs,omitempty"`
}

// RunTest runs a test file of the project (E46b) like runnel test and returns its
// result with the records, outputs and path that the editor shows. Like runnel test it
// has no history; with accept it returns what --update would write, without writing.
func (api *API) RunTest(w http.ResponseWriter, r *http.Request) {
	var req runTestRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, MaxTestBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
			reply.Error(w, http.StatusRequestEntityTooLarge, "the request is larger than "+strconv.Itoa(MaxTestBody)+" bytes")
			return
		}
		reply.Error(w, http.StatusBadRequest, "invalid request: "+err.Error())
		return
	}
	name, err := project.Path(req.Path)
	if err != nil {
		reply.Err(w, err)
		return
	}
	if files.Kind(name) != "test" {
		reply.Error(w, http.StatusBadRequest, "only test files (*"+model.TestEnding+") can be run as tests")
		return
	}
	data, err := api.Proj.ReadFile(name)
	if err != nil {
		reply.Err(w, err)
		return
	}
	file := filepath.Join(api.Proj.Dir, filepath.FromSlash(name))
	if abs, err := filepath.Abs(file); err == nil {
		file = abs
	}
	t, err := model.ParseTest(file, data)
	if err != nil {
		out := TestResponse{File: name, Status: testrun.Error, Diffs: []testrun.Diff{}, Log: []testLogLine{}}
		out.Error, out.Problems = api.testError(err)
		reply.JSON(w, http.StatusOK, out)
		return
	}
	select {
	case api.TestSlots <- struct{}{}:
		defer func() { <-api.TestSlots }()
	default:
		reply.Error(w, http.StatusTooManyRequests, "other tests are running; try again when they have ended")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), api.TestTimeout)
	defer cancel()
	reply.JSON(w, http.StatusOK, api.runTest(ctx, name, file, t, req))
}

// runTest runs a test that was read and builds the answer.
func (api *API) runTest(ctx context.Context, name, file string, t *model.Test, req runTestRequest) TestResponse {
	kind, target := t.Target()
	out := TestResponse{File: name, Name: t.Name, Description: t.Description,
		Target: &testTarget{Kind: model.KindWord(kind), Name: target, Path: api.targetPath(kind, target)}}
	log := &testLog{}
	opts := testrun.Options{ProjectDir: api.Proj.Dir, Env: api.testEnv(req.Environment, t), Registry: api.Transforms, Secrets: api.Secrets}
	var res testrun.Result
	if kind == model.KindWorkflow {
		opts.Actions = api.Registry
		opts.WorkflowObserver = func(e workflow.Event) { log.add(prepare.Describe(target, opts.Env, e)) }
		res = testrun.Workflow(ctx, t, opts)
	} else {
		opts.Observer = func(e pipeline.Event) { log.add(prepare.DescribePipeline(target, opts.Env, e)) }
		res = testrun.Pipeline(ctx, t, opts)
	}
	out.Status, out.DurationMs, out.DiffCount, out.Diffs = res.Status, res.Duration.Milliseconds(), res.DiffCount, res.Diffs
	if out.Diffs == nil {
		out.Diffs = []testrun.Diff{}
	}
	out.Records, out.RunStatus, out.Outputs, out.Steps = res.Records, res.RunStatus, res.Outputs, res.Steps
	out.Setup = setupOf(t, res)
	if res.Err != nil {
		out.Error, out.Problems = api.testError(res.Err)
		if ctx.Err() != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
			out.Status, out.Error = testrun.Error, "the test took longer than "+api.TestTimeout.String()+" and was stopped"
		}
	}
	out.Log, out.LogTruncated = log.result()
	if req.Accept && res.Status == testrun.Failed {
		out.Changes, out.NotAccepted = api.testChanges(t, res, file)
	}
	return out
}

// testEnv is the environment of a test: that of the request, of the test, else that of
// the server (ADR 0031).
func (api *API) testEnv(env string, t *model.Test) string {
	switch {
	case env != "":
		return env
	case t.Environment != "":
		return ""
	}
	return api.Proj.Environment
}

// targetPath returns the file of the target of a test relative to the project; empty
// if it is not found.
func (api *API) targetPath(kind, name string) string {
	blocks, err := model.ScanProject(api.Proj.Dir)
	if err != nil {
		return ""
	}
	b, err := blocks.Resolve(kind, name)
	if err != nil {
		return ""
	}
	return b.Path
}

// testChanges returns the files --update would write for a failed test, or why none.
func (api *API) testChanges(t *model.Test, res testrun.Result, file string) ([]testChange, string) {
	if why := res.NotUpdated(); why != "" {
		return nil, why
	}
	changes, err := testrun.Changes(t, res, api.Proj.Dir, file)
	if err != nil {
		return nil, err.Error()
	}
	out := make([]testChange, 0, len(changes))
	n := 0 // expectations written
	for _, c := range changes {
		n += len(c.Updated)
		tc := testChange{Path: c.File, Content: string(c.Content)}
		for _, u := range c.Updated {
			if u.Output != "" {
				tc.Outputs = append(tc.Outputs, u.Output)
			} else {
				tc.Transforms = append(tc.Transforms, u.Transform)
			}
		}
		out = append(out, tc)
	}
	if !res.Resolved(n) {
		return out, "only fixed values under outputs are written; the other differences stay"
	}
	return out, ""
}

// testError returns the text of the error of a test and the problems in files it names.
func (api *API) testError(err error) (string, []project.Problem) {
	var diags model.Errors
	if d, ok := errors.AsType[*model.Error](err); ok {
		diags = model.Errors{d}
	} else if ds, ok := errors.AsType[model.Errors](err); ok {
		diags = ds
	}
	if len(diags) == 0 {
		return err.Error(), nil
	}
	msg := strconv.Itoa(len(diags)) + " problems in files"
	if len(diags) == 1 {
		msg = "1 problem in files"
	}
	return msg, api.Response(diags).Problems
}

// testLog keeps the lines of the log of a test run, without details, at most
// maxTestLogLines.
type testLog struct {
	mu        sync.Mutex
	lines     []testLogLine
	truncated bool
}

func (l *testLog) add(line prepare.Line, ok bool) {
	if !ok || line.Detail {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.lines) >= maxTestLogLines {
		l.truncated = true
		return
	}
	msg := line.Msg
	if len(msg) > maxTestLogLine {
		msg = strings.ToValidUTF8(msg[:maxTestLogLine], "") + "…"
	}
	l.lines = append(l.lines, testLogLine{Time: time.Now(), Level: levelName(line.Level), Step: line.Step, Msg: msg})
}

func (l *testLog) result() ([]testLogLine, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.lines == nil {
		return []testLogLine{}, l.truncated
	}
	return l.lines, l.truncated
}

// levelName is the level of a line of the log as in the log of runs: debug, info, warn
// or error.
func levelName(l slog.Level) string {
	switch {
	case l >= slog.LevelError:
		return "error"
	case l >= slog.LevelWarn:
		return "warn"
	case l >= slog.LevelInfo:
		return "info"
	}
	return "debug"
}
