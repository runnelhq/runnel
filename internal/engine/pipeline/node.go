package pipeline

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/record"
	"github.com/runnelhq/runnel/internal/transform"
)

// node is one transform of a run with its links.
type node struct {
	x *execution
	i int
	t model.Transform
	// in is the stream of its incoming records; named holds the incoming links of a
	// transform that reads each on its own (NamedInputs, S23c), nil for others.
	in                  <-chan transform.Batch
	named               map[string]<-chan transform.Batch
	dataLinks, errLinks []outLink
	distribute          bool
	// emitted counts the records of an input for Options.InputLimit; the copies share it,
	// so that the limit holds for the transform as a whole.
	emitted atomic.Int64
	// values are what its expressions see besides the record: the values of the run and
	// transform, its id and type (S78); the copies share them.
	values map[string]any
	// failure is the first error of one of several copies, which stopped the run.
	failOnce sync.Once
	failure  error
}

// start connects transform i to its links and starts its goroutine.
func (x *execution) start(i int) {
	r := x.r
	t := r.p.Transforms[i]
	n := &node{x: x, i: i, t: t, values: maps.Clone(x.values)}
	n.values["transform"] = map[string]any{"id": t.ID, "type": t.Type}
	// A transform with NamedInputs reads each incoming link on its own (S23c).
	if def, _ := r.opts.Registry.Lookup(t.Type); def.NamedInputs {
		n.named = make(map[string]<-chan transform.Batch, len(x.ins[i]))
		for _, li := range x.ins[i] {
			n.named[r.p.Links[li].From] = x.links[li]
		}
		n.in = r.input(x.ctx, x.links, nil, &x.wg)
	} else {
		n.in = r.input(x.ctx, x.links, x.ins[i], &x.wg)
	}
	// The outgoing links of the transform: data links and error links.
	for _, li := range x.outs[i] {
		l := r.p.Links[li]
		ol := outLink{ch: x.links[li], index: li, to: x.index[l.To], target: l.To, info: l.Type == model.InfoLink}
		if l.Type == model.ErrorLink {
			n.errLinks = append(n.errLinks, ol)
		} else {
			n.dataLinks = append(n.dataLinks, ol)
		}
	}
	n.distribute = t.Distribution == model.DistributeRoundRobin && len(n.dataLinks) > 1
	x.wg.Go(n.run)
}

// run runs the transform with its copies, ends its links and reports it.
func (n *node) run() {
	x, r, t, i := n.x, n.x.r, n.t, n.i
	instances := append([]transform.Transform{r.transforms[i]}, r.copies[i]...)
	start := r.opts.Now()
	r.emit(Event{Time: start, Kind: TransformStarted, RunID: x.runID, TransformID: t.ID, TransformType: t.Type})

	results := make([]error, len(instances))
	var copiesWG sync.WaitGroup
	for k, tr := range instances {
		copiesWG.Go(func() {
			results[k] = n.runCopy(tr)
			n.stopCopies(results[k])
		})
	}
	copiesWG.Wait()
	err := n.firstError(results)

	// A failure stops the others first; draining the input afterwards ends quickly.
	status := Succeeded
	switch {
	case n.failure != nil:
		status, err = Failed, n.failure
	case err != nil && x.ctx.Err() != nil && (errors.Is(err, context.Canceled) || errors.Is(err, context.Cause(x.ctx))):
		status = Cancelled // stopped because another transform failed or the run was cancelled
	case err != nil:
		status = Failed
		err = fmt.Errorf("transform %q: %w", t.ID, err)
		x.fail(err)
	}
	for _, l := range append(n.dataLinks, n.errLinks...) {
		close(l.ch)
	}
	n.drain()
	c := x.counts[i].load()
	rows := make(map[int]int64, len(x.outs[i]))
	for _, li := range x.outs[i] {
		rows[li] = x.linkRows[li].Load()
	}
	end := r.opts.Now()
	var mapped *transform.MappingRun
	if m, ok := r.transforms[i].(transform.Mapped); ok {
		mapped = m.MappingRun()
	}
	r.emit(Event{Time: end, Kind: TransformFinished, RunID: x.runID, TransformID: t.ID, TransformType: t.Type,
		Status: status, Err: err, Duration: end.Sub(start), Counts: c, LinkRows: rows, Mapping: mapped})
}

// stopCopies stops the run when one of several copies of the transform fails: the others
// would go on with the rest of the input.
func (n *node) stopCopies(err error) {
	if err == nil || len(n.x.r.copies[n.i]) == 0 || n.x.ctx.Err() != nil {
		return
	}
	n.failOnce.Do(func() {
		n.failure = fmt.Errorf("transform %q: %w", n.t.ID, err)
		n.x.fail(n.failure)
	})
}

// firstError returns the error of the copies of a transform: that of a copy that
// failed counts, not that of the others it stopped.
func (n *node) firstError(results []error) error {
	var err error
	for _, e := range results {
		if e != nil && (err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.Cause(n.x.ctx))) {
			err = e
		}
	}
	return err
}

// drain discards records still arriving, so that the transforms before can finish.
func (n *node) drain() {
	for range n.in {
	}
	if li, ok := n.x.info[n.i]; ok {
		for range n.x.links[li] {
		}
	}
	for _, ch := range n.named {
		for range ch {
		}
	}
}

// log emits a log event of the transform.
func (n *node) log(level slog.Level, msg string) {
	n.x.r.emit(Event{Time: n.x.r.opts.Now(), Kind: Log, RunID: n.x.runID, TransformID: n.t.ID, TransformType: n.t.Type, Level: level, Message: msg})
}

// ports are the outgoing ports of one instance of a transform; each has its own batches.
type ports struct {
	all, errs *port
	single    []*port          // one per data link, for distribute
	byTarget  map[string]*port // the data links by target, for EmitTo
	list      []*port          // all of them, to send what is left at the end
}

// newPorts creates the ports of one instance of the transform.
func (n *node) newPorts() *ports {
	ps := &ports{all: &port{links: n.dataLinks}, errs: &port{links: n.errLinks},
		single: make([]*port, len(n.dataLinks)), byTarget: map[string]*port{}}
	ps.list = []*port{ps.all, ps.errs}
	for k, l := range n.dataLinks {
		ps.single[k] = &port{links: []outLink{l}}
		ps.list = append(ps.list, ps.single[k])
		if ps.byTarget[l.target] == nil {
			ps.byTarget[l.target] = &port{}
			ps.list = append(ps.list, ps.byTarget[l.target])
		}
		ps.byTarget[l.target].links = append(ps.byTarget[l.target].links, l)
	}
	return ps
}

// runCopy runs one instance; each has its own batches. The copies share the incoming
// records and the outgoing links.
func (n *node) runCopy(tr transform.Transform) error {
	x := n.x
	ps := n.newPorts()
	err := process(x.ctx, tr, n.in, n.output(ps))
	if errors.Is(err, errInputLimit) {
		err = nil // the input ends there, like a shorter file
	}
	for _, p := range ps.list {
		if err == nil && len(p.batch) > 0 {
			err = x.send(p, p.batch)
		}
	}
	return err
}

// output creates the Output an instance of the transform emits its records to.
func (n *node) output(ps *ports) *transform.Output {
	x, r, i := n.x, n.x.r, n.i
	out := transform.NewOutput(n.t.ID, n.emit(ps), n.log).WithValues(n.values).
		WithResults(x.caller.rows, x.caller.add).WithStream(x.caller.stream).WithRespond(r.opts.Respond).
		WithConnections(r.opts.Connections).WithPlugins(r.opts.Plugins)
	if li, ok := x.info[i]; ok {
		out.WithInfo(r.p.Links[li].From, x.links[li])
	}
	if n.named != nil {
		out.WithInputs(n.named)
	}
	if len(n.errLinks) > 0 {
		out.WithErrorLinks(n.errorLinks(ps.errs))
	}
	return out.WithTargetIDs(slices.Sorted(maps.Keys(ps.byTarget))).WithTargets(n.emitTo(ps))
}

// emit returns the function that passes a record to the data links (Emit): to all of
// them, or in turn to one with distribution roundRobin.
func (n *node) emit(ps *ports) func(record.Record) error {
	x, r, i := n.x, n.x.r, n.i
	next := 0
	emit := func(rec record.Record) error {
		x.counts[i].written.Add(1)
		if n.distribute {
			p := ps.single[next]
			next = (next + 1) % len(ps.single)
			return x.add(p, rec)
		}
		return x.add(ps.all, rec)
	}
	limit := int64(r.opts.InputLimit)
	if limit <= 0 || len(x.ins[i]) > 0 {
		return emit
	}
	return func(rec record.Record) error {
		c := n.emitted.Add(1)
		if c > limit {
			return errInputLimit
		}
		if err := emit(rec); err != nil {
			return err
		}
		if c == limit {
			return errInputLimit // at once, so that http.input does not ask for another page
		}
		return nil
	}
}

// emitTo returns the function that passes a record to the data links to one target (EmitTo).
func (n *node) emitTo(ps *ports) func(string, record.Record) error {
	x, i := n.x, n.i
	return func(target string, rec record.Record) error {
		p := ps.byTarget[target]
		if p == nil {
			return fmt.Errorf("no data link leads to %q", target)
		}
		x.counts[i].written.Add(1)
		return x.add(p, rec)
	}
}

// errorLinks returns the function that passes a record with errors to the error links.
func (n *node) errorLinks(errs *port) func(record.Record) error {
	x, r, i := n.x, n.x.r, n.i
	limit := r.maxErrors[i]
	return func(rec record.Record) error {
		// The record counts as an error, but does not go to the error links once there
		// are too many (S17d); the copies share the counter.
		if c := x.counts[i].errors.Add(1); limit >= 0 && c > limit {
			return fmt.Errorf("more than %d records went to the error link (maxErrors: %d)", limit, limit)
		}
		if r.maxErrorsAll >= 0 {
			if c := x.errorsAll.Add(1); c > r.maxErrorsAll {
				return fmt.Errorf("more than %d records of the pipeline went to error links (settings.maxErrors: %d)", r.maxErrorsAll, r.maxErrorsAll)
			}
		}
		return x.add(errs, rec)
	}
}

// process runs a transform; a panic becomes an error instead of ending the program.
func process(ctx context.Context, t transform.Transform, in <-chan transform.Batch, out *transform.Output) (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("internal error: %v", p)
		}
	}()
	return t.Process(ctx, in, out)
}

// input returns the channel a transform reads: closed for none, the link's channel for
// one, and for several a channel that merges them (order between them is not defined).
func (r *Runner) input(ctx context.Context, links []chan transform.Batch, in []int, wg *sync.WaitGroup) <-chan transform.Batch {
	switch len(in) {
	case 0:
		ch := make(chan transform.Batch)
		close(ch)
		return ch
	case 1:
		return links[in[0]]
	}
	merged := make(chan transform.Batch, max(1, r.opts.BufferSize/r.opts.BatchSize))
	var inputs sync.WaitGroup
	for _, li := range in {
		inputs.Add(1)
		wg.Go(func() {
			defer inputs.Done()
			for b := range links[li] {
				select {
				case merged <- b:
				case <-ctx.Done():
					for range links[li] { // let the transform before finish
					}
					return
				}
			}
		})
	}
	wg.Go(func() {
		inputs.Wait()
		close(merged)
	})
	return merged
}
