package format

import (
	"fmt"
	"testing"

	"github.com/shopspring/decimal"

	"github.com/runnelhq/runnel/internal/record"
)

// A number in another notation is an error, not a value ten or a hundred times as large.
func TestParseGrouping(t *testing.T) {
	for _, c := range []struct {
		typ                 record.Type
		pattern, text, want string // want "": an error
	}{
		{record.Decimal, "#.##0,00", "1.234,56", "1234.56"},
		{record.Decimal, "#.##0,00", "-1.234.567,8", "-1234567.8"},
		{record.Decimal, "#.##0,00", " 1234,5 ", "1234.5"},
		{record.Decimal, "#.##0,00", "+12", "12"},
		{record.Decimal, "#.##0,00", "1234.56", ""},
		{record.Decimal, "#.##0,00", "12.5", ""},
		{record.Decimal, "#.##0,00", "1234.567", ""},
		{record.Decimal, "#.##0,00", "1,234.56", ""},
		{record.Decimal, "#.##0,00", ".123", ""},
		{record.Decimal, "0,00", "1.234", ""},
		{record.Decimal, "0,00", "1.234,56", ""},
		{record.Float, "0,00", "12.5", ""},
		{record.Decimal, "0,00", "1234,56", "1234.56"},
		{record.Decimal, "0,00", "-12", "-12"},
		{record.Decimal, "# ##0,00", "1 234.56", ""},
		{record.Int, "#.##0", "1.234", "1234"},
		{record.Decimal, "0.00", "12.5", "12.5"},
		{record.Decimal, "#,##0.00", "1,234.56", "1234.56"},
		{record.Decimal, "#,##0.00", "12,50", ""},
		{record.Decimal, "# ##0,00", "1 234,56", "1234.56"},
		{record.Decimal, "#'##0.00", "1'234.56", "1234.56"},
		{record.Float, "#,##0.00", "1,5", ""},
		{record.Float, "#,##0.00", "1,500.25", "1500.25"},
		{record.Int, "#.##0", "1.500", "1500"},
		{record.Int, "#.##0", "1.5", ""},
	} {
		codec, err := New(c.typ, c.pattern)
		if err != nil {
			t.Fatal(err)
		}
		v, err := codec.Parse(c.text)
		if c.want == "" {
			if err == nil {
				t.Errorf("%s %q: %v, want an error", c.pattern, c.text, v)
			}
		} else if err != nil || fmt.Sprint(v) != c.want {
			t.Errorf("%s %q: %v, %v, want %s", c.pattern, c.text, v, err, c.want)
		}
	}
}

// Whole numbers in JSON keep all digits, and numbers in objects stay numbers.
func TestJSONNumbers(t *testing.T) {
	codec, err := New(record.JSON, "")
	if err != nil {
		t.Fatal(err)
	}
	const text = `{"id":9007199254740993,"list":[1.5]}`
	v, err := codec.Parse(text)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := codec.Format(v); err != nil || got != text {
		t.Errorf("%s, %v", got, err)
	}
	if got, err := codec.Format(map[string]any{"price": decimal.RequireFromString("19.99")}); err != nil || got != `{"price":19.99}` {
		t.Errorf("%s, %v", got, err)
	}
	for _, s := range []string{`{} x`, `{}{}`, `{`, `1e999`} {
		if v, err := codec.Parse(s); err == nil {
			t.Errorf("%q: %v, want an error", s, v)
		}
	}
}
