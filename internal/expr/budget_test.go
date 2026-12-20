package expr

import (
	"context"
	"errors"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// limitEnv has texts and lists to work with, in vars.
func limitEnv() map[string]any {
	return map[string]any{"vars": map[string]any{
		"big":     strings.Repeat("x", 1<<20),
		"half":    strings.Repeat("x", MaxText/2+1),
		"invalid": strings.Repeat("\xff", MaxText/3+1),
		"list":    make([]any, 1000),
	}}
}

// evalLimited evaluates src with limitEnv and returns the value, the time it took, the
// MiB it allocated and the error.
func evalLimited(t *testing.T, src string) (any, time.Duration, uint64, error) {
	t.Helper()
	tpl, err := Compile(src, []string{"vars"})
	if err != nil {
		t.Fatal(err)
	}
	env := limitEnv()
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	start := time.Now()
	v, err := tpl.Eval(context.Background(), env)
	elapsed := time.Since(start)
	runtime.ReadMemStats(&after)
	return v, elapsed, (after.TotalAlloc - before.TotalAlloc) >> 20, err
}

// budgetWork returns the time it takes to create the texts of the budget (MaxTotal) once:
// MaxTotal/1 MiB times upper over 1 MiB.
func budgetWork() time.Duration {
	s := strings.Repeat("x", 1<<20)
	start := time.Now()
	for range MaxTotal >> 20 {
		_ = strings.ToUpper(s + "y")
	}
	return time.Since(start)
}

// What one evaluation creates is limited in total (MaxTotal), not only per text: before,
// map(1..1000, vars.big + 'x') allocated 1 GiB, split(…, ”) in a list function 14 GiB.
func TestBudgetTotal(t *testing.T) {
	ref := budgetWork() // once: measured for each case it doubled the time of the package under -race
	for _, src := range []string{
		"{{ len(map(1..1000, vars.big + 'x')) }}",
		"{{ len(map(1..1000, upper(vars.big))) }}",
		"{{ len(map(1..1000, join([vars.big, 'x']))) }}",
		// Few long matches: replacing each of the 1 MiB bytes took ~5 s under -race.
		"{{ len(map(1..1000, replace(vars.big, 'xxxxxxxx', 'yyyyyyyy'))) }}",
		"{{ len(map(1..1000, string(vars.big))) }}",
		"{{ len(map(1..1000, concat(',', vars.big))) }}",
		"{{ len(map(1..1000, padLeft('x', 1048576, 'ä'))) }}",
		"{{ len(map(1..1000, normalize(vars.big))) }}",
		"{{ len(map(1..900, split(vars.big, ''))) }}",
		"{{ len(split(vars.half, '')) }}",
		"{{ let g = groupBy(1..3000, #); len(map(1..1000, keys(g))) }}",
		"{{ len(map(1..100, fromJSON('[' + replace(vars.big, 'x', '0,') + '0]'))) }}",
		"{{ len(groupBy(1..900000, #)) }}",
		"{{ reduce(1..20000, #acc + 'x', '') }}",
		"{{ vars.big }}{{ map(1..100, vars.big + 'x') }}",
	} {
		t.Run(src, func(t *testing.T) {
			_, elapsed, alloc, err := evalLimited(t, src)
			e, ok := IsError(err)
			if !ok || e.Msg != "the expression creates more than 67108864 bytes of texts and lists" {
				t.Fatalf("err = %v", err)
			}
			// Time relative to the work of the budget itself: the race detector and a
			// busy runner slow both alike (#700; a fixed 5 s was too tight under -race). Ending early takes up to 3× that work (normalize, groupBy),
			// going on to the end 12–40× (1000 instead of 64 MiB).
			if alloc > 3*MaxTotal>>20 || elapsed > 8*ref {
				t.Errorf("allocated %d MiB in %v (the work of the budget takes %v)", alloc, elapsed, ref)
			}
		})
	}
	// Large values that are only passed on or created once are fine.
	for _, src := range []string{
		"{{ len(vars.half + 'x') + len(upper(vars.half)) + len(lower(vars.half)) }}",
		"{{ len(map(1..30, vars.big + 'x')) }}",
		"{{ len(split(vars.big, 'xxxx')) }}",
		"{{ len(vars.list) }}",
	} {
		if _, _, _, err := evalLimited(t, src); err != nil {
			t.Errorf("%s: %v", src, err)
		}
	}
}

// The budget belongs to one evaluation: an evaluator starts anew for each record, and
// evaluations at the same time (pipelines, parallel actions) have their own.
func TestBudgetPerEvaluation(t *testing.T) {
	tpl, err := Compile("{{ len(map(1..40, vars.big + 'x')) }}", []string{"vars"})
	if err != nil {
		t.Fatal(err)
	}
	env := limitEnv()
	e := tpl.Evaluator()
	for range 5 {
		if v, err := e.Eval(context.Background(), env); err != nil || v != 40 {
			t.Fatalf("evaluator: %v, %v", v, err)
		}
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			e := tpl.Evaluator()
			for range 3 {
				if _, err := e.Eval(context.Background(), env); err != nil {
					t.Error(err)
				}
				if _, err := tpl.Eval(context.Background(), env); err != nil {
					t.Error(err)
				}
			}
		})
	}
	wg.Wait()
}

// nested is a list that contains the list before it twice, n times: 2^n entries.
const nested = "reduce(1..%d, [#acc, #acc], 1)"

func nestedList(n string) string { return strings.Replace(nested, "%d", n, 1) }

// == on lists in lists compared every entry: a == a with 2^25 entries took 0.3 s, 2^40
// days; the same list is equal at once, and other lists stop at maxEntries. min and max
// looked into them the same way.
func TestBudgetNested(t *testing.T) {
	a, b := nestedList("40"), nestedList("39")
	for src, want := range map[string]any{
		"{{ let a = " + a + "; a == a }}":                     true,
		"{{ let a = " + a + "; a != a }}":                     false,
		"{{ let a = " + a + "; a in [a] }}":                   true,
		"{{ let a = " + a + "; [a] == [a] }}":                 true,
		"{{ let a = " + a + "; {x: a} == {x: a} }}":           true,
		"{{ let a = " + a + "; let b = " + b + "; a == b }}":  false,
		"{{ let a = " + a + "; vars.list == a }}":             false,
		"{{ [1, [2, 'x']] == [1, [2, 'x']] }}":                true,
		"{{ [1, [2, 'x']] == [1, [2, 'y']] }}":                false,
		"{{ [1, [2.0]] == [1, [2]] }}":                        true,
		"{{ {a: 1} == {a: 1.0} }}":                            false,
		"{{ [1] in [[0], [1]] }}":                             true,
		"{{ 'b' in split('a,b', ',') }}":                      true,
		"{{ vars.big matches '^x+$' }}":                       true,
		"{{ let p = '^' + 'x+$'; vars.big matches p }}":       true,
		"{{ let p = nil; 'x' matches p }}":                    false,
		"{{ max([1, [5, [3]]]) }}":                            5,
		"{{ min(4, 2, 3) }}":                                  2,
		"{{ len(string(" + nestedList("5") + ")) > 0 }}":      true,
		"{{ len(toJSON(" + nestedList("5") + ")) > 0 }}":      true,
		"{{ len(concat(',', " + nestedList("5") + ")) > 0 }}": true,
	} {
		v, elapsed, _, err := evalLimited(t, src)
		if err != nil || v != want {
			t.Errorf("%s = %v, %v; want %v", src, v, err, want)
		}
		if elapsed > 2*time.Second {
			t.Errorf("%s took %v", src, elapsed)
		}
	}
	for src, want := range map[string]string{
		"{{ let a = " + nestedList("30") + "; let b = " + nestedList("30") + "; a == b }}":   "cannot be compared",
		"{{ let a = " + nestedList("30") + "; let b = " + nestedList("30") + "; a in [b] }}": "cannot be compared",
		"{{ max(" + nestedList("40") + ") }}":                                                "cannot be compared",
		"{{ min([" + nestedList("40") + "]) }}":                                              "cannot be compared",
		"{{ " + nestedList("40") + " }}":                                                     "the result has more than 10000000 entries",
		"{{ map(1..2, " + nestedList("40") + ") }}":                                          "the result has more than 10000000 entries",
		"{{ reduce(1..20000, [#acc], 1) }}":                                                  "nested more than 10000 levels",
		"{{ addDays(today(), " + nestedList("40") + ") }}":                                   "expected a whole number, got a list",
		"{{ formatDate(today(), vars.big) }}":                                                "the date pattern is longer than 256 characters",
		"{{ parseDate(vars.big, 'yyyy') }}":                                                  `"xxxxxxxx`,
		"{{ let p = vars.big; 'x' matches p }}":                                              "matches: the pattern is longer than 4096 characters",
		"{{ upper(vars.invalid) }}":                                                          "text would be longer than 16777216 bytes",
		"{{ lower(vars.invalid) }}":                                                          "text would be longer than 16777216 bytes",
	} {
		_, elapsed, alloc, err := evalLimited(t, src)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", src, err, want)
		} else if len(err.Error()) > 300 {
			t.Errorf("%s: message of %d bytes", src, len(err.Error()))
		}
		if elapsed > 2*time.Second || alloc > 128 {
			t.Errorf("%s: %v, %d MiB", src, elapsed, alloc)
		}
	}
}

// Functions whose result is much larger than their arguments, or that took much memory
// on the way, stay small: substr, left and right made a list of the characters (4 bytes
// each), normalize a list of the words, padLeft a list of the fill.
func TestBudgetMultipliers(t *testing.T) {
	for src, want := range map[string]any{
		"{{ len(substr(vars.big, 1)) }}":                     1<<20 - 1,
		"{{ len(left(vars.big, 1000000)) }}":                 1000000,
		"{{ len(right(vars.big, 10)) }}":                     10,
		"{{ len(normalize(replace(vars.big, 'x', 'ä '))) }}": 3<<20 - 1,
		"{{ len(padLeft('a', 1048576, vars.big)) }}":         1 << 20,
		"{{ len(padRight('a', 1048576, vars.big + 'ä')) }}":  1 << 20,
	} {
		v, _, alloc, err := evalLimited(t, src)
		if err != nil || v != want {
			t.Errorf("%s = %v, %v; want %v", src, v, err, want)
		}
		if alloc > 16 {
			t.Errorf("%s: allocated %d MiB", src, alloc)
		}
	}
	// The results stay as before.
	for src, want := range map[string]any{
		"{{ substr('Grüße', 1, 3) }}":           "rüß",
		"{{ substr('Grüße', -1, 2) }}":          "Gr",
		"{{ substr('Grüße', 9) }}":              "",
		"{{ substr('Grüße', 2, -1) }}":          "",
		"{{ left('Grüße', 2) }}":                "Gr",
		"{{ left('Grüße', 9) }}":                "Grüße",
		"{{ right('Grüße', 2) }}":               "ße",
		"{{ right('Grüße', -2) }}":              "",
		"{{ normalize('  Jürgen \t Groß  ') }}": "Juergen Gross",
		"{{ normalize('') }}":                   "",
		"{{ padLeft('7', 5, 'ab') }}":           "abab7",
		"{{ padRight('7', 4, 'äö') }}":          "7äöä",
		"{{ split('a,b,c', ',', 2) }}":          nil,
	} {
		v, _, _, err := evalLimited(t, src)
		if err != nil || (want != nil && v != want) {
			t.Errorf("%s = %v, %v; want %v", src, v, err, want)
		}
	}
}

// slow takes a billion rounds of list functions: about 40 s without a stop.
const slow = "{{ let l = 1..1000; sum(l, sum(l, sum(l, #))) }}"

// An evaluation stops soon after its context has ended: before, expr-lang could not be
// stopped, so that the editor's evaluation and a cancelled run went on to the end.
func TestBudgetStop(t *testing.T) {
	tpl, err := Compile(slow, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err = tpl.Eval(ctx, nil)
	if e, ok := IsError(err); !ok || e.Msg != errStopped.Error() || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v", err)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Errorf("stopped after %v", elapsed)
	}
	// Also a long text function in a list function, the evaluator and Try.
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := tpl.Evaluator().Eval(cancelled, nil); err == nil {
		t.Error("evaluator: no error")
	}
	if _, err := tpl.EvalBool(cancelled, nil); err == nil {
		t.Error("EvalBool: no error")
	}
	if tr := Try(cancelled, slow, nil, nil); tr.Err == nil || tr.Err.Msg != errStopped.Error() {
		t.Errorf("Try: %+v", tr.Err)
	}
	two, err := Compile("{{ upper('a') + lower('B') }}", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := two.Eval(cancelled, nil); err == nil {
		t.Error("functions: no error")
	}
	// Without an end, the same expression runs as before.
	if v, err := two.Eval(context.Background(), nil); err != nil || v != "Ab" {
		t.Errorf("= %v, %v", v, err)
	}
}

// TestPadFill: whole repetitions of the fill and the rest; a byte that is no UTF-8 becomes
// U+FFFD, as before the fill was copied in repetitions.
func TestPadFill(t *testing.T) {
	for _, c := range []struct {
		s, with string
		n       int
		left    bool
		want    string
	}{
		{"7", "ab", 6, true, "ababa7"},
		{"7", "äöü", 8, false, "7äöüäöüä"},
		{"7", "a\xffb", 4, true, "a�b7"},
		{"7", "a\xffb", 3, false, "7a�"},
		{"Grüße", "-", 7, false, "Grüße--"},
		{"Grüße", "-", 5, true, "Grüße"},
	} {
		got, err := pad(nil, "padLeft", []any{c.s, c.n, c.with}, c.left)
		if err != nil || got != c.want {
			t.Errorf("pad(%q, %d, %q, left=%v) = %q, %v; want %q", c.s, c.n, c.with, c.left, got, err, c.want)
		}
	}
}

// BenchmarkPad pads to the largest length with a fill of one and of three characters.
func BenchmarkPad(b *testing.B) {
	for _, with := range []string{"0", "äöü"} {
		b.Run(with, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if _, err := pad(nil, "padLeft", []any{"7", MaxPadLength, with}, true); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
