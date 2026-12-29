package http

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/runnelhq/runnel/internal/format"
	"github.com/runnelhq/runnel/internal/httpapi"
	"github.com/runnelhq/runnel/internal/lru"
	"github.com/runnelhq/runnel/internal/record"
	"github.com/runnelhq/runnel/internal/transform"
)

// lookupRun is a run of http.lookup. One goroutine reads the records and builds their
// requests, maxConcurrentRequests workers send them, and Process passes the records on in
// their order once their answer is there.
type lookupRun struct {
	t     *lookup
	out   *transform.Output
	api   *httpapi.API
	call  httpapi.Call
	cache *lru.Cache[*flight]
	// slots limits the records on their way; jobs holds them in their order, work the
	// requests to send. Both have room for all slots, so that sending never blocks.
	slots chan struct{}
	jobs  chan job
	work  chan *flight
	// halted is the number of the first request whose answer stops the pipeline (0: none);
	// later ones are not sent any more, older ones still belong to records before it.
	halted   atomic.Int64
	requests atomic.Int64
	flights  int64 // numbered so far

	read, found, failed int64
	// down counts the requests in a row without an answer, in the order of the records.
	down int
	// absent counts the matches without a value for each field of return.
	absent []int64
}

// job is a record on its way; err is set if no request could be built.
type job struct {
	r      record.Record
	flight *flight
	err    error
}

// flight is a request, shared by the records that need the same one.
type flight struct {
	n      int64
	req    *request // nil once sent
	where  string
	done   chan struct{} // closed when answer is set
	answer answer
	// counted is set by finish once the answer went into lookupRun.down.
	counted bool
}

// answer is what came of a request.
type answer struct {
	fields  record.Record // the returned fields of the first match
	present []bool        // whether the match has them
	matches int
	err     error
	field   string // of err
	down    bool   // no answer, or 429 or 5xx, after all attempts
	halt    bool   // err would hit every record
}

func (t *lookup) Process(ctx context.Context, in <-chan transform.Batch, out *transform.Output) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	run, err := t.start(ctx, out)
	if err != nil {
		return err
	}
	inner, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	wg.Go(func() { run.dispatch(inner, in) })
	for range or(t.MaxConcurrentRequests, lookupConcurrent) {
		wg.Go(func() {
			for f := range run.work {
				f.answer = run.fetch(inner, f)
				close(f.done)
			}
		})
	}
	err = run.collect(inner)
	cancel()
	wg.Wait()
	if err != nil {
		return err
	}
	run.report()
	return ctx.Err()
}

func (t *lookup) start(ctx context.Context, out *transform.Output) (*lookupRun, error) {
	api, err := httpapi.Connect(ctx, out.Connection, t.Connection)
	if err != nil {
		return nil, err
	}
	timeout, err := parseTimeout(t.Timeout, lookupTimeout)
	if err != nil {
		return nil, err
	}
	maxSize, err := format.ParseSize("maxSize", t.MaxSize, httpapi.DefaultMaxSize)
	if err != nil {
		return nil, err
	}
	window := 10 * or(t.MaxConcurrentRequests, lookupConcurrent)
	return &lookupRun{t: t, out: out, api: api,
		call: httpapi.Call{API: api, Method: methodOf(t.Method), Timeout: timeout, MaxSize: maxSize, MaxSizeText: t.MaxSize,
			RetryAfter: t.RetryAfter, Pace: httpapi.NewPace(or(t.MaxRequestsPerSecond, lookupPerSecond)), Logf: out.Logf},
		cache: lru.New[*flight](or(t.Cache, lookupCache)),
		slots: make(chan struct{}, window), jobs: make(chan job, window), work: make(chan *flight, window),
		absent: make([]int64, len(t.Return))}, nil
}

// dispatch reads the records and hands out their requests.
func (run *lookupRun) dispatch(ctx context.Context, in <-chan transform.Batch) {
	defer close(run.jobs)
	defer close(run.work)
	for {
		var b transform.Batch
		var ok bool
		select {
		case <-ctx.Done():
			return
		case b, ok = <-in:
			if !ok {
				return
			}
		}
		for _, r := range b {
			select {
			case <-ctx.Done():
				return
			case run.slots <- struct{}{}:
			}
			run.jobs <- run.job(ctx, r)
		}
	}
}

// job builds the request of a record and sends it, unless the same one is known.
func (run *lookupRun) job(ctx context.Context, r record.Record) job {
	req, err := run.t.request.build(ctx, run.api, run.out, r)
	if err != nil {
		return job{r: r, err: err}
	}
	key := req.key()
	if f, ok := run.cache.Get(key); ok && !f.failed() {
		return job{r: r, flight: f}
	}
	run.flights++
	f := &flight{n: run.flights, req: req, where: run.call.Where(req.url), done: make(chan struct{})}
	run.cache.Put(key, f)
	run.work <- f
	return job{r: r, flight: f}
}

// failed reports whether the request ended with an error, which is not kept: the next
// record asks again.
func (f *flight) failed() bool {
	select {
	case <-f.done:
		return f.answer.err != nil
	default:
		return false
	}
}

// fetch sends a request, with repeats as retry says, and reads its answer.
func (run *lookupRun) fetch(ctx context.Context, f *flight) answer {
	call := run.call
	u := f.req.url
	call.Headers, call.Body = f.req.headers, f.req.body
	f.req = nil
	for attempt := 1; ; attempt++ {
		if h := run.halted.Load(); h > 0 && f.n > h {
			return answer{err: context.Canceled} // never reported: an older record stops the pipeline
		}
		run.requests.Add(1)
		res, err := call.Fetch(ctx, u)
		a, again := run.judge(f.where, res, err)
		if !again || attempt >= run.t.attempts || ctx.Err() != nil {
			if a.halt {
				run.halt(f.n)
			}
			return a
		}
		wait := run.t.retry.Wait(attempt + 1)
		run.out.Logf(slog.LevelDebug, "%s; attempt %d of %d in %s", a.err, attempt+1, run.t.attempts, wait)
		select {
		case <-ctx.Done():
			return answer{err: ctx.Err()}
		case <-time.After(wait):
		}
	}
}

// halt keeps the lowest number of a request that stops the pipeline.
func (run *lookupRun) halt(n int64) {
	for {
		h := run.halted.Load()
		if h > 0 && h <= n || run.halted.CompareAndSwap(h, n) {
			return
		}
	}
}

// judge reads an answer; again reports whether another attempt may help.
func (run *lookupRun) judge(where string, res httpapi.Answer, err error) (a answer, again bool) {
	if err != nil {
		if _, ok := errors.AsType[*httpapi.SignInError](err); ok {
			return answer{err: err, halt: true}, true
		}
		_, silent := errors.AsType[*httpapi.NoAnswerError](err)
		return answer{err: err, down: silent || unavailable(res.Status)}, silent
	}
	switch {
	case res.Status == http.StatusNotFound:
		return answer{}, false
	case res.Status < 400:
		return run.t.matches(where, res), false
	}
	a = answer{err: fmt.Errorf("%s answered with status %s%s", where, res.Text, res.Excerpt())}
	switch res.Status {
	case http.StatusUnauthorized, http.StatusForbidden:
		a.halt = true
	case http.StatusTooManyRequests, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		// With Retry-After it was repeated already, as retryAfter says.
		again = res.Header.Get("Retry-After") == ""
	}
	a.down = unavailable(res.Status)
	return a, again
}

func unavailable(status int) bool { return status == http.StatusTooManyRequests || status >= 500 }

// matches reads the matches in an answer.
func (t *lookup) matches(where string, res httpapi.Answer) answer {
	var a answer
	var first record.Record
	_, list, err := recordsIn(res.Data, t.Records, false)
	if err == nil {
		err = readList(list, func(r record.Record) error {
			if a.matches++; a.matches == 1 {
				first = r
			}
			return nil
		})
	}
	if err != nil {
		return answer{err: fmt.Errorf("%s: %s", where, answerMessage(res, err))}
	}
	if a.matches == 0 {
		return a
	}
	if a.fields, a.field, err = t.fields.Select(first); err != nil {
		a.err = fmt.Errorf("%s: field %q: %w", where, a.field, err)
	}
	a.present = t.fields.Present(first)
	return a
}

// collect passes the records on in their order.
func (run *lookupRun) collect(ctx context.Context) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case j, ok := <-run.jobs:
			if !ok {
				return nil
			}
			if err := run.finish(ctx, j); err != nil {
				return err
			}
			<-run.slots
		}
	}
}

// finish waits for the answer of a record and passes the record on.
func (run *lookupRun) finish(ctx context.Context, j job) error {
	run.read++
	t := run.t
	var a answer
	where := "url"
	switch {
	case j.flight != nil:
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-j.flight.done:
		}
		a, where = j.flight.answer, j.flight.where
	case !errors.Is(j.err, errEmptyValue):
		a.err = j.err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if a.halt {
		return fmt.Errorf("record %d: %w; every record would fail like this, so the pipeline stops", run.read, a.err)
	}
	if err := run.outage(j.flight); err != nil {
		return err
	}
	switch {
	case a.err != nil:
	case a.matches == 0 && t.NotFound == "error" && j.err != nil:
		a.err = j.err
	case a.matches == 0 && t.NotFound == "error":
		a.err = fmt.Errorf("%s found nothing", where)
	case a.matches > 1 && t.Multiple == "error":
		a.err = fmt.Errorf("%s found %d matches", where, a.matches)
	}
	if a.err != nil {
		run.failed++
		if a.field == "" {
			a.field = t.request.field()
		}
		return run.out.Fail(j.r, a.field, fmt.Errorf("record %d: %w", run.read, a.err))
	}
	if a.matches == 0 && t.NotFound == "drop" {
		return nil
	}
	return run.out.Emit(run.add(j.r, a))
}

// outage counts the requests in a row without a usable answer; too many stop the pipeline,
// instead of waiting for the timeout of each. A request shared by several records counts once.
func (run *lookupRun) outage(f *flight) error {
	if f == nil || f.counted {
		return nil
	}
	f.counted = true
	if !f.answer.down {
		run.down = 0
		return nil
	}
	if run.down++; run.down < lookupMaxFailures {
		return nil
	}
	return fmt.Errorf("record %d: %w; %d requests in a row got no usable answer, so the pipeline stops", run.read, f.answer.err, run.down)
}

// add sets the returned fields of a record.
func (run *lookupRun) add(r record.Record, a answer) record.Record {
	if a.matches > 0 {
		run.found++
	}
	for i, rt := range run.t.Return {
		v := rt.Default
		if a.matches > 0 {
			if x, _ := a.fields.Get(rt.As); x != nil {
				v = x
			}
			if !a.present[i] {
				run.absent[i]++
			}
		}
		r.Set(rt.As, v)
	}
	return r
}

// report writes what was looked up to the log.
func (run *lookupRun) report() {
	n := run.requests.Load()
	msg := fmt.Sprintf("looked up %d %s with %s: %d found, %d %s", run.read, transform.Plural(run.read, "record"), run.t.address(), run.found, n, transform.Plural(n, "request"))
	if run.failed > 0 {
		msg += fmt.Sprintf(", %d with errors", run.failed)
	}
	run.out.Logf(slog.LevelInfo, "%s", msg)
	for i, rt := range run.t.Return {
		if run.found > 0 && run.absent[i] == run.found {
			run.out.Logf(slog.LevelWarn, "return: no match has a value at %q, so %s is always the default; check from and records", rt.From, rt.As)
		}
	}
}
