package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/runnelhq/runnel/internal/runs"
	"github.com/runnelhq/runnel/internal/server/editing"
)

const evalWorkflow = `kind: Workflow
apiVersion: runnel/v1
name: eval
parameters:
  - { name: ORDERS, type: int, default: "7" }
actions:
  - { id: start, type: core.start }
  - id: fetch
    type: core.script
    with:
      params:
        key: ${secret:RUNNEL_TEST_SRV_KEY}
      script: |
        return { customer: { name: "Ada" }, key: params.key, items: [1, 2, 3] };
  - { id: each, type: core.log, forEach: "{{ results.fetch.output.items }}", with: { message: "{{ row }}" } }
  - { id: done, type: core.log, with: { message: done } }
links:
  - { from: start, to: fetch }
  - { from: fetch, to: each, when: "{{ result.output.customer.name == 'Ada' }}" }
  - { from: each, to: done }
`

// evalProject runs evalWorkflow in the editor and returns the server and the run id.
func evalProject(t *testing.T) (*Server, string) {
	t.Helper()
	t.Setenv("RUNNEL_TEST_SRV_KEY", "srv-Pa55word")
	dir, s := newRunProject(t)
	writeFile(t, filepath.Join(dir, "project.yaml"), "kind: Project\napiVersion: runnel/v1\nname: demo\nsecretStore: env\nvariables:\n  LIMIT: \"10\"\n")
	writeFile(t, filepath.Join(dir, "workflows", "eval.workflow.yaml"), evalWorkflow)
	run := startRun(t, s, `{"path": "workflows/eval.workflow.yaml", "environment": "dev"}`)
	if d := waitRun(t, s, run.ID, func(d runs.Detail) bool { return d.Status != runs.StatusRunning }); d.Status != "succeeded" {
		t.Fatalf("%s: %s", d.Status, d.Error)
	}
	return s, run.ID
}

// evalRun is a request with the context of a field in the run.
func evalRun(id, expression, field string, more ...string) string {
	ctx := `"source": "run", "runId": "` + id + `"`
	for _, m := range more {
		ctx += ", " + m
	}
	return `{"expression": ` + quote(expression) + `, "file": {"path": "workflows/eval.workflow.yaml"}, "field": ` + field +
		`, "context": {` + ctx + `}}`
}

func quote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func evaluate(t *testing.T, s *Server, body string) editing.EvalResponse {
	t.Helper()
	rec := do(t, s, "POST", "/api/v1/expressions/eval", body)
	if strings.Contains(rec.Body.String(), "srv-Pa55word") {
		t.Errorf("secret value in the response: %s", rec.Body)
	}
	var res editing.EvalResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("%d: %s", rec.Code, rec.Body)
	}
	return res
}

func partCodes(res editing.EvalResponse) string {
	var out []string
	for _, p := range res.Parts {
		out = append(out, p.Code)
	}
	return strings.Join(out, " | ")
}

// Trying expressions with the context of a field in the last run of the editor (E25a):
// only the steps before the field, row of an entry, result in a link condition, ${…}
// with the values of the run, secrets never resolved, env empty.
func TestEvaluateRun(t *testing.T) {
	s, id := evalProject(t)

	res := evaluate(t, s, evalRun(id, "{{ row * 10 }} for {{ upper(results.fetch.output.customer.name) }} in ${TARGET}",
		`{"action": "each", "key": "message"}`, `"entry": 2`))
	if res.Value != "20 for ADA in dev" || res.Type != "text" || res.Size != 17 || res.KeepsType ||
		res.AfterVariables != "{{ row * 10 }} for {{ upper(results.fetch.output.customer.name) }} in dev" ||
		partCodes(res) != "row * 10 | upper(results.fetch.output.customer.name) | results.fetch.output.customer.name" || res.Error != nil {
		t.Errorf("each: %+v", res)
	}

	// Only the steps that had ended when the step started; the start of the run.
	res = evaluate(t, s, evalRun(id, "{{ keys(results) }}", `{"action": "fetch", "key": "script"}`))
	if list, _ := res.Value.([]any); len(list) != 1 || list[0] != "start" || res.Type != "list" || res.Size != 1 || !res.KeepsType {
		t.Errorf("fetch: %+v", res)
	}
	res = evaluate(t, s, evalRun(id, "{{ params.ORDERS + int(vars.LIMIT) }} {{ run.workflow }} {{ len(env) }}", `{"action": "fetch", "key": "script"}`))
	if res.Value != "17 eval 0" {
		t.Errorf("params, vars, run, env: %+v", res)
	}

	// A link condition sees its source as result; its secret is masked.
	res = evaluate(t, s, evalRun(id, "{{ result.output.customer.name == 'Ada' && result.output.key != '' }}", `{"link": 1}`))
	if res.Value != true || res.Type != "boolean" || len(res.Parts) != 4 || res.Parts[1].Value != "Ada" || res.Parts[3].Value != "***" {
		t.Errorf("link: %+v", res)
	}

	// An action sees itself as action; a link condition does not (S78).
	res = evaluate(t, s, evalRun(id, "{{ action.id }}/{{ action.type }}/{{ row }}", `{"action": "each", "key": "message"}`, `"entry": 3`))
	if res.Value != "each/core.log/3" || res.Error != nil {
		t.Errorf("action: %+v", res)
	}
	res = evaluate(t, s, evalRun(id, "{{ action.id }}", `{"link": 1}`))
	if e := res.Error; e == nil || !strings.Contains(e.Message, "unknown name action") {
		t.Errorf("action in a link: %+v", res)
	}

	// ${secret:…} is never resolved; ${env:…} is empty.
	res = evaluate(t, s, evalRun(id, "${secret:RUNNEL_TEST_SRV_KEY}/{{ 1 }}/${env:RUNNEL_TEST_SRV_KEY}", `{"action": "done", "key": "message"}`))
	if res.Value != "***/1/" || len(res.Warnings) != 2 || res.Warnings[0].Kind != "secret" || res.Warnings[1].Kind != "env" {
		t.Errorf("secret: %+v", res)
	}

	// Errors with their position and a suggestion; the parts as far as they go.
	res = evaluate(t, s, evalRun(id, "{{ results.fetch.output.custmer.name }}", `{"action": "done", "key": "message"}`))
	if e := res.Error; e == nil || e.Kind != "runtime" || e.Line != 1 || e.Column != 25 || e.Suggestion != "customer" ||
		e.Empty != "results.fetch.output.custmer" || !strings.Contains(e.Message, "cannot read name of nothing") || res.Value != nil {
		t.Errorf("runtime error: %+v", res.Error)
	}
	res = evaluate(t, s, evalRun(id, "{{ (1 + 2 }}", `{"action": "done", "key": "message"}`))
	if e := res.Error; e == nil || e.Kind != "syntax" || e.Line != 1 || res.Parts != nil {
		t.Errorf("syntax error: %+v", res.Error)
	}
	res = evaluate(t, s, evalRun(id, "{{ x }} ${NOPE}", `{"action": "done", "key": "message"}`))
	if e := res.Error; e == nil || e.Kind != "runtime" || e.Column != 9 || !strings.Contains(e.Message, `"NOPE"`) {
		t.Errorf("undefined variable: %+v", res.Error)
	}

	// A step that did not run, and the context for the tree of the editor.
	body := strings.Replace(evalRun(id, "{{ len(results) }}", `{"action": "each", "key": "message"}`, `"run": 1`), `{"expression"`, `{"includeContext": true, "expression"`, 1)
	res = evaluate(t, s, body)
	if res.Value != float64(2) || res.Context == nil || res.Context["row"] != float64(1) || res.Context["results"] == nil {
		t.Errorf("context: %+v", res)
	}
}

// Trying expressions with own data: names that are not given are empty; ${…} from the
// project and the environment, overridden by vars of the data; records of pipelines.
func TestEvaluateData(t *testing.T) {
	_, s := newProject(t)
	res := evaluate(t, s, `{"expression": "{{ params.a + 1 }} ${TARGET} ${OWN} {{ len(results) }}", "file": {"kind": "workflow"},
		"environment": "dev", "context": {"source": "data", "data": {"params": {"a": 41}, "vars": {"OWN": 2.5}}}}`)
	if res.Value != "42 dev 2.5 0" || res.Error != nil {
		t.Errorf("data: %+v", res)
	}
	res = evaluate(t, s, `{"expression": "{{ record.amount > 10 }}", "file": {"path": "pipelines/x.pipeline.yaml"},
		"context": {"source": "data", "data": {"record": {"amount": 12.5}}}}`)
	if res.Value != true || res.Type != "boolean" {
		t.Errorf("record: %+v", res)
	}
	// action and transform are those of the field unless the data gives them (S78).
	res = evaluate(t, s, `{"expression": "{{ transform.id }}", "file": {"kind": "pipeline"}, "field": {"transform": "calc"},
		"context": {"source": "data"}}`)
	if res.Value != "calc" {
		t.Errorf("transform: %+v", res)
	}
	res = evaluate(t, s, `{"expression": "{{ action.id }} {{ action.type }}", "file": {"kind": "workflow"}, "field": {"action": "x"},
		"context": {"source": "data", "data": {"action": {"id": "y", "type": "core.log"}}}}`)
	if res.Value != "y core.log" {
		t.Errorf("own action: %+v", res)
	}
	res = evaluate(t, s, `{"expression": "{{ row.id }} {{ env.HOME }}", "file": {"kind": "workflow"}, "field": {"action": "x", "forEach": true},
		"context": {"source": "data", "data": {"row": {"id": 7}, "env": {"HOME": "/home/own"}}}}`)
	if res.Value != "7 /home/own" {
		t.Errorf("row and env: %+v", res)
	}

	// A result over 64 KB is cut.
	res = evaluate(t, s, `{"expression": "{{ params.s + params.s }}", "file": {"kind": "workflow"}, "context": {"source": "data", "data": {"params": {"s": "`+
		strings.Repeat("x", 40000)+`"}}}}`)
	if text, _ := res.Value.(string); !res.Truncated || len(text) > editing.MaxEvalResult || len(text) < editing.MaxEvalResult-100 || res.Size != 80000 ||
		len(res.Warnings) != 1 || res.Warnings[0].Kind != "result" {
		t.Errorf("truncated: %d %v %+v", len(text), res.Truncated, res.Warnings)
	}
}

// Requests that are refused (E25a): 400, 403, 404, 413, 429 and the time limit.
// Evaluations one after another are never refused as too many at once: the slot of an
// evaluation is free when its answer has been sent (before, the next request could still
// find it taken).
func TestEvaluateInARow(t *testing.T) {
	s, id := evalProject(t)
	body := evalRun(id, "{{ 1 }}", `{"action": "done", "key": "message"}`)
	for range 1000 {
		if res := evaluate(t, s, body); res.Value != 1 && res.Value != float64(1) {
			t.Fatalf("%+v", res)
		}
	}
}

func TestEvaluateRefused(t *testing.T) {
	s, id := evalProject(t)
	url := "/api/v1/expressions/eval"
	field := `{"action": "done", "key": "message"}`
	for _, tc := range []struct {
		body, want string
		status     int
	}{
		{`{"expression": `, "invalid request", http.StatusBadRequest},
		{`{"expression": "x", "nope": 1}`, "invalid request", http.StatusBadRequest},
		{`{"expression": ` + quote(strings.Repeat("x", editing.MaxEvalExpression+1)) + `, "file": {"kind": "workflow"}, "context": {"source": "data"}}`, "longer than", http.StatusBadRequest},
		{`{"expression": "x", "file": {"path": "project.yaml"}, "context": {"source": "data"}}`, "workflows and pipelines", http.StatusBadRequest},
		{`{"expression": "x", "file": {"kind": "workflow"}, "context": {"source": "files"}}`, "invalid context.source", http.StatusBadRequest},
		{`{"expression": "x", "file": {"kind": "workflow"}, "context": {"source": "data", "data": [1]}}`, "must be an object", http.StatusBadRequest},
		{`{"expression": "x", "file": {"kind": "workflow"}, "context": {"source": "data", "data": {"record": {}}}}`, "unknown name", http.StatusBadRequest},
		{`{"expression": "x", "file": {"kind": "workflow"}, "environment": "nope", "context": {"source": "data"}}`, "nope", http.StatusBadRequest},
		{evalRun(id, "x", `{}`), "give an action or a link", http.StatusBadRequest},
		{evalRun(id, "x", field, `"entry": -1`), "count from 1", http.StatusBadRequest},
		{`{"expression": "x", "file": {"kind": "pipeline"}, "context": {"source": "run", "runId": "` + id + `"}}`, "keep no data", http.StatusBadRequest},
		{evalRun("01NOPE", "x", field), "no data kept for this run", http.StatusNotFound},
		{evalRun(id, "x", `{"action": "nope"}`), "no data for this step", http.StatusNotFound},
		{evalRun(id, "x", `{"link": 7}`), "no data for this step", http.StatusNotFound},
		{evalRun(id, "x", field, `"entry": 9`), "no data for this step", http.StatusNotFound},
		{`{"expression": ` + quote(strings.Repeat("x", editing.MaxEvalBody)) + `}`, "larger than", http.StatusRequestEntityTooLarge},
	} {
		rec := do(t, s, "POST", url, tc.body)
		if rec.Code != tc.status || !strings.Contains(rec.Body.String(), tc.want) {
			t.Errorf("%.80s: %d %s", tc.body, rec.Code, rec.Body)
		}
	}
	body := evalRun(id, "{{ 1 }}", field)
	expect(t, do(t, s, "POST", url, body, "Origin", "http://evil.example"), http.StatusForbidden, "other origins")
	expect(t, do(t, s, "POST", url, body, "Host", "evil.example"), http.StatusForbidden, "localhost")

	// At most two evaluations at once.
	s.editAPI.EvalSlots <- struct{}{}
	s.editAPI.EvalSlots <- struct{}{}
	expect(t, do(t, s, "POST", url, body), http.StatusTooManyRequests, "try again")
	<-s.editAPI.EvalSlots
	<-s.editAPI.EvalSlots

	// An evaluation that takes too long is given up; its slot is free when it has ended.
	s.editAPI.EvalTimeout = time.Nanosecond
	res := evaluate(t, s, evalRun(id, "{{ count(1..500000, # > 0) + count(1..500000, # > 1) }}", field))
	if res.Error == nil || res.Error.Kind != "runtime" || !strings.Contains(res.Error.Message, "took longer than") {
		t.Errorf("time limit: %+v", res)
	}
	for deadline := time.Now().Add(5 * time.Second); len(s.editAPI.EvalSlots) > 0; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the slot of the evaluation was not freed")
		}
	}

	// An evaluation that would take minutes stops soon after the time limit, so that its
	// slot is free again (before, it ran to its end).
	s.editAPI.EvalTimeout = 50 * time.Millisecond
	res = evaluate(t, s, evalRun(id, "{{ let l = 1..1000; sum(l, sum(l, sum(l, #))) }}", field))
	if res.Error == nil || !strings.Contains(res.Error.Message, "took longer than") {
		t.Errorf("time limit: %+v", res)
	}
	for deadline := time.Now().Add(2 * time.Second); len(s.editAPI.EvalSlots) > 0; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the evaluation did not stop")
		}
	}
	// A result that contains the same list again and again is refused, not walked
	// without end for the answer.
	s.editAPI.EvalTimeout = 5 * time.Second
	res = evaluate(t, s, evalRun(id, "{{ reduce(1..40, [#acc, #acc], 1) }}", field))
	if res.Error == nil || !strings.Contains(res.Error.Message, "the result has more than 10000000 entries") {
		t.Errorf("shared lists: %+v", res)
	}
}

// A request with the context of a step of a run (E25a): the cost per keystroke.
func BenchmarkEvaluate(b *testing.B) {
	b.Setenv("RUNNEL_TEST_SRV_KEY", "srv-Pa55word")
	dir, s := newProject(b)
	writeFile(b, filepath.Join(dir, "project.yaml"), "kind: Project\napiVersion: runnel/v1\nname: demo\nsecretStore: env\n")
	writeFile(b, filepath.Join(dir, "workflows", "eval.workflow.yaml"), evalWorkflow)
	h := s.Handler()
	send := func(method, target, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(method, target, strings.NewReader(body))
		req.Host = "127.0.0.1:7300"
		h.ServeHTTP(rec, req)
		return rec
	}
	rec := send("POST", "/api/v1/runs", `{"path": "workflows/eval.workflow.yaml", "environment": "dev"}`)
	var run runs.Run
	if err := json.Unmarshal(rec.Body.Bytes(), &run); err != nil {
		b.Fatal(err)
	}
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
		if d, _, _ := s.runs.Get(context.Background(), run.ID); d.Status != runs.StatusRunning {
			break
		} else if time.Now().After(deadline) {
			b.Fatal("the run did not end")
		}
	}
	body := evalRun(run.ID, "{{ row * 10 }} for {{ upper(results.fetch.output.customer.name) }} in ${TARGET}",
		`{"action": "each", "key": "message"}`, `"entry": 2`)
	b.ReportAllocs()
	for b.Loop() {
		if rec := send("POST", "/api/v1/expressions/eval", body); rec.Code != http.StatusOK {
			b.Fatal(rec.Body)
		}
	}
}

// FuzzEvaluate checks that any expression with any own data is answered without a panic
// and without a server error: reading the request, ${…} and the evaluation.
func FuzzEvaluate(f *testing.F) {
	for _, s := range [][2]string{
		{"{{ params.a + 1 }} ${TARGET}", `{"params": {"a": 1}}`}, {"$${x} ${secret:A} ${env:B:-c}", `{}`},
		{"{{ record.x ? upper(record.y) : 'n' }}", `{"record": {"x": true, "y": "a"}}`}, {"${", `[`}, {"{{ x.y.z }}", `{"params": {"x": null}}`},
	} {
		f.Add(s[0], s[1])
	}
	_, s := newProject(f)
	h := s.Handler()
	f.Fuzz(func(t *testing.T, expression, data string) {
		raw := quote(data)
		if json.Valid([]byte(data)) {
			raw = data
		}
		body := `{"expression": ` + quote(expression) + `, "file": {"kind": "workflow"}, "environment": "dev", "context": {"source": "data", "data": ` + raw + `}}`
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/expressions/eval", strings.NewReader(body))
		req.Host = "127.0.0.1:7300"
		h.ServeHTTP(rec, req)
		switch rec.Code {
		case http.StatusOK, http.StatusBadRequest, http.StatusTooManyRequests, http.StatusRequestEntityTooLarge:
		default:
			t.Errorf("%q %q: %d %s", expression, data, rec.Code, rec.Body)
		}
	})
}
