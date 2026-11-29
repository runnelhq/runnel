package workflow

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/runnelhq/runnel/internal/model"
)

// nopRecorder takes the data of a run and keeps nothing.
type nopRecorder struct{}

func (nopRecorder) Start(_, _, _ map[string]any)       {}
func (nopRecorder) Begin(*model.Action, int) StepTrace { return nil }
func (nopRecorder) Skipped(*model.Action, string)      {}
func (nopRecorder) Link(LinkEval)                      {}

// linkRecorder keeps the evaluations of the links and, per execution, the link that
// started it ("c<2": c was started by link 2).
type linkRecorder struct {
	nopRecorder
	mu     sync.Mutex
	starts []string
	evals  []LinkEval
}

func (r *linkRecorder) Begin(a *model.Action, by int) StepTrace {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.starts = append(r.starts, fmt.Sprintf("%s<%d", a.ID, by))
	return nil
}

func (r *linkRecorder) Link(ev LinkEval) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.evals = append(r.evals, ev)
}

// last returns the last evaluation of each link, by index.
func (r *linkRecorder) last() map[int]LinkEval {
	out := map[int]LinkEval{}
	for _, ev := range r.evals {
		out[ev.Link] = ev
	}
	return out
}

func runLinks(t *testing.T, yaml string) (Result, *linkRecorder) {
	t.Helper()
	rec := &linkRecorder{}
	w := parse(t, yaml)
	r, err := Prepare(w, Options{Registry: testRegistry(t), Steps: rec, Scope: model.Scope(w, nil, nil, nil, nil)})
	if err != nil {
		t.Fatal(err)
	}
	return r.Run(context.Background()), rec
}

// short describes an evaluation: "followed condition", "not evaluated source skipped".
func short(ev LinkEval) string {
	s := string(ev.Result) + " " + string(ev.Reason)
	if ev.IgnoredError {
		s += " (continueOnError)"
	}
	return s
}

// Each result and reason of a link, and the link that started each step.
func TestLinkResults(t *testing.T) {
	res, rec := runLinks(t, `
parameters:
  - { name: DRY_RUN, type: bool, default: "false" }
  - { name: LIMIT, type: int, default: "0" }
actions:
  - { id: start, type: core.start }
  - { id: a, type: test.out, with: { value: { count: 0 } } }
  - { id: b, type: test.ok }
  - { id: c, type: test.ok }
  - { id: d, type: test.ok }
  - { id: e, type: test.ok }
  - { id: f, type: test.fail, continueOnError: true }
  - { id: g, type: test.ok }
  - { id: h, type: test.ok }
links:
  - { from: start, to: a }
  - { from: a, to: b, when: "{{ result.output.count > ${LIMIT} && !params.DRY_RUN }}" }
  - { from: a, to: c, when: "{{ result.output.count == 0 || params.DRY_RUN }}" }
  - { from: a, to: d, when: failure }
  - { from: d, to: e }
  - { from: c, to: f, when: always }
  - { from: f, to: g }
  - { from: f, to: h, when: failure }
  - { from: b, to: h, disabled: true }
`)
	if res.Status != Succeeded {
		t.Fatalf("%s: %v", res.Status, res.Err)
	}
	want := map[int]string{
		0: "followed status",
		1: "not followed condition",
		2: "followed condition",
		3: "not followed status",
		4: "not evaluated source skipped",
		5: "followed status",
		6: "followed status (continueOnError)",
		7: "not followed status (continueOnError)",
	}
	last := rec.last()
	for i, w := range want {
		if got := short(last[i]); got != w {
			t.Errorf("link %d: %s, want %s", i, got, w)
		}
	}
	if _, ok := last[8]; ok || len(rec.evals) != len(want) {
		t.Errorf("%d evaluations (disabled link: %v)", len(rec.evals), ok)
	}
	if got := strings.Join(rec.starts, " "); got != "start<-1 a<0 c<2 f<5 g<6" {
		t.Errorf("started by: %s", got)
	}

	b := last[1]
	if b.When != "{{ result.output.count > 0 && !params.DRY_RUN }}" || b.Err != nil || b.Status != Succeeded {
		t.Errorf("when %q, err %v, status %s", b.When, b.Err, b.Status)
	}
	var parts []string
	for _, p := range b.Parts {
		parts = append(parts, fmt.Sprintf("%v %s=%v", p.Path, p.Code, p.Value))
	}
	if got := strings.Join(parts, "; "); got != "false result.output.count > 0=false; true result.output.count=0; false params.DRY_RUN=false" {
		t.Errorf("parts: %s", got)
	}
	if last[0].When != "" || last[0].Parts != nil || last[4].Status != Skipped {
		t.Errorf("link 0: %+v, link 4: %+v", last[0], last[4])
	}
}

// A condition that cannot be evaluated: the link is not followed with the error, the
// parts that can be evaluated have their value, and the run fails as before.
func TestLinkConditionError(t *testing.T) {
	res, rec := runLinks(t, `
actions:
  - { id: start, type: core.start }
  - { id: a, type: test.ok }
  - { id: b, type: test.ok }
links:
  - { from: start, to: a }
  - { from: a, to: b, when: "{{ result.success && result.output.count > 0 }}" }
`)
	if res.Status != Failed || !strings.Contains(res.Err.Error(), "link #2 (a → b)") {
		t.Fatalf("%s: %v", res.Status, res.Err)
	}
	ev := rec.last()[1]
	if short(ev) != "not followed error" || ev.Err == nil || ev.Err.Error() != res.Err.Error() {
		t.Errorf("%s: %v", short(ev), ev.Err)
	}
	if len(ev.Parts) != 3 || ev.Parts[0].Value != true || ev.Parts[1].Err == nil || ev.Parts[2].Code != "result.output.count" {
		t.Errorf("parts: %+v", ev.Parts)
	}
}

// Links whose source did not run or ended after the run had been decided are not
// evaluated; the links of a join that timed out neither, even if their source ends later.
func TestLinkNotEvaluated(t *testing.T) {
	res, rec := runLinks(t, `
actions:
  - { id: start, type: core.start }
  - { id: done, type: core.success }
  - { id: slow, type: core.wait, with: { duration: 1s } }
  - { id: x, type: test.ok }
  - { id: y, type: test.ok }
links:
  - { from: start, to: done }
  - { from: start, to: slow }
  - { from: done, to: x }
  - { from: slow, to: y }
`)
	if res.Status != Succeeded {
		t.Fatalf("%s: %v", res.Status, res.Err)
	}
	last := rec.last()
	for _, i := range []int{2, 3} {
		if got := short(last[i]); got != "not evaluated run ended" {
			t.Errorf("link %d: %s", i, got)
		}
	}

	res, rec = runLinks(t, `
actions:
  - { id: start, type: core.start }
  - { id: fast, type: test.ok }
  - { id: slow, type: core.wait, with: { duration: 100ms } }
  - { id: join, type: test.ok, join: all, joinTimeout: 20ms }
  - { id: late, type: test.ok }
links:
  - { from: start, to: fast }
  - { from: start, to: slow }
  - { from: fast, to: join }
  - { from: slow, to: join }
  - { from: join, to: late, when: failure }
`)
	if res.Status != Succeeded {
		t.Fatalf("%s: %v", res.Status, res.Err)
	}
	last = rec.last()
	if got := short(last[3]); got != "not evaluated join timed out" {
		t.Errorf("link slow → join: %s", got)
	}
	if got := short(last[4]); got != "followed status" || last[4].Status != Failed {
		t.Errorf("link join → late: %s %s", got, last[4].Status)
	}
	if got := strings.Join(rec.starts, " "); got != "start<-1 fast<0 slow<1 join<-1 late<4" {
		t.Errorf("started by: %s", got)
	}
}

// join each: each execution names its link; a link in a loop counts its evaluations
// and keeps the last one.
func TestLinkStartedByAndLoops(t *testing.T) {
	res, rec := runLinks(t, `
actions:
  - { id: start, type: core.start }
  - { id: a, type: test.ok }
  - { id: b, type: core.wait, with: { duration: 20ms } }
  - { id: c, type: test.ok, join: each }
links:
  - { from: start, to: a }
  - { from: start, to: b }
  - { from: a, to: c }
  - { from: b, to: c }
`)
	if res.Status != Succeeded {
		t.Fatalf("%s: %v", res.Status, res.Err)
	}
	if got := strings.Join(rec.starts, " "); got != "start<-1 a<0 b<1 c<2 c<3" {
		t.Errorf("started by: %s", got)
	}

	res, rec = runLinks(t, `
actions:
  - { id: start, type: core.start }
  - { id: try, type: test.flaky }
  - { id: pause, type: test.ok }
  - { id: done, type: test.ok }
links:
  - { from: start, to: try }
  - { from: try, to: done }
  - { from: try, to: pause, when: failure }
  - { from: pause, to: try, loop: true }
`)
	if res.Status != Succeeded {
		t.Fatalf("%s: %v", res.Status, res.Err)
	}
	var got []string
	for _, ev := range rec.evals {
		got = append(got, fmt.Sprintf("%d %s", ev.Link, ev.Result))
	}
	want := "0 followed,1 not followed,2 followed,3 followed,1 not followed,2 followed,3 followed,1 followed,2 not followed,3 not evaluated"
	if strings.Join(got, ",") != want {
		t.Errorf("evaluations:\n%s\nwant\n%s", strings.Join(got, ","), want)
	}
	if s := strings.Join(rec.starts, " "); s != "start<-1 try<0 pause<2 try<3 pause<2 try<3 done<1" {
		t.Errorf("started by: %s", s)
	}
}

// Without a recorder, no parts are evaluated (the engine collects nothing).
func TestLinksWithoutRecorder(t *testing.T) {
	r, err := Prepare(parse(t, benchLinks()), Options{Registry: testRegistry(t)})
	if err != nil {
		t.Fatal(err)
	}
	if res := r.Run(context.Background()); res.Status != Succeeded {
		t.Fatalf("%s: %v", res.Status, res.Err)
	}
}

// benchLinks is a chain of 20 steps; each step has a link with a condition to the next
// one and a link on failure to a handler (skipped); the handlers and the last step
// join at the end: 61 links, 42 actions.
func benchLinks() string {
	var b, links strings.Builder
	b.WriteString("parameters:\n  - { name: DRY_RUN, type: bool, default: \"false\" }\n")
	b.WriteString("actions:\n  - { id: start, type: core.start }\n  - { id: s0, type: test.out, with: { value: { count: 3 } } }\n")
	links.WriteString("links:\n  - { from: start, to: s0 }\n")
	for i := 1; i <= 20; i++ {
		fmt.Fprintf(&b, "  - { id: s%d, type: test.out, with: { value: { count: 3 } } }\n", i)
		fmt.Fprintf(&b, "  - { id: h%d, type: test.ok }\n", i)
		fmt.Fprintf(&links, "  - { from: s%d, to: s%d, when: \"{{ result.output.count > 0 && !params.DRY_RUN }}\" }\n", i-1, i)
		fmt.Fprintf(&links, "  - { from: s%d, to: h%d, when: failure }\n", i-1, i)
	}
	b.WriteString("  - { id: end, type: test.ok, join: first }\n")
	links.WriteString("  - { from: s20, to: end }\n")
	for i := 1; i <= 20; i++ {
		fmt.Fprintf(&links, "  - { from: h%d, to: end }\n", i)
	}
	return b.String() + links.String()
}

// A prepared run with many links, a third with a condition: without a recorder (runnel
// run, triggers, the service) and with one that keeps nothing (the cost in the engine).
func BenchmarkRunLinks(b *testing.B) {
	w := parse(&testing.T{}, benchLinks())
	for _, tc := range []struct {
		name string
		rec  StepRecorder
	}{{"recorder=none", nil}, {"recorder=nop", nopRecorder{}}} {
		b.Run(tc.name, func(b *testing.B) {
			r, err := Prepare(w, Options{Registry: testRegistry(&testing.T{}), Steps: tc.rec})
			if err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			for b.Loop() {
				if res := r.Run(context.Background()); res.Status != Succeeded {
					b.Fatal(res.Err)
				}
			}
		})
	}
}
