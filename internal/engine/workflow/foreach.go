package workflow

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"sync"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/expr"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/vars"
)

// executeForEach runs an action for each entry of its forEach list (roadmap S24b): the
// entry is row in its expressions, up to parallel entries run at the same time, each
// with the retries and timeout of the action. The output lists the entries with their
// result (items) and counts them (succeeded, failed); the log messages of an entry start
// with its number, e.g. "[2/5] ". By default the first failed entry stops the others
// and fails the action; with continueOnEntryError all entries run and the action fails
// at the end if one of them failed.
func (r *Runner) executeForEach(ctx context.Context, runID string, a *model.Action, scope *vars.Scope, values map[string]any, trace StepTrace) (action.Result, error) {
	list, err := r.forEachList(ctx, a, scope, values)
	if err != nil {
		return action.Result{}, err
	}
	if trace != nil {
		trace.Entries(len(list))
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	f := &forEach{r: r, runID: runID, a: a, scope: scope, values: values, trace: trace, list: list, cancel: cancel,
		outcomes: make([]outcome, len(list)), first: -1}
	var wg sync.WaitGroup
	for range min(max(a.Parallel, 1), max(len(list), 1)) {
		wg.Go(func() { f.work(ctx) })
	}
	wg.Wait()

	res, succeeded, failed := f.result()
	r.log(runID, a, slog.LevelDebug, fmt.Sprintf("%d of %d entries succeeded", succeeded, len(list)))
	if err := context.Cause(ctx); err != nil && !errors.Is(err, errStopped) {
		return res, err // the run was cancelled or the action timed out
	}
	if f.first >= 0 {
		if !a.ContinueOnEntryError {
			return res, fmt.Errorf("entry %d of %d: %w", f.first+1, len(list), f.outcomes[f.first].err)
		}
		return res, fmt.Errorf("%d of %d entries failed; first: entry %d: %w", failed, len(list), f.first+1, f.outcomes[f.first].err)
	}
	return res, nil
}

// forEachList evaluates the forEach expression of a to its list of entries.
func (r *Runner) forEachList(ctx context.Context, a *model.Action, scope *vars.Scope, values map[string]any) ([]any, error) {
	v, err := r.evalText(ctx, a.ForEach, scope, values)
	if err != nil {
		return nil, fmt.Errorf("forEach: %w", err)
	}
	switch v := v.(type) {
	case []any:
		return v, nil
	case nil:
		return nil, nil
	default:
		return nil, fmt.Errorf("forEach: the expression must return a list, got %s", expr.Format(v))
	}
}

// errStopped is the cause of the cancel of the other entries after a failed entry.
var errStopped = errors.New("stopped after a failed entry")

// outcome is the result of an entry of forEach that ran to its end.
type outcome struct {
	done bool
	res  action.Result
	err  error
}

// forEach is one run of an action with forEach; its workers take the entries in turn.
type forEach struct {
	r      *Runner
	runID  string
	a      *model.Action
	scope  *vars.Scope
	values map[string]any
	trace  StepTrace
	list   []any
	cancel context.CancelCauseFunc

	mu       sync.Mutex
	next     int
	outcomes []outcome
	first    int // index of the first failed entry, by the time it failed
}

// work runs entries until none is left or ctx is cancelled.
func (f *forEach) work(ctx context.Context) {
	n := len(f.list)
	for {
		f.mu.Lock()
		i := f.next
		f.next++
		f.mu.Unlock()
		if i >= n || ctx.Err() != nil {
			return
		}
		vals := maps.Clone(f.values)
		vals["row"] = f.list[i]
		res, err := f.r.executeWithRetry(ctx, f.runID, f.a, f.scope, vals, fmt.Sprintf("[%d/%d] ", i+1, n), i+1, f.trace)
		if err != nil && errors.Is(context.Cause(ctx), errStopped) {
			if f.trace != nil {
				f.trace.Entry(i+1, Cancelled)
			}
			continue // stopped because another entry failed: not counted
		}
		if f.trace != nil {
			f.trace.Entry(i+1, entryStatus(err))
		}
		f.mu.Lock()
		f.outcomes[i] = outcome{done: true, res: res, err: err}
		if err != nil && f.first < 0 {
			f.first = i
		}
		f.mu.Unlock()
		switch {
		case err == nil:
		case !f.a.ContinueOnEntryError:
			f.cancel(errStopped)
		default:
			f.r.log(f.runID, f.a, slog.LevelWarn, fmt.Sprintf("entry %d of %d failed: %v", i+1, n, err))
		}
	}
}

// result lists the entries that ran with their result and counts them.
func (f *forEach) result() (res action.Result, succeeded, failed int64) {
	items := []any{}
	for i, o := range f.outcomes {
		if !o.done {
			continue
		}
		item := map[string]any{"row": f.list[i], "success": o.err == nil, "output": o.res.Output, "error": ""}
		if o.err != nil {
			item["error"] = o.err.Error()
			failed++
		} else {
			succeeded++
		}
		items = append(items, item)
	}
	return action.Result{Output: map[string]any{"items": items, "succeeded": succeeded, "failed": failed}}, succeeded, failed
}

func entryStatus(err error) Status {
	if err != nil {
		return Failed
	}
	return Succeeded
}
