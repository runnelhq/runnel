package pipeline

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/runnelhq/runnel/internal/model"
)

// oddErrors is a pipeline whose transform check sends the odd ones of count records to
// its error link; extra is added to check (e.g. maxErrors, copies).
func oddErrors(count int, extra string) string {
	return fmt.Sprintf(`transforms:
  - { id: gen, type: core.generate-rows, with: { count: %d, numberField: n } }
  - { id: check, type: test.odd, %s }
  - { id: good, type: test.collect }
  - { id: bad, type: test.collect }
links:
  - { from: gen, to: check }
  - { from: check, to: good }
  - { from: check, to: bad, type: error }
`, count, extra)
}

func TestRunMaxErrors(t *testing.T) {
	// Exactly maxErrors records with errors: the run succeeds.
	res, c, _ := run(context.Background(), t, oddErrors(20, "maxErrors: 10"), nil)
	if res.Status != Succeeded || res.Counts["check"] != (Counts{Read: 20, Written: 10, Errors: 10}) || len(c.recs["bad"]) != 10 {
		t.Fatalf("at the limit: %s %v %+v, %d on the error link", res.Status, res.Err, res.Counts["check"], len(c.recs["bad"]))
	}
	// One more: the run fails; the record over the limit counts, but does not go on.
	for _, limit := range []int{9, 0} {
		res, c, events := run(context.Background(), t, oddErrors(20, fmt.Sprintf("maxErrors: %d", limit)), nil)
		want := fmt.Sprintf(`transform "check": more than %d records went to the error link (maxErrors: %d)`, limit, limit)
		if res.Status != Failed || res.Err == nil || res.Err.Error() != want {
			t.Fatalf("over the limit %d: %s %v", limit, res.Status, res.Err)
		}
		if e := finished(events, "check"); e.Status != Failed || e.Counts.Errors != int64(limit)+1 || res.Counts["check"].Errors != int64(limit)+1 {
			t.Errorf("limit %d: event %s %+v, result %+v", limit, e.Status, e.Counts, res.Counts["check"])
		}
		if got := len(c.recs["bad"]); got > limit || res.LinkRows[2] > int64(limit) {
			t.Errorf("limit %d: %d records on the error link, link rows %v", limit, got, res.LinkRows)
		}
	}
	// Without maxErrors there is no limit.
	if res, _, _ := run(context.Background(), t, oddErrors(1000, "copies: 1"), nil); res.Status != Succeeded || res.Counts["check"].Errors != 500 {
		t.Errorf("no limit: %s %v %+v", res.Status, res.Err, res.Counts["check"])
	}
}

// The copies of a transform share its limit, like its counters.
func TestRunMaxErrorsWithCopies(t *testing.T) {
	res, c, _ := run(context.Background(), t, oddErrors(1000, "copies: 4, maxErrors: 500"), nil)
	if res.Status != Succeeded || res.Counts["check"] != (Counts{Read: 1000, Written: 500, Errors: 500}) || len(c.recs["bad"]) != 500 {
		t.Fatalf("at the limit: %s %v %+v, %d on the error link", res.Status, res.Err, res.Counts["check"], len(c.recs["bad"]))
	}
	for range 20 {
		res, c, _ := run(context.Background(), t, oddErrors(1000, "copies: 4, maxErrors: 499"), nil)
		if res.Status != Failed || res.Err.Error() != `transform "check": more than 499 records went to the error link (maxErrors: 499)` {
			t.Fatalf("over the limit: %s %v", res.Status, res.Err)
		}
		// Each copy may count one record over the limit before the run stops.
		if e := res.Counts["check"].Errors; e < 500 || e > 503 || len(c.recs["bad"]) > 499 {
			t.Fatalf("errors %d, %d on the error link", e, len(c.recs["bad"]))
		}
	}
}

// settings.maxErrors limits the records on the error links of all transforms together.
func TestRunMaxErrorsOfPipeline(t *testing.T) {
	body := func(limit int) string {
		return fmt.Sprintf(`settings: { maxErrors: %d }
transforms:
  - { id: gen, type: core.generate-rows, with: { count: 20, numberField: n } }
  - { id: one, type: test.odd, maxErrors: 10 }
  - { id: two, type: test.odd, copies: 2 }
  - { id: bad, type: test.collect }
links:
  - { from: gen, to: one }
  - { from: gen, to: two }
  - { from: one, to: bad, type: error }
  - { from: two, to: bad, type: error }
`, limit)
	}
	res, c, _ := run(context.Background(), t, body(20), nil)
	if res.Status != Succeeded || len(c.recs["bad"]) != 20 || res.Counts["one"].Errors != 10 || res.Counts["two"].Errors != 10 {
		t.Fatalf("at the limit: %s %v %+v", res.Status, res.Err, res.Counts)
	}
	res, c, _ = run(context.Background(), t, body(19), nil)
	if res.Status != Failed || !strings.HasSuffix(res.Err.Error(), `: more than 19 records of the pipeline went to error links (settings.maxErrors: 19)`) ||
		!strings.HasPrefix(res.Err.Error(), `transform "one"`) && !strings.HasPrefix(res.Err.Error(), `transform "two"`) {
		t.Fatalf("over the limit: %s %v", res.Status, res.Err)
	}
	if got := len(c.recs["bad"]); got > 19 || res.Counts["one"].Errors+res.Counts["two"].Errors < 20 {
		t.Errorf("%d on the error links, counts %+v", got, res.Counts)
	}
}

// maxErrors with ${…} is resolved when the run starts (number fields, R5b2).
func TestRunMaxErrorsVariable(t *testing.T) {
	body := "parameters:\n  - { name: MAX, default: \"3\" }\n" + oddErrors(20, `maxErrors: "${MAX}"`)
	scope := func(v string) func(*Options) {
		return func(o *Options) {
			o.Scope = model.PipelineScope(parse(t, body), nil, nil, map[string]string{"MAX": v}, nil)
		}
	}
	if res, _, _ := run(context.Background(), t, body, scope("10")); res.Status != Succeeded {
		t.Errorf("MAX=10: %s %v", res.Status, res.Err)
	}
	if res, _, _ := run(context.Background(), t, body, scope("4")); res.Status != Failed || !strings.Contains(res.Err.Error(), "(maxErrors: 4)") {
		t.Errorf("MAX=4: %s %v", res.Status, res.Err)
	}
	// "runnel validate" has no values: the variable is checked when the run starts.
	p := parse(t, body)
	if diags := Check(p, Options{Registry: testRegistry(&collected{})}); len(diags) != 0 {
		t.Errorf("check: %v", diags)
	}
	for _, v := range []string{"many", "-1", "${OTHER}"} {
		_, err := Prepare(p, Options{Registry: testRegistry(&collected{}), Scope: model.PipelineScope(p, nil, nil, map[string]string{"MAX": v}, nil)})
		want := fmt.Sprintf(`test.pipeline.yaml:8:45: transform "check": maxErrors: expected a whole number of 0 or more, got %q`, v)
		if v == "${OTHER}" {
			want = `test.pipeline.yaml:8:45: transform "check": maxErrors: variable "OTHER" is undefined`
		}
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("MAX=%s: %v, want %s", v, err, want)
		}
	}
}

// maxErrors without an error link has no effect: a warning with its position.
func TestPrepareMaxErrorsWithoutErrorLink(t *testing.T) {
	p := parse(t, `settings:
  maxErrors: 5
transforms:
  - { id: gen, type: core.generate-rows, with: { count: 1, numberField: n } }
  - id: check
    type: test.odd
    maxErrors: 1
links:
  - { from: gen, to: check }
`)
	var msgs []string
	for _, d := range Check(p, Options{Registry: testRegistry(&collected{})}) {
		msgs = append(msgs, d.Error())
	}
	want := "test.pipeline.yaml:5:14: warning: settings.maxErrors has no effect: no transform has an error link; a record with errors stops the pipeline\n" +
		`test.pipeline.yaml:10:16: warning: transform "check": maxErrors has no effect without an error link; a record with errors stops the pipeline`
	if got := strings.Join(msgs, "\n"); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	// With an error link at the transform, neither is reported.
	p = parse(t, "settings: { maxErrors: 5 }\n"+oddErrors(1, "maxErrors: 1"))
	if diags := Check(p, Options{Registry: testRegistry(&collected{})}); len(diags) != 0 {
		t.Errorf("with error link: %v", diags)
	}
}
