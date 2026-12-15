package server

import (
	"net/http"
	"path/filepath"
	"strings"
	"testing"
)

// A test file has the kind test in the tree, its schema comes from GET /schemas/test and
// /validate checks it like runnel validate: fields, target, IDs and files (S117c).
func TestTestFile(t *testing.T) {
	dir, s := newProject(t)
	test := "kind: Test\napiVersion: runnel/v1\nworkflow: import\nexpect:\n  status: success\n  ran: [greet]\n"
	writeFile(t, filepath.Join(dir, "tests", "import.test.yaml"), test)
	expect(t, do(t, s, "GET", "/api/v1/projects/current/tree", ""), http.StatusOK, `"kind": "test"`)
	expect(t, do(t, s, "GET", "/api/v1/schemas/test", ""), http.StatusOK, `"mocks"`)
	expect(t, do(t, s, "POST", "/api/v1/validate", `{"path":"tests/import.test.yaml"}`), http.StatusOK, `"errors": 0`)

	for _, tt := range []struct{ content, want string }{
		{strings.Replace(test, "[greet]", "[nope]", 1), `no step \"nope\"`},
		{strings.Replace(test, "workflow: import", "workflow: missing", 1), "missing"},
		{strings.Replace(test, "status: success", "status: maybe", 1), "maybe"},
		{"kind: [\n", `"severity": "error"`},
	} {
		rec := do(t, s, "POST", "/api/v1/validate", mustJSON(t, map[string]string{"path": "tests/import.test.yaml", "content": tt.content}))
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"severity": "error"`) || !strings.Contains(rec.Body.String(), tt.want) {
			t.Errorf("%q: %d %s", tt.content, rec.Code, rec.Body)
		}
	}
}
