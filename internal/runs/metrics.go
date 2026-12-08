package runs

import (
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/runnelhq/runnel/internal/engine/workflow"
	"github.com/runnelhq/runnel/internal/model"
)

// Labels of the metrics of ended runs (S43b): the final status and what started the
// run. A trigger counts by its type, never by its name, so that the number of series
// stays small. Runs of "runnel run" (trigger cli) are not seen by a server and count as
// other in a manager of the CLI.
var (
	MetricStatuses = []workflow.Status{workflow.Succeeded, workflow.Failed, workflow.Cancelled}
	MetricTriggers = slices.Concat([]string{"editor"}, model.TriggerTypes(), []string{TriggerError, "other"})
)

// DurationBuckets are the upper bounds in seconds of the histogram of run durations:
// from short runs started in the editor to imports of an hour and more.
var DurationBuckets = []float64{0.1, 0.5, 1, 5, 10, 30, 60, 300, 900, 1800, 3600, 7200}

// Metrics counts the ended runs since the start of the process; safe for concurrent use.
type Metrics struct {
	runs [3][7]atomic.Uint64
	// buckets counts per status the runs up to each bound (not cumulative); the last
	// one those above all bounds.
	buckets [3][13]atomic.Uint64
	// sum is the duration of all runs per status in microseconds.
	sum [3]atomic.Uint64
}

// MetricsSnapshot is the state of Metrics at one time, indexed like MetricStatuses,
// MetricTriggers and DurationBuckets; Buckets are cumulative as in Prometheus.
type MetricsSnapshot struct {
	Runs    [3][7]uint64
	Buckets [3][12]uint64
	Count   [3]uint64
	Sum     [3]float64
}

// Add counts a run that has ended with its status, trigger and duration.
func (m *Metrics) Add(status workflow.Status, trigger string, d time.Duration) {
	s := statusIndex(status)
	m.runs[s][triggerIndex(trigger)].Add(1)
	b := len(DurationBuckets)
	for i, le := range DurationBuckets {
		if d.Seconds() <= le {
			b = i
			break
		}
	}
	m.buckets[s][b].Add(1)
	m.sum[s].Add(uint64(max(d, 0) / time.Microsecond))
}

// Snapshot returns the current counts.
func (m *Metrics) Snapshot() MetricsSnapshot {
	var out MetricsSnapshot
	for s := range out.Runs {
		for t := range out.Runs[s] {
			out.Runs[s][t] = m.runs[s][t].Load()
		}
		var n uint64
		for b := range m.buckets[s] {
			n += m.buckets[s][b].Load()
			if b < len(out.Buckets[s]) {
				out.Buckets[s][b] = n
			}
		}
		out.Count[s] = n
		out.Sum[s] = float64(m.sum[s].Load()) / 1e6
	}
	return out
}

// statusIndex maps a final status to MetricStatuses; any other ends as failed.
func statusIndex(s workflow.Status) int {
	switch s {
	case workflow.Succeeded:
		return 0
	case workflow.Cancelled:
		return 2
	}
	return 1
}

// triggerIndex maps Run.Trigger ("" by hand, "cron:nightly", "error") to MetricTriggers.
func triggerIndex(trigger string) int {
	kind, _, _ := strings.Cut(trigger, ":")
	switch kind {
	case "":
		return 0
	case "editor", "other":
		return len(MetricTriggers) - 1
	}
	if i := slices.Index(MetricTriggers, kind); i >= 0 {
		return i
	}
	return len(MetricTriggers) - 1
}

// Metrics returns the counts of the runs that ended since the manager was created.
func (m *Manager) Metrics() MetricsSnapshot { return m.metrics.Snapshot() }
