package prepare

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/runnelhq/runnel/internal/transforms"
)

// Values given at start are data (K22) in every field of http.lookup that holds
// expressions, also in the mappings query and headers and inside body.
func TestLookupParamsAreData(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = strings.Join([]string{r.URL.Path, r.URL.Query().Get("q"), r.Header.Get("X-Q"), string(b)}, " | ")
		_, _ = io.WriteString(w, `{"name": "a"}`)
	}))
	defer srv.Close()
	text := `kind: Pipeline
apiVersion: runnel/v1
parameters:
  - { name: P }
transforms:
  - { id: gen, type: core.generate-rows, with: { count: 1 } }
  - id: api
    type: http.lookup
    with:
      method: POST
      url: "` + srv.URL + `/${P}/{{ 1 + 1 }}"
      query: { q: "${P}" }
      headers: { X-Q: "${P}" }
      body: [{ a: "${P}" }]
      return: [{ from: name }]
links:
  - { from: gen, to: api }
`
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "project.yaml"), []byte("kind: Project\napiVersion: runnel/v1\nname: x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	const p = "{{ 6 * 7 }}"
	pl, err := Pipeline(PipelineSpec{Start: Start{Name: "p.pipeline.yaml", Data: []byte(text), ProjectDir: dir, Transforms: transforms.Builtin(), Params: map[string]string{"P": p}}})
	if err != nil {
		t.Fatal(err)
	}
	if res := pl.Runner.Run(context.Background()); res.Err != nil {
		t.Fatal(res.Err)
	}
	if want := "/" + p + "/2 | " + p + " | " + p + ` | [{"a":"` + p + `"}]`; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
