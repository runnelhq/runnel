package model

import (
	"slices"
	"strings"
	"testing"
	"time"
)

const afterSource = `kind: Trigger
apiVersion: runnel/v1
type: after
workflow: report
with:
  workflow: import
  status: [succeeded, failed]
  overlap: allow
`

func TestParseAfterTrigger(t *testing.T) {
	tr, err := ParseTrigger("triggers/report-after-import.trigger.yaml", []byte(afterSource))
	if err != nil {
		t.Fatal(err)
	}
	if kind, name := tr.Source(); kind != KindWorkflow || name != "import" || tr.SourceField() != "$.with.workflow" {
		t.Errorf("source %s %s at %s", kind, name, tr.SourceField())
	}
	if got := tr.Describe(); got != "after workflow import (succeeded, failed)" {
		t.Errorf("describe %q", got)
	}
	if !tr.Next(time.Now()).IsZero() {
		t.Error("an after trigger has no next time")
	}
	if tr.OverlapMode() != OverlapAllow {
		t.Errorf("overlap %s", tr.OverlapMode())
	}
	// Without status: succeeded; a pipeline as the source.
	src := strings.Replace(strings.Replace(afterSource, "  status: [succeeded, failed]\n", "", 1), "  workflow: import", "  pipeline: count", 1)
	tr, err = ParseTrigger("a.trigger.yaml", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(tr.AfterStatuses(), []string{StatusSucceeded}) || tr.SourceText() != "after pipeline count" || tr.SourceField() != "$.with.pipeline" {
		t.Errorf("statuses %v, %s at %s", tr.AfterStatuses(), tr.SourceText(), tr.SourceField())
	}
}

func TestParseAfterTriggerErrors(t *testing.T) {
	for _, c := range []struct{ old, new, want string }{
		{"  workflow: import\n", "", "a.trigger.yaml:6:3: missing the run to wait for: give workflow: <name> or pipeline: <name> under with"},
		{"  workflow: import", "  workflow: import\n  pipeline: count", "a.trigger.yaml:7:13: an after trigger waits for either a workflow or a pipeline, not both"},
		{"  workflow: import", "  workflow: workflows/import.workflow.yaml", `a.trigger.yaml:6:13: workflow "workflows/import.workflow.yaml" is a path; use the name: import`},
		{"[succeeded, failed]", "[]", "a.trigger.yaml:7:11: status is empty; name the states that start the trigger (succeeded, failed, cancelled) or leave status out for succeeded"},
		{"[succeeded, failed]", "[succeeded, success]", `a.trigger.yaml:7:23: unknown status "success" (expected succeeded, failed, cancelled)`},
		{"[succeeded, failed]", "[failed, failed]", "a.trigger.yaml:7:20: status failed is given twice"},
		{"[succeeded, failed]", "any", "a.trigger.yaml:7:11:"},
		{"  overlap: allow", "  overlap: queue", "overlap: queue is not supported yet"},
		{"  overlap: allow", "  schedule: \"0 2 * * *\"", "schedule is not used by after triggers (fields: workflow, pipeline, status, overlap, history)"},
		// workflow and pipeline under with: belong to after triggers only.
		{"type: after", "type: interval", "workflow is not used by interval triggers"},
	} {
		src := strings.Replace(afterSource, c.old, c.new, 1)
		_, err := ParseTrigger("a.trigger.yaml", []byte(src))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q → %q: got %v, want %q", c.old, c.new, err, c.want)
		}
	}
}

func after(t *testing.T, name, source, target string, enabled bool) *Trigger {
	t.Helper()
	src := "kind: Trigger\napiVersion: runnel/v1\ntype: after\nworkflow: " + target + "\nwith:\n  workflow: " + source + "\n"
	if !enabled {
		src += "enabled: false\n"
	}
	tr, err := ParseTrigger(name+".trigger.yaml", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	return tr
}

func TestAfterCycle(t *testing.T) {
	ab := after(t, "ab", "a", "b", true)
	bc := after(t, "bc", "b", "c", true)
	ca := after(t, "ca", "c", "a", true)
	cron, err := ParseTrigger("nightly.trigger.yaml", []byte(triggerSource))
	if err != nil {
		t.Fatal(err)
	}
	all := []*Trigger{ab, bc, ca, cron}
	if got := strings.Join(AfterCycle(ab, all), " → "); got != "workflow a → workflow b → workflow c → workflow a" {
		t.Errorf("cycle of ab: %s", got)
	}
	if got := strings.Join(AfterCycle(ca, all), " → "); got != "workflow c → workflow a → workflow b → workflow c" {
		t.Errorf("cycle of ca: %s", got)
	}
	// A disabled trigger breaks the cycle; a disabled trigger itself is in none.
	off := after(t, "bc", "b", "c", false)
	if got := AfterCycle(ab, []*Trigger{ab, off, ca}); got != nil {
		t.Errorf("with a disabled trigger: %v", got)
	}
	if got := AfterCycle(off, all); got != nil {
		t.Errorf("disabled: %v", got)
	}
	// t replaces the trigger with its name: the edited file counts, not the saved one.
	edited := after(t, "ca", "c", "d", true)
	if got := AfterCycle(edited, all); got != nil {
		t.Errorf("edited: %v", got)
	}
	if got := AfterCycle(ab, []*Trigger{ab, bc, edited}); got != nil {
		t.Errorf("with the edited trigger: %v", got)
	}
	// A trigger on its own source; other triggers are no cycle.
	self := after(t, "self", "a", "a", true)
	if got := strings.Join(AfterCycle(self, nil), " → "); got != "workflow a → workflow a" {
		t.Errorf("self: %s", got)
	}
	if got := AfterCycle(cron, all); got != nil {
		t.Errorf("cron: %v", got)
	}
	// Pipelines and workflows of the same name are different.
	p := after(t, "p", "b", "b", true)
	p.Workflow, p.Pipeline = "", "b"
	if got := AfterCycle(p, nil); got != nil {
		t.Errorf("pipeline b after workflow b: %v", got)
	}
}

func TestAfterTriggerExpressionParams(t *testing.T) {
	src := afterSource + "params:\n  FROM: \"{{ trigger.run.name }}\"\n  FIXED: x\n"
	if _, err := ParseTrigger("a.trigger.yaml", []byte(src)); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ value, want string }{
		{`"{{ run.name }}"`, "parameter FROM:"},
		{`"{{ trigger.run.name +  }}"`, "parameter FROM:"},
	} {
		bad := afterSource + "params:\n  FROM: " + c.value + "\n"
		if _, err := ParseTrigger("a.trigger.yaml", []byte(bad)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want %q", c.value, err, c.want)
		}
	}
}
