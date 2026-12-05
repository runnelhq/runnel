package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/runnelhq/runnel/internal/actions"
	"github.com/runnelhq/runnel/internal/engine/workflow"
	"github.com/runnelhq/runnel/internal/runs"
	"github.com/runnelhq/runnel/internal/server/health"
	"github.com/runnelhq/runnel/internal/server/project"
)

// sampleLine is a line of a sample in the text format 0.0.4: name, labels, value.
var sampleLine = regexp.MustCompile(`^([a-zA-Z_:][a-zA-Z0-9_:]*)(\{([a-zA-Z_][a-zA-Z0-9_]*="([^"\\\n]|\\["\\n])*",?)*\})? (-?[0-9.e+]+|\+Inf)$`)

// checkFormat checks the text format: each sample follows # HELP and # TYPE of its
// metric (histograms with the suffixes _bucket, _sum and _count), each metric once.
func checkFormat(t *testing.T, body string) map[string]string {
	t.Helper()
	samples := map[string]string{}
	types := map[string]string{}
	current := ""
	for i, line := range strings.Split(strings.TrimSuffix(body, "\n"), "\n") {
		switch {
		case strings.HasPrefix(line, "# HELP "):
			name := strings.Fields(line)[2]
			if _, dup := types[name]; dup {
				t.Errorf("line %d: %s twice", i+1, name)
			}
			current = name
		case strings.HasPrefix(line, "# TYPE "):
			f := strings.Fields(line)
			if len(f) != 4 || f[2] != current {
				t.Errorf("line %d: %q without # HELP", i+1, line)
				continue
			}
			types[f[2]] = f[3]
		default:
			m := sampleLine.FindStringSubmatch(line)
			if m == nil {
				t.Errorf("line %d: not a sample: %q", i+1, line)
				continue
			}
			name := m[1]
			if types[current] == "histogram" {
				name = strings.TrimSuffix(strings.TrimSuffix(strings.TrimSuffix(name, "_bucket"), "_sum"), "_count")
			}
			if name != current {
				t.Errorf("line %d: %s after # TYPE %s", i+1, m[1], current)
			}
			key := line[:strings.LastIndexByte(line, ' ')]
			if _, dup := samples[key]; dup {
				t.Errorf("line %d: sample %s twice", i+1, key)
			}
			samples[key] = m[len(m)-1]
		}
	}
	return samples
}

func getMetrics(t *testing.T, s *Server, target string) map[string]string {
	t.Helper()
	rec := do(t, s, "GET", target, "")
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != health.MetricsContentType || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("status %d, headers %v: %s", rec.Code, rec.Header(), rec.Body)
	}
	return checkFormat(t, rec.Body.String())
}

func TestMetrics(t *testing.T) {
	s := healthServer(t, Options{}, map[string]string{
		"workflows/broken.workflow.yaml": failingWorkflow,
		"triggers/nightly.yaml":          "kind: Trigger\napiVersion: runnel/v1\nname: nightly\ntype: cron\ntarget: workflows/broken.workflow.yaml\nwith: { schedule: \"0 3 * * *\" }\n",
		"triggers/off.yaml":              "kind: Trigger\napiVersion: runnel/v1\nname: off\ntype: interval\nenabled: false\ntarget: workflows/wait.workflow.yaml\nwith: { every: 1h }\n",
		"triggers/bad.yaml":              "kind: Trigger\napiVersion: runnel/v1\nname: bad\ntype: interval\ntarget: workflows/missing.workflow.yaml\nwith: { every: 1h }\n",
	})
	m := getMetrics(t, s, "/api/v1/metrics")
	for key, want := range map[string]string{
		`runnel_runs_total{status="failed",trigger="cron"}`:      "0",
		`runnel_runs_total{status="succeeded",trigger="editor"}`: "0",
		`runnel_runs_running`:                                           "0",
		`runnel_scheduler_up`:                                           "1",
		`runnel_triggers{state="enabled"}`:                              "1",
		`runnel_triggers{state="disabled"}`:                             "1",
		`runnel_triggers{state="error"}`:                                "1",
		`runnel_error_workflow_queue`:                                   "0",
		`runnel_history_writable`:                                       "1",
		`runnel_disk_free_bytes`:                                        "53687091200",
		`runnel_disk_total_bytes`:                                       "107374182400",
		`runnel_run_duration_seconds_count{status="failed"}`:            "0",
		`runnel_run_duration_seconds_bucket{status="failed",le="+Inf"}`: "0",
	} {
		if m[key] != want {
			t.Errorf("%s = %q, want %q", key, m[key], want)
		}
	}
	if m[`runnel_history_bytes`] == "" || m[`runnel_history_bytes`] == "0" || m[`process_start_time_seconds`] == "" {
		t.Errorf("history %q, start %q", m[`runnel_history_bytes`], m[`process_start_time_seconds`])
	}
	if _, ok := m[`runnel_trigger_listener_up`]; ok {
		t.Error("listener without one configured")
	}

	// A failed run of the cron trigger and a run started in the editor.
	nightly := ""
	for _, tr := range s.triggers.List() {
		if tr.Name == "nightly" {
			nightly = tr.Name
			s.triggers.Tick(tr.Next)
		}
	}
	if nightly == "" {
		t.Fatal("no trigger nightly")
	}
	run := startRun(t, s, `{"path": "workflows/wait.workflow.yaml", "environment": "dev"}`)
	waitRun(t, s, run.ID, func(d runs.Detail) bool { return d.Status != runs.StatusRunning })
	waitFor(t, "two ended runs", func() bool { c := s.runs.Metrics().Count; return c[0]+c[1] == 2 })

	rec := do(t, s, "GET", "/metrics", "")
	m = checkFormat(t, rec.Body.String())
	for key, want := range map[string]string{
		`runnel_runs_total{status="failed",trigger="cron"}`:                "1",
		`runnel_runs_total{status="succeeded",trigger="editor"}`:           "1",
		`runnel_runs_total{status="succeeded",trigger="cron"}`:             "0",
		`runnel_run_duration_seconds_count{status="failed"}`:               "1",
		`runnel_run_duration_seconds_bucket{status="succeeded",le="+Inf"}`: "1",
		`runnel_run_duration_seconds_bucket{status="succeeded",le="7200"}`: "1",
	} {
		if m[key] != want {
			t.Errorf("%s = %q, want %q", key, m[key], want)
		}
	}
	// No paths, names of files, workflows or triggers.
	for _, secret := range []string{s.proj.Dir, filepath.ToSlash(s.proj.Dir), "nightly", "broken", "wait.workflow", "workflows/", "triggers/", "boom", "demo"} {
		if strings.Contains(rec.Body.String(), secret) {
			t.Errorf("metrics contain %q", secret)
		}
	}
}

// The text format of a fixed state: all metrics, an escaped version, a listener with a
// certificate.
func TestMetricsGolden(t *testing.T) {
	var h health.Report
	h.Version = "v1.0.0 \"rc\"\\\nnext"
	h.StartedAt = time.Date(2026, 11, 29, 8, 0, 0, 500e6, time.UTC)
	h.Scheduler.Running, h.Scheduler.Triggers, h.Scheduler.Active = true, 5, 4
	h.Scheduler.Problems = []project.Problem{{File: "triggers/a.yaml"}, {File: "triggers/a.yaml"}, {File: "triggers/b.yaml"}}
	h.Runs.Running, h.Runs.OnErrorQueue = 2, 1
	h.History.Enabled, h.History.Writable, h.History.SizeBytes = true, true, 3145728
	h.Disk.FreeBytes, h.Disk.TotalBytes = 53687091200, 107374182400
	end := time.Date(2028, 11, 20, 10, 0, 0, 0, time.UTC)
	h.Listener = &health.Listener{Running: true, TLS: true, NotAfter: &end}
	var rm runs.Metrics
	rm.Add(workflow.Succeeded, "", 40*time.Millisecond)
	rm.Add(workflow.Succeeded, "cron:nightly", 90*time.Second)
	rm.Add(workflow.Failed, "http:import", 2500*time.Millisecond)
	rm.Add(workflow.Cancelled, "error", 4*time.Hour)
	snap := rm.Snapshot()
	rec := httptest.NewRecorder()
	health.WriteMetrics(rec, h, &snap)
	checkFormat(t, rec.Body.String())
	if !strings.Contains(rec.Body.String(), `runnel_build_info{version="v1.0.0 \"rc\"\\\nnext"} 1`) {
		t.Error("version not escaped")
	}
	golden(t, "metrics.golden", rec.Body.Bytes())
}

// GET /metrics is protected like GET /health: no token, but only local clients.
func TestMetricsGuard(t *testing.T) {
	_, s := newProject(t)
	for _, target := range []string{"/api/v1/metrics", "/metrics"} {
		expect(t, do(t, s, "GET", target, "", "Host", "evil.example:7300"), http.StatusForbidden, "localhost or 127.0.0.1")
		expect(t, do(t, s, "GET", target, "", "Host", "192.168.1.10:7300"), http.StatusForbidden, "localhost or 127.0.0.1")
		expect(t, do(t, s, "GET", target, "", "Origin", "http://evil.example"), http.StatusForbidden, "other origins")
		expect(t, do(t, s, "GET", target, "", "Host", "localhost:7300"), http.StatusOK, "runnel_scheduler_up 0")
	}
	expect(t, do(t, s, "POST", "/api/v1/metrics", ""), http.StatusNotFound, "unknown endpoint")
	expect(t, do(t, s, "POST", "/metrics", ""), http.StatusMethodNotAllowed, "method not allowed")
}

func TestMetricsWithoutProject(t *testing.T) {
	_, h := newHost(t)
	for _, target := range []string{"/api/v1/metrics", "/metrics"} {
		rec := doHost(t, h, "GET", target, "")
		if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != health.MetricsContentType {
			t.Fatalf("%s: status %d: %s", target, rec.Code, rec.Body)
		}
		m := checkFormat(t, rec.Body.String())
		if _, ok := m[`process_start_time_seconds`]; !ok || len(m) == 0 {
			t.Errorf("%s: %v", target, m)
		}
		if _, ok := m[`runnel_runs_running`]; ok {
			t.Errorf("%s: runs without project", target)
		}
	}
	expect(t, doHost(t, h, "GET", "/metrics", "", "Origin", "http://evil.example"), http.StatusForbidden, "other origins")
}

// BenchmarkMetrics measures GET /metrics of a server with a history and a few triggers.
//
//	go test ./internal/server -run XXX -bench Metrics -benchmem
func BenchmarkMetrics(b *testing.B) {
	dir := filepath.Join(b.TempDir(), "demo")
	writeFile(b, filepath.Join(dir, "project.yaml"), "kind: Project\napiVersion: runnel/v1\nname: demo\n")
	writeFile(b, filepath.Join(dir, "workflows", "w.workflow.yaml"), workflowYAML)
	for _, name := range []string{"a", "b", "c", "d"} {
		writeFile(b, filepath.Join(dir, "triggers", name+".yaml"), "kind: Trigger\napiVersion: runnel/v1\nname: "+name+
			"\ntype: interval\ntarget: workflows/w.workflow.yaml\nwith: { every: 1h }\n")
	}
	s, err := New(Options{Dir: dir, Registry: actions.Builtin(), UI: fstest.MapFS{}, HistoryDir: b.TempDir()})
	if err != nil {
		b.Fatal(err)
	}
	defer func() { _ = s.Shutdown(context.Background()); _ = s.Close() }()
	s.triggers.Reload()
	h := s.Handler()
	req, _ := http.NewRequest(http.MethodGet, "/api/v1/metrics", nil)
	req.Host = "127.0.0.1:7300"
	b.ReportAllocs()
	for b.Loop() {
		h.ServeHTTP(httptest.NewRecorder(), req)
	}
}
