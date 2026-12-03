package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Values given at start are data (K22): {{ … }} and ${…} in them are not evaluated, in
// the fields of a workflow and in the fields of a pipeline that hold expressions.
func TestRunParamsAreData(t *testing.T) {
	t.Setenv("RUNNEL_K22", "leaked")
	wf := writeWorkflow(t, `
parameters:
  - { name: P }
  - { name: N, type: int, default: "1" }
  - { name: M, default: "1" }
actions:
  - { id: start, type: core.start }
  - id: show
    type: core.log
    with: { message: "text=${P} param={{ params.P }} sum={{ ${N} + ${M} }}" }
links:
  - { from: start, to: show }
`)
	dir := t.TempDir()
	pl := filepath.Join(dir, "test.pipeline.yaml")
	body := `kind: Pipeline
apiVersion: runnel/v1
name: test
parameters:
  - { name: P }
transforms:
  - id: gen
    type: core.generate-rows
    with: { count: 1 }
  - id: calc
    type: core.calculate
    with:
      fields:
        - { name: c, value: "${P}" }
  - id: show
    type: core.log
    with: { message: "text=${P} calc={{ record.c }}" }
links:
  - { from: gen, to: calc }
  - { from: calc, to: show }
`
	if err := os.WriteFile(pl, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"{{ env.RUNNEL_K22 }}", "${env:RUNNEL_K22}", "{ {{env.RUNNEL_K22}} }"} {
		for _, file := range []string{wf, pl} {
			code, out, errOut := run(t, "run", "--param", "P="+p, "--param", "N=41", file)
			if code != 0 || strings.Contains(out, "leaked") || !strings.Contains(out, "text="+p) {
				t.Errorf("%s with P=%s: exit code %d, stderr %q, output:\n%s", filepath.Base(file), p, code, errOut, out)
			}
		}
	}
	code, out, _ := run(t, "run", "--param", "P=x", "--param", "N=41", wf)
	if code != 0 || !strings.Contains(out, "param=x sum=42") {
		t.Errorf("exit code %d, output:\n%s", code, out)
	}
	// Inside {{ … }} a value given at start may only be a number or true/false.
	code, out, errOut := run(t, "run", "--param", "P=x", "--param", "M=env.RUNNEL_K22", wf)
	if code == 0 || strings.Contains(out+errOut, "leaked") || !strings.Contains(out+errOut, `use params.M or vars.M instead of ${M}`) {
		t.Errorf("exit code %d, stderr %q, output:\n%s", code, errOut, out)
	}
}
