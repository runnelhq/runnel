package health

import (
	"strings"
	"testing"

	"github.com/runnelhq/runnel/internal/server/project"
)

func TestWorse(t *testing.T) {
	build := func(history string, files ...string) Report {
		h := Report{Checks: []Check{{"scheduler", OK, "running"}, {"history", history, "the history"}, {"runs", OK, ""}}}
		for _, f := range files {
			h.Scheduler.Problems = append(h.Scheduler.Problems, project.Problem{File: f})
		}
		return h
	}
	failedRuns := build(OK)
	failedRuns.Checks[2].Status = Degraded
	stopped := build(OK)
	stopped.Checks[0] = Check{"scheduler", Fail, "not running"}
	for _, tc := range []struct {
		name          string
		before, after Report
		want          string
	}{
		{"same", build(OK), build(OK), ""},
		{"history", build(OK), build(Fail), "the history"},
		{"history as before", build(Fail), build(Fail), ""},
		{"scheduler", build(OK), stopped, "not running"},
		{"another trigger", build(OK, "a"), build(OK, "a", "b"), "trigger files with new errors, not loaded: b"},
		{"fewer triggers", build(OK, "a", "b"), build(OK, "a"), ""},
		{"failed runs", build(OK), failedRuns, ""},
	} {
		if got := strings.Join(Worse(tc.before, tc.after), ", "); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}
