package state

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/runnelhq/runnel/internal/record"
)

func put(t *testing.T, dir, environment, key string, value any) {
	t.Helper()
	v, err := NewValue(environment, key, value, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := Put(t.Context(), dir, []Value{v}); err != nil {
		t.Fatal(err)
	}
}

// Every kind of value survives an export and import without loss.
func TestExportImport(t *testing.T) {
	from, to := t.TempDir(), t.TempDir()
	at := time.Date(2026, 12, 1, 8, 30, 0, 123456700, time.FixedZone("", 3600))
	for key, v := range map[string]any{
		"text": "Müller & \"Co\" <x>\n", "empty": "", "digits": "007", "int": int64(9007199254740993), "decimal": decimal.RequireFromString("12345678901234567890.10"),
		"float": 1e21, "bool": true, "date": record.DateOf(at), "datetime": at,
		"json": map[string]any{"ids": []any{int64(9007199254740993), decimal.RequireFromString("1.10")}, "name": "x"},
	} {
		put(t, from, "prod", key, v)
	}
	put(t, from, "", "text", "other")
	store(t, from, "run-1", "by-run", 1)

	values, err := List(t.Context(), from, nil)
	if err != nil || len(values) != 12 || values[0].Environment != "" {
		t.Fatalf("%v, %v", values, err)
	}
	if v, ok, err := Lookup(t.Context(), from, "prod", "by-run"); !ok || err != nil || v.RunID != "run-1" || v.Path != "workflows/a.workflow.yaml" || v.Text() != "1" {
		t.Errorf("by-run: %+v %v %v", v, ok, err)
	}
	var file bytes.Buffer
	if err := Export(&file, values); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(file.String(), "run-1") {
		t.Error("the export names runs")
	}
	imported, err := Import(&file)
	if err != nil {
		t.Fatal(err)
	}
	if err := Put(t.Context(), to, imported); err != nil {
		t.Fatal(err)
	}
	got, err := List(t.Context(), to, nil)
	if err != nil || len(got) != len(values) {
		t.Fatalf("%v, %v", got, err)
	}
	for i, v := range values {
		if g := got[i]; g.Environment != v.Environment || g.Key != v.Key || g.Type != v.Type || g.Text() != v.Text() || !g.Updated.Equal(v.Updated) || g.RunID != "" {
			t.Errorf("got %+v (%s), want %+v (%s)", g, g.Value, v, v.Value)
		}
	}
}

func TestImportRejects(t *testing.T) {
	value := func(s string) string {
		return `{"version":1,"values":[{"environment":"prod","updated":"2026-12-01T00:00:00Z",` + s + `}]}`
	}
	for text, want := range map[string]string{
		`x`:                        "not a file of",
		`{"values":[]}`:            "version is missing",
		`{"version":2,"other":1}`:  "newer runnel",
		`{"version":1,"other":[]}`: "unknown field",
		value(`"key":"a b","type":"string","value":"x"`):                                                    "invalid key",
		value(`"key":"k","type":"string"`):                                                                  "no value",
		value(`"key":"k","type":"json","value":null`):                                                       "no value",
		value(`"key":"k","type":"string","value":5`):                                                        "text in quotes",
		value(`"key":"k","type":"int","value":1.5`):                                                         "cannot be read",
		value(`"key":"k","type":"date","value":"1.12.2026"`):                                                "cannot be read",
		value(`"key":"k","type":"json","value":5`):                                                          "not of type json",
		value(`"key":"k","type":"blob","value":"x"`):                                                        "unknown type",
		value(`"key":"k","type":"decimal","value":1e999999999`):                                             "exceeds MaxDecodeExponent",
		value(`"key":"k","type":"string","value":"` + strings.Repeat("x", MaxValueBytes+1) + `"`):           "more than 65536",
		`{"version":1,"values":[{"key":"k","type":"int","value":1}]}`:                                       "updated is missing",
		`{"version":1,"values":[{"key":"k","type":"int","value":1,"updated":"9999-12-31T23:30:00-01:00"}]}`: "out of range",
		`{"version":1,"values":[{"key":"k","type":"int","value":1,"updated":"2026-12-01T00:00:00Z"},{"key":"k","type":"int","value":2,"updated":"2026-12-01T00:00:00Z"}]}`: "twice",
	} {
		if _, err := Import(strings.NewReader(text)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%.120s: %v, want %q", text, err, want)
		}
	}
	if _, err := Import(strings.NewReader(strings.Repeat(" ", MaxExportBytes+1))); err == nil || !strings.Contains(err.Error(), "larger than 64 MB") {
		t.Error(err)
	}
}

// A change by hand counts as one of somebody else for a run that has read the key.
func TestChangedByHand(t *testing.T) {
	for name, c := range map[string]struct {
		change func(dir string)
		want   string
	}{
		"set":    {func(dir string) { put(t, dir, "prod", "k", 5) }, `"k" was changed by hand after this run had read it`},
		"delete": {func(dir string) { _, _ = Delete(t.Context(), dir, "prod", "k") }, `"k" was deleted after this run had read it`},
		"again":  {func(dir string) { put(t, dir, "prod", "k", 1) }, `"k" was changed by hand after this run had read it`},
		"other":  {func(dir string) { put(t, dir, "dev", "k", 5) }, ""},
	} {
		dir := t.TempDir()
		store(t, dir, "first", "k", 1)
		s := run(dir, "second")
		get(t, s, "k")
		if err := s.Set(t.Context(), "k", 2); err != nil {
			t.Fatal(err)
		}
		c.change(dir)
		err := s.Finish(t.Context(), noLog)
		if (err == nil) != (c.want == "") || err != nil && !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
	}
}

func TestManageLimits(t *testing.T) {
	dir := t.TempDir()
	if values, err := List(t.Context(), dir, nil); err != nil || values == nil || len(values) != 0 {
		t.Errorf("without a file: %v %v", values, err)
	}
	if ok, err := Delete(t.Context(), dir, "prod", "k"); ok || err != nil {
		t.Errorf("delete without a file: %v %v", ok, err)
	}
	many := make([]Value, MaxKeys+1)
	for i := range many {
		many[i] = Value{Environment: "prod", Key: fmt.Sprint("k", i), Type: typeInt, Value: json.RawMessage("1"), Updated: time.Now()}
	}
	if err := Put(t.Context(), dir, many); err == nil || !strings.Contains(err.Error(), "more than 10000 keys") {
		t.Error(err)
	}
	if values, _ := List(t.Context(), dir, nil); len(values) != 0 {
		t.Errorf("%d values stored", len(values))
	}
}

func FuzzImport(f *testing.F) {
	f.Add([]byte(`{"version":1,"values":[{"environment":"prod","key":"a","type":"datetime","value":"2026-12-01T00:00:00Z","updated":"2026-12-01T00:00:00Z"}]}`))
	f.Add([]byte(`{"version":1,"values":[{"environment":"","key":"a","type":"json","value":{"a":[1,1.5e3,null]},"updated":"2026-12-01T00:00:00+01:00"}]}`))
	f.Add([]byte(`{"version":1,"values":[{"environment":"x","key":"a","type":"decimal","value":"1e9","updated":"2026-12-01T00:00:00Z"}]}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		values, err := Import(bytes.NewReader(data))
		if err != nil {
			return
		}
		// What was accepted comes back the same after another export.
		var b bytes.Buffer
		if err := Export(&b, values); err != nil {
			t.Fatal(err)
		}
		again, err := Import(&b)
		if err != nil || len(again) != len(values) {
			t.Fatalf("%q: %v", data, err)
		}
		for i, v := range values {
			if a := again[i]; a.Key != v.Key || a.Type != v.Type || a.Text() != v.Text() || !a.Updated.Equal(v.Updated) {
				t.Fatalf("%q: %+v, then %+v", data, v, a)
			}
		}
	})
}
