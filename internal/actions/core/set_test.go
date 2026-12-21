package core

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/actions/actiontest"
	"github.com/runnelhq/runnel/internal/expr"
)

// runSet runs core.set with values given as entries {name, type, value} and params as
// the values of the run; Eval evaluates like the engine (without ${…}).
func runSet(t *testing.T, params map[string]any, entries ...map[string]any) (map[string]any, error) {
	t.Helper()
	list := make([]any, len(entries))
	for i, e := range entries {
		list[i] = e
	}
	a := actiontest.New(t, setDefinition, map[string]any{"values": list})
	ec := &action.ExecContext{RunID: "run", ActionID: "period", Log: func(slog.Level, string) {},
		Eval: func(ctx context.Context, text string, extra map[string]any) (any, error) {
			env := map[string]any{"params": params}
			maps.Copy(env, extra)
			if !expr.Contains(text) {
				return text, nil
			}
			tpl, err := expr.Compile(text, []string{"params", expr.ValuesRoot})
			if err != nil {
				return nil, err
			}
			return tpl.Eval(ctx, env)
		}}
	res, err := a.Execute(context.Background(), ec)
	out, _ := res.Output.(map[string]any)
	return out, err
}

func TestSetConfig(t *testing.T) {
	actiontest.ConfigError(t, setDefinition, nil, `missing required field "values"`)
	actiontest.ConfigError(t, setDefinition, map[string]any{"values": []any{map[string]any{"name": "a"}}}, `missing required field "values[0].value"`)
	actiontest.ConfigError(t, setDefinition, map[string]any{"values": []any{map[string]any{"name": "1a", "value": "x"}}}, `invalid value name "1a"`)
	actiontest.ConfigError(t, setDefinition, map[string]any{"values": []any{map[string]any{"name": "a", "value": "x"}, map[string]any{"name": "a", "value": "y"}}}, `duplicate value "a"`)
	actiontest.ConfigError(t, setDefinition, map[string]any{"values": []any{map[string]any{"name": "a", "type": "money", "value": "x"}}}, `invalid type "money"`)
	// A number in the file is the text of the value.
	a := actiontest.New(t, setDefinition, map[string]any{"values": []any{map[string]any{"name": "days", "type": "int", "value": uint64(30)}}})
	if got := a.(*setAction).Values[0].Value; got != "30" {
		t.Errorf("value = %q", got)
	}
}

func TestSetTypes(t *testing.T) {
	day := time.Date(2026, 2, 17, 15, 30, 0, 0, time.Local)
	cases := []struct {
		typ, value string
		params     map[string]any
		want       any
	}{
		{"", "plain text", nil, "plain text"},
		{"string", "{{ 1 + 2 }}", nil, "3"},
		{"int", "{{ 40 + 2 }}", nil, int64(42)},
		{"int", " 7 ", nil, int64(7)},
		{"decimal", "250.10", nil, decimal.RequireFromString("250.10")},
		{"float", "{{ 0.5 }}", nil, 0.5},
		{"bool", "{{ 1 < 2 }}", nil, true},
		{"bool", "false", nil, false},
		{"date", "2026-02-01", nil, time.Date(2026, 2, 1, 0, 0, 0, 0, time.Local)},
		{"date", "{{ params.day }}", map[string]any{"day": day}, time.Date(2026, 2, 17, 0, 0, 0, 0, time.Local)},
		{"datetime", "{{ params.day }}", map[string]any{"day": day}, day},
		{"json", `{"a": [1, 2]}`, nil, map[string]any{"a": []any{int64(1), int64(2)}}},
		{"json", "{{ params.list }}", map[string]any{"list": []any{1, "x"}}, []any{int64(1), "x"}},
		{"string", "", nil, ""},
	}
	for _, c := range cases {
		out, err := runSet(t, c.params, map[string]any{"name": "v", "type": c.typ, "value": c.value})
		if err != nil {
			t.Errorf("%s %q: %v", c.typ, c.value, err)
			continue
		}
		if got := out["v"]; expr.Format(got) != expr.Format(c.want) {
			t.Errorf("%s %q: got %#v, want %#v", c.typ, c.value, got, c.want)
		}
	}
}

func TestSetInvalid(t *testing.T) {
	cases := []struct{ typ, value, want string }{
		{"decimal", "250,00", `value "v": "250,00" is not a number (expected e.g. 1234.5)`},
		{"int", "12.5", `value "v": "12.5" is not a whole number`},
		{"bool", "maybe", `value "v": `},
		{"date", "20.02.2026", `value "v": "20.02.2026" is not a date`},
		{"json", "{nope", `value "v": invalid JSON`},
		{"int", "", `value "v": an empty text is not a value of type int`},
		{"date", "", `value "v": an empty text is not a value of type date`},
		{"int", strings.Repeat("x", 100), `value "v": "` + strings.Repeat("x", 60) + `"… is not a value of type int`},
		{"int", "{{ 1 + }}", `value "v": `},
	}
	for _, c := range cases {
		_, err := runSet(t, nil, map[string]any{"name": "v", "type": c.typ, "value": c.value})
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s %q: error %v, want containing %q", c.typ, c.value, err, c.want)
		}
	}
}

func TestSetOrder(t *testing.T) {
	out, err := runSet(t, map[string]any{"MONTH": "2026-02"},
		map[string]any{"name": "from", "type": "date", "value": "{{ parseDate(params.MONTH + '-01', 'yyyy-MM-dd') }}"},
		map[string]any{"name": "until", "type": "date", "value": "{{ addDays(addMonths(values.from, 1), -1) }}"},
		map[string]any{"name": "file", "value": "out/report-{{ formatDate(values.from, 'yyyy-MM') }}.xlsx"},
		map[string]any{"name": "days", "type": "int", "value": "{{ int(formatDate(values.until, 'dd')) }}"},
	)
	if err != nil {
		t.Fatal(err)
	}
	if got := expr.Format(out["until"]); !strings.HasPrefix(got, "2026-02-28T00:00:00") {
		t.Errorf("until = %s", got)
	}
	if out["file"] != "out/report-2026-02.xlsx" || out["days"] != int64(28) {
		t.Errorf("out = %v", out)
	}
}

func TestSetStopsAtFirstError(t *testing.T) {
	_, err := runSet(t, nil,
		map[string]any{"name": "a", "type": "int", "value": "x"},
		map[string]any{"name": "b", "value": "{{ 1 / nope }}"},
	)
	if err == nil || !strings.Contains(err.Error(), `value "a"`) {
		t.Errorf("error %v", err)
	}
}

func TestSetWithoutEval(t *testing.T) {
	a := actiontest.New(t, setDefinition, map[string]any{"values": []any{map[string]any{"name": "a", "value": "x"}}})
	if _, _, err := actiontest.Execute(context.Background(), a); err == nil || !strings.Contains(err.Error(), "not available here") {
		t.Errorf("error %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := actiontest.Execute(ctx, a); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
}
