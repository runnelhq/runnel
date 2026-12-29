package pipeline

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/runnelhq/runnel/internal/engine/runid"
	"github.com/runnelhq/runnel/internal/paths"
	"github.com/runnelhq/runnel/internal/record"
	"github.com/runnelhq/runnel/internal/transform"
	"github.com/runnelhq/runnel/internal/vars"
)

func (r *Runner) emit(e Event) {
	if m := r.opts.Mask; m != nil {
		e.Message, e.Err = m.String(e.Message), m.Error(e.Err)
	}
	if r.opts.Observer != nil {
		r.emitMu.Lock()
		defer r.emitMu.Unlock()
		r.opts.Observer(e)
	}
}

// Run executes the pipeline and returns when all transforms have finished.
func (r *Runner) Run(parent context.Context) Result {
	return r.run(parent, &caller{rows: r.opts.Rows})
}

// RunStream executes the pipeline as a mapping (ADR 0021): core.from-result passes on
// the records of the stream and core.to-result gives its records to the stream instead
// of collecting them (Result.Rows stays empty).
func (r *Runner) RunStream(parent context.Context, s *transform.Stream) Result {
	return r.run(parent, &caller{stream: s})
}

// logger writes to the log of the run itself, not of a transform.
func (r *Runner) logger(runID string) func(level slog.Level, msg string) {
	return func(level slog.Level, msg string) {
		r.emit(Event{Time: r.opts.Now(), Kind: Log, RunID: runID, Level: level, Message: msg})
	}
}

func (r *Runner) run(parent context.Context, c *caller) Result {
	parent = paths.WithBase(parent, r.opts.BaseDir)
	if r.opts.Plugins != nil {
		defer r.opts.Plugins.Close() // the processes of the plugins end with the run
	}
	started := r.opts.Now()
	runID := r.opts.RunID
	if runID == "" {
		runID = runid.New(started)
	}
	r.emit(Event{Time: started, Kind: RunStarted, RunID: runID, Message: r.p.Name})
	if r.opts.Start != nil {
		r.opts.Start(r.logger(runID))
	}
	values := r.values(runID, started)

	ctx, cancel := context.WithCancelCause(parent)
	defer cancel(nil)

	x := r.newRun(ctx, cancel, runID, values)
	x.caller = c
	for i := range r.p.Transforms {
		x.start(i)
	}
	x.wg.Wait()
	return x.result(parent, started)
}

// counter holds the numbers of records of a transform during a run (Counts).
type counter struct{ read, written, errors, info atomic.Int64 }

// load returns the numbers counted so far.
func (c *counter) load() Counts {
	return Counts{Read: c.read.Load(), Written: c.written.Load(), Errors: c.errors.Load(), Info: c.info.Load()}
}

// execution is the state of one run, shared by the goroutines of its transforms.
type execution struct {
	r      *Runner
	ctx    context.Context
	cancel context.CancelCauseFunc
	runID  string
	values map[string]any

	// graph is the structure of the links, shared by the runs of the Runner.
	*graph
	links []chan transform.Batch

	counts []counter
	// errorsAll counts the records on the error links of all transforms, for
	// settings.maxErrors; allocated on its own, so that adding to it does not slow down
	// reading the fields beside it (false sharing).
	errorsAll *atomic.Int64
	linkRows  []atomic.Int64

	sampleMu sync.Mutex
	samples  [][]record.Record
	// sampled marks the links whose sample is complete, so that send skips sampleMu.
	sampled []atomic.Bool

	caller *caller

	failMu  sync.Mutex
	failure error

	wg sync.WaitGroup
}

// newRun creates the channels of the links and the state of a run.
func (r *Runner) newRun(ctx context.Context, cancel context.CancelCauseFunc, runID string, values map[string]any) *execution {
	x := &execution{r: r, graph: r.graph, ctx: ctx, cancel: cancel, runID: runID, values: values, errorsAll: new(atomic.Int64)}
	// One channel per link; the buffer holds BufferSize records in batches.
	capacity := max(1, r.opts.BufferSize/r.opts.BatchSize)
	x.links = make([]chan transform.Batch, len(r.p.Links))
	for i := range x.links {
		x.links[i] = make(chan transform.Batch, capacity)
	}
	x.counts = make([]counter, len(r.p.Transforms))
	x.linkRows = make([]atomic.Int64, len(r.p.Links))
	x.samples = make([][]record.Record, len(r.p.Links))
	x.sampled = make([]atomic.Bool, len(r.p.Links))
	return x
}

// caller holds what a run exchanges with the one that started it (ADR 0021): the
// records core.from-result passes on and the result records core.to-result adds.
// Workflows pass both as lists (Options.Rows, Result.Rows); a mapping connects them as
// a stream.
type caller struct {
	rows   []record.Record
	stream *transform.Stream

	mu      sync.Mutex
	results []record.Record
}

// add keeps a result record of the run, or passes it on to the stream of a mapping;
// the copies of core.to-result share it.
func (c *caller) add(rec record.Record) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.stream != nil {
		return c.stream.Emit(rec)
	}
	c.results = append(c.results, rec)
	return nil
}

// sample keeps the first records passed over a link (Options.SampleRows).
func (x *execution) sample(link int, b transform.Batch) {
	x.sampleMu.Lock()
	defer x.sampleMu.Unlock()
	for _, rec := range b[:min(len(b), x.r.opts.SampleRows-len(x.samples[link]))] {
		x.samples[link] = append(x.samples[link], rec.Clone())
	}
	if len(x.samples[link]) == x.r.opts.SampleRows {
		x.sampled[link].Store(true)
	}
}

// fail keeps the first error of the run and stops the other transforms.
func (x *execution) fail(err error) {
	x.failMu.Lock()
	if x.failure == nil {
		x.failure = err
	}
	x.failMu.Unlock()
	x.cancel(err)
}

// send passes a batch to every link of a port. Each link but the last gets copies: the
// transform behind a link may change its records at once, so the records themselves are
// passed on only when nobody copies them any more.
func (x *execution) send(p *port, b transform.Batch) error {
	for k, l := range p.links {
		batch := b
		if k < len(p.links)-1 {
			batch = make(transform.Batch, len(b))
			for j, rec := range b {
				batch[j] = rec.Clone()
			}
		}
		if x.r.opts.SampleRows > 0 && !x.sampled[l.index].Load() {
			x.sample(l.index, batch) // before the transform after it may change the records
		}
		select {
		case l.ch <- batch:
			if l.info {
				x.counts[l.to].info.Add(int64(len(b)))
			} else {
				x.counts[l.to].read.Add(int64(len(b)))
			}
			x.linkRows[l.index].Add(int64(len(b)))
		case <-x.ctx.Done():
			return context.Cause(x.ctx)
		}
	}
	return nil
}

// add collects records of a port into batches.
func (x *execution) add(p *port, rec record.Record) error {
	if err := x.ctx.Err(); err != nil {
		return context.Cause(x.ctx)
	}
	p.batch = append(p.batch, rec)
	if len(p.batch) < x.r.opts.BatchSize {
		return nil
	}
	full := p.batch
	p.batch = make(transform.Batch, 0, x.r.opts.BatchSize)
	return x.send(p, full)
}

// result collects the outcome of the run once all transforms have finished and reports it.
func (x *execution) result(parent context.Context, started time.Time) Result {
	r := x.r
	res := Result{RunID: x.runID, Status: Succeeded, Duration: r.opts.Now().Sub(started), Counts: map[string]Counts{}, Rows: x.caller.results,
		LinkRows: make([]int64, len(x.linkRows))}
	if r.opts.SampleRows > 0 {
		res.Samples = maskSamples(r.opts.Mask, x.samples)
	}
	for i := range x.linkRows {
		res.LinkRows[i] = x.linkRows[i].Load()
	}
	for i, t := range r.p.Transforms {
		res.Counts[t.ID] = x.counts[i].load()
	}
	switch {
	case x.failure != nil:
		res.Status, res.Err = Failed, x.failure
	case parent.Err() != nil:
		res.Status, res.Err = Cancelled, fmt.Errorf("run cancelled: %w", context.Cause(parent))
	}
	if res.Status == Succeeded && r.opts.Finish != nil {
		if err := r.opts.Finish(parent, r.logger(x.runID)); err != nil {
			res.Status, res.Err = Failed, err
		}
	}
	res.Err = r.opts.Mask.Error(res.Err)
	r.emit(Event{Time: r.opts.Now(), Kind: RunFinished, RunID: x.runID, Status: res.Status, Err: res.Err, Duration: res.Duration})
	return res
}

// maskSamples hides the values of secrets in the records of the data preview.
func maskSamples(m *vars.Mask, samples [][]record.Record) [][]record.Record {
	if m == nil {
		return samples
	}
	for _, recs := range samples {
		for i, rec := range recs {
			fields := slices.Clone(rec.Fields())
			for j, f := range fields {
				fields[j].Value = m.Value(f.Value)
			}
			recs[i] = record.FromFields(fields)
		}
	}
	return samples
}
