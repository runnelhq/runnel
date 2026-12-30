package expr

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// replaceRegex (S69): RE2 patterns, groups in the replacement, Unicode, flags.
func TestReplaceRegex(t *testing.T) {
	for _, tt := range []struct{ text, pattern, repl, want string }{
		{"0221 / 123-45", `[^0-9]`, "", "022112345"},
		{"19.11.2026", `^(\d{2})\.(\d{2})\.(\d{4})$`, "$3-$2-$1", "2026-11-19"},
		{"Müller, Anna", `^(?P<last>[^,]+),\s*(?P<first>.+)$`, "${first} ${last}", "Anna Müller"},
		{"a  b \t c", `\s+`, " ", "a b c"},
		{"Order-17", `(\d+)`, "${1}x", "Order-17x"},
		{"Order-17", `(\d+)`, "$1x", "Order-"}, // $1x is the group "1x", which does not exist
		{"10 EUR", `EUR`, "$$", "10 $"},
		{"ÄÖÜ äöü 123", `\p{L}+`, "*", "* * 123"},
		{"Köln KÖLN köln", `(?i)köln`, "Cologne", "Cologne Cologne Cologne"},
		{"abc", `x*`, "-", "-a-b-c-"},
		{"", `.*`, "empty", "empty"},
	} {
		env := map[string]any{"params": map[string]any{"T": tt.text, "P": tt.pattern, "R": tt.repl}}
		if got := eval(t, "{{ replaceRegex(params.T, params.P, params.R) }}", env); got != tt.want {
			t.Errorf("replaceRegex(%q, %q, %q) = %q, want %q", tt.text, tt.pattern, tt.repl, got, tt.want)
		}
	}
	// A pattern with \ is written in backticks: in '…' \d would be an escape of the string.
	if got := eval(t, "{{ replaceRegex('19.11.2026', `^(\\d{2})\\.(\\d{2})\\.(\\d{4})$`, '$3-$2-$1') }}", nil); got != "2026-11-19" {
		t.Errorf("backticks: %#v", got)
	}
	if _, err := Compile(`{{ replaceRegex('x', '\d', '') }}`, WorkflowRoots); err == nil || !strings.Contains(err.Error(), "invalid char escape") {
		t.Errorf("\\d in quotes: %v", err)
	}

	// A number from a record or parameter is written as text first; the result is text.
	if got := eval(t, "{{ replaceRegex(params.N, '3', '-') }}", map[string]any{"params": map[string]any{"N": int64(12345)}}); got != "12-45" {
		t.Errorf("number: %#v", got)
	}

	// Errors name the pattern; wrong arguments are found when compiling.
	for pattern, want := range map[string]string{
		`[a`:                      `replaceRegex: invalid pattern "[a": missing closing ]`,
		`a(b`:                     `invalid pattern "a(b": missing closing )`,
		`(?<=a)b`:                 `invalid pattern "(?<=a)b": lookahead and lookbehind like (?<=…) are not supported`,
		strings.Repeat("a", 4097): "replaceRegex: the pattern is longer than 4096 characters",
		`a{2000}`:                 `invalid repeat count`,
	} {
		tpl, err := Compile("{{ replaceRegex('x', params.P, '') }}", WorkflowRoots)
		if err != nil {
			t.Fatal(err)
		}
		_, err = tpl.Eval(context.Background(), map[string]any{"params": map[string]any{"P": pattern}})
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%.20q: %v, want %q", pattern, err, want)
		}
	}
	if _, err := Compile("{{ replaceRegex('x', '[0-9]') }}", WorkflowRoots); err == nil {
		t.Error("two arguments accepted")
	}
}

// matchRegex and matchAllRegex (S157): the match, its groups and named groups; nil for a
// group that took no part and without a match.
func TestMatchRegex(t *testing.T) {
	m := func(match string, groups []any, named ...any) map[string]any {
		out := map[string]any{"match": match, "groups": groups}
		for i := 0; i < len(named); i += 2 {
			out[named[i].(string)] = named[i+1]
		}
		return out
	}
	for _, tt := range []struct {
		text, pattern any
		want          []any // all matches
	}{
		{"RE-4711_20261230.pdf", `^RE-(?P<nr>\d+)_(?P<date>\d{8})`, []any{m("RE-4711_20261230", []any{"4711", "20261230"}, "nr", "4711", "date", "20261230")}},
		{"50667 Köln", `^(?<zip>\d{5})\s+(.+)$`, []any{m("50667 Köln", []any{"50667", "Köln"}, "zip", "50667")}},
		{"a1 b2", `[a-z](\d)`, []any{m("a1", []any{"1"}), m("b2", []any{"2"})}},
		{"a1 b2", `[a-z]\d`, []any{m("a1", []any{}), m("b2", []any{})}},
		{"x", `(a)?(?P<b>b)?x(y*)`, []any{m("x", []any{nil, nil, ""}, "b", nil)}},
		{"Grüße 👍👍", `(👍)`, []any{m("👍", []any{"👍"}), m("👍", []any{"👍"})}},
		{"ä", `(?i)Ä`, []any{m("ä", []any{})}},
		{"äb", ``, []any{m("", []any{}), m("", []any{}), m("", []any{})}},
		{int64(12345), `3(.)`, []any{m("34", []any{"4"})}},
		{"abc", `\d`, []any{}},
		{nil, `^$`, []any{}},
		{"abc", nil, []any{}},
	} {
		env := map[string]any{"params": map[string]any{"T": tt.text, "P": tt.pattern}}
		if got := eval(t, "{{ matchAllRegex(params.T, params.P) }}", env); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("matchAllRegex(%v, %v) = %#v, want %#v", tt.text, tt.pattern, got, tt.want)
		}
		var first any
		if len(tt.want) > 0 {
			first = tt.want[0]
		}
		if got := eval(t, "{{ matchRegex(params.T, params.P) }}", env); !reflect.DeepEqual(got, first) {
			t.Errorf("matchRegex(%v, %v) = %#v, want %#v", tt.text, tt.pattern, got, first)
		}
	}

	// As it is used: with ?. and ??, in a condition and in list functions.
	for expr, want := range map[string]any{
		"{{ matchRegex('RE-4711.pdf', `RE-(?P<nr>\\d+)`)?.nr }}":                     "4711",
		"{{ matchRegex('x.pdf', `RE-(?P<nr>\\d+)`)?.nr }}":                           nil,
		"{{ matchRegex('x.pdf', `RE-(\\d+)`)?.groups?.[0] ?? 'none' }}":                "none",
		"{{ matchRegex('x.pdf', 'y') == nil }}":                                      true,
		"{{ isEmpty(matchRegex('x', 'y')) && isEmpty(matchAllRegex('x', 'y')) }}":    true,
		"{{ join(map(matchAllRegex('RE-1, RE-2', `RE-(\\d+)`), .groups[0]), '+') }}": "1+2",
		"{{ int(matchRegex('RE-0815', `\\d+`).match) }}":                             815,
	} {
		if got := eval(t, expr, nil); got != want {
			t.Errorf("%s = %#v, want %#v", expr, got, want)
		}
	}
}

func TestMatchRegexErrors(t *testing.T) {
	for _, tt := range []struct{ expr, text, pattern, want string }{
		{"matchRegex", "x", `[a`, `matchRegex: invalid pattern "[a": missing closing ]`},
		{"matchAllRegex", "x", `(?=a)b`, `lookahead and lookbehind like (?=…) are not supported; use a group instead`},
		{"matchRegex", "x", `(?P<match>x)`, `a group cannot be named match, a field of the result; choose another name`},
		{"matchAllRegex", "x", `(?P<groups>x)`, `a group cannot be named groups`},
		{"matchRegex", "x", strings.Repeat("a", 4097), "matchRegex: the pattern is longer than 4096 characters"},
		{"matchAllRegex", strings.Repeat("a", maxMatches+1), `a`, "matchAllRegex: the text has more than 10000 matches"},
		{"matchAllRegex", strings.Repeat("a", maxMatches), "a" + strings.Repeat("()", 1000), errTooMuch.Error()},
	} {
		tpl, err := Compile("{{ "+tt.expr+"(params.T, params.P) }}", WorkflowRoots)
		if err != nil {
			t.Fatal(err)
		}
		_, err = tpl.Eval(context.Background(), map[string]any{"params": map[string]any{"T": tt.text, "P": tt.pattern}})
		if err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s with %.20q: %v, want %q", tt.expr, tt.pattern, err, tt.want)
		}
	}
	env := map[string]any{"params": map[string]any{"T": strings.Repeat("a", maxMatches)}}
	if got := eval(t, "{{ len(matchAllRegex(params.T, 'a')) }}", env); got != maxMatches {
		t.Errorf("%v matches", got)
	}
	// Repeated in a list function, the matches count together.
	tpl, err := Compile("{{ len(map(1..100, matchAllRegex(params.T, 'a'))) }}", WorkflowRoots)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tpl.Eval(context.Background(), env); err == nil || !strings.Contains(err.Error(), errTooMuch.Error()) {
		t.Errorf("many matches: %v", err)
	}
}

// The cache keeps at most maxPatterns compiled patterns.
func TestPatternCache(t *testing.T) {
	for i := range maxPatterns + 10 {
		if _, err := compilePattern("replaceRegex", fmt.Sprintf("a{%d}", i%1000)); err != nil {
			t.Fatal(err)
		}
	}
	patterns.Lock()
	n := len(patterns.m)
	patterns.Unlock()
	if n == 0 || n > maxPatterns {
		t.Errorf("%d patterns kept", n)
	}
}

// BenchmarkReplaceRegex evaluates replaceRegex once per record, as core.calculate does:
// the pattern is compiled once and taken from the cache.
func BenchmarkReplaceRegex(b *testing.B) {
	tpl, err := Compile("{{ replaceRegex(params.T, '[^0-9]', '') }}", WorkflowRoots)
	if err != nil {
		b.Fatal(err)
	}
	env := map[string]any{"params": map[string]any{"T": "+49 (0)221 / 123-456"}}
	b.ReportAllocs()
	for b.Loop() {
		if v, err := tpl.Eval(context.Background(), env); err != nil || v != "490221123456" {
			b.Fatal(v, err)
		}
	}
}

// BenchmarkMatchRegex reads a named group once per record, as core.calculate does.
func BenchmarkMatchRegex(b *testing.B) {
	tpl, err := Compile("{{ matchRegex(params.T, `^RE-(?P<nr>\\d+)_(?P<date>\\d{8})`)?.nr }}", WorkflowRoots)
	if err != nil {
		b.Fatal(err)
	}
	env := map[string]any{"params": map[string]any{"T": "RE-4711_20261230.pdf"}}
	b.ReportAllocs()
	for b.Loop() {
		if v, err := tpl.Eval(context.Background(), env); err != nil || v != "4711" {
			b.Fatal(v, err)
		}
	}
}
