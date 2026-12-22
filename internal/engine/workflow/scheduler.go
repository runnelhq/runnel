package workflow

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/expr"
	"github.com/runnelhq/runnel/internal/model"
)

// linkState is the state of a non-loop link during a run (ADR 0003).
type linkState int

const (
	pending linkState = iota
	fired
	dead
)

// completion is sent by an action's goroutine when it has finished.
type completion struct {
	actionID string
	res      action.Result
	err      error
	start    time.Time
	// trace receives the data of the execution (StepRecorder); nil: none.
	trace StepTrace
}

// scheduler runs one workflow run. All state is owned by the goroutine calling run;
// actions execute in their own goroutines and report back via the done channel.
type scheduler struct {
	r      *Runner
	ctx    context.Context
	cancel context.CancelFunc
	runID  string
	// rc holds the context of expressions: variables, parameters, results so far.
	rc *runContext
	// trigger is, per action, the action whose link fired last; its result is "result"
	// in the expressions of the action's configuration.
	trigger map[string]string
	// With a StepRecorder only (E23d1): startedBy is, per action, the index of the link
	// that fired last, seen tells which links were passed to the recorder and late which
	// links the join of their target no longer waits for (joinTimeout).
	startedBy map[string]int
	seen      []bool
	late      []bool

	links     []linkState     // by link index; only non-loop links are used
	activated map[string]bool // for join all/first: action started (or skipped) in the current iteration
	runs      map[string]int  // executions per action
	running   int
	done      chan completion

	// Join timeouts (ADR 0003): one timer per waiting action; the generation
	// distinguishes timers of earlier loop iterations.
	joinTimers map[string]*time.Timer
	joinGen    map[string]int
	timeouts   chan joinTimeout

	unhandled []error // failures not followed by any link
	ended     bool    // core.success/core.abort, run limit or cancellation ended the run
	endStatus Status
	endErr    error
}

func newScheduler(ctx context.Context, r *Runner, runID string, rc *runContext) *scheduler {
	ctx, cancel := context.WithCancel(ctx)
	s := &scheduler{
		r:          r,
		ctx:        ctx,
		cancel:     cancel,
		runID:      runID,
		rc:         rc,
		trigger:    map[string]string{},
		links:      make([]linkState, len(r.w.Links)),
		activated:  map[string]bool{},
		runs:       map[string]int{},
		done:       make(chan completion),
		joinTimers: map[string]*time.Timer{},
		joinGen:    map[string]int{},
		timeouts:   make(chan joinTimeout),
	}
	if r.opts.Steps != nil {
		s.startedBy, s.seen, s.late = map[string]int{}, make([]bool, len(r.w.Links)), make([]bool, len(r.w.Links))
	}
	return s
}

type joinTimeout struct {
	actionID string
	gen      int
	after    time.Duration
}

// run executes the workflow until no action is running and none can start any more.
func (s *scheduler) run() (Status, error) {
	defer s.cancel()
	defer s.unevaluated()
	defer func() {
		for _, t := range s.joinTimers {
			t.Stop()
		}
	}()
	s.activate(s.r.start)
	for s.running > 0 {
		select {
		case c := <-s.done:
			s.running--
			s.finished(c)
		case jt := <-s.timeouts:
			s.joinTimedOut(jt)
		}
	}
	switch {
	case s.ended:
		return s.endStatus, s.endErr
	case len(s.unhandled) == 1:
		return Failed, s.unhandled[0]
	case len(s.unhandled) > 1:
		return Failed, errors.Join(s.unhandled...)
	}
	s.warnUnreachedEnd()
	return Succeeded, nil
}

// link passes the evaluation of a link to the StepRecorder (which must be set).
func (s *scheduler) link(ev LinkEval) {
	s.seen[ev.Link] = true
	s.r.opts.Steps.Link(ev)
}

// unevaluated passes the links the run did not evaluate to the StepRecorder, if set:
// their source did not run or ended after the run had been decided.
func (s *scheduler) unevaluated() {
	if s.seen == nil {
		return
	}
	for _, out := range s.r.out {
		for _, li := range out {
			if !s.seen[li] {
				s.link(LinkEval{Link: li, Result: LinkNotEvaluated, Reason: ReasonRunEnded})
			}
		}
	}
}

// warnUnreachedEnd warns when a workflow with a core.success action ended without
// reaching it, e.g. because a link to it was disabled: the run still succeeds – the
// last actions decide (KONZEPT, chapter 9) –, but the end that was meant was not reached.
func (s *scheduler) warnUnreachedEnd() {
	var missed []string
	for _, a := range s.r.w.Actions {
		if a.Type == model.ActionTypeSuccess && s.runs[a.ID] == 0 {
			missed = append(missed, strconv.Quote(a.ID))
		}
	}
	if len(missed) == 0 {
		return
	}
	what := "its end action"
	if len(missed) > 1 {
		what = "any of its end actions"
	}
	s.r.emit(Event{Time: s.r.opts.Now(), Kind: Log, RunID: s.runID, Level: slog.LevelWarn,
		Message: fmt.Sprintf("workflow ended without reaching %s %s (no link led there)", what, strings.Join(missed, ", "))})
}

// end stops the run: no further actions start, running ones are cancelled.
func (s *scheduler) end(status Status, err error) {
	if s.ended {
		return
	}
	s.ended, s.endStatus, s.endErr = true, status, err
	s.cancel()
}

// activate starts an action in its own goroutine.
func (s *scheduler) activate(id string) {
	if s.ended {
		return
	}
	if err := s.ctx.Err(); err != nil {
		s.end(Failed, err)
		return
	}
	s.runs[id]++
	if s.runs[id] > s.r.opts.MaxActionRuns {
		s.end(Failed, fmt.Errorf("action %q ran more than %d times; stopping (endless loop?)", id, s.r.opts.MaxActionRuns))
		return
	}
	a := s.r.actions[id]
	start := s.r.opts.Now()
	s.r.emit(Event{Time: start, Kind: ActionStarted, RunID: s.runID, ActionID: a.ID, ActionType: a.Type})
	s.running++
	// The context is taken now: later results do not change what this action sees.
	values := s.rc.values(s.rc.results[s.trigger[id]])
	values["action"] = map[string]any{"id": a.ID, "type": a.Type} // the action itself (S78)
	var trace StepTrace
	if rec := s.r.opts.Steps; rec != nil {
		by, ok := s.startedBy[id]
		if !ok {
			by = -1
		}
		trace = rec.Begin(a, by)
	}
	go func() {
		res, err := s.r.executeAction(s.ctx, s.runID, a, s.rc.scope, values, trace)
		s.done <- completion{actionID: id, res: res, err: err, start: start, trace: trace}
	}()
}

// finished processes the result of an action and decides which links fire.
func (s *scheduler) finished(c completion) {
	a := s.r.actions[c.actionID]
	status := Succeeded
	switch {
	case c.err != nil && s.ctx.Err() != nil && errors.Is(c.err, s.ctx.Err()):
		status = Cancelled // stopped because the run ended, timed out or was cancelled
	case c.err != nil || c.res.End == action.EndFailure:
		status = Failed
	}
	end := s.r.opts.Now()
	s.r.emit(Event{Time: end, Kind: ActionFinished, RunID: s.runID, ActionID: a.ID, ActionType: a.Type,
		Status: status, Err: c.err, Message: c.res.Message, Duration: end.Sub(c.start)})
	if c.trace != nil {
		c.trace.End(status, end.Sub(c.start), c.res, c.err)
	}
	result := s.rc.record(a, status, c.res, c.err, end.Sub(c.start))

	if s.ended {
		return // run already decided; results of cancelled branches are ignored
	}
	switch {
	case c.err == nil && c.res.End == action.EndSuccess:
		s.end(Succeeded, nil)
		return
	case c.err == nil && c.res.End == action.EndFailure:
		s.end(Failed, errors.New(c.res.Message))
		return
	}

	ok, ignored := c.err == nil, false
	if !ok && a.ContinueOnError && status != Cancelled { // the end of the run is not an error of the action
		s.r.log(s.runID, a, slog.LevelWarn, fmt.Sprintf("error ignored (continueOnError): %v", c.err))
		ok, ignored = true, true
	}

	anyFired := false
	for _, li := range s.r.out[a.ID] {
		var ev *LinkEval
		if s.seen != nil && !s.late[li] { // a late link keeps "join timed out"
			ev = &LinkEval{Link: li, Source: c.trace, Status: status, IgnoredError: ignored}
		}
		if s.follows(li, ok, result, ev) {
			anyFired = true
			s.fire(li)
		} else {
			s.kill(li)
		}
	}
	if !ok && !anyFired {
		s.unhandled = append(s.unhandled, fmt.Errorf("action %q failed: %w", a.ID, c.err))
	}
}

// follows reports whether a link is taken after an action with the given outcome.
// An expression condition sees the action's result as "result" (ADR 0006); if it
// cannot be evaluated, the link is not taken and the run fails. ev, if not nil, is
// completed and passed to the StepRecorder, with the parts of the condition.
func (s *scheduler) follows(li int, ok bool, result map[string]any, ev *LinkEval) bool {
	l := s.r.w.Links[li]
	taken, reason := false, ReasonStatus
	switch kind, _ := l.Condition(); kind {
	case model.OnSuccess:
		taken = ok
	case model.OnFailure:
		taken = !ok
	case model.Always:
		taken = true
	case model.OnExpression:
		values := s.rc.values(result)
		var (
			when string
			t    *expr.Template
			err  error
		)
		taken, when, t, err = s.r.condition(s.ctx, l.When, s.rc.scope, values)
		reason = ReasonCondition
		if err != nil {
			err = fmt.Errorf("link #%d (%s → %s): %w", li+1, l.From, l.To, err)
			s.unhandled = append(s.unhandled, err)
			taken, reason = false, ReasonError
		}
		if ev != nil {
			ev.When, ev.Err = when, err
			if t != nil {
				ev.Parts = t.Parts(values)
			}
		}
	}
	if ev != nil {
		ev.Result, ev.Reason = LinkNotFollowed, reason
		if taken {
			ev.Result = LinkFollowed
		}
		s.link(*ev)
	}
	return taken
}

// fire marks a link as taken. A loop link starts its target again (a new iteration);
// other links count towards the join of their target.
func (s *scheduler) fire(li int) {
	l := s.r.w.Links[li]
	s.trigger[l.To] = l.From
	if s.startedBy != nil {
		s.startedBy[l.To] = li
	}
	if l.Loop {
		s.resetIteration(l.To)
		s.activated[l.To] = true
		s.activate(l.To)
		return
	}
	s.links[li] = fired
	s.evaluate(l.To, true)
}

// kill marks a link as not taken (dead). Loop links are not part of joins.
func (s *scheduler) kill(li int) {
	l := s.r.w.Links[li]
	if l.Loop {
		return
	}
	s.links[li] = dead
	s.evaluate(l.To, false)
}

// evaluate decides, after an incoming link of id changed, whether id starts, waits or is skipped.
func (s *scheduler) evaluate(id string, justFired bool) {
	if s.ended {
		return
	}
	var nPending, nFired, nDead int
	for _, li := range s.r.in[id] {
		switch s.links[li] {
		case pending:
			nPending++
		case fired:
			nFired++
		default:
			nDead++
		}
	}
	switch mode := s.joinMode(id); mode {
	case model.JoinEach:
		switch {
		case justFired:
			s.activated[id] = true
			s.activate(id)
		case nPending == 0 && nFired == 0 && !s.activated[id]:
			s.skip(id, SkipReason)
		}
	case model.JoinFirst:
		switch {
		case s.activated[id]:
		case justFired:
			s.activated[id] = true
			s.activate(id)
		case nPending == 0 && nFired == 0:
			s.skip(id, SkipReason)
		}
	case model.JoinAllSucceeded:
		switch {
		case s.activated[id]: // started, skipped or timed out: later links are ignored
		case nDead > 0:
			// One link that did not fire decides: no later link can start the action.
			s.stopJoinTimer(id)
			s.skip(id, SkipReasonNotAll)
		default:
			s.join(id, mode, justFired, nPending, nFired)
		}
	default: // all
		switch {
		case s.activated[id]:
		case nPending > 0 || nFired > 0:
			s.join(id, mode, justFired, nPending, nFired)
		default:
			s.skip(id, SkipReason)
		}
	}
}

// join starts an action with join all or allSucceeded once no incoming link is pending,
// and otherwise waits, with its joinTimeout, as soon as one link fired.
func (s *scheduler) join(id string, mode model.JoinMode, justFired bool, nPending, nFired int) {
	if nPending == 0 {
		s.activated[id] = true
		s.activate(id)
		return
	}
	if nFired == 0 {
		return
	}
	if justFired {
		a := s.r.actions[id]
		links := "links"
		if nPending == 1 {
			links = "link"
		}
		msg := fmt.Sprintf("waiting for %d more incoming %s (join: %s)", nPending, links, mode)
		s.r.emit(Event{Time: s.r.opts.Now(), Kind: ActionWaiting, RunID: s.runID, ActionID: id, ActionType: a.Type,
			Status: Waiting, Message: msg})
	}
	s.startJoinTimer(id)
}

func (s *scheduler) joinMode(id string) model.JoinMode {
	if j := s.r.actions[id].Join; j != "" {
		return j
	}
	if s.r.opts.DefaultJoin != "" {
		return s.r.opts.DefaultJoin
	}
	return model.JoinAll
}

// skip marks an action as not run and kills its outgoing links (dead-path elimination).
func (s *scheduler) skip(id, reason string) {
	s.activated[id] = true
	a := s.r.actions[id]
	s.r.emit(Event{Time: s.r.opts.Now(), Kind: ActionSkipped, RunID: s.runID, ActionID: a.ID, ActionType: a.Type, Status: Skipped,
		Message: reason})
	if rec := s.r.opts.Steps; rec != nil {
		rec.Skipped(a, reason)
	}
	s.rc.results[a.ID] = map[string]any{"id": a.ID, "type": a.Type, "status": string(Skipped), "success": false,
		"output": nil, "durationMs": int64(0), "error": ""}
	for _, li := range s.r.out[id] {
		if s.seen != nil {
			s.link(LinkEval{Link: li, Result: LinkNotEvaluated, Reason: ReasonSourceSkipped, Status: Skipped})
		}
		s.kill(li)
	}
}

// resetIteration prepares a new loop iteration starting at id: the link states and
// activation flags of everything downstream of id are reset (ADR 0003).
func (s *scheduler) resetIteration(id string) {
	region := map[string]bool{id: true}
	queue := []string{id}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, li := range s.r.out[cur] {
			l := s.r.w.Links[li]
			if l.Loop {
				continue
			}
			s.links[li] = pending
			if s.late != nil {
				s.late[li] = false
			}
			if !region[l.To] {
				region[l.To] = true
				queue = append(queue, l.To)
			}
		}
	}
	for a := range region {
		delete(s.activated, a)
		s.stopJoinTimer(a)
	}
}

// startJoinTimer starts the joinTimeout of an action once its first incoming link has fired.
func (s *scheduler) startJoinTimer(id string) {
	d, _ := s.r.actions[id].JoinTimeout.Value()
	if d <= 0 || s.joinTimers[id] != nil {
		return
	}
	jt := joinTimeout{actionID: id, gen: s.joinGen[id], after: d}
	s.joinTimers[id] = time.AfterFunc(d, func() {
		select {
		case s.timeouts <- jt:
		case <-s.ctx.Done():
		}
	})
}

func (s *scheduler) stopJoinTimer(id string) {
	if t := s.joinTimers[id]; t != nil {
		t.Stop()
		delete(s.joinTimers, id)
	}
	s.joinGen[id]++
}

// joinTimedOut fails an action whose join waited longer than its joinTimeout.
// The action does not run; its failure links are followed.
func (s *scheduler) joinTimedOut(jt joinTimeout) {
	id := jt.actionID
	if s.ended || s.activated[id] || jt.gen != s.joinGen[id] {
		return
	}
	s.activated[id] = true
	delete(s.joinTimers, id)
	var waiting []string
	for _, li := range s.r.in[id] {
		if s.links[li] == pending {
			waiting = append(waiting, s.r.w.Links[li].From)
			if s.seen != nil {
				s.late[li] = true
				s.link(LinkEval{Link: li, Result: LinkNotEvaluated, Reason: ReasonJoinTimedOut})
			}
		}
	}
	c := completion{actionID: id, start: s.r.opts.Now(),
		err: fmt.Errorf("join timeout: still waiting for %v after %s", waiting, jt.after)}
	if rec := s.r.opts.Steps; rec != nil {
		c.trace = rec.Begin(s.r.actions[id], -1) // the action did not run; its failure is its data
	}
	s.finished(c)
}
