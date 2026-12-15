package testrun

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/shopspring/decimal"

	"github.com/runnelhq/runnel/internal/engine/workflow"
	"github.com/runnelhq/runnel/internal/expr"
	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/record"
)

// notReached is how a step ended that neither ran nor was skipped, e.g. after the run
// failed before it.
const notReached = "not reached"

// conditionRoots are the names a condition under expect.outputs may use.
var conditionRoots = []string{"value"}

// compareRun compares the end of a workflow run with expect (ADR 0033, section 2): the
// status (success without expect), the outputs and the steps that ran or were skipped.
func compareRun(ctx context.Context, exp *model.TestRun, run workflow.Result, path *pathRecorder) Result {
	if exp == nil {
		exp = &model.TestRun{}
	}
	var diffs []Diff
	var changed []string // outputs with a fixed value that differs, for Update
	got := model.TestFailed
	if run.Status == workflow.Succeeded {
		got = model.TestSuccess
	}
	if want := cmp.Or(exp.Status, model.TestSuccess); want != got {
		diffs = append(diffs, Diff{Kind: DiffStatus, Expected: want, Got: got})
	}
	for _, name := range sortedKeys(exp.Outputs) {
		want := exp.Outputs[name]
		v, ok := run.Outputs[name]
		if !ok {
			diffs = append(diffs, Diff{Kind: DiffOutput, Field: name, Expected: want})
			continue
		}
		if equal, err := matches(ctx, want, v); err != nil || !equal {
			diffs = append(diffs, Diff{Kind: DiffOutput, Field: name, Expected: want, Got: v})
			if c, _ := condition(want); c == nil && err == nil {
				changed = append(changed, name)
			}
		}
	}
	for _, id := range exp.Ran {
		if s := path.of(id); s != string(workflow.Succeeded) && s != string(workflow.Failed) {
			diffs = append(diffs, Diff{Kind: DiffNotRan, Step: id, Got: s})
		}
	}
	for _, id := range exp.Skipped {
		if s := path.of(id); s != string(workflow.Skipped) {
			diffs = append(diffs, Diff{Kind: DiffNotSkipped, Step: id, Got: s})
		}
	}
	res := Result{Status: Passed, Diffs: diffs, DiffCount: len(diffs), outputs: run.Outputs, changed: changed, workflow: true,
		RunStatus: got, Outputs: make(map[string]any, len(run.Outputs)), Steps: path.all()}
	for k, v := range run.Outputs {
		res.Outputs[k] = record.JSONValue(v)
	}
	if got != cmp.Or(exp.Status, model.TestSuccess) {
		res.changed = nil // the outputs of a run that ended otherwise are no expectation
		res.notUpdated = "the status differs; --update writes only outputs"
	}
	if len(diffs) > 0 {
		res.Status = Failed
	}
	return res
}

// matches reports whether an output got matches what expect gives: a condition {{ … }}
// on value that must be true, or a value that must be equal.
func matches(ctx context.Context, want, got any) (bool, error) {
	c, err := condition(want)
	if err != nil {
		return false, err
	}
	if c != nil {
		return c.EvalBool(ctx, map[string]any{"value": got})
	}
	w, err1 := plainValue(want)
	g, err2 := plainValue(got)
	if err1 != nil || err2 != nil {
		return false, cmp.Or(err1, err2)
	}
	if text, ok := g.(string); ok {
		return equalText(w, text), nil
	}
	return equalNested(w, g, decimal.Zero), nil
}

// equalText compares an expected value with an output of the type text, the default for
// outputs of a workflow: a number or a boolean in the test file matches its text.
func equalText(want any, got string) bool {
	switch w := want.(type) {
	case int64, float64, decimal.Decimal:
		d, err := decimal.NewFromString(strings.TrimSpace(got))
		return err == nil && equalNested(want, d, decimal.Zero)
	case bool:
		return got == strconv.FormatBool(w)
	}
	return equalNested(want, got, decimal.Zero)
}

// condition compiles an expected output that is a condition {{ … }}; nil for a value.
func condition(want any) (*expr.Template, error) {
	s, ok := want.(string)
	if !ok || !expr.Contains(s) {
		return nil, nil
	}
	t, err := expr.Compile(s, conditionRoots)
	if err != nil {
		return nil, fmt.Errorf("condition %s: %w", strings.TrimSpace(s), err)
	}
	return t, nil
}

// plainValue turns a value of a test file or of a run into the values of records, the
// way JSON reads it: numbers, texts, booleans, lists and objects; times become texts.
func plainValue(v any) (any, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var out any
	if err := dec.Decode(&out); err != nil {
		return nil, err
	}
	return record.Normalize(out)
}
