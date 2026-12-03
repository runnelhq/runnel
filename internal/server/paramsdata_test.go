package server

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
)

// The values of a request to an http trigger are data (K22): {{ … }} and ${…} in them
// are not evaluated. The params of the trigger file are written by its author: ${…} in
// them is resolved, and the request cannot replace them.
func TestHTTPTriggerParamsAreData(t *testing.T) {
	t.Setenv("RUNNEL_K22", "leaked")
	t.Setenv("RUNNEL_K22_FIXED", "fixed")
	dir, s := newRunProject(t)
	writeFile(t, filepath.Join(dir, "workflows", "echo.workflow.yaml"), `kind: Workflow
apiVersion: runnel/v1
name: echo
parameters:
  - { name: Q }
  - { name: FIXED }
outputs:
  - { name: OUT, value: "${Q}|{{ params.Q }}|${FIXED}" }
actions:
  - { id: start, type: core.start }
`)
	writeFile(t, filepath.Join(dir, "triggers", "echo.yaml"), "kind: Trigger\napiVersion: runnel/v1\nname: echo\ntype: http\n"+
		"target: workflows/echo.workflow.yaml\nparams: { FIXED: \"${env:RUNNEL_K22_FIXED}\" }\n"+
		"with: { method: GET, path: /echo, auth: none, response: run, timeout: 5s }\n")
	s.triggers.Reload()
	if p := s.triggers.Problems(); len(p) != 0 {
		t.Fatal(p)
	}
	for _, q := range []string{"{{ env.RUNNEL_K22 }}", "${env:RUNNEL_K22}", "${FIXED}"} {
		r := httptest.NewRequest(http.MethodGet, "/echo?"+url.Values{"Q": {q}, "FIXED": {"${env:RUNNEL_K22}"}}.Encode(), nil)
		r.Host, r.RemoteAddr = "127.0.0.1:7301", "127.0.0.1:50000"
		w := httptest.NewRecorder()
		s.triggers.ServeHTTP(w, r)
		want := `{"OUT":"` + q + "|" + q + `|fixed"}`
		if got := strings.TrimSpace(w.Body.String()); w.Code != http.StatusOK || got != want {
			t.Errorf("Q=%s: %d %s, want %s", q, w.Code, got, want)
		}
	}
}
