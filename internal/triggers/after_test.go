package triggers

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/runnelhq/runnel/internal/model"
)

// afterTrigger is the text of an after trigger that starts target after source.
func afterTrigger(source, target, extra string) string {
	return "kind: Trigger\napiVersion: runnel/v1\ntype: after\nworkflow: " + target + "\n" + extra + "with:\n  workflow: " + source + "\n"
}

const simpleWorkflow = "kind: Workflow\napiVersion: runnel/v1\nactions:\n  - { id: start, type: core.start }\n"

// An after trigger names a workflow or pipeline of the project; after triggers must not
// start each other without end (ADR 0035).
func TestCheckAfterTrigger(t *testing.T) {
	dir := project(t, map[string]string{
		"workflows/a.workflow.yaml":         simpleWorkflow,
		"workflows/b.workflow.yaml":         simpleWorkflow,
		"workflows/c.workflow.yaml":         simpleWorkflow,
		"triggers/ab.trigger.yaml":          afterTrigger("a", "b", ""),
		"triggers/bc.trigger.yaml":          afterTrigger("b", "c", ""),
		"environments/dev.environment.yaml": "kind: Environment\napiVersion: runnel/v1\n",
	})
	p, err := model.LoadProject(dir)
	if err != nil {
		t.Fatal(err)
	}
	parse := func(name, src string) *model.Trigger {
		t.Helper()
		tr, err := model.ParseTrigger("triggers/"+name+".trigger.yaml", []byte(src))
		if err != nil {
			t.Fatal(err)
		}
		return tr
	}
	check := func(tr *model.Trigger, env string) model.Errors {
		t.Helper()
		return CheckTrigger(tr, p, blocksOf(t, dir), nil, env)
	}
	if errs := check(parse("ab", afterTrigger("a", "b", "")), ""); len(errs) != 0 {
		t.Errorf("valid: %v", errs)
	}
	for _, c := range []struct{ name, src, env, want string }{
		{"ab", afterTrigger("missing", "b", ""), "", `triggers/ab.trigger.yaml:6:13: unknown workflow "missing"`},
		{"ab", strings.Replace(afterTrigger("a", "b", ""), "  workflow: a", "  pipeline: a", 1), "", `unknown pipeline "a" (a is a workflow)`},
		// c → a closes the cycle a → b → c → a.
		{"ca", afterTrigger("c", "a", ""), "", "triggers/ca.trigger.yaml:6:13: runs would start each other without end: workflow c → workflow a → workflow b → workflow c; remove one of the after triggers of this cycle: ca, ab or bc"},
		{"self", afterTrigger("a", "a", ""), "", "runs would start each other without end: workflow a → workflow a; remove one of the after triggers of this cycle: self"},
		// The edited content counts, not the file: bc now starts a.
		{"bc", afterTrigger("b", "a", ""), "", "workflow b → workflow a → workflow b"},
		// On a server with environment dev a trigger for prod starts nothing, so only
		// those for dev or without one count.
		{"ca", afterTrigger("c", "a", "environment: dev\n"), "dev", "workflow c → workflow a → workflow b → workflow c"},
	} {
		errs := check(parse(c.name, c.src), c.env)
		if !errs.HasErrors() || !strings.Contains(errs.Error(), c.want) {
			t.Errorf("%s %q: got %v, want %q", c.name, c.src, errs, c.want)
		}
	}
	for _, c := range []struct{ name, src, env string }{
		{"ca", afterTrigger("c", "a", "enabled: false\n"), ""},
		// bc for environment dev on a server with environment prod: no cycle there.
		{"ca", afterTrigger("c", "a", "environment: dev\n"), "prod"},
	} {
		if errs := check(parse(c.name, c.src), c.env); errs.HasErrors() {
			t.Errorf("%s %q on %q: %v", c.name, c.src, c.env, errs)
		}
	}
	// Another trigger for dev on a server with prod breaks the cycle.
	write(t, dir, "triggers/bc.trigger.yaml", afterTrigger("b", "c", "environment: dev\n"))
	if errs := check(parse("ca", afterTrigger("c", "a", "")), "prod"); errs.HasErrors() {
		t.Errorf("bc for dev on prod: %v", errs)
	}
}

// jobFile is the file of the workflow job of setup.
const jobFile = "workflows/job.workflow.yaml"

// ended is a run of job that ended with status.
func ended(id, status string, chain ...string) Ended {
	return Ended{ID: id, Path: jobFile, Kind: "workflow", Name: "job", Status: status, Chain: chain}
}

// An ended run starts the after triggers that wait for its workflow and status, each
// with the run as parent and the chain; triggers in a cycle, disabled ones and those of
// another environment start nothing.
func TestSchedulerAfter(t *testing.T) {
	dir, f, s, now := setup(t, map[string]string{
		"done.trigger.yaml":   afterTrigger("job", "two", ""),
		"failed.trigger.yaml": strings.Replace(afterTrigger("job", "three", ""), "  workflow: job\n", "  workflow: job\n  status: [failed, cancelled]\n", 1),
		"off.trigger.yaml":    afterTrigger("job", "two", "enabled: false\n"),
		"loop.trigger.yaml":   afterTrigger("job", "job", ""),
	})
	write(t, dir, "workflows/two.workflow.yaml", simpleWorkflow)
	write(t, dir, "workflows/three.workflow.yaml", simpleWorkflow)
	s.Reload()
	if probs := s.Problems(); len(probs) != 1 || !strings.Contains(probs.Error(), "loop.trigger.yaml:6:13: runs would start each other without end: workflow job → workflow job") {
		t.Errorf("problems %v", probs)
	}
	for _, info := range s.List() {
		if info.Inactive != "" || !info.Next.IsZero() {
			t.Errorf("trigger %+v", info)
		}
	}
	// No time: Tick starts nothing.
	if !s.Tick(*now).IsZero() || f.count() != 0 {
		t.Fatalf("runs %d", f.count())
	}

	s.RunEnded(ended("r1", "succeeded"))
	if f.count() != 1 || f.started[0] != "done" {
		t.Fatalf("started %v", f.started)
	}
	if r := f.requests[0]; r.Parent != "r1" || !slices.Equal(r.Chain, []string{"workflow job"}) || r.History != model.HistoryAll {
		t.Errorf("request %+v", r)
	}
	if !slices.Contains(f.logs, `trigger "done": started workflow two after run r1, run run-1`) {
		t.Errorf("logs %q", f.logs)
	}
	// GET /triggers: the run waited for and the parent of the last start (S74d).
	for _, info := range s.List() {
		switch info.Name {
		case "done":
			if info.After == nil || info.After.Workflow != "job" || !slices.Equal(info.After.Status, []string{"succeeded"}) || info.Last == nil || info.Last.Parent != "r1" || info.Last.RunID != "run-1" {
				t.Errorf("done: %+v, after %+v, last %+v", info, info.After, info.Last)
			}
		case "failed":
			if info.After == nil || !slices.Equal(info.After.Status, []string{"failed", "cancelled"}) {
				t.Errorf("failed: after %+v", info.After)
			}
		}
	}
	// Another file, or a status the triggers do not wait for: nothing.
	s.RunEnded(Ended{ID: "r2", Path: "workflows/two.workflow.yaml", Kind: "workflow", Name: "two", Status: "succeeded"})
	if f.count() != 1 {
		t.Fatalf("started %v", f.started)
	}
	// overlap: skip, the run of done is still running.
	s.RunEnded(ended("r3", "succeeded"))
	if f.count() != 1 || !slices.Contains(f.logs, `trigger "done": skipped, the previous run run-1 is still running (overlap: skip)`) {
		t.Fatalf("started %v, logs %q", f.started, f.logs)
	}
	// failed and cancelled start "failed"; a run that did not start has no id.
	s.RunEnded(ended("", "failed"))
	s.RunEnded(ended("r5", "cancelled"))
	if f.count() != 2 || f.started[1] != "failed" || f.requests[1].Parent != "" {
		t.Fatalf("started %v, requests %+v", f.started, f.requests)
	}
	if !slices.Contains(f.logs, `trigger "failed": skipped, the previous run run-2 is still running (overlap: skip)`) {
		t.Errorf("logs %q", f.logs)
	}
	// Off: nothing starts.
	s.opts.Off = true
	f.running = map[string]bool{}
	s.RunEnded(ended("r6", "succeeded"))
	if f.count() != 2 {
		t.Errorf("started %v", f.started)
	}
}

// Several triggers on the same run each start their target (ADR 0035), each after its
// own overlap; runs of the same workflow that end at the same time start one run of a
// trigger with overlap: skip.
func TestSchedulerAfterSeveral(t *testing.T) {
	dir, f, s, _ := setup(t, map[string]string{
		"a.trigger.yaml": afterTrigger("job", "two", ""),
		"b.trigger.yaml": afterTrigger("job", "two", "") + "  overlap: allow\n",
	})
	write(t, dir, "workflows/two.workflow.yaml", simpleWorkflow)
	s.Reload()
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() { s.RunEnded(ended(fmt.Sprintf("r%d", i), "succeeded")) })
	}
	wg.Wait()
	counts := map[string]int{}
	for _, name := range f.started {
		counts[name]++
	}
	if counts["a"] != 1 || counts["b"] != 8 {
		t.Errorf("started %v", counts)
	}
}

// A chain of after triggers has at most MaxChain runs: the run that would be the
// eleventh does not start, and the log names the chain.
func TestSchedulerAfterChain(t *testing.T) {
	dir, f, s, _ := setup(t, map[string]string{"next.trigger.yaml": afterTrigger("job", "two", "")})
	write(t, dir, "workflows/two.workflow.yaml", simpleWorkflow)
	s.Reload()
	chain := func(n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = fmt.Sprintf("workflow w%d", i+1)
		}
		return out
	}
	// The run of job is the ninth; two is the tenth.
	s.RunEnded(ended("r9", "succeeded", chain(8)...))
	if f.count() != 1 || len(f.requests[0].Chain) != 9 || f.requests[0].Chain[8] != "workflow job" {
		t.Fatalf("started %v, requests %+v", f.started, f.requests)
	}
	f.running = map[string]bool{}
	s.RunEnded(ended("r10", "succeeded", chain(9)...))
	if f.count() != 1 {
		t.Fatalf("started %v", f.started)
	}
	want := `trigger "next": workflow two was not started: a chain of after triggers has at most 10 runs: workflow w1 → workflow w2 → workflow w3 → workflow w4 → workflow w5 → workflow w6 → workflow w7 → workflow w8 → workflow w9 → workflow job → workflow two`
	if !slices.Contains(f.logs, want) {
		t.Errorf("logs %q", f.logs)
	}
	if last := s.List()[0].Last; last == nil || !strings.HasPrefix(last.Error, "a chain of after triggers has at most 10 runs") {
		t.Errorf("last %+v", last)
	}
}

// BenchmarkRunEnded measures the path of each ended run of the server (ADR 0035): the
// search for after triggers that wait for it, among 50 triggers that do not.
func BenchmarkRunEnded(b *testing.B) {
	triggers := map[string]string{}
	for i := range 50 {
		triggers[fmt.Sprintf("t%d.trigger.yaml", i)] = afterTrigger("other", "job", "")
	}
	dir, f, s, _ := setup(b, triggers)
	write(b, dir, "workflows/other.workflow.yaml", simpleWorkflow)
	s.Reload()
	if len(s.List()) != 50 || len(s.Problems()) != 0 {
		b.Fatalf("triggers %d, problems %v", len(s.List()), s.Problems())
	}
	r := ended("r1", "succeeded")
	b.ReportAllocs()
	for b.Loop() {
		s.RunEnded(r)
	}
	if f.count() != 0 {
		b.Fatalf("started %d", f.count())
	}
}

func TestExprParams(t *testing.T) {
	src := afterTrigger("a", "b", "params:\n  FROM: \"{{ trigger?.run?.name ?? 'none' }}\"\n  COUNT: \"{{ trigger?.run?.outputs?.COUNT ?? 0 }}\"\n  FIXED: x\n")
	tr, err := model.ParseTrigger("triggers/ab.trigger.yaml", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	// Run target now: without a triggering run.
	got, err := ExprParams(context.Background(), tr, nil)
	if err != nil || got["FROM"] != "none" || got["COUNT"] != "0" || len(got) != 2 {
		t.Errorf("without run: %v %v", got, err)
	}
	got, err = ExprParams(context.Background(), tr, map[string]any{"run": map[string]any{"name": "a", "outputs": map[string]any{"COUNT": 7}}})
	if err != nil || got["FROM"] != "a" || got["COUNT"] != "7" {
		t.Errorf("with run: %v %v", got, err)
	}
	// Fixed parameters are no expressions; TriggerParams keeps them and leaves out the others.
	if p := TriggerParams(tr); p["FIXED"] != "x" || p["FROM"] != "" {
		t.Errorf("trigger params %v", p)
	}
	tr, err = model.ParseTrigger("triggers/ab.trigger.yaml", []byte(afterTrigger("a", "b", "params:\n  FROM: \"{{ trigger.run.name }}\"\n")))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ExprParams(context.Background(), tr, nil); err == nil || !strings.Contains(err.Error(), "parameter FROM of trigger ab") {
		t.Errorf("error: %v", err)
	}
}
