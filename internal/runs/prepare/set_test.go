package prepare

import (
	"context"
	"strings"
	"testing"

	"github.com/runnelhq/runnel/internal/engine/workflow"
)

// A value of core.set that cannot be converted names the value; a secret in it shows
// only as *** (S133a).
func TestSetValueMasksSecrets(t *testing.T) {
	t.Setenv("RUNNEL_TEST_PW", "Pa55word!")
	wf := strings.Replace(loginWorkflow, "outputs:\n", `  - id: values
    type: core.set
    with:
      values:
        - { name: session, type: int, value: "{{ results.login.output.session }}" }
outputs:
`, 1)
	wf = strings.Replace(wf, "links:\n", "links:\n  - { from: login, to: values }\n", 1)
	p, rec, err := prepareLogin(t, "kind: Project\napiVersion: runnel/v1\nname: t\nsecretStore: env\n", wf)
	if err != nil {
		t.Fatal(err)
	}
	res := p.Runner.Run(context.Background())
	want := `action "values" failed: value "session": "s-***" is not a whole number (expected e.g. 1234)`
	if res.Status != workflow.Failed || res.Err == nil || res.Err.Error() != want {
		t.Errorf("%s: %v, want %q", res.Status, res.Err, want)
	}
	if logs := rec.logs(); strings.Contains(logs, "Pa55word!") {
		t.Errorf("log:\n%s", logs)
	}
}
