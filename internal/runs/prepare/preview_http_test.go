package prepare

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/runnelhq/runnel/internal/engine/pipeline"
	"github.com/runnelhq/runnel/internal/transforms"
)

// TestPreviewPages checks that http.input asks for no page more once the preview is full,
// also when a page ends exactly at the limit (S108a).
func TestPreviewPages(t *testing.T) {
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		n := requests.Add(1)
		_, _ = fmt.Fprintf(w, `[{"n":%d},{"n":%d}]`, 2*n-1, 2*n)
	}))
	defer srv.Close()
	text := "kind: Pipeline\napiVersion: runnel/v1\ntransforms:\n  - { id: read, type: http.input, with: { url: \"" + srv.URL + "\", paginate: { style: page } } }\n"
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "project.yaml"), []byte("kind: Project\napiVersion: runnel/v1\nname: preview\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct{ limit, pages int }{{4, 2}, {5, 3}} {
		requests.Store(0)
		p, err := Pipeline(PipelineSpec{Start: Start{Name: "p.pipeline.yaml", Data: []byte(text), ProjectDir: dir, Transforms: transforms.Builtin()},
			Preview: &PreviewSpec{UpTo: "read", Limit: tt.limit}})
		if err != nil {
			t.Fatal(err)
		}
		res := p.Runner.Run(context.Background())
		if res.Status != pipeline.Succeeded || res.Counts["read"].Written != int64(tt.limit) || int(requests.Load()) != tt.pages {
			t.Errorf("limit %d: %s %v, %d records, %d requests", tt.limit, res.Status, res.Err, res.Counts["read"].Written, requests.Load())
		}
	}
}
