package expr

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

func BenchmarkFormat(b *testing.B) {
	for name, v := range map[string]any{"int": 1234567, "int64": int64(1234567), "bool": true} {
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				_ = Format(v)
			}
		})
	}
}

// Patterns are kept, but not without limit, and an invalid one fails each time.
func TestDatePatternsKept(t *testing.T) {
	day := time.Date(2026, 12, 24, 0, 0, 0, 0, time.Local)
	for i := range 3 * maxDatePatterns {
		text := fmt.Sprintf("n%d", i)
		if got, err := FormatDate(day, "yyyy '"+text+"'"); err != nil || got != "2026 "+text {
			t.Fatalf("%q, %v", got, err)
		}
	}
	if n := len(compiledDates.byPattern); n > maxDatePatterns {
		t.Errorf("%d patterns kept", n)
	}
	for range 2 {
		if _, err := FormatDate(day, "yyyy x"); err == nil {
			t.Error("FormatDate accepted an unknown letter")
		}
		if _, err := ParseDate("2026 1", "yyyy '1'"); err == nil || !strings.Contains(err.Error(), "cannot be read back") {
			t.Errorf("ParseDate: %v", err)
		}
		if got, err := FormatDate(day, "yyyy '1'"); err != nil || got != "2026 1" {
			t.Errorf("%q, %v", got, err)
		}
	}
}

// Whole numbers and true/false are written as fmt does.
func TestFormatScalars(t *testing.T) {
	for _, v := range []any{0, -7, math.MinInt, int64(math.MinInt64), int64(math.MaxInt64), int8(-8), uint64(math.MaxUint64), true, false} {
		if got := Format(v); got != fmt.Sprint(v) {
			t.Errorf("%T: %q, want %v", v, got, v)
		}
	}
}

// Exact numbers in objects and lists stay numbers.
func TestFormatNestedDecimal(t *testing.T) {
	if got := Format(map[string]any{"price": decimal.RequireFromString("19.99")}); got != `{"price":19.99}` {
		t.Error(got)
	}
}
