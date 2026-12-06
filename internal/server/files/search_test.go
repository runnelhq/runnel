package files

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/runnelhq/runnel/internal/search"
	"github.com/runnelhq/runnel/internal/server/project"
)

func searchAPI(t *testing.T) *API {
	t.Helper()
	dir := t.TempDir()
	for name, content := range map[string]string{
		"project.yaml":                   "name: demo\n",
		"workflows/import.workflow.yaml": "actions:\n  - id: read\n    with: { path: ${INBOX}/a.csv }\n",
		".env":                           "INBOX=secret\n",
	} {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	proj, err := project.Open(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = proj.Close() })
	return &API{Proj: proj}
}

func get(api *API, target string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	api.Search(rec, httptest.NewRequest(http.MethodGet, target, nil))
	return rec
}

func TestSearchEndpoint(t *testing.T) {
	api := searchAPI(t)
	rec := get(api, "/api/v1/search?q=inbox&word=1")
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var res search.Result
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	// The hidden .env is not searched.
	if res.Matches != 1 || len(res.Files) != 1 || res.Files[0].Path != "workflows/import.workflow.yaml" || res.Files[0].Lines[0].Line != 3 {
		t.Errorf("result = %+v", res)
	}
	rec = get(api, "/api/v1/search?q=INBOX&case=1&files=project.yaml")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"files": []`) {
		t.Errorf("filter: %d %s", rec.Code, rec.Body)
	}
}

func TestSearchRejects(t *testing.T) {
	api := searchAPI(t)
	for target, want := range map[string]string{
		"/api/v1/search":             "the search text is empty",
		"/api/v1/search?q=(&regex=1": "invalid regular expression: missing closing )",
		"/api/v1/search?q=a&files=[": "invalid pattern in the filter",
		"/api/v1/search?q=" + strings.Repeat("a", search.MaxQuery+1):           "too long",
		"/api/v1/search?q=a&files=" + strings.Repeat("a", 4*search.MaxQuery+1): "the filter is too long",
	} {
		rec := get(api, target)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), want) {
			t.Errorf("%.60s: %d %s", target, rec.Code, rec.Body)
		}
	}
	// All slots taken: 429.
	for range cap(searchSlots) {
		searchSlots <- struct{}{}
	}
	rec := get(api, "/api/v1/search?q=a")
	for range cap(searchSlots) {
		<-searchSlots
	}
	if rec.Code != http.StatusTooManyRequests {
		t.Errorf("busy: %d %s", rec.Code, rec.Body)
	}
}
