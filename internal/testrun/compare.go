package testrun

import (
	"bytes"
	"slices"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/record"
)

// Kinds of differences of a pipeline test.
const (
	DiffValue        = "value"
	DiffMissing      = "missing record"
	DiffExtra        = "extra record"
	DiffMissingField = "missing field"
	DiffExtraField   = "extra field"
)

// Kinds of differences of a workflow test: the status of the run, an output (Field
// names it) and a step of ran or skipped (Step names it, Got is how it ended).
const (
	DiffStatus     = "status"
	DiffOutput     = "output"
	DiffNotRan     = "not ran"
	DiffNotSkipped = "not skipped"
)

// MaxDiffs is the largest number of differences kept per test; the comparison goes on
// counting beyond it.
const MaxDiffs = 1000

// maxPairs bounds the records compared pair by pair with order: any after those equal
// to one another are matched: n×n comparisons for values within a tolerance.
const maxPairs = 1000

// Diff is a difference between the expected records of a transform and those it passed
// on (ADR 0033, section 4).
type Diff struct {
	// Transform and Row are given for pipelines, Step for the path of a workflow.
	Transform string `json:"transform,omitempty"`
	// Row is the number of the record, from 1: of the expected one, or of the one passed
	// on for an extra record.
	Row  int    `json:"row,omitempty"`
	Step string `json:"step,omitempty"`
	Kind string `json:"kind"`
	// Field is the field of a difference in a value or a field, or the name of an output.
	Field string `json:"field,omitempty"`
	// Expected and Got are null where the kind has no value, e.g. Got of a missing record.
	Expected any `json:"expected"`
	Got      any `json:"got"`
}

// comparison compares the records of one transform.
type comparison struct {
	id     string
	expect model.TestData
	csv    bool
	ignore map[string]bool
	diffs  []Diff
	count  int
}

// compare returns the differences between the expected records of a transform and those
// it passed on, at most MaxDiffs, and their number.
func compare(id string, expect model.TestData, want data, got []record.Record) ([]Diff, int) {
	c := &comparison{id: id, expect: expect, csv: want.fromCSV, ignore: map[string]bool{}}
	for _, f := range expect.Ignore {
		c.ignore[f] = true
	}
	if expect.Order == model.OrderAny {
		c.anyOrder(want.records, got)
	} else {
		c.inOrder(want.records, got)
	}
	return c.diffs, c.count
}

// inOrder compares the records row by row.
func (c *comparison) inOrder(want, got []record.Record) {
	for i, w := range want {
		if i < len(got) {
			c.records(i+1, w, got[i])
		} else {
			c.add(Diff{Row: i + 1, Kind: DiffMissing, Expected: w.Map()})
		}
	}
	for i := len(want); i < len(got); i++ {
		c.add(Diff{Row: i + 1, Kind: DiffExtra, Got: got[i].Map()})
	}
}

func (c *comparison) add(d Diff) {
	c.count++
	if len(c.diffs) < MaxDiffs {
		d.Transform = c.id
		d.Expected, d.Got = record.JSONValue(d.Expected), record.JSONValue(d.Got)
		c.diffs = append(c.diffs, d)
	}
}

// anyOrder compares the records as a multiset: first those that are equal, by a key of
// their values, then the rest pair by pair (values within the tolerance); what is left
// is missing or extra.
func (c *comparison) anyOrder(want, got []record.Record) {
	types := fieldTypes(got)
	byKey := map[string][]int{}
	for j, r := range got {
		k := c.key(r, types)
		byKey[k] = append(byKey[k], j)
	}
	used := make([]bool, len(got))
	var left []int
	for i, r := range want {
		k := c.key(r, types)
		if js := byKey[k]; len(js) > 0 {
			used[js[0]], byKey[k] = true, js[1:]
			continue
		}
		left = append(left, i)
	}
	var rest []int
	for j := range got {
		if !used[j] {
			rest = append(rest, j)
		}
	}
	if len(left) <= maxPairs && len(rest) <= maxPairs {
		left, rest = c.pairs(want, got, left, rest)
	}
	for _, i := range left {
		c.add(Diff{Row: i + 1, Kind: DiffMissing, Expected: want[i].Map()})
	}
	for _, j := range rest {
		c.add(Diff{Row: j + 1, Kind: DiffExtra, Got: got[j].Map()})
	}
}

// pairs matches the expected records left with those passed on that are equal within
// the tolerance; it returns those that stay without a match.
func (c *comparison) pairs(want, got []record.Record, left, rest []int) ([]int, []int) {
	var unmatched []int
	for _, i := range left {
		k := slices.IndexFunc(rest, func(j int) bool { return c.equalRecords(want[i], got[j]) })
		if k < 0 {
			unmatched = append(unmatched, i)
			continue
		}
		rest = slices.Delete(rest, k, k+1)
	}
	return unmatched, rest
}

// key is a text that is the same for records with equal values (ignored fields left
// out); values of CSV are read in the type of the field in the records passed on.
func (c *comparison) key(r record.Record, types map[string]record.Type) string {
	var b strings.Builder
	names := r.Names()
	slices.Sort(names)
	for _, n := range names {
		if c.ignore[n] {
			continue
		}
		v, _ := r.Get(n)
		if s, ok := v.(string); ok && types[n] != record.String && types[n] != record.Unknown {
			if cv, err := convert(s, types[n]); err == nil {
				v = cv
			}
		}
		b.WriteString(n)
		b.WriteByte(0)
		b.WriteString(record.Key(v))
		b.WriteByte(0)
	}
	return b.String()
}

// fieldTypes returns the type of each field: that of its first value that is not null.
func fieldTypes(rs []record.Record) map[string]record.Type {
	types := map[string]record.Type{}
	for _, r := range rs {
		for _, f := range r.Fields() {
			if types[f.Name] == record.Unknown && f.Value != nil {
				types[f.Name] = record.TypeOf(f.Value)
			}
		}
	}
	return types
}

// records adds the differences between an expected record and one passed on.
func (c *comparison) records(row int, want, got record.Record) {
	for _, f := range want.Fields() {
		if c.ignore[f.Name] {
			continue
		}
		g, ok := got.Get(f.Name)
		switch {
		case !ok && (!c.csv || f.Value != nil): // CSV has no way to leave a field out
			c.add(Diff{Row: row, Kind: DiffMissingField, Field: f.Name, Expected: f.Value})
		case ok && !c.equal(f.Value, g):
			c.add(Diff{Row: row, Kind: DiffValue, Field: f.Name, Expected: f.Value, Got: g})
		}
	}
	for _, f := range got.Fields() {
		if _, ok := want.Get(f.Name); !ok && !c.ignore[f.Name] {
			c.add(Diff{Row: row, Kind: DiffExtraField, Field: f.Name, Got: f.Value})
		}
	}
}

// equalRecords reports whether two records have no differences.
func (c *comparison) equalRecords(want, got record.Record) bool {
	probe := &comparison{id: c.id, expect: c.expect, csv: c.csv, ignore: c.ignore}
	probe.records(0, want, got)
	return probe.count == 0
}

// equal compares an expected value with one passed on, by the type of the latter.
func (c *comparison) equal(want, got any) bool {
	if want == nil || got == nil {
		return want == got || c.csv && got == ""
	}
	if s, ok := want.(string); ok && record.TypeOf(got) != record.String {
		v, err := convert(s, record.TypeOf(got))
		if err != nil {
			return false
		}
		want = v
	}
	return equalValues(want, got, decimal.NewFromFloat(c.expect.Tolerance))
}

// equalValues compares two values of the same kind; numbers within tol.
func equalValues(want, got any, tol decimal.Decimal) bool {
	switch g := got.(type) {
	case int64, float64, decimal.Decimal:
		w, ok1 := record.ToDecimal(want)
		gd, ok2 := record.ToDecimal(g)
		return ok1 && ok2 && w.Sub(gd).Abs().LessThanOrEqual(tol)
	case time.Time:
		w, ok := want.(time.Time)
		return ok && w.Equal(g)
	case []byte:
		switch w := want.(type) {
		case []byte:
			return bytes.Equal(w, g)
		case string:
			return w == string(g)
		}
		return false
	case map[string]any:
		w, ok := want.(map[string]any)
		if !ok || len(w) != len(g) {
			return false
		}
		for k, gv := range g {
			wv, ok := w[k]
			if !ok || !equalNested(wv, gv, tol) {
				return false
			}
		}
		return true
	case []any:
		w, ok := want.([]any)
		if !ok || len(w) != len(g) {
			return false
		}
		for i := range g {
			if !equalNested(w[i], g[i], tol) {
				return false
			}
		}
		return true
	}
	return want == got
}

// equalNested compares values inside JSON values: null only equals null.
func equalNested(want, got any, tol decimal.Decimal) bool {
	if want == nil || got == nil {
		return want == got
	}
	return equalValues(want, got, tol)
}
