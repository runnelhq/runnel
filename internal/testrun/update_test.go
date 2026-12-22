package testrun

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/runnelhq/runnel/internal/model"
	"github.com/runnelhq/runnel/internal/record"
	"github.com/runnelhq/runnel/internal/vars"
	"github.com/runnelhq/runnel/internal/yamledit"
)

// sample are records with values of every kind a transform passes on.
func sample() []record.Record {
	at := time.Date(2026, 12, 15, 10, 30, 0, 500, time.UTC)
	r1 := record.Make(0)
	for _, kv := range []struct {
		k string
		v any
	}{
		{"int", int64(-42)}, {"float", 0.1}, {"decimal", decimal.RequireFromString("12345678901234567890.123456789")},
		{"small", decimal.RequireFromString("178.50")}, {"bool", true}, {"text", `Smith, "Jr."`}, {"number text", "007"},
		{"null", nil}, {"date", record.DateOf(at)}, {"time", at}, {"bytes", []byte("raw")},
		{"json", map[string]any{"list": []any{int64(1), decimal.RequireFromString("2.5"), "x", nil}}},
	} {
		r1.Set(kv.k, kv.v)
	}
	r2 := record.Make(0)
	r2.Set("int", int64(7))
	r2.Set("extra", "only here")
	return []record.Record{r1, r2}
}

// TestUpdateRoundTrip writes records as CSV, JSON and records of a test file; read
// back, they equal the records written.
func TestUpdateRoundTrip(t *testing.T) {
	got := sample()
	check := func(name string, want data, expect model.TestData) {
		t.Helper()
		if diffs, n, _ := compare("write", expect, want, got); n > 0 {
			t.Errorf("%s: %d differences: %+v", name, n, diffs)
		}
	}
	raw, err := csvData(got, false)
	if err != nil {
		t.Fatal(err)
	}
	d, err := readCSV(raw)
	if err != nil {
		t.Fatal(err)
	}
	check("csv", d, model.TestData{File: "x.csv"})

	raw, err = jsonData(got, true)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "\r\n") {
		t.Errorf("JSON without CRLF:\n%s", raw)
	}
	d, err = readJSON(raw)
	if err != nil {
		t.Fatal(err)
	}
	check("json", d, model.TestData{File: "x.json"})

	recs, err := yamlRecords(got)
	if err != nil {
		t.Fatal(err)
	}
	src := []byte("kind: Test\napiVersion: runnel/v1\npipeline: p\nexpect:\n  write:\n    records: []\n")
	out, err := yamledit.SetTestRecords("x.test.yaml", src, "write", recs)
	if err != nil {
		t.Fatal(err)
	}
	tt, err := model.ParseTest("x.test.yaml", out)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	d, err = fromValues(tt.ExpectRecords["write"].Records)
	if err != nil {
		t.Fatal(err)
	}
	check("records", d, tt.ExpectRecords["write"])
}

// TestUpdateRejected: a test that did not get to the comparison writes nothing, and
// nothing is written outside the project folder.
func TestUpdateRejected(t *testing.T) {
	dir := project(t, nil)
	tt, err := model.ParseTest("t.test.yaml", []byte(header+"expect:\n  write:\n    records: []\n"))
	if err != nil {
		t.Fatal(err)
	}
	for _, res := range []Result{{Status: Error}, {Status: Failed}} {
		if _, err := Update(tt, res, dir, filepath.Join(dir, "t.test.yaml")); err == nil || !strings.Contains(err.Error(), "did not get to the comparison") {
			t.Errorf("%s: error %v", res.Status, err)
		}
	}

	res := Result{Status: Failed, caught: &catcher{records: map[string][]record.Record{"write": sample()}}, changed: []string{"write"}}
	outside := filepath.Join(filepath.Dir(dir), "t.test.yaml")
	if _, err := Update(tt, res, dir, outside); err == nil || !strings.Contains(err.Error(), "is not in the project folder") {
		t.Errorf("test file outside: error %v", err)
	}
	if err := writeProjectFile(dir, "../outside.csv", []byte("x")); err == nil {
		t.Error("a path outside the project was written")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(dir), "outside.csv")); !os.IsNotExist(err) {
		t.Errorf("outside.csv: %v", err)
	}

	target := t.TempDir()
	if err := os.Symlink(target, filepath.Join(dir, "link")); err != nil {
		t.Skipf("no symbolic links: %v", err)
	}
	if err := writeProjectFile(dir, "link/x.csv", []byte("x")); err == nil {
		t.Error("a file was written through a link out of the project")
	}
	if entries, _ := os.ReadDir(target); len(entries) > 0 {
		t.Errorf("written outside the project: %v", entries)
	}
}

// TestUpdateMasked: values of secrets stay masked in what --update writes.
func TestUpdateMasked(t *testing.T) {
	dir := project(t, map[string]string{"tests/large.csv": "nr\n1\n"})
	tt, err := model.ParseTest("t.test.yaml", []byte(header+"expect:\n  write:\n    file: tests/large.csv\n"))
	if err != nil {
		t.Fatal(err)
	}
	r := record.Make(1)
	r.Set("token", "Bearer s3cr3t-value")
	mask := &vars.Mask{}
	mask.Add("s3cr3t-value")
	res := Result{Status: Failed, caught: &catcher{records: map[string][]record.Record{"write": {r}}}, mask: mask, changed: []string{"write"}}
	updated, err := Update(tt, res, dir, filepath.Join(dir, "t.test.yaml"))
	if err != nil || len(updated) != 1 || updated[0].File != "tests/large.csv" {
		t.Fatalf("updated %v, error %v", updated, err)
	}
	got, _ := os.ReadFile(filepath.Join(dir, "tests", "large.csv"))
	if strings.Contains(string(got), "s3cr3t") {
		t.Errorf("the secret was written: %q", got)
	}
}

// TestRowsMasked: values of secrets stay masked in the rows for the editor (E46b).
func TestRowsMasked(t *testing.T) {
	tt, err := model.ParseTest("t.test.yaml", []byte(header+"expect:\n  write:\n    records:\n      - { token: x }\n"))
	if err != nil {
		t.Fatal(err)
	}
	r := record.Make(1)
	r.Set("token", "Bearer s3cr3t-value")
	mask := &vars.Mask{}
	mask.Add("s3cr3t-value")
	want := map[string]data{"write": {records: []record.Record{rec("token", "x")}}}
	res := compareAll(tt, want, &catcher{records: map[string][]record.Record{"write": {r}}}, mask)
	if len(res.Records) != 1 || len(res.Records[0].Rows) != 1 {
		t.Fatalf("records %+v", res.Records)
	}
	if got := fmt.Sprint(res.Records[0].Rows[0].Got); strings.Contains(got, "s3cr3t") || !strings.Contains(got, "Bearer") {
		t.Errorf("row %s", got)
	}
}

// A record whose only field is empty is not lost in a CSV file.
func TestUpdateSingleEmptyField(t *testing.T) {
	var got []record.Record
	for _, v := range []any{"a", nil, "b", nil} {
		got = append(got, record.New(record.Field{Name: "v", Value: v}))
	}
	for _, crlf := range []bool{false, true} {
		raw, err := csvData(got, crlf)
		if err != nil {
			t.Fatal(err)
		}
		d, err := readCSV(raw)
		if err != nil {
			t.Fatal(err)
		}
		if diffs, n, _ := compare("write", model.TestData{File: "x.csv"}, d, got); n > 0 {
			t.Errorf("crlf %v: %+v\n%q", crlf, diffs, raw)
		}
	}
}

// Whole numbers in JSON of a test file keep all digits.
func TestConvertJSONLongNumber(t *testing.T) {
	v, err := convert(`{"id": 9007199254740993}`, record.JSON)
	if err != nil || v.(map[string]any)["id"] != int64(9007199254740993) {
		t.Errorf("%v %v", v, err)
	}
	if _, err := convert(`{} x`, record.JSON); err == nil {
		t.Error("text after the value accepted")
	}
}
