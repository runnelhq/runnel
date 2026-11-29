package stepdata

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/runnelhq/runnel/internal/engine/workflow"
	"github.com/runnelhq/runnel/internal/expr"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/vars"
)

// The values of the parts of a condition: types, masked, texts cut to 200 characters;
// when the run has kept MaxRunBytes, a link keeps its result only.
func TestLinkDataLimits(t *testing.T) {
	w, err := model.ParseWorkflow("l.workflow.yaml", []byte("kind: Workflow\napiVersion: runnel/v1\nname: l\nactions:\n  - { id: start, type: core.start }\n"+
		"  - { id: a, type: core.log }\nlinks:\n  - { from: start, to: a, when: \"{{ true }}\" }\n"))
	if err != nil {
		t.Fatal(err)
	}
	mask := &vars.Mask{}
	mask.Add("s3cret")
	r := New(w, nil, mask, nil, nil, nil)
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
	if l := r.Links()[0]; l.When != "{{ *** }}" || len(l.Parts) != 1 || l.Value == nil || !*l.Value || l.Evaluations != 1 {
		t.Errorf("link: %+v", l)
	}
	r.mu.Lock()
	r.used += MaxRunBytes // the steps took all
	r.mu.Unlock()
	r.Link(ev)
	if l := r.Links()[0]; !l.Dropped || l.When != "" || l.Parts != nil || l.Result != workflow.LinkFollowed || l.Evaluations != 2 {
		t.Errorf("dropped: %+v", l)
	}
}
