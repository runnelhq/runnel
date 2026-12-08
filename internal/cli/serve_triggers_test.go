package cli

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// The tests in this file run "runnel serve" on a copy of an example and call its http
// triggers like the manual tests W49, W51–W53 of docs/TESTPLAN.md do with curl.

var triggerListenPattern = regexp.MustCompile(`http triggers: listening on (http://127\.0\.0\.1:\d+)`)

// served is a running "runnel serve" with the addresses of the editor and of the
// listener of http triggers.
type served struct {
	editor, triggers string
	out              *syncBuffer
}

// serveExample starts "runnel serve" on dir with free ports and stops it at the end of
// the test.
func serveExample(t *testing.T, dir string) served {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	var out syncBuffer
	done := make(chan int, 1)
	go func() {
		done <- ExecuteContext(ctx, []string{"serve", "--port", "0", "--triggers", "127.0.0.1:0", dir}, &out, &out)
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			notStopped(t, "server did not stop", &out)
		}
	})
	s := served{out: &out}
	for deadline := time.Now().Add(10 * time.Second); s.editor == "" || s.triggers == ""; {
		if m := listenPattern.FindStringSubmatch(out.String()); m != nil {
			s.editor = m[1]
		}
		if m := triggerListenPattern.FindStringSubmatch(out.String()); m != nil {
			s.triggers = m[1]
		}
		if time.Now().After(deadline) {
			t.Fatalf("server did not start; output %q", out.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
	return s
}

// reply is the answer to a request: status, headers and body.
type reply struct {
	status int
	header http.Header
	body   string
}

func request(t *testing.T, method, url, contentType, body string, header ...string) reply {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return reply{resp.StatusCode, resp.Header, strings.TrimSpace(string(data))}
}

// runDetail is the part of GET /api/v1/runs/{id} the tests look at.
type runDetail struct {
	Status  string `json:"status"`
	Trigger string `json:"trigger"`
	Log     []struct {
		Message string `json:"message"`
	} `json:"log"`
}

// waitRunDone waits until the run has ended and returns it.
func (s served) waitRunDone(t *testing.T, id string) runDetail {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); ; {
		r := request(t, "GET", s.editor+"/api/v1/runs/"+id, "", "")
		var d runDetail
		if r.status == http.StatusOK {
			if err := json.Unmarshal([]byte(r.body), &d); err != nil {
				t.Fatal(err)
			}
			if d.Status != "running" && d.Status != "queued" {
				return d
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("run %s did not end: %d %s", id, r.status, r.body)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func (d runDetail) logText() string {
	var b strings.Builder
	for _, l := range d.Log {
		b.WriteString(l.Message + "\n")
	}
	return b.String()
}

// runIDs returns the ids of the runs in GET /api/v1/runs{query} started by trigger.
func (s served) runIDs(t *testing.T, trigger, query string) []string {
	t.Helper()
	return s.listRuns(t, trigger, query, false)
}

// endedRunIDs is runIDs without the runs still running: those are listed whatever the
// history setting of their trigger.
func (s served) endedRunIDs(t *testing.T, trigger, query string) []string {
	t.Helper()
	return s.listRuns(t, trigger, query, true)
}

func (s served) listRuns(t *testing.T, trigger, query string, ended bool) []string {
	t.Helper()
	r := request(t, "GET", s.editor+"/api/v1/runs"+query, "", "")
	var list struct {
		Runs []struct {
			ID      string `json:"id"`
			Trigger string `json:"trigger"`
			Status  string `json:"status"`
		} `json:"runs"`
	}
	if err := json.Unmarshal([]byte(r.body), &list); err != nil {
		t.Fatalf("%v: %s", err, r.body)
	}
	var ids []string
	for _, run := range list.Runs {
		if run.Trigger == trigger && (!ended || (run.Status != "running" && run.Status != "queued")) {
			ids = append(ids, run.ID)
		}
	}
	return ids
}

// W49: the http triggers greet and greet-default of examples/hello start runs, check
// the parameters and the method, and with a token refuse callers without it.
func TestServeExampleGreet(t *testing.T) {
	dir := copyExample(t, "hello")
	t.Setenv("RUNNEL_TEST_GREET_TOKEN", "geheim")
	editFile(t, dir, "triggers/greet-default.trigger.yaml", "  auth: none\n", "  auth: { token: \"${env:RUNNEL_TEST_GREET_TOKEN}\" }\n")
	s := serveExample(t, dir)

	r := request(t, "POST", s.triggers+"/greet/Moin", "", "")
	var started struct {
		RunID string `json:"runId"`
	}
	if r.status != http.StatusAccepted || json.Unmarshal([]byte(r.body), &started) != nil || started.RunID == "" {
		t.Fatalf("greet: %d %s", r.status, r.body)
	}
	if d := s.waitRunDone(t, started.RunID); d.Status != "succeeded" || d.Trigger != "http:greet" || !strings.Contains(d.logText(), "Moin") {
		t.Errorf("run of greet: %+v", d)
	}
	if r := request(t, "POST", s.triggers+"/greet/Servus", "", ""); r.status != http.StatusBadRequest || !strings.Contains(r.body, "Servus") {
		t.Errorf("value not in the list: %d %s", r.status, r.body)
	}
	if r := request(t, "GET", s.triggers+"/greet/Moin", "", ""); r.status != http.StatusMethodNotAllowed {
		t.Errorf("GET: %d %s", r.status, r.body)
	}

	// greet-default with the token: without it 401, with it the greeting from a form.
	if r := request(t, "POST", s.triggers+"/greet", "application/x-www-form-urlencoded", "GREETING=Hi"); r.status != http.StatusUnauthorized {
		t.Errorf("without token: %d %s", r.status, r.body)
	}
	if r := request(t, "POST", s.triggers+"/greet", "application/x-www-form-urlencoded", "GREETING=Hi", "Authorization", "Bearer wrong"); r.status != http.StatusUnauthorized {
		t.Errorf("wrong token: %d %s", r.status, r.body)
	}
	r = request(t, "POST", s.triggers+"/greet", "application/x-www-form-urlencoded", "GREETING=Hi", "Authorization", "Bearer geheim")
	if r.status != http.StatusAccepted || json.Unmarshal([]byte(r.body), &started) != nil {
		t.Fatalf("with token: %d %s", r.status, r.body)
	}
	if d := s.waitRunDone(t, started.RunID); d.Status != "succeeded" || d.Trigger != "http:greet-default" || !strings.Contains(d.logText(), "Hi") {
		t.Errorf("run of greet-default: %+v", d)
	}
	if strings.Contains(s.out.String(), "geheim") {
		t.Error("the token is in the log")
	}
}

// W51: the trigger answer of examples/hello waits for http.response of the workflow;
// without an answer in time 504, without http.response the outputs are the answer.
func TestServeExampleAnswer(t *testing.T) {
	dir := copyExample(t, "hello")
	// history: errors is the default with response: run; keep the runs to read their log.
	editFile(t, dir, "triggers/answer.trigger.yaml", "  timeout: 10s\n", "  timeout: 10s\n  history: all\n")
	s := serveExample(t, dir)

	r := request(t, "GET", s.triggers+"/answer/Anna", "", "")
	if r.status != http.StatusOK || r.body != `{"greeting":"Hello, Anna!","method":"GET"}` ||
		r.header.Get("Cache-Control") != "no-store" || r.header.Get("Runnel-Run-Id") == "" {
		t.Errorf("Anna: %d %v %s", r.status, r.header, r.body)
	}
	if d := s.waitRunDone(t, r.header.Get("Runnel-Run-Id")); d.Status != "succeeded" || d.Trigger != "http:answer" ||
		!strings.Contains(d.logText(), "answered with 200 (sent: true)") {
		t.Errorf("run: %+v", d)
	}
	if r := request(t, "GET", s.triggers+"/answer/nobody", "", ""); r.status != http.StatusNotFound || !strings.Contains(r.body, "nobody to greet") {
		t.Errorf("nobody: %d %s", r.status, r.body)
	}

	// Too slow: 504 after the timeout (1 s instead of 10 s), the run ends later anyway.
	const workflow = "workflows/answer.workflow.yaml"
	editFile(t, dir, "triggers/answer.trigger.yaml", "  timeout: 10s\n", "  timeout: 1s\n")
	editFile(t, dir, workflow, "  - { from: start, to: reply }\n", "  - { from: start, to: slow }\n  - { from: slow, to: reply }\n")
	editFile(t, dir, workflow, "  - id: reply\n", "  - id: slow\n    type: core.wait\n    with: { duration: 2s }\n  - id: reply\n")
	waitReload(t, s, "GET", "/answer/Anna", http.StatusGatewayTimeout)
	r = request(t, "GET", s.triggers+"/answer/Anna", "", "")
	if r.status != http.StatusGatewayTimeout || !strings.Contains(r.body, "no answer within 1s") {
		t.Fatalf("slow: %d %s", r.status, r.body)
	}
	if d := s.waitRunDone(t, r.header.Get("Runnel-Run-Id")); d.Status != "succeeded" {
		t.Errorf("slow run: %+v", d)
	}

	// Without http.response the outputs of the workflow are the answer.
	if err := os.WriteFile(filepath.Join(dir, "workflows", "answer.workflow.yaml"), []byte(`kind: Workflow
apiVersion: runnel/v1
parameters:
  - { name: NAME, required: true }
outputs:
  - { name: GREETING, value: "Hello, {{ params.NAME }}!" }
actions:
  - { id: start, type: core.start }
`), 0o644); err != nil {
		t.Fatal(err)
	}
	waitReload(t, s, "GET", "/answer/Anna", http.StatusOK)
	if r := request(t, "GET", s.triggers+"/answer/Anna", "", ""); r.status != http.StatusOK || r.body != `{"GREETING":"Hello, Anna!"}` {
		t.Errorf("outputs: %d %s", r.status, r.body)
	}
}

// waitReload calls the trigger until it answers with status: the server picks up
// changed files on the next run.
func waitReload(t *testing.T, s served, method, path string, status int) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); ; {
		r := request(t, method, s.triggers+path, "", "")
		if r.status == status {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s %s still answers %d %s", method, path, r.status, r.body)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// W52: the trigger customer of examples/pipelines answers with one record of a
// pipeline, 404 without one and 400 for a number that is none.
func TestServeExampleCustomer(t *testing.T) {
	dir := copyExample(t, "pipelines")
	editFile(t, dir, "triggers/customer.trigger.yaml", "  timeout: 10s\n", "  timeout: 10s\n  history: all\n")
	s := serveExample(t, dir)

	r := request(t, "GET", s.triggers+"/api/customers/4711", "", "")
	if r.status != http.StatusOK || r.body != `{"id":4711,"name":"Müller GmbH","city":"Köln","revenue":12500}` {
		t.Errorf("4711: %d %s", r.status, r.body)
	}
	if d := s.waitRunDone(t, r.header.Get("Runnel-Run-Id")); d.Status != "succeeded" || d.Trigger != "http:customer" ||
		!strings.Contains(d.logText(), "answered the caller with status 200 and 1 records") {
		t.Errorf("run: %+v", d)
	}
	if r := request(t, "GET", s.triggers+"/api/customers/1", "", ""); r.status != http.StatusNotFound || r.body != "null" {
		t.Errorf("1: %d %s", r.status, r.body)
	}
	if r := request(t, "GET", s.triggers+"/api/customers/abc", "", ""); r.status != http.StatusBadRequest || !strings.Contains(r.body, "is not a whole number") {
		t.Errorf("abc: %d %s", r.status, r.body)
	}

	// Without single the answer is a list.
	editFile(t, dir, "pipelines/customer-api.pipeline.yaml", "  - id: found\n    type: http.response\n    with:\n      single: true\n", "  - id: found\n    type: http.response\n")
	for deadline := time.Now().Add(20 * time.Second); ; {
		r := request(t, "GET", s.triggers+"/api/customers/4711", "", "")
		if r.body == `[{"id":4711,"name":"Müller GmbH","city":"Köln","revenue":12500}]` {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("list: %d %s", r.status, r.body)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// W53: many calls of a trigger with response: run keep only failed runs in the list
// (history: errors) and do not disturb a run from the editor; with history: all the runs
// are kept, and the run from the editor is found with the filter trigger=editor.
func TestServeExampleManyCalls(t *testing.T) {
	dir := copyExample(t, "hello")
	s := serveExample(t, dir)

	editor := request(t, "POST", s.editor+"/api/v1/runs", "application/json", `{"path": "workflows/hello.workflow.yaml"}`)
	var started struct {
		ID string `json:"id"`
	}
	if editor.status != http.StatusCreated || json.Unmarshal([]byte(editor.body), &started) != nil || started.ID == "" {
		t.Fatalf("editor run: %d %s", editor.status, editor.body)
	}
	for i := range 150 {
		if r := request(t, "GET", s.triggers+"/answer/Anna", "", ""); r.status != http.StatusOK {
			t.Fatalf("call %d: %d %s", i, r.status, r.body)
		}
	}
	// The workflow goes on after its answer ("done"): a run may still be running and
	// listed; once ended, the successful runs are not kept.
	for deadline := time.Now().Add(10 * time.Second); ; {
		ids := s.runIDs(t, "http:answer", "")
		if len(ids) == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Errorf("%d successful http runs in the list, want none (history: errors)", len(ids))
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if d := s.waitRunDone(t, started.ID); d.Status != "succeeded" {
		t.Errorf("editor run: %+v", d)
	}

	// The change is picked up once an ended run is kept: a run still running is listed
	// also with history: errors.
	editFile(t, dir, "triggers/answer.trigger.yaml", "  timeout: 10s\n", "  timeout: 10s\n  history: all\n")
	for deadline := time.Now().Add(20 * time.Second); len(s.endedRunIDs(t, "http:answer", "")) == 0; {
		request(t, "GET", s.triggers+"/answer/Anna", "", "")
		if time.Now().After(deadline) {
			t.Fatal("history: all not picked up")
		}
		time.Sleep(100 * time.Millisecond)
	}
	for i := range 250 {
		if r := request(t, "GET", s.triggers+"/answer/Anna", "", ""); r.status != http.StatusOK {
			t.Fatalf("call %d with history: all: %d %s", i, r.status, r.body)
		}
	}
	// The runs stay in the run history; the list shows the newest, the filter finds the
	// run from the editor behind the many http runs.
	if n := len(s.runIDs(t, "http:answer", "")); n < 100 {
		t.Errorf("%d http runs in the list, want them kept with history: all", n)
	}
	if !slices.Contains(s.runIDs(t, "", "?trigger=editor"), started.ID) {
		t.Error("the run from the editor is not found with ?trigger=editor")
	}
}
