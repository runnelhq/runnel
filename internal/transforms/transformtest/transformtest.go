// Package transformtest helps testing transforms without the engine.
package transformtest

import (
	"context"
	"log/slog"
	"sync"
	"testing"

	"github.com/runnelhq/runnel/internal/record"
	"github.com/runnelhq/runnel/internal/transform"
)

// Logged is a message a transform wrote to the run log.
type Logged struct {
	Level slog.Level
	Msg   string
}

// logTo appends messages to logs; like the run log also from several goroutines.
func logTo(logs *[]Logged) func(slog.Level, string) {
	var mu sync.Mutex
	return func(l slog.Level, m string) {
		mu.Lock()
		defer mu.Unlock()
		*logs = append(*logs, Logged{l, m})
	}
}

// New creates a transform from a definition and fails the test on errors.
func New(t *testing.T, def transform.Definition, with map[string]any) transform.Transform {
	t.Helper()
	tr, err := def.New(with)
	if err != nil {
		t.Fatalf("%s: %v", def.Type, err)
	}
	return tr
}

// Run passes the input records (in one batch each) to a transform and returns the
// records it emitted, its log messages and its error.
func Run(ctx context.Context, tr transform.Transform, input ...record.Record) ([]record.Record, []Logged, error) {
	return RunWithValues(ctx, tr, nil, input...)
}

// RunWithValues is Run with the values of a run that expressions see besides the record
// (vars, params, env, run; see transform.Output.WithValues).
func RunWithValues(ctx context.Context, tr transform.Transform, values map[string]any, input ...record.Record) ([]record.Record, []Logged, error) {
	in := make(chan transform.Batch, len(input))
	for _, r := range input {
		in <- transform.Batch{r}
	}
	close(in)
	var out []record.Record
	var logs []Logged
	o := transform.NewOutput("t", func(r record.Record) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		out = append(out, r)
		return nil
	}, logTo(&logs)).WithValues(values)
	err := tr.Process(ctx, in, o)
	return out, logs, err
}

// RunWithErrorLink is Run for a transform with an error link: it also returns the
// records the transform passed there (transform.Output.Fail).
func RunWithErrorLink(ctx context.Context, tr transform.Transform, input ...record.Record) (out, failed []record.Record, logs []Logged, err error) {
	in := make(chan transform.Batch, len(input))
	for _, r := range input {
		in <- transform.Batch{r}
	}
	close(in)
	o := transform.NewOutput("t", func(r record.Record) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		out = append(out, r)
		return nil
	}, logTo(&logs)).WithErrorLinks(func(r record.Record) error {
		failed = append(failed, r)
		return ctx.Err()
	})
	err = tr.Process(ctx, in, o)
	return out, failed, logs, err
}

// RunRouted is Run for a transform that passes records to single links
// (transform.Output.EmitTo): it returns the records by target; records passed with
// Emit are listed under "".
func RunRouted(ctx context.Context, tr transform.Transform, input ...record.Record) (map[string][]record.Record, []Logged, error) {
	in := make(chan transform.Batch, len(input))
	for _, r := range input {
		in <- transform.Batch{r}
	}
	close(in)
	out := map[string][]record.Record{}
	var logs []Logged
	o := transform.NewOutput("t", func(r record.Record) error {
		out[""] = append(out[""], r)
		return ctx.Err()
	}, logTo(&logs)).WithTargets(func(target string, r record.Record) error {
		out[target] = append(out[target], r)
		return ctx.Err()
	})
	err := tr.Process(ctx, in, o)
	return out, logs, err
}

// RunWithInfo is RunWithErrorLink for a transform that takes lookup data (S23b): info are
// the records on its info link, from the transform "lookupdata".
func RunWithInfo(ctx context.Context, tr transform.Transform, info []record.Record, input ...record.Record) (out, failed []record.Record, logs []Logged, err error) {
	in := make(chan transform.Batch, len(input))
	for _, r := range input {
		in <- transform.Batch{r}
	}
	close(in)
	ic := make(chan transform.Batch, len(info))
	for _, r := range info {
		ic <- transform.Batch{r}
	}
	close(ic)
	o := transform.NewOutput("t", func(r record.Record) error {
		out = append(out, r)
		return ctx.Err()
	}, logTo(&logs)).WithErrorLinks(func(r record.Record) error {
		failed = append(failed, r)
		return ctx.Err()
	}).WithInfo("lookupdata", ic)
	err = tr.Process(ctx, in, o)
	return out, failed, logs, err
}

// RunWithInputs runs a transform with NamedInputs (S23c): inputs are the records of each
// incoming data link by the transform they come from.
func RunWithInputs(ctx context.Context, tr transform.Transform, inputs map[string][]record.Record) (out []record.Record, logs []Logged, err error) {
	in := make(chan transform.Batch)
	close(in)
	named := map[string]<-chan transform.Batch{}
	for from, recs := range inputs {
		ch := make(chan transform.Batch, len(recs))
		for _, r := range recs {
			ch <- transform.Batch{r}
		}
		close(ch)
		named[from] = ch
	}
	o := transform.NewOutput("t", func(r record.Record) error {
		out = append(out, r)
		return ctx.Err()
	}, logTo(&logs)).WithInputs(named)
	err = tr.Process(ctx, in, o)
	return out, logs, err
}
