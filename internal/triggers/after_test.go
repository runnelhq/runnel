package triggers

import (
	"slices"
	"strings"
	"testing"
	"time"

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
	// Valid: only the warning that after triggers start no runs yet.
	errs := check(parse("ab", afterTrigger("a", "b", "")), "")
	if errs.HasErrors() || len(errs) != 1 || !strings.Contains(errs.Error(), "triggers/ab.trigger.yaml:3:7: warning: triggers of type after start no runs yet") {
		t.Errorf("valid: %v", errs)
	}
	for _, c := range []struct{ name, src, env, want string }{
		{"ab", afterTrigger("missing", "b", ""), "", `triggers/ab.trigger.yaml:6:13: unknown workflow "missing"`},
		{"ab", strings.Replace(afterTrigger("a", "b", ""), "  workflow: a", "  pipeline: a", 1), "", `unknown pipeline "a" (a is a workflow)`},
		// c → a closes the cycle a → b → c → a.
		{"ca", afterTrigger("c", "a", ""), "", "triggers/ca.trigger.yaml:6:13: runs would start each other without end: workflow c → workflow a → workflow b → workflow c; remove one of the after triggers of this cycle"},
		{"self", afterTrigger("a", "a", ""), "", "runs would start each other without end: workflow a → workflow a"},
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

// The server loads after triggers without starting runs yet (S74a) and says so; a
// trigger in a cycle is left out with its problem.
func TestSchedulerAfterNotYet(t *testing.T) {
	dir, f, s, now := setup(t, map[string]string{
		"after.trigger.yaml": afterTrigger("job", "job2", ""),
		"loop.trigger.yaml":  afterTrigger("job", "job", ""),
	})
	write(t, dir, "workflows/job2.workflow.yaml", simpleWorkflow)
	s.Reload()
	infos := s.List()
	if len(infos) != 1 || infos[0].Name != "after" || infos[0].Inactive != AfterNotSupported || infos[0].Schedule != "after workflow job (succeeded)" {
		t.Fatalf("triggers %+v", infos)
	}
	if probs := s.Problems(); len(probs) != 1 || !strings.Contains(probs[0].Error(), "loop.trigger.yaml:6:13: runs would start each other without end: workflow job → workflow job") {
		t.Errorf("problems %v", probs)
	}
	if !s.Tick(*now).IsZero() || f.count() != 0 {
		t.Errorf("runs %d", f.count())
	}
	*now = now.Add(time.Hour)
	s.Tick(*now)
	if f.count() != 0 {
		t.Errorf("runs %d", f.count())
	}
	if !slices.ContainsFunc(f.logs, func(l string) bool { return l == `trigger "after": triggers of type after start no runs yet` }) ||
		!slices.ContainsFunc(f.logs, func(l string) bool { return strings.HasSuffix(l, ", 1 of type after (no runs yet)") }) {
		t.Errorf("logs %q", f.logs)
	}
}
