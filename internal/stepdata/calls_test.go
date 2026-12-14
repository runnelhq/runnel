package stepdata

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/engine/workflow"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/vars"
)

// The steps inside a composite action are kept per call (E44b4a): per execution and per
// entry of forEach, the last attempt, with the mask and the budget of the run.
func TestCalls(t *testing.T) {
	outer := &model.Workflow{Actions: []model.Action{{ID: "one", Type: "project.greet"}, {ID: "each", Type: "project.greet"}}}
	content := &model.Workflow{Actions: []model.Action{{ID: "say", Type: "core.log"}}}
	mask := &vars.Mask{}
	mask.Add("Pa55word!")
	reg := action.NewRegistry()
	r := New(outer, reg, mask, nil, nil, nil)

	say := &content.Actions[0]
	record := func(rec workflow.StepRecorder, out any) {
		tr := rec.Begin(say, -1)
		tr.Attempt(0, nil, 1, map[string]any{"message": "x"}, action.Result{Output: out}, nil)
		tr.End(workflow.Succeeded, time.Millisecond, action.Result{Output: out}, nil)
	}
	one := r.Begin(&outer.Actions[0], -1).(*stepExec)
	record(one.Call(0, content, reg), "first attempt")
	record(one.Call(0, content, reg), "second attempt Pa55word!") // retry: replaces the first
	one.End(workflow.Succeeded, time.Millisecond, action.Result{}, nil)
	each := r.Begin(&outer.Actions[1], -1).(*stepExec)
	each.Entries(2)
	record(each.Call(2, content, reg), "entry 2")
	each.End(workflow.Succeeded, time.Millisecond, action.Result{}, nil)

	if s := r.Steps(); !s[0].Calls || !s[1].Calls {
		t.Errorf("summaries %+v", s)
	}
	output := func(call string) any {
		t.Helper()
		path, err := ParseCall(call)
		if err != nil {
			t.Fatal(err)
		}
		in, err := r.In(path)
		if err != nil {
			t.Fatalf("%s: %v", call, err)
		}
		d, err := in.Step("say", 0, 0)
		if err != nil {
			t.Fatalf("%s: %v", call, err)
		}
		return d.Output
	}
	if got := output("one"); got != "second attempt ***" {
		t.Errorf("one: %v", got)
	}
	if got := output("each:1:2"); got != "entry 2" {
		t.Errorf("each: %v", got)
	}
	for _, call := range []string{"each", "each:1:1", "each:1:3", "one:2", "nope", "one/say"} {
		path, _ := ParseCall(call)
		if _, err := r.In(path); !errors.Is(err, ErrNoStep) {
			t.Errorf("%s: %v", call, err)
		}
	}

	// The calls share the budget of the run.
	before := r.used
	record(one.Call(0, content, reg), strings.Repeat("x", 1000))
	if r.used < before+1000 {
		t.Errorf("budget %d → %d", before, r.used)
	}
}

func TestParseCall(t *testing.T) {
	got, err := ParseCall("orders:2:3/folder")
	if want := []CallRef{{Action: "orders", Run: 2, Entry: 3}, {Action: "folder"}}; err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("%+v, %v", got, err)
	}
	if got, err := ParseCall(""); err != nil || got != nil {
		t.Errorf("empty: %+v, %v", got, err)
	}
	for _, s := range []string{"/a", "a/", "a:0", "a:-1", "a:x", "a:1:2:3", "a::1", strings.Repeat("a/", 10) + "a"} {
		if _, err := ParseCall(s); err == nil {
			t.Errorf("%q: no error", s)
		}
	}
}
