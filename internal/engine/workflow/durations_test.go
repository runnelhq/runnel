package workflow

import (
	"strings"
	"testing"
	"time"

	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/vars"
)

const durationsWorkflow = `
parameters:
  - { name: T, default: 50ms }
settings:
  timeout: ${RUN}
actions:
  - { id: start, type: core.start }
  - { id: slow, type: core.wait, timeout: "${T}", retry: { attempts: 2, backoff: "${T}" }, with: { duration: 1h } }
  - { id: join, type: test.ok, joinTimeout: "${T}", with: { value: joined } }
links:
  - { from: start, to: slow }
  - { from: slow, to: join, when: always }
`

// Durations with ${…} are resolved when the run starts (K2), by the rule of the number
// fields (R5b2).
func TestDurationVariables(t *testing.T) {
	w := parse(t, durationsWorkflow)
	scope := model.Scope(w, nil, nil, map[string]string{"RUN": "10s"}, nil)
	begin := time.Now()
	res, trace := runWorkflow(t, w, scope)
	got := strings.Join(trace, "\n")
	if res.Status != Succeeded || time.Since(begin) > 5*time.Second {
		t.Fatalf("status %s (%v) after %v:\n%s", res.Status, res.Err, time.Since(begin), got)
	}
	for _, want := range []string{
		"attempt 1 of 2 failed: timed out after 50ms; retrying in 50ms",
		"finished slow: failed",
		"log join: joined",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	// The workflow is shared (cache of checked files): it keeps the text of the file.
	if a := w.Actions[1]; a.Timeout != "${T}" || a.Retry.Backoff != "${T}" || w.Settings.Timeout != "${RUN}" {
		t.Errorf("workflow changed: %+v %+v %+v", w.Settings, a, a.Retry)
	}

	// settings.timeout from a variable ends the run.
	res, _ = runWorkflow(t, w, model.Scope(w, nil, nil, map[string]string{"RUN": "20ms", "T": "1h"}, nil))
	if res.Status != Failed || res.Err == nil || !strings.Contains(res.Err.Error(), "timed out after 20ms") {
		t.Errorf("run timeout: %s %v", res.Status, res.Err)
	}
}

// Without values ("runnel validate") a duration with ${…} is not checked; with values,
// an invalid one fails the start at its field, with the message of a fixed value.
func TestPrepareDurationVariables(t *testing.T) {
	w := parse(t, durationsWorkflow)
	if diags := Check(w, Options{Registry: testRegistry(t)}); len(diags) != 0 {
		t.Errorf("check: %v", diags)
	}
	for _, tt := range []struct {
		params map[string]string
		want   []string
	}{
		{map[string]string{"RUN": "1m", "T": "soon"}, []string{
			`test.workflow.yaml:11:43: action "slow" timeout: invalid duration "soon" (examples: 30s, 5m, 2h, 1h30m)`,
			`test.workflow.yaml:11:82: action "slow" retry backoff: invalid duration "soon" (examples: 30s, 5m, 2h, 1h30m)`,
			`test.workflow.yaml:12:45: action "join" joinTimeout: invalid duration "soon" (examples: 30s, 5m, 2h, 1h30m)`,
		}},
		{map[string]string{"RUN": "-1m"}, []string{
			`test.workflow.yaml:8:12: settings.timeout: duration "-1m" must not be negative`,
		}},
		{map[string]string{}, []string{
			`test.workflow.yaml:8:12: settings.timeout: variable "RUN" is undefined`,
		}},
	} {
		_, err := Prepare(w, Options{Registry: testRegistry(t), Scope: model.Scope(w, nil, nil, tt.params, nil)})
		if err == nil {
			t.Errorf("%v: no error", tt.params)
			continue
		}
		if got := strings.Split(err.Error(), "\n"); strings.Join(got, "\n") != strings.Join(tt.want, "\n") {
			t.Errorf("%v:\n got %s\nwant %s", tt.params, err, strings.Join(tt.want, "\n"))
		}
	}
	// A secret is refused, also when the run starts (validate reports it, too).
	scope := vars.NewScope(vars.Layer{Name: "test", Values: map[string]string{"RUN": "${secret:X}"}})
	if _, err := Prepare(w, Options{Registry: testRegistry(t), Scope: scope}); err == nil || !strings.Contains(err.Error(), "secrets") {
		t.Errorf("secret: %v", err)
	}
}
