package cli

import (
	"strings"
	"testing"
)

// Durations of workflows (K2), by the rule of the number fields (R5b2): a fixed value
// that is not a duration is an error of validate with its position; a variable is
// checked when the run starts, with the same message and position.

const durationsWorkflow = `parameters:
  - { name: T, default: 50ms }
actions:
  - { id: start, type: core.start }
  - id: slow
    type: core.wait
    timeout: %s
    with: { duration: 1h }
links:
  - { from: start, to: slow }
`

func TestDurationVariables(t *testing.T) {
	file := writeWorkflow(t, strings.Replace(durationsWorkflow, "%s", "${T}", 1))
	if code, out, errOut := run(t, "validate", file); code != 0 || !strings.Contains(out, "0 errors, 0 warnings") {
		t.Errorf("validate with a variable: exit code %d\n%s%s", code, out, errOut)
	}
	// The timeout from the variable ends the wait of an hour.
	if code, out, errOut := run(t, "run", file); code != 1 || !strings.Contains(out, "timed out after 50ms") {
		t.Errorf("run: exit code %d\n%s%s", code, out, errOut)
	}
	// A value of the variable that is not a duration: the run does not start.
	want := `test.workflow.yaml:10:14: error: action "slow" timeout: invalid duration "soon" (examples: 30s, 5m, 2h, 1h30m)`
	if code, out, errOut := run(t, "run", "--param", "T=soon", file); code != 2 || !strings.Contains(errOut, want) {
		t.Errorf("run with T=soon: exit code %d, want 2 and %q\n%s%s", code, want, out, errOut)
	}
	file = writeWorkflow(t, strings.Replace(durationsWorkflow, "%s", "soon", 1))
	if code, out, _ := run(t, "validate", file); code != 1 || !strings.Contains(out, want) {
		t.Errorf("validate with a fixed value: exit code %d, want 1 and %q\n%s", code, want, out)
	}
	// A variable that is not defined: the run does not start.
	file = writeWorkflow(t, strings.Replace(durationsWorkflow, "%s", "${LIMIT}", 1))
	want = `test.workflow.yaml:10:14: error: action "slow" timeout: variable "LIMIT" is undefined`
	if code, out, errOut := run(t, "run", file); code != 2 || !strings.Contains(errOut, want) {
		t.Errorf("run with an undefined variable: exit code %d, want 2 and %q\n%s%s", code, want, out, errOut)
	}
}
