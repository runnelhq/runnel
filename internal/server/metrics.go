package server

import (
	"bytes"
	"net/http"
	"strconv"
	"strings"

	"github.com/runnelhq/runnel/internal/runs"
)

// MetricsContentType is the type of GET /metrics: the text format 0.0.4 of Prometheus.
const MetricsContentType = "text/plain; version=0.0.4; charset=utf-8"

func (s *Server) handleMetrics(w http.ResponseWriter, _ *http.Request) {
	m := s.runs.Metrics()
	writeMetrics(w, s.health(), &m)
}

// writeMetrics writes the metrics (S43b) from the state of GET /health and the counts
// of the ended runs; m is nil while there is no project. Labels have few values: no
// paths, names of files, workflows or triggers, parameters or secrets.
func writeMetrics(w http.ResponseWriter, h Health, m *runs.MetricsSnapshot) {
	var p promWriter
	p.b.Grow(16 << 10)
	p.metric("runnel_build_info", "gauge", "Version of runnel; the value is always 1.")
	p.sample("runnel_build_info", 1, "version", h.Version)
	p.metric("process_start_time_seconds", "gauge", "Start of the process in seconds since the Unix epoch.")
	p.sample("process_start_time_seconds", float64(h.StartedAt.UnixMilli())/1000)
	if m != nil {
		p.metric("runnel_runs_total", "counter", "Runs that ended since the start, by final status and what started them.")
		for si, st := range runs.MetricStatuses {
			for ti, tr := range runs.MetricTriggers {
				p.sample("runnel_runs_total", float64(m.Runs[si][ti]), "status", string(st), "trigger", tr)
			}
		}
		p.metric("runnel_runs_running", "gauge", "Runs running now.")
		p.sample("runnel_runs_running", float64(h.Runs.Running))
		p.metric("runnel_run_duration_seconds", "histogram", "Duration of the runs that ended since the start, by final status.")
		for si, st := range runs.MetricStatuses {
			for bi := range runs.DurationBuckets {
				p.sample("runnel_run_duration_seconds_bucket", float64(m.Buckets[si][bi]), "status", string(st), "le", bucketLabels[bi])
			}
			p.sample("runnel_run_duration_seconds_bucket", float64(m.Count[si]), "status", string(st), "le", "+Inf")
			p.sample("runnel_run_duration_seconds_sum", m.Sum[si], "status", string(st))
			p.sample("runnel_run_duration_seconds_count", float64(m.Count[si]), "status", string(st))
		}
		p.metric("runnel_scheduler_up", "gauge", "1 if the scheduler of the triggers is running.")
		p.sample("runnel_scheduler_up", boolValue(h.Scheduler.Running))
		p.metric("runnel_triggers", "gauge", "Triggers loaded (enabled, disabled) and trigger files with errors that are not loaded (error).")
		p.sample("runnel_triggers", float64(h.Scheduler.Active), "state", "enabled")
		p.sample("runnel_triggers", float64(h.Scheduler.Triggers-h.Scheduler.Active), "state", "disabled")
		p.sample("runnel_triggers", float64(len(problemFiles(h.Scheduler.Problems))), "state", "error")
		p.metric("runnel_error_workflow_queue", "gauge", "Failed runs waiting for their error workflow.")
		p.sample("runnel_error_workflow_queue", float64(h.Runs.OnErrorQueue))
	}
	if h.History.Enabled {
		p.metric("runnel_history_writable", "gauge", "1 if the run history can be written.")
		p.sample("runnel_history_writable", boolValue(h.History.Writable))
		p.metric("runnel_history_bytes", "gauge", "Size of the file of the run history with its write-ahead log.")
		p.sample("runnel_history_bytes", float64(h.History.SizeBytes))
	}
	if h.Disk.Error == "" {
		p.metric("runnel_disk_free_bytes", "gauge", "Free space on the disk of the data folder.")
		p.sample("runnel_disk_free_bytes", float64(h.Disk.FreeBytes))
		p.metric("runnel_disk_total_bytes", "gauge", "Size of the disk of the data folder.")
		p.sample("runnel_disk_total_bytes", float64(h.Disk.TotalBytes))
	}
	if l := h.Listener; l != nil {
		p.metric("runnel_trigger_listener_up", "gauge", "1 if the listener of the http triggers is open.")
		p.sample("runnel_trigger_listener_up", boolValue(l.Running))
		if l.NotAfter != nil {
			p.metric("runnel_trigger_listener_cert_expiry_timestamp_seconds", "gauge", "End of the certificate of the listener of the http triggers in seconds since the Unix epoch.")
			p.sample("runnel_trigger_listener_cert_expiry_timestamp_seconds", float64(l.NotAfter.Unix()))
		}
	}
	w.Header().Set("Content-Type", MetricsContentType)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(p.b.Bytes())
}

// promWriter writes the text format of Prometheus.
type promWriter struct{ b bytes.Buffer }

func (p *promWriter) metric(name, typ, help string) {
	p.b.WriteString("# HELP " + name + " " + help + "\n# TYPE " + name + " " + typ + "\n")
}

// sample writes a line of the metric with labels given as name, value pairs.
func (p *promWriter) sample(name string, v float64, labels ...string) {
	p.b.WriteString(name)
	for i := 0; i+1 < len(labels); i += 2 {
		if i == 0 {
			p.b.WriteByte('{')
		} else {
			p.b.WriteByte(',')
		}
		p.b.WriteString(labels[i])
		p.b.WriteString(`="`)
		p.b.WriteString(labelEscaper.Replace(labels[i+1]))
		p.b.WriteByte('"')
		if i+2 >= len(labels) {
			p.b.WriteByte('}')
		}
	}
	p.b.WriteByte(' ')
	p.b.Write(strconv.AppendFloat(p.b.AvailableBuffer(), v, 'f', -1, 64))
	p.b.WriteByte('\n')
}

// bucketLabels are the values of the label le of the histogram of run durations.
var bucketLabels = func() []string {
	out := make([]string, len(runs.DurationBuckets))
	for i, le := range runs.DurationBuckets {
		out[i] = formatFloat(le)
	}
	return out
}()

// labelEscaper escapes a label value: backslash, double quote and line feed.
var labelEscaper = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`)

func formatFloat(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

func boolValue(b bool) float64 {
	if b {
		return 1
	}
	return 0
}
