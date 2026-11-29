package expr

import (
	"context"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

// A text that doubles in each step of reduce ends with an error at MaxText, quickly and
// without allocating the gibibyte the expression asks for.
func TestTextLimitDoubling(t *testing.T) {
	tpl, err := Compile("{{ reduce(1..30, #acc + #acc, 'x') }}", WorkflowRoots)
	if err != nil {
		t.Fatal(err)
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	start := time.Now()
	_, err = tpl.Eval(context.Background(), map[string]any{})
	elapsed := time.Since(start)
	runtime.ReadMemStats(&after)
	if err == nil || !strings.Contains(err.Error(), "text would be longer than 16777216 bytes") {
		t.Fatalf("err = %v", err)
	}
	if alloc := after.TotalAlloc - before.TotalAlloc; alloc > 128<<20 {
		t.Errorf("allocated %d MiB, want at most 128 MiB", alloc>>20)
	}
	if elapsed > 10*time.Second {
		t.Errorf("took %v", elapsed)
	}
}

// doubling is a text of 2^n characters made with let and + on texts of known type.
func doubling(n int) string {
	var b strings.Builder
	b.WriteString("let a0 = upper('x'); ")
	for i := 1; i <= n; i++ {
		b.WriteString("let a" + strconv.Itoa(i) + " = a" + strconv.Itoa(i-1) + " + a" + strconv.Itoa(i-1) + "; ")
	}
	b.WriteString("a" + strconv.Itoa(n))
	return b.String()
}

func TestTextLimitErrors(t *testing.T) {
	half := strings.Repeat("x", MaxText/2+1)
	env := map[string]any{"vars": map[string]any{"half": half, "list": []any{half, half}, "nested": []any{[]any{half}, half}},
		"params": map[string]any{}, "env": map[string]any{}, "run": map[string]any{}, "results": map[string]any{}, "result": map[string]any{}, "request": map[string]any{}}
	for _, src := range []string{
		"{{ " + doubling(26) + " }}",
		"{{ vars.half + vars.half }}",
		"{{ vars.half + string(vars.half) }}",
		"{{ string(vars.half) + string(vars.half) }}",
		"{{ join(vars.list, '') }}",
		"{{ join(map(1..1000, 'x'), vars.half) }}",
		"{{ join(split(vars.half, 'xxxxxxxx'), '-----------------') }}",
		"{{ replace(vars.half, 'x', 'yy') }}",
		"{{ replace(vars.half, '', 'y') }}",
		"{{ replace(string(vars.half), 'x', 'yy', -1) }}",
		"{{ replaceRegex(vars.half, 'x', 'yy') }}",
		"{{ replaceRegex(vars.half, '(x)', '$1$1') }}",
		"{{ toJSON(vars.list) }}",
		"{{ toJSON(vars.nested) }}",
		"{{ string(vars.list) }}",
		"{{ concat(',', vars.list) }}",
		"{{ concat(',', vars.half, vars.half) }}",
		"{{ concat(',', {a: vars.half, b: vars.half}) }}",
		"{{ substr(vars.list, 0, 1) }}",
		"{{ vars.half }}{{ vars.half }}",
		"text {{ vars.list }}",
		// A list that contains itself many times is not walked to its end.
		"{{ let a = [[], []]; let b = [a, a, a, a]; let c = [b, b, b, b]; let d = [c, c, c, c]; let e = [d, d, d, d]; " +
			"let f = [e, e, e, e]; let g = [f, f, f, f]; let h = [g, g, g, g]; let i = [h, h, h, h]; let j = [i, i, i, i]; " +
			"let k = [j, j, j, j]; let l = [k, k, k, k]; let m = [l, l, l, l]; concat(',', [m, m, m, m]) }}",
	} {
		t.Run(src[:min(len(src), 60)], func(t *testing.T) {
			tpl, err := Compile(src, WorkflowRoots)
			if err != nil {
				t.Fatal(err)
			}
			v, err := tpl.Eval(context.Background(), env)
			if err == nil {
				t.Fatalf("no error, got %d bytes", len(Format(v)))
			}
			e, ok := IsError(err)
			if !ok || e.Msg != "text would be longer than 16777216 bytes" {
				t.Fatalf("err = %v", err)
			}
		})
	}
}

// The error of + names the place of the operator.
func TestTextLimitPosition(t *testing.T) {
	env := map[string]any{"vars": map[string]any{"half": strings.Repeat("x", MaxText/2+1)}}
	tpl, err := Compile("{{ len(vars.half) > 0 ? upper(vars.half) + lower(vars.half) : '' }}", []string{"vars"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = tpl.Eval(context.Background(), env)
	e, ok := IsError(err)
	if !ok || e.pos == 0 {
		t.Fatalf("err = %#v", err)
	}
	if at := e.Code[runeOffset(e.Code, e.pos-1):]; !strings.HasPrefix(at, "+ lower") {
		t.Errorf("position at %q", at)
	}
}

// Texts up to MaxText are fine; + and the functions give the same values as before.
func TestTextLimitUnchanged(t *testing.T) {
	d := decimal.RequireFromString
	day := time.Date(2026, 11, 19, 0, 0, 0, 0, time.UTC)
	almost := strings.Repeat("x", MaxText-1)
	env := map[string]any{"vars": map[string]any{
		"almost": almost, "name": "Ada", "n": 2, "f": 1.5, "amount": d("0.1"), "day": day, "hour": time.Hour,
		"none": nil, "tags": []any{"a", "b"}, "words": []string{"c", "d"}, "obj": map[string]any{"k": []any{1, "v"}},
	}}
	for _, tt := range []struct {
		src  string
		want any
	}{
		{"{{ 'a' + 'b' }}", "ab"},
		{"{{ upper('a') + lower('B') + 'c' }}", "Abc"},
		{"{{ vars.name + '!' }}", "Ada!"},
		{"{{ '¡' + vars.name }}", "¡Ada"},
		{"{{ len(vars.almost + 'x') }}", MaxText},
		{"{{ len(upper(vars.almost) + 'x') }}", MaxText},
		{"{{ 1 + 2 }}", 3},
		{"{{ vars.n + 1 }}", 3},
		{"{{ vars.n + vars.f }}", 3.5},
		{"{{ vars.amount + 0.2 }}", d("0.3")},
		{"{{ vars.none + 'x' }}", nil},
		{"{{ vars.day + vars.hour }}", day.Add(time.Hour)},
		{"{{ vars.hour + vars.day }}", day.Add(time.Hour)},
		{"{{ vars.hour + vars.hour }}", 2 * time.Hour},
		{"{{ now() + vars.hour > now() }}", true},
		{"{{ join(vars.tags, '-') }}", "a-b"},
		{"{{ join(vars.tags) }}", "ab"},
		{"{{ join(vars.words, ', ') }}", "c, d"},
		{"{{ join(split('a,b', ','), ';') }}", "a;b"},
		{"{{ len(join([vars.almost, 'x'])) }}", MaxText},
		{"{{ replace('aaa', 'a', 'bb') }}", "bbbbbb"},
		{"{{ replace('aaa', 'a', 'bb', 2) }}", "bbbba"},
		{"{{ replace('ab', '', '-') }}", "-a-b-"},
		{"{{ len(replace(vars.almost, 'x', 'yy', 1)) }}", MaxText},
		{"{{ len(replace(vars.almost, 'x', 'y')) }}", MaxText - 1},
		{"{{ replaceRegex('a1b22', '(\\\\d+)', '<$1>') }}", "a<1>b<22>"},
		{"{{ len(replaceRegex(vars.almost, '^x', 'yy')) }}", MaxText},
		{"{{ toJSON(vars.obj) }}", "{\n  \"k\": [\n    1,\n    \"v\"\n  ]\n}"},
		{"{{ string(vars.tags) }}", "[a b]"},
		{"{{ string(4711) }}", "4711"},
		{"{{ concat(', ', vars.tags, '', 'c') }}", "a, b, c"},
		{"{{ concat('-', vars.obj) }}", `{"k":[1,"v"]}`},
		{"{{ len(substr(vars.almost, 1)) }}", MaxText - 2},
		{"{{ vars.name }} and {{ vars.tags }}", `Ada and ["a","b"]`},
	} {
		got, err := evalTemplate(t, tt.src, env)
		if err != nil {
			t.Errorf("%s: %v", tt.src, err)
			continue
		}
		if !equalValue(got, tt.want) {
			t.Errorf("%s = %#v, want %#v", tt.src, got, tt.want)
		}
	}
}

func evalTemplate(t *testing.T, src string, env map[string]any) (any, error) {
	t.Helper()
	tpl, err := Compile(src, []string{"vars"})
	if err != nil {
		return nil, err
	}
	return tpl.Eval(context.Background(), env)
}

func equalValue(a, b any) bool {
	if x, ok := a.(decimal.Decimal); ok {
		y, ok := b.(decimal.Decimal)
		return ok && x.Equal(y)
	}
	if x, ok := a.(time.Time); ok {
		y, ok := b.(time.Time)
		return ok && x.Equal(y)
	}
	return a == b
}

// Errors and types stay as before: a wrong + is still found when compiling, a wrong
// value during the run has the same message.
func TestTextLimitTypes(t *testing.T) {
	if _, err := Compile("{{ ('a' + 'b') > 1 }}", nil); err == nil || !strings.Contains(err.Error(), "invalid operation") {
		t.Errorf("compile: %v", err)
	}
	if _, err := Compile("{{ upper('a' + 'b') + 1 }}", nil); err == nil || !strings.Contains(err.Error(), "invalid operation") {
		t.Errorf("compile: %v", err)
	}
	env := map[string]any{"vars": map[string]any{"n": 1, "list": []any{1}}}
	for src, want := range map[string]string{
		"{{ 'a' + vars.n }}":       "invalid operation: string + int",
		"{{ vars.list + vars.n }}": "invalid operation: json + int",
	} {
		_, err := evalTemplate(t, src, env)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", src, err, want)
		}
	}
}

// Trying an expression (E25a) ends with the same error, at the operator.
func TestTextLimitTry(t *testing.T) {
	src := "{{ reduce(1..30, #acc + #acc, 'x') }}"
	tr := Try(context.Background(), src, WorkflowRoots, map[string]any{})
	if tr.Err == nil || tr.Err.Kind != KindRuntime || tr.Err.Msg != "text would be longer than 16777216 bytes" {
		t.Fatalf("err = %#v", tr.Err)
	}
	if at := src[tr.Err.Offset:]; !strings.HasPrefix(at, "+ #acc") {
		t.Errorf("offset at %q", at)
	}
}
