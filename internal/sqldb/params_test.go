package sqldb

import (
	"database/sql"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/runnelhq/runnel/internal/record"
)

func TestPlaceholders(t *testing.T) {
	for stmt, want := range map[string]string{
		"SELECT * FROM t WHERE a = @a AND b > @b_2 OR a = @a":       "a,b_2",
		"SELECT '@not', \"@col\", [@col], `@col` FROM t WHERE x=@x": "x",
		"SELECT @@VERSION, @v -- @comment\n/* @block */ FROM t":     "v",
		"SELECT 'it''s @no' WHERE @yes = 1":                         "yes",
		"SELECT 1":                                                  "",
		"SELECT @ FROM t":                                           "",
	} {
		if got := strings.Join(Placeholders(stmt), ","); got != want {
			t.Errorf("Placeholders(%q) = %q, want %q", stmt, got, want)
		}
	}
}

func TestArgs(t *testing.T) {
	args, err := Args("UPDATE t SET a = @a WHERE id = @id", map[string]string{"id": "7", "a": "x"})
	if err != nil || len(args) != 2 || args[0] != sql.Named("a", "x") || args[1] != sql.Named("id", "7") {
		t.Errorf("%v, %v", args, err)
	}
	for _, tt := range []struct {
		stmt   string
		params map[string]string
		want   string
	}{
		{"DELETE FROM t WHERE id = @id", nil, "parameter @id has no value under params"},
		{"DELETE FROM t", map[string]string{"id": "1"}, "params: id is not used in the statement (write @id where the value goes)"},
	} {
		if _, err := Args(tt.stmt, tt.params); err == nil || err.Error() != tt.want {
			t.Errorf("Args(%q): %v, want %q", tt.stmt, err, tt.want)
		}
	}
}

// Values of a run keep their type: numbers and booleans of {{ … }}, decimals and dates as text.
func TestArgsTypes(t *testing.T) {
	for _, tt := range []struct{ value, want any }{
		{"007", "007"},
		{7, int64(7)},
		{int64(9007199254740993), int64(9007199254740993)},
		{uint8(7), int64(7)},
		{uint64(math.MaxUint64), "18446744073709551615"},
		{5.0, int64(5)}, // {{ 10 / 2 }}
		{5.5, 5.5},
		{1e300, 1e300},
		{true, true},
		{nil, nil},
		{decimal.RequireFromString("5.50"), "5.5"},
		{record.DateOf(time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC)), "2026-12-30"},
		{time.Date(2026, 12, 30, 8, 0, 0, 0, time.UTC), "2026-12-30T08:00:00Z"},
		{90 * time.Second, "1m30s"},
	} {
		args, err := Args("SELECT @a", map[string]any{"a": tt.value})
		if err != nil || args[0] != sql.Named("a", tt.want) {
			t.Errorf("%T %v: %#v, %v, want %#v", tt.value, tt.value, args, err, tt.want)
		}
	}
	for want, v := range map[string]any{
		"params.a: expected a text, a number or true/false, got a list":    []any{1},
		"params.a: expected a text, a number or true/false, got an object": map[string]any{"x": 1},
	} {
		if _, err := Args("SELECT @a", map[string]any{"a": v}); err == nil || err.Error() != want {
			t.Errorf("%v, want %q", err, want)
		}
	}
}
