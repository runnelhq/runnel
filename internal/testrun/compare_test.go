package testrun

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/record"
)

func rec(kv ...any) record.Record {
	r := record.Make(len(kv) / 2)
	for i := 0; i < len(kv); i += 2 {
		r.Set(kv[i].(string), kv[i+1])
	}
	return r
}

func TestCompare(t *testing.T) {
	day := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	got := []record.Record{
		rec("n", int64(1), "amount", decimal.RequireFromString("9.95"), "at", day, "ok", true, "tags", []any{"a", int64(2)}),
		rec("n", int64(2), "amount", decimal.RequireFromString("5"), "at", day, "ok", false, "tags", nil),
	}
	csvWant, err := readCSV([]byte("n,amount,at,ok,tags\n1,9.95,2026-12-01T11:00:00+01:00,true,\"[\"\"a\"\",2]\"\n2,5.00,2026-12-01T10:00:00Z,false,\n"))
	if err != nil {
		t.Fatal(err)
	}
	if diffs, n, _ := compare("w", model.TestData{}, csvWant, got); n != 0 {
		t.Errorf("CSV: %d differences %+v", n, diffs)
	}
	jsonWant, err := readJSON([]byte(`[{"n":1,"amount":9.95,"at":"2026-12-01T10:00:00Z","ok":true,"tags":["a",2]},{"n":2,"amount":5,"at":"2026-12-01T10:00:00Z","ok":false,"tags":null}]`))
	if err != nil {
		t.Fatal(err)
	}
	if diffs, n, _ := compare("w", model.TestData{}, jsonWant, got); n != 0 {
		t.Errorf("JSON: %d differences %+v", n, diffs)
	}
}

func TestCompareDiffs(t *testing.T) {
	got := []record.Record{rec("n", int64(1), "x", "a", "extra", int64(1)), rec("n", int64(2), "x", "b")}
	want := data{records: []record.Record{rec("n", int64(1), "x", "A"), rec("n", int64(2), "x", "b", "y", nil), rec("n", int64(3))}}
	diffs, n, _ := compare("w", model.TestData{}, want, got)
	wantDiffs := []string{
		"1 value x A a", "1 extra field extra <nil> 1", "2 missing field y <nil> <nil>", "3 missing record  map[n:3] <nil>",
	}
	if n != len(wantDiffs) {
		t.Fatalf("%d differences %+v", n, diffs)
	}
	for i, d := range diffs {
		if s := fmt.Sprintf("%d %s %s %v %v", d.Row, d.Kind, d.Field, d.Expected, d.Got); s != wantDiffs[i] {
			t.Errorf("difference %d: %s, want %s", i, s, wantDiffs[i])
		}
	}
}

func TestCompareAnyOrder(t *testing.T) {
	got := []record.Record{rec("n", int64(1), "v", 1.0), rec("n", int64(2), "v", 2.0), rec("n", int64(2), "v", 2.0)}
	want := data{records: []record.Record{rec("n", int64(2), "v", 2.004), rec("n", int64(1), "v", 1.0), rec("n", int64(3), "v", 3.0)}}
	diffs, n, _ := compare("w", model.TestData{Order: model.OrderAny, Tolerance: 0.01}, want, got)
	if n != 2 || diffs[0].Kind != DiffMissing || diffs[0].Row != 3 || diffs[1].Kind != DiffExtra {
		t.Fatalf("%d differences %+v", n, diffs)
	}
	if _, n, _ := compare("w", model.TestData{Order: model.OrderAny}, want, got); n != 4 {
		t.Errorf("without tolerance %d differences, want 4", n)
	}
	if _, n, _ := compare("w", model.TestData{Ignore: []string{"v"}}, data{records: want.records[:2]}, got[1:]); n != 1 {
		t.Errorf("with ignore: %d differences, want 1 (n differs in row 2)", n)
	}
}

func TestCompareLimit(t *testing.T) {
	var got []record.Record
	for i := range MaxDiffs + 10 {
		got = append(got, rec("n", int64(i)))
	}
	diffs, n, _ := compare("w", model.TestData{}, data{}, got)
	if n != MaxDiffs+10 || len(diffs) != MaxDiffs {
		t.Errorf("%d differences kept of %d", len(diffs), n)
	}
}

func TestConvert(t *testing.T) {
	s := record.Schema{Fields: []record.FieldDef{{Name: "n", Type: record.Int}, {Name: "d", Type: record.DateType}, {Name: "j", Type: record.JSON}, {Name: "b", Type: record.Binary}}}
	out, err := toSchema(data{records: []record.Record{rec("d", "2026-12-01", "n", "7", "j", `{"a":1}`, "b", "xy")}}, s)
	if err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprintf("%v", out[0].Fields()); got != "[{n 7} {d 2026-12-01} {j map[a:1]} {b [120 121]}]" {
		t.Errorf("record %s", got)
	}
	open := record.Schema{Open: true, Fields: []record.FieldDef{{Name: "n", Type: record.Int}}}
	if out, err := toSchema(data{records: []record.Record{rec("x", "1")}}, open); err != nil || out[0].Len() != 2 {
		t.Errorf("open schema: %v %v", out, err)
	}
	for _, c := range []struct {
		r    record.Record
		want string
	}{
		{rec("n", "x"), "record 1, field n"},
		{rec("j", "{"), "expected JSON"},
		{rec("j", int64(1)), "expected a list or an object"},
		{rec("b", int64(1)), "expected a text for binary data"},
	} {
		if _, err := toSchema(data{records: []record.Record{c.r}}, s); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v: error %v, want %q", c.r, err, c.want)
		}
	}
}

func TestReadData(t *testing.T) {
	d, err := readCSV(append(append([]byte{}, bom...), "a,b\n1,\n"...))
	if err != nil || len(d.records) != 1 || !d.fromCSV {
		t.Fatalf("%+v %v", d, err)
	}
	if v, _ := d.records[0].Get("b"); v != nil {
		t.Errorf("an empty cell is %v, want null", v)
	}
	if d, err := readCSV(nil); err != nil || len(d.records) != 0 {
		t.Errorf("empty file: %+v %v", d, err)
	}
	for _, c := range []struct {
		name, text, want string
		read             func([]byte) (data, error)
	}{
		{"duplicate column", "a,a\n", `column "a" appears twice`, readCSV},
		{"short row", "a,b\n1\n", "wrong number of fields", readCSV},
		{"no list", `{"a":1}`, "expected a JSON list of objects", readJSON},
		{"nested object", `[{"a":{"b":1}},[1]]`, "expected a JSON list of objects", readJSON},
	} {
		if _, err := c.read([]byte(c.text)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want %q", c.name, err, c.want)
		}
	}
}

func TestReadProjectFile(t *testing.T) {
	dir := t.TempDir()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.csv"), []byte("a\n1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	big, err := os.Create(filepath.Join(dir, "big.csv"))
	if err != nil {
		t.Fatal(err)
	}
	if err := big.Truncate(MaxDataSize + 1); err != nil {
		t.Fatal(err)
	}
	_ = big.Close()
	if _, err := readProjectFile(dir, "big.csv"); err == nil || !strings.Contains(err.Error(), "larger than 64 MiB") {
		t.Errorf("large file: %v", err)
	}
	if _, err := readProjectFile(dir, "none.csv"); err == nil || strings.Contains(err.Error(), dir) {
		t.Errorf("missing file: %v (must not name the folder)", err)
	}
	if runtime.GOOS == "windows" {
		return // links need rights there
	}
	if err := os.Symlink(filepath.Join(outside, "secret.csv"), filepath.Join(dir, "link.csv")); err != nil {
		t.Fatal(err)
	}
	if _, err := readProjectFile(dir, "link.csv"); err == nil {
		t.Error("a link out of the project folder was followed")
	}
}

func BenchmarkCompare(b *testing.B) {
	const n = 10_000
	got := make([]record.Record, n)
	same := data{records: make([]record.Record, n), fromCSV: true}
	reversed := data{records: make([]record.Record, n), fromCSV: true}
	for i := range n {
		got[i] = rec("id", int64(i), "name", fmt.Sprintf("name %d", i), "amount", decimal.NewFromFloat(float64(i)/4))
		same.records[i] = rec("id", fmt.Sprint(i), "name", fmt.Sprintf("name %d", i), "amount", fmt.Sprint(float64(i)/4))
		reversed.records[n-1-i] = same.records[i]
	}
	// Equal records: the order as expected, or reversed with order: any.
	for _, c := range []struct {
		order string
		want  data
	}{{model.OrderExact, same}, {model.OrderAny, reversed}} {
		b.Run(c.order, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if _, n, _ := compare("w", model.TestData{Order: c.order}, c.want, got); n != 0 {
					b.Fatalf("%d differences", n)
				}
			}
		})
	}
}

// FuzzReadData: test data of any content are read or rejected, never with a panic, and
// compared with themselves without differences.
func FuzzReadData(f *testing.F) {
	f.Add([]byte("a,b\n1,2\n"), false)
	f.Add([]byte(`[{"a":1,"b":[1,{"c":null}]}]`), true)
	f.Fuzz(func(t *testing.T, raw []byte, asJSON bool) {
		read := readCSV
		if asJSON {
			read = readJSON
		}
		d, err := read(raw)
		if err != nil {
			return
		}
		if _, n, _ := compare("w", model.TestData{Order: model.OrderAny}, d, d.records); n != 0 {
			t.Errorf("%d differences of data with themselves", n)
		}
	})
}

// marks returns the marks of the rows with the fields that differ, e.g. "diff:x".
func marks(rows []Row) string {
	var out []string
	for _, r := range rows {
		s := r.Mark
		if len(r.Fields) > 0 {
			s += ":" + strings.Join(r.Fields, "+")
		}
		out = append(out, s)
	}
	return strings.Join(out, " ")
}

// The rows of Records pair each expected record with the one it was compared with (E46b).
func TestCompareRows(t *testing.T) {
	got := []record.Record{rec("n", int64(1), "x", "a", "extra", int64(1)), rec("n", int64(2), "x", "b")}
	want := data{records: []record.Record{rec("n", int64(1), "x", "A"), rec("n", int64(2), "x", "b", "y", nil), rec("n", int64(3))}}
	_, _, recs := compare("w", model.TestData{}, want, got)
	if m := marks(recs.Rows); m != "diff:x+extra diff:y missing" {
		t.Errorf("exact: %s", m)
	}
	if recs.Order != model.OrderExact || recs.Expected != 3 || recs.Got != 2 || strings.Join(recs.Fields, ",") != "n,x,extra,y" {
		t.Errorf("exact: %+v", recs)
	}
	if r := recs.Rows[2]; r.Expected["n"] != int64(3) || r.Got != nil {
		t.Errorf("missing row %+v", r)
	}

	// Any order: equal records and those within the tolerance are the same, in the order
	// of the expected ones; the rest is missing or extra.
	got = []record.Record{rec("n", int64(1), "v", 1.0), rec("n", int64(2), "v", 2.0), rec("n", int64(2), "v", 2.0)}
	want = data{records: []record.Record{rec("n", int64(2), "v", 2.004), rec("n", int64(1), "v", 1.0), rec("n", int64(3), "v", 3.0)}}
	_, _, recs = compare("w", model.TestData{Order: model.OrderAny, Tolerance: 0.01}, want, got)
	if m := marks(recs.Rows); m != "same same missing extra" || recs.Rows[0].Got["v"] != 2.0 || recs.Rows[3].Expected != nil {
		t.Errorf("any order: %s %+v", m, recs.Rows)
	}

	// At most MaxRows rows, More counts the rest.
	got = nil
	for i := range MaxRows + 3 {
		got = append(got, rec("n", int64(i)))
	}
	_, _, recs = compare("w", model.TestData{}, data{records: got}, got)
	if len(recs.Rows) != MaxRows || recs.More != 3 || recs.Rows[0].Mark != RowSame {
		t.Errorf("%d rows, %d more", len(recs.Rows), recs.More)
	}
}

// An empty cell of a CSV file is the same as an empty text, no value and a missing field,
// also with more records than are compared pair by pair.
func TestCompareAnyOrderEmptyCSV(t *testing.T) {
	const n = 3 * (maxPairs + 100)
	var csv strings.Builder
	csv.WriteString("n,note\n")
	var got []record.Record
	for i := range n {
		fmt.Fprintf(&csv, "%d,\n", i)
		r := rec("n", int64(n-1-i))
		switch i % 3 {
		case 0:
			r.Set("note", "")
		case 1:
			r.Set("note", nil)
		}
		got = append(got, r)
	}
	want, err := readCSV([]byte(csv.String()))
	if err != nil {
		t.Fatal(err)
	}
	if diffs, n, _ := compare("w", model.TestData{Order: model.OrderAny}, want, got); n != 0 {
		t.Errorf("%d differences, first %+v", n, diffs[0])
	}
	got[0].Set("other", "") // a field that is not expected stays a difference
	if _, n, _ := compare("w", model.TestData{Order: model.OrderAny}, want, got); n == 0 {
		t.Error("the additional field is not reported")
	}
}
