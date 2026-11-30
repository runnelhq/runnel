package workflow

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/runnelhq/runnel/internal/model"
)

// join: allSucceeded (K3): the action starts once when all incoming links fired; one
// dead link skips it and kills its outgoing links.
func TestJoinAllSucceeded(t *testing.T) {
	// start → a, b → target → after; a failure link of a to handle.
	graph := func(a, b, whenB string) string {
		return fmt.Sprintf(`
actions:
  - { id: start, type: core.start }
  - { id: a, type: %s }
  - { id: b, type: %s }
  - { id: handle, type: test.ok }
  - { id: target, type: test.ok, join: allSucceeded }
  - { id: after, type: test.ok }
links:
  - { from: start, to: a }
  - { from: start, to: b }
  - { from: a, to: target }
  - { from: b, to: target%s }
  - { from: a, to: handle, when: failure }
  - { from: target, to: after }
`, a, b, whenB)
	}
	tests := []struct {
		name, a, b, whenB string
		wantStatus        Status
		wantTarget        int
		wantSkipped       string
	}{
		{"all succeed", "test.ok", "test.ok", "", Succeeded, 1, "handle"},
		// The failure of a is handled; target and after are skipped, the run succeeds.
		{"handled failure", "test.fail", "test.ok", "", Succeeded, 0, "after,target"},
		// b's failure has no failure link: unhandled, the run fails as before.
		{"unhandled failure", "test.ok", "test.fail", "", Failed, 0, "after,handle,target"},
		{"condition false", "test.ok", "test.ok", `, when: "{{ false }}"`, Succeeded, 0, "after,handle,target"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res, starts, skipped := runTrace(t, parse(t, graph(tt.a, tt.b, tt.whenB)), Options{})
			if res.Status != tt.wantStatus || starts["target"] != tt.wantTarget || starts["after"] != tt.wantTarget {
				t.Errorf("status %s (%v), starts %v; want %s, target and after %d", res.Status, res.Err, starts, tt.wantStatus, tt.wantTarget)
			}
			if got := strings.Join(skipped, ","); got != tt.wantSkipped {
				t.Errorf("skipped %s, want %s", got, tt.wantSkipped)
			}
			if tt.name == "unhandled failure" && (res.Err == nil || !strings.Contains(res.Err.Error(), `action "b" failed`)) {
				t.Errorf("error %v, want the failure of b", res.Err)
			}
		})
	}
}

// A skipped predecessor kills its link: the allSucceeded action is skipped too.
func TestJoinAllSucceededPropagatesSkip(t *testing.T) {
	w := parse(t, `
actions:
  - { id: start, type: core.start }
  - { id: a, type: test.ok }
  - { id: never, type: test.ok }
  - { id: target, type: test.ok, join: allSucceeded }
links:
  - { from: start, to: a }
  - { from: start, to: never, when: failure }
  - { from: a, to: target }
  - { from: never, to: target }
`)
	res, starts, skipped := runTrace(t, w, Options{})
	if res.Status != Succeeded || starts["target"] != 0 || strings.Join(skipped, ",") != "never,target" {
		t.Errorf("status %s (%v), starts %v, skipped %v", res.Status, res.Err, starts, skipped)
	}
}

// The action is skipped as soon as one link is dead, without waiting for the others;
// a link that fires later is ignored.
func TestJoinAllSucceededSkipsAtOnce(t *testing.T) {
	w := parse(t, `
actions:
  - { id: start, type: core.start }
  - { id: broken, type: test.fail }
  - { id: handle, type: test.ok }
  - { id: slow, type: core.wait, with: { duration: 80ms } }
  - { id: target, type: test.ok, join: allSucceeded, joinTimeout: 30ms }
  - { id: on-timeout, type: test.ok }
links:
  - { from: start, to: broken }
  - { from: start, to: slow }
  - { from: broken, to: target }
  - { from: broken, to: handle, when: failure }
  - { from: slow, to: target }
  - { from: target, to: on-timeout, when: failure }
`)
	var mu sync.Mutex
	var order []string
	r, err := Prepare(w, Options{Registry: testRegistry(t), Observer: func(e Event) {
		mu.Lock()
		defer mu.Unlock()
		switch e.Kind {
		case ActionSkipped:
			order = append(order, "skipped "+e.ActionID+" ("+e.Message+")")
		case ActionFinished:
			order = append(order, "finished "+e.ActionID)
		case ActionStarted:
			if e.ActionID == "target" {
				order = append(order, "started target")
			}
		}
	}})
	if err != nil {
		t.Fatal(err)
	}
	if res := r.Run(context.Background()); res.Status != Succeeded {
		t.Errorf("status %s (%v)", res.Status, res.Err)
	}
	got := strings.Join(order, ", ")
	skipTarget := "skipped target (" + SkipReasonNotAll + ")"
	iSkip, iSlow := strings.Index(got, skipTarget), strings.Index(got, "finished slow")
	if iSkip < 0 || iSlow < 0 || iSkip > iSlow || strings.Contains(got, "started target") ||
		strings.Contains(got, "finished target") || !strings.Contains(got, "skipped on-timeout") {
		t.Errorf("events %s; want target skipped before slow finished, never started nor timed out", got)
	}
}

func TestJoinAllSucceededTimeout(t *testing.T) {
	w := parse(t, `
actions:
  - { id: start, type: core.start }
  - { id: fast, type: test.ok }
  - { id: slow, type: core.wait, with: { duration: 300ms } }
  - { id: join, type: test.ok, join: allSucceeded, joinTimeout: 50ms }
  - { id: late, type: test.ok }
links:
  - { from: start, to: fast }
  - { from: start, to: slow }
  - { from: fast, to: join }
  - { from: slow, to: join }
  - { from: join, to: late, when: failure }
`)
	var mu sync.Mutex
	var joinErr string
	var waiting []string
	r, err := Prepare(w, Options{Registry: testRegistry(t), Observer: func(e Event) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case e.Kind == ActionFinished && e.ActionID == "join" && e.Err != nil:
			joinErr = e.Err.Error()
		case e.Kind == ActionWaiting:
			waiting = append(waiting, e.Message)
		}
	}})
	if err != nil {
		t.Fatal(err)
	}
	if res := r.Run(context.Background()); res.Status != Succeeded {
		t.Errorf("status %s (%v)", res.Status, res.Err)
	}
	if joinErr != "join timeout: still waiting for [slow] after 50ms" {
		t.Errorf("join error %q", joinErr)
	}
	if strings.Join(waiting, "|") != "waiting for 1 more incoming link (join: allSucceeded)" {
		t.Errorf("waiting events %q", waiting)
	}
}

// Loop links are no input of the join: the loop target starts again, and the action
// after it runs once all of its (non-loop) links fired.
func TestJoinAllSucceededLoop(t *testing.T) {
	w := parse(t, `
actions:
  - { id: start, type: core.start }
  - { id: try, type: test.flaky, join: allSucceeded }
  - { id: pause, type: test.ok }
  - { id: report, type: test.ok, join: allSucceeded }
links:
  - { from: start, to: try }
  - { from: try, to: pause, when: failure }
  - { from: pause, to: try, loop: true }
  - { from: try, to: report }
`)
	begin := time.Now()
	res, starts, _ := runTrace(t, w, Options{})
	if res.Status != Succeeded || starts["try"] != 3 || starts["report"] != 1 || starts["pause"] != 2 {
		t.Errorf("status %s (%v), starts %v; want try 3x, pause 2x, report 1x", res.Status, res.Err, starts)
	}
	if time.Since(begin) > 5*time.Second {
		t.Error("run waited for the loop link")
	}
}

func TestProjectDefaultJoinAllSucceeded(t *testing.T) {
	w := parse(t, `
actions:
  - { id: start, type: core.start }
  - { id: a, type: test.fail }
  - { id: b, type: test.ok }
  - { id: handle, type: test.ok }
  - { id: target, type: test.ok }
  - { id: explicit, type: test.ok, join: all }
links:
  - { from: start, to: a }
  - { from: start, to: b }
  - { from: a, to: handle, when: failure }
  - { from: a, to: target }
  - { from: b, to: target }
  - { from: a, to: explicit }
  - { from: b, to: explicit }
`)
	res, starts, skipped := runTrace(t, w, Options{DefaultJoin: model.JoinAllSucceeded})
	if res.Status != Succeeded || starts["target"] != 0 || starts["explicit"] != 1 || strings.Join(skipped, ",") != "target" {
		t.Errorf("status %s (%v), starts %v, skipped %v; want target skipped (project default allSucceeded), explicit 1",
			res.Status, res.Err, starts, skipped)
	}
}
