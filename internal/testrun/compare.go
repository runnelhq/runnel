package testrun

import (
	"bytes"
	"cmp"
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

// MaxRows is the largest number of rows kept per transform for the editor (Records);
// the comparison goes on beyond it.
const MaxRows = 500

// Marks of the rows of Records.
const (
	RowSame    = "same"
	RowDiff    = "diff"
	RowMissing = "missing"
	RowExtra   = "extra"
)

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

// Records are the expected records of a transform and those it passed on, row by row,
// for the editor (E46b): at most MaxRows rows, More counts the rest.
type Records struct {
	Transform string `json:"transform"`
	// Order is how the records were compared: exact or any.
	Order string `json:"order"`
	// Fields are the names of the fields of all rows, in the order they appear.
	Fields []string `json:"fields"`
	// Expected and Got count the records.
	Expected int   `json:"expected"`
	Got      int   `json:"got"`
	Rows     []Row `json:"rows"`
	More     int   `json:"more,omitempty"`
}

// Row is an expected record and the one passed on that it was compared with.
type Row struct {
	// Mark is RowSame, RowDiff (Fields differ), RowMissing (only Expected) or RowExtra
	// (only Got).
	Mark     string         `json:"mark"`
	Expected map[string]any `json:"expected,omitempty"`
	Got      map[string]any `json:"got,omitempty"`
	// Fields are the fields that differ.
	Fields []string `json:"fields,omitempty"`
}

// comparison compares the records of one transform.
type comparison struct {
	id     string
	expect model.TestData
	csv    bool
	ignore map[string]bool
	// columns are the fields of the expected records, for key.
	columns map[string]bool
	diffs   []Diff
	count   int
	// rows and more are the rows for Records; differs the fields of the pair compared.
	rows    []Row
	more    int
	differs []string
}

// row keeps a row for Records.
func (c *comparison) row(mark string, want, got record.Record, fields []string) {
	if len(c.rows) >= MaxRows {
		c.more++
		return
	}
	r := Row{Mark: mark, Fields: fields}
	if want.Len() > 0 || mark == RowMissing {
		r.Expected = want.Map()
	}
	if got.Len() > 0 || mark == RowExtra {
		r.Got = got.Map()
	}
	c.rows = append(c.rows, r)
}

// pair compares an expected record with one passed on and keeps the row.
func (c *comparison) pair(row int, want, got record.Record) {
	c.differs = nil
	c.records(row, want, got)
	mark := RowSame
	if len(c.differs) > 0 {
		mark = RowDiff
	}
	c.row(mark, want, got, c.differs)
}

// compare returns the differences between the expected records of a transform and those
// it passed on, at most MaxDiffs, their number and the rows for Records.
func compare(id string, expect model.TestData, want data, got []record.Record) ([]Diff, int, Records) {
	c := &comparison{id: id, expect: expect, csv: want.fromCSV, ignore: map[string]bool{}}
	for _, f := range expect.Ignore {
		c.ignore[f] = true
	}
	recs := Records{Transform: id, Order: cmp.Or(expect.Order, model.OrderExact), Expected: len(want.records), Got: len(got)}
	if expect.Order == model.OrderAny {
		c.anyOrder(want.records, got)
	} else {
		c.inOrder(want.records, got)
	}
	recs.Rows, recs.More, recs.Fields = c.rows, c.more, rowFields(want.records, got)
	return c.diffs, c.count, recs
}

// rowFields returns the names of the fields of the records, in the order they appear:
// first of those passed on (in the order of the pipeline), then of the expected ones
// (records of a test file come in the order of their names).
func rowFields(want, got []record.Record) []string {
	names := []string{}
	seen := map[string]bool{}
	add := func(rs []record.Record) {
		for _, r := range rs[:min(len(rs), MaxRows)] {
			for _, n := range r.Names() {
				if !seen[n] {
					seen[n] = true
					names = append(names, n)
				}
			}
		}
	}
	add(got)
	add(want)
	return names
}

// inOrder compares the records row by row.
func (c *comparison) inOrder(want, got []record.Record) {
	for i, w := range want {
		if i < len(got) {
			c.pair(i+1, w, got[i])
		} else {
			c.add(Diff{Row: i + 1, Kind: DiffMissing, Expected: w.Map()})
			c.row(RowMissing, w, record.Record{}, nil)
		}
	}
	for i := len(want); i < len(got); i++ {
		c.add(Diff{Row: i + 1, Kind: DiffExtra, Got: got[i].Map()})
		c.row(RowExtra, record.Record{}, got[i], nil)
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
	c.columns = map[string]bool{}
	for _, r := range want {
		for _, n := range r.Names() {
			c.columns[n] = true
		}
	}
	byKey := map[string][]int{}
	for j, r := range got {
		k := c.key(r, types)
		byKey[k] = append(byKey[k], j)
	}
	used := make([]bool, len(got))
	match := make([]int, len(want)) // the record passed on of each expected one, or -1
	var left []int
	for i, r := range want {
		k := c.key(r, types)
		if js := byKey[k]; len(js) > 0 {
			used[js[0]], match[i], byKey[k] = true, js[0], js[1:]
			continue
		}
		match[i] = -1
		left = append(left, i)
	}
	var rest []int
	for j := range got {
		if !used[j] {
			rest = append(rest, j)
		}
	}
	if len(left) <= maxPairs && len(rest) <= maxPairs {
		left, rest = c.pairs(want, got, left, rest, match)
	}
	for i, j := range match {
		if j >= 0 {
			c.row(RowSame, want[i], got[j], nil)
		} else {
			c.row(RowMissing, want[i], record.Record{}, nil)
		}
	}
	for _, i := range left {
		c.add(Diff{Row: i + 1, Kind: DiffMissing, Expected: want[i].Map()})
	}
	for _, j := range rest {
		c.add(Diff{Row: j + 1, Kind: DiffExtra, Got: got[j].Map()})
		c.row(RowExtra, record.Record{}, got[j], nil)
	}
}

// pairs matches the expected records left with those passed on that are equal within
// the tolerance and notes them in match; it returns those that stay without a match.
func (c *comparison) pairs(want, got []record.Record, left, rest, match []int) ([]int, []int) {
	var unmatched []int
	for _, i := range left {
		k := slices.IndexFunc(rest, func(j int) bool { return c.equalRecords(want[i], got[j]) })
		if k < 0 {
			unmatched = append(unmatched, i)
			continue
		}
		match[i] = rest[k]
		rest = slices.Delete(rest, k, k+1)
	}
	return unmatched, rest
}

// key is a text that is the same for records with equal values (ignored fields left
// out); values of CSV are read in the type of the field in the records passed on, and an
// empty text there is the same as no value or a missing field.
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
		if c.csv && (v == nil || v == "") && c.columns[n] {
			continue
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
			c.differs = append(c.differs, f.Name)
		case ok && !c.equal(f.Value, g):
			c.add(Diff{Row: row, Kind: DiffValue, Field: f.Name, Expected: f.Value, Got: g})
			c.differs = append(c.differs, f.Name)
		}
	}
	for _, f := range got.Fields() {
		if _, ok := want.Get(f.Name); !ok && !c.ignore[f.Name] {
			c.add(Diff{Row: row, Kind: DiffExtraField, Field: f.Name, Got: f.Value})
			c.differs = append(c.differs, f.Name)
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
