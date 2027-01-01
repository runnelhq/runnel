package server

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/runnelhq/runnel/internal/actions"
	"github.com/runnelhq/runnel/internal/server/editing"
	"github.com/runnelhq/runnel/internal/testrun"
	"github.com/runnelhq/runnel/internal/transforms"
)

// testsServer serves a copy of examples/tests.
func testsServer(t *testing.T) (string, *Server) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "tests")
	if err := os.CopyFS(dir, os.DirFS(filepath.Join("..", "..", "examples", "tests"))); err != nil {
		t.Fatal(err)
	}
	s, err := New(Options{Dir: dir, Registry: actions.Builtin(), Transforms: transforms.Builtin(), UI: fstest.MapFS{}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = s.Shutdown(context.Background())
		_ = s.Close()
	})
	return dir, s
}

func runTest(t *testing.T, s *Server, body string) editing.TestResponse {
	t.Helper()
	rec := do(t, s, "POST", "/api/v1/tests/run", body)
	var res editing.TestResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("%d %s %v", rec.Code, rec.Body, err)
	}
	return res
}

// A pipeline test that fails gives its differences and the rows of the transform under
// expect; with accept, the new content of the test file, which stays unchanged (E46b).
func TestRunPipelineTest(t *testing.T) {
	dir, s := testsServer(t)
	res := runTest(t, s, `{"path": "tests/wrong-gross.test.yaml"}`)
	if res.Status != testrun.Failed || res.DiffCount != 2 || res.Name != "wrong-gross" || res.Description == "" {
		t.Errorf("result %+v", res)
	}
	if res.Target == nil || res.Target.Kind != "pipeline" || res.Target.Name != "orders" || res.Target.Path != "pipelines/orders.pipeline.yaml" {
		t.Errorf("target %+v", res.Target)
	}
	if su := res.Setup; su == nil || len(su.Inputs) != 1 || su.Inputs[0].ID != "read" || su.Inputs[0].Records == nil || *su.Inputs[0].Records != 3 ||
		len(su.NotRun) != 1 || su.NotRun[0].ID != "write" || su.NotRun[0].Type != "csv.output" || su.Expect != nil {
		t.Errorf("setup %+v", res.Setup)
	}
	if len(res.Records) != 1 {
		t.Fatalf("records %+v", res.Records)
	}
	recs := res.Records[0]
	if recs.Transform != "write" || recs.Order != "exact" || recs.Expected != 1 || recs.Got != 2 || len(recs.Rows) != 2 {
		t.Fatalf("records %+v", recs)
	}
	if r := recs.Rows[0]; r.Mark != testrun.RowDiff || len(r.Fields) != 1 || r.Fields[0] != "gross" || r.Expected["gross"] != float64(180) {
		t.Errorf("row 1 %+v", r)
	}
	if r := recs.Rows[1]; r.Mark != testrun.RowExtra || r.Expected != nil || r.Got["customer"] != "Dee" {
		t.Errorf("row 2 %+v", r)
	}
	if strings.Join(recs.Fields, ",") != "nr,customer,amount,gross" {
		t.Errorf("fields %v", recs.Fields)
	}
	if len(res.Log) == 0 || !strings.Contains(res.Log[len(res.Log)-1].Msg, `pipeline "orders"`) || res.Changes != nil {
		t.Errorf("log %+v, changes %+v", res.Log, res.Changes)
	}

	before, _ := os.ReadFile(filepath.Join(dir, "tests", "wrong-gross.test.yaml"))
	res = runTest(t, s, `{"path": "tests/wrong-gross.test.yaml", "accept": true}`)
	if len(res.Changes) != 1 || res.NotAccepted != "" {
		t.Fatalf("changes %+v, %q", res.Changes, res.NotAccepted)
	}
	c := res.Changes[0]
	if c.Path != "tests/wrong-gross.test.yaml" || len(c.Transforms) != 1 || c.Transforms[0] != "write" ||
		!strings.Contains(c.Content, "gross: 178.5") || !strings.Contains(c.Content, "customer: Dee") || !strings.Contains(c.Content, "# Fails on purpose") {
		t.Errorf("change %+v", c)
	}
	if after, _ := os.ReadFile(filepath.Join(dir, "tests", "wrong-gross.test.yaml")); string(after) != string(before) {
		t.Error("accept wrote the test file")
	}

	if res := runTest(t, s, `{"path": "tests/large-orders.test.yaml", "accept": true}`); res.Status != testrun.Passed || res.DiffCount != 0 ||
		len(res.Diffs) != 0 || res.Records[0].Rows[0].Mark != testrun.RowSame || res.Changes != nil {
		t.Errorf("passed test %+v", res)
	}
}

// A workflow test gives how the run ended, its outputs and the path; accept writes only
// outputs and tells that the other differences stay.
func TestRunWorkflowTest(t *testing.T) {
	_, s := testsServer(t)
	res := runTest(t, s, `{"path": "tests/open-orders-few.test.yaml", "accept": true}`)
	if res.Status != testrun.Failed || res.DiffCount != 2 || res.RunStatus != "success" || res.Outputs["OPEN"] != float64(1) {
		t.Errorf("result %+v", res)
	}
	if res.Steps["fetch"] != "succeeded" || res.Steps["few"] != "succeeded" || res.Steps["many"] != "skipped" || res.Records != nil {
		t.Errorf("steps %+v", res.Steps)
	}
	if su := res.Setup; su == nil || strings.Join(su.Mocks, ",") != "fetch" || su.Expect == nil || su.Expect.Outputs["OPEN"] != float64(2) ||
		strings.Join(su.Expect.Ran, ",") != "many" || su.Inputs != nil || su.NotRun != nil {
		t.Errorf("setup %+v", res.Setup)
	}
	if len(res.Changes) != 1 || len(res.Changes[0].Outputs) != 1 || !strings.Contains(res.Changes[0].Content, "OPEN: 1") || res.NotAccepted == "" {
		t.Errorf("changes %+v, %q", res.Changes, res.NotAccepted)
	}
	if res := runTest(t, s, `{"path": "tests/open-orders-many.test.yaml"}`); res.Status != testrun.Passed {
		t.Errorf("passed test %+v", res)
	}
}

// A test that cannot run gives the reason with the place in the file; nothing is accepted.
func TestRunTestError(t *testing.T) {
	dir, s := testsServer(t)
	writeFile(t, filepath.Join(dir, "tests", "bad.test.yaml"), "kind: Test\napiVersion: runnel/v1\nworkflow: open-orders\nexpect:\n  ran: [nope]\n")
	res := runTest(t, s, `{"path": "tests/bad.test.yaml", "accept": true}`)
	if res.Status != testrun.Error || len(res.Problems) != 1 || res.Problems[0].File != "tests/bad.test.yaml" || res.Problems[0].Line != 5 || res.Changes != nil || res.NotAccepted != "" {
		t.Errorf("result %+v", res)
	}
	writeFile(t, filepath.Join(dir, "tests", "broken.test.yaml"), "kind: [\n")
	if res := runTest(t, s, `{"path": "tests/broken.test.yaml"}`); res.Status != testrun.Error || len(res.Problems) == 0 || res.Target != nil {
		t.Errorf("broken file %+v", res)
	}
	// The editor's limit wins over the timeout of the test. 0 is over at once; with any time, however
	// short, the test can end first where the clock has coarse steps (Windows).
	s.editAPI.TestTimeout = 0
	if res := runTest(t, s, `{"path": "tests/large-orders.test.yaml"}`); res.Status != testrun.Error || !strings.Contains(res.Error, "took longer than 0s") {
		t.Errorf("timeout %+v", res)
	}
}

// Requests that are refused (E46b): 400, 403, 404, 413 and 429.
func TestRunTestRefused(t *testing.T) {
	_, s := testsServer(t)
	url := "/api/v1/tests/run"
	for _, tc := range []struct {
		body, want string
		status     int
	}{
		{`{"path": `, "invalid request", http.StatusBadRequest},
		{`{"path": "tests/large-orders.test.yaml", "nope": 1}`, "invalid request", http.StatusBadRequest},
		{`{"path": "../x.test.yaml"}`, "invalid path", http.StatusBadRequest},
		{`{"path": "pipelines/orders.pipeline.yaml"}`, "only test files", http.StatusBadRequest},
		{`{"path": "tests/missing.test.yaml"}`, "file not found", http.StatusNotFound},
		{`{"path": "` + strings.Repeat("x", editing.MaxTestBody) + `"}`, "larger than", http.StatusRequestEntityTooLarge},
	} {
		if rec := do(t, s, "POST", url, tc.body); rec.Code != tc.status || !strings.Contains(rec.Body.String(), tc.want) {
			t.Errorf("%.60s: %d %s", tc.body, rec.Code, rec.Body)
		}
	}
	body := `{"path": "tests/large-orders.test.yaml"}`
	expect(t, do(t, s, "POST", url, body, "Origin", "http://evil.example"), http.StatusForbidden, "other origins")
	expect(t, do(t, s, "POST", url, body, "Host", "evil.example"), http.StatusForbidden, "localhost")

	for range editing.TestConcurrency {
		s.editAPI.TestSlots <- struct{}{}
	}
	expect(t, do(t, s, "POST", url, body), http.StatusTooManyRequests, "try again")
	for range editing.TestConcurrency {
		<-s.editAPI.TestSlots
	}
	expect(t, do(t, s, "POST", url, body), http.StatusOK, `"status": "passed"`)
}
