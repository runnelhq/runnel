package runs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/runnelhq/runnel/internal/engine/workflow"
	"github.com/runnelhq/runnel/internal/expr"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/vars"
)

const linksWorkflow = `kind: Workflow
apiVersion: runnel/v1
name: links
parameters:
  - { name: LONG, default: "%s" }
  - { name: DRY_RUN, type: bool, default: "false" }
actions:
  - { id: start, type: core.start }
  - id: fetch
    type: test.step
    with: { text: "${LONG}", password: "${secret:RUNNEL_TEST_PW}", size: 3 }
  - { id: save, type: test.step, with: { text: save, fail: "true" } }
  - { id: no-import, type: core.log, with: { message: none } }
  - { id: notify, type: core.log, with: { message: saved } }
  - { id: alert, type: core.log, with: { message: failed } }
  - { id: report, type: core.log, with: { message: report } }
  - { id: never, type: core.log, with: { message: never } }
links:
  - { from: start, to: fetch }
  - { from: fetch, to: save, when: "{{ len(result.output.items) > 0 && !params.DRY_RUN }}" }
  - { from: fetch, to: no-import, when: "{{ result.output.echo == '' || result.output.text == 'x' || params.DRY_RUN }}" }
  - { from: save, to: notify }
  - { from: save, to: alert, when: failure }
  - { from: notify, to: report }
  - { from: alert, to: report, when: always }
  - { from: no-import, to: never }
  - { from: fetch, to: never, disabled: true }
`

// The result of each link of a run of the editor (E23d1): followed or not and why, the
// values of the parts of a condition masked and cut, the source, the link that started
// a step; disabled links without a result.
func TestLinkData(t *testing.T) {
	dir := stepsProject(t)
	m := NewManager()
	defer func() { _ = m.Shutdown(context.Background()) }()
	id := runSteps(t, m, dir, fmt.Sprintf(linksWorkflow, strings.Repeat("ä", 250)), true)

	links, err := m.Links(id)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(links)
	if strings.Contains(string(data), "Pa55word!") {
		t.Errorf("secret value in the links: %s", data)
	}
	if len(links) != 9 {
		t.Fatalf("%d links", len(links))
	}
	want := []string{
		"start→fetch success followed status",
		"fetch→save expression followed condition",
		"fetch→no-import expression not followed condition",
		"save→notify success not followed status",
		"save→alert failure followed status",
		"notify→report success not evaluated source skipped",
		"alert→report always followed status",
		"no-import→never success not evaluated source skipped",
		"fetch→never success  ",
	}
	for i, l := range links {
		got := fmt.Sprintf("%s→%s %s %s %s", l.From, l.To, l.Kind, l.Result, l.Reason)
		if l.Index != i || got != want[i] {
			t.Errorf("link %d: %s, want %s", l.Index, got, want[i])
		}
	}
	if !links[8].Disabled || links[8].Evaluations != 0 || links[8].Source != nil {
		t.Errorf("disabled link: %+v", links[8])
	}
	if s := links[3].Source; s == nil || s.Status != workflow.Failed || s.Run != 1 || links[3].Evaluations != 1 || links[3].Value != nil {
		t.Errorf("save → notify: %+v %+v", links[3], s)
	}
	if s := links[5].Source; s == nil || s.Status != workflow.Skipped || links[5].Evaluations != 0 {
		t.Errorf("notify → report: %+v %+v", links[5], s)
	}

	l := links[2]
	if l.Value == nil || *l.Value || l.When != "{{ result.output.echo == '' || result.output.text == 'x' || params.DRY_RUN }}" || l.Error != "" {
		t.Errorf("fetch → no-import: %+v", l)
	}
	var parts []string
	for _, p := range l.Parts {
		parts = append(parts, fmt.Sprintf("%v %s %s %v", p.Path, p.Code, p.Type, p.Truncated))
	}
	if got := strings.Join(parts, "; "); got != `false result.output.echo == "" boolean false; true result.output.echo text false; `+
		`false result.output.text == "x" boolean false; true result.output.text text true; false params.DRY_RUN boolean false` {
		t.Errorf("parts: %s", got)
	}
	if l.Parts[1].Value != "token ***" || l.Parts[3].Value != strings.Repeat("ä", 200) {
		t.Errorf("values: %v, %v", l.Parts[1].Value, l.Parts[3].Value)
	}
	if p := links[1].Parts[1]; p.Code != "result.output.items" || p.Type != "list" || p.Size != 3 || p.Value != nil {
		t.Errorf("list: %+v", p)
	}

	// The link that started each step: with join all the one that fired last.
	for action, want := range map[string]int{"fetch": 0, "save": 1, "alert": 4, "report": 6} {
		if d := stepData(t, m, id, action, 0, 0); d.StartedBy == nil || *d.StartedBy != want {
			t.Errorf("%s started by %v, want %d", action, d.StartedBy, want)
		}
	}
	for _, action := range []string{"start", "notify"} {
		if d := stepData(t, m, id, action, 0, 0); d.StartedBy != nil {
			t.Errorf("%s started by %d", action, *d.StartedBy)
		}
	}

	// Only for the last run of the editor.
	other := runSteps(t, m, dir, fmt.Sprintf(linksWorkflow, "x"), false)
	if _, err := m.Links(other); !errors.Is(err, ErrNoStepData) {
		t.Errorf("run without step data: %v", err)
	}
}

// A link in a loop counts its evaluations and shows the last one; an error in a
// condition is kept with its text.
func TestLinkDataLoopsAndErrors(t *testing.T) {
	dir := stepsProject(t)
	m := NewManager()
	defer func() { _ = m.Shutdown(context.Background()) }()
	id := runSteps(t, m, dir, `kind: Workflow
apiVersion: runnel/v1
name: loop
actions:
  - { id: start, type: core.start }
  - { id: try, type: test.step, with: { text: try, flaky: 2 } }
  - { id: pause, type: core.log, with: { message: again } }
  - { id: done, type: core.log, with: { message: done } }
  - { id: check, type: core.log, with: { message: check } }
links:
  - { from: start, to: try }
  - { from: try, to: done }
  - { from: try, to: pause, when: failure }
  - { from: pause, to: try, loop: true }
  - { from: done, to: check, when: "{{ result.output.missing.x }}" }
`, true)
	links, err := m.Links(id)
	if err != nil {
		t.Fatal(err)
	}
	if l := links[1]; l.Evaluations != 3 || l.Result != workflow.LinkFollowed || l.Source == nil || l.Source.Run != 3 {
		t.Errorf("try → done: %+v %+v", l, l.Source)
	}
	if l := links[3]; l.Evaluations != 2 || l.Result != workflow.LinkNotEvaluated || l.Reason != workflow.ReasonSourceSkipped || !l.Loop {
		t.Errorf("pause → try: %+v", l)
	}
	if l := links[4]; l.Reason != workflow.ReasonError || !strings.HasPrefix(l.Error, "link #5 (done → check): ") || l.Value != nil ||
		len(l.Parts) != 1 || l.Parts[0].Error == "" {
		t.Errorf("done → check: %+v", l)
	}
}

// The values of the parts of a condition: types, masked, texts cut to 200 characters;
// when the run has kept MaxStepDataBytes, a link keeps its result only.
func TestLinkDataLimits(t *testing.T) {
	w, err := model.ParseWorkflow("l.workflow.yaml", []byte("kind: Workflow\napiVersion: runnel/v1\nname: l\nactions:\n  - { id: start, type: core.start }\n"+
		"  - { id: a, type: core.log }\nlinks:\n  - { from: start, to: a, when: \"{{ true }}\" }\n"))
	if err != nil {
		t.Fatal(err)
	}
	mask := &vars.Mask{}
	mask.Add("s3cret")
	r := newStepRecorder(w, stepRegistry(), mask, nil, nil)
	for _, tc := range []struct {
		value any
		want  string
	}{
		{nil, "null <nil> 0 false"},
		{int64(3), "integer 3 0 false"},
		{2.5, "number 2.5 0 false"},
		{"the s3cret", "text the *** 0 false"},
		{strings.Repeat("ab", 150), "text " + strings.Repeat("ab", 100) + " 0 true"},
		{map[string]any{"a": 1, "b": 2}, "object <nil> 2 false"},
		{[]string{"x"}, "list <nil> 1 false"},
	} {
		p := r.part(expr.Part{Code: "result.output", Value: tc.value})
		if got := fmt.Sprintf("%s %v %d %v", p.Type, p.Value, p.Size, p.Truncated); got != tc.want {
			t.Errorf("%v: %s, want %s", tc.value, got, tc.want)
		}
	}
	if p := r.part(expr.Part{Code: "params.s3cret", Err: errors.New("failed with s3cret")}); p.Code != "params.***" || p.Error != "failed with ***" {
		t.Errorf("error: %+v", p)
	}

	ev := workflow.LinkEval{Link: 0, Result: workflow.LinkFollowed, Reason: workflow.ReasonCondition, When: "{{ s3cret }}",
		Parts: []expr.Part{{Code: "x", Value: "y"}}}
	r.Link(ev)
	if l := r.linkList()[0]; l.When != "{{ *** }}" || len(l.Parts) != 1 || l.Value == nil || !*l.Value || l.Evaluations != 1 {
		t.Errorf("link: %+v", l)
	}
	r.mu.Lock()
	r.used += MaxStepDataBytes // the steps took all
	r.mu.Unlock()
	r.Link(ev)
	if l := r.linkList()[0]; !l.Dropped || l.When != "" || l.Parts != nil || l.Result != workflow.LinkFollowed || l.Evaluations != 2 {
		t.Errorf("dropped: %+v", l)
	}
}

// benchLinksWorkflow is a chain of 20 steps; each step has a link with a condition
// to the next one and a link on failure to a handler (skipped); the handlers and the
// last step join at the end: 61 links, 42 actions.
func benchLinksWorkflow() string {
	var b, links strings.Builder
	b.WriteString("kind: Workflow\napiVersion: runnel/v1\nname: links\nparameters:\n  - { name: DRY_RUN, type: bool, default: \"false\" }\n")
	b.WriteString("actions:\n  - { id: start, type: core.start }\n  - { id: s0, type: test.step, with: { text: s0, size: 3 } }\n")
	links.WriteString("links:\n  - { from: start, to: s0 }\n")
	for i := 1; i <= 20; i++ {
		fmt.Fprintf(&b, "  - { id: s%d, type: test.step, with: { text: s%d, size: 3 } }\n", i, i)
		fmt.Fprintf(&b, "  - { id: h%d, type: core.log, with: { message: failed } }\n", i)
		fmt.Fprintf(&links, "  - { from: s%d, to: s%d, when: \"{{ len(result.output.items) > 0 && !params.DRY_RUN }}\" }\n", i-1, i)
		fmt.Fprintf(&links, "  - { from: s%d, to: h%d, when: failure }\n", i-1, i)
	}
	b.WriteString("  - { id: end, type: core.log, join: first, with: { message: done } }\n")
	links.WriteString("  - { from: s20, to: end }\n")
	for i := 1; i <= 20; i++ {
		fmt.Fprintf(&links, "  - { from: h%d, to: end }\n", i)
	}
	return b.String() + links.String()
}

// A run with many links (a third with a condition), without (as for runnel run,
// triggers and the service) and with the data of the steps and links (editor).
func BenchmarkLinksStepData(b *testing.B) {
	wf := benchLinksWorkflow()
	reg := stepRegistry()
	for _, keep := range []bool{false, true} {
		b.Run(fmt.Sprintf("stepData=%v", keep), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				p, err := Prepare(Spec{Name: "links.workflow.yaml", Data: []byte(wf), Registry: reg, StepData: keep})
				if err != nil {
					b.Fatal(err)
				}
				if res := p.Runner.Run(context.Background()); res.Status != workflow.Succeeded {
					b.Fatal(res.Err)
				}
			}
		})
	}
}
