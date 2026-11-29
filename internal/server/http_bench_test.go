package server

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/runnelhq/runnel/internal/actions"
	"github.com/runnelhq/runnel/internal/logfile"
	"github.com/runnelhq/runnel/internal/transforms"
)

// BenchmarkHTTPTrigger measures requests to an http trigger with response: run (load
// probe of S38b2): routing, parameters, preparing the run (cached) and the answer;
// without keeping the run (history: none), kept in memory, and kept in the run history
// (ADR 0026, S26a).
//
//	go test ./internal/server -run XXX -bench HTTPTrigger -benchmem
func BenchmarkHTTPTrigger(b *testing.B) {
	for _, c := range []struct {
		name, history, dir string
		log                bool
	}{
		{"none", "none", "", false},
		{"memory", "all", "", false},
		{"stored", "all", b.TempDir(), false},
		{"logged", "all", "", true}, // a line per run in the server log, as JSON (S71)
	} {
		b.Run(c.name, func(b *testing.B) { benchHTTPTrigger(b, c.history, c.dir, c.log) })
	}
}

func benchHTTPTrigger(b *testing.B, history, historyDir string, log bool) {
	dir := b.TempDir()
	for name, content := range map[string]string{
		"project.yaml": "kind: Project\napiVersion: runnel/v1\nname: p\n",
		"workflows/w.workflow.yaml": "kind: Workflow\napiVersion: runnel/v1\nname: w\nparameters:\n  - { name: ID, type: int }\n" +
			"actions:\n  - { id: start, type: core.start }\n  - { id: reply, type: http.response, with: { body: { id: \"{{ params.ID }}\" } } }\n" +
			"  - { id: log, type: core.log, with: { message: \"answered {{ params.ID }}\" } }\n" +
			"links:\n  - { from: start, to: reply }\n  - { from: reply, to: log }\n",
		"triggers/w.yaml": "kind: Trigger\napiVersion: runnel/v1\nname: w\ntype: http\ntarget: workflows/w.workflow.yaml\n" +
			// No own limit: RunParallel answers faster than runs with a stored history end
			// (http.response comes before core.log), so the default of 4 gave 429 (tested elsewhere).
			"with: { method: GET, path: \"/w/{ID}\", auth: none, response: run, maxConcurrentRuns: 0, history: " + history + " }\n",
	} {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			b.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			b.Fatal(err)
		}
	}
	var warnings atomic.Int64 // e.g. "the run history cannot keep up"
	var logger *slog.Logger
	if log {
		logger = slog.New(logfile.NewHandler(io.Discard, logfile.Options{Format: logfile.FormatJSON}))
	}
	s, err := New(Options{Dir: dir, Registry: actions.Builtin(), Transforms: transforms.Builtin(), HistoryDir: historyDir, Logger: logger,
		Warn: func(m string) {
			if warnings.Add(1) <= 3 {
				b.Log(m)
			}
		}})
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() {
		_ = s.Close() // writes what is queued for the history
		if n := warnings.Load(); n > 0 {
			b.Errorf("%d warnings of the server log", n)
		}
	})
	s.triggers.Reload()
	if p := s.triggers.Problems(); len(p) > 0 {
		b.Fatal(p)
	}
	b.ReportAllocs()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			r := httptest.NewRequest(http.MethodGet, "/w/7", strings.NewReader(""))
			r.Host = "127.0.0.1:7301"
			w := httptest.NewRecorder()
			s.triggers.ServeHTTP(w, r)
			if w.Code != 200 {
				b.Error(w.Code, w.Body)
				return
			}
		}
	})
}
