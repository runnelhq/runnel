package testrun

import (
	"context"
	"fmt"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/runnelhq/runnel/internal/actions"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/transforms"
)

// sendWorkflow lists names, sends a request for each and reports how many it sent; a
// failed request leads to report-error.
const sendWorkflow = `kind: Workflow
apiVersion: runnel/v1
outputs:
  - name: COUNT
    value: "{{ len(results.list.output) }}"
  - name: FIRST
    value: "{{ results.list.output[0] }}"
actions:
  - id: start
    type: core.start
  - id: list
    type: file.list
    with:
      path: in
  - id: send
    type: http.request
    forEach: "{{ results.list.output }}"
    with:
      url: "https://example.invalid/{{ row }}"
  - id: log
    type: core.log
    with:
      message: sent
  - id: report-error
    type: core.log
    with:
      message: failed
  - id: failed
    type: core.abort
links:
  - { from: start, to: list }
  - { from: list, to: send }
  - { from: send, to: log }
  - { from: send, to: report-error, when: failure }
  - { from: report-error, to: failed }
`

func workflowProject(t *testing.T, files map[string]string) string {
	t.Helper()
	all := map[string]string{"workflows/send.workflow.yaml": sendWorkflow}
	maps.Copy(all, files)
	return project(t, all)
}

func runWorkflowTest(t *testing.T, dir, test string) Result {
	t.Helper()
	tt, err := model.ParseTest("tests/send.test.yaml", []byte(test))
	if err != nil {
		t.Fatal(err)
	}
	return Workflow(context.Background(), tt, Options{ProjectDir: dir, Actions: actions.Builtin(), Registry: transforms.Builtin()})
}

const workflowHeader = "kind: Test\napiVersion: runnel/v1\nworkflow: send\n"

const mocks = "mocks:\n  list:\n    output: [a, b, c]\n  send:\n    output: { status: 200 }\n"

func TestWorkflowPassed(t *testing.T) {
	dir := workflowProject(t, nil)
	res := runWorkflowTest(t, dir, workflowHeader+mocks+`expect:
  status: success
  outputs:
    COUNT: 3
    FIRST: "{{ value == 'a' }}"
  ran: [start, list, send, log]
  skipped: [report-error, failed]
`)
	if res.Status != Passed || res.Err != nil {
		t.Fatalf("result %+v", res)
	}
}

func TestWorkflowFailed(t *testing.T) {
	dir := workflowProject(t, nil)
	res := runWorkflowTest(t, dir, workflowHeader+mocks+`expect:
  status: failed
  outputs:
    COUNT: 4
    FIRST: "{{ value startsWith 'x' }}"
  ran: [report-error]
  skipped: [log]
`)
	want := []Diff{
		{Kind: DiffStatus, Expected: "failed", Got: "success"},
		{Kind: DiffOutput, Field: "COUNT", Expected: uint64(4), Got: int64(3)},
		{Kind: DiffOutput, Field: "FIRST", Expected: "{{ value startsWith 'x' }}", Got: "a"},
		{Kind: DiffNotRan, Step: "report-error", Got: "skipped"},
		{Kind: DiffNotSkipped, Step: "log", Got: "succeeded"},
	}
	if res.Status != Failed || res.DiffCount != len(want) {
		t.Fatalf("result %+v", res)
	}
	for i, d := range res.Diffs {
		if d.Kind != want[i].Kind || d.Field != want[i].Field || d.Step != want[i].Step || fmt.Sprint(d.Got) != fmt.Sprint(want[i].Got) {
			t.Errorf("diff %d: got %+v, want %+v", i, d, want[i])
		}
	}
}

// TestWorkflowMockError: a mock with error fails the step; the failure link is taken and
// the run fails as the workflow says.
func TestWorkflowMockError(t *testing.T) {
	dir := workflowProject(t, nil)
	res := runWorkflowTest(t, dir, workflowHeader+`mocks:
  list:
    output: [a, b]
  send:
    error: connection refused
expect:
  status: failed
  ran: [send, report-error, failed]
  skipped: [log]
`)
	if res.Status != Passed {
		t.Fatalf("result %+v", res)
	}
	res = runWorkflowTest(t, dir, workflowHeader+"mocks:\n  list:\n    output: [a]\n  send:\n    error: connection refused\n")
	if res.Status != Failed || res.Err == nil || !strings.Contains(res.Err.Error(), "the workflow failed") {
		t.Fatalf("without expect, success is expected: %+v", res)
	}
}

// TestWorkflowRejected: steps acting outside need a mock or allowExternal; the test
// names all of them before the run, and ids it names must exist.
func TestWorkflowRejected(t *testing.T) {
	dir := workflowProject(t, map[string]string{
		"actions/notify.action.yaml": compositeAction("http.request", "url: https://example.invalid"),
		"actions/note.action.yaml":   compositeAction("core.log", "message: hi"),
		"workflows/caller.workflow.yaml": callerWorkflow("project.notify", "", "project.note", "",
			"core.run-workflow", "workflow: send", "core.run-workflow", "workflow: quiet", "core.run-workflow", `workflow: "${NAME}"`),
		"workflows/quiet.workflow.yaml": callerWorkflow("core.log", "message: hi"),
	})
	for _, c := range []struct{ name, test, want string }{
		{"no mock", workflowHeader, "steps act outside the run: give a mock under mocks, or allow the real call under allowExternal: list (file.list), send (http.request)"},
		{"one mocked", workflowHeader + "mocks:\n  list:\n    output: []\n", "a step acts outside the run: give a mock under mocks, or allow the real call under allowExternal: send (http.request)"},
		{"by content", "kind: Test\napiVersion: runnel/v1\nworkflow: caller\n", "s1 (project.notify), s3 (core.run-workflow), s5 (core.run-workflow)"},
		{"unknown step", workflowHeader + mocks + "allowExternal: [sned]\n", `workflow "send" has no step "sned" (did you mean "send"?)`},
		{"mock and allow", workflowHeader + mocks + "allowExternal: [send]\n", `step "send" is mocked and does not run`},
		{"start", workflowHeader + mocks + "  start:\n    output: 1\n", `step "start" (core.start) cannot be mocked`},
		{"ran", workflowHeader + mocks + "expect:\n  ran: [nope]\n", `workflow "send" has no step "nope"`},
		{"output", workflowHeader + mocks + "expect:\n  outputs:\n    TOTAL: 1\n", `workflow "send" has no output "TOTAL" (outputs: COUNT, FIRST)`},
		{"condition", workflowHeader + mocks + "expect:\n  outputs:\n    COUNT: \"{{ value > }}\"\n", "condition {{ value > }}"},
	} {
		t.Run(c.name, func(t *testing.T) {
			res := runWorkflowTest(t, dir, c.test)
			if res.Status != Error || res.Err == nil || !strings.Contains(res.Err.Error(), c.want) {
				t.Fatalf("result %+v, want error with %q", res, c.want)
			}
		})
	}
	res := runWorkflowTest(t, dir, "kind: Test\napiVersion: runnel/v1\nworkflow: caller\nmocks:\n  s1:\n    output: 1\n  s5:\n    output: 1\nallowExternal: [s3]\n")
	if res.Status == Error && strings.Contains(res.Err.Error(), "outside the run") {
		t.Fatalf("mocked and allowed steps were rejected: %v", res.Err)
	}
}

func compositeAction(typ, with string) string {
	return "kind: Action\napiVersion: runnel/v1\nlabel: X\ndescription: X\nactions:\n  - id: start\n    type: core.start\n  - id: do\n    type: " + typ +
		"\n    with:\n      " + with + "\nlinks:\n  - { from: start, to: do }\n"
}

// callerWorkflow has a step s<n> for each pair of type and with, one after another.
func callerWorkflow(pairs ...string) string {
	var b strings.Builder
	b.WriteString("kind: Workflow\napiVersion: runnel/v1\nparameters:\n  - name: NAME\n    default: quiet\nactions:\n  - id: start\n    type: core.start\n")
	links, prev := "", "start"
	for i := 0; i+1 < len(pairs); i += 2 {
		id := "s" + string(rune('1'+i/2))
		b.WriteString("  - id: " + id + "\n    type: " + pairs[i] + "\n")
		if pairs[i+1] != "" {
			b.WriteString("    with:\n      " + pairs[i+1] + "\n")
		}
		links += "  - { from: " + prev + ", to: " + id + " }\n"
		prev = id
	}
	return b.String() + "links:\n" + links
}

func TestWorkflowTimeout(t *testing.T) {
	dir := workflowProject(t, map[string]string{"workflows/slow.workflow.yaml": callerWorkflow("core.wait", "duration: 10s")})
	started := time.Now()
	res := runWorkflowTest(t, dir, "kind: Test\napiVersion: runnel/v1\nworkflow: slow\ntimeout: 100ms\n")
	if res.Status != Error || !strings.Contains(res.Err.Error(), "timeout of 100ms") || time.Since(started) > 5*time.Second {
		t.Fatalf("result %+v", res)
	}
}

// TestWorkflowNoSecrets: a mocked step needs no secret, and the test runs without one.
func TestWorkflowNoSecrets(t *testing.T) {
	dir := workflowProject(t, map[string]string{"workflows/secret.workflow.yaml": callerWorkflow("shell.run",
		"program: notify\n      env:\n        TOKEN: \"${secret:env/TEST_TOKEN_THAT_IS_NOT_SET}\"")})
	res := runWorkflowTest(t, dir, "kind: Test\napiVersion: runnel/v1\nworkflow: secret\nmocks:\n  s1:\n    output: ok\nexpect:\n  ran: [s1]\n")
	if res.Status != Passed {
		t.Fatalf("result %+v", res)
	}
}

func TestCheckWorkflow(t *testing.T) {
	dir := workflowProject(t, nil)
	blocks, err := model.ScanProject(dir)
	if err != nil {
		t.Fatal(err)
	}
	tt, err := model.ParseTest("t.test.yaml", []byte(workflowHeader+mocks+"  nope:\n    output: 1\nexpect:\n  skipped: [lgo]\n  outputs:\n    X: 1\n"))
	if err != nil {
		t.Fatal(err)
	}
	var msgs []string
	for _, e := range Check(tt, blocks, transforms.Builtin()) {
		msgs = append(msgs, e.Msg)
	}
	got := strings.Join(msgs, "\n")
	for _, want := range []string{`workflow "send" has no step "nope"`, `has no step "lgo" (did you mean "log"?)`, `has no output "X"`} {
		if !strings.Contains(got, want) {
			t.Errorf("Check lacks %q:\n%s", want, got)
		}
	}
}

// TestMatches: outputs of the type text match numbers and booleans of the test file; a
// condition sees the output as value.
func TestMatches(t *testing.T) {
	for _, c := range []struct {
		want, got any
		equal     bool
	}{
		{3, "3", true}, {3, "3.0", true}, {3, "4", false}, {2.5, "2.50", true}, {3, "x", false},
		{true, "true", true}, {false, "true", false}, {"a", "a", true},
		{map[string]any{"n": 1}, map[string]any{"n": int64(1)}, true},
		{"{{ value startsWith 'a' }}", "abc", true}, {"{{ value > 2 }}", 1, false},
	} {
		equal, err := matches(t.Context(), c.want, c.got)
		if err != nil || equal != c.equal {
			t.Errorf("matches(%v, %v) = %v, %v; want %v", c.want, c.got, equal, err, c.equal)
		}
	}
}
